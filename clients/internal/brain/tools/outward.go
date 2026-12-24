package tools

import (
	"encoding/json"
	"strings"
	"unicode"

	"pn-scripts-assistant/internal/brain/rules"
)

/*
 * Outward is a tool that says itself which kinds of outward or lasting
 * action a call is (see package rules): sending, posting, committing,
 * changing files, paying, deleting.
 *
 * Most tools do not need to: ActionsOf reads the common ones from what the
 * tool is and what it was handed. A tool whose effect cannot be read from its
 * name or its arguments says so here.
 */
type Outward interface {
	Outward(args json.RawMessage) []string
}

/*
 * ActionsOf is which kinds of outward or lasting action a call is, for the
 * user's rules to be checked against. Empty for a call that only reads.
 *
 * Read from the call, never from what the model says it is doing: a rule
 * about deleting holds for "rm" whatever the summary calls it.
 */
func ActionsOf(t Tool, args json.RawMessage) []string {
	return orAsk("actions", rules.Actions(), func() []string { return actionsOf(t, args) })
}

func actionsOf(t Tool, args json.RawMessage) []string {
	if o, ok := t.(Outward); ok {
		return o.Outward(args)
	}

	if t.Risk() != Mutating {
		return nil
	}

	found := map[string]bool{}

	if s, ok := t.(Spending); ok && s.Spends(args) != "" {
		found[rules.Purchase] = true
	}

	switch t.Name() {
	case "send_email", "send_draft":
		found[rules.Send] = true
	case "remove_a_part":
		found[rules.Delete] = true
	case "run_command", "run_as_admin":
		for _, a := range commandActions(args) {
			found[a] = true
		}
	case "drive_browser", "click", "type_text":
		// What a browser or a click does is read from the words it was
		// given: "submit", "post", "send", "pay", "delete".
		for _, a := range wordActions(string(args)) {
			found[a] = true
		}
	}

	if writes, _, said := TouchesOf(t, args); said && len(nonEmpty(writes)) > 0 {
		found[rules.Files] = true
	}

	// A tool nobody here wrote — an MCP server's, a skill's — is read from
	// its name: "send_message", "create_post", "delete_file", "git_commit".
	if len(found) == 0 {
		for _, a := range nameActions(t.Name()) {
			found[a] = true
		}
	}

	var out []string

	for _, a := range rules.Actions() {
		if found[a] {
			out = append(out, a)
		}
	}

	return out
}

func nonEmpty(list []string) []string {
	var out []string

	for _, s := range list {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}

	return out
}

// commandActions reads a command — and every command a shell is handed —
// for committing, pushing and deleting.
func commandActions(raw json.RawMessage) []string {
	var a commandArgs

	_ = json.Unmarshal(raw, &a)

	found := map[string]bool{}

	left := budgetFor(a.Argv)

	eachCommand(a.Argv, false, 0, left, func(argv []string) {
		if ProgramName(argv[0]) != "git" {
			return
		}

		for _, word := range argv[1:] {
			switch word {
			case "commit", "push", "merge", "rebase", "cherry-pick", "tag":
				found[rules.Commit] = true
			}
		}
	})

	if destructive(a.Argv, false, 0, left) != "" {
		found[rules.Delete] = true
	}

	// Not read to the end: held to be whatever is looked for here.
	if left.spent() {
		found[rules.Commit], found[rules.Delete] = true, true
	}

	var out []string

	for _, x := range rules.Actions() {
		if found[x] {
			out = append(out, x)
		}
	}

	return out
}

var wordsForActions = map[string][]string{
	rules.Send:     {"send", "reply", "message", "изпрати", "отговори"},
	rules.Post:     {"post", "publish", "submit", "comment", "tweet", "share", "публикувай", "коментирай", "сподели"},
	rules.Purchase: {"pay", "buy", "checkout", "purchase", "order", "subscribe", "плати", "купи", "поръчай"},
	rules.Delete:   {"delete", "remove", "trash", "изтрий", "премахни"},
}

// wordsInNames adds what a tool's name can say that a browser's words
// cannot be trusted to: "git_commit", "write_file".
var wordsInNames = map[string][]string{
	rules.Commit: {"commit", "push", "merge"},
	rules.Files:  {"write", "edit", "save", "overwrite", "move", "rename"},
}

func wordActions(text string) []string { return actionsOfWords(text, wordsForActions) }

func nameActions(name string) []string {
	all := map[string][]string{}

	for a, list := range wordsForActions {
		all[a] = append(all[a], list...)
	}

	for a, list := range wordsInNames {
		all[a] = append(all[a], list...)
	}

	return actionsOfWords(name, all)
}

func actionsOfWords(text string, vocabulary map[string][]string) []string {
	words := map[string]bool{}

	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r)
	}) {
		words[w] = true
	}

	var out []string

	for _, a := range rules.Actions() {
		for _, w := range vocabulary[a] {
			if words[w] {
				out = append(out, a)

				break
			}
		}
	}

	return out
}

/*
 * Approving is a tool that says a call in two parts for somebody ELSE who
 * is asked to approve it (an office's approver, 2.0.0): who and what
 * first (the recipient, the subject, the names of what is attached),
 * then the text.
 *
 * A request for approval is one line of a few hundred characters, and a
 * line that is cut loses its end: with the text first, a long mail would
 * be approved by somebody who never saw where it goes or what is
 * attached. So the head is never the part that is cut.
 */
type Approving interface {
	ForApprover(args json.RawMessage) (head, text string)
}

// ForApprover is a call in the two parts an approver is shown: for a tool
// that says nothing of its own, no head and its summary.
func ForApprover(t Tool, args json.RawMessage) (head, text string) {
	if a, ok := t.(Approving); ok {
		return a.ForApprover(args)
	}

	return "", t.Summarize(args)
}
