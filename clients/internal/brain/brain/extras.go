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

	ran, first, err := b.DB.ToolsRunBeforeOnce(keptTheGroupsInUse, names)
	if err != nil {
		b.Log.Warn("could not see which groups of tools were already used", "error", err)

		return
	}

	if !first {
		return
	}

	var keep []string

	for _, e := range tools.Extras() {
		for _, name := range e.Tools {
			if ran[name] && !tools.Listed(b.Cfg.Extras, e.ID) {
				keep = append(keep, e.ID)

				break
			}
		}
	}

	for _, id := range keep {
		if err := b.SetExtra(id, true); err != nil {
			b.Log.Warn("a group of tools already used could not be kept on", "group", id, "error", err)

			continue
		}

		b.Log.Info("a group of tools used before this version stays switched on", "group", id)
	}
}

// ToolUse is the local count of calls by tool. See store.CountToolUse.
func (b *Brain) ToolUse() ([]store.ToolUsed, error) {
	if b.DB == nil {
		return nil, nil
	}

	return b.DB.ToolUse()
}
