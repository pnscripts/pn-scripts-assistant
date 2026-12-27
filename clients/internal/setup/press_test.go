package setup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/terms"
	"pn-scripts-assistant/internal/preflight"
)

// frontCode is the script of the first screen, without the line that starts
// the page's own polling.
func frontCode(t *testing.T) string {
	t.Helper()

	from := strings.Index(setupPage, "\nconst front = {")
	if from < 0 {
		t.Fatal("the page has no first screen")
	}

	to := strings.Index(setupPage[from:], "\nrefresh();\nsetInterval(")
	if to < 0 {
		t.Fatal("the first screen's script has no end")
	}

	return pageCode(t, "function sizeInGB(", "}") + setupPage[from:from+to]
}

// frontStage is what the first screen's script stands on, with every request
// it makes written down instead of made.
const frontStage = `
const window = { pnLanguage: () => "en" };
const asked = [];
const parts = {};
const make = () => {
  const e = { style: {}, dataset: {}, children: [], hidden: false, textContent: "", disabled: false, value: "",
    classList: { toggle() {}, add() {}, remove() {} }, setAttribute() {}, addEventListener() {},
    append(...c) { this.children.push(...c); }, appendChild(c) { this.children.push(c); return c; },
    replaceChildren(...c) { this.children = c; }, scrollIntoView() {}, focus() {} };
  e.firstElementChild = { style: {} };
  e.parentElement = { classList: { toggle() {} } };
  return e;
};
const el = (id) => parts[id] || (parts[id] = make());
const document = { createElement: make, createElementNS: make, createTextNode: (t) => ({ textContent: t }) };
const post = async (path, body) => { asked.push([path, body || {}]); return { ok: true, accepted: true }; };
const get = async (path) => ({ cards: [], groups: [], chosen: [], total: 0 });
const fetch = async (path, o) => { asked.push([path, JSON.parse((o && o.body) || "{}")]); return { ok: true, json: async () => ({}) }; };
const refresh = () => {};
let lastState = null;
const installAll = (list) => asked.push(["install", list]);
const settle = () => new Promise((r) => setTimeout(r, 20));
const paths = () => asked.map((a) => a[0]);
`

// missingEverything is /state on a computer with nothing on it yet.
const missingEverything = `
const missing = () => ({ busy: false, apply_failed: false, requirements: [], blocking: 3, prepare: {
  plan: [], asks: [], paused: false, pausable: true, agreed: false,
  need: { pieces: [
    { name: "Ollama", what: "runs", bytes: 1545470208 },
    { name: "bge-m3", what: "remembers", bytes: 1157672605 },
    { name: "qwen2.5-coder:7b", what: "answers", bytes: 4683087561 } ],
    total: 7386230374, room: 9000000000, free: 50000000000, enough: true } } });
`

/*
 * The first screen fetches nothing by itself (26.12.2026: from 1.6.0 to
 * 2.0.5 it asked for 4 to 7.5 GB as soon as it opened). However often it is
 * drawn, only the press on its one button starts the download.
 */
func TestTheFirstScreenFetchesNothingBeforeThePress(t *testing.T) {
	got := node(t, frontStage+frontCode(t)+missingEverything+`
(async () => {
  for (let i = 0; i < 5; i++) { lastState = missing(); renderFront(lastState, false); await settle(); }
  const before = paths().filter((p) => p !== "/profiles");
  await el("fr-continue").onclick();
  await settle();
  console.log(JSON.stringify([before, paths().includes("/prepare")]));
})();
`)

	if got != `[[],true]` {
		t.Fatalf("before the press it asked for %s; want nothing, and the download after it", got)
	}
}

/*
 * Before the terms are accepted setup installs nothing, makes no model work
 * and asks nobody on the network, whoever calls it.
 */
