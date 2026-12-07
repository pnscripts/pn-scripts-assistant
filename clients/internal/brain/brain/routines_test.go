package brain

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/routines"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

// routineBrain is a quiet brain whose routines run a stand-in that counts.
func routineBrain(t *testing.T, now time.Time) (*Brain, *atomic.Int32) {
	t.Helper()

	b := quietBrain(t)

	var ran atomic.Int32

	b.routines.now = func() time.Time { return now }

	// The computer has been on for a month, whatever machine the test runs
	// on: a runner switched on a minute ago, with the real reading, made
	// every run that was due earlier today "the computer was off".
	b.routines.boot = func() time.Time { return now.Add(-30 * 24 * time.Hour) }
	b.routines.started = now.Add(-time.Minute)
	b.routines.work = func(context.Context, routines.Routine, int64) routineOutcome {
		ran.Add(1)

		return routineOutcome{State: store.RoutineDone, Result: "done", ResultBG: "готово"}
	}

	return b, &ran
}

func addRoutine(t *testing.T, b *Brain, kind routines.Kind, s routines.Schedule, made time.Time) routines.Routine {
	t.Helper()

	r := routines.Routine{Kind: kind, Title: "t", Instruction: "do it", Schedule: s, On: true, Made: made}

	r, err := routines.Check(r)
	if err != nil {
		t.Fatal(err)
	}

	r.Made = made

	got, err := b.DB.AddRoutine(r)
	if err != nil {
		t.Fatal(err)
	}

	return got
}

func TestAfterTheComputerWasOffOneRunCatchesUpAndSaysWhy(t *testing.T) {
	now := time.Now()
	b, ran := routineBrain(t, now)

	// Every hour from midnight, made two days ago and handled then: dozens
	// of runs were missed.
	addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Hourly, Every: 1, At: "00:00"}, now.Add(-48*time.Hour))

	list, _ := b.DB.Routines()
	if _, _, err := b.DB.ClaimRoutineRun(list[0].ID, now.Add(-47*time.Hour), now.Add(-47*time.Hour), store.RoutineDone, "", "", ""); err != nil {
		t.Fatal(err)
	}

	// The program started a minute ago, so the latest missed run is late.
	b.routines.started = now.Add(-time.Minute)
	b.runDueRoutines(context.Background())
	b.runDueRoutines(context.Background())

	if ran.Load() != 1 {
		t.Fatalf("%d runs for the missed hours, want one", ran.Load())
	}

	runs, _ := b.DB.RoutineRuns(5)
	if len(runs) != 2 || runs[0].State != store.RoutineDone || !runs[0].Due.Equal(list[0].Schedule.Last(now)) {
		t.Fatalf("runs %+v", runs)
	}

	if late := runs[0].Late; now.Sub(runs[0].Due) > routines.Grace && late != routines.LateOff && late != routines.LateClosed {
		t.Fatalf("a run after a start says it was late because %q", late)
	}
}

func TestARunIsNeverTakenTwiceAtOnce(t *testing.T) {
	now := time.Now()
	b, ran := routineBrain(t, now)

	addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Hourly, Every: 1, At: "00:00"}, now.Add(-48*time.Hour))

	var wg sync.WaitGroup

	for i := 0; i < 8; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()
			b.runDueRoutines(context.Background())
		}()
	}

	wg.Wait()

	if ran.Load() != 1 {
		t.Fatalf("one run due, %d started", ran.Load())
	}
}

func TestARunWaitsForTheQuestionBeingAnswered(t *testing.T) {
	now := time.Now()
	b, ran := routineBrain(t, now)

	addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Hourly, Every: 1, At: "00:00"}, now.Add(-48*time.Hour))

	progress.StartedATurn()

	done := make(chan struct{})

	go func() {
		b.runDueRoutines(context.Background())
		close(done)
	}()

	time.Sleep(300 * time.Millisecond)

	if ran.Load() != 0 {
		progress.FinishedATurn()
		t.Fatal("a run started while a question was being answered")
	}

	progress.FinishedATurn()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the run did not start after the answer")
	}

	if ran.Load() != 1 {
		t.Fatalf("%d runs after the answer", ran.Load())
	}
}

