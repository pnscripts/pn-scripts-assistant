package server

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/qr"
)

/*
 * The door a first phone comes in by (pairdoor.go), and the link the
 * window draws as a QR code.
 *
 * A phone is 192.168.1.9 here, the window is this computer with the key,
 * and the door is bound on loopback so that no test listens on a network.
 */

const aPhone = "192.168.1.9:4000"

// tell makes one request with a body and says what happened.
func tell(s *Server, method, path, from, body string, set func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = from
	r.Host = "127.0.0.1:8896"

	if strings.HasPrefix(from, "192.168.") {
		r.Host = "192.168.1.4:8897"
	}

	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}

	if set != nil {
		set(r)
	}

	w := httptest.NewRecorder()

	s.Handler().ServeHTTP(w, r)

	return w
}

// doorOnLoopback has the door bound on this computer only, counts how
// often it was opened, and fails it when told to.
func doorOnLoopback(t *testing.T) (opened *int, fail *error) {
	t.Helper()

	was := listenForDoor
	count, failing := 0, error(nil)

	listenForDoor = func(string, *tls.Certificate) (net.Listener, error) {
		if failing != nil {
			return nil, failing
		}

		count++

		return net.Listen("tcp", "127.0.0.1:0")
	}

	t.Cleanup(func() { listenForDoor = was })

	return &count, &failing
}

func offerFromTheWindow(t *testing.T, s *Server) map[string]any {
	t.Helper()

	w := tell(s, "POST", "/api/pair/offer", "127.0.0.1:5555", `{"can":"limited"}`, windowKey)
	if w.Code != http.StatusOK {
		t.Fatalf("the window was refused a code: %d %s", w.Code, w.Body)
	}

	var out map[string]any

	json.Unmarshal(w.Body.Bytes(), &out)

	t.Cleanup(s.shutDoor)

	return out
}

func TestAFirstPhoneReachesOnlyThePairingPageWhileACodeIsOnTheScreen(t *testing.T) {
	opened, _ := doorOnLoopback(t)
	s := plain(t, config.ReachHere)

	// Nothing is on the screen: a phone is answered nothing, as before.
	for _, path := range []string{"/", "/js/pairing.js", "/api/status"} {
		if w := tell(s, "GET", path, aPhone, "", nil); w.Code != http.StatusForbidden {
			t.Errorf("with no code on the screen a phone got %s (%d)", path, w.Code)
		}
	}

	if w := tell(s, "POST", "/api/pair/claim", aPhone, `{"code":"AAAAAA"}`, nil); w.Code != http.StatusForbidden {
		t.Errorf("with no code on the screen a claim was read (%d)", w.Code)
	}

	if state, _ := s.doorState(); state != "shut" || *opened != 0 {
		t.Fatalf("the door is %q before any code was asked for (opened %d times)", state, *opened)
	}

	out := offerFromTheWindow(t, s)

	if out["door"] != "open" || *opened != 1 {
		t.Fatalf("asking for a code did not open the door: %v (opened %d times)", out, *opened)
	}

	// The page that asks for the code, and what it is made of.
	for _, path := range []string{"/", "/js/pairing.js", "/js/i18n.js", "/css/console.css", "/health"} {
		if w := tell(s, "GET", path, aPhone, "", nil); w.Code != http.StatusOK {
			t.Errorf("with a code on the screen a phone was refused %s (%d)", path, w.Code)
		}
	}

	// And nothing behind it: told it is not paired, which is what the
	// page shows the pairing screen for.
	for _, ask := range [][2]string{
		{"GET", "/api/status"}, {"GET", "/api/paired"}, {"GET", "/api/memory/facts"}, {"GET", "/api/conversations"},
		{"GET", "/api/preferences"}, {"POST", "/api/chat"}, {"POST", "/api/pair/offer"}, {"POST", "/api/reach"},
		{"POST", "/api/pair/stop"}, {"POST", "/api/desk/enter"},
	} {
		w := tell(s, ask[0], ask[1], aPhone, `{}`, nil)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("with a code on the screen a phone that is not paired got %s %s (%d %s)", ask[0], ask[1], w.Code, w.Body)
		}
	}

	// A wrong code from elsewhere spends the code, as it always did, and
	// with the code gone the door is shut.
	if w := tell(s, "POST", "/api/pair/claim", aPhone, `{"code":"AAAAAA","name":"x"}`, nil); w.Code != http.StatusForbidden {
		t.Fatalf("a wrong code was taken (%d)", w.Code)
	}

	if code, _, _ := s.paired.Waiting(); code != "" {
		t.Error("a wrong code from elsewhere left the code on offer")
	}

	if state, _ := s.doorState(); state != "shut" {
		t.Errorf("the door is %q after the code was spent", state)
	}

	if w := tell(s, "GET", "/", aPhone, "", nil); w.Code != http.StatusForbidden {
		t.Errorf("after the code was spent a phone still got the page (%d)", w.Code)
	}
}