func TestSetupDoesNothingBeforeTheTermsAreAccepted(t *testing.T) {
	server := unagreedServer(t)

	for _, path := range []string{"/prepare", "/install?name=Ollama", "/apply", "/choose-model", "/hear?kind=man", "/api-key"} {
		res, err := http.Post(server.URL()+path, "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}

		res.Body.Close()

		if res.StatusCode != http.StatusForbidden {
			t.Errorf("POST %s before the terms: %d", path, res.StatusCode)
		}
	}

	for _, path := range []string{"/library", "/welcome", "/ready", "/state"} {
		res, err := http.Get(server.URL() + path)
		if err != nil {
			t.Fatal(err)
		}

		res.Body.Close()

		if res.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s before the terms: %d", path, res.StatusCode)
		}
	}

	server.mu.Lock()
	busy := server.busy
	server.mu.Unlock()

	if busy {
		t.Fatal("something is being installed before the terms were accepted")
	}

	// The terms themselves are shown, in both languages, and accepted once,
	// where the assistant looks for them.
	shown := getJSON(t, server.URL()+"/terms")
	if shown["accepted"] != false || shown["en"] == nil || shown["bg"] == nil {
		t.Fatalf("setup shows the terms as %v", shown)
	}

	if out := postJSON(t, server.URL()+"/terms", `{"version":0,"language":"bg"}`); out["accepted"] == true {
		t.Fatal("other terms than those in force were accepted")
	}

	if out := postJSON(t, server.URL()+"/terms", `{"version":`+strconv.Itoa(terms.Version)+`,"language":"bg"}`); out["accepted"] != true {
		t.Fatalf("accepting answered %v", out)
	}

	if !terms.Accepted(server.brainFolder()) {
		t.Fatal("the assistant would ask for the terms again")
	}

	if st := getJSON(t, server.URL()+"/state"); st["requirements"] == nil {
		t.Fatalf("after the terms /state answers %v", st)
	}
}

/*
 * The card names every part with its size, all of it together and the free
 * space, before the press; with too little space the button does nothing; and
 * "Continue without downloading" keeps the choice and downloads nothing.
 */
func TestTheCardNamesThePriceAndLeavesAWayWithoutIt(t *testing.T) {
	got := node(t, frontStage+frontCode(t)+missingEverything+`
(async () => {
  lastState = missing(); renderFront(lastState, false); await settle();
  const all = JSON.stringify(Object.values(parts).map((p) => [p.textContent, p.children.map((c) => c.textContent)]));
  const says = ["Ollama, the program that runs the models: 1.5 GB", "bge-m3, the model for memory and documents: 1.2 GB",
    "qwen2.5-coder:7b, the model that answers: 4.7 GB", "To download: 7.4 GB", "It needs 9.0 GB of free space; 50.0 GB is free."]
    .filter((s) => !all.includes(s));
  const buttons = [el("fr-continue").textContent, el("fr-later").textContent, el("fr-continue").disabled];

  const full = missing(); full.prepare.need.enough = false; full.prepare.need.free = 3e9;
  lastState = full; renderFront(full, false); await settle();
  const short = el("fr-continue").disabled;

  lastState = missing(); renderFront(lastState, false);
  await el("fr-later").onclick({ preventDefault() {} }); await settle();
  const later = asked.filter((a) => a[0] === "/done").map((a) => a[1]);
  console.log(JSON.stringify([says, buttons, short, later, paths().includes("/prepare")]));
})();
`)

	want := `[[],["Download and continue","Continue without downloading",false],true,[{"later":true}],false]`
	if got != want {
		t.Fatalf("the card: %s\nwant      %s", got, want)
	}
}

// A download pressed for before setup was closed by force goes on by itself,
// once; one that was paused does not.
func TestOnlyAPressedDownloadGoesOnByItself(t *testing.T) {
	got := node(t, frontStage+frontCode(t)+missingEverything+`
(async () => {
  const paused = missing(); paused.prepare.paused = true; paused.prepare.agreed = true;
  lastState = paused; renderFront(paused, false); await settle();
  const whilePaused = paths().filter((p) => p === "/prepare").length;

  const agreed = missing(); agreed.prepare.agreed = true;
  for (let i = 0; i < 4; i++) { lastState = agreed; renderFront(agreed, false); await settle(); }
  console.log(JSON.stringify([whilePaused, paths().filter((p) => p === "/prepare").length]));
})();
`)

	if got != `[0,1]` {
		t.Fatalf("paused, then pressed for before: %s, want [0,1]", got)
	}
}

