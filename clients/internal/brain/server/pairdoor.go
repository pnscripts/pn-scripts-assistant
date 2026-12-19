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
var listenForDoor = func(addr string, certificate func() (*tls.Certificate, error)) (net.Listener, error) {
	return ListenWith(addr, true, certificate)
}

// doorGrace is how long what is being answered is waited for when the
// door shuts.
var doorGrace = 5 * time.Second

// afterTheLook is called by settleDoor between looking at what holds the
// door open and shutting it. Nothing, except in a test.
var afterTheLook = func() {}

// interfaceNames is which network connection of this computer has which
// address ("192.168.1.4" to "wlp2s0"); a variable so a test can say.
var interfaceNames = connectionsOfThisComputer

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

	// Asked for at every greeting, so a certificate made again while the
	// door is open is the one shown (pair.Keeper).
	keeper := pair.Keep(s.brain.Root)

	if _, err := keeper.Now(); err != nil {
		s.door.why = err.Error()

		return err
	}

	listener, err := listenForDoor(net.JoinHostPort("", s.networkPort()), keeper.Now)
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
		// The door is shut by closing its listener first (shutLocked), so
		// a closed listener is the door being shut, not a fault.
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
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
 *
 * Looking and shutting are one step under the door's lock: a code asked
 * for in between finds the door either still open or already shut, and
 * opens it again (openDoor waits for the same lock), never half way.
 */
func (s *Server) settleDoor() {
	s.door.mu.Lock()

	code, _, _ := s.paired.Waiting()

	if code != "" || s.brain.Settings().OpenToNetwork() {
		s.door.mu.Unlock()

		return
	}

	afterTheLook()

	s.shutLocked()
}

// shutDoor shuts the door whatever holds it open.
func (s *Server) shutDoor() {
	s.door.mu.Lock()
	s.shutLocked()
}

// shutLocked shuts the door and gives the lock back.
func (s *Server) shutLocked() {
	srv, listener := s.door.srv, s.door.listener

	s.door.listener, s.door.srv = nil, nil

	if s.door.timer != nil {
		s.door.timer.Stop()
		s.door.timer = nil
	}

	// Closed before the lock is given back, so that a door opened straight
	// afterwards finds the port free.
	if listener != nil {
		listener.Close()
	}

	s.door.mu.Unlock()

	if listener == nil {
		return
	}

	s.log.Info("no longer answering on the network")

	/*
	 * What is being answered is given a moment to finish, and what has
	 * not finished by then is cut: a connection somebody holds open by
	 * sending nothing does not outlive the door.
	 */
	grace := doorGrace

	go func() {
		wait, cancel := context.WithTimeout(context.Background(), grace)
		defer cancel()

		if err := srv.Shutdown(wait); err != nil {
			srv.Close()
		}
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

	// "always" too: a program started open to the network and closed to
	// it since still has its listener until it is restarted, and the
	// window shows a picture that leads there.
	state, _ := s.doorState()

	return state == "open" || state == "always"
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

	// Via is the name of the network connection that has this address,
	// as the system calls it (wlp2s0, docker0), when it is known.
	Via string `json:"via,omitempty"`
}

// PairFragment is what comes before the code in a pairing link.
const PairFragment = "#pair="

// pairLinks are the links for a code, the address most likely to be the
// home network first, each with the connection it belongs to.
func pairLinks(addresses []string, code string) []PairLink {
	via := interfaceNames()
	out := make([]PairLink, 0, len(addresses))

	for _, address := range homeFirst(addresses, via) {
		link := address + "/" + PairFragment + code

		drawn, err := qr.Encode(link)
		if err != nil {
			continue
		}

		out = append(out, PairLink{Address: address, Link: link, Rows: drawn.Rows(), Via: via[hostOf(address)]})
	}

	return out
}

// hostOf is the number in "https://192.168.1.4:8791".
func hostOf(address string) string {
	host := strings.TrimPrefix(address, "https://")

	if at := strings.LastIndexByte(host, ':'); at >= 0 {
		host = host[:at]
	}

	return host
}

// connectionsOfThisComputer reads which connection has which address.
func connectionsOfThisComputer() map[string]string {
	out := map[string]string{}

	interfaces, err := net.Interfaces()
	if err != nil {
		return out
	}

	for _, one := range interfaces {
		addresses, err := one.Addrs()
		if err != nil {
			continue
		}

		for _, address := range addresses {
			if network, ok := address.(*net.IPNet); ok {
				out[network.IP.String()] = one.Name
			}
		}
	}

	return out
}

// madeOnThisComputer are the beginnings of the names of connections that
// programs on this computer make for themselves: containers, virtual
// machines, tunnels. A phone in the room is on none of them.
var madeOnThisComputer = []string{
	"docker", "br-", "veth", "virbr", "vbox", "vmnet", "vnet", "lxc", "lxd", "podman", "cni",
	"tun", "tap", "wg", "tailscale", "zt", "utun", "ppp", "vEthernet",
}

/*
 * homeFirst puts first the addresses a phone in the room most likely
 * reaches. A connection a program on this computer made for itself (a
 * container's, a virtual machine's, a tunnel's) comes after every other,
 * whatever its number. Among the rest, and among those, the numbers a
 * home router hands out come first: 192.168, then 10, then 172.16 to
 * 172.31, then anything else. It is an order, not a choice: the page
 * shows every address with the name of its connection and the person
 * picks the one the phone can open.
 */
func homeFirst(addresses []string, via map[string]string) []string {
	rank := func(address string) int {
		host := hostOf(address)
		made := 0

		for _, begins := range madeOnThisComputer {
			if strings.HasPrefix(via[host], begins) {
				made = 10
			}
		}

		ip := net.ParseIP(host).To4()

		switch {
		case ip == nil:
			return made + 3
		case ip[0] == 192 && ip[1] == 168:
			return made
		case ip[0] == 10:
			return made + 1
		case ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31:
			return made + 2
		}

		return made + 3
	}

	out := append([]string{}, addresses...)

	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })

	return out
}
