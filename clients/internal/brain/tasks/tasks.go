/*
 * Package tasks turns a request into work that finishes.
 *
 * The agent loop answers a turn: ask the model, run what it asks for, feed the
 * result back, stop. That is the right shape for a question and the wrong one
 * for a job, because a job is several turns with judgement between them — what
 * to do next, whether the last thing worked, whether what was found changes
 * the plan. Eight rounds of one loop cannot hold that, and stretching it to
 * sixty would only mean the cap that stops a small model looping forever no
 * longer stops anything.
 *
 * So this sits above the loop rather than inside it. One turn per step, which
 * keeps every property the loop already has — the approval gate, the recovery
 * of a call written as prose, the refusal of what privacy forbids — and adds
 * only what a job needs: a plan, a record, a budget, and a check.
 */
package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"pn-scripts-assistant/internal/brain/orchestrator"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"pn-scripts-assistant/internal/brain/activity"
	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/autonomy"
	"pn-scripts-assistant/internal/brain/capability"
	"pn-scripts-assistant/internal/brain/jobs"
	"pn-scripts-assistant/internal/brain/lanes"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/org"
	"pn-scripts-assistant/internal/brain/risk"
	"pn-scripts-assistant/internal/brain/route"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/team"
	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/brain/wording"
	"pn-scripts-assistant/internal/protocol"
)

/*
 * Budget is every way a task is allowed to end without finishing.
 *
 * Five of them, and all five are persisted on the task's row rather than held
 * here. A budget in memory refills itself when the program restarts, and a
 * task that resumes with a full purse has no budget at all — which is the
 * failure that matters, because the whole point of a budget is the case where
 * something has gone wrong and nobody is watching.
 */
type Budget struct {
	MostSteps    int
	MostAttempts int
	MostReplans  int
	MostCalls    int
	HowLong      time.Duration
}

/*
 * TheOwnersOwn are the tools a task may never use, however wide its agent is.
 *
 * One entry, and it is worth the whole mechanism. decide_waiting carries out
 * the actions the approval gate is holding, and it is marked Safe for a good
 * reason: in a conversation it runs because its owner asked for it in the
 * sentence they just spoke, and making it need approval would mean an
 * approval needing an approval.
 *
 * A task breaks that reasoning in half. The sentence a step works from was
 * written by the planner rather than by anybody, so an agent reaching for
 * this would be approving — unattended — the very things its owner was asked
 * about. The generalist has no tool list at all, which is exactly why this
 * cannot be expressed as one.
 *
 * A task says what needs deciding and leaves it. Which is what it would have
 * had to do anyway, and is the whole shape of park and resume.
 */
var TheOwnersOwn = []string{"decide_waiting"}

// Sensible is what a task gets unless somebody says otherwise. Small, because
// the machine is one processor and the first version of anything like this
// should stop too early rather than too late.
func Sensible() Budget {
	return Budget{
		// Raised by ADR 0008: twelve steps and half an hour stopped real work
		// part way. Still bounded, so a task that loops ends.
		MostSteps:    40,
		MostAttempts: 2,
		MostReplans:  2,
		MostCalls:    200,
		HowLong:      4 * time.Hour,
	}
}

type Conductor struct {
	DB   *store.DB
	Log  *slog.Logger
	Jobs *jobs.Runner

	// Agent is the quiet loop. One turn of it is one step.
	Agent *agent.Loop

	/*
	 * NotByItself is why a step this program does itself (a project's
	 * engine step) is not run, or empty: the person's office wants such
	 * a call approved by somebody else (2.0.0), and a step in the middle
	 * of a project cannot wait for that. Nil, as for everybody in no
	 * office, refuses nothing.
	 */
	NotByItself func(tool tools.Tool, args json.RawMessage) string

	/*
	 * Provider is asked for afresh at every step and never held.
	 *
	 * The router is the one place privacy is enforced, and it is enforced by
	 * being asked. A conductor holding a provider it obtained twenty minutes
	 * ago is a task that carries on sending to a hosted model after somebody
	 * has switched to private — which is the disclosure the setting exists to
	 * prevent, arriving late.
	 */
	Provider func(name string) (llm.Provider, error)

	// Sizes is which model fills which role on this machine.
	Sizes func() llm.Sizes

	/*
	 * Models is every model this machine can use right now, for the router.
	 *
	 * Asked at every step, so a model pulled or removed while a task runs
	 * changes the next step's choice. Optional: without it, or when the
	 * router finds nothing that fits, the step is thought with the role
	 * model from Sizes exactly as before. Pins are the owner's own choice of
	 * model per agent, by name.
	 */
	Models func() []route.Candidate
	Pins   func() map[string]string
	// SpeedFloor is route.Policy.SpeedFloor for this machine; nil means 0.
	SpeedFloor func() int

	/*
	 * Goal mode (owner 2026-10-23). Provide downloads a model that fits when
	 * none here does, GoalFolder gives work that makes something a folder of
	 * its own, and Prepared is what goal mode put on the machine since a
	 * moment, for the report. All nil when goal mode is off.
	 */
	Provide    func(expert string, needs route.Needs) error
	GoalFolder func(id int64, name string) (string, error)
	Prepared   func(since time.Time) []string

	// PlannedInstalls is what a plan's steps will install that is not
	// here yet, for goal mode's one question at its start (goalinstalls.go).
	// Nil asks nothing.
	PlannedInstalls func(steps []string) []PlannedInstall

	// Used is told of each model a step is thought with, so what goal mode
	// downloaded counts as in use and is not removed as idle. Nil is nobody.
	Used func(model string)

	// failed counts recent failures per model, so the router moves a model
	// that keeps failing to the back of its order by itself.
	failedMu sync.Mutex
	failed   map[string]int

	/*
	 * Roster is who is available to do the work.
	 *
	 * A function rather than a list because it is read from files its owner
	 * can edit, and somebody who changes which model the developer uses should
	 * not have to restart the program to see it take effect.
	 */
	Roster func() []team.Agent

	/*
	 * What the organisation looks like, what the jobs are, and what tools
	 * exist — the three things an agent has to be resolved against before it
	 * can be given a step.
	 *
	 * All three optional. Without them an agent is what it was before there
	 * was an organisation: a name, a description and whatever tool list it
	 * was written with. That is not a degraded mode; it is the one every
	 * roster file written so far is in.
	 */
	Chart       func() []org.Unit
	Occupations team.Occupations
	Toolbox     team.Toolbox

	/*
	 * Prompt is the persona for a step, given the model that will answer it.
	 *
	 * The provider is a parameter because what may be told to a model depends
	 * on which one it is: what its owner wrote about themselves goes to the
	 * one on this machine in every mode, and to a paid service only if they
	 * have said so. A step doing somebody's work needs to know whose it is,
	 * and that is exactly the part that must not be sent by accident.
	 */
	Prompt func(provider string) string

	/*
	 * Say puts a line in the thread that asked, and reads it out if somebody
	 * is listening.
	 *
	 * The conversation is a parameter rather than a guess. A background job
	 * that finishes has to guess and picks the latest thread; a task recorded
	 * which one asked for it when it started, so a report can land under the
	 * question rather than under whatever was being said half an hour later.
	 */
	Say func(conversationID int64, line string)

	/*
	 * Happens is where everything that happens is said once, for whoever is
	 * listening — a window, a phone, later an execution node. Nil is allowed
	 * and says nothing, which is what the tests want.
	 *
	 * Beside Say rather than instead of it: Say is a sentence to its owner in
	 * a conversation, and this is a fact about the work, with a number on it
	 * so that a client which was away can ask for what it missed.
	 */
	Happens *activity.Bus

	Budget Budget

	/*
	 * Lanes is how many model calls may run at once, and who is waiting.
	 *
	 * Nil runs every call as it comes, which is what a test with a scripted
	 * model wants and what this program did before there were lanes.
	 */
	Lanes *lanes.Lanes

	/*
	 * Hire takes somebody on for a job, or finds who already does it, and
	 * Dissolve lets a finished job's temporary hires go. Nil for either means
	 * the organisation is exactly who is on it. See hire.go.
	 */
	// Unread is what is to be said of the documents a request names that
	// nobody has read: to its owner, over the start and the report, and to
	// the model at every step. Nil says nothing.
	Unread func(ctx context.Context, request string) (said, told string)

	Hire     func(team.Wish) (team.Hired, error)
	Dissolve func(task int64) ([]team.Agent, error)

	// Packages is the capability packages in use, for the know-how and limits
	// a project task's steps are told. See projects.go.
	Packages func() *capability.Set

	// Orchestrator decides who writes a project's code, and what takes over
	// when that fails; nil leaves every step to its member's model.
	Orchestrator *orchestrator.Orchestrator

	// records is the team's record, remembered for a minute. See memory.go.
	records records

	// Now exists so the deadline can be tested without waiting half an hour.
	Now func() time.Time
}

func orName(name, request string) string {
	if strings.TrimSpace(name) != "" {
		return name
	}

	return nameFor(request)
}

func (c *Conductor) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}

	return time.Now()
}

