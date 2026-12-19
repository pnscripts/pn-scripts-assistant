package brain

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/team"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The two families 2.0.0 offers as one tool each: pdf_form (two parts) and
 * integrations (four).
 *
 * A fold changes what the model reads and nothing else, and that is what
 * these hold in a whole brain, through the loop the program runs: every
 * way a small model can ask reaches the part it means, with the action
 * named or left out; a part that changes something waits for its own yes,
 * on a card under its own name; what is recorded and counted is the part;
 * a standing no for a part refuses it through the merged tool as well.
 */

// theFolds are the calls a model can make and the part each must reach.
var theFolds = map[string]string{
	// Named outright.
	`pdf_form {"action":"fields","path":"/nowhere/form.pdf"}`:                     "pdf_form_fields",
	`pdf_form {"action":"fill","path":"/nowhere/form.pdf","values":{"name":"A"}}`: "fill_pdf_form",
	`integrations {"action":"list"}`:                                              "list_integrations",
	`integrations {"action":"read","integration":"x","uri":"x://y"}`:              "read_integration",
	`integrations {"action":"switch_on","integration":"x"}`:                       "activate_integration",
	`integrations {"action":"find","kind":"sqlite"}`:                              "acquire_integration",

	// The action left out, as a small model does: the argument only one
	// part takes says which, and with nothing telling it is the part that
	// only looks.
	`pdf_form {"path":"/nowhere/form.pdf"}`:                       "pdf_form_fields",
	`pdf_form {"path":"/nowhere/form.pdf","values":{"name":"A"}}`: "fill_pdf_form",
	`integrations {}`: "list_integrations",
	`integrations {"integration":"x","uri":"x://y"}`: "read_integration",
	`integrations {"kind":"sqlite"}`:                 "acquire_integration",

	// With nothing but an integration's name it looks and switches
	// nothing on: the part that changes something has to be asked for.
	`integrations {"integration":"x"}`: "list_integrations",

	// The names they always had.
	`pdf_form_fields {"path":"/x.pdf"}`:  "pdf_form_fields",
	`fill_pdf_form {"path":"/x.pdf"}`:    "fill_pdf_form",
	`list_integrations {}`:               "list_integrations",
	`read_integration {"uri":"x://y"}`:   "read_integration",
	`activate_integration {}`:            "activate_integration",
	`acquire_integration {"kind":"git"}`: "acquire_integration",
}

func TestEveryWayOfAskingAFoldedToolReachesItsPart(t *testing.T) {
	b := testBrain(t)

	for call, want := range theFolds {
		name, args, _ := strings.Cut(call, " ")

		got, ok := b.Agent.Registry.For(name, json.RawMessage(args))
		if !ok || got.Name() != want || tools.IsMerged(got) {
			t.Errorf("%s reaches %v, want %s", call, got, want)
		}
	}

	// An action that is not one is answered with the actions, by the
	// merged tool itself, which runs nothing.
	for _, name := range []string{"pdf_form", "integrations"} {
		front, ok := b.Agent.Registry.For(name, json.RawMessage(`{"action":"everything"}`))
		if !ok || !tools.IsMerged(front) {
			t.Fatalf("%s with no such action gives %v", name, front)
		}

		if _, err := front.Execute(context.Background(), json.RawMessage(`{"action":"everything"}`)); err == nil ||
			!strings.Contains(err.Error(), "needs an action") {
			t.Errorf("%s with no such action said %v", name, err)
		}

		if !b.Agent.Registry.IsOffered(name) {
			t.Errorf("%s is not offered", name)
		}

		for _, part := range b.Agent.Registry.PartsOf(name) {
			if b.Agent.Registry.IsOffered(part) {
				t.Errorf("%s is offered beside %s", part, name)
			}
		}
	}
}

