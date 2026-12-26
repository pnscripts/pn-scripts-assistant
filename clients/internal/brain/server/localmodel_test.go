package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/preflight"
)

/*
 * The one button for what this computer still needs (localmodel.go), on a
 * computer that is stood in for: no Ollama of this machine, nothing fetched.
 */
type standInComputer struct {
	mu     sync.Mutex
	here   map[string]bool
	asked  []string
	enough bool
	silent bool
	hold   chan struct{} // a model's download waits for this
	asks   func()        // called when what is missing is asked
}

var standInPieces = []preflight.Piece{
	{Name: "Ollama", What: preflight.PieceRuns, Bytes: 1_500_000_000},
	{Name: "bge-m3", What: preflight.PieceRemembers, Bytes: 1_200_000_000},
	{Name: "llama3.2:3b", What: preflight.PieceAnswers, Bytes: 2_000_000_000},
}

func (c *standInComputer) need(paid bool, _ string) preflight.Need {
	if paid {
		return preflight.Need{Pieces: []preflight.Piece{}, Enough: true}
	}

	c.mu.Lock()
	asks := c.asks
	c.asks = nil
	c.mu.Unlock()

	if asks != nil {
		asks()
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	n := preflight.Need{Pieces: []preflight.Piece{}, Enough: c.enough, Silent: c.silent, Free: 50_000_000_000}

	for _, p := range standInPieces {
		if !c.here[p.Name] {
			n.Pieces = append(n.Pieces, p)
			n.Total += p.Bytes
		}
	}

	n.Room = n.Total

	return n
}

func (c *standInComputer) arrive(name string) {
	c.mu.Lock()
	c.here[name] = true
	c.mu.Unlock()
}

func (c *standInComputer) said() string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return strings.Join(c.asked, ",")
}

func (c *standInComputer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/tags":
		var list []map[string]string

		c.mu.Lock()
		for name := range c.here {
			if name != "Ollama" {
				list = append(list, map[string]string{"name": name})
			}
		}
		c.mu.Unlock()

		json.NewEncoder(w).Encode(map[string]any{"models": list})
	case "/api/pull":
		var body struct {
			Name string `json:"name"`
		}

		json.NewDecoder(r.Body).Decode(&body)

		c.mu.Lock()
		c.asked = append(c.asked, body.Name)
		c.mu.Unlock()

		json.NewEncoder(w).Encode(map[string]any{"status": "pulling", "digest": "sha256:a", "total": 100, "completed": 10})
		w.(http.Flusher).Flush()

		if c.hold != nil {
			select {
			case <-c.hold:
			case <-r.Context().Done():
				return
			}
		}

		c.arrive(body.Name)
		json.NewEncoder(w).Encode(map[string]string{"status": "success"})
	default:
		w.Write([]byte(`{}`))
	}
}

func withStandInComputer(t *testing.T, here ...string) (*Server, *standInComputer) {
	t.Helper()

	c := &standInComputer{here: map[string]bool{}, enough: true}
	for _, name := range here {
		c.here[name] = true
	}

	ts := httptest.NewServer(c)
	t.Cleanup(func() { ts.CloseClientConnections(); ts.Close() })

	s := plain(t, config.ReachHere)

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) {
		cfg.OllamaURL, cfg.OllamaModel, cfg.ModelLater = ts.URL, "qwen2.5-coder:7b", true
	}); err != nil {
		t.Fatal(err)
	}

	needWas, installWas := localNeed, installOllamaHere
	localNeed = c.need
	installOllamaHere = func(_ context.Context, w *percentWriter) error {
		c.mu.Lock()
		c.asked = append(c.asked, "Ollama")
		c.mu.Unlock()

		w.Write([]byte("  512MB of 1.0GB\n"))
		c.arrive("Ollama")

		return nil
	}

	t.Cleanup(func() {
		until(t, "the download has ended", func() bool { return !s.localModelNow().Running })
		s.local.looking.Wait()
		localNeed, installOllamaHere = needWas, installWas
	})

	return s, c
}