/*
 * happened says one thing that happened, and returns it numbered.
 *
 * Every event goes through here so that recording it can never be the reason
 * a piece of work fails: a bus that is nil, or a database that will not take
 * the row, costs the record and nothing else.
 */
func (c *Conductor) happened(kind protocol.Kind, task *store.Task, step *store.TaskStep, said string, data any) {
	if c.Happens == nil || task == nil {
		return
	}

	e := protocol.New(kind, said).About(task.ID, 0)
	if step != nil {
		e.Step = step.ID
	}

	if data != nil {
		e = e.With(data)
	}

	c.Happens.Say(e)
}

/*
 * inOwnWords is the assistant saying something itself, from the facts.
 *
 * What this program would have said is handed over as the fallback, so a
 * machine with no model — or one too slow to answer — says exactly what it
 * said before. See the wording package.
 */
func (c *Conductor) inOwnWords(providerName, brief string, facts any, plain string) string {
	if c.Provider == nil || wording.Quiet() {
		return plain
	}

	provider, err := c.Provider(providerName)
	if err != nil {
		return plain
	}

	model := ""
	if c.Sizes != nil {
		model = c.Sizes().Talk
	}

	return wording.Say(context.Background(), provider, model, wording.Want{
		Brief: brief, Facts: facts, Plain: plain, Most: 240,
	})
}

func (c *Conductor) say(task *store.Task, line string) {
	if c.Say != nil {
		c.Say(task.ConversationID, line)
	}
}

/*
 * Take turns a request into work and starts it.
 *
 * The second return says whether this was a job at all. False means the
 * request is an ordinary question and the caller should answer it exactly as
 * it always did — no task row is written, and the whole attempt has cost one
 * short model call. That asymmetry is deliberate: missing a job costs nothing,
 * because its owner can say "do that as a task", where taking a greeting for a
 * job produces a panel with "good morning" in it.
 *
 * forced is somebody having said so outright. It is the difference between a
 * guess and an instruction, and it is why a one-step plan can still be a task:
 * a guess that small should be dropped, and an instruction should not be
 * argued with.
 */
func (c *Conductor) Take(ctx context.Context, conversationID int64, request, provider string, forced bool) (*store.Task, bool, error) {
	return c.TakeWith(ctx, conversationID, request, provider, forced, Taking{})
}

/*
 * Taking is what a task can be started with beyond its words.
 *
 * All of it comes from something its owner already agreed to — a hire made
 * for this job, a project proposal with its folder and its plan — which is
 * why none of it is decided here.
 */
type Taking struct {
	// Lead does every step nobody better was named for: somebody hired for
	// exactly this job.
	Lead string

	// Project is the folder the work is confined to, and Packages what it
	// works under. See the workspace package.
	Project  string
	Packages []string

	// Steps is a plan already agreed, used as it stands rather than asking
	// the planner for a different one. Name and DoneWhen go with it.
	Steps    []store.TaskStep
	Name     string
	DoneWhen string

	// Evidence is what was done before the task — files laid out, the
	// owner's approval — kept before its first step runs, so that anything
	// the steps prove comes after it, as it happened.
	Evidence []store.Evidence

	// Resources is the task's own word on how its work may be done — the
	// orchestrator's override, as JSON.
	Resources string

	// Hired is who was hired for it and why, a line each, kept with the task
	// from the start so that nothing reads the task without its hire.
	Hired string

	// HowLong is the time its owner approved for it, in place of the usual.
	HowLong time.Duration
}

// TakeWith is Take, started with what its owner has already agreed to.
func (c *Conductor) TakeWith(ctx context.Context, conversationID int64, request, provider string, forced bool, how Taking) (*store.Task, bool, error) {
	var (
		plan Plan
		ok   bool
		err  error
	)

	if len(how.Steps) > 0 {
		plan, ok = Plan{Name: orName(how.Name, request), DoneWhen: how.DoneWhen, Steps: how.Steps}, true
	} else {
		plan, ok, err = c.plan(ctx, request, provider, forced)
	}

	if err != nil || !ok {
		return nil, false, err
	}

	if how.Lead != "" {
		roster := c.roster()

		for i := range plan.Steps {
			named := plan.Steps[i].Assignee

			if _, real := team.Find(roster, named); !real || named == "" || named == "assistant" {
				plan.Steps[i].Assignee = how.Lead
			}
		}
	}

	budget := c.budget()

	if how.HowLong > 0 {
		budget.HowLong = how.HowLong
	}

	work, err := c.DB.NewTaskThread(plan.Name)
	if err != nil {
		return nil, false, err
	}

	id, err := c.DB.NewTask(store.Task{
		Name:               plan.Name,
		Goal:               request,
		DoneWhen:           plan.DoneWhen,
		State:              store.TaskWorking,
		ConversationID:     conversationID,
		WorkConversationID: work,
		Provider:           provider,
		StepsLeft:          budget.MostSteps,
		CallsLeft:          budget.MostCalls,
		ReplansLeft:        budget.MostReplans,
		Deadline:           c.now().Add(budget.HowLong),
		Project:            how.Project,
		Packages:           strings.Join(how.Packages, ","),
		Resources:          how.Resources,
		Hired:              how.Hired,
	})
	if err != nil {
		return nil, false, err
	}

	project := how.Project

	// Work that makes something new gets a folder of its own to make it in.
	if how.Project == "" && c.GoalFolder != nil && makesSomething(request) {
		if dir, err := c.GoalFolder(id, plan.Name); err == nil {
			if err := c.DB.SetTaskProject(id, dir, ""); err != nil {
				c.Log.Warn("could not give the work its folder", "task", id, "error", err)
			} else {
				project = dir
			}
		} else if !errors.Is(err, autonomy.ErrOff) {
			c.Log.Warn("could not make the work's folder", "task", id, "error", err)
		}
	}

	// Before the first step runs, which may be the one that guesses.
	if c.Unread != nil {
		if said, told := c.Unread(ctx, request); said != "" {
			how.Evidence = append(slices.Clone(how.Evidence), store.Evidence{Kind: store.EvidenceUnread, Subject: told, Detail: said})
		}
	}

	for _, e := range how.Evidence {
		e.TaskID = id

		if err := c.DB.Record(e); err != nil {
			return nil, false, err
		}
	}

	/*
	 * Somebody real behind every role the plan names, then how serious each
	 * step is — in that order, because who does a step is part of how
	 * serious it is.
	 */
	// Goal mode on a brain that asks: what it will install is asked once,
	// before any work, as the first step (goalinstalls.go).
	installs := c.installsToAsk(project, plan.Steps)
	if len(installs) > 0 {
		plan.Steps = append([]store.TaskStep{installsStep(installs)}, plan.Steps...)
	}

	c.hireForPlan(&store.Task{ID: id}, plan.Steps)

	if err := c.DB.RaiseRisk(id, 0, string(c.weighPlan(plan.Steps))); err != nil {
		return nil, false, err
	}

	if err := c.DB.AddSteps(id, plan.Steps); err != nil {
		return nil, false, err
	}

	/*
	 * Silent, because the task writes its own account when it finishes.
	 *
	 * And on the Runner rather than the turn: a task takes minutes, and the
	 * whole point of it is that its owner can carry on talking while it runs.
	 */
	/*
	 * Read before the work starts, not after.
	 *
	 * What this returns is the plan as it was written down, which is what the
	 * caller is asking for: "here is what I am going to do". Reading it back
	 * afterwards raced the goroutine that had already begun — under load a
	 * step could fail, the task replan, and the caller be handed six steps for
	 * a three-step plan. It is also simply the wrong answer: by then it is no
	 * longer the plan, it is the progress.
	 */
	task, err := c.DB.TaskWithSteps(id)
	if err != nil {
		return nil, true, err
	}

	c.happened(protocol.TaskStarted, task, nil, plan.Name,
		map[string]any{"goal": request, "steps": len(plan.Steps), "project": how.Project})

	if len(installs) > 0 {
		return c.askForInstalls(task, installs)
	}

	job, err := c.Jobs.StartQueued(plan.Name, func(ctx context.Context) (string, error) {
		return "", c.work(ctx, id)
	})
	if err != nil {
		// The machine is already busy. The task stays written down, parked,
		// so it can be started from its own view rather than lost.
		c.DB.SetTaskState(id, store.TaskWaiting, plainly(err))

		task.State, task.Because = store.TaskWaiting, plainly(err)

		return task, true, nil
	}

	if err := c.DB.SetTaskJob(id, job.ID); err != nil {
		c.Log.Warn("could not record which job is running a task", "task", id, "error", err)
	}

	task.JobID = job.ID

	return task, true, nil
}

/*
 * TakeForGoal starts a piece of work towards a standing intention.
 *
 * The goal's own words are the job, because they are what somebody wrote when
 * they were thinking about it rather than about this particular Tuesday.
 * Whether it produced anything or not, the goal is marked as worked on: a goal
 * that stayed due because its last attempt found nothing to do would come
 * round again immediately and keep coming round.
 */
