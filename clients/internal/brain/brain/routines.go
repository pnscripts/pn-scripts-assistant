package brain

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/copies"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/pro"
	"pn-scripts-assistant/internal/brain/quiethours"
	"pn-scripts-assistant/internal/brain/routines"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tasks"
)

/*
 * Automatic tasks: the engine (interface 2.0 step 7; the rules are package
 * routines, the record store/routines.go, the screen server/routines.go and
 * assets/js/routines.js).
 *
 * One goroutine sleeps until the next routine is due and wakes when one is
 * made, changed or removed. With nothing switched on it waits on that wake
 * alone: no timer at all. With something on it looks at most every ten
 * minutes as well, because a timer counts the time the program runs, not
 * the time on the wall, and a computer that slept would otherwise wake to a
 * run hours late (RoutineLookAtMost). A look reads one table.
 *
 * A run is claimed in the database before it starts, with its routine and
 * its time together, so it is never taken twice; after the computer was off
 * the latest missed run is taken once, and says why it was late. Runs take
 * turns, one at a time. Before each run the engine gives way to a question
 * being answered (learning.GiveWay), and the run carries
 * learning.InBackground, so reading folders gives way during it too. Heavy
 * kinds (reading folders, work done by a model) wait for the quiet hours
 * when its person set them, like goals that start themselves.
 *
 * Nothing a routine does skips a question. Work in a person's own words is a
 * task (package tasks): every step goes through the same gate as anywhere
 * else, and one that changes something waits for its card, which the screen
 * shows as "waits for you" with Approve and See. The built-in kinds only
 * read, or write the assistant's own copies in places its person chose.
 */

// RoutineLookAtMost is the longest the engine sleeps while a routine is on.
const RoutineLookAtMost = 10 * time.Minute

// routineState is the engine's own.
type routineState struct {
	wakeOnce sync.Once
	wake     chan struct{}

	// started is when this program started: a run late for a time before
	// it says the assistant was not running.
	started time.Time

	// running is the routine running now, 0 for none.
	mu      sync.Mutex
	running int64

	// lastLook is when the engine last looked, by the real clock with its
	// monotonic reading, and waitBegan and planned the sleep it then began
	// and how long it meant it to be (0: no timer), so a late run can tell
	// a computer that slept from an assistant busy with other work (see
	// sleptSince). Under mu.
	lastLook  time.Time
	waitBegan time.Time
	planned   time.Duration

	// now, boot and work stand in for the clock, for when the computer was
	// switched on, and for the work in tests.
	now   func() time.Time
	boot  func() time.Time
	work  func(ctx context.Context, r routines.Routine, runID int64) routineOutcome
	limit time.Duration
}

// routineOutcome is how one run ended, in both languages.
type routineOutcome struct {
	State    string
	Result   string
	ResultBG string
	TaskID   int64
}

func (b *Brain) routineWake() chan struct{} {
	b.routines.wakeOnce.Do(func() { b.routines.wake = make(chan struct{}, 1) })

	return b.routines.wake
}

func (b *Brain) wakeRoutines() {
	select {
	case b.routineWake() <- struct{}{}:
	default:
	}
}

func (b *Brain) routineNow() time.Time {
	if b.routines.now != nil {
		return b.routines.now()
	}

	return time.Now()
}

// routineBoot is when this computer was switched on, as far as it says.
func (b *Brain) routineBoot() time.Time {
	if b.routines.boot != nil {
		return b.routines.boot()
	}

	return bootTime()
}

// keepRoutines is the engine's loop; started with the brain's other loops.
func (b *Brain) keepRoutines(ctx context.Context) {
	if b.routines.started.IsZero() {
		b.routines.started = time.Now()
	}

	b.routinesAfterAStart()

	// Not in the first minutes: the program is starting, and a run caught
	// up then would read mail or folders while everything else loads.
	select {
	case <-ctx.Done():
		return
	case <-time.After(SettleBeforeLooking):
	case <-b.routineWake():
	}

	for {
		b.runDueRoutines(ctx)

		var timer *time.Timer
		var fire <-chan time.Time

		planned := time.Duration(0)

		if wait, any := b.untilNextRoutine(b.routineNow()); any {
			timer = time.NewTimer(wait)
			fire = timer.C
			planned = wait
		}

		b.routines.mu.Lock()
		b.routines.waitBegan, b.routines.planned = time.Now(), planned
		b.routines.mu.Unlock()

		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}

			return
		case <-fire:
		case <-b.routineWake():
		}

		if timer != nil {
			timer.Stop()
		}
	}
}

