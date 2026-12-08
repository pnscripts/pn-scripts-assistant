package server

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/programs"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * What another program may be made to do is decided in the window
 * (ADR 0009; the owner's rule of 07.12.2026: what widens the assistant's
 * freedom needs the window's key).
 *
 * Before this a program on this computer could post
 * /api/programs/permit {answer: "allow"} and give the assistant a standing
 * yes to start, type into or change any program here, itself among them,
 * and post /api/programs/resume straight after its person pressed "Stop
 * using other programs". Neither asked for the key. And a device paired
 * with every right could do both from elsewhere.
 */

// programRoutes is every post under /api/programs/ and what was decided
// for it. A new one fails the test below until it is decided here too.
var programRoutes = map[string]struct {
	window bool // from this computer, only with the window's key
	here   bool // never from a device elsewhere, whatever its rights
}{
	// A standing answer for a program: "allow" widens, and "ask" lifts a
	// "never". All three answers are the person's own word about their
	// programs, so the whole route is the window's.
	"/api/programs/permit": {window: true, here: true},

	// Using other programs again undoes the person's Stop.
	"/api/programs/resume": {window: true, here: true},

	// Stop only takes away: any program here and any paired device may.
	"/api/programs/stop": {},
}

func TestEveryPostAboutProgramsIsDecided(t *testing.T) {
	// Every route under the prefix, in any file of the package, with a
	// method or without one (a pattern without a method takes posts too).
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}

	named := regexp.MustCompile(`"(?:[A-Z]+ )?(/api/programs/[^"]*)"`)

	var routes [][]string

	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}

		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}

		for _, line := range strings.Split(string(src), "\n") {
			if !strings.Contains(line, "HandleFunc(") && !strings.Contains(line, "Handle(") {
				continue
			}

			if m := named.FindStringSubmatch(line); m != nil && !strings.HasPrefix(strings.TrimSpace(line), "//") {
				routes = append(routes, m)
			}
		}
	}

	if len(routes) != len(programRoutes) {
		t.Errorf("the server has %d routes under /api/programs/, %d are decided here", len(routes), len(programRoutes))
	}

	for _, m := range routes {
		decided, known := programRoutes[m[1]]
		if !known {
			t.Errorf("%s is not decided: say in programRoutes whether it widens what the assistant may do", m[1])

			continue
		}

		r, _ := http.NewRequest(http.MethodPost, m[1], nil)

		if windowOnly(r) != decided.window {
			t.Errorf("%s: needs the window's key = %v, decided %v", m[1], windowOnly(r), decided.window)
		}

		if hereOnly(m[1]) != decided.here {
			t.Errorf("%s: this computer only = %v, decided %v", m[1], hereOnly(m[1]), decided.here)
		}
	}

	// Reading the list stays as it was: the door (mcp) and a phone read it.
	r, _ := http.NewRequest(http.MethodGet, "/api/programs", nil)
	if windowOnly(r) || hereOnly("/api/programs") {
		t.Error("reading the programs needs the window now")
	}
}

