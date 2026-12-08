package brain

import (
	"context"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * A hire on a card is approved on the card, not in words (ADR 0009,
 * decision 11). The card is the window's: a device elsewhere rejects it and
 * does not approve it. "Approve what is waiting", said in a conversation,
 * went round that: a conversation can be started by any program on this
 * computer and by any paired device, and the queue tool runs unasked.
 */
func TestAHireOnACardIsNotApprovedInWords(t *testing.T) {
	b := testBrain(t)

	hire, err := b.DB.RecordInvocation(0, "confirm_hire", `{"proposal":1,"permanence":"permanent"}`, "Take on a clerk", "mutating")
	if err != nil {
		t.Fatal(err)
	}

	actions, err := b.PendingActions()
	if err != nil {
		t.Fatal(err)
	}

	for _, a := range actions {
		if a.ID == hire {
			t.Errorf("a hire is offered to be answered in words: %+v", actions)
		}
	}

	if _, err := b.DecideAction(context.Background(), hire, true); err == nil || !strings.Contains(err.Error(), "on its card") {
		t.Errorf("a hire was approved by its number: %v", err)
	}

	if waiting, _ := b.DB.Invocation(hire); waiting == nil || waiting.Status != store.InvocationPending {
		t.Errorf("the card no longer waits: %+v", waiting)
	}

	// Rejecting it takes nobody on: said in words as before.
	if _, err := b.DecideAction(context.Background(), hire, false); err != nil {
		t.Errorf("a hire could not be rejected in words: %v", err)
	}

	if waiting, _ := b.DB.Invocation(hire); waiting == nil || waiting.Status == store.InvocationPending {
		t.Errorf("the rejected card still waits: %+v", waiting)
	}
}
