package brain

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * What is waiting, in the terms the tools need.
 *
 * The queue tools take an interface rather than the brain itself, because the
 * brain builds the registry and so the tools cannot import it back. This is the
 * other side of that interface, and it is deliberately thin: listing, and
 * deciding one item, with the result described rather than counted.
 */

// PendingActions lists proposed actions waiting for a yes.
func (b *Brain) PendingActions() ([]tools.QueueItem, error) {
	rows, err := b.DB.PendingInvocations()
	if err != nil {
		return nil, err
	}

	out := make([]tools.QueueItem, 0, len(rows))

	for _, row := range rows {
		// Another program's permission question is answered on its card
		// and nowhere else: "approve everything waiting" leaves it.
		if IsPermitQuestion(row) {
			continue
		}

		// Nor goal mode's question at its start: a yes there lifts a
		// goal's project limit for what it installs (goalinstalls.go).
		if IsGoalInstalls(row) {
			continue
		}

		// Nor a hire: it takes somebody new on for good, and is approved
		// on its card in the window (ADR 0009, decision 11). A device
		// elsewhere does not approve that card, and any paired device, or
		// any program here, can start a conversation and say "approve
		// what is waiting".
		if row.Tool == hireCard {
			continue
		}

		// Nor is anything else another program asked for: a conversation
		// can be started by any program on this computer, the asking one
		// included, and only the card is the window's alone (server/desk.go).
		if row.AskedBy != "" {
			continue
		}

		summary := strings.TrimSpace(row.Summary)
		if summary == "" {
			summary = row.Tool
		}

		out = append(out, tools.QueueItem{ID: row.ID, Summary: summary})
	}

	return out, nil
}

// errInstallsOnTheCard is said to anything but the card that tries to
// answer goal mode's question at its start: a conversation can be started
// by any program here, and a page read in it can ask for anything.
var errInstallsOnTheCard = errors.New("what a goal will install is answered on its card in the assistant's window")

// hireCard is the tool behind the card that asks to confirm a hire.
const hireCard = "confirm_hire"

// errHireOnTheCard is said to anything but the card that tries to approve
// a hire.
var errHireOnTheCard = errors.New("taking somebody new on is approved on its card in the assistant's window")

// errAskedOnTheCard is said to anything but the card that tries to answer
// what another program asked for.
var errAskedOnTheCard = errors.New("what another program asked for is answered on its card in the assistant's window")

// PendingLessons lists things the brain wants to remember, waiting for a yes.
func (b *Brain) PendingLessons() ([]tools.QueueItem, error) {
	rows, err := b.DB.LessonsByStatus("proposed", 100)
	if err != nil {
		return nil, err
	}

	out := make([]tools.QueueItem, 0, len(rows))

	for _, row := range rows {
		// What another program told me to remember is accepted on its
		// card in the window, not by a sentence said to me.
		if ToldByAnotherProgram(row) {
			continue
		}

		summary := strings.TrimSpace(row.Content)
		if row.Confidence == store.Unsaid {
			summary = "Keep, although its document no longer says it: " + summary
		}

		out = append(out, tools.QueueItem{ID: row.ID, Summary: summary})
	}

	return out, nil
}

// DecideAction answers one proposed action and says what became of it.
func (b *Brain) DecideAction(ctx context.Context, id int64, approve bool) (string, error) {
	// Not by number either: only the card answers another program's
	// permission question (permit.go).
	if waiting, err := b.DB.Invocation(id); err == nil && waiting != nil && IsPermitQuestion(*waiting) {
		return "", errPermitOnTheCard
	} else if err == nil && waiting != nil && waiting.AskedBy != "" {
		return "", errAskedOnTheCard
	} else if err == nil && waiting != nil && IsGoalInstalls(*waiting) {
		return "", errInstallsOnTheCard
	} else if err == nil && waiting != nil && waiting.Tool == hireCard && approve {
		// Rejecting it takes nobody on, and is said in words as before.
		return "", errHireOnTheCard
	}

	invocation, err := b.Decide(ctx, id, approve)
	if err != nil {
		return "", err
	}

	what := strings.TrimSpace(invocation.Summary)
	if what == "" {
		what = invocation.Tool
	}

	// Their yes was taken, and it is not done: the office decides too.
	if approve && invocation.Status == store.InvocationPending && invocation.Office != nil {
		return fmt.Sprintf("not carried out yet: %s waits for an approval in the office from %s", what, invocation.Office.WaitsFor), nil
	}

	if !approve {
		return fmt.Sprintf("refused: %s", what), nil
	}

	// Decide runs the action, and an action that failed must not be reported as
	// done — the whole value of this is that the sentence read back is true.
	if invocation.Status == store.InvocationFailed {
		return fmt.Sprintf("did not work: %s: %s", what, invocation.Result), nil
	}

	if strings.TrimSpace(invocation.Result) != "" && invocation.Status != "approved" {
		return fmt.Sprintf("tried %s: %s", what, invocation.Result), nil
	}

	return fmt.Sprintf("did: %s", what), nil
}

// DecideLessonItem keeps or discards one thing the brain wanted to remember.
func (b *Brain) DecideLessonItem(ctx context.Context, id int64, keep bool) (string, error) {
	decision, err := b.DecideLesson(ctx, id, keep)
	if err != nil {
		return "", err
	}

	if !keep {
		return fmt.Sprintf("forgot lesson %d", id), nil
	}

	if decision.FactID == 0 {
		if decision.Duplicate {
			return fmt.Sprintf("lesson %d was already known", id), nil
		}

		return fmt.Sprintf("lesson %d was not kept: %s", id, decision.Message), nil
	}

	return fmt.Sprintf("remembered lesson %d", id), nil
}

/*
 * queueOf adapts the brain to the queue the tools expect.
 *
 * A named type rather than the brain directly, because DecideLesson already
 * exists with a different shape — it returns the decision for the interface to
 * render — and two methods cannot share one name.
 */
type queueOf struct{ b *Brain }

func (q queueOf) PendingActions() ([]tools.QueueItem, error) { return q.b.PendingActions() }
func (q queueOf) PendingLessons() ([]tools.QueueItem, error) { return q.b.PendingLessons() }

func (q queueOf) DecideAction(ctx context.Context, id int64, approve bool) (string, error) {
	return q.b.DecideAction(ctx, id, approve)
}

func (q queueOf) DecideLesson(ctx context.Context, id int64, keep bool) (string, error) {
	return q.b.DecideLessonItem(ctx, id, keep)
}
