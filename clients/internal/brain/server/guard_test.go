package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tunnel"
)

// plain builds a server exactly as the program does, with nothing replaced.
func plain(t *testing.T, reach string) *Server {
	t.Helper()

	root := t.TempDir()

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	cfg := config.Default()
	cfg.Reach = reach

	agreedTo(t, root)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(brain.New(db, cfg, root, filepath.Join(root, "brain.sqlite"), logger), logger)
}

/*
 * guarded is the same server with a handler that records whether anything got
 * past the door, so a test can tell "refused" from "allowed and then failed
 * for its own reasons".
 */
func guarded(t *testing.T, reach string) (*Server, *bool) {
	t.Helper()

	s := plain(t, reach)

	got := false

	s.through = s.Guard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { got = true }))

	return s, &got
}

// ask makes one request and says what happened.
func ask(s *Server, method, path, from string, set func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.RemoteAddr = from

	// What a browser on this machine actually sends. httptest's default is
	// example.com, which is a name pointed at this computer — refused on
	// purpose, and not what these tests are about.
	r.Host = "127.0.0.1:8896"

	if set != nil {
		set(r)
	}

	w := httptest.NewRecorder()

	s.through.ServeHTTP(w, r)

	return w
}

/*
 * A request from this machine is not a trust decision.
 *
 * Nothing outside this computer can put a packet on the loopback interface, so
 * a request that arrived on it came from here. That was the whole of the
 * security model for the life of this program, and it stays true.
 */
func TestThisMachineIsAlwaysLetIn(t *testing.T) {
	for _, reach := range []string{config.ReachHere, config.ReachNetwork} {
		s, got := guarded(t, reach)

		for _, from := range []string{"127.0.0.1:5555", "[::1]:5555"} {
			*got = false

			if w := ask(s, "POST", "/api/settings", from, nil); w.Code != 200 || !*got {
				t.Errorf("reach %s, from %s: the computer itself was refused (%d)", reach, from, w.Code)
			}
		}
	}
}

/*
 * A stranger is refused everything that is not the way in.
 *
 * The memory, the mail, the files and the ability to run a command are behind
 * this. Before it, they were behind nothing but the loopback interface — which
 * was enough only for as long as that was the only way to reach them.
 */
func TestAStrangerIsRefused(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	for _, path := range []string{
		"/api/chat", "/api/knowledge", "/api/search", "/api/settings",
		"/api/approvals", "/api/mail", "/api/tasks", "/api/paired",
	} {
		*got = false

		w := ask(s, "GET", path, "192.168.1.55:4000", nil)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s answered a stranger with %d", path, w.Code)
		}

		if *got {
			t.Errorf("%s was reached by a stranger", path)
		}
	}
}

/*
 * And refused even harder when nothing has been opened up.
 *
 * It should not be possible to arrive here at all — the listener refuses to
 * bind anywhere but loopback unless reach is on — so this is the second of two
 * locks. Belt and braces on the one thing in this program where being wrong
 * cannot be taken back.
 */
func TestWithTheDoorShutNothingFromOutsideIsEvenConsidered(t *testing.T) {
	s, got := guarded(t, config.ReachHere)

	code, _, _ := s.paired.Offer(pair.Full)
	_, token, err := s.paired.Accept(code, "a paired laptop", "192.168.1.9")
	if err != nil {
		t.Fatal(err)
	}

	// Paired, and still refused, because the door is shut.
	w := ask(s, "GET", "/api/chat", "192.168.1.9:4000", func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
	})

	if w.Code != http.StatusForbidden {
		t.Errorf("a paired device was answered with %d while the door was shut", w.Code)
	}

	if *got {
		t.Error("it got through while the door was shut")
	}
}

// A paired device gets in, by cookie or by header, because a browser has one
// and everything else has the other.
func TestAPairedDeviceIsLetIn(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(code, "laptop", "192.168.1.9")

	for _, how := range []struct {
		name string
		set  func(*http.Request)
	}{
		{"header", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }},
		{"cookie", func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: TokenCookie, Value: token})
		}},
	} {
		*got = false

		if w := ask(s, "GET", "/api/chat", "192.168.1.9:4000", how.set); w.Code != 200 || !*got {
			t.Errorf("by %s: a paired device was refused (%d)", how.name, w.Code)
		}
	}
}

