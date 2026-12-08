package brain

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The Day screen's brain (interface 2.0, step 4): today and the next days
 * in time order across the diary, the online calendar, the reminders, the
 * dated to-do items and the automatic tasks; the online calendar read at
 * most every few minutes and its problem said; Snooze never into the past;
 * and the calendar writes waiting for a yes, with whether they ask.
 */

func TestTheDayGathersEveryDrawerInTimeOrder(t *testing.T) {
	b := testBrain(t)
	now := time.Now()
	today := dayStart(now)

	b.DB.PutInTheDiary(store.Event{Title: "Week review", Starts: today.Add(9*time.Hour + 30*time.Minute),
		Ends: today.Add(10 * time.Hour)})
	rem, _ := b.DB.AddReminder("Invoices to the accountant", today.Add(11*time.Hour))
	b.DB.AddReminder("Pay Ivan Ltd", today.AddDate(0, 0, 2).Add(10*time.Hour))
	old, _ := b.DB.AddReminder("said yesterday", today.Add(-3*time.Hour))
	b.DB.MarkReminderSaid(old.ID, old.At, today.Add(-2*time.Hour))
	b.DB.AddReminder("far away", today.AddDate(0, 0, 30))

	due := today
	b.DB.AddTodo("work", "Prepare the offer", &due)
	late := today.AddDate(0, 0, -2)
	b.DB.AddTodo("", "Renew the domain", &late)
	b.DB.AddTodo("", "Buy toner", nil)

	b.DB.NewGoal(store.Goal{Name: "Invoice summary", EveryDays: 7})
	id, _ := b.DB.NewGoal(store.Goal{Name: "Back up the site", EveryDays: 7, StartsItself: true})
	g, _ := b.DB.Goal(id)
	g.NextDue = today.AddDate(0, 0, 4).Add(16 * time.Hour)
	b.DB.UpdateGoal(*g)
	b.DB.NewGoal(store.Goal{Name: "No rhythm"})

	v := b.Day(context.Background(), now, false)

	var todayKinds, nextKinds []string
	for _, i := range v.Today {
		todayKinds = append(todayKinds, i.Kind+":"+i.What)
	}

	for _, i := range v.Next {
		nextKinds = append(nextKinds, i.Kind+":"+i.What)
	}

	// Whole-day things first, then by the hour; the late to-do item on today.
	got := strings.Join(todayKinds, " | ")
	for _, want := range []string{"todo:Prepare the offer", "todo:Renew the domain", "diary:Week review",
		"reminder:Invoices to the accountant", "automatic:Invoice summary"} {
		if !strings.Contains(got, want) {
			t.Errorf("today lacks %s: %s", want, got)
		}
	}

	if strings.Contains(got, "said yesterday") || strings.Contains(got, "Buy toner") || strings.Contains(got, "No rhythm") {
		t.Errorf("today shows what is not of today: %s", got)
	}

	if strings.Index(got, "todo:") > strings.Index(got, "diary:Week review") ||
		strings.Index(got, "diary:Week review") > strings.Index(got, "reminder:Invoices") {
		t.Errorf("today is not in time order: %s", got)
	}

	if want := "reminder:Pay Ivan Ltd | automatic:Back up the site"; strings.Join(nextKinds, " | ") != want {
		t.Errorf("the next days: %q, want %q", strings.Join(nextKinds, " | "), want)
	}

	for _, i := range v.Today {
		switch i.What {
		case "Renew the domain":
			if !i.Late || i.Due == nil || !i.Due.Equal(late) {
				t.Errorf("the late item does not say it is late: %+v", i)
			}
		case "Invoices to the accountant":
			if i.ID != rem.ID || i.Said != nil {
				t.Errorf("the reminder: %+v", i)
			}
		case "Prepare the offer":
			if i.List != "work" || !i.AllDay {
				t.Errorf("the to-do item: %+v", i)
			}
		}
	}

	if len(v.Todos) != 3 {
		t.Errorf("the list has %d items, want 3", len(v.Todos))
	}

	if len(v.Calendars) != 1 || v.Calendars[0].Kind != DayDiary || v.OnlineSetUp {
		t.Errorf("calendars without an online one: %+v", v.Calendars)
	}

	// Done: the reminder stays on today, marked done before its time.
	if _, err := b.DayReminderDone(rem.ID, today.Add(10*time.Hour)); err != nil {
		t.Fatal(err)
	}

	for _, i := range b.Day(context.Background(), now, false).Today {
		if i.ID == rem.ID && i.Kind == DayReminder && (i.Said == nil || !i.Early) {
			t.Errorf("a reminder marked done does not say so: %+v", i)
		}
	}
}

