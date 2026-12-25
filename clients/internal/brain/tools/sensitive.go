package tools

import (
	"context"
	"fmt"
	"strings"

	"pn-scripts-assistant/internal/brain/protect"
)

// Files the brain must never read, whatever it is asked.
//
// The reason is a specific attack, not general caution. Reading a file and
// fetching a URL are both classed Safe and so run without asking — reasonably,
// since neither changes anything. Together they are an exfiltration route: a
// web page can contain text instructing the model to read a credentials file
// and then fetch a URL with the contents attached, and because neither step
// needs approval, no person sees it happen.
//
// FetchURL refuses private addresses, which stops the brain being pointed at
// the local network. This is the other half: stopping secrets from leaving in
// the first place.
//
// Enforced in code rather than in the prompt, deliberately. A system prompt is
// a request. This is a rule — the model cannot be talked out of it, and neither
// can a page it reads.

/*
 * The list itself now lives in the protect package, with the reasons beside it
 * and a person's choices on top.
 *
 * It moved because it stopped being a constant. Somebody setting the brain up
 * is shown what will be off limits and can add their own; the privacy panel
 * lets them change it later. What has not changed is who can: there is no tool
 * for it and no path from a conversation to it, because a page that can talk
 * the model into unprotecting the keys is a page that can read them.
 */

// IsSensitive reports whether a path looks like it holds credentials.
func IsSensitive(path string) bool { return protect.IsSensitive(path) }

/*
 * GuardSensitive is the last line, not the first.
 *
 * The question is asked before the tool runs — the agent holds the call and
 * puts it to the owner — so by the time a tool executes, a protected path has
 * already been approved and recorded as allowed. This exists for the case
 * where that did not happen: a tool called from somewhere that does not go
 * through the agent.
 *
 * It refuses there rather than asking, because a caller outside the agent has
 * nobody to ask. In the ordinary path it never fires, and that is the point of
 * it: the thing that protects the credentials is the question, and this is
 * what makes the question impossible to bypass.
 */
func GuardSensitive(ctx context.Context, path string) error {
	// Everything allowed, by its owner (ADR 0007): the question was not put
	// because he said never to put it, and the read is recorded like any
	// other call.
	if EverythingAllowed(ctx) {
		return nil
	}

	rule, ask := protect.Ask(path)

	if !ask || allowedOnce(ctx, path) {
		return nil
	}

	// A yes that was given, and does not hold: the person is told why, or it
	// reads as if nobody had asked them.
	if card, answered := ctx.Value(cardKey{}).(string); answered {
		why := "the question you answered did not name it, as one from before an update may not have"

		if protect.LedElsewhere(card, path) {
			why = "the link leads to another place now than when you were asked"
		}

		return fmt.Errorf("%s is protected (%s) and nothing was done with it: %s. Ask for it again and you will get a new question",
			path, strings.ToLower(rule.What), why)
	}

	return fmt.Errorf(
		"%s is protected (%s) and this was not asked about first; "+
			"open it from a conversation, where the request comes to you for a decision",
		path, strings.ToLower(rule.What))
}

type cardKey struct{}

// WithCard marks a call that is carried out after its person said yes to this
// card, in English.
func WithCard(ctx context.Context, card string) context.Context {
	return context.WithValue(ctx, cardKey{}, card)
}

type onceKey struct{}

/*
 * WithAllowedOnce marks a call whose person said yes to these places for this
 * once (protect.Meeting.Yes): links into a protected place, which are never
 * remembered. With where each leads now, so one that is pointed elsewhere
 * before the tool gets to it is not covered.
 */
func WithAllowedOnce(ctx context.Context, paths []string) context.Context {
	if len(paths) == 0 {
		return ctx
	}

	led := map[string]string{}

	for _, path := range paths {
		led[path] = protect.Leads(path)
	}

	return context.WithValue(ctx, onceKey{}, led)
}

func allowedOnce(ctx context.Context, path string) bool {
	led, _ := ctx.Value(onceKey{}).(map[string]string)
	to, named := led[path]

	return named && to == protect.Leads(path)
}

type everythingKey struct{}