/*
 * A device away from the computer can talk to it and watch it, and cannot make
 * the decisions.
 *
 * The line is one question: may this approve what the assistant wants to do? A
 * phone on a train is a fine place to ask it something and a poor place to
 * approve it deleting files — and somebody who loses that phone should not
 * have lost the gate with it.
 */
func TestDecisionsStayAtTheDesk(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Limited)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")

	carry := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	// It can do the things it is for.
	for _, path := range []string{"/api/chat", "/api/tasks", "/api/knowledge", "/api/status",
		"/api/integrations", "/api/packages", "/api/proposals", "/api/inspect"} {
		*got = false

		if w := ask(s, "GET", path, "192.168.1.9:4000", carry); w.Code != 200 {
			t.Errorf("a limited device was refused %s (%d)", path, w.Code)
		}
	}

	// And not the ones that decide.
	for _, path := range []string{
		"/api/approvals/3/approve", "/api/permissions/decide", "/api/settings",
		"/api/protection", "/api/privacy", "/api/reach", "/api/pair/offer",
		"/api/paired/abc", "/api/places", "/api/parts/install", "/api/models/use",
		"/api/organisation/hire/4/confirm", "/api/provision/install", "/api/projects/propose",
		"/api/projects/7/start", "/api/integrations/memory/activate", "/api/integrations/own",
		"/api/integrations/memory/secret", "/api/integrations/import",
	} {
		*got = false

		w := ask(s, "POST", path, "192.168.1.9:4000", carry)

		if w.Code != http.StatusForbidden {
			t.Errorf("a limited device was allowed %s (%d)", path, w.Code)
		}

		if *got {
			t.Errorf("a limited device reached %s", path)
		}
	}
}

/*
 * Reading is fine from a phone; changing these is not.
 *
 * Found by the 1.0 security review: a limited device could point the mailbox
 * at another server (the saved password went with the next mail check), write
 * files, read files into the brain by their path here, and start unattended
 * goal work. Reading the same things stays allowed.
 */
func TestChangesThatAreDecisionsStayAtTheDesk(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Limited)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")

	carry := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	for _, path := range []string{"/api/mail", "/api/mail/drafts", "/api/goals", "/api/skills", "/api/rules", "/api/programs"} {
		*got = false

		if w := ask(s, "GET", path, "192.168.1.9:4000", carry); w.Code != 200 {
			t.Errorf("a limited device could not read %s (%d)", path, w.Code)
		}
	}

	for _, path := range []string{
		"/api/mail", "/api/mail/drafts/3", "/api/mail/drafts/3/discard", "/api/tables/save",
		"/api/forms/fill", "/api/forms/fields", "/api/books/import", "/api/books/pack", "/api/diary/import",
		"/api/goals", "/api/goals/2/work", "/api/skills", "/api/skills/reload",
		"/api/providers/connect", "/api/devices/connect", "/api/tunnel", "/api/copies",
		"/api/desktop", "/api/organisation/agents/x/state", "/api/upkeep/self", "/api/upkeep/notice",
		"/api/rules", "/api/rules/3", "/api/rules/3/decide", "/api/rules/3/switch", "/api/machine/care/stop", "/api/machine/care/watch",
		"/api/terms", "/api/programs/permit", "/api/programs/resume",
		"/api/outside/allow", "/api/outside/ask",
		"/api/outside/actions", "/api/outside/actions/remove", "/api/outside/connect",
		"/api/lessons/3/accept",
		"/api/signin/files/begin", "/api/signin/files/open", "/api/signin/files/out",
	} {
		*got = false

		w := ask(s, "POST", path, "192.168.1.9:4000", carry)

		if w.Code != http.StatusForbidden || *got {
			t.Errorf("a limited device was allowed to post to %s (%d)", path, w.Code)
		}
	}

	/*
	 * The actions other programs may run and the plans for connecting one
	 * are for the computer they are about, whatever a device's rights: an
	 * action is a command of this computer, a plan names its files. A
	 * device paired with every right neither reads nor writes them.
	 */
	full, _, _ := s.paired.Offer(pair.Full)
	_, all, _ := s.paired.Accept(full, "tablet", "192.168.1.10")

	everyRight := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+all) }

	for _, c := range [][2]string{
		{"GET", "/api/outside/actions"}, {"POST", "/api/outside/actions"}, {"POST", "/api/outside/actions/remove"},
		{"GET", "/api/outside/connect"}, {"POST", "/api/outside/connect"},
	} {
		*got = false

		if w := ask(s, c[0], c[1], "192.168.1.10:4000", everyRight); w.Code != http.StatusForbidden || *got {
			t.Errorf("a device elsewhere with every right reached %s %s (%d)", c[0], c[1], w.Code)
		}
	}

	/*
	 * Stopping every use of other programs takes something away, so a phone
	 * may press it (somebody away from the desk is who most needs it);
	 * starting again is a decision and stays at the desk, above.
	 */
	*got = false
	if w := ask(s, "POST", "/api/programs/stop", "192.168.1.9:4000", carry); w.Code != 200 || !*got {
		t.Errorf("a limited device could not stop the use of other programs (%d)", w.Code)
	}

	// Talking stays a phone's to do.
	*got = false
	if w := ask(s, "POST", "/api/chat", "192.168.1.9:4000", carry); w.Code != 200 || !*got {
		t.Errorf("a limited device could not talk (%d)", w.Code)
	}
}