func (c *Conductor) TakeForGoal(ctx context.Context, goal store.Goal, conversationID int64, provider string) (*store.Task, bool, error) {
	request := strings.TrimSpace(goal.Name)

	if why := strings.TrimSpace(goal.Why); why != "" {
		request = strings.TrimSuffix(request, ".") + ". " + why
	}

	task, started, err := c.Take(ctx, conversationID, request, provider, true)

	if err := c.DB.GoalWorkedOn(goal.ID, c.now()); err != nil {
		c.Log.Warn("could not record that a goal was worked on", "goal", goal.ID, "error", err)
	}

	if err != nil || !started || task == nil {
		return task, started, err
	}

	if err := c.DB.SetTaskGoal(task.ID, goal.ID); err != nil {
		c.Log.Warn("could not tie a task to its goal", "task", task.ID, "error", err)
	}

	return task, started, nil
}

func (c *Conductor) budget() Budget {
	b := c.Budget

	if b.MostSteps <= 0 || b.MostCalls <= 0 || b.HowLong <= 0 {
		return Sensible()
	}

	return b
}

/*
 * Work runs a task to done, blocked, or out of budget.
 *
 * Called on the Runner's goroutine, and again on resume. Everything it needs
 * is read from the row at the top of each turn round the loop, so it does not
 * matter whether this is the first time or the third.
 */
func (c *Conductor) Work(ctx context.Context, taskID int64) error {
	for {
		if err := ctx.Err(); err != nil {
			// Stopped from the interface, or the program is closing. The row
			// keeps whatever it had; the startup sweep parks it.
			return nil
		}

		task, err := c.DB.Task(taskID)
		if err != nil {
			return err
		}

		if task == nil {
			return fmt.Errorf("task %d is gone", taskID)
		}

		switch task.State {
		case store.TaskStopped, store.TaskDone, store.TaskBlocked:
			return nil
		}

		if why := c.outOfBudget(task); why != "" {
			return c.finish(task, store.TaskBlocked, why)
		}

		step, err := c.DB.NextStep(taskID)
		if err != nil {
			return err
		}

		if step == nil {
			return c.finish(task, store.TaskDone, "")
		}

		/*
		 * The step allowance is for steps still to come, so it is asked only
		 * once there is one.
		 *
		 * Checked with the others, a plan that used exactly the steps it was
		 * allowed finished its last one, came back round, found the allowance
		 * at nought and was reported stuck — with nothing left to do. Time and
		 * thinking stay checked first: those can be overspent inside a step,
		 * and a task that did is stopped whatever is left.
		 */
		if task.StepsLeft <= 0 {
			return c.finish(task, store.TaskBlocked, ReasonMostSteps)
		}

		/*
		 * The step and any after it that the plan said stand alone, at once.
		 *
		 * Only as many as there are steps left to spend. One is the ordinary
		 * case and runs exactly as a step always did.
		 */
		group, err := c.together(taskID, step, task.StepsLeft)
		if err != nil {
			return err
		}

		var carryOn bool

		if len(group) == 1 {
			carryOn, err = c.runStep(ctx, task, step)
		} else {
			carryOn, err = c.runTogether(ctx, task, group)
		}

		if err != nil {
			return err
		}

		if !carryOn {
			return nil
		}
	}
}

/*
 * together is the next step and the waiting steps straight after it that were
 * planned to stand alone, up to what may be spent.
 */
func (c *Conductor) together(taskID int64, first *store.TaskStep, most int) ([]*store.TaskStep, error) {
	group := []*store.TaskStep{first}

	steps, err := c.DB.Steps(taskID)
	if err != nil {
		return nil, err
	}

	for i, s := range steps {
		if s.ID != first.ID {
			continue
		}

		for _, next := range steps[i+1:] {
			if !next.Together || next.State != store.StepWaiting || len(group) >= most {
				break
			}

			next := next
			group = append(group, &next)
		}

		break
	}

	return group, nil
}

/*
 * runTogether works on several steps at once.
 *
 * Prepared in order, thought about side by side — each model call taking its
 * turn in its lane, so on this machine they still go one at a time and on a
 * hosted service they genuinely overlap — and settled in order again, because
 * settling is where a task retries, hands on, escalates and replans, and two
 * steps doing that at once would be two steps changing one plan.
 *
 * Once one of them stops the task, the rest are only written down: what they
 * found is kept, a question they raised is linked so its answer still reaches
 * the task, and a step that neither finished nor asked goes back to waiting to
 * be done when the task picks up again.
 */
func (c *Conductor) runTogether(ctx context.Context, task *store.Task, group []*store.TaskStep) (bool, error) {
	turns := []*turn{}

	for _, step := range group {
		t, err := c.prepare(task, step)
		if t == nil {
			if err != nil {
				return false, err
			}

			break
		}

		turns = append(turns, t)
	}

	if len(turns) == 0 {
		return false, nil
	}

	var wg sync.WaitGroup

	for _, t := range turns {
		wg.Add(1)

		go func(t *turn) {
			defer wg.Done()

			// Nothing above a goroutine catches what breaks in it: the step
			// has failed, and the program goes on.
			defer func() {
				if r := recover(); r != nil {
					t.err = fmt.Errorf("this stopped unexpectedly: %v", r)
				}
			}()

			c.think(ctx, task, t)
		}(t)
	}

	wg.Wait()

	carryOn := true

	for _, t := range turns {
		fresh, err := c.DB.Task(task.ID)
		if err != nil {
			return false, err
		}

		if carryOn && fresh.State == store.TaskWorking {
			more, err := c.settle(ctx, fresh, t)
			if err != nil {
				return false, err
			}

			carryOn = more

			continue
		}

		if err := c.setDown(fresh, t); err != nil {
			return false, err
		}
	}

	return carryOn, nil
}

// setDown records a step that ran beside one that stopped the task. See
// runTogether.
func (c *Conductor) setDown(task *store.Task, t *turn) error {
	step := t.step

	if t.res.WaitingForApproval() {
		for _, p := range t.res.Pending {
			if err := c.DB.LinkInvocationToStep(p.ID, task.ID, step.ID); err != nil {
				return err
			}
		}

		step.State = store.StepNeedsYou
		step.Answer = t.res.Reply

		return c.DB.FinishStep(*step)
	}

	step.State = store.StepWaiting
	step.Answer = t.res.Reply

	return c.DB.FinishStep(*step)
}

/*
 * inLane is a provider whose calls queue in the right lane, named for the
 * person and the step, so the view can say who has the model and who is
 * waiting for it.
 */
func (c *Conductor) inLane(provider llm.Provider, member team.Agent, step *store.TaskStep) llm.Provider {
	if c.Lanes == nil {
		return provider
	}

	return lanes.Provider{Provider: provider, Lanes: c.Lanes, Seat: lanes.Seat{
		Who:   orTitle(member),
		Agent: member.Name,
		What:  trimTo(step.Instruction, 80),
		Key:   fmt.Sprintf("step:%d", step.ID),
	}}
}

// asking is a provider for the conductor's own calls — planning and checking
// — queued like everybody else's.
func (c *Conductor) asking(provider llm.Provider, agent, who, what string) llm.Provider {
	if c.Lanes == nil {
		return provider
	}

	return lanes.Provider{Provider: provider, Lanes: c.Lanes, Seat: lanes.Seat{
		Who: who, Agent: agent, What: trimTo(what, 80)}}
}

// outOfBudget says which allowance ran out, in the owner's terms rather than
// the program's.
func (c *Conductor) outOfBudget(task *store.Task) string {
	switch {
	case !task.Deadline.IsZero() && c.now().After(task.Deadline):
		return ReasonHalfHour
	case task.CallsLeft <= 0:
		return ReasonThinking
	}

	return ""
}

/*
 * runStep is one step, which is one turn of the agent loop.
 *
 * The false return means stop rather than fail: a step that reached something
 * needing a decision has parked, and the task carries on when that decision is
 * made rather than when this function is called again.
 */
func (c *Conductor) runStep(ctx context.Context, task *store.Task, step *store.TaskStep) (bool, error) {
	t, err := c.prepare(task, step)
	if t == nil {
		return false, err
	}

	c.think(ctx, task, t)

	return c.settle(ctx, task, t)
}

/*
 * A turn is one step being worked on, from who is doing it to what came back.
 *
 * Split in three so that several can think at once while everything that
 * decides what happens next still happens one step at a time. Preparing
 * touches the row and the budget; thinking is the long part, and is all a
 * model call; settling checks, retries, hands on, escalates, reviews and
 * replans — any of which can change the task, and none of which may race
 * another step doing the same.
 */
type turn struct {
	step     *store.TaskStep
	member   team.Agent
	fit      team.Fit
	provider llm.Provider
	brief    agent.Brief

	res agent.Result
	err error
}

