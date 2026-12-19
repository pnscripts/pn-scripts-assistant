package approve

import (
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/business/office"
)

/*
 * A call under SEVERAL approval rules whose approvers the seat is not
 * among needs a yes under every one of them (the coordinator's correction
 * of 19.12.2026: before, the first rule's yes ran the whole call, so an
 * approver of mail could let a purchase through that only the admin may
 * approve).
 */
func TestACallUnderSeveralRulesWaitsUnderEveryOne(t *testing.T) {
	r := newRoom(t)

	// Pat, a member: send is the approvers', purchase the admin's, delete
	// is for Mel alone. In the manifest's order, each once.
	held := Needs(r.m.Approvals, []string{"delete", "files", "purchase", "send", "send"}, "s-pat", r.m.Roster)

	var ids []string
	for _, rule := range held {
		ids = append(ids, rule.ID)
	}

	if strings.Join(ids, " ") != "a-send a-buy a-del" {
		t.Fatalf("Pat waits under %v, want all three rules", ids)
	}

	// The request names its actions in the order of office.Actions.
	if got := strings.Join(ActionsOf(held), " "); got != "send purchase delete" {
		t.Fatalf("the request would name %q", got)
	}

	// Ann, an approver: send is her own, so she waits under the other two.
	held = Needs(r.m.Approvals, []string{"send", "purchase", "delete"}, "s-ann", r.m.Roster)
	if len(held) != 2 || held[0].ID != "a-buy" || held[1].ID != "a-del" {
		t.Errorf("Ann waits under %+v", held)
	}

	// The admin: only the rule that names Mel.
	held = Needs(r.m.Approvals, []string{"send", "purchase", "delete"}, "s-boss", r.m.Roster)
	if len(held) != 1 || held[0].ID != "a-del" {
		t.Errorf("the admin waits under %+v", held)
	}
}

func (r *room) askFor(by who, actions ...string) Request {
	r.t.Helper()

	req, err := Ask(by.seat.Seat, actions, "run_command", "Pay the invoice and mail the receipt", by.key, t0)
	if err != nil {
		r.t.Fatal(err)
	}

	return req
}

func TestEveryActionNeedsItsOwnYes(t *testing.T) {
	r := newRoom(t)
	at := t0.Add(time.Hour)

	req := r.askFor(r.pat, "send", "purchase")

	// An approver's yes is a yes for the mail, and not for the purchase.
	ann := r.decide(req, r.ann, true, at, "the mail is fine")

	got := Settle(req, []Decision{ann}, r.m, at)
	if got.State != Waiting || strings.Join(got.Waits, " ") != "purchase" || len(got.Parts) != 1 ||
		got.Parts[0].Action != "send" || got.Parts[0].By != "s-ann" {
		t.Fatalf("after the approver's yes alone: %+v", got)
	}

	if acts, err := Counts(req, ann, r.m); err != nil || strings.Join(acts, " ") != "send" {
		t.Errorf("Ann's yes counts for %v (%v)", acts, err)
	}

	// Two approvers are still no admin.
	bob := r.decide(req, r.bob, true, at.Add(time.Minute), "")
	if got := Settle(req, []Decision{ann, bob}, r.m, at.Add(time.Hour)); got.State != Waiting {
		t.Errorf("two approvers approved a purchase: %+v", got)
	}

	// The admin's yes for the purchase completes it; the deciding seat
	// said is the one whose yes was the last one needed.
	boss := r.decide(req, r.boss, true, at.Add(2*time.Hour), "paid from the office account")

	got = Settle(req, []Decision{boss, ann}, r.m, at.Add(3*time.Hour))
	if got.State != Approved || got.By != "s-boss" || got.Note != "paid from the office account" || len(got.Waits) != 0 || len(got.Parts) != 2 {
		t.Errorf("with a yes for each action: %+v", got)
	}

	// It still ends by itself when one action is never answered.
	if got := Settle(req, []Decision{ann}, r.m, t0.Add(Expiry)); got.State != Expired {
		t.Errorf("after seven days with the purchase unanswered: %+v", got)
	}
}