func localNow(t *testing.T, s *Server) LocalModel {
	t.Helper()

	w := tell(s, "GET", "/api/models/local", "127.0.0.1:5555", "", windowKey)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}

	var out LocalModel
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}

	return out
}

// Looking at it downloads nothing; the press downloads every part in order,
// the model that came answers from then on, and nothing is left to go on with.
func TestTheButtonDownloadsWhatIsMissingAndOnlyWhenPressed(t *testing.T) {
	s, c := withStandInComputer(t)

	for range 3 {
		if got := localNow(t, s); !got.CannotAnswer || got.Total != 4_700_000_000 || got.Running {
			t.Fatalf("what is missing is said as %+v", got)
		}
	}

	// Left for later stays so while it is missing.
	s.GoOnDownloading(context.Background())

	if got := c.said(); got != "" || s.localModelNow().Running {
		t.Fatalf("before the press it asked for %q", got)
	}

	if w := tell(s, "POST", "/api/models/local", "127.0.0.1:5555", "", windowKey); w.Code != http.StatusOK {
		t.Fatalf("the press: %d %s", w.Code, w.Body)
	}

	until(t, "everything is here", func() bool { return !s.localModelNow().Running })

	if got := c.said(); got != "Ollama,bge-m3,llama3.2:3b" {
		t.Errorf("the press asked for %q", got)
	}

	now := localNow(t, s)
	cfg := s.brain.Settings()

	if len(now.Pieces) != 0 || now.CannotAnswer || now.Failed != "" {
		t.Errorf("after it: %+v", now)
	}

	if len(cfg.DownloadPressed) != 0 || cfg.ModelLater || cfg.OllamaModel != "llama3.2:3b" || cfg.ModelChosen {
		t.Errorf("the settings after it: pressed %v, later %v, model %s, chosen %v",
			cfg.DownloadPressed, cfg.ModelLater, cfg.OllamaModel, cfg.ModelChosen)
	}
}

// What was pressed for goes on after a restart, and nothing beside it.
func TestADownloadCutShortGoesOnAfterARestart(t *testing.T) {
	s, c := withStandInComputer(t, "Ollama")

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.DownloadPressed = []string{"bge-m3"} }); err != nil {
		t.Fatal(err)
	}

	s.GoOnDownloading(context.Background())
	until(t, "it has ended", func() bool { return !s.localModelNow().Running })

	if got := c.said(); got != "bge-m3" {
		t.Errorf("it went on with %q, and bge-m3 was pressed for", got)
	}
}

// A model left for later that came another way is no longer left for later.
func TestAModelThatCameSinceIsNoLongerLeftForLater(t *testing.T) {
	s, c := withStandInComputer(t, "Ollama", "bge-m3", "llama3.2:3b")

	s.GoOnDownloading(context.Background())
	until(t, "it is written down", func() bool { return !s.brain.Settings().ModelLater })

	if got := c.said(); got != "" {
		t.Errorf("it asked for %q", got)
	}
}

