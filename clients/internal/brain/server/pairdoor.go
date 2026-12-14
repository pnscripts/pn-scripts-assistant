package server

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/qr"
)

/*
 * The door a first phone comes in by.
 *
 * The assistant answers on a network only once that was allowed, and that
 * is allowed only once a device is paired (handleReach). A phone can reach
 * nothing but a network, so the first one could never be paired: the code
 * was on the screen and there was nowhere to type it, short of forwarding
 * a port by hand.
 *
 * So while a pairing code is on the screen, and only then, the program
 * also answers on the network, encrypted, with exactly what a stranger was
 * always given when the assistant is open to a network: the page that asks
 * for the code, and the one route that takes it (openToEveryone). Nothing
 * else: every other route refuses whoever comes, a paired device too,
 * until the person allows the network in the window. The code is asked
 * for in the window (fromTheWindowOnly), which is somebody at the computer
 * saying so; the door shuts when the code is used, taken back or runs out.
 *
 * The same door is how allowing the network takes effect at once instead
 * of at the next start: it stays open for as long as the setting says so.
 */
type door struct {
	mu sync.Mutex

	// listener is the door when this server opened it. Nil when shut, and
	// when the program was started open to the network (served).
	listener net.Listener
	srv      *http.Server

	// served is that the program itself answers on the network already,
	// because it was started that way (Serve was given the listener).
	served bool

	// why is what kept the door shut the last time it was tried.
	why string

	timer *time.Timer
}

// listenForDoor binds the door; a variable so a test can say where.
var listenForDoor = func(addr string, certificate *tls.Certificate) (net.Listener, error) {
	return ListenFor(addr, true, certificate)
}

// networkPort is the port the assistant answers on for a network.
func (s *Server) networkPort() string {
	_, local, _ := net.SplitHostPort(s.brain.Cfg.Addr)

	return pair.NetworkPort(local)
}

// openDoor makes the program answer on the network, when it does not yet.
func (s *Server) openDoor() error {
	s.door.mu.Lock()
	defer s.door.mu.Unlock()

	if s.door.served || s.door.listener != nil {
		return nil
	}

	certificate, err := pair.Certificate(s.brain.Root)
	if err != nil {
		s.door.why = err.Error()

		return err
	}

	listener, err := listenForDoor(net.JoinHostPort("", s.networkPort()), certificate)
	if err != nil {
		s.door.why = err.Error()

		return err
	}

	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      15 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}

	s.door.listener, s.door.srv, s.door.why = listener, srv, ""

	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.log.Warn("stopped answering on the network", "error", err)
		}
	}()

	s.log.Info("answering on the network", "port", s.networkPort(),
		"for", map[bool]string{true: "paired devices", false: "a pairing code only"}[s.brain.Settings().OpenToNetwork()])

	return nil
}

/*
 * settleDoor shuts the door when nothing holds it open: no code is on the
 * screen and the network was not allowed. What is being answered at that
 * moment is finished first (the answer to the claim that used the code).
 */
func (s *Server) settleDoor() {
	code, _, _ := s.paired.Waiting()

	if code != "" || s.brain.Settings().OpenToNetwork() {
		return
	}

	s.shutDoor()
}

func (s *Server) shutDoor() {
	s.door.mu.Lock()

	srv := s.door.srv
	was := s.door.listener != nil

	s.door.listener, s.door.srv = nil, nil

	if s.door.timer != nil {
		s.door.timer.Stop()
		s.door.timer = nil
	}

	s.door.mu.Unlock()

	if !was {
		return
	}

	s.log.Info("no longer answering on the network")

	go func() {
		wait, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		srv.Shutdown(wait)
	}()
}

// settleDoorAt looks at the door again when a code has run out.
func (s *Server) settleDoorAt(until time.Time) {
	s.door.mu.Lock()
	defer s.door.mu.Unlock()

	if s.door.timer != nil {
		s.door.timer.Stop()
	}

	s.door.timer = time.AfterFunc(time.Until(until)+time.Second, s.settleDoor)
}

// doorState is how the network is answered now: "always" when the program
// was started open, "open" when this server opened the door, "shut".
func (s *Server) doorState() (state, why string) {
	s.door.mu.Lock()
	defer s.door.mu.Unlock()

	switch {
	case s.door.served:
		return "always", ""
	case s.door.listener != nil:
		return "open", ""
	}

	return "shut", s.door.why
}

/*
 * pairingOnly is whether a stranger is answered although the network was
 * not allowed: a code is on the screen and the door is open for it. The
 * guard gives such a stranger what openToEveryone lists and nothing more.
 */
func (s *Server) pairingOnly() bool {
	if code, _, _ := s.paired.Waiting(); code == "" {
		return false
	}

	state, _ := s.doorState()

	return state == "open"
}

// thisComputersName is what a phone that was just paired is told it is
// connected to.
func thisComputersName() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}

	return name
}

/* ---------- what the window draws ---------- */

// PairLink is one address a phone may open to pair, with the code in it
// and the same as a picture.
type PairLink struct {
	// Address is what a person types: https://192.168.1.4:8791
	Address string `json:"address"`

	// Link is the address with the code after "#". What follows "#" is
	// kept by the phone's browser and sent to nobody, so the code is in
	// no request and no log on the way.
	Link string `json:"link"`

	// Rows is the link as a QR code, a line a row, "1" for dark.
	Rows []string `json:"rows"`
}

// PairFragment is what comes before the code in a pairing link.
const PairFragment = "#pair="

// pairLinks are the links for a code, the address most likely to be the
// home network first.
func pairLinks(addresses []string, code string) []PairLink {
	out := make([]PairLink, 0, len(addresses))

	for _, address := range homeFirst(addresses) {
		link := address + "/" + PairFragment + code

		drawn, err := qr.Encode(link)
		if err != nil {
			continue
		}

		out = append(out, PairLink{Address: address, Link: link, Rows: drawn.Rows()})
	}

	return out
}

/*
 * homeFirst puts the addresses a home router hands out first: 192.168,
 * then 10, then 172.16 to 172.31 (where the networks of containers and
 * virtual machines on this computer usually are too), then anything else.
 * It is an order, not a choice: the page shows every address and the
 * person picks the one the phone can open.
 */
func homeFirst(addresses []string) []string {
	rank := func(address string) int {
		host := strings.TrimPrefix(address, "https://")

		if at := strings.LastIndexByte(host, ':'); at >= 0 {
			host = host[:at]
		}

		ip := net.ParseIP(host).To4()

		switch {
		case ip == nil:
			return 3
		case ip[0] == 192 && ip[1] == 168:
			return 0
		case ip[0] == 10:
			return 1
		case ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31:
			return 2
		}

		return 3
	}

	out := append([]string{}, addresses...)

	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })

	return out
}