func TestSnoozeIsNeverIntoThePast(t *testing.T) {
	b := testBrain(t)
	now := time.Now().Truncate(time.Second)

	soon, _ := b.DB.AddReminder("soon", now.Add(20*time.Minute))
	past, _ := b.DB.AddReminder("past", now.Add(-3*time.Hour))
	said, _ := b.DB.AddReminder("said", now.Add(-time.Hour))
	b.DB.MarkReminderSaid(said.ID, said.At, now.Add(-time.Hour))

	cases := []struct {
		id   int64
		want time.Time
	}{
		{soon.ID, now.Add(80 * time.Minute)},
		{past.ID, now.Add(time.Hour)},
		{said.ID, now.Add(time.Hour)},
	}

	for _, c := range cases {
		r, err := b.DaySnooze(c.id, time.Hour, now)
		if err != nil {
			t.Fatal(err)
		}

		if !r.At.Equal(c.want) || r.SaidAt != nil {
			t.Errorf("reminder %d snoozed to %v (said %v), want %v and owed", c.id, r.At, r.SaidAt, c.want)
		}
	}

	if _, err := b.DaySnooze(999, time.Hour, now); err != store.ErrNoReminder {
		t.Errorf("snoozing nothing: %v", err)
	}
}

// calendar is a CalDAV calendar at /cal/ for anna that counts its readings.
type calendar struct {
	mu      sync.Mutex
	reports int
	asked   int
	ics     string
}

func (c *calendar) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "PROPFIND" {
		c.mu.Lock()
		c.asked++
		c.mu.Unlock()
	}

	if u, p, _ := r.BasicAuth(); u != "anna" || p != "app-password" {
		w.WriteHeader(http.StatusUnauthorized)

		return
	}

	io.Copy(io.Discard, r.Body)

	c.mu.Lock()
	defer c.mu.Unlock()

	w.WriteHeader(http.StatusMultiStatus)

	if r.Method == "PROPFIND" {
		io.WriteString(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav">`+
			`<d:response><d:href>/cal/</d:href><d:propstat><d:prop><d:displayname>Work</d:displayname>`+
			`<d:resourcetype><d:collection/><c:calendar/></d:resourcetype></d:prop></d:propstat></d:response></d:multistatus>`)

		return
	}

	c.reports++
	io.WriteString(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav">`+
		`<d:response><d:href>/cal/a.ics</d:href><d:propstat><d:prop><c:calendar-data>`+c.ics+
		`</c:calendar-data></d:prop></d:propstat></d:response></d:multistatus>`)
}

