package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

/*
 * Merged is several tools offered to the model as one.
 *
 * By 1.4.1 the model was shown 121 tools, and the code that chooses among
 * them had already written down that a small model picks wrongly among
 * thirty-nine. Many were the same job under two or three names: eleven ways
 * into the diary, the reminders and the lists; "read my mail" three times.
 * Each extra name is one more description to read on a processor that reads
 * ten tokens a second, and one more chance to pick the neighbour.
 *
 * A merged tool is a name, a description and an "action", and nothing else.
 * The work is still done by the tool that always did it: a call is resolved
 * to that part before anything looks at it, so what is asked about, what a
 * standing permission covers, what is recorded and what the card says are
 * exactly what they were. Merging changes what the model reads, never what a
 * person is asked to agree to.
 *
 * The parts keep their old names for one version (see Registry.For): a skill
 * somebody taught it, or a rule, that says "use list_todos" still works. They
 * stop being offered, which is the point.
 */
type Merged struct {
	Name string

	// Lead is the first sentence of the description: what all of it is for.
	Lead string

	Parts []Part
}

// Part is one older tool inside a merged one.
type Part struct {
	// Tool is the part's own name in the registry. A part that is not
	// registered (mail with no account, a calendar with no address) is left
	// out of the description and the schema, like the tool itself was.
	Tool string

	// Actions are the values of "action" that mean this part. A part with an
	// "action" of its own (todo, read_mailbox) lists its own values here and
	// is handed the arguments as they came.
	Actions []string

	// Says is what the action does, for the description: one sentence.
	Says string

	// With names an argument only this part takes. A call that leaves the
	// action out and gives this is plainly meant for it.
	With []string

	// Default is the part a call with no action and no telling argument
	// goes to. At most one.
	Default bool
}

// ActionKey is the argument a merged tool chooses its part by.
const ActionKey = "action"

/*
 * Merge offers these tools as one.
 *
 * The parts stay registered and callable under their own names, and are no
 * longer offered. Merging what is not registered is not an error: the merged
 * tool appears when its first part does.
 */
func (r *Registry) Merge(m Merged) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.merged[m.Name] = m

	for _, p := range m.Parts {
		if p.Tool != m.Name {
			r.quiet[p.Tool] = true
		}
	}

	r.version++
}

// Quiet keeps tools callable by name and stops offering them: an old name
// kept for one version with nothing merged in its place.
func (r *Registry) Quiet(names ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, name := range names {
		r.quiet[name] = true
	}

	r.version++
}

// Hide switches tools off (on false) or back on: see extras.go.
func (r *Registry) Hide(off bool, names ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, name := range names {
		if off {
			r.hidden[name] = true
		} else {
			delete(r.hidden, name)
		}
	}

	r.version++
}

// Hidden is whether a tool is switched off. A merged tool is, when every
// part it has is.
func (r *Registry) Hidden(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.hidden[name] {
		return true
	}

	m, front := r.merged[name]
	if !front {
		return false
	}

	if _, own := r.byName[name]; own {
		return false
	}

	for _, p := range m.Parts {
		if _, there := r.byName[p.Tool]; there && !r.hidden[p.Tool] {
			return false
		}
	}

	return true
}

// IsOffered is whether the model is shown this name.
func (r *Registry) IsOffered(name string) bool {
	for _, t := range r.All() {
		if t.Name() == name {
			return true
		}
	}

	return false
}

/*
 * PartsOf is the registered parts behind an offered name, or the name alone
 * when it is an ordinary tool. For every rule that is written against tool
 * names and has to decide whether to offer a merged one.
 */
func (r *Registry) PartsOf(name string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	m, front := r.merged[name]
	if !front {
		return []string{name}
	}

	var out []string

	for _, p := range m.Parts {
		if _, there := r.byName[p.Tool]; there && !r.hidden[p.Tool] {
			out = append(out, p.Tool)
		}
	}

	return out
}

/*
 * For resolves a call to the tool that will carry it out.
 *
 * A merged name becomes the part its action names; anything else is itself.
 * A call that cannot be resolved (no such action) comes back as the merged
 * tool, whose Execute says what the actions are: a small model that left
 * the action out should be told, not failed.
 */
