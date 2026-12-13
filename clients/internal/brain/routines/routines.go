/*
 * Package routines holds every rule of the automatic (recurring) tasks
 * that a rule can decide: when a routine comes round, which time it is due
 * for after the computer was off, why a run was late, what a routine may
 * be and how many there may be. The engine that runs them is the brain's
 * (brain/routines.go); this package reads no clock and touches no file.
 *
 * A schedule is read by the wall clock of the machine, like the quiet
 * hours: "every day at 08:00" stays 08:00 across a summer time change. A
 * time that does not exist on the day of the change (02:30 when the clocks
 * jump from 02:00 to 03:00) is the moment after the jump, as Go's time.Date
 * makes it, so the run happens that day rather than not at all.
 */
package routines

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Repeat is how a routine comes round.
type Repeat string

const (
	Daily   Repeat = "daily"   // every day at At
	Weekly  Repeat = "weekly"  // on Days of the week at At
	Monthly Repeat = "monthly" // on Day of the month at At (the last day when shorter)
	Hourly  Repeat = "hours"   // every Every hours from At to the end of each day
)

// Schedule is when a routine comes round.
type Schedule struct {
	Repeat Repeat `json:"repeat"`

	// At is the time of day, "HH:MM". For Hourly it is the first run of
	// each day.
	At string `json:"at"`

	// Days are the days of the week for Weekly, 0 for Sunday to 6.
	Days []int `json:"days,omitempty"`

	// Day is the day of the month for Monthly, 1 to 31; a month with fewer
	// days runs on its last day.
	Day int `json:"day,omitempty"`

	// Every is the hours between runs for Hourly: one of EveryHours.
	Every int `json:"every,omitempty"`
}

// EveryHours are the gaps an hourly routine may have: each divides the day,
// so the runs fall at the same hours every day.
var EveryHours = []int{1, 2, 3, 4, 6, 8, 12}

// lookAround is how far Next and Last look for a run: a year and a bit, so
// that a monthly run on the 31st and a weekly run are always found.
const lookAround = 400

// Problem is a schedule or a routine that could not be meant, with the key
// the page says it by ("rt.err.<key>").
type Problem struct {
	Key  string
	What string
}

func (p Problem) Error() string { return p.What }

func problem(key, what string) error { return Problem{Key: key, What: what} }

// ErrNeedsPro is a template of Pro set up while Pro is not active.
var ErrNeedsPro = Problem{Key: "pro", What: "this ready task comes with PN Scripts Assistant Pro"}

// ProblemKeys are every key a Problem can carry, so a test can hold the
// page's words to them.
func ProblemKeys() []string {
	return []string{"repeat", "at", "days", "day", "every", "title", "titleLong", "instruction",
		"instructionLong", "kind", "tooMany", "template", "pro"}
}

// clock reads "HH:MM" into minutes after midnight.
func clock(s string) (int, bool) {
	h, m, found := strings.Cut(strings.TrimSpace(s), ":")
	if !found || len(m) != 2 || len(h) < 1 || len(h) > 2 {
		return 0, false
	}

	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)

	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}

	return hh*60 + mm, true
}

// Clean is the schedule as it is kept: the time written "HH:MM", the days
// in order with no repeats, and nothing kept that its repeat does not use.
// It refuses a schedule that could not be meant.
func (s Schedule) Clean() (Schedule, error) {
	at, ok := clock(s.At)
	if !ok {
		return Schedule{}, problem("at", `the time is written like "08:00"`)
	}

	out := Schedule{Repeat: s.Repeat, At: fmt.Sprintf("%02d:%02d", at/60, at%60)}

	switch s.Repeat {
	case Daily:
	case Weekly:
		seen := map[int]bool{}

		for _, d := range s.Days {
			if d < 0 || d > 6 {
				return Schedule{}, problem("days", "a day of the week is 0 (Sunday) to 6 (Saturday)")
			}

			if !seen[d] {
				seen[d] = true
				out.Days = append(out.Days, d)
			}
		}

		if len(out.Days) == 0 {
			return Schedule{}, problem("days", "a weekly routine needs at least one day")
		}

		sort.Ints(out.Days)
	case Monthly:
		if s.Day < 1 || s.Day > 31 {
			return Schedule{}, problem("day", "the day of the month is 1 to 31")
		}

		out.Day = s.Day
	case Hourly:
		good := false

		for _, n := range EveryHours {
			if s.Every == n {
				good = true
			}
		}

		if !good {
			return Schedule{}, problem("every", "every 1, 2, 3, 4, 6, 8 or 12 hours")
		}

		out.Every = s.Every
	default:
		return Schedule{}, problem("repeat", "a routine repeats daily, weekly, monthly or every few hours")
	}

	return out, nil
}

// on is the runs of one calendar day, in order, in loc.
func (s Schedule) on(y int, mo time.Month, d int, loc *time.Location) []time.Time {
	at, ok := clock(s.At)
	if !ok {
		return nil
	}

	// Next and Last count days past a month's end: the real date first.
	day := time.Date(y, mo, d, 12, 0, 0, 0, loc)
	y, mo, d = day.Date()

	switch s.Repeat {
	case Daily:
	case Weekly:
		want := false

		for _, w := range s.Days {
			if int(day.Weekday()) == w {
				want = true
			}
		}

		if !want {
			return nil
		}
	case Monthly:
		last := time.Date(y, mo+1, 0, 12, 0, 0, 0, loc).Day()
		target := s.Day

		if target > last {
			target = last
		}

		if d != target {
			return nil
		}
	case Hourly:
		if s.Every <= 0 {
			return nil
		}

		var out []time.Time

		for m := at; m < 24*60; m += s.Every * 60 {
			out = append(out, time.Date(y, mo, d, m/60, m%60, 0, 0, loc))
		}

		return out
	default:
		return nil
	}

	return []time.Time{time.Date(y, mo, d, at/60, at%60, 0, 0, loc)}
}

// Next is the first run strictly after t, or zero when there is none
// within a year and a bit (a schedule that could not be meant).
func (s Schedule) Next(t time.Time) time.Time {
	y, mo, d := t.Date()

	for i := 0; i < lookAround; i++ {
		for _, run := range s.on(y, mo, d+i, t.Location()) {
			if run.After(t) {
				return run
			}
		}
	}

	return time.Time{}
}

// Last is the latest run at or before t, or zero when there is none within
// a year and a bit.
func (s Schedule) Last(t time.Time) time.Time {
	y, mo, d := t.Date()

	for i := 0; i < lookAround; i++ {
		runs := s.on(y, mo, d-i, t.Location())

		for j := len(runs) - 1; j >= 0; j-- {
			if !runs[j].After(t) {
				return runs[j]
			}
		}
	}

	return time.Time{}
}