func TestHeavyWorkWaitsForTheQuietHours(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 30, 0, 0, time.Local)
	b, ran := routineBrain(t, now)
	b.routines.started = now.Add(-24 * time.Hour)

	addRoutine(t, b, routines.Learn, routines.Schedule{Repeat: routines.Daily, At: "15:00"}, now.Add(-24*time.Hour))
	addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Daily, At: "15:00"}, now.Add(-24*time.Hour))

	if _, err := b.ChangeConfig(func(c *config.Config) { c.QuietHours = "22:00-07:00" }); err != nil {
		t.Fatal(err)
	}

	b.runDueRoutines(context.Background())

	if ran.Load() != 1 {
		t.Fatalf("%d runs: the light one runs, the heavy one waits", ran.Load())
	}

	// The engine wakes when the window opens, not later.
	if wait, any := b.untilNextRoutine(time.Date(2026, 12, 7, 21, 55, 0, 0, time.Local)); !any || wait != 5*time.Minute {
		t.Fatalf("sleeps %v (%v)", wait, any)
	}

	// At 22:00 it runs, and says it waited for the quiet hours.
	at22 := time.Date(2026, 12, 7, 22, 0, 0, 0, time.Local)
	b.routines.now = func() time.Time { return at22 }
	b.runDueRoutines(context.Background())

	runs, _ := b.DB.RoutineRuns(5)
	if ran.Load() != 2 || runs[0].Late != routines.LateQuiet {
		t.Fatalf("%d runs, latest %+v", ran.Load(), runs[0])
	}
}

func TestNothingOnMeansNoTimerAtAll(t *testing.T) {
	now := time.Now()
	b, _ := routineBrain(t, now)

	if _, any := b.untilNextRoutine(now); any {
		t.Fatal("a timer with no automatic task")
	}

	r := addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Daily, At: "08:00"}, now)

	if wait, any := b.untilNextRoutine(now); !any || wait > RoutineLookAtMost || wait < time.Second {
		t.Fatalf("sleeps %v", wait)
	}

	if err := b.SetRoutineOn(r.ID, false); err != nil {
		t.Fatal(err)
	}

	if _, any := b.untilNextRoutine(now); any {
		t.Fatal("a timer for a routine switched off")
	}
}

func TestARunThatTakesTooLongIsStopped(t *testing.T) {
	now := time.Now()
	b, _ := routineBrain(t, now)
	b.routines.limit = 100 * time.Millisecond
	b.routines.work = func(ctx context.Context, _ routines.Routine, _ int64) routineOutcome {
		<-ctx.Done()

		return routineOutcome{State: store.RoutineFailed, Result: ctx.Err().Error()}
	}

	addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Hourly, Every: 1, At: "00:00"}, now.Add(-48*time.Hour))

	start := time.Now()
	b.runDueRoutines(context.Background())

	if time.Since(start) > 5*time.Second {
		t.Fatal("the run was not stopped at its limit")
	}

	runs, _ := b.DB.RoutineRuns(1)
	if runs[0].State != store.RoutineStopped || runs[0].ResultBG == "" {
		t.Fatalf("%+v", runs[0])
	}
}

