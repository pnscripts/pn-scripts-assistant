package brain

import (
	"time"

	"pn-scripts-assistant/internal/brain/pro"
	"pn-scripts-assistant/internal/brain/quiethours"
	"pn-scripts-assistant/internal/brain/routines"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The Automatic tasks screen (interface 2.0 step 7; server/routines.go,
 * assets/js/routines.js): every routine with when it runs next, what it
 * does in plain words and its switch; the templates; and the latest runs,
 * a run that waits for its person with the cards it waits on.
 */

// RoutineRow is one routine as the screen shows it.
type RoutineRow struct {
	routines.Routine

	What   string `json:"what"`
	WhatBG string `json:"what_bg"`

	// Next is when it runs next (zero when it is off).
	Next *time.Time `json:"next,omitempty"`

	// Quiet: it is heavy work held for the quiet hours, so Next is when
	// they open rather than its own time.
	Quiet bool `json:"quiet,omitempty"`

	// Running: this one is running now.
	Running bool `json:"running,omitempty"`

	// Last is its latest run.
	Last *store.RoutineRun `json:"last,omitempty"`
}

// RoutineRunRow is one run, with the cards it waits on.
type RoutineRunRow struct {
	store.RoutineRun

	Waiting []ApprovalCard `json:"waiting"`
}

// RoutinesView is the whole screen.
type RoutinesView struct {
	Now       time.Time           `json:"now"`
	Routines  []RoutineRow        `json:"routines"`
	Runs      []RoutineRunRow     `json:"runs"`
	Templates []routines.Template `json:"templates"`
	Pro       bool                `json:"pro"` // whether the templates of Pro may be set up
	Most      int                 `json:"most"`
	Quiet     string              `json:"quiet,omitempty"`
	Problem   string              `json:"problem,omitempty"`
	Limits    map[string]int      `json:"limits"`
	Repeats   []routines.Repeat   `json:"repeats"`
	Every     []int               `json:"every"`
	Kinds     map[string]bool     `json:"heavy"`
}

// RoutinesScreen is the screen at now.
func (b *Brain) RoutinesScreen(now time.Time) RoutinesView {
	b.settleRoutineRuns()

	v := RoutinesView{Now: now, Routines: []RoutineRow{}, Runs: []RoutineRunRow{}, Templates: routines.AllTemplates(), Pro: b.ProHas(pro.Templates),
		Most: routines.MostRoutines, Quiet: b.QuietHours(),
		Limits:  map[string]int{"title": routines.MostTitle, "instruction": routines.MostInstruction},
		Repeats: []routines.Repeat{routines.Daily, routines.Weekly, routines.Monthly, routines.Hourly},
		Every:   routines.EveryHours, Kinds: map[string]bool{}}

	for _, k := range routines.Kinds() {
		v.Kinds[string(k)] = k.Heavy()
	}

	list, err := b.DB.Routines()
	if err != nil {
		v.Problem = err.Error()

		return v
	}

	runs, err := b.DB.RoutineRuns(routines.MostRunsKept * routines.MostRoutines)
	if err != nil {
		v.Problem = err.Error()
	}

	lastOf := map[int64]*store.RoutineRun{}

	for i := range runs {
		if _, seen := lastOf[runs[i].RoutineID]; !seen {
			lastOf[runs[i].RoutineID] = &runs[i]
		}
	}

	running := b.RoutineRunning()
	window, _ := quiethours.Parse(v.Quiet)

	for _, r := range list {
		row := RoutineRow{Routine: r, What: routines.WhatOf(r, "en"), WhatBG: routines.WhatOf(r, "bg"),
			Last: lastOf[r.ID], Running: running == r.ID}

		if r.On {
			next := r.Schedule.Next(now)

			if due, ok := routines.Due(r.Schedule, r.Made, r.Handled, now); ok {
				next = due
			}

			if r.Kind.Heavy() && window.Set() && !window.Contains(next) {
				next, row.Quiet = window.Opens(next), true

				if next.Before(now) {
					next = window.Opens(now)
				}
			}

			row.Next = &next
		}

		v.Routines = append(v.Routines, row)
	}

	var cards []ApprovalCard

	for i, run := range runs {
		if i >= routines.MostRunsShown {
			break
		}

		row := RoutineRunRow{RoutineRun: run, Waiting: []ApprovalCard{}}

		if run.State == store.RoutineWaiting && run.TaskID != 0 {
			if cards == nil {
				cards, _ = b.ApprovalCards()
			}

			mine, _ := b.DB.PendingInvocationsOfTask(run.TaskID)
			ids := map[int64]bool{}

			for _, inv := range mine {
				ids[inv.ID] = true
			}

			for _, c := range cards {
				if ids[c.ID] {
					row.Waiting = append(row.Waiting, c)
				}
			}
		}

		v.Runs = append(v.Runs, row)
	}

	return v
}