// prepare decides who does a step, with what, through which service. Nil
// means it could not be started, and the task has already been told why.
func (c *Conductor) prepare(task *store.Task, step *store.TaskStep) (*turn, error) {
	if c.Agent == nil || c.Provider == nil {
		return nil, c.finish(task, store.TaskBlocked, ReasonNoBuild)
	}

	/*
	 * Who does this one.
	 *
	 * The planner's choice when it named somebody real, and worked out from
	 * the step when it did not — the same trust-but-validate shape as
	 * everything else the planner writes. A model inventing a job title costs
	 * nothing more than the step being done by the generalist.
	 */
	member := team.For(c.roster(), step.Assignee, step.Kind, step.Instruction)

	/*
	 * An agent may be pinned to a service, and it is still asked for by name.
	 *
	 * Several agents must still mean one choke point. Everything goes through
	 * the router, so a roster cannot become a way of reaching a provider that
	 * privacy forbids — the agent names who it wants and the router decides
	 * whether it may have them.
	 */
	// Which service, from the agent and the task together — and an agent that
	// must stay on this machine is held here whatever the task was started
	// with. A narrowing, like everything else about an agent.
	using := member.Through(task.Provider)

	choice := c.choose(step, member, using)

	/*
	 * A project's engine work is this program's own, and its writing is
	 * whoever the orchestrator chooses — neither needs this member's model,
	 * and a model that cannot be reached must not stop them.
	 */
	ours := (step.Action != "" && task.Project != "") || c.orchestrated(task, step)

	var (
		provider llm.Provider
		err      error
	)

	if ours {
		provider, _ = c.Provider(llm.Local)
	} else {
		provider, err = c.Provider(using)
	}

	/*
	 * A service that cannot be reached falls back to this machine, once.
	 *
	 * A key was removed, a company is having an outage, the network is down —
	 * none of those are reasons to end a job that is otherwise fine, and a
	 * task that blocks at step four of nine because somebody's API was down
	 * has thrown away four steps of real work.
	 *
	 * Privacy refusing is the exception, and it is not a failure at all: it is
	 * a decision somebody made, and carrying on regardless would be overruling
	 * them in the one part of this program where that is unacceptable. That
	 * ends the task, and the report says which provider and why.
	 *
	 * Otherwise, only ever towards this machine and never away from it. The
	 * local provider is the one privacy never forbids, so this can only narrow
	 * where the work goes.
	 */
	if err != nil && using != llm.Local && !llm.Forbidden(err) {
		here, hereErr := c.Provider(llm.Local)

		if hereErr == nil {
			c.Log.Info("a service could not be reached, so the step stayed here",
				"task", task.ID, "wanted", using, "why", plainly(err))

			provider, err, using = here, nil, llm.Local
			choice = c.choose(step, member, using)
		}
	}

	if err != nil {
		// Nothing can answer at all. Stopping at the next step is the point of
		// asking every time.
		return nil, c.finish(task, store.TaskBlocked, plainly(err))
	}

	through := ""

	switch {
	case ours && step.Action != "":
		through, choice.Model = "this program", step.Action
	case ours:
		through = "orchestrated"
	default:
		through = provider.Name()
	}

	if err := c.DB.StartStep(step.ID, member.Name, through, choice.Model); err != nil {
		return nil, err
	}

	if choice.Why != "" && choice.Why != member.Title {
		if err := c.DB.SetStepModelWhy(step.ID, choice.Why); err != nil {
			return nil, err
		}
	}

	c.happened(protocol.StepStarted, task, step, trimTo(step.Instruction, 120),
		map[string]any{"position": step.Position, "assignee": member.Name, "through": through, "model": choice.Model, "why": choice.Why})

	step.Assignee = member.Name

	/*
	 * And how serious it is, now that it is known who is doing it.
	 *
	 * The planner's name for the doer was a guess and this is who turned up.
	 * A lawyer taking a step planned for the generalist makes it more
	 * serious, never less — so it is raised on the row as well, and the task
	 * with it, before any tool can run.
	 */
	if now := risk.Max(risk.Parse(step.Risk), c.weigh(*step, member)); now != risk.Parse(step.Risk) {
		step.Risk = string(now)

		if err := c.DB.RaiseRisk(task.ID, step.ID, step.Risk); err != nil {
			return nil, err
		}
	}

	/*
	 * The row counted this attempt, so the struct has to as well.
	 *
	 * Left at what NextStep read, the comparison below is always one behind:
	 * an allowance of one attempt gave two, and of two gave three. The extra
	 * attempt is minutes of a processor, and the step that runs with an empty
	 * script fails for a different reason than the real one — which is what
	 * ends up in the report.
	 */
	step.Attempts++

	if _, err := c.DB.SpendAStep(task.ID); err != nil {
		return nil, err
	}

	/*
	 * Who this one actually is, once the organisation and the taxonomy have
	 * been consulted: its job's capabilities, its seat's, its own, and the
	 * tools all of that adds up to.
	 *
	 * Worked out here rather than once at the top, because the roster and the
	 * chart are both files somebody may edit while a task is running — and a
	 * task holding who somebody was twenty minutes ago is the same mistake as
	 * a task holding a provider from twenty minutes ago.
	 */
	fit := team.Settle(member, c.chart(), c.Occupations, c.Toolbox)

	/*
	 * What it may use: its own tools, cut down to what this task was handed
	 * with when it is somebody else's step — and, for a review, only the
	 * tools that look. A reviewer who could change what it is reviewing is
	 * not reviewing it.
	 */
	only, withTools := held(task, fit)

	if step.ReviewOf != 0 {
		only, withTools = c.lookingOnly(only, withTools)
	}

	if provider != nil {
		provider = c.inLane(provider, member, step)
	}

	t := &turn{
		step:     step,
		member:   member,
		fit:      fit,
		provider: provider,
		brief: agent.Brief{
			Choice: choice, WithTools: choice.Tools && withTools,
			Only:  only,
			Never: mergeLists(mergeLists(fit.Never, task.Never), TheOwnersOwn),
			As:    member.Name,
			Asked: step.Instruction,
			Risk:  risk.Parse(step.Risk),
		},
	}

	// Held to its project's folders and integrations, read afresh now.
	if err := c.confine(task, &t.brief); err != nil {
		return nil, c.finish(task, store.TaskBlocked, err.Error())
	}

	return t, nil
}

// think is the model call, which is the part worth running side by side.
func (c *Conductor) think(ctx context.Context, task *store.Task, t *turn) {
	switch {
	case t.step.Action != "" && task.Project != "":
		t.res, t.err = c.act(ctx, task, t)
	case c.orchestrated(task, t.step):
		t.res, t.err = c.carryOut(ctx, task, t, "")
	default:
		t.res, t.err = c.Agent.RunBrief(ctx, task.WorkConversationID, t.provider,
			c.brief(task, t.step, t.member), t.brief)
	}

	c.outcome(t.brief.Choice.Model, t.err)

	// What the calls can prove they did, kept whatever the step comes to.
	c.recordEvidence(task, t.step, t.res)

	// Whatever ran at high or critical without a question, kept on the row
	// whether or not the step goes on to succeed. It happened either way.
	t.step.Acted = withActed(t.step.Acted, actedUnasked(t.res))

	// Spent whether or not it worked. A call that failed still cost the time.
	if _, spendErr := c.DB.SpendOnTask(task.ID, atLeastOne(t.res.Rounds)); spendErr != nil {
		c.Log.Warn("could not record what a step cost", "task", task.ID, "error", spendErr)
	}
}