func TestARunDoneAsATaskFollowsItsTask(t *testing.T) {
	now := time.Now()
	b, _ := routineBrain(t, now)

	taskID, err := b.DB.NewTask(store.Task{Name: "invoices", Goal: "read", State: store.TaskWorking})
	if err != nil {
		t.Fatal(err)
	}

	b.routines.work = func(context.Context, routines.Routine, int64) routineOutcome {
		return routineOutcome{State: store.RoutineRunning, TaskID: taskID}
	}

	addRoutine(t, b, routines.Ask, routines.Schedule{Repeat: routines.Hourly, Every: 1, At: "00:00"}, now.Add(-48*time.Hour))
	b.runDueRoutines(context.Background())

	runs, _ := b.DB.RoutineRuns(1)
	if runs[0].State != store.RoutineRunning || runs[0].TaskID != taskID {
		t.Fatalf("%+v", runs[0])
	}

	// While it runs or waits, the next run is not started beside it.
	b.routines.now = func() time.Time { return now.Add(time.Hour) }

	b.DB.SetTaskState(taskID, store.TaskWaiting, "a decision")
	b.runDueRoutines(context.Background())

	runs, _ = b.DB.RoutineRuns(2)
	if runs[0].State != store.RoutineSkipped || runs[1].State != store.RoutineWaiting {
		t.Fatalf("%+v", runs)
	}

	if err := b.DB.FinishTask(taskID, store.TaskDone, "2 reminders set", ""); err != nil {
		t.Fatal(err)
	}

	b.settleRoutineRuns()

	runs, _ = b.DB.RoutineRuns(2)
	if runs[1].State != store.RoutineDone || runs[1].Result != "2 reminders set" || runs[1].Ended.IsZero() {
		t.Fatalf("%+v", runs[1])
	}
}

func TestTheMailScreenSwitchAndTheRoutinesAgree(t *testing.T) {
	b := quietBrain(t)

	if err := b.SetMailMorning(true, "bg"); err != nil {
		t.Fatal(err)
	}

	list, _ := b.DB.Routines()
	if len(list) != 1 || list[0].Kind != routines.Mail || list[0].Title != "Сутрешен преглед на пощата" || !b.Settings().MailMorning {
		t.Fatalf("%+v %v", list, b.Settings().MailMorning)
	}

	if err := b.SetRoutineOn(list[0].ID, false); err != nil {
		t.Fatal(err)
	}

	if b.Settings().MailMorning {
		t.Fatal("the setting still says on")
	}

	if err := b.SetMailMorning(true, "en"); err != nil {
		t.Fatal(err)
	}

	if list, _ := b.DB.Routines(); len(list) != 1 || !list[0].On {
		t.Fatalf("switched on again: %+v", list)
	}
}

func TestTheMorningSummaryOfAnEarlierVersionBecomesARoutineOnce(t *testing.T) {
	b := quietBrain(t)

	if _, err := b.ChangeConfig(func(c *config.Config) { c.MailMorning = true }); err != nil {
		t.Fatal(err)
	}

	b.routinesAfterAStart()
	b.routinesAfterAStart()

	list, _ := b.DB.Routines()
	if len(list) != 1 || list[0].Kind != routines.Mail || list[0].Schedule.At != "08:00" {
		t.Fatalf("%+v", list)
	}
}

func TestABuiltInRunLeftByAClosedProgramEnds(t *testing.T) {
	now := time.Now()
	b, _ := routineBrain(t, now)

	r := addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Daily, At: "08:00"}, now.Add(-48*time.Hour))
	b.DB.ClaimRoutineRun(r.ID, now.Add(-time.Hour), now.Add(-time.Hour), store.RoutineRunning, "", "", "")

	b.routinesAfterAStart()

	runs, _ := b.DB.RoutineRuns(1)
	if runs[0].State != store.RoutineStopped || runs[0].ResultBG == "" {
		t.Fatalf("%+v", runs[0])
	}
}