// Every line the card can say has its Bulgarian, with a comma in the number.
func TestThePriceIsSaidInBulgarian(t *testing.T) {
	got := node(t, `
const out = [];
for (const line of ["To download: 7.4 GB", "To download: at least 2.7 GB", "Ollama, the program that runs the models: 1.5 GB",
  "bge-m3, the model for memory and documents: 1.2 GB", "x/y:1b, the model for memory and documents: size not known",
  "llama3.2:3b, the model that answers: 2.0 GB",
  "It needs 9.0 GB of free space; 50.0 GB is free. Downloaded once; after that it works without the internet.",
  "Not enough free space: it needs 9.0 GB and 3.0 GB is free."]) {
  const hit = BG_PATTERNS.find(([re]) => re.test(line));
  const said = hit ? hit[1](line.match(hit[0])) : "";
  if (!/[а-я]/.test(said) || /\d\.\d+ GB/.test(said)) out.push([line, said]);
}
console.log(JSON.stringify(out));
`)

	if got != `[]` {
		t.Fatalf("without a proper Bulgarian line: %s", got)
	}
}

// "Continue without downloading" reaches the program that opened setup, and
// the ordinary end does not say it.
func TestLeavingWithoutTheDownloadIsToldToTheProgram(t *testing.T) {
	for body, want := range map[string]bool{`{"later":true}`: true, `{"later":false}`: false, ``: false} {
		server, _ := startServer(t)

		postJSON(t, server.URL()+"/done", body)

		// Written down for the start that follows.
		if cfg, err := config.LoadFrom(server.envPath); err != nil || cfg.ModelLater != want {
			t.Errorf("/done %q: kept as later %v, %v", body, cfg.ModelLater, err)
		}

		if !server.Finished() || server.Later() != want {
			t.Errorf("/done %q: finished %v, later %v, want later %v", body, server.Finished(), server.Later(), want)
		}
	}
}

