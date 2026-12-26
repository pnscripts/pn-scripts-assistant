package server

import (
	"net/http"
	"strconv"
	"testing"

	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/mail/fakemail"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The Send button of the Mail page asks the office first, where the office
 * wants sending approved by somebody else; without the rule it sends as it
 * always did. Found on 26.12.2026 while the demonstration of Business was
 * rehearsed: the button sent at once.
 */
func TestTheSendButtonAsksTheOffice(t *testing.T) {
	admin, pat, _, _ := twoSeats(t)

	fake, err := fakemail.Start()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(fake.Close)

	account := mail.Account{Host: "127.0.0.1", Port: fakemail.Port(fake.IMAPAddr), User: "me@example.com", Password: "x",
		SMTPHost: "127.0.0.1", SMTPPort: fakemail.Port(fake.SMTPAddr), Roots: fake.Roots}
	pat.b.Desk.Account = func() mail.Account { return account }

	send := func(body string) (int, map[string]any, int64) {
		t.Helper()

		dr, err := pat.b.DB.AddDraft("client@example.com", "Offer", body, "", "")
		if err != nil {
			t.Fatal(err)
		}

		code, out := pat.post("/api/mail/send/"+strconv.FormatInt(dr.ID, 10), nil)

		return code, out, dr.ID
	}

	if code, out, _ := send("Good day, without a rule."); code != http.StatusOK || out["sent"] == nil || len(fake.Sent()) != 1 {
		t.Fatalf("without a rule: %d %v, %d sent", code, out, len(fake.Sent()))
	}

	if code, out := admin.post("/api/business/approvals", map[string]any{"approvals": []map[string]any{{"id": "a1", "action": "send", "who": "admin"}}}); code != http.StatusOK {
		t.Fatalf("setting the rule: %d %v", code, out)
	}

	pat.post("/api/business/refresh", nil)

	code, out, id := send("Good day, with a rule.")
	if code != http.StatusOK || out["waits"] == nil || out["sent"] != nil || len(fake.Sent()) != 1 {
		t.Fatalf("with a rule: %d %v, %d sent", code, out, len(fake.Sent()))
	}

	_, list := pat.get("/api/mail/drafts")
	first := list["waiting"].([]any)[0].(map[string]any)

	if office, _ := first["office"].(map[string]any); office["state"] != "waiting" {
		t.Errorf("the draft on the page does not say it waits: %v", first)
	}

	// Discarded: nobody is asked any more.
	pat.post("/api/mail/drafts/"+strconv.FormatInt(id, 10)+"/discard", nil)

	if cards, _ := pat.b.DB.PendingInvocations(); len(cards) != 0 {
		t.Errorf("the request outlives its draft: %+v", cards)
	}

	if dr, _ := pat.b.DB.Draft(id); dr.Status != store.DraftDiscarded || len(fake.Sent()) != 1 {
		t.Errorf("the draft is %s, %d sent", dr.Status, len(fake.Sent()))
	}
}
