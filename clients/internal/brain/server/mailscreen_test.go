package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/mail/fakemail"
	"pn-scripts-assistant/internal/brain/maildesk"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The Mail screen's routes (interface 2.0, step 5). Sending always asks
 * (ADR 0009): pressing Send in the window is that yes, so no other program
 * on this computer may press it, nor change, attach to or discard a draft,
 * move a message, or read who wrote to its person. A paired phone reads.
 */

func TestTheMailIsTheWindowsOwn(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Limited)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")
	phone := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	routes := []struct{ method, path string }{
		{"POST", "/api/mail/send/1"}, {"POST", "/api/mail/drafts/1"}, {"POST", "/api/mail/drafts/1/discard"}, {"POST", "/api/mail/drafts/1/notarrived"},
		{"POST", "/api/mail/drafts/1/files"}, {"POST", "/api/mail/drafts/1/files/2/remove"},
		{"POST", "/api/mail/junk"}, {"POST", "/api/mail/check"},
		{"GET", "/api/mail/digest"}, {"GET", "/api/mail/drafts"}, {"GET", "/api/mail/headers"},
	}

	for _, c := range routes {
		method, path := c.method, c.path

		*got = false

		if w := askWith(s, method, path, here, "", nil); w.Code != http.StatusForbidden || *got {
			t.Errorf("another program here: %s %s gave %d (reached %v)", method, path, w.Code, *got)
		}

		*got = false

		if askWith(s, method, path, here, "", windowKey); !*got {
			t.Errorf("the window did not reach %s %s", method, path)
		}

		*got = false

		w := askWith(s, method, path, "192.168.1.9:4000", "", phone)
		if method == "GET" && !*got {
			t.Errorf("a paired phone could not read %s", path)
		}

		if method == "POST" && *got {
			t.Errorf("a paired phone changed %s (%d)", path, w.Code)
		}
	}
}

