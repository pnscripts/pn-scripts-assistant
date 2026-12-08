package brain

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/risk"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The Day screen, review pass 1: a long history of reminders does not
 * push today's off the screen; a diary event that ended at midnight is not
 * on today, one that began before today says so; whether a calendar write
 * asks is said per calendar; a calendar that could not be read is not asked
 * again on every press; and dropping the reading never waits for one.
 */

func TestALongHistoryOfRemindersDoesNotHideToday(t *testing.T) {
	b := testBrain(t)
	now := time.Now()
	old := dayStart(now).AddDate(-1, 0, 0)

	for i := 0; i < 520; i++ {
		r, _ := b.DB.AddReminder("old", old.Add(time.Duration(i)*time.Minute))
		b.DB.MarkReminderSaid(r.ID, r.At, r.At)
	}

	b.DB.AddReminder("today's", dayStart(now).Add(23*time.Hour))
	b.DB.AddReminder("in two days", dayStart(now).AddDate(0, 0, 2).Add(9*time.Hour))

	v := b.Day(context.Background(), now, false)

	var all []string
	for _, i := range append(v.Today, v.Next...) {
		all = append(all, i.What)
	}

	if got := strings.Join(all, "|"); !strings.Contains(got, "today's") || !strings.Contains(got, "in two days") || strings.Contains(got, "old") {
		t.Errorf("the day after 520 said reminders: %s", got)
	}
}

func TestADiaryEventIsOnTheDaysItIsOn(t *testing.T) {
	b := testBrain(t)
	now := time.Now()
	today := dayStart(now)
	end := today.AddDate(0, 0, 1+dayAhead)

	b.DB.PutInTheDiary(store.Event{Title: "yesterday all day", AllDay: true, Starts: today.AddDate(0, 0, -1), Ends: today})
	b.DB.PutInTheDiary(store.Event{Title: "ended at midnight", Starts: today.Add(-time.Hour), Ends: today})
	b.DB.PutInTheDiary(store.Event{Title: "starts after the window", Starts: end, Ends: end.Add(time.Hour)})
	b.DB.PutInTheDiary(store.Event{Title: "began yesterday", Starts: today.Add(-2 * time.Hour), Ends: today.Add(2 * time.Hour)})

	v := b.Day(context.Background(), now, false)

	var got []string
	for _, i := range append(v.Today, v.Next...) {
		got = append(got, i.What)

		if i.What == "began yesterday" && !i.Began {
			t.Errorf("an event that began before today does not say so: %+v", i)
		}
	}

	if strings.Join(got, "|") != "began yesterday" {
		t.Errorf("the day: %v, want only the event still on today", got)
	}
}

func TestWhetherACalendarWriteAsksIsSaidPerCalendar(t *testing.T) {
	srv := httptest.NewServer(&calendar{ics: "BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n"})
	defer srv.Close()

	b := testBrain(t)
	b.Cfg.CalendarURL, b.Cfg.CalendarUser, b.Cfg.CalendarPassword = srv.URL+"/cal/", "anna", "app-password"
	b.CalendarSetUp(true)
	b.Cfg.Freedom = "ask"

	writes := func() map[string]string {
		out := map[string]string{}
		for _, c := range b.Day(context.Background(), time.Now(), true).Calendars {
			out[c.Kind] = c.Writes
		}

		return out
	}

	if w := writes(); w[DayDiary] != WritesAsk || w[DayOnline] != WritesAsk {
		t.Errorf("asked every time: %v", w)
	}

	b.Permits.ForThisRun("put_in_the_diary")

	if w := writes(); w[DayDiary] != WritesSome || w[DayOnline] != WritesAsk {
		t.Errorf("one diary write allowed: %v", w)
	}

	b.Permits.ForThisRun("change_the_diary")

	if w := writes(); w[DayDiary] != WritesFree || w[DayOnline] != WritesAsk {
		t.Errorf("the diary allowed, the online calendar asks: %v", w)
	}

	b.Permits.Remember("write_calendar", "refuse", "test")

	if w := writes(); w[DayOnline] != WritesOff {
		t.Errorf("refused under Permissions: %v", w)
	}

	// Mixes (review pass 2): one diary tool allowed and one refused is
	// "some" (not "free"); one asking and one refused is not "every entry
	// waits", it is WritesPartOff.
	b.Permits.Remember("change_the_diary", "refuse", "test")

	if w := writes(); w[DayDiary] != WritesSome {
		t.Errorf("allowed and refused: %v", w)
	}

	b.Permits = nil
	b.Agent.MayI = func(_, tool string, _ bool, _ risk.Level) permits.Answer {
		if tool == "change_the_diary" {
			return permits.Refuse
		}

		return permits.Ask
	}

	if w := writes(); w[DayDiary] != WritesPartOff {
		t.Errorf("asking and refused: %v", w)
	}
}

// A reading cut short by its own caller (the page closed) is not kept as
// the calendar's problem (review pass 2).
func TestAReadingCutShortByItsCallerIsNotKept(t *testing.T) {
	cal := &calendar{ics: "BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n"}
	srv := httptest.NewServer(cal)
	defer srv.Close()

	b := testBrain(t)
	b.Cfg.CalendarURL, b.Cfg.CalendarUser, b.Cfg.CalendarPassword = srv.URL+"/cal/", "anna", "app-password"

	gone, cancel := context.WithCancel(context.Background())
	cancel()

	now := time.Now()
	b.Day(gone, now, false)

	v := b.Day(context.Background(), now.Add(5*time.Second), false)
	if c := v.Calendars[1]; c.Problem != "" || c.Read == nil {
		t.Errorf("a reading its caller gave up on was kept: %+v", c)
	}
}

func TestACalendarThatCouldNotBeReadIsNotAskedOnEveryPress(t *testing.T) {
	cal := &calendar{}
	srv := httptest.NewServer(cal)
	defer srv.Close()

	b := testBrain(t)
	b.Cfg.CalendarURL, b.Cfg.CalendarUser, b.Cfg.CalendarPassword = srv.URL+"/cal/", "anna", "wrong"

	now := time.Now()
	asked := func() int { cal.mu.Lock(); defer cal.mu.Unlock(); return cal.asked }

	b.Day(context.Background(), now, false)
	b.Day(context.Background(), now.Add(10*time.Second), false)

	if n := asked(); n != 1 {
		t.Errorf("a refused calendar was asked %d times within seconds, want 1", n)
	}

	if v := b.Day(context.Background(), now.Add(20*time.Second), false); v.Calendars[1].Problem == "" {
		t.Error("the problem is not said while it is kept")
	}

	b.Day(context.Background(), now.Add(30*time.Second), true)
	b.Day(context.Background(), now.Add(2*time.Minute), false)

	if n := asked(); n != 3 {
		t.Errorf("Refresh and a minute later asked %d times in all, want 3", n)
	}
}

func TestDroppingTheReadingNeverWaitsForOne(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	defer once.Do(func() { close(release) })

	b := testBrain(t)
	b.Cfg.CalendarURL = srv.URL + "/cal/"

	reading := make(chan struct{})
	go func() { b.Day(context.Background(), time.Now(), false); close(reading) }()
	defer func() { <-reading }()
	time.Sleep(200 * time.Millisecond)

	done := make(chan struct{})
	go func() { b.ForgetOnlineReading(); close(done) }()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("dropping the reading waited for a reading in progress")
	}

	once.Do(func() { close(release) })
}