func TestTheRightCodeFromAPhonePairsItAndTheDoorShuts(t *testing.T) {
	doorOnLoopback(t)
	s := plain(t, config.ReachHere)

	code := offerFromTheWindow(t, s)["code"].(string)

	w := tell(s, "POST", "/api/pair/claim", aPhone, `{"code":"`+code+`","name":"My phone"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("the right code was refused: %d %s", w.Code, w.Body)
	}

	var got struct {
		Device   string `json:"device"`
		Name     string `json:"name"`
		Can      string `json:"can"`
		Computer string `json:"computer"`
		Open     *bool  `json:"open"`
	}

	json.Unmarshal(w.Body.Bytes(), &got)

	if got.Device == "" || got.Name != "My phone" || got.Can != pair.Limited {
		t.Errorf("the phone was told %+v", got)
	}

	// It is told what it is connected to, and that the computer does not
	// answer it on the network yet.
	if got.Computer != thisComputersName() || got.Open == nil || *got.Open {
		t.Errorf("the phone was told computer %q, open %v", got.Computer, got.Open)
	}

	var token string

	for _, c := range w.Result().Cookies() {
		if c.Name == TokenCookie {
			token = c.Value

			if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				t.Errorf("the token's cookie is not kept as it was: %+v", c)
			}
		}
	}

	if token == "" {
		t.Fatal("no token came back")
	}

	if state, _ := s.doorState(); state != "shut" {
		t.Errorf("the door is %q after the phone was paired", state)
	}

	// Paired is not let in: the network was not allowed. The phone is
	// told so in a way its page can tell from "not paired".
	carry := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	w = tell(s, "GET", "/api/status", aPhone, "", carry)

	var refused struct {
		Reach string `json:"reach"`
	}

	json.Unmarshal(w.Body.Bytes(), &refused)

	if w.Code != http.StatusForbidden {
		t.Errorf("a paired phone was answered before the network was allowed (%d)", w.Code)
	}

	// With another code on the screen the paired phone is still not let
	// in, and is told why in words its page knows.
	offerFromTheWindow(t, s)

	w = tell(s, "GET", "/api/status", aPhone, "", carry)

	json.Unmarshal(w.Body.Bytes(), &refused)

	if w.Code != http.StatusForbidden || refused.Reach != "here" {
		t.Errorf("a paired phone, a code on the screen, the network not allowed: %d %s", w.Code, w.Body)
	}

	for _, path := range []string{"/api/chat", "/api/paired", "/api/memory/facts"} {
		if w := tell(s, "GET", path, aPhone, "", carry); w.Code != http.StatusForbidden {
			t.Errorf("a paired phone got %s before the network was allowed (%d)", path, w.Code)
		}
	}
}

func TestACodeTakenBackShutsTheDoor(t *testing.T) {
	doorOnLoopback(t)
	s := plain(t, config.ReachHere)

	offerFromTheWindow(t, s)

	s.door.mu.Lock()
	watched := s.door.timer != nil
	s.door.mu.Unlock()

	if !watched {
		t.Error("nothing looks at the door again when the code runs out")
	}

	if w := tell(s, "POST", "/api/pair/stop", "127.0.0.1:5555", `{}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("the window could not take the code back (%d)", w.Code)
	}

	if state, _ := s.doorState(); state != "shut" {
		t.Errorf("the door is %q after the code was taken back", state)
	}

	// A code that ran out: nothing is on offer, and looking again shuts it.
	offerFromTheWindow(t, s)
	s.paired.StopOffering()
	s.settleDoor()

	if state, _ := s.doorState(); state != "shut" {
		t.Errorf("the door is %q after the code ran out", state)
	}
}