/*
 * Claiming a code is the one route a stranger may call.
 *
 * It has to be: it is how a device stops being a stranger. What protects it is
 * that the code is short-lived, single-use, and only exists while somebody is
 * standing at the computer having asked for one.
 */
func TestOnlyTheWayInIsOpenToStrangers(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	*got = false

	if w := ask(s, "POST", "/api/pair/claim", "192.168.1.55:4000", nil); w.Code != 200 || !*got {
		t.Errorf("a stranger could not reach the way in (%d)", w.Code)
	}

	// The page and its assets, too, or a device with no token cannot load the
	// screen that asks for the code.
	for _, path := range []string{"/", "/js/console.js", "/health"} {
		*got = false

		if w := ask(s, "GET", path, "192.168.1.55:4000", nil); w.Code != 200 || !*got {
			t.Errorf("a stranger could not load %s (%d)", path, w.Code)
		}
	}
}

/*
 * A page on another site cannot drive this with a device's own cookie.
 *
 * SameSite keeps a browser from sending it at all; this is the belt to that
 * brace, because a browser that gets it wrong should not be the only thing
 * between somebody's assistant and a page they happened to open.
 */
func TestAPageSomewhereElseCannotDriveIt(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(code, "laptop", "192.168.1.9")

	*got = false

	w := ask(s, "POST", "/api/chat", "192.168.1.9:4000", func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: TokenCookie, Value: token})
		r.Header.Set("Origin", "https://somewhere-else.example")
	})

	if w.Code != http.StatusForbidden {
		t.Errorf("a page on another site drove it (%d)", w.Code)
	}

	if *got {
		t.Error("a request from another site got through")
	}

	// The assistant's own page is fine.
	*got = false

	w = ask(s, "POST", "/api/chat", "192.168.1.9:4000", func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: TokenCookie, Value: token})
		r.Host = "192.168.1.4:8790"
		r.Header.Set("Origin", "https://192.168.1.4:8790")
	})

	if w.Code != 200 || !*got {
		t.Errorf("its own page was refused (%d)", w.Code)
	}
}

/*
 * A header claiming to be this machine is not this machine.
 *
 * X-Forwarded-For and everything like it is written by whoever sent the
 * request. Consulting one would let anybody be the computer by saying so,
 * which is the whole of the door gone for the sake of one convenience.
 */
