package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/undo"
)

/*
 * The Memory screen's routes (interface 2.0, step 3): the facts with their
 * sources, forgetting and bringing back, correcting, writing the memory
 * out, what was done with whether it can be taken back, a yes given on a
 * paired device on the record as such, and Put back with every rule that
 * held before (the window's key, limited devices, protected files, a file
 * changed again since).
 */

func askWith(s *Server, method, path, from, body string, set func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = from
	r.Host = "127.0.0.1:8896"

	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}

	if set != nil {
		set(r)
	}

	w := httptest.NewRecorder()
	s.through.ServeHTTP(w, r)

	return w
}

func windowKey(r *http.Request) { r.Header.Set(DeskHeader, testDeskKey) }

const here = "127.0.0.1:5000"

func actionsOf(t *testing.T, s *Server, query string) []brain.LoggedAction {
	t.Helper()

	w := askWith(s, "GET", "/api/memory/actions"+query, here, "", windowKey)
	if w.Code != http.StatusOK {
		t.Fatalf("actions: %d %s", w.Code, w.Body.String())
	}

	var out struct {
		Actions []brain.LoggedAction `json:"actions"`
	}

	_ = json.Unmarshal(w.Body.Bytes(), &out)

	return out.Actions
}

func TestAYesOnADeviceIsOnTheRecordAndAFileCanBePutBack(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	db := s.brain.DB
	dir := t.TempDir()

	card := func(name, before string) (string, int64) {
		target := filepath.Join(dir, name)

		if before != "" {
			if err := os.WriteFile(target, []byte(before), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		args, _ := json.Marshal(map[string]string{"path": target, "content": "written by the assistant"})

		id, err := db.RecordInvocation(0, "write_file", string(args), "Write "+target, "mutating")
		if err != nil {
			t.Fatal(err)
		}

		return target, id
	}

	phone, onPhone := card("from-the-phone.txt", "the person's own words")
	desk, atDesk := card("at-the-desk.txt", "")

	offer, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(offer, "phone", "192.168.1.9")
	carry := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	if w := askWith(s, "POST", "/api/approvals/"+itoa(onPhone)+"/approve", "192.168.1.9:4000", "", carry); w.Code != 200 {
		t.Fatalf("the phone's yes: %d %s", w.Code, w.Body.String())
	}

	if w := askWith(s, "POST", "/api/approvals/"+itoa(atDesk)+"/approve", here, "", windowKey); w.Code != 200 {
		t.Fatalf("the window's yes: %d %s", w.Code, w.Body.String())
	}

	actions := actionsOf(t, s, "?kind=files")
	if len(actions) != 2 {
		t.Fatalf("%+v", actions)
	}

	byFile := map[string]brain.LoggedAction{}
	for _, a := range actions {
		byFile[a.File] = a
	}

	p, d := byFile["from-the-phone.txt"], byFile["at-the-desk.txt"]

	if p.DecidedOn != store.DecidedOnDevice || d.DecidedOn != "" {
		t.Errorf("where each was decided: phone %q, desk %q", p.DecidedOn, d.DecidedOn)
	}

	if p.TakenBack != "yes" || p.Undo != brain.UndoReady || d.Undo != brain.UndoReady {
		t.Errorf("phone %+v desk %+v", p, d)
	}

	// The preview says what comes back, before anything is done.
	w := askWith(s, "GET", "/api/memory/putback?deed="+itoa(p.ID), here, "", windowKey)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"file":"from-the-phone.txt"`) {
		t.Fatalf("preview: %d %s", w.Code, w.Body.String())
	}

	if body, _ := os.ReadFile(phone); string(body) != "written by the assistant" {
		t.Fatalf("the preview changed the file: %q", body)
	}

	// Put back: the person's words again, and on the record.
	if w := askWith(s, "POST", "/api/memory/putback", here, `{"deed":`+itoa(p.ID)+`}`, windowKey); w.Code != 200 {
		t.Fatalf("put back: %d %s", w.Code, w.Body.String())
	}

	if body, _ := os.ReadFile(phone); string(body) != "the person's own words" {
		t.Fatalf("not put back: %q", body)
	}

	// A file the assistant created goes, from a device with every right.
	if w := askWith(s, "POST", "/api/memory/putback", "192.168.1.9:4000", `{"deed":`+itoa(d.ID)+`}`, carry); w.Code != 200 {
		t.Fatalf("put back from the phone: %d %s", w.Code, w.Body.String())
	}

	if _, err := os.Stat(desk); !os.IsNotExist(err) {
		t.Error("the file the assistant created is still there")
	}

	after := actionsOf(t, s, "")
	if len(after) != 4 || after[0].Tool != "put_it_back" || after[0].DecidedOn != store.DecidedOnDevice ||
		after[1].Tool != "put_it_back" || after[1].Undo != brain.UndoReady {
		t.Fatalf("%+v", after)
	}

	// The first change is now behind a later one: not offered, and refused.
	for _, a := range after {
		if a.ID == p.ID && a.Undo != brain.UndoLater {
			t.Errorf("the put-back change still says %q", a.Undo)
		}
	}

	if w := askWith(s, "POST", "/api/memory/putback", here, `{"deed":`+itoa(p.ID)+`}`, windowKey); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"later"`) {
		t.Errorf("a change behind a later one was put back: %d %s", w.Code, w.Body.String())
	}

	// And the put back itself can be taken back.
	if w := askWith(s, "POST", "/api/memory/putback", here, `{"deed":`+itoa(after[1].ID)+`}`, windowKey); w.Code != 200 {
		t.Fatalf("taking back the put back: %d %s", w.Code, w.Body.String())
	}

	if body, _ := os.ReadFile(phone); string(body) != "written by the assistant" {
		t.Errorf("the put back was not taken back: %q", body)
	}
}

// A protected file is put back only through the conversation, which asks.
func TestAProtectedFileIsNotPutBackFromTheScreen(t *testing.T) {
	s := plain(t, config.ReachHere)
	s.Handler()

	dir := filepath.Join(t.TempDir(), ".ssh")
	_ = os.MkdirAll(dir, 0o700)
	target := filepath.Join(dir, "config")
	_ = os.WriteFile(target, []byte("Host old"), 0o600)

	undo.Keep(s.brain.Root, target, "written")
	_ = os.WriteFile(target, []byte("Host new"), 0o600)

	id, err := s.brain.DB.AddDeed(store.Deed{Tool: "write_file", Summary: "Write", Outcome: "done", Changes: true,
		Touched: target, CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}

	w := askWith(s, "POST", "/api/memory/putback", here, `{"deed":`+itoa(id)+`}`, windowKey)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"protected"`) {
		t.Errorf("a protected file: %d %s", w.Code, w.Body.String())
	}

	if body, _ := os.ReadFile(target); string(body) != "Host new" {
		t.Errorf("a protected file was put back: %q", body)
	}
}

// Another program on this computer reads and changes none of it, and a
// device paired with limited rights neither.
func TestTheMemoryScreenIsTheWindowsAndNotALimitedDevices(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Limited)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")
	limited := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	routes := []struct{ method, path string }{
		{"GET", "/api/memory/facts"}, {"GET", "/api/memory/actions"}, {"GET", "/api/memory/putback?deed=1"},
		{"POST", "/api/memory/facts/1/forget"}, {"POST", "/api/memory/facts/1/back"},
		{"POST", "/api/memory/facts/1/correct"}, {"POST", "/api/memory/export"}, {"POST", "/api/memory/putback"},
	}

	for _, c := range routes {
		*got = false

		if w := askWith(s, c.method, c.path, here, "", nil); w.Code != http.StatusForbidden || *got {
			t.Errorf("another program here: %s %s gave %d (reached %v)", c.method, c.path, w.Code, *got)
		}

		*got = false

		if w := askWith(s, c.method, c.path, "192.168.1.9:4000", "", limited); w.Code != http.StatusForbidden || *got {
			t.Errorf("a limited device: %s %s gave %d (reached %v)", c.method, c.path, w.Code, *got)
		}

		*got = false

		if askWith(s, c.method, c.path, here, "", windowKey); !*got {
			t.Errorf("the window did not reach %s %s", c.method, c.path)
		}
	}

	// The memory map is not under the screen's prefix: unchanged for devices.
	*got = false

	if askWith(s, "GET", "/api/memory-map", "192.168.1.9:4000", "", limited); !*got {
		t.Error("the memory map became a decision")
	}
}

func TestTheFactsAreListedForgottenBroughtBackAndWrittenOut(t *testing.T) {
	s := plain(t, config.ReachHere)
	s.Handler()

	db := s.brain.DB

	doc, _ := db.AddFactFrom("document", "The lease renews every year on 18 December.", "document:/docs/Договор Хостинг Плюс.pdf", []float32{1, 0})
	said, _ := db.AddFact("conversation", "Answers in Bulgarian, short.", []float32{0, 1})

	list := func(query string) map[string]any {
		w := askWith(s, "GET", "/api/memory/facts"+query, here, "", windowKey)
		if w.Code != 200 {
			t.Fatalf("facts%s: %d %s", query, w.Code, w.Body.String())
		}

		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)

		return out
	}

	all := list("")
	facts := all["facts"].([]any)

	if len(facts) != 2 || all["total"].(float64) != 2 {
		t.Fatalf("%+v", all)
	}

	first := facts[1].(map[string]any)
	if first["from"] != brain.FromDocument || first["name"] != "Договор Хостинг Плюс.pdf" {
		t.Errorf("the document's fact: %+v", first)
	}

	if got := list("?from=documents")["facts"].([]any); len(got) != 1 {
		t.Errorf("from documents: %+v", got)
	}

	if got := list("?from=conversations&q=BULGARIAN")["facts"].([]any); len(got) != 1 {
		t.Errorf("searching: %+v", got)
	}

	if got := list("?q=" + "хостинг")["facts"].([]any); len(got) != 1 {
		t.Errorf("searching by the source's name: %+v", got)
	}

	if w := askWith(s, "POST", "/api/memory/facts/"+itoa(said)+"/forget", here, "", windowKey); w.Code != 200 {
		t.Fatalf("forget: %d %s", w.Code, w.Body.String())
	}

	if got := list("")["facts"].([]any); len(got) != 1 {
		t.Errorf("still listed after forgetting: %+v", got)
	}

	if w := askWith(s, "POST", "/api/memory/facts/"+itoa(said)+"/back", here, "", windowKey); w.Code != 200 {
		t.Fatalf("bring back: %d %s", w.Code, w.Body.String())
	}

	if w := askWith(s, "POST", "/api/memory/facts/"+itoa(doc)+"/back", here, "", windowKey); w.Code != http.StatusConflict {
		t.Errorf("a fact that was never forgotten was 'brought back': %d", w.Code)
	}

	// Corrected wording that cannot be found by meaning is not stored.
	if w := askWith(s, "POST", "/api/memory/facts/"+itoa(doc)+"/correct", here, `{"text":"   "}`, windowKey); w.Code != http.StatusBadRequest {
		t.Errorf("an empty correction: %d %s", w.Code, w.Body.String())
	}

	// Written out into the documents folder, a new file each time.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	_ = os.MkdirAll(filepath.Join(home, "Documents"), 0o755)

	var names []string

	for range 2 {
		w := askWith(s, "POST", "/api/memory/export", here, `{"lang":"bg"}`, windowKey)
		if w.Code != 200 {
			t.Fatalf("export: %d %s", w.Code, w.Body.String())
		}

		var out brain.Exported
		_ = json.Unmarshal(w.Body.Bytes(), &out)

		if filepath.Dir(out.Path) != filepath.Join(home, "Documents") || out.Facts != 2 {
			t.Fatalf("%+v", out)
		}

		body, _ := os.ReadFile(out.Path)
		info, _ := os.Stat(out.Path)

		if !strings.Contains(string(body), "Answers in Bulgarian, short.") || !strings.Contains(string(body), "от „Договор Хостинг Плюс.pdf“") ||
			info.Mode().Perm() != 0o600 {
			t.Errorf("%s (%v):\n%s", out.Path, info.Mode(), body)
		}

		names = append(names, out.Name)
	}

	if names[0] == names[1] || !strings.HasSuffix(names[1], " (2).md") {
		t.Errorf("the second export: %v", names)
	}
}