func TestAllowingTheNetworkTakesEffectAtOnce(t *testing.T) {
	opened, _ := doorOnLoopback(t)
	s := plain(t, config.ReachHere)

	// Still refused for nobody: a device first.
	if w := tell(s, "POST", "/api/reach", "127.0.0.1:5555", `{"reach":"network"}`, windowKey); w.Code != http.StatusBadRequest {
		t.Fatalf("the network was allowed with nothing paired (%d)", w.Code)
	}

	code, _, _ := s.paired.Offer(pair.Limited)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")
	carry := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	if w := tell(s, "GET", "/api/status", aPhone, "", carry); w.Code != http.StatusForbidden {
		t.Fatalf("a paired phone was answered before the network was allowed (%d)", w.Code)
	}

	w := tell(s, "POST", "/api/reach", "127.0.0.1:5555", `{"reach":"network"}`, windowKey)

	var said struct {
		Reach string `json:"reach"`
		Now   bool   `json:"now"`
	}

	json.Unmarshal(w.Body.Bytes(), &said)

	if w.Code != http.StatusOK || said.Reach != config.ReachNetwork || !said.Now {
		t.Fatalf("allowing the network: %d %s", w.Code, w.Body)
	}

	if state, _ := s.doorState(); state != "open" || *opened != 1 {
		t.Fatalf("the door is %q after the network was allowed", state)
	}

	t.Cleanup(s.shutDoor)

	if w := tell(s, "GET", "/api/status", aPhone, "", carry); w.Code != http.StatusOK {
		t.Errorf("a paired phone was refused after the network was allowed (%d %s)", w.Code, w.Body)
	}

	// A code used or run out does not shut a door the setting holds open.
	s.settleDoor()

	if state, _ := s.doorState(); state != "open" {
		t.Errorf("the door is %q although the network is allowed", state)
	}

	// And back: refused at once, and the door shut.
	w = tell(s, "POST", "/api/reach", "127.0.0.1:5555", `{"reach":"here"}`, windowKey)

	json.Unmarshal(w.Body.Bytes(), &said)

	if w.Code != http.StatusOK || said.Reach != config.ReachHere || !said.Now {
		t.Fatalf("closing the network: %d %s", w.Code, w.Body)
	}

	if state, _ := s.doorState(); state != "shut" {
		t.Errorf("the door is %q after the network was closed", state)
	}

	if w := tell(s, "GET", "/api/status", aPhone, "", carry); w.Code != http.StatusForbidden {
		t.Errorf("a paired phone was answered after the network was closed (%d)", w.Code)
	}
}

func TestAProgramStartedOpenNeedsNoDoor(t *testing.T) {
	opened, _ := doorOnLoopback(t)
	s := plain(t, config.ReachNetwork)

	s.servesTheNetwork()

	if out := offerFromTheWindow(t, s); out["door"] != "always" || *opened != 0 {
		t.Errorf("a program that answers on the network already opened a second door: %v (%d)", out, *opened)
	}
}

func TestACodeIsStillGivenWhenTheDoorCannotOpen(t *testing.T) {
	_, failing := doorOnLoopback(t)
	*failing = errors.New("the port is taken")

	s := plain(t, config.ReachHere)

	out := offerFromTheWindow(t, s)

	if out["code"] == "" || out["door"] != "shut" || !strings.Contains(out["door_why"].(string), "the port is taken") {
		t.Fatalf("a door that could not open: %v", out)
	}

	// Nothing is answered for a network that nothing listens on.
	if s.pairingOnly() {
		t.Error("strangers would be answered through a door that is shut")
	}

	if w := tell(s, "GET", "/", aPhone, "", nil); w.Code != http.StatusForbidden {
		t.Errorf("a phone got the page through a door that is shut (%d)", w.Code)
	}
}