/*
 * routinesAfterAStart puts right what the last time the program ran left:
 * a built-in run that was under way when it closed ended then; and the
 * morning mail summary switched on in the settings of an earlier version
 * becomes a routine (once: while one of that kind exists, none is added).
 */
func (b *Brain) routinesAfterAStart() {
	if b.DB == nil {
		return
	}

	if left, err := b.DB.UnfinishedRoutineRuns(); err == nil {
		for _, run := range left {
			if run.TaskID == 0 {
				b.DB.SetRoutineRunState(run.ID, store.RoutineStopped,
					"The assistant was closed while it ran.", "Асистентът беше затворен, докато задачата се изпълняваше.", time.Now())
			}
		}
	}

	// The day marker of the summary's loop before it became a routine.
	os.Remove(filepath.Join(b.Root, "mail-morning"))

	if !b.Settings().MailMorning {
		return
	}

	list, err := b.DB.Routines()
	if err != nil {
		return
	}

	for _, r := range list {
		if r.Kind == routines.Mail {
			return
		}
	}

	t, _ := routines.TemplateByID("mail-summary")

	if _, err := b.DB.AddRoutine(routines.FromTemplate(t, uiLanguageOf(b.Settings().Language))); err != nil {
		b.Log.Warn("the morning mail summary could not become an automatic task", "error", err)
	}
}

/*
 * untilNextRoutine is how long to sleep: until the next run of a routine
 * that is on, or until the quiet hours open for heavy work held for them,
 * never more than RoutineLookAtMost. any is false with nothing on.
 */
func (b *Brain) untilNextRoutine(now time.Time) (time.Duration, bool) {
	list, err := b.DB.Routines()
	if err != nil {
		return RoutineLookAtMost, true
	}

	wait, any := RoutineLookAtMost, false

	for _, r := range list {
		if !r.On {
			continue
		}

		any = true

		next := r.Schedule.Next(now)

		if _, due := routines.Due(r.Schedule, r.Made, r.Handled, now); due {
			// Due and not run: held for the quiet hours, looked at when
			// they open; otherwise looked at again in a minute (a run
			// that could not be written down).
			next = now.Add(time.Minute)

			if waits, opens := quiethours.Waits(b.QuietHours(), now); waits && r.Kind.Heavy() {
				next = opens
			}
		}

		if !next.IsZero() && next.Sub(now) < wait {
			wait = next.Sub(now)
		}
	}

	if wait < time.Second {
		wait = time.Second
	}

	return wait, any
}

// runDueRoutines runs every routine that is due, one after another.
func (b *Brain) runDueRoutines(ctx context.Context) {
	if b.DB == nil {
		return
	}

	b.settleRoutineRuns()

	b.routines.mu.Lock()
	look := time.Now()
	slept := sleptSince(b.routines.lastLook, b.routines.waitBegan, b.routines.planned, look)
	b.routines.lastLook = look
	b.routines.mu.Unlock()

	// A run due after the look began was late because of the runs before
	// it in this look, not because the computer slept.
	began := b.routineNow()

	list, err := b.DB.Routines()
	if err != nil {
		b.Log.Warn("the automatic tasks could not be read", "error", err)

		return
	}

	for _, r := range list {
		if ctx.Err() != nil {
			return
		}

		if r.On {
			b.runIfDue(ctx, r, slept, began)
		}
	}
}

/*
 * sleptSince is whether the computer slept between the look before and
 * this one, told two ways because the program's own clock differs:
 *
 *   - on Linux and macOS it stops while the computer sleeps, so the wall
 *     clock moved on further than it did;
 *   - on Windows it goes on counting, so a sleep shows as a wait that
 *     lasted longer by the wall clock than the one the engine planned
 *     (planned 0, no timer, tells nothing).
 *
 * No look before is not sleeping. A clock set forward by more than Grace
 * between two looks reads as sleeping too; rare, and said as such.
 */
