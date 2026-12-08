package tasks

import (
	"encoding/json"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/protocol"
)

/*
 * Goal mode asks once, at its start, for what it will install (1.6.0, ADR
 * 0009).
 *
 * On a brain that acts freely (`everything`) a goal's project is not held to
 * its folders (ADR 0007), and goal mode installs what it needs from trusted
 * sources with checksums, asking nothing. On a brain that asks, the project
 * limits of ADR 0004 are in force, and an install cannot say where it will
 * write, so it is refused on a project: the goal stopped at its first
 * install, its step failed, and the work after it went without.
 *
 * So a goal on such a brain asks once, before any work, on one card: what
 * its plan will install that is not here yet. A yes lets exactly those
 * recipes past the project's limit for this goal and the specialists it
 * hands steps to (Brief.Installs); every other rule stays as it was: goal
 * mode's four questions (paying, sending, deleting outside the folder, the
 * whole system), the person's rules, protected files, a hire's own tools,
 * and the refusal of anything not on the card. A no skips the step with
 * the person's words carried into every later step, and the goal goes on
 * without them.
 */

// GoalInstallsTool is the card's name. It is no tool a model may call: the
// card is written here and answered in Brain.decide (approvals.go).
const GoalInstallsTool = "allow_goal_installs"

// PlannedInstall is one recipe a goal will install, and the card's line
// for it in English and Bulgarian (what, how big, from where, its terms).
type PlannedInstall struct {
	ID     string
	Line   string
	LineBG string
}

// goalInstalls is what the card's arguments hold.
type goalInstalls struct {
	Recipes []string `json:"recipes"`

	// Seconds is the time the goal had left when it was parked on the
	// card: given again from the answer (startsAfterTheAnswer), so a goal
	// answered the next morning has not spent it waiting.
	Seconds int64 `json:"seconds,omitempty"`
}

/*
 * installsToAsk is what a new task asks for at its start: only in goal mode,
 * only on a brain that asks (everything allowed needs no question), only on
 * a project (nothing else is held to its folders), and only what is not
 * here yet.
 */
func (c *Conductor) installsToAsk(project string, steps []store.TaskStep) []PlannedInstall {
	if project == "" || c.PlannedInstalls == nil || c.Agent == nil ||
		c.Agent.GoalMode == nil || !c.Agent.GoalMode() || c.Agent.EverythingAllowed() {
		return nil
	}

	texts := make([]string, 0, len(steps))

	for _, s := range steps {
		texts = append(texts, s.Instruction+"\n"+s.DoneWhen)
	}

	return c.PlannedInstalls(texts)
}

// installsStep is the step the card waits on, first in the plan.
func installsStep(installs []PlannedInstall) store.TaskStep {
	var names []string

	for _, i := range installs {
		names = append(names, i.ID)
	}

	return store.TaskStep{
		Instruction: "Allow what this goal will install: " + strings.Join(names, ", "),
		DoneWhen:    "its person said yes or no",
		Kind:        "do",
		Assignee:    "assistant",
	}
}

// installsCard is the card's words, in English and Bulgarian.
func installsCard(goal string, installs []PlannedInstall) (string, string) {
	var en, bg strings.Builder

	en.WriteString(agent.AlwaysAsked("installing software"))
	en.WriteString("“" + goal + "”, worked on alone, will install what it needs before it starts:")

	bg.WriteString(agent.AlwaysAskedBG("installing software"))
	bg.WriteString("Целта „" + goal + "“, по която се работи самостоятелно, ще инсталира нужното, преди да започне:")

	for _, i := range installs {
		en.WriteString("\n• " + i.Line)
		bg.WriteString("\n• " + orElse(i.LineBG, i.Line))
	}

	en.WriteString("\nYes allows these for this goal only. Anything else it tries to install is refused.")
	bg.WriteString("\n„Да“ ги позволява само за тази цел. Всичко друго, което се опита да инсталира, се отказва.")

	return en.String(), bg.String()
}

/*
 * askForInstalls puts the card up and parks the task on it before any work:
 * its first step waits on the card (Resolved carries on from there), and
 * no job is started until the answer.
 */
func (c *Conductor) askForInstalls(task *store.Task, installs []PlannedInstall) (*store.Task, bool, error) {
	if len(task.Steps) == 0 {
		return task, true, nil
	}

	var asked goalInstalls

	for _, i := range installs {
		asked.Recipes = append(asked.Recipes, i.ID)
	}

	if !task.Deadline.IsZero() {
		asked.Seconds = int64(task.Deadline.Sub(c.now()) / time.Second)
	}

	args, err := json.Marshal(asked)
	if err != nil {
		return nil, true, err
	}

	en, bg := installsCard(task.Name, installs)

	id, err := c.DB.RecordInvocationIn(task.ConversationID, GoalInstallsTool, string(args), en, bg, string(tools.Mutating))
	if err != nil {
		return nil, true, err
	}

	step := task.Steps[0]

	if err := c.DB.LinkInvocationToStep(id, task.ID, step.ID); err != nil {
		return nil, true, err
	}

	step.State = store.StepNeedsYou

	if err := c.DB.FinishStep(step); err != nil {
		return nil, true, err
	}

	task.Steps[0] = step

	c.happened(protocol.ApprovalRequired, task, &step, en, map[string]any{"invocation": id, "tool": GoalInstallsTool})

	// Said first, then parked, as park does.
	c.say(task, task.Name+" needs your decision before it can go on: "+en)

	if err := c.DB.SetTaskState(task.ID, store.TaskWaiting, ReasonDecision); err != nil {
		return nil, true, err
	}

	task.State, task.Because = store.TaskWaiting, ReasonDecision

	return task, true, nil
}

/*
 * InstallsAllowed is the recipes its person allowed at the start of this
 * task, or of the task it was handed on from (a specialist's step is a task
 * of its own): what a "yes" on the card holds. Nothing when nobody said yes.
 */
func (c *Conductor) InstallsAllowed(taskID int64) []string {
	var out []string

	// A chain of hand-overs is short; the bound only stops a loop.
	for hops := 0; taskID != 0 && hops < 16; hops++ {
		rows, err := c.DB.ArgumentsOfDone(taskID, GoalInstallsTool)
		if err != nil {
			c.Log.Warn("could not read what a goal was allowed to install", "task", taskID, "error", err)

			return out
		}

		for _, raw := range rows {
			var allowed goalInstalls

			if json.Unmarshal([]byte(raw), &allowed) == nil {
				out = append(out, allowed.Recipes...)
			}
		}

		task, err := c.DB.Task(taskID)
		if err != nil || task == nil {
			return out
		}

		taskID = task.ParentTaskID
	}

	return out
}

/*
 * startsAfterTheAnswer gives a goal parked on its installs card the time it
 * had when it was parked, from now: its allowance runs while it works, not
 * while it waits for its person.
 */
func (c *Conductor) startsAfterTheAnswer(task *store.Task, card store.Invocation) {
	var asked goalInstalls

	if json.Unmarshal([]byte(card.Arguments), &asked) != nil || asked.Seconds <= 0 {
		return
	}

	deadline := c.now().Add(time.Duration(asked.Seconds) * time.Second)

	if err := c.DB.SetTaskDeadline(task.ID, deadline); err != nil {
		c.Log.Warn("could not give a goal its time again after its question", "task", task.ID, "error", err)

		return
	}

	task.Deadline = deadline
}
