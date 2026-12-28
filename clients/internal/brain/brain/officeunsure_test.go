package brain

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/seat"
)

// silentMailbox gives b a mail server that takes a whole message and hangs up
// without a word, and counts those it took.
func silentMailbox(t *testing.T, b *Brain) *atomic.Int64 {
	t.Helper()

	web := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(web.Close)

	roots := x509.NewCertPool()
	roots.AddCert(web.Certificate())

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { l.Close() })

	taken := new(atomic.Int64)

	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}

			takeAndHangUp(c, &tls.Config{Certificates: web.TLS.Certificates}, taken)
		}
	}()

	port := l.Addr().(*net.TCPAddr).Port
	account := mail.Account{Host: "127.0.0.1", Port: port, User: "me@example.com", Password: "x",
		SMTPHost: "127.0.0.1", SMTPPort: port, Roots: roots}

	b.Desk.Account = func() mail.Account { return account }

	return taken
}

func takeAndHangUp(c net.Conn, secure *tls.Config, taken *atomic.Int64) {
	defer func() { c.Close() }()

	in := bufio.NewReader(c)
	say := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }

	say("220 ready")

	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}

		switch word, _, _ := strings.Cut(strings.ToUpper(strings.TrimSpace(line)), " "); word {
		case "EHLO":
			say("250-here\r\n250-STARTTLS\r\n250 AUTH PLAIN")
		case "STARTTLS":
			say("220 go on")

			c = tls.Server(c, secure)
			in = bufio.NewReader(c)
		case "AUTH":
			say("235 ok")
		case "DATA":
			say("354 go on")

			for line != ".\r\n" {
				if line, err = in.ReadString('\n'); err != nil {
					return
				}
			}

			taken.Add(1)

			return
		default:
			say("250 fine")
		}
	}
}

// card is the assistant's own card for sending a draft, with Pat's yes.
func (o mailOffice) card(t *testing.T, id int64) store.Invocation {
	t.Helper()

	if _, ok := o.pat.Agent.Registry.Get(sendDraftTool); !ok {
		if err := o.pat.Agent.Registry.Register(o.pat.draftTool()); err != nil {
			t.Fatal(err)
		}
	}

	p, err := o.pat.askToApprove(1, sendDraftTool, o.pat.draftTool().Pin(draftCall(id)))
	if err != nil || len(p) != 1 {
		t.Fatal(p, err)
	}

	call, err := o.pat.Decide(context.Background(), p[0].ID, true)
	if err != nil {
		t.Fatal(err)
	}

	return call
}

// approveAll is Ann's yes to everything that waits, and what comes of it; it
// gives what she read.
func (o mailOffice) approveAll(t *testing.T, want int) []string {
	t.Helper()

	o.pat.OfficeRound(context.Background())

	asked, err := o.ann.OfficeWaitingForMe()
	if err != nil || len(asked) != want {
		t.Fatalf("what waits for Ann: %+v, %v", asked, err)
	}

	var read []string

	for _, a := range asked {
		read = append(read, a.Summary)

		if _, err := o.ann.DecideOfficeRequest(a.ID, true, ""); err != nil {
			t.Fatal(err)
		}
	}

	for range 3 {
		o.pat.OfficeRound(context.Background())
	}

	return read
}

// Send on the page and the assistant's card ask the office for one and the
// same message, and Ann says yes to both: a server that takes the message
// and never says so was given it twice.
func TestAMessageThatMayHaveGoneIsNotSentByAnEarlierYes(t *testing.T) {
	o := newMailOffice(t)
	taken := silentMailbox(t, o.pat)
	dr := o.draft(t)

	o.press(t, dr.ID)
	o.card(t, dr.ID)
	o.approveAll(t, 2)

	if taken.Load() != 1 || o.status(t, dr.ID) != store.DraftUnconfirmed {
		t.Fatalf("the server was given the message %d times; the draft is %s", taken.Load(), o.status(t, dr.ID))
	}

	// Both requests say that it may have gone: neither is "failed".
	for _, e := range o.pat.OfficeEndedRequests(5) {
		if e.State != "approved" || e.Done || !e.Unsure {
			t.Errorf("a request ended as %+v", e)
		}
	}

	// Asked for again, knowing it: Ann reads that, and it goes once more.
	o.press(t, dr.ID)

	if read := o.approveAll(t, 1); !strings.Contains(read[0], "may have been sent already") {
		t.Errorf("Ann reads %q", read)
	}

	if taken.Load() != 2 {
		t.Errorf("after a yes to a second sending the server has it %d times", taken.Load())
	}
}

