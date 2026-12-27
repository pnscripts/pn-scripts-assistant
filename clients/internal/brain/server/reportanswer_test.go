package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
)

// A bad answer is reported to the maker by a message the person sees and
// sends: only the window opens it, only to that address.
func TestAnAnswerIsReportedInTheMailProgram(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")

	const route = "/api/answers/report"

	if w := askWith(s, "POST", route, here, "{}", nil); w.Code != http.StatusForbidden || *got {
		t.Errorf("another program here opened a message: %d", w.Code)
	}

	if askWith(s, "POST", route, "192.168.1.9:4000", "{}", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }); *got {
		t.Error("a phone opened a message on this computer")
	}

	if askWith(s, "POST", route, here, "{}", windowKey); !*got {
		t.Error("the window could not")
	}
}

func TestTheReportCarriesTheAnswerAndNothingElseOfTheAddress(t *testing.T) {
	var opened []string

	was := openOutside
	openOutside = func(target string) error { opened = append(opened, target); return nil }
	t.Cleanup(func() { openOutside = was })

	ts, _, _ := newServer(t)

	if status, out := codePost(t, ts.URL+"/api/answers/report", `{"text":"Bad & worse?\nbcc=x@example.org#+1 „лош“"}`); status != 200 {
		t.Fatalf("%d %v", status, out)
	}

	link, err := url.Parse(opened[0])
	if err != nil || link.Scheme != "mailto" || link.Opaque != ReportTo || link.Fragment != "" {
		t.Fatalf("opened %q (%v)", opened, err)
	}

	fields := map[string]string{}

	for _, pair := range strings.Split(link.RawQuery, "&") {
		name, value, _ := strings.Cut(pair, "=")

		said, err := url.PathUnescape(value)
		if err != nil {
			t.Fatal(err)
		}

		fields[name] = said
	}

	if len(fields) != 2 || !strings.HasSuffix(fields["body"], "The answer:\r\nBad & worse?\r\nbcc=x@example.org#+1 „лош“") {
		t.Errorf("the message: %q", fields)
	}

	// Windows takes an address of about two thousand characters.
	long := reportLink(strings.Repeat("Дълъг отговор. ", 5000))
	if len(long) > longestLink || !strings.HasSuffix(long, cutHere) {
		t.Errorf("a long answer: %d characters", len(long))
	}

	if _, err := url.PathUnescape(long); err != nil {
		t.Errorf("a letter was cut in half: %v", err)
	}
}