func TestWhatAProgramMayBeMadeToDoIsTheWindowsOwn(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	offer, _, _ := s.paired.Offer(pair.Full)
	_, full, _ := s.paired.Accept(offer, "tablet", "192.168.1.10")

	offer, _, _ = s.paired.Offer(pair.Limited)
	_, limited, _ := s.paired.Accept(offer, "phone", "192.168.1.9")

	device := func(token string, key bool) func(*http.Request) {
		return func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+token)

			if key {
				r.Header.Set(DeskHeader, testDeskKey)
			}
		}
	}

	for _, path := range []string{"/api/programs/permit", "/api/programs/resume"} {
		// A program on this computer: no key, a wrong one.
		for name, set := range map[string]func(*http.Request){
			"no key":      nil,
			"a wrong key": func(r *http.Request) { r.Header.Set(DeskHeader, "not-the-key") },
		} {
			*got = false

			w := askWith(s, "POST", path, here, `{}`, set)
			if w.Code != http.StatusForbidden || *got {
				t.Errorf("a program here with %s reached POST %s (%d)", name, path, w.Code)
			}

			var said map[string]string
			json.Unmarshal(w.Body.Bytes(), &said)

			if said["desk"] != "not the window" {
				t.Errorf("POST %s with %s was refused without saying it is the window's: %s", path, name, w.Body.String())
			}
		}

		// The window.
		*got = false

		if w := askWith(s, "POST", path, here, `{}`, windowKey); w.Code != http.StatusOK || !*got {
			t.Errorf("the window did not reach POST %s (%d)", path, w.Code)
		}

		// A device elsewhere, whatever its rights, with or without a key
		// it somehow carries.
		for name, set := range map[string]func(*http.Request){
			"every right":              device(full, false),
			"every right and the key":  device(full, true),
			"fewer rights":             device(limited, false),
			"fewer rights and the key": device(limited, true),
		} {
			*got = false

			if w := askWith(s, "POST", path, "192.168.1.10:4000", `{}`, set); w.Code != http.StatusForbidden || *got {
				t.Errorf("a device elsewhere with %s reached POST %s (%d)", name, path, w.Code)
			}
		}
	}

	// Stop only takes away: a program here, a phone with fewer rights and
	// a device with every right may all press it, none with a key.
	for name, c := range map[string]struct {
		from string
		set  func(*http.Request)
	}{
		"a program here":             {here, nil},
		"a phone with fewer rights":  {"192.168.1.9:4000", device(limited, false)},
		"a device with every right":  {"192.168.1.10:4000", device(full, false)},
		"the assistant's own window": {here, windowKey},
	} {
		*got = false

		if w := askWith(s, "POST", "/api/programs/stop", c.from, `{}`, c.set); w.Code != http.StatusOK || !*got {
			t.Errorf("%s could not stop the use of other programs (%d)", name, w.Code)
		}
	}

	// And the list is read as before.
	for name, c := range map[string]struct {
		from string
		set  func(*http.Request)
	}{
		"a program here": {here, nil},
		"a phone":        {"192.168.1.9:4000", device(limited, false)},
	} {
		*got = false

		if w := askWith(s, "GET", "/api/programs", c.from, "", c.set); w.Code != http.StatusOK || !*got {
			t.Errorf("%s could not read the programs (%d)", name, w.Code)
		}
	}
}

/*
 * The other way to a standing yes for a program is "Always for <program>"
 * on a waiting card (/api/approvals/{id}/always-program). From this
 * computer it needs the window's key like every answer on a card. A device
 * paired with every right answers the assistant's own cards, and before
 * this it could press that too: start a turn that opens a program, then
 * give the program a standing yes from elsewhere (found by the review of
 * this change). Now it approves or rejects this once, is not offered the
 * standing yes, and is refused it with a word the page says.
 */
