package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/routines"
)

func aRoutine(title string) routines.Routine {
	return routines.Routine{Kind: routines.Ask, Title: title, Instruction: "read the invoices",
		Schedule: routines.Schedule{Repeat: routines.Daily, At: "08:00"}, On: true}
}

func TestARoutineIsKeptAndReadBack(t *testing.T) {
	d := open(t)

	made, err := d.AddRoutine(aRoutine("Invoices"))
	if err != nil {
		t.Fatal(err)
	}

	got, err := d.Routine(made.ID)
	if err != nil || got.Title != "Invoices" || got.Instruction != "read the invoices" || !got.On ||
		got.Schedule.At != "08:00" || got.Kind != routines.Ask || got.Made.IsZero() {
		t.Fatalf("%+v %v", got, err)
	}

	if _, err := d.Routine(made.ID + 99); !errors.Is(err, ErrNoRoutine) {
		t.Fatalf("a missing routine: %v", err)
	}
}

func TestNoMoreThanTheMostRoutinesEvenAtOnce(t *testing.T) {
	d := open(t)

	var wg sync.WaitGroup

	for i := 0; i < routines.MostRoutines+8; i++ {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()

			if _, err := d.AddRoutine(aRoutine(fmt.Sprint("r", i))); err != nil && !errors.Is(err, ErrTooManyRoutines) {
				t.Error(err)
			}
		}(i)
	}

	wg.Wait()

	list, _ := d.Routines()
	if len(list) != routines.MostRoutines {
		t.Fatalf("%d routines kept", len(list))
	}
}

func TestARunIsClaimedOnceWhoeverAsks(t *testing.T) {
	d := open(t)
	r, _ := d.AddRoutine(aRoutine("Invoices"))
	due := time.Date(2026, 12, 7, 8, 0, 0, 0, time.Local)

	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		taken int
	)

	for i := 0; i < 12; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			_, ok, err := d.ClaimRoutineRun(r.ID, due, due, RoutineRunning, "", "", "")
			if err != nil {
				t.Error(err)
			}

			if ok {
				mu.Lock()
				taken++
				mu.Unlock()
			}
		}()
	}

	wg.Wait()

	if taken != 1 {
		t.Fatalf("the 08:00 run was taken %d times", taken)
	}

	got, _ := d.Routine(r.ID)
	if !got.Handled.Equal(due) {
		t.Fatalf("handled %v", got.Handled)
	}

	// An earlier run than the one handled is never taken.
	if _, ok, _ := d.ClaimRoutineRun(r.ID, due.Add(-24*time.Hour), due, RoutineRunning, "", "", ""); ok {
		t.Fatal("yesterday's run was taken after today's")
	}
}

func TestARoutineSwitchedOffOrRemovedIsNotClaimed(t *testing.T) {
	d := open(t)
	r, _ := d.AddRoutine(aRoutine("Invoices"))
	now := time.Now()

	if err := d.SetRoutineOn(r.ID, false, now); err != nil {
		t.Fatal(err)
	}

	if _, ok, _ := d.ClaimRoutineRun(r.ID, now, now, RoutineRunning, "", "", ""); ok {
		t.Fatal("a routine switched off ran")
	}

	// Switched on again, it counts from then: what it missed is not caught up.
	later := now.Add(time.Hour)
	if err := d.SetRoutineOn(r.ID, true, later); err != nil {
		t.Fatal(err)
	}

	if _, ok, _ := d.ClaimRoutineRun(r.ID, later.Add(-time.Minute), later, RoutineRunning, "", "", ""); ok {
		t.Fatal("a run from while it was off was caught up")
	}

	if err := d.DeleteRoutine(r.ID); err != nil {
		t.Fatal(err)
	}

	if _, ok, _ := d.ClaimRoutineRun(r.ID, later.Add(time.Hour), later, RoutineRunning, "", "", ""); ok {
		t.Fatal("a removed routine ran")
	}
}

