// Package tools is what the brain can do besides talk.
//
// Every tool declares a Risk, and that declaration is the whole basis of the
// approval system. Safe tools observe; Mutating tools change something. A
// Mutating tool never runs without a person saying yes, and the person is shown
// exactly what will happen — not a paraphrase, because an approval you cannot
// verify is not an approval.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Risk decides whether a person has to approve a call.
type Risk string

const (
	// Safe tools only observe. They run without asking, because stopping to
	// approve every directory listing would train the user to click yes.
	Safe Risk = "safe"

	// Mutating tools change something on the machine, or spend money, or reach
	// out in the user's name. These always stop and ask.
	Mutating Risk = "mutating"
)

// Tool is one capability.
type Tool interface {
	Name() string
	Description() string

	// Parameters is a JSON Schema object describing the arguments.
	Parameters() json.RawMessage

	Risk() Risk

	// Summarize renders the call for a human deciding whether to allow it. It
	// must describe exactly what will happen; a summary that omits detail makes
	// the approval worthless.
	Summarize(args json.RawMessage) string

	// Execute performs the call and returns what the model should see.
	Execute(ctx context.Context, args json.RawMessage) (string, error)
}

/*
 * Cued is a tool that should only be offered when it is plainly wanted.
 *
 * Optional, and nothing built in implements it. It exists for skills, which
 * are added by their owner and could otherwise be added without limit: how
 * well a model chooses among tools falls off sharply with its size, and the
 * small model here already picks wrongly among thirty-one. A dozen skills
 * offered on every turn would not make it more capable, it would make it worse
 * at everything.
 *
 * A tool that says nothing here is offered as it always was.
 */
type Cued interface {
	// Cues are words that mean this is worth offering. Lower case.
	Cues() []string
}

/*
 * Named is a tool with names of its own besides Name: an MCP server's own
 * name for its tool ("get-sum" for mcp_everything_get_sum). A message that
 * says one is asking for this tool, and it is offered before tools that are
 * only cued by a shared word.
 */
type Named interface {
	OwnNames() []string
}

/*
 * Registry holds the tools available to a brain.
 *
 * Locked, because it is no longer built once and read forever: a skill can be
 * taught in the middle of a conversation, and the turn that teaches it is
 * running on one goroutine while a background task reads the list on another.
 *
 * Version counts changes so that anything caching a view of this — the agent
 * loop caches the schemas, which are expensive to build — can tell that its
 * copy is stale without comparing the lists.
 */
type Registry struct {
	mu      sync.RWMutex
	byName  map[string]Tool
	version int64

	// merged are the tools that are several older ones under one name; see
	// merged.go. Kept beside byName because a merged tool may carry the name
	// of one of its own parts (todo, translate).
	merged map[string]Merged

	// quiet are names that still work when called and are no longer offered:
	// the parts of a merged tool, kept as aliases for one version.
	quiet map[string]bool

	// hidden are names switched off: neither offered nor run, until their
	// owner switches their group on in Settings. See extras.go.
	hidden map[string]bool
}

func NewRegistry(tools ...Tool) *Registry {
	r := &Registry{byName: map[string]Tool{}, merged: map[string]Merged{},
		quiet: map[string]bool{}, hidden: map[string]bool{}}

	for _, t := range tools {
		if t != nil {
			r.byName[t.Name()] = t
		}
	}

	return r
}

/*
 * Register adds a tool, or replaces one of the same name.
 *
 * It refuses to replace something it did not add. A skill called run_command
 * would not be a skill, it would be a way to redefine what running a command
 * means — and the approval gate is written against tool names, so the summary
 * somebody reads and the thing that happens could then be different.
 */
func (r *Registry) Register(t Tool) error {
	if t == nil {
		return errors.New("no tool given")
	}

	name := t.Name()

	r.mu.Lock()
	defer r.mu.Unlock()

	if existing, ok := r.byName[name]; ok {
		if _, replaceable := existing.(Replaceable); !replaceable {
			return fmt.Errorf("%q is already the name of something built in", name)
		}
	}

	/*
	 * Nor may something added at run time take a merged tool's name
	 * (1.5.0): a skill called "remind" would register and then never be
	 * offered, because the name is shown as the merged tool and a call of
	 * it goes to a part. Refused, so that its owner is told, rather than
	 * kept and silently never used.
	 */
	if _, merged := r.merged[name]; merged {
		if _, runtime := t.(Replaceable); runtime {
			return fmt.Errorf("%q is already the name of something built in", name)
		}
	}

	r.byName[name] = t
	r.version++

	return nil
}