func TestAStandingYesOnACardIsNotGivenFromElsewhere(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	db := s.brain.DB

	ran := 0
	if err := s.brain.Agent.Registry.Register(startingDemo{ran: &ran}); err != nil {
		t.Fatal(err)
	}

	_, id := demoAsked(t, db, true)

	offer, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(offer, "tablet", "192.168.1.10")
	tablet := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	// thisOnce is whether the card says only this once is answered here:
	// then the page offers no standing answer at all, not the narrow one
	// for the program and not the wider one for the tool either.
	thisOnce := func(from string, set func(*http.Request)) bool {
		t.Helper()

		w := ask(s, "GET", "/api/approvals", from, set)

		var cards []struct {
			ThisOnce bool `json:"this_once"`
		}

		if err := json.Unmarshal(w.Body.Bytes(), &cards); err != nil || len(cards) != 1 {
			t.Fatalf("the card as read from %s: %v %s", from, err, w.Body.String())
		}

		return cards[0].ThisOnce
	}

	offered := func(from string, set func(*http.Request)) bool {
		t.Helper()

		w := ask(s, "GET", "/api/approvals", from, set)

		var cards []approvalCard
		if err := json.Unmarshal(w.Body.Bytes(), &cards); err != nil || len(cards) != 1 || cards[0].Program == nil {
			t.Fatalf("the card as read from %s: %v %s", from, err, w.Body.String())
		}

		return cards[0].Program.Always
	}

	if thisOnce(here, nil) || !thisOnce("192.168.1.10:4000", tablet) {
		t.Errorf("only this once: the window %v, a device elsewhere %v; wanted false and true",
			thisOnce(here, nil), thisOnce("192.168.1.10:4000", tablet))
	}

	if !offered(here, nil) {
		t.Fatal("the window is not offered Always for Demo")
	}

	if offered("192.168.1.10:4000", tablet) {
		t.Error("a device elsewhere is offered a standing yes it may not give")
	}

	// Read from elsewhere, the card the window reads next is as it was.
	if !offered(here, nil) {
		t.Error("reading from a device changed what the window is offered")
	}

	w := ask(s, "POST", "/api/approvals/"+itoa(id)+"/always-program", "192.168.1.10:4000", tablet)

	var said map[string]string
	json.Unmarshal(w.Body.Bytes(), &said)

	if w.Code != http.StatusForbidden || said["desk"] != "always at the computer" {
		t.Errorf("a device elsewhere gave Demo a standing yes (%d): %s", w.Code, w.Body.String())
	}

	decided, err := s.brain.ProgramPermits()
	if err != nil {
		t.Fatal(err)
	}

	for _, p := range decided {
		if len(p) != 0 {
			t.Errorf("a standing decision was written from elsewhere: %+v", p)
		}
	}

	if inv, err := db.Invocation(id); err != nil || inv == nil || inv.Status != store.InvocationPending || ran != 0 {
		t.Errorf("the card should still wait and nothing should have run: %+v (%v), ran %d", inv, err, ran)
	}

	// A card about no program, and one about a program that is gone since:
	// this once from elsewhere too, so no "Always" of any kind is offered.
	if _, err := db.RecordInvocation(0, "write_file", `{}`, "Create a file", "mutating"); err != nil {
		t.Fatal(err)
	}

	for from, set := range map[string]func(*http.Request){here: nil, "192.168.1.10:4000": tablet} {
		w := ask(s, "GET", "/api/approvals", from, set)

		var cards []struct {
			Tool     string `json:"tool"`
			ThisOnce bool   `json:"this_once"`
		}

		json.Unmarshal(w.Body.Bytes(), &cards)

		for _, c := range cards {
			if c.ThisOnce != (from != here) {
				t.Errorf("read from %s, the card for %s says this once = %v", from, c.Tool, c.ThisOnce)
			}
		}

		if len(cards) != 2 {
			t.Errorf("read from %s: %d cards", from, len(cards))
		}
	}

	// This once is still the device's to give, as before.
	if w := ask(s, "POST", "/api/approvals/"+itoa(id)+"/approve", "192.168.1.10:4000", tablet); w.Code != http.StatusOK || ran != 1 {
		t.Errorf("a device with every right could not approve the assistant's own card once (%d), ran %d: %s", w.Code, ran, w.Body.String())
	}

	// And the window gives the standing yes, as before.
	_, again := demoAsked(t, db, true)

	w = ask(s, "POST", "/api/approvals/"+itoa(again)+"/always-program", here, windowKey)
	if w.Code != http.StatusOK || ran != 2 {
		t.Errorf("the window could not give Always for Demo (%d), ran %d: %s", w.Code, ran, w.Body.String())
	}
}