func TestAChangedScheduleCountsFromTheChange(t *testing.T) {
	d := open(t)
	r, _ := d.AddRoutine(aRoutine("Invoices"))
	now := time.Now()

	same := r
	same.Title = "Invoices, weekly"

	if err := d.ChangeRoutine(same, now); err != nil {
		t.Fatal(err)
	}

	if got, _ := d.Routine(r.ID); !got.Handled.IsZero() || got.Title != "Invoices, weekly" {
		t.Fatalf("a new name moved the schedule: %+v", got)
	}

	moved := same
	moved.Schedule.At = "07:00"

	if err := d.ChangeRoutine(moved, now); err != nil {
		t.Fatal(err)
	}

	if got, _ := d.Routine(r.ID); !got.Handled.Equal(now.Truncate(0)) && got.Handled.Sub(now).Abs() > time.Millisecond {
		t.Fatalf("a new time did not count from the change: %v", got.Handled)
	}
}

func TestOnlyTheNewestRunsAreKept(t *testing.T) {
	d := open(t)
	r, _ := d.AddRoutine(aRoutine("Invoices"))
	first := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)

	for i := 0; i < routines.MostRunsKept+5; i++ {
		due := first.Add(time.Duration(i) * time.Hour)
		if _, ok, err := d.ClaimRoutineRun(r.ID, due, due, RoutineDone, "", "ok", "добре"); !ok || err != nil {
			t.Fatalf("run %d: %v %v", i, ok, err)
		}
	}

	runs, _ := d.RoutineRuns(1000)
	if len(runs) != routines.MostRunsKept {
		t.Fatalf("%d runs kept", len(runs))
	}

	if runs[0].Title != "Invoices" || runs[0].ResultBG != "добре" || runs[0].Ended.IsZero() {
		t.Fatalf("newest %+v", runs[0])
	}
}

func TestAnEndedRunIsNotWrittenOver(t *testing.T) {
	d := open(t)
	r, _ := d.AddRoutine(aRoutine("Invoices"))
	now := time.Now()

	id, _, _ := d.ClaimRoutineRun(r.ID, now, now, RoutineRunning, "", "", "")

	if err := d.SetRoutineRunState(id, RoutineDone, "12 messages", "12 писма", now); err != nil {
		t.Fatal(err)
	}

	if err := d.SetRoutineRunState(id, RoutineStopped, "closed", "затворено", now); err != nil {
		t.Fatal(err)
	}

	runs, _ := d.RoutineRuns(5)
	if runs[0].State != RoutineDone || runs[0].Result != "12 messages" {
		t.Fatalf("%+v", runs[0])
	}

	if left, _ := d.UnfinishedRoutineRuns(); len(left) != 0 {
		t.Fatalf("still unfinished: %+v", left)
	}
}

func TestARoutinesWordsAreSealedOnDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain.sqlite")

	d, err := OpenSealed(path, sealKey(t))
	if err != nil {
		t.Fatal(err)
	}

	r := aRoutine("Invoices " + marker)
	r.Instruction = "read " + marker

	made, err := d.AddRoutine(r)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	if _, _, err := d.ClaimRoutineRun(made.ID, now, now, RoutineDone, "", "found "+marker, "намерих "+marker); err != nil {
		t.Fatal(err)
	}

	runs, _ := d.RoutineRuns(1)
	if len(runs) != 1 || runs[0].Result != "found "+marker {
		t.Fatalf("read back %+v", runs)
	}

	d.Close()

	if found := plainIn(t, path); len(found) > 0 {
		t.Fatalf("the words are readable in %v", found)
	}
}

func TestARoutineSwitchedOnThroughAChangeCountsFromThen(t *testing.T) {
	d := open(t)
	r, _ := d.AddRoutine(aRoutine("Invoices"))
	now := time.Now()

	if err := d.SetRoutineOn(r.ID, false, now); err != nil {
		t.Fatal(err)
	}

	later := now.Add(3 * time.Hour)
	on := r
	on.On = true

	if err := d.ChangeRoutine(on, later); err != nil {
		t.Fatal(err)
	}

	if _, ok, _ := d.ClaimRoutineRun(r.ID, later.Add(-time.Hour), later, RoutineRunning, "", "", ""); ok {
		t.Fatal("a run from while it was off was caught up after it was switched on through a change")
	}
}
