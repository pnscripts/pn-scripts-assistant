package routines

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func sofia(t *testing.T) *time.Location {
	t.Helper()

	loc, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		t.Skip("no time zone database here")
	}

	return loc
}

func at(t *testing.T, loc *time.Location, s string) time.Time {
	t.Helper()

	v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}

	return v
}

func TestEachRepeatComesRoundWhenItSays(t *testing.T) {
	loc := sofia(t)

	cases := []struct {
		name string
		s    Schedule
		from string
		want []string
	}{
		{"daily", Schedule{Repeat: Daily, At: "08:00"}, "2026-12-07 07:59",
			[]string{"2026-12-07 08:00", "2026-12-08 08:00", "2026-12-09 08:00"}},
		{"daily from the minute itself", Schedule{Repeat: Daily, At: "08:00"}, "2026-12-07 08:00",
			[]string{"2026-12-08 08:00"}},
		// Monday 7 December 2026; Friday is 11.12.
		{"weekly on Friday", Schedule{Repeat: Weekly, Days: []int{5}, At: "16:00"}, "2026-12-07 10:00",
			[]string{"2026-12-11 16:00", "2026-12-18 16:00"}},
		{"weekly on two days", Schedule{Repeat: Weekly, Days: []int{1, 4}, At: "09:30"}, "2026-12-07 10:00",
			[]string{"2026-12-10 09:30", "2026-12-14 09:30", "2026-12-17 09:30"}},
		{"monthly on the 31st falls on the last day", Schedule{Repeat: Monthly, Day: 31, At: "18:00"}, "2027-01-31 18:00",
			[]string{"2027-02-28 18:00", "2027-03-31 18:00", "2027-04-30 18:00"}},
		{"every six hours from 02:00", Schedule{Repeat: Hourly, Every: 6, At: "02:00"}, "2026-12-07 15:00",
			[]string{"2026-12-07 20:00", "2026-12-08 02:00", "2026-12-08 08:00"}},
	}

	for _, c := range cases {
		s, err := c.s.Clean()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}

		from := at(t, loc, c.from)

		for _, w := range c.want {
			next := s.Next(from)
			if got := next.Format("2006-01-02 15:04"); got != w {
				t.Fatalf("%s: after %s came %s, want %s", c.name, from.Format("2006-01-02 15:04"), got, w)
			}

			from = next
		}
	}
}

func TestASummerTimeChangeKeepsTheWallClock(t *testing.T) {
	loc := sofia(t)
	s := Schedule{Repeat: Daily, At: "08:00"}

	// Clocks go forward on 28.03.2027 and back on 31.10.2027 in Sofia.
	for _, from := range []string{"2027-03-27 09:00", "2027-10-30 09:00"} {
		next := s.Next(at(t, loc, from))
		if next.Hour() != 8 || next.Minute() != 0 {
			t.Fatalf("after %s the run is at %s, not 08:00", from, next)
		}
	}

	// A time that does not exist that day still runs that day.
	gap := Schedule{Repeat: Daily, At: "03:30"}
	next := gap.Next(at(t, loc, "2027-03-28 00:00"))

	if y, m, d := next.Date(); y != 2027 || m != 3 || d != 28 {
		t.Fatalf("03:30 on the day the clocks jump ran on %s", next)
	}
}

func TestLastIsTheLatestRunAtOrBefore(t *testing.T) {
	loc := sofia(t)
	s := Schedule{Repeat: Weekly, Days: []int{5}, At: "16:00"}

	if got := s.Last(at(t, loc, "2026-12-11 16:00")).Format("2006-01-02 15:04"); got != "2026-12-11 16:00" {
		t.Fatalf("at the minute: %s", got)
	}

	if got := s.Last(at(t, loc, "2026-12-11 15:59")).Format("2006-01-02 15:04"); got != "2026-12-04 16:00" {
		t.Fatalf("a minute before: %s", got)
	}
}

func TestAScheduleThatCannotBeMeantIsRefusedByItsKey(t *testing.T) {
	cases := map[string]Schedule{
		"at":     {Repeat: Daily, At: "25:00"},
		"repeat": {Repeat: "yearly", At: "08:00"},
		"days":   {Repeat: Weekly, At: "08:00"},
		"day":    {Repeat: Monthly, Day: 32, At: "08:00"},
		"every":  {Repeat: Hourly, Every: 5, At: "08:00"},
	}

	for key, s := range cases {
		_, err := s.Clean()

		var p Problem
		if !errors.As(err, &p) || p.Key != key {
			t.Errorf("%+v: %v, want the key %q", s, err, key)
		}
	}

	bad := Schedule{Repeat: Weekly, Days: []int{7}, At: "08:00"}
	if _, err := bad.Clean(); err == nil {
		t.Fatal("day 7 of the week was taken")
	}
}

func TestCleanKeepsOnlyWhatItsRepeatUses(t *testing.T) {
	s, err := Schedule{Repeat: Weekly, Days: []int{5, 1, 5}, Day: 3, Every: 2, At: "8:05"}.Clean()
	if err != nil {
		t.Fatal(err)
	}

	if s.At != "08:05" || len(s.Days) != 2 || s.Days[0] != 1 || s.Day != 0 || s.Every != 0 {
		t.Fatalf("kept %+v", s)
	}
}