// A pause is the person's word: the next start does not go on by itself.
func TestAPausedDownloadDoesNotGoOnByItself(t *testing.T) {
	s, c := withStandInComputer(t, "Ollama", "bge-m3")
	c.hold = make(chan struct{})

	if w := tell(s, "POST", "/api/models/local", "127.0.0.1:5555", "", windowKey); w.Code != http.StatusOK {
		t.Fatalf("the press: %d %s", w.Code, w.Body)
	}

	if got := s.brain.Settings().DownloadPressed; !slices.Equal(got, []string{"llama3.2:3b"}) {
		t.Errorf("what was pressed for is written down as %v", got)
	}

	until(t, "it is coming", func() bool { return len(pullsNow(t, s).Pulls) == 1 && c.said() != "" })

	if w := tell(s, "POST", "/api/models/pull/pause", "127.0.0.1:5555", `{"name":"llama3.2:3b"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("the pause: %d %s", w.Code, w.Body)
	}

	until(t, "it has stopped", func() bool { return !s.localModelNow().Running })

	s.GoOnDownloading(context.Background())

	if got := s.brain.Settings(); len(got.DownloadPressed) != 0 || !got.ModelLater || s.localModelNow().Running {
		t.Errorf("after a pause: pressed %v, later %v", got.DownloadPressed, got.ModelLater)
	}

	if now := localNow(t, s); !now.CannotAnswer || now.Failed != "" {
		t.Errorf("after a pause it says %+v", now)
	}
}

// Nothing is started that has no room, that cannot be seen, or from a device
// away from the computer.
func TestThePressIsRefusedWhereItCannotBe(t *testing.T) {
	s, c := withStandInComputer(t)

	c.enough = false
	if w := tell(s, "POST", "/api/models/local", "127.0.0.1:5555", "", windowKey); w.Code != http.StatusConflict {
		t.Errorf("with no room: %d", w.Code)
	}

	c.enough, c.silent = true, true
	if w := tell(s, "POST", "/api/models/local", "127.0.0.1:5555", "", windowKey); w.Code != http.StatusConflict {
		t.Errorf("with an Ollama that is silent: %d", w.Code)
	}

	if w := tell(s, "POST", "/api/models/local", "192.168.1.9:5555", "", nil); w.Code < 400 {
		t.Errorf("from another device: %d", w.Code)
	}

	// Another program on this computer has no window key.
	for _, path := range []string{"/api/models/local", "/api/models/pull", "/api/parts/install",
		"/api/provision/install", "/api/projects/7/start"} {
		if w := tell(s, "POST", path, "127.0.0.1:5555", `{"name":"tiny:1b"}`, nil); w.Code != http.StatusForbidden {
			t.Errorf("%s from another program here: %d", path, w.Code)
		}
	}

	if !decisionRoute("/api/models/local") {
		t.Error("the button is not among the decisions made at the computer")
	}

	if got := c.said(); got != "" || len(s.brain.Settings().DownloadPressed) != 0 {
		t.Errorf("something was asked for: %q", got)
	}
}

// The card in the window: the price before the press, no request without it,
// over the conversation only while nothing can answer.
func TestTheCardNamesThePriceAndWaitsForThePress(t *testing.T) {
	got := runFirst(t, `
document.readyState = 'complete';
const inSettings = h('div', { id: 'prefs-local', hidden: '' });
const inTalk = h('div', { id: 'cc-local', hidden: '' });
body.appendChild(inSettings); body.appendChild(inTalk);
let now = { pieces: [
  { name: 'Ollama', what: 'runs', bytes: 1545470208 },
  { name: 'bge-m3', what: 'remembers', bytes: 1157672605 },
  { name: 'llama3.2:3b', what: 'answers', bytes: 2019393189 } ],
  total: 4722536002, room: 5712112564, free: 50000000000, enough: true, cannot_answer: true, running: false, percent: -1 };
answers['GET /api/models/local'] = () => ({ body: now });
answers['POST /api/models/local'] = () => { now = Object.assign({}, now, { running: true, now: 'Ollama', percent: 12 }); return { body: now }; };
load('localmodel.js');
await settle();
const texts = (box) => box.querySelectorAll('li').map((l) => l.textContent);
const button = (box) => box.querySelector('button');
out.shown = [inSettings.hidden, inTalk.hidden, texts(inTalk), button(inTalk).textContent, posts.length];
out.room = inTalk.querySelectorAll('.dl-note').map((n) => n.textContent)[1];
press(button(inTalk));
await settle();
out.pressed = [posts.map((p) => p.split(' ')[0]), inTalk.querySelector('.dl-title').textContent, inTalk.querySelector('.dl-state').textContent, button(inTalk).textContent];

answers['POST /api/models/local/stop'] = () => { now = Object.assign({}, now, { stopping: true }); return { body: now }; };
press(button(inTalk));
await settle();
out.stopping = [posts.map((p) => p.split(' ')[0]), inTalk.querySelector('.dl-title').textContent, button(inTalk).disabled];
now = { pieces: [], total: 0, enough: true, silent: true, cannot_answer: true, running: true, percent: -1 };
await window.pnLocalModel.look();
out.waiting = inTalk.querySelector('.dl-title').textContent;
now = { pieces: [
  { name: 'Ollama', what: 'runs', bytes: 1545470208 },
  { name: 'bge-m3', what: 'remembers', bytes: 1157672605 },
  { name: 'llama3.2:3b', what: 'answers', bytes: 2019393189 } ],
  total: 4722536002, room: 5712112564, free: 50000000000, enough: true, cannot_answer: true, running: true, percent: 12 };

now = Object.assign({}, now, { running: false, now: '', enough: false, free: 1000000000 });
await window.pnLocalModel.look();
out.short = [button(inSettings).disabled, inSettings.querySelector('.is-bad').textContent];

now = Object.assign({}, now, { enough: true, cannot_answer: false, pieces: [now.pieces[1]], total: 1157672605 });
await window.pnLocalModel.look();
out.memory = [inSettings.hidden, inTalk.hidden, inSettings.querySelector('.dl-title').textContent];

now = { pieces: [], total: 0, enough: true, cannot_answer: false, running: false, percent: -1 };
await window.pnLocalModel.look();
out.done = [inSettings.hidden, inTalk.hidden, inSettings.children.length];
`)

	want(t, got, map[string]string{
		"shown": `[false,false,["lm.runs{\"name\":\"Ollama\",\"size\":\"1.5 GB\"}","lm.remembers{\"name\":\"bge-m3\",\"size\":\"1.2 GB\"}",` +
			`"lm.answers{\"name\":\"llama3.2:3b\",\"size\":\"2.0 GB\"}"],"lm.get{\"size\":\"4.7 GB\"}",0]`,
		"room":     `"lm.room{\"room\":\"5.8 GB\",\"free\":\"50.0 GB\"}"`,
		"pressed":  `[["/api/models/local"],"lm.coming{\"name\":\"Ollama\"}","12 %","lm.stop"]`,
		"stopping": `[["/api/models/local","/api/models/local/stop"],"lm.coming{\"name\":\"Ollama\"}",true]`,
		"waiting":  `"lm.waiting"`,
		"short":    `[true,"lm.short{\"room\":\"5.8 GB\",\"free\":\"1.0 GB\"}"]`,
		"memory":   `[false,true,"lm.memory"]`,
		"done":     `[true,true,0]`,
	})
}

// Paused from its own card while the button waits for the same model: the
// pause holds, and the button does not start it again.
func TestAPauseHoldsWhileTheButtonWaitsForThatModel(t *testing.T) {
	s, c := withStandInComputer(t, "Ollama", "bge-m3")
	c.hold = make(chan struct{})

	if w := tell(s, "POST", "/api/models/pull", "127.0.0.1:5555", `{"name":"llama3.2:3b"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("its own card: %d %s", w.Code, w.Body)
	}

	until(t, "it is coming", func() bool { return c.said() != "" })

	if w := tell(s, "POST", "/api/models/local", "127.0.0.1:5555", "", windowKey); w.Code != http.StatusOK {
		t.Fatalf("the press: %d %s", w.Code, w.Body)
	}

	until(t, "the button waits for it", func() bool { return s.localModelNow().Now == "llama3.2:3b" })

	if w := tell(s, "POST", "/api/models/pull/pause", "127.0.0.1:5555", `{"name":"llama3.2:3b"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("the pause: %d %s", w.Code, w.Body)
	}

	time.Sleep(1500 * time.Millisecond)

	if got := c.said(); got != "llama3.2:3b" {
		t.Errorf("after the pause it was asked for again: %q", got)
		close(c.hold)
	}

	until(t, "the button has stopped", func() bool { return !s.localModelNow().Running })
}

// A key that privacy keeps from answering answers nothing: the button and its
// line are there. One that may answer needs no model here.
func TestAKeyHeldBackByPrivacyDoesNotHideTheButton(t *testing.T) {
	for privacy, want := range map[string]bool{"private": true, "open": false} {
		s, _ := withStandInComputer(t)

		if _, err := s.brain.ChangeConfig(func(cfg *config.Config) {
			cfg.Privacy, cfg.ProviderKeys = privacy, map[string]string{"anthropic": "sk-ant-not-a-real-one"}
		}); err != nil {
			t.Fatal(err)
		}

		if got := localNow(t, s); got.CannotAnswer != want {
			t.Errorf("privacy %q: cannot answer %v, want %v", privacy, got.CannotAnswer, want)
		}
	}
}

// The model somebody chose has gone and another came by the button: that one
// answers from the next question on, and not only after a restart.
func TestTheModelThatCameAnswersInPlaceOfAChosenOneThatIsGone(t *testing.T) {
	s, _ := withStandInComputer(t, "Ollama", "bge-m3")

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) {
		cfg.OllamaModel, cfg.ModelChosen = "mistral:7b", true
	}); err != nil {
		t.Fatal(err)
	}

	if w := tell(s, "POST", "/api/models/local", "127.0.0.1:5555", "", windowKey); w.Code != http.StatusOK {
		t.Fatalf("the press: %d %s", w.Code, w.Body)
	}

	until(t, "it is here", func() bool { return !s.localModelNow().Running })

	if got := s.brain.Settings(); got.OllamaModel != "llama3.2:3b" || got.ModelChosen {
		t.Errorf("it still asks for %s (chosen %v)", got.OllamaModel, got.ModelChosen)
	}
}

// A download that goes on by itself starts nothing on a disk that has filled
// up since, and stays written down.
func TestGoingOnStartsNothingWithoutRoom(t *testing.T) {
	s, c := withStandInComputer(t, "Ollama")
	c.enough = false

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.DownloadPressed = []string{"bge-m3"} }); err != nil {
		t.Fatal(err)
	}

	s.GoOnDownloading(context.Background())
	until(t, "it has ended", func() bool { return !s.localModelNow().Running })

	if got := c.said(); got != "" || s.localModelNow().Failed == "" || len(s.brain.Settings().DownloadPressed) != 1 {
		t.Errorf("asked for %q, failed %q, pressed %v", got, s.localModelNow().Failed, s.brain.Settings().DownloadPressed)
	}
}

// A model that came another way, from setup opened beside the assistant or a
// terminal, answers from then on too.
func TestAModelThatCameFromElsewhereAnswersWithoutARestart(t *testing.T) {
	s, c := withStandInComputer(t, "Ollama", "bge-m3")

	if got := localNow(t, s); !got.CannotAnswer {
		t.Fatalf("with no model: %+v", got)
	}

	c.arrive("llama3.2:3b")
	localNow(t, s)

	if got := s.brain.Settings().OllamaModel; got != "llama3.2:3b" {
		t.Errorf("it still asks for %s", got)
	}
}

// While Ollama is silent nothing here answers, and the window says so over
// the conversation, unless an online model does.
func TestASilentOllamaIsSaidOverTheConversation(t *testing.T) {
	s, c := withStandInComputer(t, "Ollama")
	c.silent = true
	c.here["bge-m3"], c.here["llama3.2:3b"] = true, true

	if got := localNow(t, s); !got.Silent || !got.CannotAnswer {
		t.Errorf("with a silent Ollama: %+v", got)
	}

	got := runFirst(t, `
document.readyState = 'complete';
const inSettings = h('div', { id: 'prefs-local', hidden: '' });
const inTalk = h('div', { id: 'cc-local', hidden: '' });
body.appendChild(inSettings); body.appendChild(inTalk);
answers['GET /api/models/local'] = () => ({ body: { pieces: [], total: 0, enough: true, silent: true, cannot_answer: true, running: false, percent: -1 } });
load('localmodel.js');
await settle();
out.said = [inSettings.hidden, inTalk.hidden, inTalk.querySelectorAll('.dl-title').map((n) => n.textContent), inTalk.querySelectorAll('button').length];
`)

	want(t, got, map[string]string{"said": `[true,false,["lm.silent"],0]`})
}

// "Continue" and then "Pause", or "Hide", on the card of a download that
// failed: neither goes on by itself at the next start.
func TestADownloadDeclinedAfterItFailedDoesNotGoOn(t *testing.T) {
	const name = `{"name":"llama3.2:3b"}`

	for _, how := range []string{"/api/models/pull/pause", "/api/models/pull/forget"} {
		s, c := withStandInComputer(t, "Ollama", "bge-m3")
		c.hold = make(chan struct{})

		if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.DownloadPressed = []string{"llama3.2:3b"} }); err != nil {
			t.Fatal(err)
		}

		if w := tell(s, "POST", "/api/models/pull", "127.0.0.1:5555", name, windowKey); w.Code != http.StatusOK {
			t.Fatalf("continue: %d %s", w.Code, w.Body)
		}

		until(t, "it is coming", func() bool { return c.said() != "" })

		if how == "/api/models/pull/forget" {
			s.pulls.end("llama3.2:3b", true)
		}

		if w := tell(s, "POST", how, "127.0.0.1:5555", name, windowKey); w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", how, w.Code, w.Body)
		}

		if left := s.brain.Settings().DownloadPressed; len(left) != 0 {
			t.Errorf("after %s it would go on with %v", how, left)
		}
	}
}

// Stop ends the button's download at whatever part it is, Ollama's own
// archive too; nothing after it is asked for and nothing goes on by itself.
func TestStopEndsTheButtonsDownload(t *testing.T) {
	for _, at := range []string{"Ollama", "llama3.2:3b"} {
		here := []string{}
		if at != "Ollama" {
			here = []string{"Ollama", "bge-m3"}
		}

		s, c := withStandInComputer(t, here...)
		c.hold = make(chan struct{})

		if at == "Ollama" {
			installOllamaHere = func(_ context.Context, w *percentWriter) error {
				c.mu.Lock()
				c.asked = append(c.asked, "Ollama")
				c.mu.Unlock()

				for !w.Stopped() {
					time.Sleep(5 * time.Millisecond)
				}

				return preflight.ErrPaused
			}
		}

		if w := tell(s, "POST", "/api/models/local", "127.0.0.1:5555", "", windowKey); w.Code != http.StatusOK {
			t.Fatalf("the press: %d %s", w.Code, w.Body)
		}

		until(t, "it is coming", func() bool { return c.said() == at })

		if w := tell(s, "POST", "/api/models/local/stop", "127.0.0.1:5555", "", windowKey); w.Code != http.StatusOK {
			t.Fatalf("stop: %d %s", w.Code, w.Body)
		}

		until(t, "it has stopped", func() bool { return !s.localModelNow().Running })
		s.GoOnDownloading(context.Background())

		if now := s.localModelNow(); now.Failed != "" || now.Running || now.Stopping || c.said() != at || len(s.brain.Settings().DownloadPressed) != 0 {
			t.Errorf("stopped at %s: %+v, asked %s, pressed %v", at, now, c.said(), s.brain.Settings().DownloadPressed)
		}
	}
}

// An Ollama address changed while the assistant runs is the one its models
// are downloaded into and removed from at once.
func TestAChangedOllamaAddressIsAskedAtOnce(t *testing.T) {
	s := plain(t, config.ReachHere)
	was := preflight.OllamaURL()

	t.Cleanup(func() { preflight.AskOllamaAt(was) })

	const other = "http://127.0.0.1:11555"

	if w := tell(s, "POST", "/api/providers/connect", "127.0.0.1:5555", `{"provider":"ollama","url":"`+other+`"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}

	if got := preflight.OllamaURL(); got != other {
		t.Errorf("still asked at %s", got)
	}
}

// A press while the one before it is still stopping is refused, not lost.
func TestAPressWhileItStopsIsRefused(t *testing.T) {
	s, _ := withStandInComputer(t)

	s.local.mu.Lock()
	s.local.running, s.local.stopping = true, true
	s.local.mu.Unlock()

	w := tell(s, "POST", "/api/models/local", "127.0.0.1:5555", "", windowKey)

	s.local.mu.Lock()
	s.local.running, s.local.stopping = false, false
	s.local.mu.Unlock()

	if w.Code != http.StatusConflict || len(s.brain.Settings().DownloadPressed) != 0 {
		t.Errorf("%d, pressed %v", w.Code, s.brain.Settings().DownloadPressed)
	}
}

// The same after a pause from the model's own card, while that lands.
func TestAPressWhileACardsPauseLandsIsRefused(t *testing.T) {
	s, c := withStandInComputer(t, "Ollama", "bge-m3")
	c.hold = make(chan struct{})

	if w := tell(s, "POST", "/api/models/local", "127.0.0.1:5555", "", windowKey); w.Code != http.StatusOK {
		t.Fatalf("the press: %d %s", w.Code, w.Body)
	}

	until(t, "it is coming", func() bool { return len(pullsNow(t, s).Pulls) == 1 && c.said() != "" })

	// What is missing is asked once the download has ended, before its press
	// is let go of.
	answer := make(chan int, 1)

	c.mu.Lock()
	c.asks = func() {
		answer <- tell(s, "POST", "/api/models/local", "127.0.0.1:5555", "", windowKey).Code
	}
	c.mu.Unlock()

	if w := tell(s, "POST", "/api/models/pull/pause", "127.0.0.1:5555", `{"name":"llama3.2:3b"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("the pause: %d %s", w.Code, w.Body)
	}

	select {
	case code := <-answer:
		if code != http.StatusConflict {
			t.Errorf("the press while it lands: %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Error("nothing asked what is missing")
	}

	until(t, "it has stopped", func() bool { return !s.localModelNow().Running })
}

// What a device that only asks is refused, as the server answers it, is said
// in the page's language by the real desk.js.
func TestADeviceThatOnlyAsksIsToldSoInThePagesLanguage(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	s, _ := guarded(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Limited)

	answer := askWith(s, "POST", "/api/models/pull", "192.168.1.9:4000", `{"name":"x"}`, phone)
	if answer.Code != http.StatusForbidden {
		t.Fatalf("it was let in: %d", answer.Code)
	}

	dir := t.TempDir()
	for _, name := range []string{"i18n.js", "desk.js"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(readAsset(t, "js/"+name)), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(dir, "run.js"), []byte(`
const fs = require('fs');
Object.defineProperty(globalThis, 'navigator', { value: { language: 'bg' }, configurable: true });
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
for (const f of ['i18n.js', 'desk.js']) (0, eval)(fs.readFileSync(__dirname + '/' + f, 'utf8'));
process.stdout.write(window.pnDesk.refusedSaying(403, JSON.parse(process.argv[2])));
`), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command("node", filepath.Join(dir, "run.js"), answer.Body.String()).CombinedOutput()
	if err != nil || string(out) != "Това се прави на компютъра, в прозореца на асистента." {
		t.Errorf("the page says %q, %v", out, err)
	}
}

// A model is removed from an Ollama that answers without a command here too,
// as it is downloaded into one.
func TestAModelIsRemovedWithoutTheCommand(t *testing.T) {
	s, _ := withStandInComputer(t)
	asked := make(chan string, 1)

	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			asked <- r.URL.Path
		}
	}))
	defer ollama.Close()

	was := preflight.OllamaURL()
	preflight.AskOllamaAt(ollama.URL)
	defer preflight.AskOllamaAt(was)

	t.Setenv("PATH", t.TempDir())

	if w := tell(s, "POST", "/api/models/remove", "127.0.0.1:5555", `{"name":"some-model:1b"}`, windowKey); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}

	select {
	case path := <-asked:
		if path != "/api/delete" {
			t.Errorf("it asked %s", path)
		}
	case <-time.After(5 * time.Second):
		t.Error("the Ollama that has it was not asked to remove it")
	}
}