// Unregister removes a tool. Removing one that is not there is not an error:
// deleting a skill twice should not fail the second time.
func (r *Registry) Unregister(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.byName[name]; !ok {
		return
	}

	delete(r.byName, name)
	r.version++
}

// Replaceable marks a tool that was added at runtime and may be replaced by
// another of the same name. Nothing built in implements it.
type Replaceable interface {
	AddedAtRunTime()
}

// Version changes whenever the set of tools does.
func (r *Registry) Version() int64 {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return r.version
}

/*
 * Get is the tool registered under a name: the one that runs.
 *
 * A name that is only a merged tool's (calendar_read) gives the merged tool,
 * so anything that looks a name up finds what the model was shown. A call is
 * resolved with For, which reads its arguments.
 */
func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if t, ok := r.byName[name]; ok {
		return t, true
	}

	if m, ok := r.merged[name]; ok {
		return r.frontLocked(m)
	}

	return nil, false
}

/*
 * All returns the tools that are offered, in a stable order, so the model
 * sees the same list every time and its behaviour does not drift with map
 * iteration.
 *
 * Offered is not the same as registered since 1.5.0: a part of a merged tool
 * is reached through the merged one, and a tool in a group that is switched
 * off is not reached at all. See Callable for what can run.
 */
func (r *Registry) All() []Tool {
	r.mu.RLock()

	out := make([]Tool, 0, len(r.byName))

	for name, t := range r.byName {
		if r.quiet[name] || r.hidden[name] {
			continue
		}

		if _, front := r.merged[name]; front {
			continue
		}

		out = append(out, t)
	}

	for _, m := range r.merged {
		if front, ok := r.frontLocked(m); ok {
			out = append(out, front)
		}
	}

	r.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })

	return out
}

/*
 * Callable is every tool that can run now, under the name it runs by: the
 * parts of merged tools included, the merged fronts and the switched-off
 * groups left out. What somebody gives a standing permission for is one of
 * these, because a call is always carried out, asked about and recorded
 * under its part's name.
 */
func (r *Registry) Callable() []Tool {
	r.mu.RLock()

	out := make([]Tool, 0, len(r.byName))

	for name, t := range r.byName {
		if !r.hidden[name] {
			out = append(out, t)
		}
	}

	r.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })

	return out
}

// Result is the outcome of one call.
type Result struct {
	Tool    string `json:"tool"`
	Output  string `json:"output"`
	Err     string `json:"error,omitempty"`
	Refused bool   `json:"refused,omitempty"`
}

// argsOf decodes a tool's arguments into v, reporting a readable error.
//
// Small models produce malformed arguments regularly, and a decode failure has
// to come back as something the model can correct rather than as a crash.
func argsOf(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		return fmt.Errorf("no arguments were given")
	}

	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("those arguments could not be read: %w", err)
	}

	return nil
}

/*
 * Root is the brain's own folder, for the few tools that need to know it.
 *
 * A package-level value rather than a field on each tool, because it is one
 * value for the life of the program and threading it through every tool that
 * writes a file would be five constructors changed to carry a constant.
 *
 * It is where the previous version of anything overwritten is kept — inside
 * the brain's folder rather than beside the original, since a .bak next to
 * somebody's source file turns up in their editor and their git status and is
 * one more thing to clean up after an assistant.
 */
var Root string

/*
 * someArgsOf is argsOf for a tool whose every argument may be left out: a
 * call with nothing is a call, and one that cannot be read is still said.
 *
 * Eleven tools used to drop the error instead (found 14.12.2026 by calling
 * every tool with arguments of the wrong kind): asked to switch a setting
 * with a number where its name goes, the assistant read the settings out
 * as if that had been the question, and three of them went to the mail
 * server and the calendar server with a call they could not read. The
 * model was never told its call meant nothing.
 */
func someArgsOf(raw json.RawMessage, v any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}

	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("those arguments could not be read: %w", err)
	}

	return nil
}