// The list says which messages have a draft, the drafts carry their files
// and the last look, and a message moves to spam with a line in What I did.
func TestTheMailScreenOnAStandInServer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	ts, db, b := newServer(t)

	fake, err := fakemail.Start()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(fake.Close)

	fake.AddFolder("Junk", `\Junk`)
	/*
	 * Dated from now, not on a fixed day: the digest looks a day back (a
	 * span over 31 days, as asked below, is read as 24 hours), so with the
	 * dates written as 6 and 7 December 2026 this test passed until the
	 * evening of the 7th and failed for good on the 8th.
	 */
	sent := func(ago time.Duration) string { return time.Now().Add(-ago).Format(time.RFC1123Z) }

	fake.Add("INBOX", map[string]string{"From": "Office Supply <office@supply.example>", "Subject": "Invoice for December",
		"Date": sent(2 * time.Hour), "Message-ID": "<inv@supply.example>"}, "x")
	fake.Add("INBOX", map[string]string{"From": "\"Bank\" <verify@bank-secure.example>", "Subject": "Confirm your account",
		"Date": sent(9 * time.Hour)}, "x")

	account := mail.Account{Host: "127.0.0.1", Port: fakemail.Port(fake.IMAPAddr), User: "me@example.com", Password: "x",
		SMTPHost: "127.0.0.1", SMTPPort: fakemail.Port(fake.SMTPAddr), Roots: fake.Roots}
	b.Desk.Account = func() mail.Account { return account }

	var digest struct {
		Digest    maildesk.Digest           `json:"digest"`
		CheckedAt string                    `json:"checked_at"`
		Drafted   map[string]map[string]any `json:"drafted"`
	}

	windowGet(t, ts.URL+"/api/mail/digest?hours=100000", &digest)

	if digest.Digest.Total != 2 || digest.CheckedAt == "" || len(digest.Drafted) != 0 {
		t.Fatalf("%+v", digest)
	}

	var invoice, bank maildesk.Item

	for _, group := range [][]maildesk.Item{digest.Digest.Reply, digest.Digest.People, digest.Digest.Suspicious, digest.Digest.Bulk} {
		for _, it := range group {
			if strings.HasPrefix(it.Subject, "Invoice") {
				invoice = it
			} else {
				bank = it
			}
		}
	}

	dr, _, err := b.Desk.Keep(t.Context(), invoice.Ref, "", "", "Здравейте,\nприкачено изпращам потвърждението.")
	if err != nil {
		t.Fatal(err)
	}

	windowGet(t, ts.URL+"/api/mail/digest?hours=100000", &digest)

	if d := digest.Drafted[invoice.Key]; d == nil || d["status"] != "waiting" || int64(d["id"].(float64)) != dr.ID {
		t.Errorf("drafted %+v", digest.Drafted)
	}

	type listed struct {
		Waiting []struct {
			ID    int64             `json:"id"`
			Files []store.DraftFile `json:"files"`
			Check maildesk.Check    `json:"check"`
		} `json:"waiting"`
	}

	var list listed

	windowGet(t, ts.URL+"/api/mail/drafts", &list)

	if len(list.Waiting) != 1 || !list.Waiting[0].Check.MissingFile || len(list.Waiting[0].Files) != 0 {
		t.Fatalf("%+v", list)
	}

	// Attach a file: the check now says it is there.
	req, _ := http.NewRequest("POST", ts.URL+"/api/mail/drafts/"+strconv.FormatInt(dr.ID, 10)+"/files?name="+
		"%D0%BF%D0%BE%D1%82%D0%B2%D1%8A%D1%80%D0%B6%D0%B4%D0%B5%D0%BD%D0%B8%D0%B5.pdf", bytes.NewReader([]byte("%PDF x")))
	req.Header.Set("Content-Type", "application/pdf")

	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("attach: %v %v", res.StatusCode, err)
	}
	res.Body.Close()

	windowGet(t, ts.URL+"/api/mail/drafts", &list)

	if f := list.Waiting[0].Files; len(f) != 1 || f[0].Name != "потвърждение.pdf" || f[0].Kind != "application/pdf" || list.Waiting[0].Check.MissingFile {
		t.Fatalf("%+v", list.Waiting[0])
	}

	// The check of words still in the box, before they are saved.
	var check maildesk.Check
	if code := sendJSON(t, ts.URL+"/api/mail/check", map[string]any{"body": "Please see the attachment.", "files": []string{}}, &check); code != http.StatusOK || !check.MissingFile {
		t.Errorf("%d %+v", code, check)
	}

	// Send: the file goes with it.
	if code := sendJSON(t, ts.URL+"/api/mail/send/"+strconv.FormatInt(dr.ID, 10), nil, nil); code != http.StatusOK {
		t.Fatalf("send: %d", code)
	}

	if sent := fake.Sent(); len(sent) != 1 || !strings.Contains(sent[0], "Content-Disposition: attachment") {
		t.Fatalf("%v", sent)
	}

	windowGet(t, ts.URL+"/api/mail/digest?hours=100000", &digest)

	if d := digest.Drafted[invoice.Key]; d == nil || d["status"] != "sent" {
		t.Errorf("after sending %+v", digest.Drafted)
	}

	// Headers, then the bank message to spam; the invoice's key is refused.
	var headers struct {
		Headers string `json:"headers"`
	}

	windowGet(t, ts.URL+"/api/mail/headers?ref="+bank.Ref+"&key="+bank.Key, &headers)

	if !strings.Contains(headers.Headers, "bank-secure.example") {
		t.Errorf("%q", headers.Headers)
	}

	if code := sendJSON(t, ts.URL+"/api/mail/junk", map[string]any{"ref": bank.Ref, "key": invoice.Key}, nil); code != http.StatusConflict {
		t.Errorf("another message's key: %d", code)
	}

	if code := sendJSON(t, ts.URL+"/api/mail/junk", map[string]any{"ref": "imap:INBOX:x", "key": bank.Key}, nil); code != http.StatusBadRequest {
		t.Errorf("a reference that is none: %d", code)
	}

	var moved struct {
		Folder string `json:"folder"`
	}

	// What the page says the message was is not what is recorded: the
	// message found is (review of step 5).
	if code := sendJSON(t, ts.URL+"/api/mail/junk", map[string]any{"ref": bank.Ref, "key": bank.Key,
		"from": "Somebody Else", "subject": "A made-up subject"}, &moved); code != http.StatusOK || moved.Folder != "Junk" {
		t.Fatalf("%d %+v", code, moved)
	}

	if got := fake.Folder("Junk"); len(got) != 1 {
		t.Errorf("junk %v", got)
	}

	deeds, _ := db.Deeds(store.DeedFilter{Limit: 10})

	found := false

	for _, d := range deeds {
		if d.Tool == "move_to_spam" && d.Outcome == "done" && strings.Contains(d.SummaryBG, "Преместване в спам: Bank, Confirm your account") &&
			!strings.Contains(d.Summary, "made-up") {
			found = true
		}
	}

	if !found {
		raw, _ := json.Marshal(deeds)
		t.Errorf("no record of the move: %s", raw)
	}
}