func TestOneDecisionFromASeatNamedForSeveralRulesCountsForEach(t *testing.T) {
	r := newRoom(t)
	at := t0.Add(time.Hour)

	req := r.askFor(r.pat, "send", "purchase")

	// The admin is named by both rules: one yes is a yes for each.
	boss := r.decide(req, r.boss, true, at, "go ahead")

	acts, err := Counts(req, boss, r.m)
	if err != nil || strings.Join(acts, " ") != "send purchase" {
		t.Fatalf("the admin's yes counts for %v (%v)", acts, err)
	}

	if got := Settle(req, []Decision{boss}, r.m, at); got.State != Approved || got.By != "s-boss" || len(got.Parts) != 2 {
		t.Errorf("one yes from the admin: %+v", got)
	}
}

func TestANoForAnyActionRefusesTheWholeRequest(t *testing.T) {
	r := newRoom(t)
	at := t0.Add(time.Hour)

	req := r.askFor(r.pat, "send", "purchase")

	annYes := r.decide(req, r.ann, true, at, "")
	bossNo := r.decide(req, r.boss, false, at.Add(time.Hour), "not this month")

	// The mail was approved first; the admin's no for the purchase ends
	// the whole call, with the note.
	got := Settle(req, []Decision{annYes, bossNo}, r.m, at.Add(2*time.Hour))
	if got.State != Refused || got.By != "s-boss" || got.Note != "not this month" {
		t.Errorf("a no for the purchase after a yes for the mail: %+v", got)
	}

	// An approver's no refuses it although the admin said yes to the
	// purchase before: every action needs its yes, and the mail got a no.
	fresh := r.askFor(r.pat, "send", "delete")
	melYes := r.decide(fresh, r.mel, true, at, "")
	annNo := r.decide(fresh, r.ann, false, at.Add(time.Minute), "do not write to them")

	got = Settle(fresh, []Decision{melYes, annNo}, r.m, at.Add(time.Hour))
	if got.State != Refused || got.By != "s-ann" || got.Note != "do not write to them" {
		t.Errorf("a no for the mail after a yes for the delete: %+v", got)
	}

	// A later no does not undo a yes that already answered that action:
	// the admin answered both, and an approver's no came afterwards.
	bossYes := r.decide(req, r.boss, true, at, "")
	lateNo := r.decide(req, r.ann, false, at.Add(time.Hour), "too late")

	if got := Settle(req, []Decision{lateNo, bossYes}, r.m, at.Add(2*time.Hour)); got.State != Approved {
		t.Errorf("a no after every action had its yes: %+v", got)
	}

	// And a later yes does not undo a no.
	lateYes := r.decide(req, r.bob, true, at.Add(2*time.Hour), "")
	first := r.decide(req, r.ann, false, at, "no")

	if got := Settle(req, []Decision{lateYes, first}, r.m, at.Add(3*time.Hour)); got.State != Refused || got.By != "s-ann" {
		t.Errorf("a yes after a no for the same action: %+v", got)
	}
}

func TestAYesCountsOnlyUnderTheRuleThatNamesItsSeatNow(t *testing.T) {
	r := newRoom(t)
	at := t0.Add(time.Hour)

	req := r.askFor(r.pat, "send", "purchase")

	annYes := r.decide(req, r.ann, true, at, "")
	bossYes := r.decide(req, r.boss, true, at.Add(time.Minute), "")

	// The office has since left sending to the admin alone: Ann's yes
	// counts for nothing, and the admin's one yes answers both.
	stricter := r.m
	stricter.Approvals = []Rule{
		{ID: "a-send", Action: "send", Who: office.Who{Role: office.WhoAdmin}},
		{ID: "a-buy", Action: "purchase", Who: office.Who{Role: office.WhoAdmin}},
	}

	if _, err := Counts(req, annYes, stricter); Why(err) != NotNamed {
		t.Errorf("Ann's yes under the stricter rules: %v", err)
	}

	if got := Settle(req, []Decision{annYes}, stricter, at); got.State != Waiting || len(got.Waits) != 2 {
		t.Errorf("only Ann's yes, under the stricter rules: %+v", got)
	}

	if got := Settle(req, []Decision{annYes, bossYes}, stricter, at.Add(time.Hour)); got.State != Approved || got.By != "s-boss" {
		t.Errorf("with the admin's yes: %+v", got)
	}

	// The rule about purchases was dropped after the request: nobody can
	// answer that action, so the request is never approved by the rest.
	dropped := r.m
	dropped.Approvals = r.m.Approvals[:1]

	if got := Settle(req, []Decision{annYes, bossYes}, dropped, at.Add(time.Hour)); got.State != Waiting || strings.Join(got.Waits, " ") != "purchase" {
		t.Errorf("with the purchase rule dropped: %+v", got)
	}
}
