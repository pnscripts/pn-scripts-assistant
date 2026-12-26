package brain

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/mail/fakemail"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/business/approve"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * Send on the Mail page in an office whose rule wants a second person's yes
 * for sending: asked for, sent once after it, and never without it. The mail
 * server is a stand-in on this computer.
 */

type mailOffice struct {
	*officeWorld

	ann, pat *Brain
	mail     *fakemail.Server
}

// newMailOffice is an office where Ann may approve sending and Pat may not;
// Pat has a mailbox.
func newMailOffice(t *testing.T) mailOffice {
	t.Helper()

	w := newOfficeWorld(t)
	admin := w.start(3)
	ann, pat := w.brain(), w.brain()

	w.join(admin, ann, "Ann", office.Approver, false)
	w.join(admin, pat, "Pat", office.Member, false)

	if _, err := admin.SetOfficeApprovals([]office.Approval{{ID: "a1", Action: "send", Who: office.Who{Role: office.WhoApprovers}}}); err != nil {
		t.Fatal(err)
	}

	pat.OfficeRound(context.Background())
	ann.OfficeRound(context.Background())

	return mailOffice{w, ann, pat, standInMailbox(t, pat)}
}

func standInMailbox(t *testing.T, b *Brain) *fakemail.Server {
	t.Helper()

	fake, err := fakemail.Start()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(fake.Close)

	account := mail.Account{Host: "127.0.0.1", Port: fakemail.Port(fake.IMAPAddr), User: "me@example.com", Password: "x",
		SMTPHost: "127.0.0.1", SMTPPort: fakemail.Port(fake.SMTPAddr), Roots: fake.Roots}

	b.Desk.Account = func() mail.Account { return account }

	return fake
}

func (o mailOffice) draft(t *testing.T) store.Draft {
	t.Helper()

	dr, err := o.pat.DB.AddDraft("client@example.com", "Offer", "Good day,\n\nthe price is 180 euro.\n\nPat", "", "")
	if err != nil {
		t.Fatal(err)
	}

	return dr
}

func (o mailOffice) press(t *testing.T, id int64) store.Invocation {
	t.Helper()

	out, err := o.pat.SendDraftThroughOffice(context.Background(), id)
	if err != nil || !out.Asked || out.Call.Status != store.InvocationPending || out.Call.Office == nil || out.Call.Office.WaitsFor != "Ann or Vera" && out.Call.Office.WaitsFor != "Vera or Ann" {
		t.Fatalf("pressing Send: %+v, %+v, %v", out, out.Call.Office, err)
	}

	return out.Call
}

// decides is Ann's answer to the one request that waits, and Pat's next look.
func (o mailOffice) decides(t *testing.T, yes bool) string {
	t.Helper()

	o.pat.OfficeRound(context.Background())

	asked, err := o.ann.OfficeWaitingForMe()
	if err != nil || len(asked) != 1 {
		t.Fatalf("what waits for Ann: %+v, %v", asked, err)
	}

	if _, err := o.ann.DecideOfficeRequest(asked[0].ID, yes, "note"); err != nil {
		t.Fatal(err)
	}

	o.pat.OfficeRound(context.Background())
	o.pat.OfficeRound(context.Background())

	return asked[0].Summary
}

func (o mailOffice) status(t *testing.T, id int64) string {
	t.Helper()

	dr, err := o.pat.DB.Draft(id)
	if err != nil {
		t.Fatal(err)
	}

	return dr.Status
}

func TestSendingADraftWaitsForTheOfficeAndIsSentOnce(t *testing.T) {
	o := newMailOffice(t)
	dr := o.draft(t)

	call := o.press(t, dr.ID)

	// Pressed again, by two at once: still the one request.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if again, err := o.pat.SendDraftThroughOffice(context.Background(), dr.ID); err != nil || again.Call.ID != call.ID {
				t.Errorf("a second press: %+v, %v", again, err)
			}
		})
	}
	wg.Wait()

	if w := o.pat.DraftsAtOffice([]store.Draft{dr})[dr.ID]; w == nil || w.State != string(approve.Waiting) {
		t.Errorf("the draft does not say it waits: %+v", w)
	}

	if len(o.mail.Sent()) != 0 || o.status(t, dr.ID) != store.DraftWaiting {
		t.Fatal("sent before the yes")
	}

	summary := o.decides(t, true)
	if !strings.Contains(summary, "client@example.com") || !strings.Contains(summary, "180 euro") {
		t.Errorf("Ann was shown %q", summary)
	}

	if sent := o.mail.Sent(); len(sent) != 1 || o.status(t, dr.ID) != store.DraftSent {
		t.Fatalf("%d sent, the draft is %s", len(sent), o.status(t, dr.ID))
	}

	if _, err := o.pat.SendDraftThroughOffice(context.Background(), dr.ID); err == nil {
		t.Error("a sent draft can be asked about again")
	}

	if o.pat.OfficeRound(context.Background()); len(o.mail.Sent()) != 1 {
		t.Error("sent twice")
	}
}