func (r *Registry) For(name string, args json.RawMessage) (Tool, bool) {
	r.mu.RLock()
	m, front := r.merged[name]
	own, registered := r.byName[name]
	hidden := r.hidden[name]
	r.mu.RUnlock()

	if !front {
		return own, registered && !hidden
	}

	if part, ok := r.pick(m, args); ok {
		return part, true
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	return r.frontLocked(m)
}

// pick is the part of a merged tool that a call's arguments mean.
func (r *Registry) pick(m Merged, args json.RawMessage) (Tool, bool) {
	var given map[string]json.RawMessage

	_ = json.Unmarshal(args, &given)

	action := ""

	if raw, ok := given[ActionKey]; ok {
		_ = json.Unmarshal(raw, &action)
		action = strings.ToLower(strings.TrimSpace(action))
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	there := func(p Part) (Tool, bool) {
		t, ok := r.byName[p.Tool]

		return t, ok && !r.hidden[p.Tool]
	}

	if action != "" {
		for _, p := range m.Parts {
			for _, a := range p.Actions {
				if a == action {
					return there(p)
				}
			}
		}

		return nil, false
	}

	for _, p := range m.Parts {
		for _, key := range p.With {
			if raw, ok := given[key]; ok && string(raw) != "null" && string(raw) != `""` {
				if t, ok := there(p); ok {
					return t, true
				}
			}
		}
	}

	for _, p := range m.Parts {
		if p.Default {
			return there(p)
		}
	}

	return nil, false
}

// frontLocked is the merged tool as the model sees it, when any part of it
// is registered and on. The caller holds the lock.
func (r *Registry) frontLocked(m Merged) (Tool, bool) {
	f := front{m: m, registry: r}

	for _, p := range m.Parts {
		t, ok := r.byName[p.Tool]
		if !ok || r.hidden[p.Tool] {
			continue
		}

		f.parts = append(f.parts, p)
		f.tools = append(f.tools, t)
	}

	return f, len(f.parts) > 0
}

// front is a merged tool with the parts it has at the moment.
type front struct {
	m        Merged
	registry *Registry
	parts    []Part
	tools    []Tool
}

func (f front) Name() string { return f.m.Name }

func (f front) Description() string {
	var b strings.Builder

	b.WriteString(f.m.Lead)

	if len(f.parts) > 1 || len(f.actions()) > 1 {
		b.WriteString(" Actions:")

		for i, p := range f.parts {
			if i > 0 {
				b.WriteString(";")
			}

			b.WriteString(" " + strings.Join(p.Actions, ", "))

			if p.Default {
				b.WriteString(" (the default)")
			}

			b.WriteString(": " + p.Says)
		}

		b.WriteString(".")
	}

	return b.String()
}

func (f front) actions() []string {
	var out []string

	for _, p := range f.parts {
		out = append(out, p.Actions...)
	}

	return out
}

/*
 * Parameters is the parts' own arguments side by side, and the action.
 *
 * Built from the parts rather than written again, so an argument added to a
 * part is offered the same day and the two cannot disagree. Where two parts
 * use one name, the first part's description is the one shown;
 * TestMergedPartsAgreeOnTheirArguments holds them to the same type.
 */
func (f front) Parameters() json.RawMessage {
	properties := map[string]json.RawMessage{}

	var order []string

	for _, t := range f.tools {
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}

		_ = json.Unmarshal(t.Parameters(), &schema)

		names := make([]string, 0, len(schema.Properties))

		for name := range schema.Properties {
			names = append(names, name)
		}

		sort.Strings(names)

		for _, name := range names {
			if name == ActionKey {
				continue
			}

			if _, seen := properties[name]; !seen {
				properties[name] = schema.Properties[name]
				order = append(order, name)
			}
		}
	}

	var b strings.Builder

	b.WriteString(`{"type":"object","properties":{`)

	action, _ := json.Marshal(map[string]any{
		"type":        "string",
		"enum":        f.actions(),
		"description": "Which of the actions in the description.",
	})

	b.WriteString(`"` + ActionKey + `":` + string(action))

	for _, name := range order {
		key, _ := json.Marshal(name)
		b.WriteString("," + string(key) + ":" + string(properties[name]))
	}

	b.WriteString(`}`)

	if !f.hasDefault() {
		b.WriteString(`,"required":["` + ActionKey + `"]`)
	}

	b.WriteString(`}`)

	return json.RawMessage(b.String())
}

func (f front) hasDefault() bool {
	for _, p := range f.parts {
		if p.Default {
			return true
		}
	}

	return false
}

// Risk is the most any part can do. The loop never asks this of a merged
// tool (it resolves the call first); anything else that does is told the
// careful answer.
func (f front) Risk() Risk {
	for _, t := range f.tools {
		if t.Risk() == Mutating {
			return Mutating
		}
	}

	return Safe
}

func (f front) Summarize(args json.RawMessage) string { return f.SummarizeIn(args, "en") }

// SummarizeIn is the part's own card. A card is never shown for a merged
// tool in a turn (the call is resolved first); this is for anything else
// that asks.
func (f front) SummarizeIn(args json.RawMessage, lang string) string {
	if part, ok := f.registry.pick(f.m, args); ok {
		return SummaryIn(part, args, lang)
	}

	return f.m.Name + Say(lang, ": no action given", ": не е посочено действие")
}

/*
 * Execute never carries anything out: it says what the actions are.
 *
 * A call is resolved to its part with Registry.For before anything looks at
 * it, and it is the part that is asked about and run. The merged tool is
 * what comes back only when no part could be made out, and then there is
 * nothing to run. It used to pick again here and run what it found, which
 * is a second look at the registry after the first one was judged: a part
 * registered in between (an online calendar set up while a turn waited)
 * would have run without the question its own name always asks (found by
 * the review of 1.5.0).
 */
func (f front) Execute(context.Context, json.RawMessage) (string, error) {
	return "", fmt.Errorf("%s needs an action, one of: %s", f.m.Name, strings.Join(f.actions(), ", "))
}

/*
 * Cues are the parts' cues together, and none at all when any part is
 * offered without being asked for: a merged tool is wanted whenever one of
 * its parts would have been.
 */
func (f front) Cues() []string {
	seen := map[string]bool{}

	var out []string

	for _, t := range f.tools {
		cued, ok := t.(Cued)
		if !ok || len(cued.Cues()) == 0 {
			return nil
		}

		for _, cue := range cued.Cues() {
			if !seen[cue] {
				seen[cue] = true
				out = append(out, cue)
			}
		}
	}

	return out
}

// OwnNames are the parts' names: a step or a taught skill that names one
// is asking for this.
func (f front) OwnNames() []string {
	var out []string

	for _, p := range f.parts {
		if p.Tool != f.m.Name {
			out = append(out, p.Tool)
		}
	}

	return out
}

/*
 * Serves is what the parts are for, together: an expert hired for
 * "scheduling" was given what_is_on, and is now given the merged tool that
 * holds it.
 */
func (f front) Serves() []string {
	seen := map[string]bool{}

	var out []string

	for _, t := range f.tools {
		own := serves[t.Name()]

		if serving, ok := t.(Serves); ok {
			if said := serving.Serves(); len(said) > 0 {
				own = said
			}
		}

		for _, c := range own {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}

	return out
}

// MergedOver is the names of the merged tools a part is reached through.
func (r *Registry) MergedOver(part string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var out []string

	for name, m := range r.merged {
		for _, p := range m.Parts {
			if p.Tool == part {
				out = append(out, name)
			}
		}
	}

	sort.Strings(out)

	return out
}

// IsMergedName is whether a name is a merged tool's.
func (r *Registry) IsMergedName(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	_, ok := r.merged[name]

	return ok
}

/*
 * InParts is a list of tool names with every name that is only a merged
 * tool's replaced by its parts. Lists are written in the names tools run
 * by; this is for one a person wrote by hand from what they see offered
 * (calendar_read), so that it means what they meant wherever lists are
 * compared exactly.
 */
func (r *Registry) InParts(names []string) []string {
	if len(names) == 0 {
		return names
	}

	out := make([]string, 0, len(names))

	for _, name := range names {
		if r.IsMergedName(name) && !r.RunsByItself(name) {
			out = append(out, r.PartsOf(name)...)

			continue
		}

		out = append(out, name)
	}

	return out
}

// RunsByItself is whether a name is a tool that runs, as against a name
// that only a merged tool carries (calendar_read).
func (r *Registry) RunsByItself(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	_, ok := r.byName[name]

	return ok
}

// Shown is the tool the model is shown under a name: the merged one where
// a part shares its name (todo), otherwise what Get gives.
func (r *Registry) Shown(name string) (Tool, bool) {
	r.mu.RLock()

	if m, ok := r.merged[name]; ok {
		if f, there := r.frontLocked(m); there {
			r.mu.RUnlock()

			return f, true
		}
	}

	r.mu.RUnlock()

	return r.Get(name)
}

// IsMerged marks the front, for the few places that must tell.
func (f front) IsMerged() bool { return true }

// IsMerged is whether a tool is a merged front rather than a tool that runs.
func IsMerged(t Tool) bool {
	m, ok := t.(interface{ IsMerged() bool })

	return ok && m.IsMerged()
}