func TestMissedRunsCatchUpOnceForTheLatest(t *testing.T) {
	loc := sofia(t)
	s := Schedule{Repeat: Daily, At: "08:00"}
	made := at(t, loc, "2026-12-01 10:00")
	handled := at(t, loc, "2026-12-04 08:00")

	// Off for three mornings: one run, for the latest.
	now := at(t, loc, "2026-12-07 09:14")

	due, ok := Due(s, made, handled, now)
	if !ok || due.Format("2006-01-02 15:04") != "2026-12-07 08:00" {
		t.Fatalf("due %v %v", due, ok)
	}

	// Taken: nothing more until tomorrow.
	if _, ok := Due(s, made, due, now.Add(3*time.Hour)); ok {
		t.Fatal("the same run came round twice")
	}

	// Never a run from before the routine was made.
	if _, ok := Due(s, at(t, loc, "2026-12-07 09:00"), time.Time{}, now); ok {
		t.Fatal("a routine made at 09:00 ran for 08:00 of that day")
	}
}

func TestALateRunSaysWhy(t *testing.T) {
	loc := sofia(t)
	due := at(t, loc, "2026-12-06 08:00")

	if got := Late(due, due.Add(time.Minute), time.Time{}, time.Time{}); got != "" {
		t.Fatalf("on time read as late: %q", got)
	}

	late := at(t, loc, "2026-12-06 09:14")

	if got := Late(due, late, at(t, loc, "2026-12-06 09:10"), at(t, loc, "2026-12-06 09:12")); got != LateOff {
		t.Fatalf("switched on at 09:10: %q", got)
	}

	if got := Late(due, late, at(t, loc, "2026-12-01 09:00"), at(t, loc, "2026-12-06 09:12")); got != LateClosed {
		t.Fatalf("started at 09:12: %q", got)
	}

	if got := Late(due, late, at(t, loc, "2026-12-01 09:00"), at(t, loc, "2026-12-05 09:00")); got != LateAsleep {
		t.Fatalf("running all along: %q", got)
	}
}

func TestARoutineIsCheckedBeforeItIsKept(t *testing.T) {
	good := Routine{Kind: Ask, Title: "  Invoices   summary ", Instruction: " read them ", Schedule: Schedule{Repeat: Daily, At: "08:00"}}

	r, err := Check(good)
	if err != nil || r.Title != "Invoices summary" || r.Instruction != "read them" {
		t.Fatalf("%+v %v", r, err)
	}

	backup := good
	backup.Kind = Backup

	if r, _ := Check(backup); r.Instruction != "" {
		t.Fatal("a built-in kind kept words of its own")
	}

	for key, bad := range map[string]Routine{
		"kind":            {Kind: "shell", Title: "x", Schedule: good.Schedule},
		"title":           {Kind: Mail, Title: "  ", Schedule: good.Schedule},
		"titleLong":       {Kind: Mail, Title: strings.Repeat("я", MostTitle+1), Schedule: good.Schedule},
		"instruction":     {Kind: Ask, Title: "x", Schedule: good.Schedule},
		"instructionLong": {Kind: Ask, Title: "x", Instruction: strings.Repeat("я", MostInstruction+1), Schedule: good.Schedule},
	} {
		_, err := Check(bad)

		var p Problem
		if !errors.As(err, &p) || p.Key != key {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestTheTemplatesAreWholeInBothLanguages(t *testing.T) {
	seen := map[string]bool{}

	for _, tp := range Templates() {
		if seen[tp.ID] {
			t.Fatalf("%s twice", tp.ID)
		}

		seen[tp.ID] = true

		if tp.Title == "" || tp.TitleBG == "" || tp.What == "" || tp.WhatBG == "" {
			t.Errorf("%s is missing words", tp.ID)
		}

		if tp.Kind == Ask && (tp.Instruction == "" || tp.InstructionBG == "") {
			t.Errorf("%s has nothing to do", tp.ID)
		}

		for _, lang := range []string{"en", "bg"} {
			if _, err := Check(FromTemplate(tp, lang)); err != nil {
				t.Errorf("%s in %s: %v", tp.ID, lang, err)
			}
		}

		for _, s := range []string{tp.Title, tp.TitleBG, tp.What, tp.WhatBG, tp.Instruction, tp.InstructionBG} {
			if strings.ContainsAny(s, "\u2013\u2014") {
				t.Errorf("%s has a dash: %q", tp.ID, s)
			}
		}
	}

	for _, id := range []string{"contract-renewals", "memory-backup", "learn-documents"} {
		if !seen[id] {
			t.Errorf("the board's template %s is missing", id)
		}
	}
}

func TestOnlyReadingAndModelWorkIsHeavy(t *testing.T) {
	if Mail.Heavy() || Backup.Heavy() || !Learn.Heavy() || !Ask.Heavy() {
		t.Fatal("heavy kinds changed")
	}

	for _, k := range Kinds() {
		if k.MostTime() <= 0 || k.MostTime() > 30*time.Minute {
			t.Errorf("%s may run for %s", k, k.MostTime())
		}
	}
}
