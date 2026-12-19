package brain

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * A brain that 1.5.0 or 1.6.0 wrote can name stop_leftover in every place a
 * tool's name is kept: a standing yes for it, a question still waiting, a
 * line of what was done, a count of calls. 2.0.0 has no such tool. None of
 * those rows may stop the brain opening, and none of them may stop a
 * process: the yes somebody gave then was for a tool that checked the
 * leftover list, and there is nothing left to check it.
 *
 * A real process stands in for the leftover (a sleep this test starts and
 * ends), so "nothing was stopped" is seen and not assumed.
 */
func TestABrainThatStillNamesARemovedToolOpensAndStopsNothing(t *testing.T) {
	if len(tools.Removed()) == 0 {
		t.Skip("nothing has been removed")
	}

	sleeper := exec.Command("sleep", "600")
	if err := sleeper.Start(); err != nil {
		t.Skipf("no sleep to stand in for a leftover process: %v", err)
	}

	t.Cleanup(func() {
		_ = sleeper.Process.Kill()
		_, _ = sleeper.Process.Wait()
	})

	alive := func() bool { return sleeper.Process.Signal(syscall.Signal(0)) == nil }

	root := t.TempDir()

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	// What the earlier version left behind.
	args := fmt.Sprintf(`{"pid":%d,"command":"sleep 600"}`, sleeper.Process.Pid)

	conv, err := db.NewConversation("before the upgrade")
	if err != nil {
		t.Fatal(err)
	}

	waiting, err := db.RecordInvocation(conv, "stop_leftover", args, "Stop the leftover process: sleep 600", "mutating")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := db.AddDeed(store.Deed{ConversationID: conv, Tool: "stop_leftover",
		Summary: "Stop the leftover process 4242: Xvfb :137", Outcome: "done", Changes: true}); err != nil {
		t.Fatal(err)
	}

	if err := db.CountToolUse("stop_leftover", ""); err != nil {
		t.Fatal(err)
	}

	book, err := permits.Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if err := book.Remember("stop_leftover", permits.Allow, "stopping what is left running"); err != nil {
		t.Fatal(err)
	}

	// This version opens it.
	cfg := config.Default()
	cfg.Owner = "Alex"

	b := New(db, cfg, root, filepath.Join(root, "brain.sqlite"), slog.New(slog.NewTextHandler(io.Discard, nil)))

	for _, gone := range tools.Removed() {
		if _, there := b.Agent.Registry.Get(gone); there {
			t.Errorf("%s is still a tool", gone)
		}

		if _, there := b.Agent.Registry.For(gone, json.RawMessage(args)); there {
			t.Errorf("%s can still be called", gone)
		}

		for _, old := range tools.OldNames() {
			if old == gone {
				t.Errorf("%s is removed and listed as a name that still works", gone)
			}
		}
	}

	// The standing yes is still read, with everything else in the file,
	// and is a yes for nothing.
	kept := false

	for _, g := range b.Permits.List() {
		kept = kept || g.Tool == "stop_leftover"
	}

	if !kept {
		t.Error("the permissions file was not read as it was written")
	}

	// The records are still there to be read.
	deeds, err := b.DB.Deeds(store.DeedFilter{})
	if err != nil || len(deeds) != 1 || deeds[0].Tool != "stop_leftover" {
		t.Errorf("what was done before the upgrade: %v %+v", err, deeds)
	}

	used, err := b.ToolUse()
	if err != nil || len(used) != 1 || used[0].Name != "stop_leftover" {
		t.Errorf("the count from before the upgrade: %v %+v", err, used)
	}

	// The question left waiting is still shown, and a yes to it now says
	// the tool is gone and stops nothing.
	pending, err := b.PendingApprovals()
	if err != nil || len(pending) != 1 || pending[0].ID != waiting {
		t.Fatalf("the question left waiting: %v %+v", err, pending)
	}

	decided, err := b.Decide(context.Background(), waiting, true)
	if err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Errorf("a yes to a removed tool said %v", err)
	}

	if decided.Status != store.InvocationFailed {
		t.Errorf("the question ended as %q, want failed", decided.Status)
	}

	if !alive() {
		t.Fatal("a yes to a removed tool stopped the process")
	}

	if left, _ := b.PendingApprovals(); len(left) != 0 {
		t.Errorf("%d questions still wait after the answer", len(left))
	}

	// A model that remembers the name (a taught skill, a rule, an older
	// conversation) is told there is no such tool; nothing waits and
	// nothing is stopped.
	model := &askingOnce{call: llm.ToolCall{ID: "c1", Name: "stop_leftover", Arguments: json.RawMessage(args)}}

	res, err := b.Agent.Run(context.Background(), conv, model, []llm.Message{
		{Role: llm.RoleUser, Content: "Stop the leftover sleep with stop_leftover."}})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(model.told, "No such tool: stop_leftover") {
		t.Errorf("the model was told %q", model.told)
	}

	if len(res.Pending) != 0 {
		t.Errorf("%d cards wait for a tool that is gone", len(res.Pending))
	}

	if !alive() {
		t.Fatal("a call of a removed tool stopped the process")
	}

	// What stays is the list, which says where a process is stopped.
	if _, there := b.Agent.Registry.Get("leftover_processes"); !there {
		t.Error("the list of leftover processes went with it")
	}
}

/*
 * The older names kept as aliases cost the model nothing.
 *
 * 1.5.0 said 2.0.0 would remove them. Before removing anything it was
 * measured what removing them would save in what the model is shown, and
 * the answer is nothing: a name that is not offered is not sent. So they
 * stay, because a skill somebody taught it, a rule or an automatic task
 * that says "use list_todos" would stop working the day they went.
 *
 * Held here so that the reason stays true: no older name is offered, no
 * offered tool's text is longer for them, and every one still runs.
 */
func TestTheOlderNamesCostTheModelNothing(t *testing.T) {
	b := testBrain(t)

	for _, e := range tools.Extras() {
		if err := b.SetExtra(e.ID, true); err != nil {
			t.Fatal(err)
		}
	}

	old := map[string]bool{}

	for _, name := range tools.OldNames() {
		old[name] = true
	}

	if len(old) == 0 {
		t.Fatal("there are no older names to measure")
	}

	with := measureOffer(b, "with the older names")

	for _, t2 := range b.Agent.Registry.All() {
		if old[t2.Name()] {
			t.Errorf("%s is an older name and is offered", t2.Name())
		}
	}

	// Nor is one of them anywhere in the text that is sent: not as a
	// tool, not inside another tool's description or schema.
	_, wire := offerSent(b)

	for name := range old {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`).Match(wire) {
			t.Errorf("%s is an older name and is in what the model is sent", name)
		}
	}

	// And every one of them still runs, by the name it always had.
	later := map[string]bool{"read_calendar": true, "write_calendar": true, "read_email": true, "send_email": true, "send_draft": true}

	for name := range old {
		if later[name] {
			continue
		}

		tool, ok := b.Agent.Registry.For(name, json.RawMessage(`{}`))
		if !ok || tool.Name() != name || tools.IsMerged(tool) {
			t.Errorf("%s no longer runs by its own name", name)
		}
	}

	t.Logf("older names: %d kept callable, 0 offered, 0 bytes of the %d shown with everything on", len(old), with.Bytes)
}