func sleptSince(before, waitBegan time.Time, planned time.Duration, now time.Time) bool {
	if before.IsZero() {
		return false
	}

	if now.Round(0).Sub(before.Round(0))-now.Sub(before) > routines.Grace {
		return true
	}

	return planned > 0 && !waitBegan.IsZero() && now.Round(0).Sub(waitBegan.Round(0)) > planned+routines.Grace
}

func (b *Brain) runIfDue(ctx context.Context, r routines.Routine, slept bool, began time.Time) {
	now := b.routineNow()

	// Read again: it may have been changed, switched off or removed while
	// the run before it went on.
	fresh, err := b.DB.Routine(r.ID)
	if err != nil || !fresh.On {
		return
	}

	r = fresh

	due, ok := routines.Due(r.Schedule, r.Made, r.Handled, now)
	if !ok {
		return
	}

	quiet := b.QuietHours()

	if r.Kind.Heavy() {
		if waits, _ := quiethours.Waits(quiet, now); waits {
			return
		}
	}

	// The run before, still working or waiting for its person: this one is
	// not started beside it, and says so.
	if busy := b.routineStillBusy(r.ID); busy {
		b.DB.ClaimRoutineRun(r.ID, due, now, store.RoutineSkipped, "",
			"Not run: the run before is still working or waiting for you.",
			"Не е пусната: предишното изпълнение още работи или чака вас.")

		return
	}

	// A question being answered goes first.
	asked := learning.GiveWay(ctx)

	if ctx.Err() != nil {
		return
	}

	now = b.routineNow()

	// And again after the question: it may have changed meanwhile.
	fresh, err = b.DB.Routine(r.ID)
	if err != nil || !fresh.On {
		return
	}

	if due, ok = routines.Due(fresh.Schedule, fresh.Made, fresh.Handled, now); !ok {
		return
	}

	r = fresh

	late := routines.Late(due, now, b.routineBoot(), b.routines.started)

	// Running all along: asleep only when the computer was seen to sleep
	// and the run was due before this look began.
	if late == routines.LateAsleep && !(slept && due.Before(began)) {
		late = routines.LateBusy
	}

	switch {
	case late == "" || late == routines.LateOff || late == routines.LateClosed:
	case r.Kind.Heavy() && quiet != "" && !quiethours.OpenNow(quiet, due):
		late = routines.LateQuiet
	case asked && late == routines.LateBusy:
		late = routines.LateAsked
	}

	runID, claimed, err := b.DB.ClaimRoutineRun(r.ID, due, now, store.RoutineRunning, late, "", "")
	if err != nil {
		b.Log.Warn("an automatic task could not be started", "routine", r.ID, "error", err)

		return
	}

	if !claimed {
		return
	}

	b.routines.mu.Lock()
	b.routines.running = r.ID
	b.routines.mu.Unlock()

	defer func() {
		b.routines.mu.Lock()
		b.routines.running = 0
		b.routines.mu.Unlock()
	}()

	most := r.Kind.MostTime()
	if b.routines.limit > 0 {
		most = b.routines.limit
	}

	runCtx, cancel := context.WithTimeout(learning.InBackground(ctx), most)
	defer cancel()

	work := b.doRoutine
	if b.routines.work != nil {
		work = b.routines.work
	}

	out := work(runCtx, r, runID)

	if out.TaskID != 0 {
		b.DB.SetRoutineRunTask(runID, out.TaskID)
	}

	if ctx.Err() != nil && out.State != store.RoutineDone && out.TaskID == 0 {
		out = routineOutcome{State: store.RoutineStopped, Result: "The assistant was closed while it ran.",
			ResultBG: "Асистентът беше затворен, докато задачата се изпълняваше.", TaskID: out.TaskID}
	} else if errors.Is(runCtx.Err(), context.DeadlineExceeded) && out.State != store.RoutineDone && out.TaskID == 0 {
		out = routineOutcome{State: store.RoutineStopped,
			Result:   fmt.Sprintf("Stopped: it may take at most %d minutes.", int(most.Minutes())),
			ResultBG: fmt.Sprintf("Спряна: може да работи най-много %d минути.", int(most.Minutes()))}
	}

	if err := b.DB.SetRoutineRunState(runID, out.State, out.Result, out.ResultBG, time.Now()); err != nil {
		b.Log.Warn("how an automatic task ended could not be written", "routine", r.ID, "error", err)
	}
}

