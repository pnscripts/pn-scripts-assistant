package brain

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/codeagent"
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

	if _, err := b.AcceptCode(false); err != nil {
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

// A command may write where the tools a project uses keep their caches,
// never in a folder that holds the assistant's own data.
func TestACommandMayNotWriteWhereTheAssistantKeepsItsData(t *testing.T) {
	root := t.TempDir()

	got := notHolding([]string{filepath.Dir(root), "/dev", filepath.Join(root, "x")}, root)

	if strings.Join(got, ",") != "/dev,"+filepath.Join(root, "x") {
		t.Fatalf("writable %v", got)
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

	if _, err := b.AcceptCode(false); err == nil {
		t.Error("nothing was accepted")
	}
}

// A folder too big for a working copy is said on the screen, by its word.
func TestAFolderTooBigIsSaidOnTheScreen(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	var jobs []orchestrator.Job

	b := agentBrain(t, fakeAgent{jobs: &jobs})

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
