package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/speech"
)

/*
 * The Settings screen (interface 2.0, step 9; GET /api/preferences). It is
 * read by the window, by a program here and by any paired device. Every
 * control on it posts to a route that was already there; the table below
 * is the screen's controls one by one: what widens what the assistant may
 * do (privacy opened, a company's model allowed, asking less) is taken from
 * the window only, and what narrows, or widens nothing, stays open to a
 * program on this computer and to a device elsewhere (ADR 0009, decisions
 * 7, 10 and 11).
 */

// standInModels is a stand-in for the program that runs models here, so no
// test asks the machine's own.
func standInModels(t *testing.T, s *Server, names ...string) {
	t.Helper()

	type tag struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}

	var tags []tag
	for _, n := range names {
		tags = append(tags, tag{Name: n, Size: 2_000_000_000})
	}

	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			json.NewEncoder(w).Encode(map[string]any{"models": tags})
		case "/api/ps":
			json.NewEncoder(w).Encode(map[string]any{"models": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ollama.Close)

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.OllamaURL = ollama.URL }); err != nil {
		t.Fatal(err)
	}
}

func screenOf(t *testing.T, body []byte) brain.SettingsScreen {
	t.Helper()

	var wrapped struct {
		Data brain.SettingsScreen `json:"data"`
	}

	if err := json.Unmarshal(body, &wrapped); err != nil {
		t.Fatalf("%v: %s", err, body)
	}

	if wrapped.Data.Phone != nil || wrapped.Data.Asking != "" {
		return wrapped.Data
	}

	var bare brain.SettingsScreen
	if err := json.Unmarshal(body, &bare); err != nil {
		t.Fatalf("%v: %s", err, body)
	}

	return bare
}

func limitedDevice(t *testing.T, s *Server, name, from string) (pair.Device, func(*http.Request)) {
	t.Helper()

	offer, _, _ := s.paired.Offer(pair.Limited)

	d, token, err := s.paired.Accept(offer, name, from)
	if err != nil {
		t.Fatal(err)
	}

	return d, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
}

func TestTheSettingsScreenIsReadByTheWindowAProgramAndADevice(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()
	standInModels(t, s, "llama3.2:3b", "nomic-embed-text:latest")

	if _, err := s.brain.UsePrivacy("private"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.WakeWord = "Ada" }); err != nil {
		t.Fatal(err)
	}

	phone, asPhone := limitedDevice(t, s, "Pixel", "192.168.1.9")
	tablet := deviceWithEveryRight(t, s)

	for _, c := range []who{{"the window", here, windowKey}, {"a program here", here, nil}} {
		w := askWith(s, "GET", "/api/preferences", c.from, "", c.set)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.name, w.Code, w.Body.String())
		}

		got := screenOf(t, w.Body.Bytes())

		if !got.Privacy.Private || got.Privacy.Cloud || got.Asking != string(permits.WhatIveAllowed) || got.Voice.WakeWord != "Ada" || got.Voice.Pace != 1 {
			t.Errorf("%s reads %+v", c.name, got)
		}

		if got.Phone == nil || len(got.Phone.Devices) != 2 || got.Phone.Reach != config.ReachNetwork || got.Me != nil {
			t.Errorf("%s reads the phone as %+v, me %+v", c.name, got.Phone, got.Me)
		}

		if got.ModelsStopped || len(got.Models) == 0 || got.Models[0].Name != "llama3.2:3b" {
			t.Errorf("%s reads the models as %+v (stopped %v)", c.name, got.Models, got.ModelsStopped)
		}

		// The code a phone is paired with is never here.
		if strings.Contains(w.Body.String(), `"code"`) || strings.Contains(w.Body.String(), `"hash"`) {
			t.Errorf("%s reads a code or a token's hash: %s", c.name, w.Body.String())
		}
	}

	// A device that only asks and reads still reads its own screen: itself,
	// and not the other devices.
	w := askWith(s, "GET", "/api/preferences", "192.168.1.9:4000", "", asPhone)
	if w.Code != http.StatusOK {
		t.Fatalf("a paired phone: %d %s", w.Code, w.Body.String())
	}

	got := screenOf(t, w.Body.Bytes())

	if got.Me == nil || got.Me.ID != phone.ID || got.Me.Name != "Pixel" || got.Me.Full {
		t.Errorf("the phone is told it is %+v", got.Me)
	}

	if len(got.Phone.Devices) != 1 || got.Phone.Devices[0].ID != phone.ID {
		t.Errorf("the phone reads the devices as %+v", got.Phone.Devices)
	}

	if w := askWith(s, "GET", "/api/preferences", elsewhere, "", tablet); w.Code != http.StatusOK || !screenOf(t, w.Body.Bytes()).Me.Full {
		t.Errorf("a device with every right: %d %s", w.Code, w.Body.String())
	}

	// And a stranger reads nothing.
	if w := askWith(s, "GET", "/api/preferences", "192.168.1.77:4000", "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("a device that is not paired: %d", w.Code)
	}
}