// With no office: a card answered after the page sent it, and the page
// pressed while a card was sending it.
func TestEveryYesToOneSendingIsForOneSending(t *testing.T) {
	b := quietBrain(t)
	taken := silentMailbox(t, b)
	tool := b.draftTool()

	dr, err := b.DB.AddDraft("client@example.com", "Offer", "Good day.", "", "")
	if err != nil {
		t.Fatal(err)
	}

	before := tool.Pin(draftCall(dr.ID))

	if _, err := tools.SendDraftOnce(b.Desk, dr.ID); err == nil {
		t.Fatal("the server never confirmed it")
	}

	for name, args := range map[string]json.RawMessage{"asked before it was tried": before, "asked with no card": draftCall(dr.ID)} {
		if _, err := tool.Execute(context.Background(), args); err == nil || !strings.Contains(err.Error(), "may have been sent already") {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := tools.SendDraftOnce(b.Desk, dr.ID); err == nil || taken.Load() != 1 {
		t.Fatalf("given to the server %d times, %v", taken.Load(), err)
	}

	// Two cards that both told of the first try are one more sending.
	told := tool.Pin(draftCall(dr.ID))

	for range 2 {
		_, _ = tool.Execute(context.Background(), told)
	}

	if taken.Load() != 2 {
		t.Errorf("two yeses to one second sending are %d", taken.Load()-1)
	}

	// Said not to have arrived: it waits like any other, and the yes that
	// still stands is for it.
	if err := b.DB.NotArrived(dr.ID); err != nil {
		t.Fatal(err)
	}

	if _, _ = tool.Execute(context.Background(), before); taken.Load() != 3 {
		t.Errorf("after it did not arrive: %d", taken.Load())
	}
}

/*
 * How a request approved in the office ended is what became of the deed: a
 * message nobody confirmed is not "failed", a command that ended with an
 * error code is not "carried out". On the page of who asked, and in the log.
 */
func TestAnApprovedCallEndsInTheOfficeAsItEnded(t *testing.T) {
	for _, c := range []struct {
		name         string
		deed         store.Deed
		err          error
		log          string
		done, unsure bool
	}{
		{"done", store.Deed{Outcome: agent.DeedDone, Result: "Sent."}, nil, carriedOut, true, false},
		{"an error", store.Deed{Outcome: agent.DeedFailed, Result: "connection refused"}, context.Canceled, didNotWork, false, false},
		{"a command with an error code", store.Deed{Outcome: agent.DeedFailed, Result: "Exited with code 2.\n\nno such file"}, nil, didNotWork, false, false},
		{"a question answered with a code", store.Deed{Outcome: agent.DeedUnknown, Result: "Exited with code 1.\n\n"}, nil, carriedOut, true, false},
		{"never confirmed", store.Deed{Outcome: agent.DeedUnknown, Result: "the mail server did not confirm"}, context.Canceled, notConfirmed, false, true},
		{"nothing to see it by", store.Deed{Outcome: agent.DeedUnknown, Result: "Clicked."}, nil, notConfirmed, false, true},
		{"not this time, and an earlier try unsure", store.Deed{Outcome: agent.DeedFailed, Result: "draft 1 was not sent this time (refused), and an earlier try was never confirmed, so the message may have been sent already"}, context.Canceled, notConfirmed, false, true},
	} {
		b := quietBrain(t)

		c.deed.Tool, c.deed.Summary, c.deed.Request, c.deed.InvocationID = "send_draft", "Send", "approved in your office by Ann", 7
		if _, err := b.DB.AddDeed(c.deed); err != nil {
			t.Fatal(err)
		}

		if got := b.endInOffice(7, c.err); got != c.log {
			t.Errorf("%s: the log says %q", c.name, got)
		}

		list, err := b.DB.Deeds(store.DeedFilter{Limit: 5})
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}

		if e, is := officeEndedOf(list[0]); !is || e.Done != c.done || e.Unsure != c.unsure || e.By != "Ann" {
			t.Errorf("%s: the page is given %+v", c.name, e)
		}
	}
}

// The whole way: one request, a yes, a server that never answers.
func TestTheOfficesLogSaysNotConfirmed(t *testing.T) {
	o := newMailOffice(t)
	silentMailbox(t, o.pat)
	o.press(t, o.draft(t).ID)
	o.approveAll(t, 1)

	logs, err := o.pat.OfficeLogs(seat.LogFilter{})
	if err != nil || len(logs) == 0 {
		t.Fatal(logs, err)
	}

	var words []string

	for _, l := range logs[0].Lines {
		if l.Kind == audit.Approval {
			words = append(words, l.What)
		}
	}

	if !slices.Contains(words, notConfirmed) || slices.Contains(words, didNotWork) {
		t.Errorf("the log: %q", words)
	}
}

// The program stopped in the middle of the sending: it may have gone.
func TestAMessageStoppedWhileItWasSentMayHaveGone(t *testing.T) {
	o := newMailOffice(t)
	dr := o.draft(t)
	call := o.press(t, dr.ID)

	o.pat.OfficeRound(context.Background())

	if moved, err := o.pat.DB.DecideInvocation(call.ID, store.InvocationApproved); err != nil || !moved {
		t.Fatal(moved, err)
	}

	o.pat.endStoppedInTheOffice(context.Background())

	ended := o.pat.OfficeEndedRequests(5)
	if len(ended) != 1 || !ended[0].Unsure || ended[0].Done {
		t.Errorf("%+v", ended)
	}

	if inv, err := o.pat.DB.Invocation(call.ID); err != nil || inv.Result != OfficeStoppedSending {
		t.Errorf("%+v %v", inv, err)
	}
}

// The program died while it was sending and is started again at once; Ann
// says yes to a second request for the same message. It is not sent, and it
// is not said that it failed: it may have gone.
func TestAYesWhileAMessageIsBeingSentIsUnsure(t *testing.T) {
	o := newMailOffice(t)
	dr := o.draft(t)
	o.press(t, dr.ID)

	if _, err := o.pat.DB.ClaimDraftOnce(dr.ID, ""); err != nil {
		t.Fatal(err)
	}

	o.approveAll(t, 1)

	if ended := o.pat.OfficeEndedRequests(5); len(ended) != 1 || ended[0].Done || !ended[0].Unsure || len(o.mail.Sent()) != 0 {
		t.Errorf("%+v, %d sent", ended, len(o.mail.Sent()))
	}
}
