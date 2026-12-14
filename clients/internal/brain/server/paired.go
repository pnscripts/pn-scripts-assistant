package server

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/tunnel"
)

/*
 * Which devices may reach this, and how one becomes one.
 *
 * Everything here except claiming a code is at-the-desk-only, which is the
 * point: pairing a device requires standing in front of the computer the brain
 * is on, and that is the whole of the security story. There is no account, no
 * password to guess, and nothing anywhere else to be broken into.
 */
func (s *Server) handlePaired(w http.ResponseWriter, r *http.Request) {
	code, until, can := s.paired.Waiting()

	/*
	 * The code on offer goes to the window and nowhere else (found by the
	 * review of the window's key, 20.11.2026). Any program on this computer
	 * can read this page, and one that read the code while the person was
	 * pairing a phone could claim it first and come back as a device with
	 * every right. Offering a code needs the window's key already
	 * (fromTheWindowOnly); now so does seeing one.
	 */
	var codeUntil any = until

	if !s.desk.holds(r.Header.Get(DeskHeader)) || code == "" {
		code, codeUntil, can = "", nil, ""
	}

	certificate, _ := pair.Certificate(s.brain.Root)

	// The port the encrypted listener is on, not the local one. They differ by
	// one, and telling somebody the wrong one is the whole feature failing in
	// a way that looks like their network being broken.
	_, local, _ := net.SplitHostPort(s.brain.Cfg.Addr)

	port := pair.NetworkPort(local)

	/*
	 * And with the code, the address a phone opens with the code in it,
	 * as a link and as a picture (pairdoor.go): for the window alone, for
	 * the same reason.
	 */
	var pairing any

	if code != "" {
		door, why := s.doorState()

		pairing = map[string]any{
			"links":    pairLinks(pairAddresses(port), code),
			"door":     door,
			"door_why": why,
			"lasts":    int(pair.HowLongACodeLasts.Seconds()),
		}
	}

	ok(w, map[string]any{
		"pairing": pairing,
		"devices": s.paired.List(),
		"reach":   s.brain.Cfg.Reach,
		"open":    s.brain.Settings().OpenToNetwork(),

		// The code being offered right now, so the screen can keep showing it
		// and stop when it runs out.
		"code":       code,
		"code_until": codeUntil,
		"code_can":   can,

		// Where to go and what to check, for somebody holding a phone.
		"addresses":   homeFirst(pairAddresses(port), interfaceNames()),
		"fingerprint": pair.Fingerprint(certificate),
	})
}

// handleOfferCode puts a code on the screen for somebody to type into a device
// in the same room.
func (s *Server) handleOfferCode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Can string `json:"can"`
	}

	json.NewDecoder(r.Body).Decode(&body)

	code, until, err := s.paired.Offer(body.Can)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	/*
	 * A phone has to be able to reach the page that takes the code, so
	 * for as long as the code is on the screen the program answers on the
	 * network with that page and nothing else (pairdoor.go). When it
	 * cannot (the port is taken), the code is still good at this
	 * computer's own address, and the answer says why.
	 */
	if err := s.openDoor(); err != nil {
		s.log.Warn("could not answer on the network for a pairing code", "error", err)
	}

	s.settleDoorAt(until)

	door, why := s.doorState()

	ok(w, map[string]any{"code": code, "until": until, "for": HowLongToType(until), "door": door, "door_why": why})
}

// claimIsReadWithin is how long the body of a claim may take to arrive.
const claimIsReadWithin = 10 * time.Second

// pairAddresses is where a device is told to go; a variable so a test can
// say what this computer's addresses are.
var pairAddresses = pair.Addresses

// servesTheNetwork notes that the program answers on the network itself,
// because it was started open to it: no door is opened beside that.
func (s *Server) servesTheNetwork() {
	s.door.mu.Lock()
	s.door.served = true
	s.door.mu.Unlock()
}

// HowLongToType is the time left, in words, so a screen can say it rather than
// making somebody work out a clock difference.
func HowLongToType(until time.Time) string {
	left := time.Until(until).Round(time.Second)

	if left <= 0 {
		return "gone"
	}

	if left < time.Minute {
		return "under a minute"
	}

	return "about " + itoaMinutes(int(left.Minutes())) + " minutes"
}