func TestTheSettingsScreenSaysWhenTheModelsCannotBeListed(t *testing.T) {
	s := plain(t, config.ReachHere)
	s.Handler()

	gone := httptest.NewServer(http.NotFoundHandler())
	url := gone.URL
	gone.Close()

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.OllamaURL = url }); err != nil {
		t.Fatal(err)
	}

	got := screenOf(t, askWith(s, "GET", "/api/preferences", here, "", windowKey).Body.Bytes())

	if !got.ModelsStopped || len(got.Models) != 0 {
		t.Errorf("with nothing answering: stopped %v, %+v", got.ModelsStopped, got.Models)
	}
}

/*
 * The screen's controls, one by one. Each row is what a control posts.
 * widens: only the window is taken. Otherwise a program here without the
 * key and a device with every right are taken too.
 */
func TestWhatWidensOnTheSettingsScreenIsTheWindowsOwn(t *testing.T) {
	type control struct {
		name   string
		start  func(s *Server)
		path   string
		body   string
		widens bool
		kept   func(s *Server) bool

		// keyOnly: its route is the window's whole for a program on this
		// computer, narrowing included (/api/permissions/, stricter than
		// the rule and written so in ADR 0009, decision 11). A device
		// elsewhere still narrows there.
		keyOnly bool
	}

	privacy := func(mode string) func(*Server) {
		return func(s *Server) {
			if _, err := s.brain.UsePrivacy(mode); err != nil {
				t.Fatal(err)
			}
		}
	}

	freedom := func(level string) func(*Server) {
		return func(s *Server) {
			if _, err := s.brain.UseFreedom(level); err != nil {
				t.Fatal(err)
			}
		}
	}

	mode := func(want string) func(*Server) bool {
		return func(s *Server) bool { return s.brain.Settings().Privacy == want }
	}

	asks := func(want permits.Freedom) func(*Server) bool {
		return func(s *Server) bool { return s.brain.Freedom() == want }
	}

	controls := []control{
		{"private mode switched off", privacy("private"), "/api/settings", `{"privacy":"research"}`, true, mode("research"), false},
		{"a company's model allowed, from private", privacy("private"), "/api/settings", `{"privacy":"open"}`, true, mode("open"), false},
		{"a company's model allowed, from research", privacy("research"), "/api/settings", `{"privacy":"open"}`, true, mode("open"), false},
		{"private mode switched on", privacy("open"), "/api/settings", `{"privacy":"private"}`, false, mode("private"), false},
		{"a company's model no longer allowed", privacy("open"), "/api/settings", `{"privacy":"research"}`, false, mode("research"), false},
		{"asking only about what matters", freedom("granted"), "/api/permissions/freedom", `{"level":"important"}`, true, asks(permits.OnlyWhatMatters), true},
		{"asking about what is new, from everything", freedom("ask"), "/api/permissions/freedom", `{"level":"granted"}`, true, asks(permits.WhatIveAllowed), true},
		{"asking about everything", freedom("important"), "/api/permissions/freedom", `{"level":"ask"}`, false, asks(permits.AskEveryTime), true},
		{"how fast it speaks", nil, "/api/settings", `{"voice_pace":1.2}`, false, func(s *Server) bool { return s.brain.Settings().VoicePace == 1.2 }, false},
		{"what it answers to", nil, "/api/settings", `{"wake_word":"Ada"}`, false, func(s *Server) bool { return s.brain.Settings().WakeWord == "Ada" }, false},
	}

	defer speech.SetPace(1)

	for _, c := range controls {
		for _, asker := range []string{"the window", "a program here without the key", "a device with every right"} {
			s := plain(t, config.ReachNetwork)
			s.Handler()

			tablet := deviceWithEveryRight(t, s)

			if c.start != nil {
				c.start(s)
			}

			before := s.brain.Settings()
			level := s.brain.Freedom()

			var w *httptest.ResponseRecorder

			switch asker {
			case "the window":
				w = askWith(s, "POST", c.path, here, c.body, windowKey)
			case "a program here without the key":
				w = askWith(s, "POST", c.path, here, c.body, nil)
			default:
				w = askWith(s, "POST", c.path, elsewhere, c.body, tablet)
			}

			taken := asker == "the window" || !c.widens

			if c.keyOnly && asker == "a program here without the key" {
				taken = false
			}

			switch {
			case taken && (w.Code != http.StatusOK || !c.kept(s)):
				t.Errorf("%s, from %s: %d %s (kept %v)", c.name, asker, w.Code, w.Body.String(), c.kept(s))

			case !taken:
				if !refusedAsWidening(w.Code, w.Body.Bytes()) {
					t.Errorf("%s, from %s, was not refused as the window's: %d %s", c.name, asker, w.Code, w.Body.String())
				}

				if now := s.brain.Settings(); now.Privacy != before.Privacy || s.brain.Freedom() != level {
					t.Errorf("%s, from %s, refused and still changed: privacy %q, asking %q", c.name, asker, now.Privacy, s.brain.Freedom())
				}

				// A device is told it is a device, so its page says its own sentence.
				if asker == "a device with every right" && refusalSaid(w.Body.Bytes())["from"] != "elsewhere" {
					t.Errorf("%s: the refusal to a device does not say so: %s", c.name, w.Body.String())
				}
			}
		}
	}
}