// settle is everything that follows from what came back.
func (c *Conductor) settle(ctx context.Context, task *store.Task, t *turn) (bool, error) {
	step, member, fit, res, err := t.step, t.member, t.fit, t.res, t.err

	// Stopped from the interface, or the program closing: what the step was
	// doing did not fail, it was ended, and the row is Stop's — or the
	// startup sweep's — to write. Settling it here recorded a stopped task
	// as blocked by "every way to write it failed".
	if ctx.Err() != nil {
		return false, nil
	}

	if err != nil {
		step.State = store.StepFailed
		step.Why = plainly(err)

		// What it had done by then is done, whatever became of the step.
		var unfinished *agent.Unfinished
		if errors.As(err, &unfinished) {
			step.Answer = unfinished.Account
		}

		if saveErr := c.DB.FinishStep(*step); saveErr != nil {
			return false, saveErr
		}

		return false, c.finish(task, store.TaskBlocked, plainly(err))
	}

	if res.WaitingForApproval() {
		return false, c.park(task, step, res)
	}

	if res.Asked {
		// It stopped and asked rather than guessing, which is a step doing the
		// right thing. The task waits for an answer like any other.
		step.State = store.StepNeedsYou
		step.Answer = res.Reply

		if err := c.DB.FinishStep(*step); err != nil {
			return false, err
		}

		c.progress(task, step)

		// Said before the row says waiting, for the same reason the report is:
		// anything polling would otherwise see a task stop with no sign of
		// what it was stopping for.
		c.say(task, task.Name+" has a question: "+res.Reply)

		if err := c.DB.SetTaskState(task.ID, store.TaskWaiting, ReasonAsked); err != nil {
			return false, err
		}

		return false, nil
	}

	checked := c.check(ctx, task, step, res)

	if checked.Calls > 0 {
		if _, err := c.DB.SpendOnTask(task.ID, checked.Calls); err != nil {
			c.Log.Warn("could not record what a check cost", "task", task.ID, "error", err)
		}
	}

	step.Answer = res.Reply
	step.Evidence = checked.Evidence
	step.CheckedBy = checked.CheckedBy
	step.Verdict = checked.Verdict
	step.Why = checked.Why

	c.happened(protocol.StepFinished, task, step, orElse(checked.Why, trimTo(res.Reply, 120)),
		map[string]any{"position": step.Position, "verdict": checked.Verdict, "checked_by": checked.CheckedBy})

	if checked.Verdict != store.Unmet {
		step.State = store.StepDone

		if err := c.DB.FinishStep(*step); err != nil {
			return false, err
		}

		// Remembered by whoever did it, when it was established rather than
		// only claimed — a memory of something that never happened is worse
		// than none.
		if step.Verdict == store.Verified && step.ReviewOf == 0 {
			c.remember(member.Name, store.Found, task, step, step.Instruction+": "+step.Answer)
		}

		// A review says what it found about the step it reviewed; anything
		// else serious enough is looked at by somebody else before the plan
		// moves on past it.
		if step.ReviewOf != 0 {
			return true, c.reviewed(step)
		}

		// A check that found something is followed by the fix, by itself.
		if err := c.afterCheck(task, step); err != nil {
			c.Log.Info("could not add the follow-up of a check", "error", err)
		}

		return true, c.review(task, step, member)
	}

	/*
	 * It needed a tool that is not its own: straight to an expert who has
	 * it, without asking anybody and without a second try that would be
	 * refused the same way (owner 2026-10-23, "Само своите").
	 */
	if need := res.OutsideTools(); len(need) > 0 {
		step.State = store.StepRunning

		if err := c.DB.FinishStep(*step); err != nil {
			return false, err
		}

		handed, err := c.handOn(task, step, member, fit,
			"it needs "+strings.Join(need, ", ")+", which is not one of its tools", need...)
		if err != nil || handed {
			return false, err
		}
	}

	/*
	 * It did not do what it was for, so it is tried again — once.
	 *
	 * The reason is kept on the row and handed back on the next attempt, so
	 * the second try is told what was wrong with the first rather than making
	 * the same one. A third attempt is not offered: a model that has failed
	 * the same step twice is not one attempt away, and each one is minutes.
	 */
	if step.Attempts < c.budget().MostAttempts {
		step.State = store.StepWaiting

		return true, c.DB.FinishStep(*step)
	}

	/*
	 * Before giving up on it: somebody better placed, then somebody above.
	 *
	 * In that order because a specialist is an answer and a manager is a
	 * question. What was done on the way — including anything that ran
	 * without asking — is written down first, so handing the step on does
	 * not lose the record of the attempt.
	 */
	step.State = store.StepRunning

	if err := c.DB.FinishStep(*step); err != nil {
		return false, err
	}

	handed, err := c.handOn(task, step, member, fit, checked.Why)
	if err != nil || handed {
		return false, err
	}

	step.State = store.StepFailed

	if err := c.DB.FinishStep(*step); err != nil {
		return false, err
	}

	escalated, err := c.escalate(task, step, member, checked.Why)
	if err != nil || escalated {
		return escalated, err
	}

	/*
	 * Once, and only once, the rest of the plan is reconsidered.
	 *
	 * A step failing twice usually means the plan was wrong rather than the
	 * model — it asked for something that is not there, or in an order that
	 * cannot work. Replanning is given what has actually been established,
	 * never what was merely claimed, so it does not build three more steps on
	 * something that never happened.
	 */
	if task.ReplansLeft > 0 {
		replanned, err := c.replan(ctx, task, step)
		if err != nil {
			return false, err
		}

		if replanned {
			return true, nil
		}
	}

	return false, c.finish(task, store.TaskBlocked, checked.Why)
}

/*
 * replan asks for the rest of the job again, knowing what went wrong.
 *
 * Only steps not yet done, and still inside the same allowance — a replan is
 * not a way to buy more budget. False means it could not produce one, and the
 * task stops rather than trying a third time.
 */
func (c *Conductor) replan(ctx context.Context, task *store.Task, failed *store.TaskStep) (bool, error) {
	if _, err := c.DB.SpendReplan(task.ID); err != nil {
		return false, err
	}

	var b strings.Builder

	b.WriteString(task.Goal)
	b.WriteString("\n\nA previous attempt got stuck. What is already established:\n")

	if established := c.established(task.ID); established != "" {
		b.WriteString(established)
	} else {
		b.WriteString("- nothing yet")
	}

	b.WriteString("\n\nThe step that could not be done, and why:\n- " +
		failed.Instruction + " — " + failed.Why +
		"\n\nPlan the rest of the job a different way. Do not plan that step " +
		"again as it stands.")

	plan, ok, err := c.plan(ctx, b.String(), task.Provider, true)
	if err != nil || !ok || len(plan.Steps) == 0 {
		return false, err
	}

	/*
	 * The old rest of the plan is put aside before the new one is written.
	 *
	 * Without this a replan was not a replan: the steps nobody had started yet
	 * stayed waiting, so the task worked through the plan that had just got
	 * stuck and only then reached the new one. "Plan the rest of the job a
	 * different way" and then doing it the old way first is the worst of both.
	 *
	 * Set aside rather than deleted, because what was going to be done and why
	 * it stopped being the plan is worth keeping, and because nothing else in
	 * this program deletes a record to change its mind.
	 */
	put, err := c.DB.SetAsideUnstartedSteps(task.ID, "the job was planned again after: "+failed.Why)
	if err != nil {
		return false, err
	}

	fresh, err := c.DB.Task(task.ID)
	if err != nil || fresh == nil {
		return false, err
	}

	c.hireForPlan(fresh, plan.Steps)

	serious := c.weighPlan(plan.Steps)

	if err := c.DB.AddSteps(task.ID, plan.Steps); err != nil {
		return false, err
	}

	if err := c.DB.RaiseRisk(task.ID, 0, string(serious)); err != nil {
		return false, err
	}

	c.Log.Info("replanned a task that got stuck",
		"task", task.ID, "steps", len(plan.Steps), "set aside", put)

	return true, nil
}

func atLeastOne(n int) int {
	if n < 1 {
		return 1
	}

	return n
}

/*
 * park stops a step on somebody's decision without failing it.
 *
 * awaitApproval ends the turn, which for a conversation is the whole story:
 * the person answers and asks again. A task has a quarter of an hour behind it
 * and nobody to ask, so the decision is linked to the step and the work
 * carries on from there when it is made.
 */
func (c *Conductor) park(task *store.Task, step *store.TaskStep, res agent.Result) error {
	for _, p := range res.Pending {
		if err := c.DB.LinkInvocationToStep(p.ID, task.ID, step.ID); err != nil {
			return err
		}
	}

	step.State = store.StepNeedsYou
	step.Answer = res.Reply

	for _, p := range res.Pending {
		c.happened(protocol.ApprovalRequired, task, step, p.Summary,
			map[string]any{"invocation": p.ID, "tool": p.Tool})
	}

	if err := c.DB.FinishStep(*step); err != nil {
		return err
	}

	var what []string
	for _, p := range res.Pending {
		what = append(what, p.Summary)
	}

	/*
	 * Said first, then parked.
	 *
	 * Every state a task stops in is written last, after whatever explains it
	 * has been delivered. The other order is a race with anything watching:
	 * the row says waiting, and the sentence saying what it is waiting for is
	 * not there yet.
	 */
	c.say(task, task.Name+" needs your decision before it can go on: "+strings.Join(what, "; "))

	return c.DB.SetTaskState(task.ID, store.TaskWaiting, ReasonDecision)
}

/*
 * choose picks the model for one step, which is the agent's own.
 *
 * Every model is good at something different, and on this machine the
 * differences are minutes rather than nuances: the coding model and the
 * fastest model are not close, and the one that writes best prose is neither.
 * A researcher reading six pages wants the quick one; a writer producing the
 * thing somebody will actually read wants the best one. Deciding it per agent
 * rather than per sentence is the whole of what the roster buys.
 *
 * The loop still holds that choice for the whole turn. A step is a turn, so
 * the rule that the model reading a tool's answer is the one that asked for it
 * survives exactly as it was.
 */
/*
 * choose is which model this step is thought with, on the service it is asked
 * through.
 *
 * The service is decided first and the model second, which is the way round it
 * has to be: the size roles resolve to what is installed on this machine, so
 * they are Ollama tags. Handing one of those to Anthropic was sending it a
 * model name that does not exist there — which nothing checked, and which
 * stayed invisible only because no agent had been pinned to a hosted service
 * yet.
 *
 * On a hosted service with nothing named, the model is left empty on purpose.
 * The provider then answers with its own default, which is the only model this
 * program can be certain that service has.
 */
func (c *Conductor) choose(step *store.TaskStep, member team.Agent, through string) llm.Choice {
	choice := llm.Choice{Why: member.Title, Tools: true}

	if routed, ok := c.routed(member, through); ok {
		return routed
	}

	if c.Sizes == nil {
		return choice
	}

	sizes := c.Sizes()
	choice.Model = member.ModelOn(through, sizes)

	if choice.Model == "" && !llm.Elsewhere(through) {
		// Nothing installed answers that role, so fall back to judging the
		// sentence, which is what happened before there was a roster.
		chosen := llm.ChooseModel(step.Instruction, sizes)
		choice.Model = chosen.Model
	}

	return choice
}

