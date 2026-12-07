package tasks

import (
	"context"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Goal mode's one question at its start (ADR 0009): asked only in goal mode,
 * only on a brain that asks, only on a project, and only for what is not
 * here; parked before any work, its first step waiting on the card.
 */
func TestAGoalAsksForItsInstallsOnlyWhenItWouldBeRefusedThem(t *testing.T) {
	for _, c := range []struct {
		name               string
		goalMode, freely   bool
		project, something bool
		asks               bool
	}{
		{"goal mode on a brain that asks", true, false, true, true, true},
		{"everything allowed", true, true, true, true, false},
		{"goal mode off", false, false, true, true, false},
		{"no project", true, false, false, true, false},
		{"nothing to install", true, false, true, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			con, db, _ := newConductor(t, nil)

			goal, freely := c.goalMode, c.freely
			con.Agent.GoalMode = func() bool { return goal }
			con.Agent.Unbounded = func() bool { return freely }

			var seen []string

			con.PlannedInstalls = func(steps []string) []PlannedInstall {
				seen = steps

				if !c.something {
					return nil
				}

				return []PlannedInstall{{ID: "godot", Line: "Install Godot; 60MB; godotengine.org", LineBG: "Инсталиране на Godot; 60MB; godotengine.org"}}
			}

			how := Taking{Steps: []store.TaskStep{{Instruction: "Install godot"}, {Instruction: "build it"}}}
			if c.project {
				how.Project = t.TempDir()
			}

			made, ok, err := con.TakeWith(context.Background(), 0, "Make me a game", "", true, how)
			if err != nil || !ok || made == nil {
				t.Fatal(ok, err)
			}

			waiting, _ := db.PendingInvocations()

			if !c.asks {
				for _, w := range waiting {
					if w.Tool == GoalInstallsTool {
						t.Errorf("asked: %+v", w)
					}
				}

				return
			}

			if len(seen) != 2 || !strings.Contains(seen[0], "Install godot") {
				t.Errorf("the steps read for installs: %q", seen)
			}

			if made.State != store.TaskWaiting || len(waiting) != 1 || waiting[0].Tool != GoalInstallsTool {
				t.Fatalf("not parked on one card: %s %+v", made.State, waiting)
			}

			card := waiting[0]

			if !strings.HasPrefix(card.Summary, "Always asked (installing software): ") ||
				!strings.Contains(card.Summary, "• Install Godot; 60MB") ||
				!strings.Contains(card.SummaryBG, "• Инсталиране на Godot") {
				t.Errorf("the card: %q / %q", card.Summary, card.SummaryBG)
			}

			steps, _ := db.Steps(made.ID)
			if len(steps) != 3 || steps[0].State != store.StepNeedsYou || steps[1].State != store.StepWaiting {
				t.Errorf("steps: %+v", steps)
			}

			if made.JobID != 0 {
				t.Error("work started before the answer")
			}
		})
	}
}

/*
 * A yes is what the card held, for the goal and every task it handed a step
 * to; a no, or a card still waiting, allows nothing.
 */
func TestWhatAGoalWasAllowedToInstallReachesItsSpecialists(t *testing.T) {
	con, db, _ := newConductor(t, nil)

	goal, _ := db.NewTask(store.Task{Name: "game", State: store.TaskWorking})
	child, _ := db.NewTask(store.Task{Name: "a step of it", State: store.TaskWorking, ParentTaskID: goal})
	other, _ := db.NewTask(store.Task{Name: "another goal", State: store.TaskWorking})

	card := func(task int64, args, status string) {
		id, err := db.RecordInvocationIn(0, GoalInstallsTool, args, "s", "s", "mutating")
		if err != nil {
			t.Fatal(err)
		}

		db.LinkInvocationToStep(id, task, 0)

		if status != store.InvocationPending {
			db.DecideInvocation(id, store.InvocationApproved)
			db.CompleteInvocation(id, status, "")
		}
	}

	card(goal, `{"recipes":["godot","node"]}`, store.InvocationDone)
	card(goal, `{"recipes":["blender"]}`, store.InvocationDenied)
	card(other, `{"recipes":["pandoc"]}`, store.InvocationPending)

	// A card of the same name another program put up allows nothing.
	theirs, err := db.RecordInvocationAskedBy(0, GoalInstallsTool, `{"recipes":["blender"]}`, "s", "s", "mutating", "a program")
	if err != nil {
		t.Fatal(err)
	}

	db.LinkInvocationToStep(theirs, goal, 0)
	db.DecideInvocation(theirs, store.InvocationApproved)
	db.CompleteInvocation(theirs, store.InvocationDone, "")

	if got := strings.Join(con.InstallsAllowed(child), ","); got != "godot,node" {
		t.Errorf("the specialist was allowed %q", got)
	}

	if got := con.InstallsAllowed(other); len(got) != 0 {
		t.Errorf("a card still waiting allowed %v", got)
	}
}

/*
 * The time a goal has starts when its person answers the card, not when it
 * was put up: a goal started at night and answered in the morning had its
 * whole allowance spent waiting, and ended at once (review of this change).
 */
func TestAGoalAnsweredLateStillHasItsTime(t *testing.T) {
	con, db, _ := newConductor(t, nil)

	now := time.Date(2026, 12, 7, 22, 0, 0, 0, time.UTC)
	con.Now = func() time.Time { return now }
	con.Agent.GoalMode = func() bool { return true }
	con.Agent.Unbounded = func() bool { return false }
	con.PlannedInstalls = func([]string) []PlannedInstall { return []PlannedInstall{{ID: "godot", Line: "Install Godot"}} }

	made, _, err := con.TakeWith(context.Background(), 0, "Make me a game", "", true,
		Taking{Project: t.TempDir(), Steps: []store.TaskStep{{Instruction: "build it with godot"}}})
	if err != nil {
		t.Fatal(err)
	}

	given := made.Deadline.Sub(now)

	waiting, _ := db.PendingInvocations()
	if len(waiting) != 1 {
		t.Fatalf("waiting: %+v", waiting)
	}

	// Answered ten hours later.
	now = now.Add(10 * time.Hour)

	db.DecideInvocation(waiting[0].ID, store.InvocationApproved)
	db.CompleteInvocation(waiting[0].ID, store.InvocationDone, "allowed")

	card, _ := db.Invocation(waiting[0].ID)

	if err := con.Resolved(context.Background(), *card); err != nil {
		t.Fatal(err)
	}

	task, _ := db.Task(made.ID)

	if want := now.Add(given); !task.Deadline.Equal(want) {
		t.Errorf("deadline %s after a late answer, want %s (%s from the answer)", task.Deadline, want, given)
	}
}
