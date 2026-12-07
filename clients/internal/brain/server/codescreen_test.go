package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/orchestrator"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The Code screen's routes (interface 2.0, step 6). Accepting writes into
 * a person's folder and allowing a command runs it, so no program on this
 * computer may post here without the window's key, nor read a project's
 * files through it; a paired device without every right may do neither
 * (at the desk only, as the documents are).
 */

func TestTheCodeScreenIsTheWindowsOwnAndAtTheDeskOnly(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Limited)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")
	phone := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	for _, c := range []struct{ method, path string }{
		{"GET", "/api/code"}, {"POST", "/api/code/start"}, {"POST", "/api/code/answer"}, {"POST", "/api/code/fix"},
		{"POST", "/api/code/cancel"}, {"POST", "/api/code/accept"}, {"POST", "/api/code/undo/1"},
	} {
		*got = false

		if w := askWith(s, c.method, c.path, here, "", nil); w.Code != http.StatusForbidden || *got {
			t.Errorf("another program here: %s %s gave %d (reached %v)", c.method, c.path, w.Code, *got)
		}

		*got = false

		if askWith(s, c.method, c.path, here, "", windowKey); !*got {
			t.Errorf("the window did not reach %s %s", c.method, c.path)
		}

		*got = false

		if w := askWith(s, c.method, c.path, "192.168.1.9:4000", "", phone); *got {
			t.Errorf("a paired device reached %s %s (%d)", c.method, c.path, w.Code)
		}
	}
}

// codeModel is a stand-in model for the agent: it reads the report, adds
// a due column and a test, and finishes. Never a real model.
type codeModel struct {
	mu    sync.Mutex
	round int
}

func (*codeModel) Name() string                   { return llm.Local }
func (*codeModel) Available(context.Context) bool { return true }

func (m *codeModel) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !strings.Contains(req.Messages[0].Content, "coding agent") {
		return llm.Response{}, errors.New("only the coding agent is answered here")
	}

	m.round++

	calls := []llm.ToolCall{
		{ID: "1", Name: "read_file", Arguments: json.RawMessage(`{"path":"report.py"}`)},
		{ID: "2", Name: "write_file", Arguments: json.RawMessage(`{"path":"report.py","content":"rows = [] # due\n"}`)},
		{ID: "3", Name: "write_file", Arguments: json.RawMessage(`{"path":"test_report.py","content":"def test_due(): pass\n"}`)},
		{ID: "4", Name: "finish", Arguments: json.RawMessage(`{"summary":"Added a due column."}`)},
	}

	if m.round > len(calls) {
		return llm.Response{Content: "done"}, nil
	}

	return llm.Response{ToolCalls: calls[m.round-1 : m.round]}, nil
}