// How fast it speaks is heard at once, and a pace nobody understands is refused whole.
func TestThePaceIsAppliedAtOnceAndKeptWithinReason(t *testing.T) {
	defer speech.SetPace(1)

	s := plain(t, config.ReachHere)
	s.Handler()

	if w := askWith(s, "POST", "/api/settings", here, `{"voice_pace":0.9}`, windowKey); w.Code != http.StatusOK || speech.Pace() != 0.9 {
		t.Fatalf("0.9: %d %s, speaking at %v", w.Code, w.Body.String(), speech.Pace())
	}

	for _, bad := range []string{`{"voice_pace":0,"name":"Bob"}`, `{"voice_pace":5,"name":"Bob"}`, `{"voice_pace":-1,"name":"Bob"}`} {
		if w := askWith(s, "POST", "/api/settings", here, bad, windowKey); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, w.Code)
		}

		if cfg := s.brain.Settings(); cfg.VoicePace != 0.9 || cfg.Name == "Bob" || speech.Pace() != 0.9 {
			t.Errorf("%s changed something: pace %v, name %q, speaking at %v", bad, cfg.VoicePace, cfg.Name, speech.Pace())
		}
	}

	// A form that does not name the pace leaves it.
	if w := askWith(s, "POST", "/api/settings", here, `{"name":"Bob"}`, windowKey); w.Code != http.StatusOK || s.brain.Settings().VoicePace != 0.9 {
		t.Errorf("a post without the pace: %d, pace %v", w.Code, s.brain.Settings().VoicePace)
	}
}

/*
 * "Disconnect this device" on a phone: any paired device may take itself
 * away, whatever its rights, and nothing else. Before this a device that
 * only asks and reads could not (unpairing is a decision), though taking
 * itself away gives nobody anything.
 */