func itoaMinutes(n int) string {
	switch n {
	case 0:
		return "0"
	case 1:
		return "1"
	case 2:
		return "2"
	case 3:
		return "3"
	default:
		return "several"
	}
}

func (s *Server) handleStopOffering(w http.ResponseWriter, r *http.Request) {
	s.paired.StopOffering()
	s.settleDoor()

	ok(w, map[string]any{"stopped": true})
}

/*
 * handleClaim is the one route a stranger may call.
 *
 * It is how a device stops being a stranger, so it cannot require being one
 * already. What protects it is that the code is short-lived, single-use, and
 * only exists while somebody is standing at the computer having asked for it —
 * and that a wrong guess spends it, so there is nothing to try repeatedly.
 *
 * A stranger elsewhere, that is. From this computer a wrong guess spends
 * nothing: since a wrong guess spends the code, one request from any
 * program here, repeated, kept every phone from ever being paired (a note
 * of the review of 1.2.0). Only a few wrong guesses from here are looked
 * at for one code, so that it cannot be guessed at either
 * (pair.AcceptHere); the right code typed at this computer's own address
 * pairs as before.
 *
 * "From this computer" is the loopback interface and also this computer's
 * own addresses on its networks: a program here reaches the network
 * listener by the machine's own address just as easily, and arrives
 * looking like a device elsewhere (found by the review of this change).
 *
 * What is left, and is said in the known limits: a device on a network the
 * assistant was opened to, paired or not, can still spend a code with a
 * wrong guess. Letting a code survive wrong guesses from the network would
 * trade that for a code that can be guessed at, the worse of the two.
 */
func (s *Server) handleClaim(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}

	/*
	 * This is the one route somebody not let in may post to, so what it
	 * reads is kept small and quick, and nothing is read from a page of
	 * another site: a browser says where a post began, and a post that
	 * began elsewhere (blind, from a page open on a device in the
	 * network) would otherwise spend the code on the screen.
	 */
	if !fromHere(r) {
		fail(w, http.StatusForbidden, "a device is paired from the assistant's own page")

		return
	}

	http.NewResponseController(w).SetReadDeadline(time.Now().Add(claimIsReadWithin))

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "unreadable request")

		return
	}

	accept := s.paired.Accept
	if s.whoIsAsking(r).Here || ownAddress(fromAddress(r)) {
		accept = s.paired.AcceptHere
	}

	device, token, err := accept(body.Code, body.Name, fromAddress(r))

	// The code was used or spent, or is as it was: the door for it is
	// looked at again either way (pairdoor.go).
	defer s.settleDoor()

	// With a word of its own, so that whoever reads the refusal can tell
	// it from a code that was spent.
	said := ""

	switch {
	case errors.Is(err, pair.ErrWrongHere):
		said = "That code is not right. The code on the screen still works: a guess from the computer the assistant runs on does not use it up, and only a few are looked at."
	case errors.Is(err, pair.ErrNoMoreHere):
		said = "Too many wrong codes came from the computer the assistant runs on, so no more are read from it, this one included. " +
			"Ask for a new code in the assistant's window. A device elsewhere can still use the code on the screen."
	}

	if said != "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]string{"error": said, "pair": "from this computer"})

		return
	}

	if err != nil {
		fail(w, http.StatusForbidden, err.Error())

		return
	}

	s.log.Info("a device was paired", "device", device.ID, "name", device.Name,
		"can", device.Can, "from", device.From)

	/*
	 * The token goes back as a cookie, and is never shown again.
	 *
	 * Strict, so a page on another site cannot make a request that carries it.
	 * Secure, because this only ever travels over TLS off the machine. And
	 * long-lived, because a device that has to be paired again every week is a
	 * device somebody stops pairing and starts working around.
	 */
	http.SetCookie(w, &http.Cookie{
		Name:     TokenCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
		Expires:  time.Now().AddDate(1, 0, 0),
	})

	// What it is connected to, and whether the computer answers it on the
	// network yet: the page says what is left to do (pairing.js).
	ok(w, map[string]any{
		"device": device.ID, "name": device.Name, "can": device.Can,
		"computer": thisComputersName(), "open": s.brain.Settings().OpenToNetwork(),
	})
}