func TestABuiltInRoutineThatCannotWorkSaysWhy(t *testing.T) {
	b := quietBrain(t)
	b.Desk = tools.MailDesk{Account: func() mail.Account { return mail.Account{} }, Local: tools.ReadMailbox{Home: t.TempDir()}}

	out := b.routineMail(context.Background())
	if out.State != store.RoutineFailed || out.ResultBG == "" {
		t.Fatalf("%+v", out)
	}

	out = b.routineBackup(context.Background())
	if out.State != store.RoutineFailed || out.ResultBG == "" {
		t.Fatalf("backup with no place: %+v", out)
	}

	if err := b.PauseDocuments(true); err != nil {
		t.Fatal(err)
	}

	out = b.routineLearn(context.Background())
	if out.State != store.RoutineFailed || out.ResultBG == "" {
		t.Fatalf("learning while the reading is paused: %+v", out)
	}
}

func TestTheDayShowsTheNextRunOfEachRoutineThatIsOn(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.Local)
	b, _ := routineBrain(t, now)

	addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Daily, At: "16:00"}, now.Add(-time.Hour))
	off := addRoutine(t, b, routines.Backup, routines.Schedule{Repeat: routines.Daily, At: "17:00"}, now.Add(-time.Hour))
	b.DB.SetRoutineOn(off.ID, false, now)

	v := b.Day(context.Background(), now, false)

	found := 0

	for _, item := range append(v.Today, v.Next...) {
		if item.Kind == DayAutomatic {
			found++

			if item.At.Hour() != 16 || !item.StartsItself {
				t.Fatalf("%+v", item)
			}
		}
	}

	if found != 1 {
		t.Fatalf("%d automatic items, want the one that is on", found)
	}
}

func TestALateRunWhileTheAssistantRanAndTheComputerWasAwakeSaysBusy(t *testing.T) {
	now := time.Now()
	b, _ := routineBrain(t, now)
	b.routines.started = now.Add(-2 * time.Hour)

	at := now.Add(-30 * time.Minute)
	if at.Day() != now.Day() {
		t.Skip("too close to midnight for a daily run half an hour ago")
	}

	addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Daily, At: at.Format("15:04")}, now.Add(-48*time.Hour))

	b.runDueRoutines(context.Background())

	runs, _ := b.DB.RoutineRuns(1)
	if len(runs) != 1 || runs[0].Late != routines.LateBusy {
		t.Fatalf("a run late while nothing slept says %+v", runs)
	}
}

func TestARoutineChangedDuringAnotherRunIsJudgedByItsNewSchedule(t *testing.T) {
	now := time.Now()
	b, ran := routineBrain(t, now)

	first := addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Hourly, Every: 1, At: "00:00"}, now.Add(-48*time.Hour))
	second := addRoutine(t, b, routines.Backup, routines.Schedule{Repeat: routines.Hourly, Every: 1, At: "00:00"}, now.Add(-48*time.Hour))

	clock := now
	b.routines.now = func() time.Time { return clock }
	b.routines.work = func(_ context.Context, r routines.Routine, _ int64) routineOutcome {
		ran.Add(1)

		if r.ID == first.ID {
			// While the first runs, its person moves the second to once a
			// day at a time that has not come yet; the first then runs on
			// past the second's old hour.
			moved := second
			moved.Schedule = routines.Schedule{Repeat: routines.Daily, At: now.Add(3 * time.Hour).Format("15:04")}

			if _, err := b.ChangeRoutine(moved); err != nil {
				t.Error(err)
			}

			clock = now.Add(90 * time.Minute)
		}

		return routineOutcome{State: store.RoutineDone}
	}

	b.runDueRoutines(context.Background())

	if ran.Load() != 1 {
		t.Fatalf("%d runs: the second ran on the schedule it had before the change", ran.Load())
	}
}

func TestARunWhoseTaskParkedItselfSaysWhy(t *testing.T) {
	now := time.Now()
	b, _ := routineBrain(t, now)

	taskID, _ := b.DB.NewTask(store.Task{Name: "invoices", Goal: "read", State: store.TaskWorking})
	b.routines.work = func(context.Context, routines.Routine, int64) routineOutcome {
		return routineOutcome{State: store.RoutineRunning, TaskID: taskID}
	}

	addRoutine(t, b, routines.Ask, routines.Schedule{Repeat: routines.Hourly, Every: 1, At: "00:00"}, now.Add(-48*time.Hour))
	b.runDueRoutines(context.Background())

	b.DB.SetTaskState(taskID, store.TaskWaiting, "the computer was too busy to start it")
	b.settleRoutineRuns()

	runs, _ := b.DB.RoutineRuns(1)
	if runs[0].State != store.RoutineWaiting || runs[0].Result != "the computer was too busy to start it" {
		t.Fatalf("%+v", runs[0])
	}
}

