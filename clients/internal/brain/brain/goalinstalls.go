package brain

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tasks"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * Goal mode's one question at its start, on a brain that asks (ADR 0009):
 * which recipes a plan names that are not here yet, and the card's answer.
 * The question itself is the conductor's (tasks/goalinstalls.go).
 */

/*
 * plannedInstalls is every recipe this program can install that a plan's
 * steps name, by its id or its title as a whole word, and that is not here
 * yet: the card lists each with its size, source and terms, as a single
 * install's card would. Not one that needs the administrator's password: a
 * change to the whole system is one of goal mode's four questions, never
 * allowed ahead, so such an install stays refused on the project as before.
 */
func (b *Brain) plannedInstalls(steps []string) []tasks.PlannedInstall {
	said := strings.ToLower(strings.Join(steps, "\n"))
	install := tools.InstallRequirement{Provisioning: provisioningOf{b}}

	var out []tasks.PlannedInstall

	for _, r := range b.Recipes().All() {
		if !r.Installable() || r.NeedsRoot || r.Check("").Ready() {
			continue
		}

		if !namesWord(said, r.ID) && !namesWord(said, r.Title) {
			continue
		}

		args, _ := json.Marshal(map[string]string{"recipe": r.ID})

		out = append(out, tasks.PlannedInstall{
			ID:     r.ID,
			Line:   install.SummarizeIn(args, "en"),
			LineBG: install.SummarizeIn(args, "bg"),
		})
	}

	return out
}

// namesWord is whether text (in lower case) holds name as a word of its own.
func namesWord(text, name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return false
	}

	return regexp.MustCompile(`(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(name) + `($|[^\p{L}\p{N}])`).MatchString(text)
}

// IsGoalInstalls is whether a card is goal mode's question at its start.
func IsGoalInstalls(inv store.Invocation) bool { return inv.Tool == tasks.GoalInstallsTool }

/*
 * decideGoalInstalls answers that card. Nothing is installed here: a yes is
 * kept on the card (done, with what it allows), which the goal's turns read
 * as Brief.Installs, and each install still goes through goal mode's own
 * checks when its step comes. Either answer lets the goal carry on.
 */
func (b *Brain) decideGoalInstalls(inv store.Invocation, approve bool, on string) (store.Invocation, error) {
	/*
	 * Only the conductor's own card, waiting on the first step of its goal:
	 * a card of this name from anywhere else (another program's, or one no
	 * goal waits on) allows nothing, whatever the answer.
	 */
	step, err := b.DB.StepWaitingOn(inv.ID)
	if approve && (err != nil || step == nil || inv.AskedBy != "") {
		inv.Status, inv.Result = store.InvocationFailed, "not a question of a goal, so nothing is allowed"

		if err := b.DB.CompleteInvocation(inv.ID, inv.Status, inv.Result); err != nil {
			return inv, err
		}

		return inv, errors.New(inv.Result)
	}

	if approve {
		var allowed struct {
			Recipes []string `json:"recipes"`
		}

		_ = json.Unmarshal([]byte(inv.Arguments), &allowed)

		inv.Status = store.InvocationDone
		inv.Result = "Allowed to install for this goal only: " + strings.Join(allowed.Recipes, ", ") + "."

		if err := b.DB.CompleteInvocation(inv.ID, inv.Status, inv.Result); err != nil {
			return inv, err
		}

		b.recordInvocation(inv, agent.DeedDone, "", true, on, "")
	} else {
		inv.Status = store.InvocationDenied

		b.recordDenied(inv, on)
	}

	return inv, nil
}

// installsAllowedFor is what the goal a waiting card belongs to was allowed
// to install at its start, in goal mode only.
func (b *Brain) installsAllowedFor(invocationID int64) []string {
	if b.Tasks == nil || !b.Settings().GoalMode {
		return nil
	}

	step, err := b.DB.StepWaitingOn(invocationID)
	if err != nil || step == nil {
		return nil
	}

	return b.Tasks.InstallsAllowed(step.TaskID)
}