// routineStillBusy is whether the last run of a routine has not ended.
func (b *Brain) routineStillBusy(id int64) bool {
	left, err := b.DB.UnfinishedRoutineRuns()
	if err != nil {
		return false
	}

	for _, run := range left {
		if run.RoutineID == id {
			return true
		}
	}

	return false
}

/*
 * settleRoutineRuns writes down how the runs done as tasks stand: a task
 * that ended ends its run with the task's report; one waiting for a
 * decision marks its run as waiting for its person.
 */
func (b *Brain) settleRoutineRuns() {
	left, err := b.DB.UnfinishedRoutineRuns()
	if err != nil {
		return
	}

	for _, run := range left {
		if run.TaskID == 0 {
			continue
		}

		task, err := b.DB.Task(run.TaskID)
		if err != nil {
			continue
		}

		if task == nil {
			b.DB.SetRoutineRunState(run.ID, store.RoutineStopped, "Its work is no longer there.", "Работата ѝ вече я няма.", time.Now())

			continue
		}

		switch task.State {
		case store.TaskDone:
			b.DB.SetRoutineRunState(run.ID, store.RoutineDone, task.Report, task.Report, time.Now())
		case store.TaskBlocked:
			b.DB.SetRoutineRunState(run.ID, store.RoutineFailed, nonEmptyOr(task.Because, task.Report), nonEmptyOr(task.Because, task.Report), time.Now())
		case store.TaskStopped:
			b.DB.SetRoutineRunState(run.ID, store.RoutineStopped, nonEmptyOr(task.Because, "Stopped."), nonEmptyOr(task.Because, "Спряна."), time.Now())
		case store.TaskWaiting:
			// Parked for something other than a card (the computer was too
			// busy, its time ran out): its own reason, said on the run.
			why := ""
			if task.Because != tasks.ReasonDecision {
				why = task.Because
			}

			if run.State != store.RoutineWaiting || run.Result != why {
				b.DB.SetRoutineRunState(run.ID, store.RoutineWaiting, why, why, time.Now())
			}
		default:
			if run.State != store.RoutineRunning {
				b.DB.SetRoutineRunState(run.ID, store.RoutineRunning, "", "", time.Now())
			}
		}
	}
}

func nonEmptyOr(s, or string) string {
	if strings.TrimSpace(s) == "" {
		return or
	}

	return s
}

/* ---------- what each kind does ---------- */

func (b *Brain) doRoutine(ctx context.Context, r routines.Routine, _ int64) routineOutcome {
	switch r.Kind {
	case routines.Mail:
		return b.routineMail(ctx)
	case routines.Backup:
		return b.routineBackup(ctx)
	case routines.Learn:
		return b.routineLearn(ctx)
	case routines.Ask:
		return b.routineAsk(ctx, r)
	}

	return routineOutcome{State: store.RoutineFailed, Result: "This kind of task is not known here.", ResultBG: "Този вид задача не е позната тук."}
}

/*
 * routineMail is the morning mail summary (mailmorning.go's words): new
 * mail counted the way the Mail screen sorts it and the drafts waiting for
 * a yes. Said in the conversation too, as the summary always was.
 */
func (b *Brain) routineMail(ctx context.Context) routineOutcome {
	d, _, err := b.Desk.Digest(ctx, 24)
	if err != nil {
		return routineOutcome{State: store.RoutineFailed,
			Result:   "The mail could not be read: " + err.Error(),
			ResultBG: "Пощата не можа да се прочете. Проверете настройките на пощата в „Поща“."}
	}

	waiting := 0

	if b.DB != nil {
		if list, err := b.DB.Drafts(store.DraftWaiting, 100); err == nil {
			waiting = len(list)
		}
	}

	en := morningWords("en", len(d.Reply), len(d.Suspicious), len(d.People), len(d.Bulk), waiting, d.Total)
	bg := morningWords("bg", len(d.Reply), len(d.Suspicious), len(d.People), len(d.Bulk), waiting, d.Total)

	if uiLanguageOf(b.Settings().Language) == "bg" {
		b.sayWhenFinished(bg)
	} else {
		b.sayWhenFinished(en)
	}

	return routineOutcome{State: store.RoutineDone, Result: en, ResultBG: bg}
}