func TestADraftTheOfficeRefusedOrLetRunOutIsNotSent(t *testing.T) {
	o := newMailOffice(t)

	refused := o.draft(t)
	call := o.press(t, refused.ID)
	o.decides(t, false)

	if inv, _ := o.pat.DB.Invocation(call.ID); inv.Status != store.InvocationDenied || !strings.HasPrefix(inv.Result, OfficeRefusedResult) {
		t.Errorf("the refused call: %+v", inv)
	}

	expired := o.draft(t)
	call = o.press(t, expired.ID)
	o.pat.OfficeRound(context.Background())
	o.at(o.clock().Add(approve.Expiry + time.Hour))
	o.pat.OfficeRound(context.Background())

	if inv, _ := o.pat.DB.Invocation(call.ID); inv.Status != store.InvocationDenied || !strings.HasPrefix(inv.Result, OfficeExpiredResult) {
		t.Errorf("the expired call: %+v", inv)
	}

	if len(o.mail.Sent()) != 0 || o.status(t, refused.ID) != store.DraftWaiting || o.status(t, expired.ID) != store.DraftWaiting {
		t.Errorf("%d sent, the drafts are %s and %s", len(o.mail.Sent()), o.status(t, refused.ID), o.status(t, expired.ID))
	}
}

// The yes is for the words that were shown: changed since, they are not
// sent, and pressing Send again asks about the new ones and takes the old
// request back.
func TestADraftChangedWhileItWaitsIsAskedAboutAgain(t *testing.T) {
	o := newMailOffice(t)

	dr := o.draft(t)
	first := o.press(t, dr.ID)

	if _, err := o.pat.DB.ChangeDraft(dr.ID, dr.To, dr.Subject, "Good day,\n\nthe price is 18 euro.\n\nPat"); err != nil {
		t.Fatal(err)
	}

	if w := o.pat.DraftsAtOffice([]store.Draft{dr}); len(w) != 0 {
		t.Errorf("the changed draft still says it waits: %+v", w)
	}

	second := o.press(t, dr.ID)
	if second.ID == first.ID {
		t.Fatal("the old request stands for the new words")
	}

	if inv, _ := o.pat.DB.Invocation(first.ID); inv.Status != store.InvocationDenied {
		t.Errorf("the old request is still open: %s", inv.Status)
	}

	if summary := o.decides(t, true); !strings.Contains(summary, "18 euro") {
		t.Errorf("Ann was shown %q", summary)
	}

	if len(o.mail.Sent()) != 1 {
		t.Fatalf("%d sent", len(o.mail.Sent()))
	}

	// Changed after the press and approved as it was: not sent.
	late := o.draft(t)
	o.press(t, late.ID)

	if _, err := o.pat.DB.ChangeDraft(late.ID, "other@example.com", late.Subject, late.Body); err != nil {
		t.Fatal(err)
	}

	o.decides(t, true)

	if len(o.mail.Sent()) != 1 || o.status(t, late.ID) == store.DraftSent {
		t.Error("words nobody approved were sent")
	}
}

// Send pressed at the moment the approved message is being sent asks nobody
// a second time.
func TestSendPressedWhileTheApprovedMessageGoesAsksNobody(t *testing.T) {
	o := newMailOffice(t)

	dr := o.draft(t)
	call := o.press(t, dr.ID)

	// As settleOffice leaves it between the yes and the sending.
	o.pat.office.carrying.Store(call.ID, true)

	if moved, err := o.pat.DB.DecideInvocation(call.ID, store.InvocationApproved); err != nil || !moved {
		t.Fatal(moved, err)
	}

	if out, err := o.pat.SendDraftThroughOffice(context.Background(), dr.ID); err == nil || !out.Asked {
		t.Errorf("%+v, %v", out, err)
	}

	if list := o.pat.draftRequests(dr.ID); len(list) != 0 {
		t.Errorf("a second request was made: %+v", list)
	}
}

// Nothing is asked of anybody for a message that could not be sent, nor
// where the office has no such rule or the person may approve it themselves.
func TestWhenADraftIsNotAskedAbout(t *testing.T) {
	o := newMailOffice(t)

	gap, _ := o.pat.DB.AddDraft("client@example.com", "Offer", "The price is [[ASK: how much?]].", "", "")
	if out, err := o.pat.SendDraftThroughOffice(context.Background(), gap.ID); err == nil || !out.Asked {
		t.Errorf("a draft with a question in it: %+v, %v", out, err)
	}

	o.pat.Desk.Account = func() mail.Account { return mail.Account{} }
	if out, err := o.pat.SendDraftThroughOffice(context.Background(), o.draft(t).ID); err == nil || !out.Asked {
		t.Errorf("with no mailbox: %+v, %v", out, err)
	}

	if list, _ := o.pat.DB.PendingInvocations(); len(list) != 0 {
		t.Errorf("cards were left: %+v", list)
	}

	standInMailbox(t, o.ann)
	own, _ := o.ann.DB.AddDraft("client@example.com", "Offer", "Good day.", "", "")

	if out, err := o.ann.SendDraftThroughOffice(context.Background(), own.ID); err != nil || out.Asked {
		t.Errorf("Ann may approve sending herself: %+v, %v", out, err)
	}

	alone := quietBrain(t)
	dr, _ := alone.DB.AddDraft("client@example.com", "Offer", "Good day.", "", "")

	if out, err := alone.SendDraftThroughOffice(context.Background(), dr.ID); err != nil || out.Asked {
		t.Errorf("with no office: %+v, %v", out, err)
	}

	// Every reason sending has of its own is known before asking.
	if err := tools.DraftCanGo(alone.Desk, 999); err == nil {
		t.Error("a draft that is not there can go")
	}
}
