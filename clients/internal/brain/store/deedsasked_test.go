package store

import (
	"testing"
	"time"
)

/*
 * A question said yes to went on standing in "What I did" as waiting for
 * approval, beside the line that said it was done, and was counted as
 * waiting (27.12.2026). One question is one line now, and it says how the
 * question stands.
 */
func TestADecidedQuestionNoLongerWaits(t *testing.T) {
	db := open(t)

	conv, err := db.NewConversation("A letter")
	if err != nil {
		t.Fatal(err)
	}

	ask := func(tool string) int64 {
		t.Helper()

		id, err := db.RecordInvocation(conv, tool, `{"path":"a.txt"}`, tool, "mutating")
		if err != nil {
			t.Fatal(err)
		}

		if _, err := db.AddDeed(Deed{ConversationID: conv, Tool: tool, Summary: tool, Outcome: "waiting", InvocationID: id}); err != nil {
			t.Fatal(err)
		}

		return id
	}

	decide := func(id int64, status string) {
		t.Helper()

		if moved, err := db.DecideInvocation(id, status); err != nil || !moved {
			t.Fatalf("%v (%v)", moved, err)
		}
	}

	// Four of one tool in one second, as a turn asks them: told apart by
	// their numbers and not by when they were asked.
	done, refused, running, waits := ask("write_file"), ask("write_file"), ask("write_file"), ask("write_file")

	decide(done, InvocationApproved)
	db.CompleteInvocation(done, InvocationDone, "Written.")
	db.AddDeed(Deed{ConversationID: conv, Tool: "write_file", Outcome: "done", InvocationID: done})

	decide(refused, InvocationDenied)
	db.AddDeed(Deed{ConversationID: conv, Tool: "write_file", Outcome: "refused", InvocationID: refused})

	decide(running, InvocationApproved)

	says := func(f DeedFilter) map[int64][]string {
		t.Helper()

		deeds, err := db.Deeds(f)
		if err != nil {
			t.Fatal(err)
		}

		out := map[int64][]string{}
		for _, d := range deeds {
			out[d.InvocationID] = append(out[d.InvocationID], d.Outcome)
		}

		return out
	}

	is := func(got map[int64][]string, id int64, want string) {
		t.Helper()

		if len(got[id]) != 1 || got[id][0] != want {
			t.Errorf("question %d reads %v, want %s once", id, got[id], want)
		}
	}

	got := says(DeedFilter{})
	is(got, done, "done")
	is(got, refused, "refused")
	is(got, running, DeedApproved)
	is(got, waits, "waiting")

	// Ended with its end not written down (the record could not be written):
	// said by what became of it, and never lost.
	db.CompleteInvocation(running, InvocationFailed, "No room.")
	is(says(DeedFilter{Tool: "write_file"}), running, "failed")

	// Left out before the most asked for are counted.
	if deeds, _ := db.Deeds(DeedFilter{Limit: 4}); len(deeds) != 4 {
		t.Errorf("%d of 4", len(deeds))
	}
}

// The same for what a brain wrote before a deed knew its question.
func TestADecidedQuestionFromBeforeNoLongerWaits(t *testing.T) {
	db := open(t)

	one, _ := db.NewConversation("One")
	two, _ := db.NewConversation("Two")

	ask := func(conv int64, tool string) int64 {
		t.Helper()

		id, err := db.RecordInvocation(conv, tool, `{}`, tool, "mutating")
		if err != nil {
			t.Fatal(err)
		}

		if _, err := db.AddDeed(Deed{ConversationID: conv, Tool: tool, Summary: tool, Outcome: "waiting"}); err != nil {
			t.Fatal(err)
		}

		return id
	}

	yes, no := ask(one, "write_file"), ask(one, "send_draft")
	ask(two, "write_file")

	db.DecideInvocation(yes, InvocationApproved)
	db.CompleteInvocation(yes, InvocationDone, "Written.")
	db.AddDeed(Deed{ConversationID: one, Tool: "write_file", Outcome: "done"})
	db.DecideInvocation(no, InvocationDenied)
	db.AddDeed(Deed{ConversationID: one, Tool: "send_draft", Outcome: "refused"})

	// Long ago, of the same tool: no question near it, so nothing says how it
	// ended and it stays as it was written.
	db.AddDeed(Deed{ConversationID: one, Tool: "write_file", Summary: "old", Outcome: "waiting", CreatedAt: time.Now().Add(-48 * time.Hour)})

	// And one that is not a question: a command begun for another program.
	db.AddDeed(Deed{Tool: "run_action", Result: "Started.", Outcome: "waiting", AskedBy: "p"})

	// Decided, and its end never written down (cut short): its only line.
	lost := ask(one, "move_file")
	db.DecideInvocation(lost, InvocationApproved)

	deeds, err := db.Deeds(DeedFilter{})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]int{}
	for _, d := range deeds {
		got[d.Tool+" "+d.Outcome]++
	}

	if len(deeds) != 6 || got["move_file waiting"] != 1 || got["write_file done"] != 1 || got["send_draft refused"] != 1 || got["send_draft waiting"] != 0 ||
		got["write_file waiting"] != 2 || got["run_action waiting"] != 1 {
		t.Errorf("%v", got)
	}
}
