package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The Day screen's routes (interface 2.0, step 4): the day is read by the
 * window and by a paired phone, never by another program on this
 * computer; a reminder is set, marked done and snoozed, each refusing
 * what it cannot do in words.
 */

func TestTheDayIsTheWindowsAndAPairedPhones(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Limited)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")
	phone := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	routes := []struct{ method, path string }{
		{"GET", "/api/day"}, {"POST", "/api/day/reminders"},
		{"POST", "/api/day/reminders/1/done"}, {"POST", "/api/day/reminders/1/snooze"},
	}

	for _, c := range routes {
		*got = false

		if w := askWith(s, c.method, c.path, here, "", nil); w.Code != http.StatusForbidden || *got {
			t.Errorf("another program here: %s %s gave %d (reached %v)", c.method, c.path, w.Code, *got)
		}

		*got = false

		if askWith(s, c.method, c.path, here, "", windowKey); !*got {
			t.Errorf("the window did not reach %s %s", c.method, c.path)
		}

		*got = false

		if askWith(s, c.method, c.path, "192.168.1.9:4000", "", phone); !*got {
			t.Errorf("a paired phone did not reach %s %s", c.method, c.path)
		}
	}
}

func dayOf(t *testing.T, base string) map[string]json.RawMessage {
	t.Helper()

	req, _ := http.NewRequest("GET", base+"/api/day", nil)
	req.Header.Set(DeskHeader, testDeskKey)

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(res.Body)
		t.Fatalf("day: %d %s", res.StatusCode, raw)
	}

	var out map[string]json.RawMessage

	json.NewDecoder(res.Body).Decode(&out)

	return out
}

func postDay(t *testing.T, url, body string) (int, string) {
	t.Helper()

	res, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	raw, _ := io.ReadAll(res.Body)

	return res.StatusCode, string(raw)
}

func TestARemindersIsSetDoneAndSnoozedFromTheDay(t *testing.T) {
	ts, db, _ := newServer(t)

	soon := time.Now().Add(2 * time.Hour).Format("2006-01-02T15:04")

	for _, c := range []struct{ body, why string }{
		{`{"what":"","at":"` + soon + `"}`, "Say what"},
		{`{"what":"x","at":"tomorrow"}`, "not a date"},
		{`{"what":"x","at":"` + time.Now().Add(-2*time.Hour).Format("2006-01-02T15:04") + `"}`, "has passed"},
		{`{"what":"` + strings.Repeat("я", 301) + `","at":"` + soon + `"}`, "300"},
	} {
		if code, body := postDay(t, ts.URL+"/api/day/reminders", c.body); code != http.StatusBadRequest || !strings.Contains(body, c.why) {
			t.Errorf("%s: %d %s", c.body, code, body)
		}
	}

	code, body := postDay(t, ts.URL+"/api/day/reminders", `{"what":"Call the bank","at":"`+soon+`"}`)
	if code != http.StatusOK {
		t.Fatalf("set: %d %s", code, body)
	}

	var r store.Reminder

	json.Unmarshal([]byte(body), &r)

	if !strings.Contains(string(dayOf(t, ts.URL)["today"])+string(dayOf(t, ts.URL)["next"]), "Call the bank") {
		t.Error("the new reminder is not on the day")
	}

	path := ts.URL + "/api/day/reminders/" + jsonNumber(r.ID)

	if code, body := postDay(t, path+"/snooze", `{"minutes":90}`); code != http.StatusOK {
		t.Fatalf("snooze: %d %s", code, body)
	}

	got, _ := db.Reminder(r.ID)
	if want := r.At.Add(90 * time.Minute); !got.At.Equal(want.Truncate(time.Second)) {
		t.Errorf("snoozed to %v, want %v", got.At, want)
	}

	if code, _ := postDay(t, path+"/snooze", `{"minutes":-5}`); code != http.StatusBadRequest {
		t.Errorf("a snooze backwards gave %d", code)
	}

	if code, body := postDay(t, path+"/done", `{}`); code != http.StatusOK {
		t.Fatalf("done: %d %s", code, body)
	}

	if got, _ := db.Reminder(r.ID); got.SaidAt == nil {
		t.Error("done is not kept")
	}

	if code, body := postDay(t, ts.URL+"/api/day/reminders/9999/done", `{}`); code != http.StatusNotFound || !strings.Contains(body, "not there") {
		t.Errorf("done of nothing: %d %s", code, body)
	}
}

func jsonNumber(n int64) string { raw, _ := json.Marshal(n); return string(raw) }

// A calendar write another program asked for is answered at the computer
// only: a paired phone is told so on the Day screen, as on the approvals
// list, instead of being offered buttons that can only be refused (review
// of step 4).
func TestADevicesDayMarksCardsAnsweredAtTheComputer(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	if _, err := s.brain.DB.RecordInvocationAskedBy(0, "put_in_the_diary", `{"title":"Meeting","starts":"2030-01-02 11:00"}`,
		"Put in the diary: Meeting", "", "mutating", "petrel-zzq 2.0"); err != nil {
		t.Fatal(err)
	}

	offer, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(offer, "phone", "192.168.1.9")
	phone := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	marked := func(from string, set func(*http.Request)) bool {
		w := askWith(s, "GET", "/api/day", from, "", set)
		if w.Code != http.StatusOK {
			t.Fatalf("day from %s: %d %s", from, w.Code, w.Body.String())
		}

		var v struct {
			Waiting []struct {
				AtTheComputerOnly bool `json:"at_the_computer_only"`
			} `json:"waiting"`
		}

		json.Unmarshal(w.Body.Bytes(), &v)

		if len(v.Waiting) != 1 {
			t.Fatalf("waiting from %s: %s", from, w.Body.String())
		}

		return v.Waiting[0].AtTheComputerOnly
	}

	if !marked("192.168.1.9:4000", phone) {
		t.Error("a phone is offered buttons for a card answered at the computer only")
	}

	if marked(here, windowKey) {
		t.Error("the window is told its own card is answered elsewhere")
	}
}