// The same through the real server: what a program posts is not kept, and
// the person's Stop stays on until the window lifts it.
func TestAProgramHereGivesItselfNothing(t *testing.T) {
	ts, db, b := newServer(t)

	save, _ := programs.Reconcile(programs.Snap, nil, []programs.Program{{Kind: programs.Snap, ID: "blender", Name: "Blender", Version: "4.5.3"}}, time.Now().UTC())
	if err := db.SavePrograms(save); err != nil {
		t.Fatal(err)
	}

	permits := func() int {
		t.Helper()

		decided, err := b.ProgramPermits()
		if err != nil {
			t.Fatal(err)
		}

		n := 0
		for _, p := range decided {
			n += len(p)
		}

		return n
	}

	for _, answer := range []string{"allow", "never", "ask"} {
		code, said := barePost(t, ts.URL+"/api/programs/permit",
			`{"kind":"snap","id":"blender","verb":"start","answer":"`+answer+`"}`)
		if code != http.StatusForbidden || !strings.Contains(said, `"not the window"`) {
			t.Errorf("a program here answered %q for Blender: %d %s", answer, code, said)
		}
	}

	if n := permits(); n != 0 {
		t.Fatalf("a program here left %d standing decisions", n)
	}

	// The same address written another way reaches nothing either: the
	// guard and the routes read one cleaned path.
	for _, path := range []string{
		"/api/programs/permit/", "//api/programs/permit", "/api/programs//permit", "/api/programs/./permit",
		"/api/x/../programs/permit", "/api/programs/%70ermit", "/api/programs/permit%2F", "/API/programs/permit",
		"/api/programs/permit?x=1", "/api/programs/stop/../permit",
	} {
		code, said := barePost(t, ts.URL+path, `{"kind":"snap","id":"blender","verb":"start","answer":"allow"}`)
		if code == http.StatusOK {
			t.Errorf("a program here was answered at %s: %s", path, said)
		}
	}

	if n := permits(); n != 0 {
		t.Fatalf("a program here left %d standing decisions through another spelling of the address", n)
	}

	// The window gives the yes.
	if code, _ := postPermit(t, ts.URL+"/api/programs/permit", map[string]string{"kind": "snap", "id": "blender", "verb": "start", "answer": "allow"}); code != http.StatusOK {
		t.Fatalf("the window's yes: %d", code)
	}

	if n := permits(); n != 1 {
		t.Fatalf("the window's yes was not kept (%d)", n)
	}

	// A program here cannot take the yes away through this route either,
	// or turn it into a never: Stop is what it has.
	if code, _ := barePost(t, ts.URL+"/api/programs/permit", `{"kind":"snap","id":"blender","verb":"start","answer":"never"}`); code != http.StatusForbidden {
		t.Errorf("a program here changed the window's yes (%d)", code)
	}

	// Stop: anybody here. Resume: the window.
	if code, said := barePost(t, ts.URL+"/api/programs/stop", `{}`); code != http.StatusOK {
		t.Fatalf("a program here could not stop: %d %s", code, said)
	}

	if _, stopped := b.ProgramsStopped(); !stopped {
		t.Fatal("not stopped")
	}

	code, said := barePost(t, ts.URL+"/api/programs/resume", `{}`)
	if code != http.StatusForbidden || !strings.Contains(said, `"not the window"`) {
		t.Errorf("a program here used programs again: %d %s", code, said)
	}

	if _, stopped := b.ProgramsStopped(); !stopped {
		t.Fatal("a program here lifted the person's Stop")
	}

	if code, _ := postPermit(t, ts.URL+"/api/programs/resume", nil); code != http.StatusOK {
		t.Fatalf("the window could not use programs again: %d", code)
	}

	if _, stopped := b.ProgramsStopped(); stopped {
		t.Error("still stopped after the window lifted it")
	}
}

/*
 * The page says which refusal it met: opened in a browser (no key) it says
 * the assistant's own window, on a phone it says the computer. Worked out
 * by programs.js in node with the real desk.js, in both languages.
 */