func codePost(t *testing.T, url, body string) (int, map[string]any) {
	t.Helper()

	res, err := http.Post(url, "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var out map[string]any

	json.NewDecoder(res.Body).Decode(&out)

	return res.StatusCode, out
}

func codeScreen(t *testing.T, base string) map[string]any {
	t.Helper()

	var out map[string]any

	windowGet(t, base+"/api/code", &out)

	return out
}

func waitForCode(t *testing.T, base, state string) map[string]any {
	t.Helper()

	deadline := time.Now().Add(20 * time.Second)

	for time.Now().Before(deadline) {
		screen := codeScreen(t, base)

		if run, _ := screen["run"].(map[string]any); run != nil && run["state"] == state {
			return screen
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("the agent did not reach %s: %v", state, codeScreen(t, base))

	return nil
}

// A task in a folder, with a stand-in model: nothing reaches the folder
// until Accept, the tests are the program's, Accept writes and goes into
// What I did, Undo puts it back.
func TestTheCodeAgentFromTheScreenWithAStandInModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	ts, db, b := newServer(t)

	// Nothing of this computer's own Ollama: only the stand-in.
	b.ChangeConfigForThisRun(func(c *config.Config) { c.OllamaURL = "http://127.0.0.1:9" })
	b.Router = llm.NewRouter(llm.Mode("private"), llm.Local, &codeModel{})
	b.Orchestrator().OllamaURL = ""
	b.Orchestrator().Forget()
	b.Orchestrator().Extra = []orchestrator.Resource{{ID: "ollama:stand-in", Kind: orchestrator.Model, Title: "stand-in (local)",
		Model: "stand-in", Local: true, State: orchestrator.Available, Can: map[string]int{"tools": 1, orchestrator.Code: 5}}}

	folder := filepath.Join(home, "reports")
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "report.py"), []byte("rows = []\n"), 0o644)
	os.WriteFile(filepath.Join(folder, "Makefile"), []byte("test:\n\t@grep -q due report.py && echo '3 passed in 0.1s'\n"), 0o644)

	screen := codeScreen(t, ts.URL)
	if screen["chosen"] != "ollama:stand-in" || len(screen["models"].([]any)) != 1 {
		t.Fatalf("models %v chosen %v", screen["models"], screen["chosen"])
	}

	// Not the home folder as a whole, for an agent that may write.
	if code, out := codePost(t, ts.URL+"/api/code/start", `{"folder":"`+home+`","task":"x","model":"ollama:stand-in","access":"folder"}`); code != http.StatusBadRequest {
		t.Fatalf("the home folder was taken: %d %v", code, out)
	}

	if code, out := codePost(t, ts.URL+"/api/code/start", `{"folder":"`+folder+`","task":"Add a due column.","model":"ollama:stand-in","access":"folder"}`); code != http.StatusOK {
		t.Fatalf("start: %d %v", code, out)
	}

	// This test binary does not hold commands in (the real program does),
	// so the tests are put to the person like a command, and answered.
	screen = waitForCode(t, ts.URL, "asking")
	pending := screen["run"].(map[string]any)["pending"].(map[string]any)

	if pending["tests"] != true || pending["command"] != "make test" {
		t.Fatalf("the question: %v", pending)
	}

	if code, out := codePost(t, ts.URL+"/api/code/answer", `{"id":1,"yes":true}`); code != http.StatusOK {
		t.Fatalf("answer: %d %v", code, out)
	}

	screen = waitForCode(t, ts.URL, "ready")
	run := screen["run"].(map[string]any)

	if body, _ := os.ReadFile(filepath.Join(folder, "report.py")); string(body) != "rows = []\n" {
		t.Fatal("the folder was written before Accept")
	}

	tests := run["tests"].(map[string]any)
	if run["fresh"] != true || tests["passed"] != float64(3) || len(run["changes"].([]any)) != 2 {
		t.Fatalf("run %v", run)
	}

	// A second task while changes wait is refused, by a key the page says.
	if code, out := codePost(t, ts.URL+"/api/code/start", `{"folder":"`+folder+`","task":"More.","model":"ollama:stand-in","access":"folder"}`); code != http.StatusConflict || out["key"] != "waiting" {
		t.Fatalf("a second task: %d %v", code, out)
	}

	// Accepting what was not looked at is refused.
	if code, out := codePost(t, ts.URL+"/api/code/accept", `{"seen":"other"}`); code != http.StatusConflict || out["key"] != "shown" {
		t.Fatalf("accepted unseen: %d %v", code, out)
	}

	code, out := codePost(t, ts.URL+"/api/code/accept", `{"seen":"`+run["seen"].(string)+`"}`)
	if code != http.StatusOK {
		t.Fatalf("accept: %d %v", code, out)
	}

	if body, _ := os.ReadFile(filepath.Join(folder, "report.py")); !strings.Contains(string(body), "due") {
		t.Fatal("Accept did not write the folder")
	}

	screen = codeScreen(t, ts.URL)
	accepted := screen["accepted"].([]any)

	if screen["run"] != nil || len(accepted) != 1 {
		t.Fatalf("after accepting: %v", screen)
	}

	deeds, _ := db.Deeds(store.DeedFilter{})
	if len(deeds) == 0 || deeds[0].Tool != "code_agent" || !strings.Contains(deeds[0].Summary, "report.py") {
		t.Fatalf("What I did: %+v", deeds)
	}

	id := accepted[0].(map[string]any)["id"].(string)

	if code, out := codePost(t, ts.URL+"/api/code/undo/"+id, ``); code != http.StatusOK {
		t.Fatalf("undo: %d %v", code, out)
	}

	if body, _ := os.ReadFile(filepath.Join(folder, "report.py")); string(body) != "rows = []\n" {
		t.Fatal("Undo did not put the report back")
	}

	if _, err := os.Stat(filepath.Join(folder, "test_report.py")); err == nil {
		t.Fatal("Undo left the added test")
	}

	if code, _ := codePost(t, ts.URL+"/api/code/undo/..%2F..%2Fx", ``); code == http.StatusOK {
		t.Fatal("a path was taken as a change")
	}
}

// Tests that do not pass since the last change: Accept asks a second time.
func TestCodeWhoseTestsFailIsAcceptedOnlyOnASecondPress(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	ts, _, b := newServer(t)

	// Nothing of this computer's own Ollama: only the stand-in.
	b.ChangeConfigForThisRun(func(c *config.Config) { c.OllamaURL = "http://127.0.0.1:9" })
	b.Router = llm.NewRouter(llm.Mode("private"), llm.Local, &codeModel{})
	b.Orchestrator().OllamaURL = ""
	b.Orchestrator().Forget()
	b.Orchestrator().Extra = []orchestrator.Resource{{ID: "ollama:stand-in", Kind: orchestrator.Model,
		Model: "stand-in", Local: true, State: orchestrator.Available, Can: map[string]int{"tools": 1}}}

	folder := filepath.Join(home, "reports")
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "report.py"), []byte("rows = []\n"), 0o644)
	os.WriteFile(filepath.Join(folder, "Makefile"), []byte("test:\n\t@echo '1 failed in 0.1s'; exit 1\n"), 0o644)

	codePost(t, ts.URL+"/api/code/start", `{"folder":"`+folder+`","task":"Add a due column.","model":"ollama:stand-in","access":"folder"}`)
	waitForCode(t, ts.URL, "asking")
	codePost(t, ts.URL+"/api/code/answer", `{"id":1,"yes":true}`)
	seen := waitForCode(t, ts.URL, "ready")["run"].(map[string]any)["seen"].(string)

	if code, out := codePost(t, ts.URL+"/api/code/accept", `{"seen":"`+seen+`"}`); code != http.StatusConflict || out["key"] != "untried" {
		t.Fatalf("accepted with failing tests: %d %v", code, out)
	}

	if body, _ := os.ReadFile(filepath.Join(folder, "report.py")); string(body) != "rows = []\n" {
		t.Fatal("a refused Accept wrote the folder")
	}

	if code, out := codePost(t, ts.URL+"/api/code/accept", `{"seen":"`+seen+`","anyway":true}`); code != http.StatusOK {
		t.Fatalf("the second press: %d %v", code, out)
	}
}
