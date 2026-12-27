package brain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/notdone"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/rules"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/brain/workspace"
	"pn-scripts-assistant/internal/protocol"
)

// PendingApprovals lists actions waiting for a decision.
func (b *Brain) PendingApprovals() ([]store.Invocation, error) {
	list, err := b.DB.PendingInvocations()

	// With what the person's office asks of each, when they are in one.
	return b.WithOffice(list), err
}

// Decide records the owner's answer and, if allowed, carries the action out.
//
// The order here is deliberate and is the whole point of the gate. The decision
// is written first, and only a transition that actually moved the row from
// pending is acted on. An action already decided cannot be decided again, so a
// repeated or replayed request cannot turn a denial into an approval or run
// something twice.
func (b *Brain) Decide(ctx context.Context, id int64, approve bool) (store.Invocation, error) {
	return b.decide(ctx, id, approve, false)
}

type decidedOnKey struct{}

/*
 * OnADevice marks a decision carried in ctx as given on a paired device
 * (the server knows: the answer did not come from this computer). The same
 * checks run and the same rules hold, and every way a card is decided from
 * there ends in Decide with this ctx ("Always for <program>" too); the
 * record says where it was answered ("approved from the phone" on the
 * Memory screen), written with the row. Which cards a device may answer at
 * all is the server's (handleDecision, the guard's rights).
 */
func OnADevice(ctx context.Context) context.Context {
	return withDecidedOn(ctx, store.DecidedOnDevice)
}

func withDecidedOn(ctx context.Context, where string) context.Context {
	return context.WithValue(ctx, decidedOnKey{}, where)
}

// decidedOnOf is where the answer being carried out was given, or "".
func decidedOnOf(ctx context.Context) string {
	where, _ := ctx.Value(decidedOnKey{}).(string)

	return where
}

/*
 * decide is Decide, or, with itself, the yes a question held for the quiet
 * hours alone gives itself when they open (see AnswerHeldQuestions). That
 * yes moves the row only while it is still waiting and still marked, so its
 * user answering first always wins, and everything after it (the project's
 * folders, the rules, the record) is the same as for a yes pressed by hand.
 */