// roster is who is available, or the generalist alone when nothing said.
/*
 * shortlist is who is worth considering for a request, in the planner's terms.
 *
 * Asked of the whole organisation and answered in code. Nothing here calls a
 * model: the point is to reduce what a model is shown, and a shortlist that
 * needed a model call to produce would have spent the saving before making it.
 */
func (c *Conductor) shortlist(request string) []team.Agent {
	return team.Who(c.roster(), c.chart(), c.Occupations, c.Toolbox,
		team.Wanted{Doing: request, Record: c.record()})
}

// chart is the organisation as it stands, or none — which is what a brain
// that has never opened the organisation has, and works exactly as before.
func (c *Conductor) chart() []org.Unit {
	if c.Chart == nil {
		return nil
	}

	return c.Chart()
}

func (c *Conductor) roster() []team.Agent {
	if c.Roster == nil {
		return team.BuiltIn()
	}

	if found := c.Roster(); len(found) > 0 {
		return found
	}

	return team.BuiltIn()
}

/*
 * brief is what a step is told, and it is not the conversation.
 *
 * A step handed the whole thread is coupled to it and to whoever was speaking,
 * and the prompt grows with every step until reading it is the whole of the
 * wait. It is also the thing that would have to be either duplicated or leaked
 * to give a second agent its own context — so the brief is the shape that
 * makes a team of them an addition rather than a rewrite.
 */
func (c *Conductor) brief(task *store.Task, step *store.TaskStep, member team.Agent) []llm.Message {
	var out []llm.Message

	if c.Prompt != nil {
		if persona := c.Prompt(task.Provider); persona != "" {
			out = append(out, llm.Message{Role: llm.RoleSystem, Content: persona})
		}
	}

	var b strings.Builder

	b.WriteString("You are working through a job for its owner, one step at a time.\n\n")

	/*
	 * Which part of the work this is, and what that person is for.
	 *
	 * Said even when there is one agent, because it is what makes the tool
	 * list make sense: a model told it is the researcher and given five tools
	 * behaves like one, where a model given five tools and no explanation
	 * spends its first round asking for a sixth.
	 */
	if member.Title != "" {
		b.WriteString("You are the " + strings.ToLower(member.Title) + " on this job — " +
			member.For + ".\n")
	}

	if member.Brief != "" {
		b.WriteString(member.Brief + "\n")
	}

	// How this one works, which is manner rather than instructions. See
	// team.Manner.
	if member.Persona != "" {
		b.WriteString(strings.TrimSpace(member.Persona) + "\n")
	}

	if told := member.Manner.Told(); told != "" {
		b.WriteString(told + "\n")
	}

	// What the job is, from the taxonomy, and what this one remembers.
	fit := team.Settle(member, c.chart(), c.Occupations, nil)

	if knows := knowledgeFor(fit); knows != "" {
		b.WriteString(knows + "\n")
	}

	if remembered := c.recalled(member, step); remembered != "" {
		b.WriteString("\n" + remembered)
	}

	if project := c.aboutTheProject(task); project != "" {
		b.WriteString("\n" + project + "\n")
	}

	b.WriteString("\n")
	b.WriteString("The job: " + task.Goal + "\n")

	if task.DoneWhen != "" {
		b.WriteString("It is finished when: " + task.DoneWhen + "\n")
	}

	if established := c.established(task.ID); established != "" {
		b.WriteString("\nWhat has been established so far:\n" + established + "\n")
	}

	if _, told := c.NotRead(task.ID); told != "" {
		b.WriteString("\n" + told + "\n")
	}

	b.WriteString("\nDo only this step, and nothing beyond it:\n" + step.Instruction + "\n")

	/*
	 * And what went wrong last time, when there was a last time.
	 *
	 * Retrying without saying why is asking for the same answer. The reason
	 * comes off the row rather than being carried in memory, so it survives
	 * the program being closed between the two attempts.
	 */
	if step.Attempts > 1 && step.Why != "" {
		b.WriteString("\nA previous attempt at this step was rejected: " + step.Why +
			"\nDo it differently.\n")
	}

	if step.DoneWhen != "" {
		b.WriteString("\nThis step is done when: " + step.DoneWhen + "\n")
	}

	/*
	 * How it ends depends on what the step is for. A step that changes files
	 * is done by the tools and by nothing else: told to "say what you found"
	 * and stop, a 7B model said "First, I'll create a new scene for the
	 * ball." — and stopped, having written nothing, every time.
	 */
	if step.Changes && (step.Kind == store.StepDo || step.Kind == store.StepWrite) {
		b.WriteString("\nDo the work with the tools now: write each file whole with write_file, or change " +
			"exactly the part that needs it with edit_file. Saying what you are going to do does nothing — " +
			"only what the tools did counts. When the files are written, say in a sentence which ones.")
	} else {
		b.WriteString("\nUse a tool rather than guessing. When you have what the step " +
			"asked for, say what you found in a sentence or two and stop.")
	}

	out = append(out, llm.Message{Role: llm.RoleUser, Content: b.String()})

	return out
}

/*
 * established is what earlier steps actually found, and only that.
 *
 * Verified evidence, never a claim. Carrying "I have written the file" forward
 * as though it were established is how a plan builds three more steps on
 * something that never happened. A step that was refused is carried too, in
 * its own words, so the model works around it rather than proposing it again.
 */
func (c *Conductor) established(taskID int64) string {
	steps, err := c.DB.Steps(taskID)
	if err != nil {
		return ""
	}

	var lines []string

	for _, s := range steps {
		switch s.State {
		case store.StepDone:
			if s.Verdict == store.Verified && s.Answer != "" {
				lines = append(lines, "- "+trimTo(s.Answer, 300))
			}
		case store.StepSkipped:
			if s.Why != "" {
				lines = append(lines, "- "+s.Why)
			}
		}
	}

	return strings.Join(lines, "\n")
}

// NotRead is what is said of the documents a task names that were not read
// when it began (Unread): to its owner, and to the model that does a step.
func (c *Conductor) NotRead(taskID int64) (said, told string) {
	rows, err := c.DB.EvidenceFor(taskID)
	if err != nil {
		return "", ""
	}

	for _, e := range rows {
		if e.Kind == store.EvidenceUnread {
			return e.Detail, e.Subject
		}
	}

	return "", ""
}

/*
 * finish closes a task and writes the account it gives of itself.
 *
 * Verified and claimed are counted separately and said separately. On a
 * machine with one small model a great deal may be claimed and very little
 * verified, and its owner should be able to see that for themselves rather
 * than be told everything went well.
 */
func (c *Conductor) finish(task *store.Task, state, because string) error {
	steps, err := c.DB.Steps(task.ID)
	if err != nil {
		return err
	}

	// Read again for who was hired, which is written as it happens and so may
	// be newer than the task this was handed.
	if fresh, err := c.DB.Task(task.ID); err == nil && fresh != nil {
		task.Hired = fresh.Hired
	}

	// A project is finished on its evidence, not on its steps' word.
	state, because = c.judged(task, state, because)

	gone := c.letGo(task)

	report := c.report(task, steps, state, because)

	if proof := c.evidenceReport(task); proof != "" {
		report += "\n\n" + proof
	}

	if said, _ := c.NotRead(task.ID); said != "" {
		report = said + "\n\n" + report
	}

	c.rememberProject(task, state, because)

	if len(gone) > 0 {
		report += "\n\nLet go now that it is finished: " + strings.Join(gone, ", ") + "."
	}

	/*
	 * Said before the row says finished, not after.
	 *
	 * The other way round is a race with anything watching: the state flips to
	 * done, whoever is polling sees a finished task, and the sentence saying
	 * what it did is not in the conversation yet. It showed up first as a test
	 * that passed alone and failed in company, which is the same bug wearing a
	 * different hat.
	 */
	c.say(task, report)

	c.happened(endOf(state), task, nil, orElse(because, report), map[string]any{"state": state})

	if err := c.DB.FinishTask(task.ID, state, report, because); err != nil {
		return err
	}

	// A specialist's task finishing is its parent's step finishing.
	return c.childFinished(task, state)
}

/*
 * report is the account a task gives of itself.
 *
 * Assembled as sections and joined, rather than written straight into a
 * builder. The builder version produced "Stopped on X.\n\n\n2 steps not done."
 * whenever a task got nowhere and had no bullets to put between the two — and
 * it did that twice, because the second time it was written the same way.
 */