// routineBackup refreshes the copies of the memory in their places.
func (b *Brain) routineBackup(ctx context.Context) routineOutcome {
	list, err := copies.Places(b.Root)
	if err != nil || len(list) == 0 {
		return routineOutcome{State: store.RoutineFailed,
			Result:   "There is no place for copies yet: choose one under More sections, Copies.",
			ResultBG: "Още няма място за копията: изберете го в „Още раздели“, „Копия“."}
	}

	made := copies.WriteAll(ctx, b.DB, b.Root)

	fresh, away, failed := 0, 0, 0

	for _, c := range made {
		switch {
		case !c.Reachable:
			away++
		case c.Trouble != "":
			failed++
		default:
			fresh++
		}
	}

	state := store.RoutineDone
	if fresh == 0 {
		state = store.RoutineFailed
	}

	return routineOutcome{State: state,
		Result:   fmt.Sprintf("Copies refreshed: %d. Drives not plugged in: %d. Could not be written: %d.", fresh, away, failed),
		ResultBG: fmt.Sprintf("Обновени копия: %d. Невключени дискове: %d. Неуспешни: %d.", fresh, away, failed)}
}

// routineLearn reads the places it looks after until there is nothing new
// or its time is up, a bite at a time, giving way to questions.
func (b *Brain) routineLearn(ctx context.Context) routineOutcome {
	if b.Settings().PauseReading {
		return routineOutcome{State: store.RoutineFailed,
			Result:   "The reading of documents is paused on the Documents screen.",
			ResultBG: "Четенето на документи е на пауза в „Документи“."}
	}

	list, _ := places.Status(b.Root)
	if len(list) == 0 {
		return routineOutcome{State: store.RoutineFailed,
			Result:   "No folder is looked after yet: add one on the Documents screen.",
			ResultBG: "Още няма следени папки: добавете в „Документи“."}
	}

	before, _ := b.DB.CountPendingLessons()
	bites := 0

	for ctx.Err() == nil && b.readingRound(ctx) {
		bites++
	}

	after, _ := b.DB.CountPendingLessons()
	left := 0

	if list, err := places.Status(b.Root); err == nil {
		for _, p := range list {
			left += p.Waiting
		}
	}

	learned := after - before
	if learned < 0 {
		learned = 0
	}

	return routineOutcome{State: store.RoutineDone,
		Result:   fmt.Sprintf("Read %d parts. New things to check in Memory: %d. Still to read: %d.", bites, learned, left),
		ResultBG: fmt.Sprintf("Прочетени части: %d. Ново за преглед в „Памет“: %d. Остава за четене: %d.", bites, learned, left)}
}

/*
 * routineAsk gives work in its person's words to the tasks, as a goal that
 * starts itself is given: planned, then run in the background, every step
 * through the same gate. Its run follows the task (settleRoutineRuns).
 */
func (b *Brain) routineAsk(ctx context.Context, r routines.Routine) routineOutcome {
	if b.Tasks == nil {
		return routineOutcome{State: store.RoutineFailed, Result: "There is no model to do the work.", ResultBG: "Няма модел, който да свърши работата."}
	}

	task, started, err := b.Tasks.TakeWith(ctx, b.latestConversation(), r.Instruction, b.Settings().DefaultProvider, true,
		tasks.Taking{Name: r.Title, HowLong: r.Kind.MostTime()})
	if err != nil {
		return routineOutcome{State: store.RoutineFailed,
			Result:   "It could not be started: " + err.Error(),
			ResultBG: "Не можа да започне. Проверете модела в „Настройки“."}
	}

	if !started || task == nil {
		return routineOutcome{State: store.RoutineDone, Result: "There was nothing to do this time.", ResultBG: "Този път нямаше какво да се направи."}
	}

	return routineOutcome{State: store.RoutineRunning, TaskID: task.ID}
}

/* ---------- changes, from the window ---------- */

// RoutineRunning is the routine running now, 0 for none.
func (b *Brain) RoutineRunning() int64 {
	b.routines.mu.Lock()
	defer b.routines.mu.Unlock()

	return b.routines.running
}

