package brain

import (
	"fmt"
	"sort"
	"strings"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/profiles"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The groups of tools that are off until asked for, and the counts that say
 * which of them anybody uses. See tools.Extras for why.
 */

// ExtraState is one group as Settings shows it.
type ExtraState struct {
	ID    string   `json:"id"`
	On    bool     `json:"on"`
	Tools []string `json:"tools"`

	// ByHand is the person's own switch: "on", "off", or empty when the
	// group follows the profiles (1.6.0).
	ByHand string `json:"by_hand,omitempty"`

	// From are the chosen profiles that would switch it on.
	From []string `json:"from,omitempty"`

	// ByOffice is a group the person's office switched off (2.0.0): off
	// whatever is chosen here, until the office says otherwise.
	ByOffice bool `json:"by_office,omitempty"`
}

// ExtrasNow is every group and whether it is on.
func (b *Brain) ExtrasNow() []ExtraState {
	b.mu.Lock()
	cfg := b.Cfg
	b.mu.Unlock()

	on := b.extrasNow(extrasOn(cfg))
	office := b.officeGroupsOff()
	out := []ExtraState{}

	for _, e := range tools.Extras() {
		state := ExtraState{ID: e.ID, On: tools.Listed(on, e.ID), Tools: e.Tools,
			From: profiles.GrantedBy(cfg.Profiles, e.ID), ByOffice: tools.Listed(office, e.ID)}

		// Off first: profiles.On lets off win where a file names both.
		switch {
		case tools.Listed(cfg.ExtrasOff, e.ID):
			state.ByHand = "off"
		case tools.Listed(cfg.Extras, e.ID):
			state.ByHand = "on"
		}

		out = append(out, state)
	}

	return out
}

/*
 * extrasOn is which groups of tools are on for a configuration: what its
 * profiles switch on and what was switched on by hand, less what was
 * switched off by hand (see profiles.On). The one place this is decided;
 * the registry is told the result, and every path to a tool asks the
 * registry, so a group that is off is refused exactly as in 1.5.0.
 */
func extrasOn(cfg config.Config) []string {
	return profiles.On(cfg.Profiles, cfg.Extras, cfg.ExtrasOff)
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

	/*
	 * Written down as the person's own decision (1.6.0): on in Extras, off
	 * in ExtrasOff, never both. Both win over the profiles. Off is always
	 * written down, so a group switched off here stays off whatever profile
	 * is chosen later, "everything" included. On is written down only when
	 * no chosen profile gives the group: switching on what the profiles
	 * already give is the way back to following them.
	 */
	kept := without(b.Cfg.Extras, id)
	off := without(b.Cfg.ExtrasOff, id)
	given := tools.Listed(profiles.Extras(b.Cfg.Profiles), id)

	switch {
	case !on:
		off = append(off, id)
	case !given:
		kept = append(kept, id)
	}

	sort.Strings(kept)
	sort.Strings(off)

	_, err := b.changeConfigLocked(func(cfg *config.Config) error {
		cfg.Extras, cfg.ExtrasOff = kept, off

		return nil
	})

	/*
	 * Applied before the lock is let go: two switches pressed at once
	 * must leave the registry as the settings say, not as whichever
	 * finished last (a note of the review of 1.6.0).
	 */
	if err == nil && b.Agent != nil && b.Agent.Registry != nil {
		b.Agent.Registry.ApplyExtras(b.extrasNow(extrasOn(b.Cfg)))
	}

	b.mu.Unlock()

	if err != nil {
		return fmt.Errorf("that could not be saved: %w", err)
	}

	b.officeSetting("tools", fmt.Sprintf("The group of tools %q was switched %s", id, map[bool]string{true: "on", false: "off"}[on]))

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

		if !used || tools.Listed(b.Cfg.Extras, e.ID) || tools.Listed(b.Cfg.ExtrasOff, e.ID) {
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

// without is a list of groups less one, and less anything that is not a
// group (a file edited by hand).
func without(list []string, id string) []string {
	out := make([]string, 0, len(list)+1)

	for _, each := range list {
		if each != id && tools.IsExtra(each) {
			out = append(out, each)
		}
	}

	return out
}