func TestTheWindowIsGivenTheLinkAndItsPicture(t *testing.T) {
	doorOnLoopback(t)

	was := pairAddresses
	pairAddresses = func(port string) []string {
		return []string{"https://172.17.0.1:" + port, "https://192.168.1.4:" + port}
	}

	t.Cleanup(func() { pairAddresses = was })

	s := plain(t, config.ReachHere)
	code := offerFromTheWindow(t, s)["code"].(string)

	type answer struct {
		Code    string `json:"code"`
		Pairing *struct {
			Links []PairLink `json:"links"`
			Door  string     `json:"door"`
			Lasts int        `json:"lasts"`
		} `json:"pairing"`
	}

	read := func(from string, set func(*http.Request)) answer {
		var out answer

		w := tell(s, "GET", "/api/paired", from, "", set)
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%v: %s", err, w.Body)
		}

		return out
	}

	got := read("127.0.0.1:5555", windowKey)

	if got.Code != code || got.Pairing == nil || len(got.Pairing.Links) != 2 {
		t.Fatalf("the window was given %+v", got)
	}

	if got.Pairing.Door != "open" || got.Pairing.Lasts != int(pair.HowLongACodeLasts.Seconds()) {
		t.Errorf("the window was told door %q, lasting %d s", got.Pairing.Door, got.Pairing.Lasts)
	}

	// The home network's address first, the containers' after it.
	first := got.Pairing.Links[0]
	port := s.networkPort()

	if first.Address != "https://192.168.1.4:"+port || got.Pairing.Links[1].Address != "https://172.17.0.1:"+port {
		t.Errorf("the addresses came as %q, %q", first.Address, got.Pairing.Links[1].Address)
	}

	// The code is after the "#" and nowhere before it: it is in no
	// request a phone makes.
	if first.Link != first.Address+"/#pair="+code {
		t.Errorf("the link is %q", first.Link)
	}

	if before, _, _ := strings.Cut(first.Link, "#"); strings.Contains(before, code) || strings.Contains(before, "?") {
		t.Errorf("the code is in what a phone sends: %q", before)
	}

	drawn, err := qr.Encode(first.Link)
	if err != nil || strings.Join(first.Rows, "\n") != strings.Join(drawn.Rows(), "\n") {
		t.Errorf("the picture is not the link's (%v)", err)
	}

	// Nobody but the window is given the code, the link or the picture.
	if got := read("127.0.0.1:5555", nil); got.Code != "" || got.Pairing != nil {
		t.Errorf("a program on this computer was given %+v", got)
	}

	// With no code on the screen there is nothing to draw.
	tell(s, "POST", "/api/pair/stop", "127.0.0.1:5555", `{}`, windowKey)

	if got := read("127.0.0.1:5555", windowKey); got.Code != "" || got.Pairing != nil {
		t.Errorf("with no code on the screen the window was given %+v", got)
	}
}

func TestTheHomeNetworkComesFirst(t *testing.T) {
	got := homeFirst([]string{"https://8.8.8.8:1", "https://172.17.0.1:1", "https://10.0.0.5:1", "https://172.32.0.1:1", "https://192.168.1.4:1"})
	want := "https://192.168.1.4:1 https://10.0.0.5:1 https://172.17.0.1:1 https://8.8.8.8:1 https://172.32.0.1:1"

	if strings.Join(got, " ") != want {
		t.Errorf("the order is %v", got)
	}
}

// A claim through this computer's own address still works as it did: a
// wrong guess from here spends nothing and leaves the door as it is.
func TestAWrongGuessFromThisComputerLeavesTheDoorOpen(t *testing.T) {
	doorOnLoopback(t)
	s := plain(t, config.ReachHere)

	offerFromTheWindow(t, s)

	if w := tell(s, "POST", "/api/pair/claim", "127.0.0.1:5555", `{"code":"AAAAAA"}`, nil); w.Code != http.StatusForbidden {
		t.Fatalf("a wrong code from here was taken (%d)", w.Code)
	}

	if code, _, _ := s.paired.Waiting(); code == "" {
		t.Error("a wrong guess from this computer spent the code")
	}

	if state, _ := s.doorState(); state != "open" {
		t.Errorf("the door is %q after a wrong guess from this computer", state)
	}
}