func (c *Conductor) report(task *store.Task, steps []store.TaskStep, state, because string) string {
	var sections []string

	/*
	 * How it ended, said by the assistant rather than formatted here.
	 *
	 * Only this line. What follows it is the account — which steps were
	 * verified, which were only claimed, what evidence there is — and that is
	 * not prose to be improved, it is the record. See the wording package.
	 */
	plain := task.Name + " ended: " + because + "."

	switch state {
	case store.TaskDone:
		plain = "Finished: " + task.Name + "."
	case store.TaskBlocked:
		plain = "Stopped on " + task.Name + ": " + because + "."
	}

	sections = append(sections, c.inOwnWords(task.Provider, "the one opening line of a report on a job that has ended",
		map[string]any{"the job": task.Name, "how it ended": state, "why": because}, plain))

	var (
		bullets, checks               []string
		verified, claimed, unfinished int
	)

	wrong := 0

	for _, s := range steps {
		switch {
		case s.State == store.StepDone && s.Verdict == store.Verified:
			verified++
		case s.State == store.StepDone && s.Verdict == store.Unmet:
			wrong++
		case s.State == store.StepDone:
			claimed++
		case s.State != store.StepSkipped:
			unfinished++
		}

		if checked := originalityLine(s); checked != "" {
			checks = append(checks, checked)

			continue
		}

		// One that ended in an error has as its answer only what it had done.
		if s.Answer != "" && (s.State == store.StepDone || s.State == store.StepFailed && s.Verdict == "") {
			bullets = append(bullets, "• "+trimTo(s.Answer, 400))
		}
	}

	if len(bullets) > 0 {
		sections = append(sections, strings.Join(bullets, "\n"))
	}

	/*
	 * The originality and meaning checks, on their own.
	 *
	 * Mixed into the answers above they read as more of the work; they are
	 * not, they are what the specialists found in it — and a reader looking
	 * for "is this our own?" should find it under one heading.
	 */
	if len(checks) > 0 {
		sections = append(sections, OriginalitySection+"\n"+strings.Join(checks, "\n"))
	}

	/*
	 * What the answer rests on, counted rather than asserted.
	 *
	 * Verified and claimed are said separately because on a machine with one
	 * small model a great deal may be claimed and very little verified, and
	 * its owner should be able to see that rather than be told it went well.
	 */
	var tail []string

	switch {
	case claimed == 0 && verified > 0:
		tail = append(tail, countOf(verified, "step")+" checked against what the tools returned.")
	case verified == 0 && claimed > 0:
		tail = append(tail, countOf(claimed, "step")+
			" taken on its own word; nothing was looked up to confirm it.")
	case claimed > 0:
		tail = append(tail, fmt.Sprintf("%s checked against what the tools returned, %d taken on its own word.",
			countOf(verified, "step"), claimed))
	}

	if wrong > 0 {
		tail = append(tail, countOf(wrong, "step")+" found wrong when it was reviewed.")
	}

	if unfinished > 0 {
		tail = append(tail, countOf(unfinished, "step")+" not done.")
	}

	if len(tail) > 0 {
		sections = append(sections, strings.Join(tail, " "))
	}

	/*
	 * And what it did that would have been asked about, had anything asked.
	 *
	 * Last, and always when there is any. Never stop is its owner's choice,
	 * and the account of a task run under it is where that choice is
	 * reviewed: which payments, which deletions, which messages went out
	 * without a question. Leaving them to be found in the step detail would
	 * be the setting working and nobody being able to tell what it did.
	 */
	var acted []string

	for _, s := range steps {
		for _, line := range strings.Split(s.Acted, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				acted = append(acted, "• "+line)
			}
		}
	}

	// What goal mode put on the machine for this job.
	if c.Prepared != nil {
		if lines := c.Prepared(task.CreatedAt); len(lines) > 0 {
			sections = append(sections, "Prepared for this job:\n"+strings.Join(lines, "\n"))
		}
	}

	if len(acted) > 0 {
		// Said truly: in goal mode it was the consent, not "never stop".
		why := "Done without asking, because it is set never to stop:\n"
		if c.Agent != nil && c.Agent.GoalMode != nil && c.Agent.GoalMode() {
			why = "Done without asking, as agreed for goals worked on alone:\n"
		}

		sections = append(sections, why+strings.Join(acted, "\n"))
	}

	// Everybody taken on for the job, whether or not they are still here.
	var hired []string

	for _, line := range strings.Split(task.Hired, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			hired = append(hired, "• "+line)
		}
	}

	if len(hired) > 0 {
		sections = append(sections, "Hired for this job:\n"+strings.Join(hired, "\n"))
	}

	return strings.Join(sections, "\n\n")
}

func countOf(n int, thing string) string {
	if n == 1 {
		return "One " + thing
	}

	return fmt.Sprintf("%d %ss", n, thing)
}

// Stop ends a task at the next thing it does, and says so on the row so that
// a task parked on a decision is stopped too.
func (c *Conductor) Stop(taskID int64) error {
	task, err := c.DB.Task(taskID)
	if err != nil || task == nil {
		return err
	}

	if task.JobID != 0 && c.Jobs != nil {
		c.Jobs.Stop(task.JobID)
	}

	// And whatever it handed on. Stopping a job and leaving its specialists
	// working on pieces of it would be stopping nothing.
	if children, err := c.DB.Children(taskID); err == nil {
		for _, child := range children {
			if live(child.State) {
				c.Stop(child.ID)
			}
		}
	}

	return c.DB.SetTaskState(taskID, store.TaskStopped, ReasonStopped)
}

// live is whether a task could still do anything.
func live(state string) bool {
	switch state {
	case store.TaskDone, store.TaskBlocked, store.TaskStopped:
		return false
	}

	return true
}

/*
 * lookingOnly narrows a turn to the tools that only look.
 *
 * From the registry rather than a list kept here, so a tool added later is
 * sorted by the risk it declares — the same declaration the gate trusts.
 */
func (c *Conductor) lookingOnly(only []string, withTools bool) ([]string, bool) {
	if !withTools || c.Agent == nil || c.Agent.Registry == nil {
		return nil, false
	}

	allowed := map[string]bool{}

	// A list somebody wrote from what they see offered may name a merged
	// tool: it means its parts.
	for _, name := range c.Agent.Registry.InParts(only) {
		allowed[name] = true
	}

	out := []string{}

	/*
	 * Callable, not All: the names tools run by. A merged tool is offered
	 * for any of its parts and has the risk of its riskiest one, so asking
	 * the merged tools would lose every part that only looks beside one
	 * that changes something (list_todos beside todo), and an expert's own
	 * list names parts. The turn is then offered the merged tool and may
	 * use exactly the parts named here.
	 */
	for _, t := range c.Agent.Registry.Callable() {
		if t.Risk() != tools.Safe || (len(only) > 0 && !allowed[t.Name()]) {
			continue
		}

		out = append(out, t.Name())
	}

	return out, len(out) > 0
}

// Live is everything still going on.
func (c *Conductor) Live() ([]store.Task, error) { return c.DB.LiveTasks() }

/*
 * work is Work as a job runs it: work that fails does not stay "working".
 *
 * The job underneath records an error or a panic as failed, but the task's
 * own row said working for ever after: the page showed it busy with nothing
 * behind it, the conversation that asked was never told, and it was taken up
 * again only at the next start. Now the task finishes blocked, with the reason,
 * the way any other stop is reported. A job somebody stopped (its context
 * cancelled) is left to Stop, which has already said so.
 */
func (c *Conductor) work(ctx context.Context, taskID int64) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("this stopped unexpectedly: %v", r)
		}

		if err == nil || ctx.Err() != nil {
			return
		}

		c.Log.Warn("a task stopped on an error", "task", taskID, "error", err)

		c.blockedBy(taskID, reasonError+plainly(err))
	}()

	return c.Work(ctx, taskID)
}

// blockedBy finishes a task that is still working as blocked, telling whoever
// asked; if the full finish itself fails, the row at least says why.
func (c *Conductor) blockedBy(taskID int64, why string) {
	task, err := c.DB.Task(taskID)
	if err != nil || task == nil || task.State != store.TaskWorking {
		return
	}

	finished := func() (ok bool) {
		defer func() {
			if recover() != nil {
				ok = false
			}
		}()

		return c.finish(task, store.TaskBlocked, why) == nil
	}()

	if !finished {
		if err := c.DB.SetTaskState(taskID, store.TaskBlocked, why); err != nil {
			c.Log.Warn("could not record why a task stopped", "task", taskID, "error", err)
		}
	}
}

// plainly turns an error into something worth reading when it is the only
// explanation somebody gets for work that stopped.
func plainly(err error) string {
	if err == nil {
		return ""
	}

	text := err.Error()

	switch {
	case strings.Contains(text, "connection refused"):
		return ReasonNotRunning
	case strings.Contains(text, "context deadline exceeded"), strings.Contains(text, "timeout"):
		return ReasonSlow
	}

	return text
}

// trimTo cuts by runes rather than bytes. Cyrillic is two bytes a letter, and
// cutting by bytes leaves half of one.
func trimTo(text string, most int) string {
	text = strings.TrimSpace(text)

	if utf8.RuneCountInString(text) <= most {
		return text
	}

	return string([]rune(text)[:most]) + "…"
}