// What changes something through a folded tool waits for a yes on its
// part's own card, and what only looks runs and is recorded as the part.
func TestAFoldedToolAsksRecordsAndCountsAsItsPart(t *testing.T) {
	for call, want := range map[string]struct {
		part  string
		waits bool
		card  string
	}{
		`pdf_form {"path":"/nowhere/form.pdf","values":{"name":"A"}}`: {"fill_pdf_form", true, "form.pdf"},
		`integrations {"action":"switch_on","integration":"sqlite"}`:  {"activate_integration", true, "sqlite"},
		`integrations {"kind":"sqlite"}`:                              {"acquire_integration", true, "sqlite"},
		`integrations {}`:                                             {"list_integrations", false, ""},
		`pdf_form {"path":"/nowhere/form.pdf"}`:                       {"pdf_form_fields", false, ""},
	} {
		b := testBrain(t)
		name, args, _ := strings.Cut(call, " ")

		conv, err := b.DB.NewConversation("a fold")
		if err != nil {
			t.Fatal(err)
		}

		model := &askingOnce{call: llm.ToolCall{ID: "c1", Name: name, Arguments: json.RawMessage(args)}}

		res, err := b.Agent.Run(context.Background(), conv, model, []llm.Message{{Role: llm.RoleUser, Content: "Please."}})
		if err != nil {
			t.Fatalf("%s: %v", call, err)
		}

		part, _ := b.Agent.Registry.Get(want.part)

		if want.waits {
			if len(res.Pending) != 1 || res.Pending[0].Tool != want.part {
				t.Errorf("%s: pending is %+v, want one card for %s", call, res.Pending, want.part)

				continue
			}

			// The card is the part's own, word for word, after whatever
			// the loop says before every card of that weight.
			if own := part.Summarize(json.RawMessage(args)); !strings.HasSuffix(res.Pending[0].Summary, own) || !strings.Contains(own, want.card) {
				t.Errorf("%s: the card reads %q, and %s's own is %q", call, res.Pending[0].Summary, want.part, own)
			}

			waiting, err := b.DB.PendingInvocations()
			if err != nil || len(waiting) != 1 || waiting[0].Tool != want.part {
				t.Errorf("%s: what waits is recorded as %+v (%v), want %s", call, waiting, err, want.part)
			}

			continue
		}

		if len(res.Pending) != 0 {
			t.Errorf("%s: looking asked for a yes: %+v", call, res.Pending)
		}

		if strings.Contains(model.told, "needs an action") || strings.Contains(model.told, "No such tool") {
			t.Errorf("%s: the model was told %q", call, model.told)
		}

		used, err := b.ToolUse()
		if err != nil || len(used) != 1 || used[0].Name != want.part || used[0].Through != name {
			t.Errorf("%s: counted as %+v (%v), want %s through %s", call, used, err, want.part, name)
		}
	}
}