func TestTheOnlineCalendarIsReadEveryFewMinutesAndSaysWhyNot(t *testing.T) {
	now := time.Now()
	at := dayStart(now).Add(16*time.Hour + 30*time.Minute).UTC()

	cal := &calendar{ics: "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:a\r\nSUMMARY:Call with Hosting Plus\r\nDTSTART:" +
		at.Format("20060102T150405Z") + "\r\nDTEND:" + at.Add(20*time.Minute).Format("20060102T150405Z") +
		"\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"}
	srv := httptest.NewServer(cal)
	defer srv.Close()

	b := testBrain(t)
	b.Cfg.CalendarURL, b.Cfg.CalendarUser, b.Cfg.CalendarPassword = srv.URL+"/cal/", "anna", "app-password"

	v := b.Day(context.Background(), now, false)

	if len(v.Calendars) != 2 || v.Calendars[1].Name != "Work" || !v.Calendars[1].Adds || v.Calendars[1].Read == nil {
		t.Fatalf("the online calendar: %+v", v.Calendars)
	}

	found := false
	for _, i := range v.Today {
		if i.Kind == DayOnline && i.What == "Call with Hosting Plus" && i.Calendar == "Work" && i.At.Equal(at.Local()) {
			found = true
		}
	}

	if !found {
		t.Fatalf("the online event is not on today: %+v", v.Today)
	}

	b.Day(context.Background(), now.Add(time.Minute), false)

	if cal.reports != 1 {
		t.Errorf("read %d times within a few minutes, want once", cal.reports)
	}

	b.Day(context.Background(), now.Add(2*time.Minute), true)
	b.Day(context.Background(), now.Add(2*time.Minute+onlineFresh), false)

	if cal.reports != 3 {
		t.Errorf("Refresh and an old reading read %d times in all, want 3", cal.reports)
	}

	// A wrong password: nothing old shown as if current, and why.
	b.Cfg.CalendarPassword = "wrong"
	v = b.Day(context.Background(), now.Add(3*time.Minute+onlineFresh), false)

	if c := v.Calendars[1]; c.Problem == "" || c.Read != nil {
		t.Errorf("a refused calendar: %+v", c)
	}

	for _, i := range v.Today {
		if i.Kind == DayOnline {
			t.Errorf("a calendar that could not be read still shows %+v", i)
		}
	}
}

func TestTheDayShowsCalendarWritesWaitingAndWhetherTheyAsk(t *testing.T) {
	b := testBrain(t)

	b.DB.RecordInvocationIn(0, "put_in_the_diary", `{"title":"Meeting"}`, "Put in the diary: Meeting", "Записване в дневника: Meeting", "mutating")
	b.DB.RecordInvocationIn(0, "write_file", `{"path":"/tmp/x"}`, "Write /tmp/x", "", "mutating")

	v := b.Day(context.Background(), time.Now(), false)

	if len(v.Waiting) != 1 || v.Waiting[0].Tool != "put_in_the_diary" {
		t.Fatalf("waiting: %+v", v.Waiting)
	}

	// A new brain asks about the new (config.Default: granted, ADR 0009),
	// so every diary entry waits for a yes.
	if w := v.Calendars[0].Writes; w != WritesAsk {
		t.Errorf("a new brain writes the diary without asking: %q", w)
	}

	// Set to act freely, the screen says so rather than claim a yes is
	// waited for.
	b.Cfg.Freedom = "everything"

	if w := b.Day(context.Background(), time.Now(), false).Calendars[0].Writes; w != WritesFree {
		t.Errorf("on everything the diary is written without asking: %q", w)
	}

	b.Cfg.Freedom = "ask"

	if w := b.Day(context.Background(), time.Now(), false).Calendars[0].Writes; w != WritesAsk {
		t.Errorf("asked every time, the diary asks: %q", w)
	}

	b.Permits.ForThisRun("put_in_the_diary")
	b.Permits.ForThisRun("change_the_diary")

	if w := b.Day(context.Background(), time.Now(), false).Calendars[0].Writes; w != WritesFree {
		t.Errorf("allowed without asking is not said: %q", w)
	}
}

// An appointment written to the online calendar is on the day at once, not
// after the last reading grows old (found in the UI walk: Save, and the
// meeting was not under the next days for five minutes).
func TestAWriteToTheOnlineCalendarIsOnTheDayAtOnce(t *testing.T) {
	now := time.Now()
	cal := &calendar{ics: "BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n"}
	srv := httptest.NewServer(cal)
	defer srv.Close()

	b := testBrain(t)
	b.Cfg.CalendarURL, b.Cfg.CalendarUser, b.Cfg.CalendarPassword = srv.URL+"/cal/", "anna", "app-password"

	b.Day(context.Background(), now, false)

	// The calendar server takes a PUT as a write; this stub answers every
	// method with the list, so count the reading only.
	b.planner().Wrote()

	b.Day(context.Background(), now.Add(time.Minute), false)

	if cal.reports != 2 {
		t.Errorf("after a write the calendar was read %d times in all, want 2", cal.reports)
	}
}