func TestSayingYouAreThisMachineDoesNotMakeYouIt(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	*got = false

	w := ask(s, "GET", "/api/knowledge", "192.168.1.55:4000", func(r *http.Request) {
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		r.Header.Set("X-Real-IP", "127.0.0.1")
	})

	if w.Code != http.StatusUnauthorized {
		t.Errorf("a header claiming to be loopback was believed (%d)", w.Code)
	}

	if *got {
		t.Error("it got in by claiming to be this machine")
	}
}

/*
 * The guard is in the path that actually runs.
 *
 * It was not. Serve mounted the bare mux, so every route answered with no
 * check at all — correct for as long as the listener could only be loopback,
 * and a hole the moment it could not. The guard existed, was tested, and was
 * simply never called, which no test of the guard itself could ever have
 * found.
 */
func TestTheGuardIsInThePathThatRuns(t *testing.T) {
	// Nothing replaced: the real mux, behind the real door, the way Serve
	// mounts it.
	s := plain(t, config.ReachNetwork)

	mounted := s.Handler()

	r := httptest.NewRequest("GET", "/api/knowledge", nil)
	r.RemoteAddr = "192.168.1.55:4000"

	w := httptest.NewRecorder()
	mounted.ServeHTTP(w, r)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("a stranger reached %s through the handler Serve mounts (%d)",
			r.URL.Path, w.Code)
	}
}

/*
 * Unpairing a device takes its way in from outside with it.
 *
 * A phone left in a taxi is the case all of this exists for. Unpaired but
 * still holding a tunnel key, it would still reach the home network — where it
 * would find a locked door, which is not what somebody unpairing a lost phone
 * is asking for.
 */
func TestUnpairingTakesTheTunnelKeyToo(t *testing.T) {
	s := plain(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Full)

	device, _, err := s.paired.Accept(code, "the phone in the taxi", "192.168.1.9")
	if err != nil {
		t.Fatal(err)
	}

	tun, _ := tunnel.Load(s.brain.Root)
	tun.Start()
	tun.Endpoint = "home.example.net"

	if _, err := tun.Add(device.ID, device.Name); err != nil {
		t.Fatal(err)
	}

	if err := tun.Save(s.brain.Root); err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest("DELETE", "/api/paired/"+device.ID, nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Host = "127.0.0.1:8896" // what a browser here sends; see ask
	r.SetPathValue("id", device.ID)

	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)

	if w.Code != 200 {
		t.Fatalf("unpairing answered %d", w.Code)
	}

	after, _ := tunnel.Load(s.brain.Root)

	if _, still := after.Peer(device.ID); still {
		t.Error("the lost phone still has a way into the home network")
	}
}

/*
 * A page on another site cannot drive this, even though the browser running
 * it is on this machine.
 *
 * Demonstrated against the real program before this rule existed: a POST to
 * /api/desktop carrying "Origin: http://evil.test" and a form's content type
 * — the kind of request any page may send across origins without asking the
 * browser's permission first — took the program out of the applications menu.
 * Being on the computer is not the same as being the assistant's own page.
 */
func TestAPageOnAnotherSiteCannotChangeAnything(t *testing.T) {
	s, got := guarded(t, config.ReachHere)

	*got = false

	w := ask(s, "POST", "/api/settings", "127.0.0.1:5555", func(r *http.Request) {
		r.Header.Set("Origin", "http://evil.test")
		r.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	})

	if w.Code != http.StatusForbidden || *got {
		t.Errorf("a request from another site was allowed (%d, reached the handler: %v)", w.Code, *got)
	}

	// The assistant's own page, which says the same host it asked, is fine.
	*got = false

	w = ask(s, "POST", "/api/settings", "127.0.0.1:5555", func(r *http.Request) {
		r.Header.Set("Origin", "http://127.0.0.1:8896")
	})

	if w.Code != 200 || !*got {
		t.Errorf("the assistant's own page was refused (%d)", w.Code)
	}

	// And a program, which sends no Origin at all, is not a browser.
	*got = false

	if w := ask(s, "POST", "/api/settings", "127.0.0.1:5555", nil); w.Code != 200 || !*got {
		t.Errorf("a command-line request was refused (%d)", w.Code)
	}
}

