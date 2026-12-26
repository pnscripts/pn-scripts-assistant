package brain

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * Send on the Mail page, in an office that wants sending approved.
 *
 * The press is the person's own yes, for that one message. Where the office
 * wants somebody else's too, it is worth what their yes on a card is worth:
 * the message goes on the record as a call of send_draft waiting for the
 * office, through the door every card goes through (Decide, holdForOffice),
 * and is sent once, when the office's answer is found. Until 2.0.5 the page
 * sent it at once and asked nobody.
 */

// sendDraftTool is the tool by which a draft is sent.
const sendDraftTool = "send_draft"

// draftAsking lets one press at a time look for a request and make one.
var draftAsking sync.Mutex

// DraftPress is what became of a press of Send.
type DraftPress struct {
	// Asked is whether the office's rule was met: the call is then in Call,
	// waiting for the office, or carried out when the rule went meanwhile.
	Asked bool
	Call  store.Invocation
}

func (b *Brain) draftTool() tools.SendDraft { return tools.SendDraft{Desk: b.Desk} }

func draftCall(id int64) json.RawMessage {
	args, _ := json.Marshal(map[string]int64{"id": id})

	return args
}

/*
 * SendDraftThroughOffice files the request for sending a draft when the
 * office wants one, and does nothing (Asked false) when it does not. A
 * second press finds the request that waits; one after the words were
 * changed takes the old request back and asks about the new words.
 */
func (b *Brain) SendDraftThroughOffice(ctx context.Context, id int64) (DraftPress, error) {
	tool := b.draftTool()

	if len(b.officeWaits(tool, draftCall(id))) == 0 {
		return DraftPress{}, nil
	}

	// From here on nothing is sent without the office's answer, whatever
	// goes wrong.
	out := DraftPress{Asked: true}

	draftAsking.Lock()
	defer draftAsking.Unlock()

	pinned := tool.Pin(draftCall(id))

	for _, inv := range b.draftRequests(id) {
		if _, held := b.Office.HeldFor(inv.ID); held && inv.Arguments == string(pinned) {
			out.Call = b.WithOffice([]store.Invocation{inv})[0]

			return out, nil
		}
	}

	/*
	 * What could not be sent after a yes is said now, before anybody is
	 * asked to read it. In this order: a request that waited a moment ago
	 * and does not any more is being carried out, and once it is not, the
	 * draft says what became of it. So one already sent is not asked about.
	 */
	if b.draftGoesNow(id) {
		return out, errors.New("this message has just been approved and is being sent")
	}

	if err := tools.DraftCanGo(b.Desk, id); err != nil {
		return out, err
	}

	// The tool is made when the program starts with a mailbox set up; one
	// set up since is known to the page and not to the registry.
	if _, ok := b.Agent.Registry.Get(sendDraftTool); !ok {
		if err := b.Agent.Registry.Register(tool); err != nil {
			return out, err
		}
	}

	b.WithdrawDraftRequests(ctx, id)

	pending, err := b.askToApprove(0, sendDraftTool, pinned)
	if err != nil {
		return out, err
	}

	if len(pending) != 1 {
		return out, errors.New("the request could not be kept")
	}

	out.Call, err = b.Decide(ctx, pending[0].ID, true)
	if err != nil && out.Call.Status == store.InvocationPending {
		// Not asked of the office and not sent: no card is left behind
		// that nobody put there.
		_, _ = b.Decide(ctx, pending[0].ID, false)
	}

	return out, err
}

/*
 * RequestReached gives a request that was just made up to most to reach the
 * office's folder, which the office's loop does at once when the folder
 * answers, and is the call as it stands then: the page would say otherwise
 * that the request goes out when the folder is back.
 */
func (b *Brain) RequestReached(ctx context.Context, call store.Invocation, most time.Duration) store.Invocation {
	for until := time.Now().Add(most); call.Office != nil && !call.Office.Written && time.Now().Before(until); {
		select {
		case <-ctx.Done():
			return call
		case <-time.After(50 * time.Millisecond):
		}

		h, held := b.Office.HeldFor(call.ID)
		if !held {
			break
		}

		call.Office = officeWaitOf(h)
	}

	return call
}

// draftGoesNow is whether a yes of the office for this draft is being
// carried out at this moment.
func (b *Brain) draftGoesNow(id int64) bool {
	goes := false

	b.office.carrying.Range(func(key, _ any) bool {
		inv, err := b.DB.Invocation(key.(int64))
		goes = err == nil && inv != nil && sendsDraft(*inv, id)

		return !goes
	})

	return goes
}

// sendsDraft is whether a call is the sending of this draft.
func sendsDraft(inv store.Invocation, id int64) bool {
	var a struct {
		ID int64 `json:"id"`
	}

	return inv.Tool == sendDraftTool && json.Unmarshal([]byte(inv.Arguments), &a) == nil && a.ID == id
}

// draftRequests are the waiting calls that would send this draft.
func (b *Brain) draftRequests(id int64) []store.Invocation {
	list, err := b.DB.PendingInvocations()
	if err != nil {
		return nil
	}

	var out []store.Invocation

	for _, inv := range list {
		if sendsDraft(inv, id) {
			out = append(out, inv)
		}
	}

	return out
}

/*
 * WithdrawDraftRequests takes back what waits in the office to send this
 * draft: it was discarded, or its words are others now and the yes would be
 * for the old ones. A card the assistant put up and nobody answered yet is
 * left to its person.
 */
func (b *Brain) WithdrawDraftRequests(ctx context.Context, id int64) {
	if b.Office == nil || !b.Office.Has() {
		return
	}

	for _, inv := range b.draftRequests(id) {
		if _, held := b.Office.HeldFor(inv.ID); !held {
			continue
		}

		if _, err := b.Decide(ctx, inv.ID, false); err != nil {
			b.Log.Warn("a request to send a draft could not be taken back", "invocation", inv.ID, "error", err)
		}
	}
}

/*
 * DraftsAtOffice are the drafts whose sending waits for the office, as they
 * are written now, by number: one changed since is not among them.
 */
func (b *Brain) DraftsAtOffice(drafts []store.Draft) map[int64]*store.OfficeWait {
	out := map[int64]*store.OfficeWait{}

	if b.Office == nil || !b.Office.Has() {
		return out
	}

	tool := b.draftTool()

	for _, d := range drafts {
		for _, inv := range b.draftRequests(d.ID) {
			if h, held := b.Office.HeldFor(inv.ID); held && inv.Arguments == string(tool.Pin(draftCall(d.ID))) {
				out[d.ID] = officeWaitOf(h)
			}
		}
	}

	return out
}