// interfaceAddrs is this computer's addresses; a variable so a test can
// say what they are.
var interfaceAddrs = net.InterfaceAddrs

// ownAddress is whether host is one of this computer's own addresses on
// its networks: a connection from there was made on this computer.
func ownAddress(host string) bool {
	host = strings.Trim(host, "[]")

	// An address of the link itself comes with the name of the link
	// (fe80::1%eth0), which is not part of the address.
	if at := strings.IndexByte(host, '%'); at >= 0 {
		host = host[:at]
	}

	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}

	addresses, err := interfaceAddrs()
	if err != nil {
		return false
	}

	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.Equal(ip) {
			return true
		}
	}

	return false
}

// handleForgetDevice unpairs one. A phone left in a taxi is the case this
// exists for, so it takes effect at once rather than at the next restart.
func (s *Server) handleUnpair(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	/*
	 * "me" is the device that asks (the Settings screen on a phone,
	 * interface 2.0 step 9): taking itself away gives nobody anything, so
	 * any paired device may, whatever its rights (awayMayDo). At this
	 * computer there is no device to take away.
	 */
	if id == ThisDeviceID {
		who := s.whoIsAsking(r)

		if !who.Known {
			fail(w, http.StatusBadRequest, "This is the computer the assistant runs on, not a paired device.")

			return
		}

		id = who.Device.ID
	}

	if err := s.paired.Revoke(id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	/*
	 * And its way in from outside goes with it.
	 *
	 * A phone left in a taxi is the case all of this exists for, and a device
	 * unpaired but still holding a tunnel key would still be able to reach the
	 * home network — where it would find a locked door, but a locked door is
	 * not what somebody unpairing a lost phone is asking for.
	 */
	if t, err := tunnel.Load(s.brain.Root); err == nil && t.Remove(id) {
		if err := t.Save(s.brain.Root); err != nil {
			s.log.Warn("could not take away a device's way in", "device", id, "error", err)
		} else {
			s.log.Info("a device's way in from outside was removed too", "device", id)
		}
	}

	s.log.Info("a device was unpaired", "device", id)

	ok(w, map[string]any{"forgotten": id})
}

/*
 * handleReach opens or closes the door.
 *
 * Refused unless something is already paired, and that is not fussiness: a
 * door opened for nobody is all of the risk and none of the point, and turning
 * the setting on before pairing anything is exactly the order somebody would
 * naturally do it in.
 *
 * It takes effect on the next start rather than at once, because the listener
 * is bound. Said plainly in the answer rather than left to be discovered.
 */
func (s *Server) handleReach(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reach string `json:"reach"`
	}

	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "unreadable request")

		return
	}

	wanted := config.ReachHere

	if body.Reach == config.ReachNetwork {
		if !s.paired.Any() {
			fail(w, http.StatusBadRequest,
				"pair a device first: opening this for nobody is all of the risk and "+
					"none of the point")

			return
		}

		wanted = config.ReachNetwork
	}

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.Reach = wanted }); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	s.log.Info("how far the assistant answers was changed", "reach", wanted)

	/*
	 * At once where it can be (pairdoor.go). Closing is at once always:
	 * the guard refuses everything from elsewhere from this moment, and
	 * the door this server opened is shut. Opening is at once when the
	 * door opens; a program started open keeps the listener it has.
	 */
	now := true
	said := "It answers only on this computer from now on."

	if wanted == config.ReachNetwork {
		said = "Paired devices on your network can reach it now. Nothing else can."

		if err := s.openDoor(); err != nil {
			s.log.Warn("could not answer on the network yet", "error", err)

			now = false
			said = "From the next time it starts, paired devices on your network can reach " +
				"it. Nothing else can."
		}
	} else {
		s.settleDoor()
	}

	ok(w, map[string]any{"reach": wanted, "said": said, "now": now})
}
