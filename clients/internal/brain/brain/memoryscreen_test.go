package brain

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The Memory screen's brain (interface 2.0, step 3): sources in parts, a
 * correction kept findable and from its person, the kinds of action, and
 * a line that never claims more than the record shows.
 */

func TestWhereAFactCameFromIsSaidInParts(t *testing.T) {
	cases := []struct{ source, from, name string }{
		{"document:/docs/lease.pdf", FromDocument, "lease.pdf"},
		{"reading:/docs/notes.txt", FromDocument, "notes.txt"},
		{"project:/code/shop", FromProject, "shop"},
		{"browser:example.invalid", FromSite, "example.invalid"},
		{"", FromConversation, ""},
		{"you:document:/docs/lease.pdf", FromYou, "lease.pdf"},
		{"you:", FromYou, ""},
	}

	for _, c := range cases {
		from, name, _ := SourceOf(store.MemoryFact{Source: c.source})
		if from != c.from || name != c.name {
			t.Errorf("%q: %s %q, want %s %q", c.source, from, name, c.from, c.name)
		}
	}
}

func TestACorrectionIsStoredFromItsPersonAndFoundByMeaning(t *testing.T) {
	b := testBrain(t)
	b.Learner.Curator.Embedder = fixedEmbedder{}

	old, _ := b.DB.AddFactFrom("document", "Pay Ivan Ltd by the 15th.", "document:/docs/ivan.pdf", []float32{1, 0})

	newID, err := b.CorrectFact(context.Background(), old, "  Pay Ivan Ltd by the 10th.  ")
	if err != nil {
		t.Fatal(err)
	}

	rows, _ := b.MemoryFacts()
	if len(rows) != 1 || rows[0].ID != newID || rows[0].From != FromYou || rows[0].Content != "Pay Ivan Ltd by the 10th." {
		t.Fatalf("%+v", rows)
	}

	vec, _ := fixedEmbedder{}.Embed(context.Background(), "Pay Ivan Ltd by the 10th.")
	if hits, _ := b.DB.Search(vec, 1, 0.9); len(hits) != 1 || hits[0].ID != newID {
		t.Errorf("the correction is not found by meaning: %+v", hits)
	}

	// Corrected twice: still from its person, once.
	again, err := b.CorrectFact(context.Background(), newID, "Pay Ivan Ltd by the 9th.")
	if err != nil {
		t.Fatal(err)
	}

	if rows, _ := b.MemoryFacts(again); len(rows) != 1 || strings.Count(rows[0].Source, "you:") != 1 {
		t.Errorf("%+v", rows)
	}

	if _, err := b.CorrectFact(context.Background(), old, "x"); !errors.Is(err, ErrNoSuchFact) {
		t.Errorf("a replaced fact was corrected: %v", err)
	}

	if _, err := b.CorrectFact(context.Background(), again, strings.Repeat("я", MostFactWords+1)); err == nil {
		t.Error("a correction longer than the limit was taken")
	}

	b.Learner.Curator.Embedder = nil

	if _, err := b.CorrectFact(context.Background(), again, "Pay by the 8th."); !errors.Is(err, ErrNoMeaningModel) {
		t.Errorf("without a meaning model: %v", err)
	}

	if rows, _ := b.MemoryFacts(); len(rows) != 1 || rows[0].ID != again {
		t.Errorf("a failed correction changed memory: %+v", rows)
	}
}