// A standing no for a part is a no through the merged tool as well, and a
// no for one part says nothing about its neighbour.
func TestAStandingNoForAPartHoldsThroughTheFoldedTool(t *testing.T) {
	b := testBrain(t)

	if err := b.Permits.Remember("fill_pdf_form", permits.Refuse, "never fill forms"); err != nil {
		t.Fatal(err)
	}

	conv, _ := b.DB.NewConversation("a no")

	fill := &askingOnce{call: llm.ToolCall{ID: "c1", Name: "pdf_form",
		Arguments: json.RawMessage(`{"action":"fill","path":"/nowhere/form.pdf","values":{"name":"A"}}`)}}

	res, err := b.Agent.Run(context.Background(), conv, fill, []llm.Message{{Role: llm.RoleUser, Content: "Fill the form."}})
	if err != nil {
		t.Fatal(err)
	}

	if len(res.Pending) != 0 {
		t.Errorf("a part that is refused for good was put to its owner: %+v", res.Pending)
	}

	if waiting, _ := b.DB.PendingInvocations(); len(waiting) != 0 {
		t.Errorf("%d questions wait for a part that is refused for good", len(waiting))
	}

	// Told exactly what a call by the part's own name is told.
	byName := &askingOnce{call: llm.ToolCall{ID: "c0", Name: "fill_pdf_form",
		Arguments: json.RawMessage(`{"path":"/nowhere/form.pdf","values":{"name":"A"}}`)}}

	if _, err := b.Agent.Run(context.Background(), conv, byName, []llm.Message{{Role: llm.RoleUser, Content: "Fill the form."}}); err != nil {
		t.Fatal(err)
	}

	if fill.told == "" || fill.told != byName.told {
		t.Errorf("through pdf_form the model was told %q, and by the part's own name %q", fill.told, byName.told)
	}

	if strings.Contains(fill.told, "new file") || strings.Contains(fill.told, "Filled") {
		t.Errorf("the refused part ran: %q", fill.told)
	}

	look := &askingOnce{call: llm.ToolCall{ID: "c2", Name: "pdf_form",
		Arguments: json.RawMessage(`{"path":"` + filepath.Join(t.TempDir(), "form.pdf") + `"}`)}}

	if _, err := b.Agent.Run(context.Background(), conv, look, []llm.Message{{Role: llm.RoleUser, Content: "What fields does the form have?"}}); err != nil {
		t.Fatal(err)
	}

	// Looking was not refused: it got as far as the file, which is not
	// there, and said so.
	if look.told == fill.told || strings.Contains(look.told, "not allowed") || strings.Contains(look.told, "refus") {
		t.Errorf("the no for filling also stopped looking: the model was told %q", look.told)
	}
}

/*
 * No built-in specialist is given less or more by the folds. A list is
 * written in the names tools run by: the accountant's still says
 * pdf_form_fields and fill_pdf_form, and what that specialist is offered
 * for them is pdf_form. No specialist's list names one part of a folded
 * family and its Never list another, which is what would need the two told
 * apart in the offer.
 */
func TestNoSpecialistNeedsTheFoldedPartsToldApart(t *testing.T) {
	b := testBrain(t)

	folded := map[string]string{}

	for _, name := range []string{"pdf_form", "integrations"} {
		for _, part := range b.Agent.Registry.PartsOf(name) {
			folded[part] = name
		}
	}

	if len(folded) != 6 {
		t.Fatalf("%d parts in the two folds, want 6: %v", len(folded), folded)
	}

	for _, agent := range team.BuiltIn() {
		has, never := map[string]bool{}, map[string]bool{}

		for _, name := range agent.Tools {
			if family, ok := folded[name]; ok {
				has[family] = true
			}

			if name == "pdf_form" || name == "integrations" {
				t.Errorf("%s lists the merged name %s: lists are written in the names tools run by", agent.Name, name)
			}
		}

		for _, name := range agent.Never {
			if family, ok := folded[name]; ok {
				never[family] = true
			}
		}

		for family := range has {
			if never[family] {
				t.Errorf("%s is given one part of %s and refused another", agent.Name, family)
			}
		}
	}
}

/*
 * Work in the background stays three tools, and this is why. Each of them
 * is asked for by words of its own, so a turn that says "stop" is shown the
 * one small tool that stops. Folded into one, the whole offer was 179 bytes
 * smaller, and the one larger tool took enough of that turn's budget to
 * push two other tools out of it (measured for 2.0.0, without a model to
 * say whether the answers stayed as good). Held here so that the three are
 * not folded later on the strength of the sum alone.
 */
func TestWorkInTheBackgroundStaysThreeTools(t *testing.T) {
	b := testBrain(t)

	for _, name := range []string{"do_in_background", "list_background", "stop_background"} {
		if !b.Agent.Registry.IsOffered(name) {
			t.Errorf("%s is not offered by its own name", name)
		}

		if over := b.Agent.Registry.MergedOver(name); len(over) != 0 {
			t.Errorf("%s is folded into %v", name, over)
		}
	}
}