func TestASleepIsToldOnEverySystem(t *testing.T) {
	// Times with no monotonic reading, as on Windows where the program's
	// own clock counts on while the computer sleeps.
	now := time.Unix(1_800_000_000, 0)
	before := now.Add(-2 * time.Hour)

	if !sleptSince(before, now.Add(-2*time.Hour), 10*time.Minute, now) {
		t.Fatal("a ten-minute wait that lasted two hours was not a sleep")
	}

	if sleptSince(before, now.Add(-5*time.Minute), 10*time.Minute, now) {
		t.Fatal("a wait woken early was taken for a sleep")
	}

	if sleptSince(before, now.Add(-2*time.Hour), 0, now) {
		t.Fatal("a wait with no timer was taken for a sleep")
	}

	if sleptSince(time.Time{}, now.Add(-2*time.Hour), 10*time.Minute, now) {
		t.Fatal("the first look was taken for a sleep")
	}
}

func TestOnlyARunDueBeforeTheLookSaysTheComputerSlept(t *testing.T) {
	now := time.Date(2026, 12, 7, 9, 25, 0, 0, time.Local)
	b, _ := routineBrain(t, now)
	b.routines.started = now.Add(-24 * time.Hour)

	r := addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Daily, At: "09:05"}, now.Add(-48*time.Hour))

	// The computer woke at 09:00 and another run went on until 09:25.
	b.runIfDue(context.Background(), r, true, time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local))

	runs, _ := b.DB.RoutineRuns(1)
	if len(runs) != 1 || runs[0].Late != routines.LateBusy {
		t.Fatalf("due after the computer woke: %+v", runs)
	}
}

// The same run on a computer switched on after it was due says so: this is
// what a CI runner, switched on a minute before, answered in the test above
// from the day its fixed date came (07.12.2026), until the reading got a
// stand-in.
func TestARunDueBeforeTheComputerWasSwitchedOnSaysItWasOff(t *testing.T) {
	now := time.Date(2026, 12, 7, 9, 25, 0, 0, time.Local)
	b, _ := routineBrain(t, now)
	b.routines.started = now.Add(-10 * time.Minute)
	b.routines.boot = func() time.Time { return now.Add(-12 * time.Minute) }

	r := addRoutine(t, b, routines.Mail, routines.Schedule{Repeat: routines.Daily, At: "09:05"}, now.Add(-48*time.Hour))

	b.runIfDue(context.Background(), r, false, now)

	runs, _ := b.DB.RoutineRuns(1)
	if len(runs) != 1 || runs[0].Late != routines.LateOff {
		t.Fatalf("due before the computer was switched on: %+v", runs)
	}
}

func TestTheDayShowsHeavyWorkHeldForTheQuietHoursWhenTheyOpen(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.Local)
	b, _ := routineBrain(t, now)

	addRoutine(t, b, routines.Learn, routines.Schedule{Repeat: routines.Daily, At: "12:00"}, now.Add(-48*time.Hour))

	if _, err := b.ChangeConfig(func(c *config.Config) { c.QuietHours = "22:00-06:00" }); err != nil {
		t.Fatal(err)
	}

	v := b.Day(context.Background(), now, false)

	for _, item := range v.Today {
		if item.Kind == DayAutomatic && item.At.Hour() == 22 {
			return
		}
	}

	t.Fatalf("today 22:00 is not on the day: %+v", v.Today)
}