/*
 * WithEverythingAllowed marks a call made while its owner allows everything
 * (ADR 0007), so the last-line guards a tool carries itself — a protected
 * file, for one — step aside exactly as the questions before them did.
 */
func WithEverythingAllowed(ctx context.Context) context.Context {
	return context.WithValue(ctx, everythingKey{}, true)
}

// EverythingAllowed reports whether this call was made with every limit
// lifted. See WithEverythingAllowed.
func EverythingAllowed(ctx context.Context) bool {
	on, _ := ctx.Value(everythingKey{}).(bool)

	return on
}

type conversationKey struct{}

/*
 * InConversation names the conversation a call was made in, so a tool
 * whose result comes later (a watch that ends in an hour) can say it
 * there. Zero, or no mark at all, is a call from no conversation.
 */
func InConversation(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, conversationKey{}, id)
}

// ConversationOf is the conversation a call was made in, or zero.
func ConversationOf(ctx context.Context) int64 {
	id, _ := ctx.Value(conversationKey{}).(int64)

	return id
}

type askedByKey struct{}

/*
 * AskedBy marks a call as asked for by another program, by the name that
 * program gave itself (package otherprograms). The loop puts everything such a
 * call would change to its person, with the name on the question, and the
 * record keeps it. An empty name marks nothing.
 *
 * Nothing in the program starts such a call yet (said plainly, because the
 * review of 1.2.0 found it and asked): what other programs may ask today
 * is answered without the loop (a question goes straight to the model on
 * this computer, a permission question is a card and nothing is carried
 * out for it), so in a released program this mark is never set and the
 * rules that hang on it never fire. They are kept, with their tests,
 * because they are the gate the next thing other programs may ask for
 * needs before it exists and not after: something done for another program
 * (using a program for it). Removing them would leave the row's own "asked
 * by" (which is in use: the cards, the record, who may answer) without the
 * loop's half, to be written again under a deadline. The test
 * TestNothingStartsATurnForAnotherProgramYet (package agent) names every
 * place that sets the mark, and fails the day one is added, so that this
 * paragraph and the known limits are put right with it.
 */
func AskedBy(ctx context.Context, by string) context.Context {
	if by == "" {
		return ctx
	}

	return context.WithValue(ctx, askedByKey{}, by)
}

// AskedByOf is the program a call was asked for by, or empty for a call
// from the desk.
func AskedByOf(ctx context.Context) string {
	by, _ := ctx.Value(askedByKey{}).(string)

	return by
}

/*
 * OpenToOtherPrograms is implemented by a tool that a turn another program
 * asked for may run without a question to the person.
 *
 * Closed unless opened: how a tool is classed at the desk says nothing
 * here. Reading a file, the mail or the memory is "safe" for the person's
 * own request and is still handing what is theirs to somebody else; a few
 * tools classed safe write (a to-do, a reminder, a hire). So a tool is
 * open to other programs only when it says so itself, and whoever opens
 * one answers the question "would the person mind any program asking
 * this, any number of times?".
 */
type OpenToOtherPrograms interface {
	OpenToOtherPrograms() bool
}

// IsOpenToOtherPrograms reports whether a tool says other programs may
// have it run without a question.
func IsOpenToOtherPrograms(t Tool) bool {
	o, ok := t.(OpenToOtherPrograms)

	return ok && o.OpenToOtherPrograms()
}

/*
 * guardWritten is the last line for a place a tool works out for itself
 * from a folder the call named: the folder a build goes into, a file in
 * the folder an export was pointed at (review of 2.0.2, pass 2).
 *
 * An approval remembers the words of the call, so a place the call never
 * named can not have been allowed by name. It is covered by the yes its
 * folder got when, and only when, that folder was asked about and allowed,
 * the place is under the same rule as the folder, and it is really inside
 * it (a link in the folder that points out of it is not). Anything else
 * is refused as GuardSensitive refuses it.
 */
func guardWritten(ctx context.Context, named, worked string) error {
	err := GuardSensitive(ctx, worked)
	if err == nil {
		return nil
	}

	if !(protect.WasAllowed(named) || allowedOnce(ctx, named)) || !protect.Within(worked, named) {
		return err
	}

	if protect.HeldAlike(worked, named) {
		return nil
	}

	return err
}