/*
 * A name that somebody pointed at this computer is not this computer.
 *
 * Anyone may make their own domain resolve to 127.0.0.1. The browser then
 * treats the assistant as that site's own origin — every answer readable by
 * the page, no Origin header to catch it, nothing between a web page and the
 * whole memory. The name in the request is the part a page cannot choose: a
 * browser sends the name it was given.
 */
func TestANamePointedAtThisComputerIsRefused(t *testing.T) {
	s, got := guarded(t, config.ReachHere)

	for _, host := range []string{"evil.test:8896", "assistant.example.com", "brain.local:8896"} {
		*got = false

		// A read, not a change: reading everything is the point of the attack.
		w := ask(s, "GET", "/api/status", "127.0.0.1:5555", func(r *http.Request) {
			r.Host = host
		})

		if w.Code != http.StatusForbidden || *got {
			t.Errorf("%s was answered (%d, reached the handler: %v)", host, w.Code, *got)
		}
	}

	for _, host := range []string{"127.0.0.1:8896", "localhost:8896", "[::1]:8896", "127.0.0.1"} {
		*got = false

		if w := ask(s, "GET", "/api/status", "127.0.0.1:5555", func(r *http.Request) {
			r.Host = host
		}); w.Code != 200 || !*got {
			t.Errorf("%s was refused (%d)", host, w.Code)
		}
	}
}

// No API answer is kept by the window's HTTP cache, which is not sealed (found
// by the 1.0 security review). The page's own files may still be cached.
func TestAnswersAreNotCached(t *testing.T) {
	s, _ := guarded(t, config.ReachHere)

	if w := ask(s, "GET", "/api/conversations", "127.0.0.1:5000", nil); w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("an API answer may be cached: %q", w.Header().Get("Cache-Control"))
	}

	if w := ask(s, "GET", "/js/console.js", "127.0.0.1:5000", nil); w.Header().Get("Cache-Control") == "no-store" {
		t.Error("the page's own files were kept out of the cache too")
	}
}

/*
 * The door other programs ask through is for programs on this computer. A
 * paired device elsewhere, even one with every right, is not "another
 * program on this computer": what it asked would be on the record under
 * whatever name it chose.
 */
func TestOnlyThisComputerAsksAsAnotherProgram(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(code, "laptop", "192.168.1.9")

	carry := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	*got = false

	if w := ask(s, "POST", "/api/outside/ask", "192.168.1.9:4000", carry); w.Code != http.StatusForbidden || *got {
		t.Errorf("a device elsewhere asked as another program (%d)", w.Code)
	}

	// Nor does it decide what other programs may ask: that switch is set
	// at this computer, whatever a device's rights.
	*got = false

	if w := ask(s, "POST", "/api/outside/allow", "192.168.1.9:4000", carry); w.Code != http.StatusForbidden || *got {
		t.Errorf("a device elsewhere set what other programs may ask (%d)", w.Code)
	}

	// It may see how the switch stands.
	*got = false

	if w := ask(s, "GET", "/api/outside", "192.168.1.9:4000", carry); w.Code != 200 || !*got {
		t.Errorf("a device with every right could not see the switch (%d)", w.Code)
	}

	// And from this computer both are open: the door to any program, the
	// switch to the assistant's own window (desk.go), which carries its key.
	*got = false

	if w := ask(s, "POST", "/api/outside/ask", "127.0.0.1:5000", nil); w.Code != 200 || !*got {
		t.Errorf("this computer could not post to /api/outside/ask (%d)", w.Code)
	}

	*got = false

	window := func(r *http.Request) { r.Header.Set(DeskHeader, testDeskKey) }

	if w := ask(s, "POST", "/api/outside/allow", "127.0.0.1:5000", window); w.Code != 200 || !*got {
		t.Errorf("the window on this computer could not post to /api/outside/allow (%d)", w.Code)
	}
}