/*
 * Resolved carries on with whatever was waiting on a decision.
 *
 * A conversation that hits the approval gate simply ends, and its owner asks
 * again. A task cannot do that: it has a quarter of an hour of work behind it
 * and nobody to ask. So the decision is linked to the step when the task
 * parks, and this is the way back.
 *
 * The result comes with it. Deciding used to run the approved tool and write
 * the output onto a row that no model ever read — so the thing somebody
 * approved happened, and the assistant never found out. For a conversation
 * that was merely disappointing; for a task it is the difference between
 * carrying on and repeating the step that was just done.
 */
func (c *Conductor) Resolved(ctx context.Context, invocation store.Invocation) error {
	step, err := c.DB.StepWaitingOn(invocation.ID)
	if err != nil || step == nil {
		// An ordinary approval from a conversation, with no task behind it.
		return err
	}

	task, err := c.DB.Task(step.TaskID)
	if err != nil || task == nil {
		return err
	}

	// Another decision in the same step is still outstanding. A step that
	// asked for two things must not carry on when one of them is answered.
	waiting, err := c.DB.TaskPendingCount(task.ID)
	if err != nil {
		return err
	}

	if waiting > 0 {
		return nil
	}

	switch task.State {
	case store.TaskStopped, store.TaskDone, store.TaskBlocked:
		// Decided after somebody stopped it. The action itself still happened
		// — that is the gate doing its job — but there is no work to resume.
		return nil
	}

	switch invocation.Status {
	case store.InvocationDenied:
		/*
		 * Refused, so the step is skipped and the refusal is carried forward.
		 *
		 * In its owner's words, into the brief every later step gets, so the
		 * model works around it rather than proposing the same thing again
		 * three steps later and being refused again.
		 */
		step.State = store.StepSkipped
		step.Verdict = store.Unmet
		step.Why = "you said no to: " + invocation.Summary

	case store.InvocationFailed:
		step.State = store.StepFailed
		step.Verdict = store.Unmet
		step.Why = "the action you approved did not work: " + trimTo(invocation.Result, 200)

	default:
		step.State = store.StepDone
		step.Verdict = store.Verified
		step.Evidence = strings.TrimSpace(invocation.Summary + "\n" + invocation.Result)
		step.Answer = firstSentence(invocation.Result, invocation.Summary)
		step.Why = ""

		// A command whose code says neither that it was done nor that it was
		// not: nobody has seen it done.
		if strings.HasPrefix(invocation.Result, "Exited with code ") {
			step.Verdict = store.Claimed
		}
	}

	if err := c.DB.FinishStep(*step); err != nil {
		return err
	}

	// Goal mode's question at its start: its time starts at the answer.
	if invocation.Tool == GoalInstallsTool {
		c.startsAfterTheAnswer(task, invocation)
	}

	if err := c.DB.SetTaskState(task.ID, store.TaskWorking, ""); err != nil {
		return err
	}

	/*
	 * And it picks up where it left off, on the Runner rather than here.
	 *
	 * This is called from the request that approved the action, and the rest
	 * of a task is minutes of work — nobody clicking Approve is asking to wait
	 * for it. The budget and the deadline are read from the row, so a task
	 * cannot buy itself more of either by having been parked.
	 */
	job, err := c.Jobs.StartQueued(task.Name, func(ctx context.Context) (string, error) {
		return "", c.work(ctx, task.ID)
	})
	if err != nil {
		return c.DB.SetTaskState(task.ID, store.TaskWaiting, plainly(err))
	}

	return c.DB.SetTaskJob(task.ID, job.ID)
}

/*
 * Resume restarts a task that was parked, from its own view.
 *
 * For the one left waiting when the program was closed, and for one that could
 * not start because the machine was already busy. It refuses a task that is
 * still waiting on a decision, because the decision is the thing in the way.
 */
func (c *Conductor) Resume(taskID int64) error {
	task, err := c.DB.Task(taskID)
	if err != nil {
		return err
	}

	if task == nil {
		return fmt.Errorf("there is no task with that number")
	}

	if task.State != store.TaskWaiting && task.State != store.TaskStopped {
		return fmt.Errorf("that task is not waiting to be picked up")
	}

	outstanding, err := c.DB.TaskPendingCount(taskID)
	if err != nil {
		return err
	}

	if outstanding > 0 {
		return fmt.Errorf("it is waiting for your decision on something first")
	}

	// Picked up while a specialist still has one of its steps would carry on
	// past that step as if it were done.
	if children, err := c.DB.Children(taskID); err == nil {
		for _, child := range children {
			if live(child.State) && child.State != store.TaskStopped {
				return fmt.Errorf("it is waiting on work it handed on: %s", child.Name)
			}
		}
	}

	if err := c.DB.SetTaskState(taskID, store.TaskWorking, ""); err != nil {
		return err
	}

	job, err := c.Jobs.StartQueued(task.Name, func(ctx context.Context) (string, error) {
		return "", c.work(ctx, taskID)
	})
	if err != nil {
		c.DB.SetTaskState(taskID, store.TaskWaiting, plainly(err))

		return err
	}

	return c.DB.SetTaskJob(taskID, job.ID)
}

// endOf is the kind of event a task's ending is.
func endOf(state string) protocol.Kind {
	switch state {
	case store.TaskDone:
		return protocol.TaskCompleted
	case store.TaskStopped:
		return protocol.TaskCancelled
	default:
		return protocol.TaskFailed
	}
}

/*
 * routed is the router's choice of model for one agent's step, when there is
 * one to make: on this machine, for an agent that does not name its own
 * model, with the models that are here now. The reason goes into Why, which
 * the step's start event and log carry, so "why this model" is answered where
 * the step is shown.
 */
func (c *Conductor) routed(member team.Agent, through string) (llm.Choice, bool) {
	if c.Models == nil || llm.Elsewhere(through) {
		return llm.Choice{}, false
	}

	for _, want := range member.Prefers {
		if strings.TrimSpace(want) != "" {
			return llm.Choice{}, false
		}
	}

	candidates := c.Models()
	if len(candidates) == 0 && c.Provide != nil && c.Provide(member.Name, member.RouteNeeds()) == nil {
		candidates = c.Models()
	}

	if len(candidates) == 0 {
		return llm.Choice{}, false
	}

	c.failedMu.Lock()
	for i := range candidates {
		candidates[i].Failures += c.failed[candidates[i].Name]
	}
	c.failedMu.Unlock()

	var pins map[string]string
	if c.Pins != nil {
		pins = c.Pins()
	}

	needs := member.RouteNeeds()

	floor := 0
	if c.SpeedFloor != nil {
		floor = c.SpeedFloor()
	}

	chosen, err := route.Pick(member.Name, needs, candidates, route.Policy{Pins: pins, SpeedFloor: floor})

	// Nothing here fits: goal mode downloads one that does, then chooses again.
	if err != nil && c.Provide != nil {
		if perr := c.Provide(member.Name, needs); perr == nil {
			chosen, err = route.Pick(member.Name, needs, c.Models(), route.Policy{Pins: pins, SpeedFloor: floor})
		} else if c.Log != nil && !errors.Is(perr, autonomy.ErrOff) {
			c.Log.Info("no model could be provided", "agent", member.Name, "why", perr)
		}
	}

	if err != nil {
		if c.Log != nil {
			c.Log.Info("the router found no model, so the role model is used", "agent", member.Name, "why", err)
		}

		return llm.Choice{}, false
	}

	if c.Log != nil {
		c.Log.Info("model chosen", "agent", member.Name, "model", chosen.Model, "why", chosen.Reason, "then", chosen.Fallbacks)
	}

	if c.Used != nil {
		c.Used(chosen.Model)
	}

	return llm.Choice{Model: chosen.Model, Why: chosen.Reason, Tools: true}, true
}

// outcome remembers whether a model's step worked: a failure counts against
// it, a success clears its count.
func (c *Conductor) outcome(model string, err error) {
	if model == "" {
		return
	}

	c.failedMu.Lock()
	defer c.failedMu.Unlock()

	if c.failed == nil {
		c.failed = map[string]int{}
	}

	if err != nil && !llm.Forbidden(err) {
		c.failed[model]++
	} else if err == nil {
		delete(c.failed, model)
	}
}

/*
 * progress is one line in the conversation the task came from each time a
 * step is done, so the chat that asked for the work is also where it can be
 * followed — "step 2 of 5 done", by whom and with which model. Only for the
 * task somebody asked for: a specialist's own sub-task reports through its
 * parent, and a one-step task is reported when it finishes.
 */
func (c *Conductor) progress(task *store.Task, step *store.TaskStep) {
	if task.ParentTaskID != 0 {
		return
	}

	steps, err := c.DB.Steps(task.ID)
	if err != nil || len(steps) < 2 {
		return
	}

	done := 0

	for _, s := range steps {
		if s.State == store.StepDone {
			done++
		}
	}

	who := strings.Join(nonEmpty(step.Assignee, step.Model), " · ")
	if who != "" {
		who = " (" + who + ")"
	}

	c.say(task, fmt.Sprintf("%s: step %d of %d done%s: %s", task.Name, done, len(steps), who, trimTo(step.Instruction, 100)))
}

func nonEmpty(values ...string) []string {
	var out []string

	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}

	return out
}