func TestAPairedDeviceTakesItselfAway(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	standInModels(t, s, "llama3.2:3b")

	phone, asPhone := limitedDevice(t, s, "Pixel", "192.168.1.9")
	other, asOther := limitedDevice(t, s, "Tablet", "192.168.1.11")

	paired := func(id string) bool {
		for _, d := range s.paired.List() {
			if d.ID == id {
				return true
			}
		}

		return false
	}

	// Not another device: that stays a decision.
	if w := askWith(s, "DELETE", "/api/paired/"+other.ID, "192.168.1.9:4000", "", asPhone); w.Code != http.StatusForbidden || !paired(other.ID) {
		t.Errorf("a device that only asks and reads took another away: %d", w.Code)
	}

	// At this computer there is no device to take away, with the key or without.
	for _, set := range []func(*http.Request){nil, windowKey} {
		if w := askWith(s, "DELETE", "/api/paired/me", here, "", set); w.Code != http.StatusBadRequest || !paired(phone.ID) || !paired(other.ID) {
			t.Errorf("from this computer: %d %s", w.Code, w.Body.String())
		}
	}

	// A stranger takes nobody away.
	if w := askWith(s, "DELETE", "/api/paired/me", "192.168.1.77:4000", "", nil); w.Code != http.StatusUnauthorized || !paired(phone.ID) {
		t.Errorf("a device that is not paired: %d", w.Code)
	}

	// Only by DELETE: the same address posted to takes nobody away.
	if w := askWith(s, "POST", "/api/paired/me", "192.168.1.9:4000", "{}", asPhone); w.Code == http.StatusOK || !paired(phone.ID) {
		t.Errorf("a post to the same address: %d", w.Code)
	}

	if w := askWith(s, "DELETE", "/api/paired/me", "192.168.1.9:4000", "", asPhone); w.Code != http.StatusOK {
		t.Fatalf("the phone could not take itself away: %d %s", w.Code, w.Body.String())
	}

	if paired(phone.ID) || !paired(other.ID) {
		t.Errorf("after the phone left: phone paired %v, the other paired %v", paired(phone.ID), paired(other.ID))
	}

	// Its token opens nothing any more; the other device's still does.
	if w := askWith(s, "GET", "/api/preferences", "192.168.1.9:4000", "", asPhone); w.Code != http.StatusUnauthorized {
		t.Errorf("the phone still reads after leaving: %d", w.Code)
	}

	if w := askWith(s, "GET", "/api/preferences", "192.168.1.11:4000", "", asOther); w.Code != http.StatusOK {
		t.Errorf("the other device was shut out too: %d", w.Code)
	}
}

// The one route a device may post under a decision's prefix takes away only.
func TestNothingADeviceMayDoAwayWidens(t *testing.T) {
	want := map[string]bool{"/api/programs/stop": true, "/api/paired/me": true}

	if len(awayMayDo) != len(want) {
		t.Fatalf("a device away may post to %v: each must only take something away, and be listed here with why", awayMayDo)
	}

	for _, p := range awayMayDo {
		if !want[p] {
			t.Errorf("%s is open to a device away and is not known to only take away", p)
		}
	}
}

/*
 * Review of step 9. A graphics card is known only by what the program that
 * runs models has on it at the moment it is asked, and it empties the card
 * after a while with nothing asked. The screen then said "no graphics
 * card", called the larger model in use slow and recommended a small one,
 * until the next conversation loaded a model again. What was seen once in
 * this run is kept.
 */
func TestAGraphicsCardSeenOnceIsNotForgotten(t *testing.T) {
	s := plain(t, config.ReachHere)
	s.Handler()

	var loaded atomic.Bool

	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"qwen3:14b","size":9000000000},{"name":"llama3.2:3b","size":2000000000}]}`))
		case "/api/ps":
			if loaded.Load() {
				w.Write([]byte(`{"models":[{"size_vram":12884901888}]}`))
			} else {
				w.Write([]byte(`{"models":[]}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ollama.Close)

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.OllamaURL = ollama.URL }); err != nil {
		t.Fatal(err)
	}

	read := func() brain.SettingsScreen {
		return screenOf(t, askWith(s, "GET", "/api/preferences", here, "", windowKey).Body.Bytes())
	}

	big := func(got brain.SettingsScreen) brain.ModelCard {
		for _, c := range got.Models {
			if c.Name == "qwen3:14b" {
				return c
			}
		}

		t.Fatalf("no card for the larger model: %+v", got.Models)

		return brain.ModelCard{}
	}

	// Nothing loaded yet: no card is known, and that is all that is said.
	if got := read(); got.Machine.Accelerated || got.Machine.CardGB != 0 || big(got).Fit != brain.FitsSlow {
		t.Fatalf("before anything was loaded: %+v, %+v", got.Machine, big(got))
	}

	loaded.Store(true)

	if got := read(); !got.Machine.Accelerated || got.Machine.CardGB != 12 || big(got).Fit != brain.FitsWell || !big(got).Recommended {
		t.Fatalf("with a model on the card: %+v, %+v", got.Machine, big(got))
	}

	// The card is emptied again: what was seen is still known.
	loaded.Store(false)

	if got := read(); !got.Machine.Accelerated || got.Machine.CardGB != 12 || big(got).Fit != brain.FitsWell || !big(got).Recommended {
		t.Errorf("after the card was emptied the screen forgot it: %+v, %+v", got.Machine, big(got))
	}
}

