package brain

import (
	"fmt"
	"sort"
	"strings"

	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The groups of tools that are off until asked for, and the counts that say
 * which of them anybody uses. See tools.Extras for why.
 */

// ExtraState is one group as Settings shows it.
type ExtraState struct {
	ID      string   `json:"id"`
	On      bool     `json:"on"`
	Tools   []string `json:"tools"`
	Leaving bool     `json:"leaving"`
}

// ExtrasNow is every group and whether it is on.
func (b *Brain) ExtrasNow() []ExtraState {
	b.mu.Lock()
	on := append([]string(nil), b.Cfg.Extras...)
	b.mu.Unlock()

	out := []ExtraState{}

	for _, e := range tools.Extras() {
		out = append(out, ExtraState{ID: e.ID, On: tools.Listed(on, e.ID), Tools: e.Tools, Leaving: e.Leaving})
	}

	return out
}

/*
 * SetExtra switches one group on or off, saves that, and applies it to the
 * tools at once: the next turn is offered them, or is not.
 *
 * Reached from the Settings page only. No tool calls this, by design: what
 * a group like "computer" lets the assistant do is decided by the person at
 * the computer and never by a sentence in a conversation.
 */
func (b *Brain) SetExtra(id string, on bool) error {
	id = strings.ToLower(strings.TrimSpace(id))

	if !tools.IsExtra(id) {
		return fmt.Errorf("there is no group of tools called %q", id)
	}

	b.mu.Lock()

	kept := make([]string, 0, len(b.Cfg.Extras)+1)

	for _, each := range b.Cfg.Extras {
		if each != id && tools.IsExtra(each) {
			kept = append(kept, each)
		}
	}

	if on {
		kept = append(kept, id)
	}

	sort.Strings(kept)

	before := b.Cfg.Extras
	b.Cfg.Extras = kept
	err := b.Cfg.Save(b.Root)

	if err != nil {
		b.Cfg.Extras = before
	}

	now := append([]string(nil), b.Cfg.Extras...)

	b.mu.Unlock()

	if err != nil {
		return fmt.Errorf("that could not be saved: %w", err)
	}

	if b.Agent != nil && b.Agent.Registry != nil {
		b.Agent.Registry.ApplyExtras(now)
	}

	return nil
}

// keptTheGroupsInUse names the one-time step below in the brain's chores.
const keptTheGroupsInUse = "1.5.0: groups of tools already used stay switched on"

/*
 * keepTheGroupsAlreadyUsed switches on, once per brain, every group this
 * brain was ever asked to use a tool of, so that upgrading to 1.5.0 takes
 * nothing away from somebody who relied on it. Read from the two records
 * every version kept; a new brain has neither and starts with all of them
 * off.
 */
func (b *Brain) keepTheGroupsAlreadyUsed() {
	if b.DB == nil || b.Agent == nil || b.Agent.Registry == nil {
		return
	}

	var names []string

	for _, e := range tools.Extras() {
		names = append(names, e.Tools...)
	}

	done, err := b.DB.ChoreDone(keptTheGroupsInUse)
	if err != nil {
		b.Log.Warn("could not see whether the groups of tools already used were kept", "error", err)

		return
	}

	if done {
		return
	}

	ran, err := b.DB.ToolsRunBefore(names)
	if err != nil {
		b.Log.Warn("could not see which groups of tools were already used", "error", err)

		return
	}

	for _, e := range tools.Extras() {
		used := false

		for _, name := range e.Tools {
			used = used || ran[name]
		}

		if !used || tools.Listed(b.Cfg.Extras, e.ID) {
			continue
		}

		/*
		 * Not saved, so not done: the step is left for the next start,
		 * which asks the record again. Marking it done here would leave
		 * somebody's group off for good over a settings file that could
		 * not be written once (a note of the review of 1.5.0).
		 */
		if err := b.SetExtra(e.ID, true); err != nil {
			b.Log.Warn("a group of tools already used could not be kept on; it is tried again at the next start",
				"group", e.ID, "error", err)

			return
		}

		b.Log.Info("a group of tools used before this version stays switched on", "group", e.ID)
	}

	if err := b.DB.MarkChore(keptTheGroupsInUse); err != nil {
		b.Log.Warn("could not write down that the groups already used were kept", "error", err)
	}
}

// ToolUse is the local count of calls by tool. See store.CountToolUse.
func (b *Brain) ToolUse() ([]store.ToolUsed, error) {
	if b.DB == nil {
		return nil, nil
	}

	return b.DB.ToolUse()
}