// What a line says of an action is only what the record shows.
func TestEachActionSaysOnlyWhatTheRecordShows(t *testing.T) {
	b := testBrain(t)

	add := func(d store.Deed) {
		d.CreatedAt = time.Now()
		if _, err := b.DB.AddDeed(d); err != nil {
			t.Fatal(err)
		}
	}

	add(store.Deed{Tool: "read_file", Summary: "Read a.txt", Outcome: agent.DeedDone})
	add(store.Deed{Tool: "remind_me", Summary: "Remind", Outcome: agent.DeedDone})
	add(store.Deed{Tool: "send_email", Summary: "Send", Outcome: agent.DeedDone, Changes: true, Leaves: "mail"})
	add(store.Deed{Tool: "draft_reply", Summary: "Draft", Outcome: agent.DeedDone})
	add(store.Deed{Tool: "write_file", Summary: "Write", Outcome: agent.DeedRefused, Changes: true, Touched: "/tmp/x"})
	add(store.Deed{Tool: "write_file", Summary: "Write", Outcome: agent.DeedDone, Changes: true, Touched: "/tmp/zz-gone.txt"})

	all, err := b.ActionsLog("", 0, 50)
	if err != nil || len(all) != 6 {
		t.Fatalf("%+v %v", all, err)
	}

	byTool := func(tool, outcome string) LoggedAction {
		for _, a := range all {
			if a.Tool == tool && a.Outcome == outcome {
				return a
			}
		}

		t.Fatalf("no %s %s", tool, outcome)

		return LoggedAction{}
	}

	if a := byTool("read_file", agent.DeedDone); !a.ReadOnly || a.TakenBack != "" {
		t.Errorf("a read: %+v", a)
	}

	// A reminder writes the assistant's own records: not "only read".
	if a := byTool("remind_me", agent.DeedDone); a.ReadOnly {
		t.Errorf("a reminder said to change nothing: %+v", a)
	}

	if a := byTool("send_email", agent.DeedDone); a.TakenBack != "no" || !a.Leaves {
		t.Errorf("a sent message: %+v", a)
	}

	if a := byTool("draft_reply", agent.DeedDone); !a.Draft {
		t.Errorf("a draft: %+v", a)
	}

	if a := byTool("write_file", agent.DeedRefused); a.TakenBack != "" || a.Undo != "" {
		t.Errorf("a refused write offers a way back: %+v", a)
	}

	// Nothing kept for it (older than two weeks, say): no Put back.
	if a := byTool("write_file", agent.DeedDone); a.TakenBack != "yes" || a.Undo != UndoGone || a.File != "zz-gone.txt" {
		t.Errorf("a write whose copy is gone: %+v", a)
	}

	if _, err := b.PutBackDeed(context.Background(), byTool("write_file", agent.DeedDone).ID, ""); !errors.Is(err, ErrNothingToPutBack) {
		t.Errorf("put back with nothing kept: %v", err)
	}

	mail, _ := b.ActionsLog("mail", 0, 50)
	files, _ := b.ActionsLog("files", 0, 50)
	reminders, _ := b.ActionsLog("reminders", 0, 50)

	if len(mail) != 2 || len(files) != 2 || len(reminders) != 1 {
		t.Errorf("kinds: mail %d files %d reminders %d", len(mail), len(files), len(reminders))
	}

	if _, err := b.ActionsLog("everything", 0, 50); err == nil {
		t.Error("an unknown kind was taken")
	}
}

func TestEveryKindNamesRegisteredTools(t *testing.T) {
	b := testBrain(t)

	// Registered only with a mailbox set up.
	withMail := map[string]bool{tools.ReadEmail{}.Name(): true, tools.SendEmail{}.Name(): true, tools.SendDraft{}.Name(): true}

	for kind, names := range actionKinds {
		for _, name := range names {
			if _, ok := b.Agent.Registry.Get(name); !ok && !withMail[name] {
				t.Errorf("%s lists %s, which is no tool", kind, name)
			}
		}
	}

	for name := range map[string]bool{"read_file": true, "list_reminders": true, "what_is_on": true} {
		if !readsOnly(name) {
			t.Errorf("%s", name)
		}
	}
}

// A file written in a turn (no card) is on the record with its file, so
// the screen can offer to put it back; a read keeps none.
func TestATurnsWriteKeepsItsFileOnTheRecord(t *testing.T) {
	b := testBrain(t)

	b.recordDeed(agent.Deed{Step: agent.Step{Tool: "write_file", Summary: "Write"},
		Args: []byte(`{"path":"/tmp/zz-turn.txt","content":"x"}`), Outcome: agent.DeedDone})
	b.recordDeed(agent.Deed{Step: agent.Step{Tool: "read_file", Summary: "Read"},
		Args: []byte(`{"path":"/tmp/zz-turn.txt"}`), Outcome: agent.DeedDone})
	b.recordDeed(agent.Deed{Step: agent.Step{Tool: "write_file", Summary: "Write"},
		Args: []byte(`{"path":"/tmp/zz-waits.txt","content":"x"}`), Outcome: agent.DeedWaiting})

	deeds, _ := b.DB.Deeds(store.DeedFilter{})
	if len(deeds) != 3 || deeds[2].Touched != "/tmp/zz-turn.txt" || deeds[1].Touched != "" || deeds[0].Touched != "" {
		t.Fatalf("%+v", deeds)
	}
}