// Once setup has ended, a page of it that is still open starts nothing: what
// is pressed for in the assistant came down twice (26.12.2026).
func TestAnEndedSetupStartsNothing(t *testing.T) {
	server, _ := startServer(t)

	postJSON(t, server.URL()+"/done", `{"later":true}`)

	for _, path := range []string{"/prepare", "/install?name=Ollama", "/pause"} {
		res, err := http.Post(server.URL()+path, "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}

		res.Body.Close()

		if res.StatusCode != http.StatusGone {
			t.Errorf("POST %s after the end: %d", path, res.StatusCode)
		}
	}
}

// Opened next to the running assistant, setup does not go on with what was
// pressed for there; opened by the first start, it does.
func TestSetupBesideTheAssistantWaitsForItsOwnPress(t *testing.T) {
	// No Ollama at all, whatever this computer has.
	t.Setenv("PATH", t.TempDir())

	server, _ := startServer(t)

	var missing []preflight.Result

	for _, req := range preflight.Requirements() {
		if req.Name == "Ollama" || req.Name == "Chat model" || req.Name == "Embedding model" {
			missing = append(missing, preflight.Result{Requirement: req, State: preflight.Missing})
		}
	}

	need := preflight.NeedOf(missing, false)
	if len(need.Pieces) == 0 {
		t.Skip("Ollama is not installed by this program here")
	}

	if err := server.notePressed(need.Names()); err != nil {
		t.Fatal(err)
	}

	if server.prepareState(missing, false)["agreed"] != true {
		t.Error("a first start does not go on with what was pressed for")
	}

	server.Beside()

	if server.prepareState(missing, false)["agreed"] != false {
		t.Error("setup beside the assistant goes on with the assistant's download")
	}
}

// "Continue without downloading" after a download that failed declines it:
// the assistant does not go on with it.
func TestLeavingWithoutTheDownloadLetsGoOfTheOneThatFailed(t *testing.T) {
	for body, want := range map[string]int{`{"later":true}`: 0, `{"later":false}`: 1} {
		server, _ := startServer(t)

		if err := server.notePressed([]string{"bge-m3"}); err != nil {
			t.Fatal(err)
		}

		postJSON(t, server.URL()+"/done", body)

		if cfg, err := config.LoadFrom(server.envPath); err != nil || len(cfg.DownloadPressed) != want {
			t.Errorf("/done %s: still pressed for %v, %v", body, cfg.DownloadPressed, err)
		}
	}
}

// Pressed twice, setup ends once: what it tells closes a channel.
func TestSetupEndsOnceHoweverOftenItIsPressed(t *testing.T) {
	server, err := New(filepath.Join(t.TempDir(), "brain.conf"))
	if err != nil {
		t.Fatal(err)
	}

	var ended atomic.Int32

	go server.Serve(func() { ended.Add(1) })
	t.Cleanup(func() { server.listener.Close() })

	if _, err := terms.Accept(server.brainFolder(), terms.Version, "en", time.Now()); err != nil {
		t.Fatal(err)
	}

	for range 5 {
		postJSON(t, server.URL()+"/done", `{"later":true}`)
	}

	time.Sleep(100 * time.Millisecond)

	if got := ended.Load(); got != 1 {
		t.Errorf("setup ended %d times", got)
	}
}

// Two presses on the quiet link before the first is answered are one.
func TestASecondPressOnTheQuietLinkChangesNothing(t *testing.T) {
	got := node(t, frontStage+frontCode(t)+missingEverything+`
(async () => {
  lastState = missing(); renderFront(lastState, false); await settle();
  const e = { preventDefault() {} };
  el("fr-later").onclick(e); el("fr-later").onclick(e);
  await settle();
  console.log(JSON.stringify(paths().filter((p) => p === "/done").length));
})();
`)

	if got != `1` {
		t.Fatalf("two presses ended setup %s times", got)
	}
}

// Setup opened beside the assistant and closed does not cancel what was
// pressed for there; one that pressed for it itself does.
func TestClosingSetupBesideTheAssistantLeavesItsDownload(t *testing.T) {
	for _, here := range []bool{false, true} {
		server, _ := startServer(t)

		if err := server.writeSettings(0o600, [2]string{config.DownloadPressedKey, "bge-m3"}); err != nil {
			t.Fatal(err)
		}

		server.Beside()

		if here {
			if err := server.notePressed([]string{"bge-m3"}); err != nil {
				t.Fatal(err)
			}
		}

		server.RollBack(io.Discard)

		if left := len(server.pressed()) > 0; left == here {
			t.Errorf("pressed for in this setup %v: after closing it, still pressed for %v", here, left)
		}
	}
}

// A step in progress is waited for when setup is closed half way, up to a
// minute; the press is let go of before that wait.
func TestClosingSetupLetsGoOfThePressAtOnce(t *testing.T) {
	server, _ := startServer(t)

	if err := server.notePressed([]string{"bge-m3"}); err != nil {
		t.Fatal(err)
	}

	server.mu.Lock()
	server.busy = true
	server.mu.Unlock()

	gone := make(chan struct{})

	go func() { server.RollBack(io.Discard); close(gone) }()

	time.Sleep(400 * time.Millisecond)

	if got := server.pressed(); len(got) > 0 {
		t.Errorf("while it waits, still pressed for %v", got)
	}

	server.mu.Lock()
	server.busy = false
	server.mu.Unlock()
	<-gone
}

// "Go on preparing" pressed while the pause before it is still landing is a
// press like any other: a restart goes on with it.
func TestGoingOnBeforeThePauseLandedIsWrittenDown(t *testing.T) {
	// An Ollama with no models, whatever this computer has.
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"models":[]}`)
	}))
	defer empty.Close()

	t.Setenv("OLLAMA_BASE_URL", empty.URL)

	server, _ := startServer(t)

	server.mu.Lock()
	server.busy, server.paused = true, true
	server.mu.Unlock()

	postJSON(t, server.URL()+"/prepare", `{}`)

	server.mu.Lock()
	server.busy, server.resume = false, false
	server.mu.Unlock()

	if got := server.pressed(); len(got) != 2 {
		t.Errorf("written down %v, and two models were pressed for", got)
	}
}

// A key that privacy keeps from answering leaves the download on offer.
func TestAKeyHeldBackByPrivacyLeavesTheDownloadOnOffer(t *testing.T) {
	for privacy, want := range map[string]bool{"private": false, "open": true} {
		server, _ := startServer(t)

		if err := server.writeSettings(0o600, [2]string{"ANTHROPIC_API_KEY", "sk-ant-not-a-real-one"},
			[2]string{"BRAIN_PRIVACY", privacy}); err != nil {
			t.Fatal(err)
		}

		if got := server.paidBrain(); got != want {
			t.Errorf("privacy %q: an online model answers %v, want %v", privacy, got, want)
		}
	}
}

// Pressed right after "Download and continue", the quiet link does nothing
// until the page has seen what the press began.
func TestTheQuietLinkWaitsForThePressBeforeIt(t *testing.T) {
	got := node(t, frontStage+frontCode(t)+missingEverything+`
(async () => {
  lastState = missing(); renderFront(lastState, false); await settle();
  el("fr-continue").onclick();
  await el("fr-later").onclick({ preventDefault() {} });
  await settle();
  console.log(JSON.stringify([paths().includes("/prepare"), paths().includes("/done")]));
})();
`)

	if got != `[true,false]` {
		t.Fatalf("downloading, and setup ended: %s; want [true,false]", got)
	}
}

// Left without the download while one runs, it stops; and a press that comes
// as setup ends or is closed is neither written down nor started.
func TestNothingRunsOnAfterSetupHasEnded(t *testing.T) {
	server, _ := startServer(t)
	ctx := server.newRun()

	postJSON(t, server.URL()+"/done", `{"later":true}`)

	if ctx.Err() == nil {
		t.Error("the declined download goes on behind the assistant")
	}

	closed, _ := startServer(t)
	closed.RollBack(io.Discard)

	for name, s := range map[string]*Server{"ended": server, "closed": closed} {
		if err := s.notePressed([]string{"bge-m3"}); err == nil || len(s.pressed()) > 0 {
			t.Errorf("%s: written down %v, %v", name, s.pressed(), err)
		}

		s.runSteps([]string{"nothing by this name"}, true)

		s.mu.Lock()
		log := s.log.String()
		s.mu.Unlock()

		if log != "" {
			t.Errorf("%s: something ran: %s", name, log)
		}
	}
}

// With an Ollama that does not answer, what it has is not known: nothing is
// said to be missing, and the page says what to do and leaves a way on.
func TestASilentOllamaIsNotSaidToHaveNothing(t *testing.T) {
	t.Setenv("OLLAMA_BASE_URL", "http://ollama.invalid:11434")

	server, _ := startServer(t)

	need, ok := server.prepareState(preflight.Check(), false)["need"].(preflight.Need)
	if !ok || !need.Silent || len(need.Pieces) > 0 {
		t.Errorf("a silent Ollama: %+v", need)
	}

	got := node(t, frontStage+frontCode(t)+missingEverything+`
(async () => {
  lastState = missing(); lastState.prepare.need = { pieces: [], total: 0, enough: true, silent: true };
  renderFront(lastState, false); await settle();
  const said = [el("fr-prep-what").textContent, el("fr-continue").disabled, el("fr-later").textContent];
  await el("fr-later").onclick({ preventDefault() {} }); await settle();
  console.log(JSON.stringify([...said, asked.filter((a) => a[0] === "/done").map((a) => a[1])]));
})();
`)

	if got != `["Ollama does not answer",true,"Continue without downloading",[{"later":true}]]` {
		t.Fatalf("the page says %s", got)
	}
}

// The button never names what its press would not fetch: with an online model
// that answers, setup fetches nothing.
func TestSetupOffersNothingBesideAnOnlineModel(t *testing.T) {
	server, _ := startServer(t)

	var results []preflight.Result

	for _, req := range preflight.Requirements() {
		state := preflight.OK
		if req.Name == "Embedding model" {
			state = preflight.Missing
		}

		results = append(results, preflight.Result{Requirement: req, State: state})
	}

	plan, _ := preparePlan(results, true)
	need, _ := server.prepareState(results, true)["need"].(preflight.Need)

	if len(plan) != 0 || len(need.Pieces) != 0 {
		t.Errorf("it names %v and would fetch %v", need.Names(), plan)
	}
}

// Declined is declined, whoever pressed for it: the assistant that starts
// after setup would go on with it.
func TestLeavingWithoutTheDownloadDeclinesTheAssistantsToo(t *testing.T) {
	server, _ := startServer(t)

	if err := server.writeSettings(0o600, [2]string{config.DownloadPressedKey, "bge-m3"}); err != nil {
		t.Fatal(err)
	}

	server.Beside()
	postJSON(t, server.URL()+"/done", `{"later":true}`)

	if left := server.pressed(); len(left) > 0 {
		t.Errorf("still pressed for %v", left)
	}
}

// A second page of setup that ends it again writes nothing: the file is the
// assistant's by then.
func TestASecondEndWritesNothing(t *testing.T) {
	server, _ := startServer(t)

	postJSON(t, server.URL()+"/done", `{"later":true}`)
	postJSON(t, server.URL()+"/done", ``)

	if cfg, err := config.LoadFrom(server.envPath); err != nil || !cfg.ModelLater || !server.Later() {
		t.Errorf("after a second end: later %v and %v, %v", cfg.ModelLater, server.Later(), err)
	}
}

// Closed half way, setup starts nothing that was still waiting its turn.
func TestClosingSetupStopsWhatIsQueued(t *testing.T) {
	server, _ := startServer(t)
	ctx := server.newRun()

	server.RollBack(io.Discard)

	if ctx.Err() == nil {
		t.Error("the rest of the run goes on after setup was closed")
	}
}

// Setup downloads into the Ollama it asks: here one with no command of its
// own on this computer, as on another machine or in a container.
func TestSetupDownloadsIntoTheOllamaItAsks(t *testing.T) {
	var mu sync.Mutex

	here := []string{}

	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		switch r.URL.Path {
		case "/api/pull":
			raw, _ := io.ReadAll(r.Body)
			if strings.Contains(string(raw), "tiny:1b") {
				here = append(here, "tiny:1b")
			}

			io.WriteString(w, `{"status":"pulling a","digest":"sha256:a","total":100,"completed":40}`+"\n"+`{"status":"success"}`+"\n")
		case "/api/tags":
			list := []map[string]string{}
			for _, name := range here {
				list = append(list, map[string]string{"name": name})
			}

			json.NewEncoder(w).Encode(map[string]any{"models": list})
		default:
			io.WriteString(w, `{}`)
		}
	}))
	defer ollama.Close()

	t.Setenv("OLLAMA_BASE_URL", ollama.URL)
	t.Setenv("PATH", t.TempDir())

	server, _ := startServer(t)
	server.runSteps([]string{modelPrefix + "tiny:1b"}, true)

	server.mu.Lock()
	log, failed := server.log.String(), server.applyFailed
	server.mu.Unlock()

	if failed || !strings.Contains(log, "40%") || !modelPresent("tiny:1b") {
		t.Errorf("failed %v, there %v: %s", failed, modelPresent("tiny:1b"), log)
	}
}

// Closing setup takes away the unfinished part of any model this run began,
// one chosen under Details too, and leaves what was there before it, and what
// the assistant it stands beside may be downloading.
func TestClosingSetupLeavesNoUnfinishedModel(t *testing.T) {
	for _, beside := range []bool{false, true} {
		store := t.TempDir()
		t.Setenv("OLLAMA_MODELS", store)

		before := filepath.Join(store, "blobs", "sha256-before-partial")
		begun := filepath.Join(store, "blobs", "sha256-begun-partial-0")

		if err := os.MkdirAll(filepath.Dir(before), 0o755); err != nil {
			t.Fatal(err)
		}

		// Another was half here too, and is finished by this run.
		half := strings.Repeat("c", 64)
		finished := filepath.Join(store, "blobs", "sha256-"+half)

		for _, at := range []string{before, finished + "-partial"} {
			if err := os.WriteFile(at, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}

		server, _ := startServer(t)

		if beside {
			server.Beside()
		}

		server.newRun()

		if err := os.WriteFile(begun, nil, 0o644); err != nil {
			t.Fatal(err)
		}

		if err := os.Rename(finished+"-partial", finished); err != nil {
			t.Fatal(err)
		}

		server.RollBack(io.Discard)

		if _, err := os.Stat(begun); (err == nil) != beside {
			t.Errorf("beside the assistant %v: the part this run began: %v", beside, err)
		}

		for _, at := range []string{before, finished} {
			if _, err := os.Stat(at); err != nil {
				t.Errorf("%s from before this run is gone", at)
			}
		}
	}
}

// A press under Details that comes as setup closes starts nothing.
func TestAPieceIsNotInstalledAsSetupCloses(t *testing.T) {
	server, _ := startServer(t)
	server.RollBack(io.Discard)
	server.install("nothing by this name")

	server.mu.Lock()
	defer server.mu.Unlock()

	if log := server.log.String(); !server.paused || log != "" {
		t.Errorf("it ran: paused %v, %s", server.paused, log)
	}
}

// With no room the button is grey, so the reason is said, whatever went
// wrong before.
func TestNoRoomIsSaidAfterAFailureToo(t *testing.T) {
	for _, how := range []string{"lastState.apply_failed = true", "lastState.prepare.paused = true"} {
		got := node(t, frontStage+frontCode(t)+missingEverything+`
(async () => {
  lastState = missing(); lastState.prepare.need.enough = false; `+how+`;
  renderFront(lastState, false); await settle();
  console.log(JSON.stringify([el("fr-continue").disabled, el("fr-prep-note").textContent.startsWith("Not enough free space")]));
})();
`)

		if got != `[true,true]` {
			t.Errorf("%s: the page says %s", how, got)
		}
	}
}

// Paused while Ollama's own archive still comes, the quiet link opens the
// assistant without the model and keeps the profiles chosen.
func TestPausedMidwayTheQuietLinkStillLeadsOn(t *testing.T) {
	got := node(t, frontStage+frontCode(t)+missingEverything+`
(async () => {
  lastState = missing(); lastState.busy = true; lastState.prepare.paused = true;
  renderFront(lastState, false); await settle();
  const said = el("fr-later").textContent;
  await el("fr-later").onclick({ preventDefault() {} }); await settle();
  console.log(JSON.stringify([said, asked.filter((a) => a[0] === "/done").map((a) => a[1])]));
})();
`)

	if got != `["Continue without downloading",[{"later":true}]]` {
		t.Fatalf("the page says %s", got)
	}
}

// "Go on preparing" while Ollama is only starting, so what is missing cannot
// be seen, is written down as what was pressed for before it.
func TestGoingOnWhileOllamaStartsIsWrittenDown(t *testing.T) {
	server, _ := startServer(t)

	if err := server.notePressed([]string{"bge-m3"}); err != nil {
		t.Fatal(err)
	}

	server.forgetPressed()

	if err := server.notePressed(nil); err != nil {
		t.Fatal(err)
	}

	if got := server.pressed(); len(got) != 1 || got[0] != "bge-m3" {
		t.Errorf("written down: %v", got)
	}
}

// Left without the download, or closed, what is being installed is told to
// end; a pause lets Ollama's archive finish, as the guide says.
func TestWhatIsBeingInstalledIsToldToEnd(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(*Server)
		ends bool
	}{
		"paused":   {func(s *Server) { postJSON(t, s.URL()+"/pause", ``) }, false},
		"declined": {func(s *Server) { postJSON(t, s.URL()+"/done", `{"later":true}`) }, true},
		"closed":   {func(s *Server) { s.RollBack(io.Discard) }, true},
		"finished": {func(s *Server) { postJSON(t, s.URL()+"/done", ``) }, false},
	} {
		server, _ := startServer(t)
		c.do(server)

		if got := (&syncWriter{s: server}).Stopped(); got != c.ends {
			t.Errorf("%s: told to end %v", name, got)
		}
	}
}

// A model is this run's to delete only when Ollama said before that it was not
// there: one that was, with Ollama slow to answer just then, stays.
func TestAModelNobodySaidWasAbsentIsNotRecorded(t *testing.T) {
	for name, silentFirst := range map[string]bool{"it said so": false, "it did not answer": true} {
		var asked atomic.Int64

		ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/pull":
				io.WriteString(w, `{"status":"success"}`+"\n")
			case "/api/tags":
				if asked.Add(1) == 1 && silentFirst {
					w.WriteHeader(http.StatusServiceUnavailable)

					return
				}

				io.WriteString(w, `{"models":[]}`)
			default:
				io.WriteString(w, `{}`)
			}
		}))

		server, _ := startServer(t)

		t.Setenv("OLLAMA_BASE_URL", ollama.URL)
		t.Setenv("PATH", t.TempDir())
		asked.Store(0)

		if !server.runOne(context.Background(), modelPrefix+"tiny:1b", io.Discard) {
			t.Errorf("%s: it was not downloaded", name)
		}

		server.mu.Lock()
		recorded := len(server.added) > 0
		server.mu.Unlock()

		if recorded == silentFirst {
			t.Errorf("%s: recorded as this run's %v", name, recorded)
		}

		ollama.Close()
	}
}

// Set up with an online model after a download that failed, setup offers
// nothing to download, so the assistant goes on with nothing either.
func TestAnOnlineModelChosenSinceLetsGoOfThePress(t *testing.T) {
	server, _ := startServer(t)

	if err := server.notePressed([]string{"bge-m3"}); err != nil {
		t.Fatal(err)
	}

	if err := server.writeSettings(0o600, [2]string{"ANTHROPIC_API_KEY", "sk-ant-not-a-real-one"},
		[2]string{"BRAIN_PRIVACY", "open"}); err != nil {
		t.Fatal(err)
	}

	postJSON(t, server.URL()+"/done", `{"later":false}`)

	if left := server.pressed(); len(left) > 0 {
		t.Errorf("still pressed for %v", left)
	}
}

// Closing setup takes back what this run began, half of it too, and nothing
// that was in a part's folders before.
func TestOnlyWhatThisRunPlacedIsTakenBack(t *testing.T) {
	broke := errors.New("cut short")

	for name, c := range map[string]struct {
		before, writes bool
		err            error
		taken          bool
	}{
		"new and whole":             {writes: true, taken: true},
		"new and cut short":         {writes: true, err: broke, taken: true},
		"new, and nothing came":     {err: broke},
		"new, and not needed":       {},
		"somebody's, brought newer": {before: true, writes: true},
		"somebody's, cut short":     {before: true, writes: true, err: broke},
	} {
		server, _ := startServer(t)
		folder := filepath.Join(t.TempDir(), "piper")

		if c.before {
			if err := os.MkdirAll(folder, 0o755); err != nil {
				t.Fatal(err)
			}
		}

		part := preflight.Requirement{Name: "a part", Occupies: func() []string { return []string{folder} }}

		err := server.place(part, true, func() error {
			// Closed now, it is taken back as well.
			if got := len(server.added) == 1; got == c.before {
				t.Errorf("%s: under way, recorded %v", name, got)
			}

			if c.writes {
				_ = os.MkdirAll(folder, 0o755)
			}

			return c.err
		})
		if !errors.Is(err, c.err) {
			t.Errorf("%s: %v", name, err)
		}

		if got := len(server.added) == 1; got != c.taken {
			t.Errorf("%s: taken back %v, want %v", name, got, c.taken)
		}
	}
}

// A model for an Ollama on another computer that is off brings none here.
func TestASilentOllamaElsewhereBringsNoneHere(t *testing.T) {
	server, _ := startServer(t)

	t.Setenv("OLLAMA_BASE_URL", "http://ollama.invalid:11434")
	t.Setenv("PATH", t.TempDir())

	// Were it to go on, the download would reach nothing.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")

	server.install(modelPrefix + "tiny:1b")

	server.mu.Lock()
	log := server.log.String()
	server.mu.Unlock()

	if strings.Contains(log, "Fetching that first") || !strings.Contains(log, "does not answer") {
		t.Errorf("it said: %s", log)
	}
}

// The program told to end by a signal ends what is being installed, which would
// go on without it, and keeps the press for the next start.
func TestAProgramThatEndsEndsWhatItInstalls(t *testing.T) {
	server, _ := startServer(t)

	if err := server.notePressed([]string{"bge-m3"}); err != nil {
		t.Fatal(err)
	}

	server.mu.Lock()
	server.busy = true
	server.mu.Unlock()

	w := &syncWriter{s: server}

	go func() {
		for !w.Stopped() {
			time.Sleep(5 * time.Millisecond)
		}

		server.mu.Lock()
		server.busy = false
		server.mu.Unlock()
	}()

	began := time.Now()
	server.EndNow(10 * time.Second)

	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it waited %s", took)
	}

	if got := server.pressed(); len(got) != 1 {
		t.Errorf("pressed for %v", got)
	}
}

// A model's download, which listens to its context alone, ends then as well.
func TestAProgramThatEndsEndsAModelsDownload(t *testing.T) {
	server, _ := startServer(t)
	ctx := server.newRun()

	server.mu.Lock()
	server.busy = true
	server.mu.Unlock()

	go func() {
		<-ctx.Done()

		server.mu.Lock()
		server.busy = false
		server.mu.Unlock()
	}()

	began := time.Now()
	server.EndNow(10 * time.Second)

	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it waited %s", took)
	}

	// One that begins at that very moment is ended at once.
	if server.newRun().Err() == nil {
		t.Error("a run that begins as the program ends goes on")
	}
}