func TestTheProgramsPageSaysWhoseDecisionItIs(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	for _, name := range []string{"i18n.js", "desk.js", "programs.js"} {
		os.WriteFile(filepath.Join(dir, name), []byte(readAsset(t, filepath.Join("js", name))), 0o644)
	}

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(`
const fs = require('fs');
const path = require('path');
const dir = process.argv[2];
Object.defineProperty(globalThis, 'navigator', { value: { language: process.argv[3] }, configurable: true });
globalThis.window = globalThis;
window.dispatchEvent = () => true;
window.addEventListener = () => {};
window.location = { href: 'http://127.0.0.1:8896/' };
window.sessionStorage = { getItem: () => '' };
globalThis.CustomEvent = function () {};
globalThis.document = { readyState: 'complete', querySelectorAll: () => [], querySelector: () => null,
    getElementById: () => null, documentElement: {} };
globalThis.setInterval = () => 0;
globalThis.fetch = () => Promise.reject(new Error('no server here'));
const read = (name) => fs.readFileSync(path.join(dir, name), 'utf8');
eval(read('i18n.js'));
eval(read('desk.js'));
eval(read('programs.js'));
const P = window.pnPrograms;
const notWindow = { error: 'x', desk: 'not the window' };
const standing = { error: 'x', desk: 'always at the computer' };
const about = { id: 3, tool: 'use_program', summary: 'Demo: Start demo', program: { kind: 'deb', id: 'demo', name: 'Demo', verb: 'start', version: '1.0', always: true } };
const noProgram = { id: 4, tool: 'write_file', summary: 'Create a file' };
const atTheWindow = P.approvalChoices(about, 'use_program');
const onADevice = P.approvalChoices(Object.assign({}, about, { this_once: true, program: Object.assign({}, about.program, { always: false }) }), 'use_program');
process.stdout.write(JSON.stringify({
    windowOffers: String(atTheWindow.approve && atTheWindow.reject && Boolean(atTheWindow.forProgram) && Boolean(atTheWindow.anyProgram)),
    plainWindow: String(Boolean(P.approvalChoices(noProgram, 'write_file').anyProgram)),
    plainDevice: String(P.approvalChoices(Object.assign({}, noProgram, { this_once: true }), 'write_file').anyProgram === null),
    deviceOffers: String(onADevice.approve && onADevice.reject && onADevice.forProgram === null && onADevice.anyProgram === null),
    standingKnown: String(window.pnDesk.alwaysAtTheComputer(403, standing) && !window.pnDesk.alwaysAtTheComputer(403, notWindow)
        && !window.pnDesk.alwaysAtTheComputer(200, standing) && !window.pnDesk.refused(403, standing) && !window.pnDesk.atTheComputer(403, standing)),
    standingSaid: window.pnT('desk.alwaysHere'),
    permitWindow: P.refusedSaying(403, notWindow, 'prg.mayDesk', 'prg.mayFailed'),
    permitPhone: P.refusedSaying(403, { error: 'decisions are made at the computer' }, 'prg.mayDesk', 'prg.mayFailed'),
    permitNoBody: P.refusedSaying(403, null, 'prg.mayDesk', 'prg.mayFailed'),
    permitFailed: P.refusedSaying(500, { error: 'x' }, 'prg.mayDesk', 'prg.mayFailed'),
    notFound: P.refusedSaying(404, notWindow, 'prg.mayDesk', 'prg.mayFailed'),
    resumeWindow: P.refusedSaying(403, notWindow, 'prg.stop.desk', 'prg.stop.failed'),
    resumePhone: P.refusedSaying(403, {}, 'prg.stop.desk', 'prg.stop.failed'),
}));
`), 0o644)

	for language, want := range map[string]map[string]string{
		"en-GB": {
			"permitWindow": "assistant’s own window", "permitPhone": "not from a phone", "permitNoBody": "not from a phone",
			"permitFailed": "was not saved", "notFound": "was not saved",
			"resumeWindow": "assistant’s own window", "resumePhone": "not from a phone",
			"standingKnown": "true", "standingSaid": "approve it this once",
			"windowOffers": "true", "deviceOffers": "true", "plainWindow": "true", "plainDevice": "true",
		},
		"bg-BG": {
			"permitWindow": "собствения прозорец на асистента", "permitPhone": "не от телефон", "permitNoBody": "не от телефон",
			"permitFailed": "не беше запазено", "notFound": "не беше запазено",
			"resumeWindow": "собствения прозорец на асистента", "resumePhone": "не от телефон",
			"standingKnown": "true", "standingSaid": "одобрите само този път",
			"windowOffers": "true", "deviceOffers": "true", "plainWindow": "true", "plainDevice": "true",
		},
	} {
		out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir, language).CombinedOutput()
		if err != nil {
			t.Fatalf("the page's scripts failed: %v\n%s", err, out)
		}

		var said map[string]string
		if err := json.Unmarshal(out, &said); err != nil {
			t.Fatalf("the page's scripts said %s: %v", out, err)
		}

		for name, part := range want {
			if !strings.Contains(said[name], part) {
				t.Errorf("%s, %s: said %q, wanted %q in it", language, name, said[name], part)
			}
		}
	}

	// And both presses use it: neither says "phone" for every 403 any more.
	js := readAsset(t, filepath.Join("js", "programs.js"))

	for _, old := range []string{"res.status === 403 ? 'prg.mayDesk'", "res.status === 403 ? 'prg.stop.desk'"} {
		if strings.Contains(js, old) {
			t.Errorf("programs.js still says the phone's refusal for every 403: %s", old)
		}
	}

	if console := readAsset(t, filepath.Join("js", "console.js")); !strings.Contains(console, "|| item.this_once ? null") {
		t.Error("console.js offers Always on a card answered this once when programs.js is missing")
	}

	if console := readAsset(t, filepath.Join("js", "console.js")); !strings.Contains(console, "pnDesk.alwaysAtTheComputer(res.status, data)") ||
		!strings.Contains(console, "words('desk.alwaysHere')") {
		t.Error("console.js does not say where a standing yes for a program is given")
	}

	if n := strings.Count(js, "await refusedBy(res, "); n < 2 {
		t.Errorf("programs.js reads the refusal in %d places, wanted the card's answer and the switch", n)
	}
}