func (b *Brain) decide(ctx context.Context, id int64, approve, itself bool) (store.Invocation, error) {
	invocation, err := b.DB.Invocation(id)
	if err != nil {
		return store.Invocation{}, err
	}

	if invocation == nil {
		return store.Invocation{}, fmt.Errorf("there is no action with id %d", id)
	}

	/*
	 * A call the person's office wants approved by somebody else (2.0.0,
	 * office.go) is not carried out by a yes given here, however it was
	 * given: the card, decide_waiting out loud, the quiet hours by
	 * themselves, "everything allowed". The yes makes the request, the
	 * row stays waiting and says who it waits for, and the call runs
	 * when the office's answer is found (settleOffice comes back through
	 * here with it).
	 */
	if how := officeYesOf(ctx); how != nil {
		invocation.Office = how
	} else if approve {
		held, waits, err := b.holdForOffice(*invocation, itself)
		if waits {
			return held, err
		}
	}

	decision := store.InvocationDenied
	if approve {
		decision = store.InvocationApproved
	}

	var moved bool

	if itself && approve {
		moved, err = b.DB.AnswerItself(id)
		invocation.AnsweredItself = moved
	} else {
		moved, err = b.DB.DecideInvocation(id, decision)
	}

	if err != nil {
		return store.Invocation{}, err
	}

	if !moved {
		return *invocation, fmt.Errorf(
			"that action was already %s and cannot be decided again", invocation.Status)
	}

	// Doing now stops saying it waits for this, however it was decided.
	how := progress.Refused

	switch {
	case invocation.AnsweredItself:
		how = progress.ByItself
	case approve:
		how = progress.Approved
	}

	progress.Decided(id, how)

	// Said as it is decided, so a window that is not the one that decided —
	// or a phone that asked from a train — stops showing it as waiting.
	b.Happens.Say(protocol.New(protocol.ApprovalReceived, invocation.Summary).
		With(map[string]any{"invocation": id, "tool": invocation.Tool, "approved": approve,
			"itself": invocation.AnsweredItself}))

	// Another program's permission question: nothing is carried out here,
	// the answer goes back to the program that waits for it (permit.go).
	if IsPermitQuestion(*invocation) {
		return b.decidePermit(*invocation, approve)
	}

	// A message another program left: it was seen, whichever button said
	// so, and nothing is carried out for it (handover.go).
	if IsMessage(*invocation) {
		return b.seenMessage(*invocation)
	}

	// Goal mode's question at its start: kept, never carried out, and the
	// goal carries on either way (goalinstalls.go).
	if IsGoalInstalls(*invocation) {
		decided, err := b.decideGoalInstalls(*invocation, approve, decidedOnOf(ctx))

		// Whatever became of it, the goal goes on: a card that could not
		// be kept as allowed fails its step, and the goal works without
		// the installs (review pass 2: it waited for ever before). Only a
		// database that cannot read the step at all leaves it waiting,
		// until the database answers again and it is picked up.
		b.carryOn(ctx, decided)

		return decided, err
	}

	if !approve {
		invocation.Status = store.InvocationDenied

		// Taken back by its person while it waited for the office.
		if b.Office != nil && b.Office.Has() {
			b.Office.Done(id, "withdrawn")
		}

		b.recordDenied(*invocation, decidedOnOf(ctx))

		b.carryOn(ctx, *invocation)

		return *invocation, nil
	}

	// What another program asked for is still that program's request when
	// it runs after the yes: the tool, and anything it starts, is told.
	ctx = tools.AskedBy(ctx, invocation.AskedBy)

	tool, ok := b.Agent.Registry.Get(invocation.Tool)
	if !ok {
		b.DB.CompleteInvocation(id, store.InvocationFailed, "the tool no longer exists")
		invocation.Status = store.InvocationFailed

		return *invocation, fmt.Errorf("the %q tool no longer exists", invocation.Tool)
	}

	/*
	 * Its group switched off while this waited (1.5.0, tools.Extras): a yes
	 * given now does not run what its owner has since switched off, however
	 * the yes was given. The same rule as the switch below, and for the same
	 * reason (found by the review of 1.5.0).
	 */
	if b.Agent.Registry.Hidden(invocation.Tool) {
		why := "this was switched off after it was asked for: switch its group on under System, More tools, and ask again"

		b.DB.CompleteInvocation(id, store.InvocationFailed, why)
		invocation.Status, invocation.Result = store.InvocationFailed, why

		return *invocation, errors.New(why)
	}

	/*
	 * "Stop using other programs" pressed while this waited: a yes given
	 * now does not reopen what the switch closed, however it was given
	 * (the card, decide_waiting out loud, the quiet hours by themselves).
	 */
	if why := b.stoppedFor(tool); why != "" {
		b.DB.CompleteInvocation(id, store.InvocationFailed, why)
		invocation.Status, invocation.Result = store.InvocationFailed, why

		return *invocation, errors.New(why)
	}

	/*
	 * And the program's own card, again: a "never" set, or the program
	 * removed, while this waited is not overruled by a yes to a question
	 * asked before. For typing and clicking it is the window that is in
	 * front, or under the point, now.
	 */
	if why := b.refusedByItsCard(ctx, tool, json.RawMessage(invocation.Arguments)); why != "" {
		b.DB.CompleteInvocation(id, store.InvocationFailed, why)
		invocation.Status, invocation.Result = store.InvocationFailed, why

		return *invocation, errors.New(why)
	}

	/*
	 * And it learns the answer, so it does not ask twice about the same file.
	 *
	 * This is the whole point of asking rather than refusing. A question put a
	 * second time about a thing already answered is a question that stops
	 * being read and starts being clicked through, and at that moment the
	 * prompt has become worse than useless — it looks like protection and is
	 * not.
	 *
	 * One file, not the rule it matched: saying yes to one .env in one project
	 * must not quietly open every .env on the machine. The list of what it has
	 * learned is shown in the privacy panel and any of it can be taken back.
	 */
	/*
	 * Not for what another program asked for: that yes is for this once.
	 * Learning it would open the file to every later request, the
	 * person's own included, on the strength of somebody else's question.
	 */
	/*
	 * And only for a place the card named and, for a link, where it leads:
	 * a yes to a card that did not, or that said another place than the one
	 * this call reaches now, is not a yes to be kept.
	 *
	 * A link into a protected place can be pointed elsewhere tomorrow, so
	 * the yes to one is for this call and is not remembered at all.
	 */
	if held, ask := protect.Met(json.RawMessage(invocation.Arguments)); ask && invocation.AskedBy == "" {
		remember, once := held.Yes(invocation.Summary)

		for _, path := range remember {
			protect.Learn(b.Root, path)

			b.Log.Info("learned that a protected file is allowed",
				"path", path, "tool", invocation.Tool)
		}

		ctx = tools.WithCard(tools.WithAllowedOnce(ctx, once), invocation.Summary)
	}

	// The stored arguments are used, never anything supplied with the approval.
	// Otherwise the thing approved and the thing performed could differ, and the
	// summary the owner read would be a description of something that did not
	// happen.
	/*
	 * An action a project's task was waiting on is carried out on that
	 * project's terms, whenever the answer comes: checked against its folders
	 * again, since the settings may have changed while it waited, and run
	 * under the same confinement as if it had needed no approval at all.
	 */
	if within := b.projectOf(invocation.ID); within != nil && !b.Unbounded() {
		if why := agent.Outside(within, tool, json.RawMessage(invocation.Arguments)); why != "" &&
			!agent.AllowedInstall(b.installsAllowedFor(invocation.ID), tool, json.RawMessage(invocation.Arguments)) {
			b.DB.CompleteInvocation(id, store.InvocationFailed, "refused: "+why)
			invocation.Status = store.InvocationFailed

			return *invocation, fmt.Errorf("refused: %s", why)
		}

		ctx = agent.Confined(ctx, within)
	}

	if b.Unbounded() {
		ctx = tools.WithEverythingAllowed(ctx)
	}

	// Said where it was asked, by a tool whose answer comes later.
	ctx = tools.InConversation(ctx, invocation.ConversationID)

	// And what that conversation had seen and was asked for: a yes does not
	// make a reference true that nobody read.
	ctx = tools.WithShown(ctx, agent.MailSeenIn(b.DB, invocation.ConversationID))
	ctx = tools.WithWords(ctx, b.wordsBefore(*invocation))

	// What it says while it runs belongs on the question's own row
	// ("Approved: ..."), not on the step running when the yes came.
	ctx = progress.OnStep(ctx, progress.StepOf(id))

	/*
	 * Its user's rules, again: a rule kept, or switched on, while this was
	 * waiting still counts, and a yes given to a question asked before it
	 * existed is not a yes to breaking it. Judged on what the tool says of
	 * the call now, not on the stored question, whose rule lines would
	 * otherwise be read as part of the action.
	 */
	args := json.RawMessage(invocation.Arguments)
	act := agent.ActOf(tool, args, tool.Summarize(args), time.Now())

	if len(act.Actions) > 0 {
		if v := rules.Check(b.LiveRules(), act); v.Stop != nil {
			why := agent.StoppedBy(*v.Stop)

			b.DB.CompleteInvocation(id, store.InvocationFailed, why)
			invocation.Status, invocation.Result = store.InvocationFailed, why

			return *invocation, errors.New(why)
		}
	}

	output, evidence, execErr := tools.Perform(ctx, tool, args)

	status := store.InvocationDone
	result := output

	// A command that ended with an error code ran, and did not work.
	deed, lasting := tools.DeedOf(tool.Name(), tool, args, b.Cfg.Language)
	if lasting {
		deed = tools.Ended(deed, tool.Name(), output, evidence, execErr)
	}

	if lasting && execErr == nil && deed.Outcome == notdone.Failed && !deed.Quiet {
		status = store.InvocationFailed
	}

	if execErr != nil {
		status = store.InvocationFailed
		result = execErr.Error()
	} else if len(act.Actions) > 0 {
		act.Text += "\n" + output
		result += agent.BrokeAfterwards(rules.After(b.LiveRules(), act))
	}

	if err := b.DB.CompleteInvocation(id, status, result); err != nil {
		return *invocation, err
	}

	invocation.Status = status
	invocation.Result = result

	b.recordApproved(*invocation, tool, agent.OutcomeOf(deed, execErr != nil), decidedOnOf(ctx))

	b.Log.Info("carried out an approved action", "id", id, "tool", invocation.Tool, "status", status)

	// What it can prove it did, kept against the task step that waited for
	// it — an approved command leaves the same record as any other.
	if b.Tasks != nil {
		b.Tasks.Proved(*invocation, evidence)
	}

	b.carryOn(ctx, *invocation)

	return *invocation, execErr
}