/*
 * Review of step 9. A download that failed was only written to the log,
 * so a screen that showed it as coming showed that for good. The server
 * says which downloads are under way and which did not finish, and a
 * second press while one comes starts no second download.
 */
func TestADownloadIsSaidAsComingAndAsFailed(t *testing.T) {
	s := plain(t, config.ReachHere)
	s.Handler()

	var asked atomic.Int32

	release := make(chan struct{})

	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"llama3.2:3b","size":2000000000}]}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/pull":
			asked.Add(1)
			<-release
			w.Write([]byte(`{"error":"the connection was lost"}` + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ollama.Close)

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.OllamaURL = ollama.URL }); err != nil {
		t.Fatal(err)
	}

	offered := func() brain.ModelCard {
		got := screenOf(t, askWith(s, "GET", "/api/preferences", here, "", windowKey).Body.Bytes())

		for _, c := range got.Models {
			if !c.Installed {
				return c
			}
		}

		t.Fatalf("nothing is offered to download: %+v", got.Models)

		return brain.ModelCard{}
	}

	card := offered()
	if card.Pulling || card.PullFailed {
		t.Fatalf("before any download: %+v", card)
	}

	for i := 0; i < 2; i++ {
		if w := askWith(s, "POST", "/api/models/pull", here, `{"name":"`+card.Name+`"}`, windowKey); w.Code != http.StatusOK {
			t.Fatalf("pull: %d %s", w.Code, w.Body.String())
		}
	}

	until := func(what string, ok func() bool) {
		t.Helper()

		for stop := time.Now().Add(5 * time.Second); time.Now().Before(stop); time.Sleep(10 * time.Millisecond) {
			if ok() {
				return
			}
		}

		t.Fatalf("never: %s", what)
	}

	until("the download asked for", func() bool { return asked.Load() >= 1 })

	if c := offered(); !c.Pulling || c.PullFailed {
		t.Errorf("while it comes: %+v", c)
	}

	close(release)

	until("the failure said", func() bool { c := offered(); return !c.Pulling && c.PullFailed })

	if n := asked.Load(); n != 1 {
		t.Errorf("two presses started %d downloads", n)
	}

	// Trying again is a new download, and the failure is no longer said while it comes.
	release = make(chan struct{})
	defer close(release)

	askWith(s, "POST", "/api/models/pull", here, `{"name":"`+card.Name+`"}`, windowKey)

	until("the second try under way", func() bool { c := offered(); return c.Pulling && !c.PullFailed })
}

// Review of step 9: a program that runs models and never answers must not
// keep the Settings screen waiting.
func TestTheSettingsScreenDoesNotWaitForAProgramThatHangs(t *testing.T) {
	s := plain(t, config.ReachHere)
	s.Handler()

	hang := make(chan struct{})

	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-hang }))
	t.Cleanup(func() { close(hang); ollama.Close() })

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.OllamaURL = ollama.URL }); err != nil {
		t.Fatal(err)
	}

	// The first look of a run also asks once which models there are to
	// choose its own (five seconds at most, at the start of the real
	// program); every look after it waits no longer than the screen's own
	// limit.
	askWith(s, "GET", "/api/preferences", here, "", windowKey)

	began := time.Now()
	got := screenOf(t, askWith(s, "GET", "/api/preferences", here, "", windowKey).Body.Bytes())

	if took := time.Since(began); took > brain.HowLongTheModelsAreAskedFor+2*time.Second {
		t.Errorf("the screen waited %s", took)
	}

	if !got.ModelsStopped || got.Phone == nil {
		t.Errorf("with a program that hangs: stopped %v, phone %+v", got.ModelsStopped, got.Phone)
	}
}