// AddRoutine keeps a new routine (checked) and wakes the engine.
func (b *Brain) AddRoutine(r routines.Routine) (routines.Routine, error) {
	r, err := routines.Check(r)
	if err != nil {
		return routines.Routine{}, err
	}

	// A template of Pro is set up only while Pro is active. Decided here,
	// where every way of making a routine passes, not on the page.
	if t, found := routines.TemplateByID(r.Template); found && t.Pro && !b.ProHas(pro.Templates) {
		return routines.Routine{}, routines.ErrNeedsPro
	}

	r.Made = b.routineNow()

	made, err := b.DB.AddRoutine(r)
	if err != nil {
		return routines.Routine{}, err
	}

	b.routinesChanged()

	return made, nil
}

// ChangeRoutine writes a routine's name, words, schedule and switch.
func (b *Brain) ChangeRoutine(r routines.Routine) (routines.Routine, error) {
	had, err := b.DB.Routine(r.ID)
	if err != nil {
		return routines.Routine{}, err
	}

	r.Kind, r.Template, r.Made = had.Kind, had.Template, had.Made

	r, err = routines.Check(r)
	if err != nil {
		return routines.Routine{}, err
	}

	if err := b.DB.ChangeRoutine(r, b.routineNow()); err != nil {
		return routines.Routine{}, err
	}

	b.routinesChanged()

	return b.DB.Routine(r.ID)
}

// SetRoutineOn switches a routine on or off.
func (b *Brain) SetRoutineOn(id int64, on bool) error {
	if err := b.DB.SetRoutineOn(id, on, b.routineNow()); err != nil {
		return err
	}

	b.routinesChanged()

	return nil
}

// DeleteRoutine removes a routine and its runs.
func (b *Brain) DeleteRoutine(id int64) error {
	if err := b.DB.DeleteRoutine(id); err != nil {
		return err
	}

	b.routinesChanged()

	return nil
}

/*
 * routinesChanged wakes the engine and keeps the setting of the morning
 * mail summary (Mail screen, /api/settings) saying whether a mail routine
 * is on, so the two never disagree.
 */
func (b *Brain) routinesChanged() {
	b.wakeRoutines()

	if b.Settings().MailMorning == b.mailRoutineOn() {
		return
	}

	// Decided again under the settings' lock, so two changes at once leave
	// the setting as the routines are after the later one.
	if _, err := b.ChangeConfig(func(cfg *config.Config) { cfg.MailMorning = b.mailRoutineOn() }); err != nil {
		b.Log.Warn("the morning mail setting could not follow the automatic tasks", "error", err)
	}
}

// MailRoutinesAllOn is whether every mail routine there is is on (true
// with none): switching the summary on then changes nothing that was off.
func (b *Brain) MailRoutinesAllOn() bool {
	list, err := b.DB.Routines()
	if err != nil {
		return false
	}

	for _, r := range list {
		if r.Kind == routines.Mail && !r.On {
			return false
		}
	}

	return true
}

func (b *Brain) mailRoutineOn() bool {
	list, err := b.DB.Routines()
	if err != nil {
		return false
	}

	for _, r := range list {
		if r.Kind == routines.Mail && r.On {
			return true
		}
	}

	return false
}

/*
 * SetMailMorning is the Mail screen's switch for the morning summary: on
 * switches on the mail routines there are, or makes one from its template;
 * off switches every mail routine off. The setting follows.
 */
func (b *Brain) SetMailMorning(on bool, lang string) error {
	list, err := b.DB.Routines()
	if err != nil {
		return err
	}

	found := false

	for _, r := range list {
		if r.Kind != routines.Mail {
			continue
		}

		found = true

		if r.On != on {
			if err := b.DB.SetRoutineOn(r.ID, on, b.routineNow()); err != nil {
				return err
			}
		}
	}

	if on && !found {
		t, _ := routines.TemplateByID("mail-summary")

		if _, err := b.AddRoutine(routines.FromTemplate(t, lang)); err != nil {
			return err
		}

		return nil
	}

	b.routinesChanged()

	return nil
}

// ProHas is whether PN Scripts Assistant Pro unlocks f on this computer now.
func (b *Brain) ProHas(f pro.Feature) bool { return b.Pro.Has(f) }
