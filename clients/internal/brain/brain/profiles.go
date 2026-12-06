package brain

import (
	"fmt"

	"pn-scripts-assistant/internal/brain/profiles"
	"pn-scripts-assistant/internal/brain/skills"
)

/*
 * What the assistant is used for (1.6.0, package profiles): several
 * profiles at once, each offering its pack skills first and switching on
 * its groups of tools. Chosen on the Profiles page, on the System page and
 * at the first run, in the window at this computer only, like the switches
 * of the groups themselves; never from a conversation.
 */

// ProfileState is what the pages are told.
type ProfileState struct {
	Chosen    []string           `json:"chosen"`
	Answered  bool               `json:"answered"`
	Catalogue profiles.Catalogue `json:"catalogue"`
}

// ProfilesNow is the choice as it stands, with everything there is to choose.
func (b *Brain) ProfilesNow() ProfileState {
	b.mu.Lock()
	chosen := append([]string{}, b.Cfg.Profiles...)
	answered := b.Cfg.ProfilesChosen
	b.mu.Unlock()

	return ProfileState{Chosen: chosen, Answered: answered, Catalogue: profiles.Read()}
}

/*
 * SetProfiles keeps a new choice of profiles, saves it, and applies it at
 * once: the next turn is offered the groups and skills it gives, without a
 * restart. Keys it does not know are refused, so a page out of step with
 * the program cannot switch on something nobody meant. An empty choice is
 * an answer too ("later"): the first-run question is not asked again.
 */
func (b *Brain) SetProfiles(keys []string) error {
	for _, k := range keys {
		if !profiles.Known(k) {
			return fmt.Errorf("there is no profile called %q", k)
		}
	}

	chosen := profiles.Normalise(keys)

	b.mu.Lock()

	before, beforeAnswered := b.Cfg.Profiles, b.Cfg.ProfilesChosen
	b.Cfg.Profiles, b.Cfg.ProfilesChosen = chosen, true
	err := b.Cfg.Save(b.Root)

	if err != nil {
		b.Cfg.Profiles, b.Cfg.ProfilesChosen = before, beforeAnswered
	}

	now := extrasOn(b.Cfg)
	kept := append([]string(nil), b.Cfg.Profiles...)

	b.mu.Unlock()

	if err != nil {
		return fmt.Errorf("that could not be saved: %w", err)
	}

	if b.Agent != nil && b.Agent.Registry != nil {
		b.Agent.Registry.ApplyExtras(now)
	}

	b.preferProfileSkills(kept)

	return nil
}

/*
 * preferProfileSkills works out which skills the chosen profiles offer
 * first, by the name each is asked for (a pack folder and its skill's name
 * can differ). Everything chosen prefers nothing over anything else.
 */
func (b *Brain) preferProfileSkills(keys []string) {
	want := map[string]bool{}

	if len(keys) == 1 && keys[0] == profiles.All {
		b.preferred.Store(&want)

		return
	}

	folders := map[string]bool{}
	for _, f := range profiles.Skills(keys) {
		folders[f] = true
	}

	if len(folders) > 0 {
		pack, err := skills.Pack()
		if err != nil {
			b.Log.Warn("the skills of the chosen profiles could not be read", "error", err)
		}

		for _, s := range pack {
			if folders[s.Folder] {
				want[s.Name] = true
			}
		}
	}

	b.preferred.Store(&want)
}

// preferredSkill is whether a skill is one the chosen profiles offer first.
func (b *Brain) preferredSkill(name string) bool {
	m := b.preferred.Load()

	return m != nil && (*m)[name]
}