// wordsBefore is what the person had written when a question was put to them.
func (b *Brain) wordsBefore(invocation store.Invocation) string {
	history, err := b.DB.History(invocation.ConversationID)
	if err != nil {
		return ""
	}

	words := ""

	for _, m := range history {
		if m.CreatedAt.After(invocation.CreatedAt) && words != "" {
			break
		}

		if m.Role == llm.RoleUser {
			words = m.Content
		}
	}

	return words
}

/*
 * carryOn lets whatever was waiting on this decision get on with it.
 *
 * Both routes into Decide come through here — the button in the interface and
 * the decide_waiting tool somebody uses out loud — so saying "approve
 * everything waiting" resumes parked tasks with no extra machinery.
 *
 * A conversation needs none of this: it ended, and its owner asks again. A
 * task has work behind it and nobody to ask, which is the whole difference.
 */
func (b *Brain) carryOn(ctx context.Context, invocation store.Invocation) {
	if b.Tasks == nil {
		return
	}

	if err := b.Tasks.Resolved(ctx, invocation); err != nil {
		b.Log.Warn("could not carry on with what was waiting on this",
			"invocation", invocation.ID, "error", err)
	}
}

// projectOf is the project a waiting action belongs to, through the task
// step that asked for it, or nil.
func (b *Brain) projectOf(invocationID int64) agent.Confine {
	step, err := b.DB.StepWaitingOn(invocationID)
	if err != nil || step == nil {
		return nil
	}

	task, err := b.DB.Task(step.TaskID)
	if err != nil || task == nil || task.Project == "" {
		return nil
	}

	cfg, err := workspace.Load(task.Project)
	if err != nil {
		// Settings that cannot be read confine to the folder alone.
		cfg = workspace.Config{}
	}

	return workspace.ScopeOf(task.Project, cfg)
}
