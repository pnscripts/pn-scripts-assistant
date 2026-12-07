package brain

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/codeagent"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/orchestrator"
	"pn-scripts-assistant/internal/brain/tools"
)

func waitCode(t *testing.T, b *Brain, state string) codeagent.View {
	t.Helper()

	deadline := time.Now().Add(20 * time.Second)

	for time.Now().Before(deadline) {
		if s := b.CodeScreenNow(context.Background()); s.Run != nil && s.Run.State == state {
			return *s.Run
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("not %s: %+v", state, b.CodeScreenNow(context.Background()).Run)

	return codeagent.View{}
}

/*
 * The same task given to another coding agent from the Code screen: it
 * works in the copy, never in the folder, with no more than changing
 * files (even when "full" was chosen), and what it did waits to be
 * accepted like the agent's own.
 */
func TestATaskForAnotherAgentWorksInTheCopyAndWaits(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	var jobs []orchestrator.Job

	b := agentBrain(t, fakeAgent{jobs: &jobs})

	// Another agent sends what it reads to its own service: refused while
	// privacy keeps the folder here, taken when it may leave.
	b.Router = llm.NewRouter(llm.ModePrivate, llm.Local)

	if err := b.StartCode(context.Background(), CodeTask{Folder: t.TempDir(), Task: "x", Access: codeagent.InFolder,
		Agent: "claude-code"}); !errors.Is(err, ErrCodePrivacy) {
		t.Fatalf("handed over under private: %v", err)
	}

	b.Router = llm.NewRouter(llm.ModeOpen, llm.Local)

	folder := filepath.Join(t.TempDir(), "project")
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "readme.md"), []byte("x\n"), 0o644)

	if err := b.StartCode(context.Background(), CodeTask{Folder: folder, Task: "Write the notes.", Access: codeagent.Full,
		Agent: "claude-code"}); err != nil {
		t.Fatal(err)
	}

	v := waitCode(t, b, codeagent.Ready)

	if len(jobs) != 1 || jobs[0].Access != tools.ReachFolder || jobs[0].Dir == folder || !strings.HasPrefix(jobs[0].Dir, b.Root) {
		t.Fatalf("the agent was given %+v", jobs)
	}

	if _, err := os.Stat(filepath.Join(folder, "notes.md")); err == nil {
		t.Fatal("the other agent wrote the folder before Accept")
	}

	if v.Agent != "Claude Code" || len(v.Changes) != 1 || v.Changes[0].Path != "notes.md" || !v.NoTests {
		t.Fatalf("view %+v", v)
	}

	if _, err := b.AcceptCode("stale", false); !errors.Is(err, ErrCodeShown) {
		t.Fatalf("accepted without having seen the changes: %v", err)
	}

	if _, err := b.AcceptCode(v.Seen, false); err != nil {
		t.Fatal(err)
	}

	if body, _ := os.ReadFile(filepath.Join(folder, "notes.md")); string(body) != "done" {
		t.Fatal("Accept did not write the other agent's file")
	}

	accepted := b.CodeScreenNow(context.Background()).Accepted
	if len(accepted) != 1 || accepted[0].Model != "Claude Code" {
		t.Fatalf("accepted %+v", accepted)
	}
}

// The screen refuses a second task while one waits, and a folder that is
// not a project's.
func TestTheCodeScreenRefusesWhatItShould(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	var jobs []orchestrator.Job

	b := agentBrain(t, fakeAgent{jobs: &jobs})

	for _, folder := range []string{"/", home, "/etc", b.Root, "relative/path"} {
		if err := b.StartCode(context.Background(), CodeTask{Folder: folder, Task: "x", Access: codeagent.InFolder,
			Agent: "claude-code"}); err == nil {
			t.Errorf("%s was taken", folder)
		}
	}

	if err := b.StartCode(context.Background(), CodeTask{Folder: t.TempDir(), Task: "x", Access: codeagent.InFolder,
		Model: "ollama:none"}); err == nil {
		t.Error("a model that is not here was taken")
	}

	if _, err := b.AcceptCode("", false); err == nil {
		t.Error("nothing was accepted")
	}
}

// A folder too big for a working copy is said on the screen, by its word.
func TestAFolderTooBigIsSaidOnTheScreen(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	var jobs []orchestrator.Job

	b := agentBrain(t, fakeAgent{jobs: &jobs})
	b.Router = llm.NewRouter(llm.ModeOpen, llm.Local)

	defer func(n int) { codeagent.MostFiles = n }(codeagent.MostFiles)

	codeagent.MostFiles = 1

	folder := filepath.Join(t.TempDir(), "big")
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "a"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(folder, "b"), []byte("b"), 0o644)

	if err := b.StartCode(context.Background(), CodeTask{Folder: folder, Task: "x", Access: codeagent.InFolder, Agent: "claude-code"}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(10 * time.Second)

	for time.Now().Before(deadline) {
		s := b.CodeScreenNow(context.Background())

		if !s.Starting {
			if s.ProblemKey != "toobig" || s.Run != nil || len(jobs) != 0 {
				t.Fatalf("screen %+v, jobs %d", s, len(jobs))
			}

			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("still starting")
}
