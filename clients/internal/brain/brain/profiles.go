package brain

import (
	"fmt"

	"pn-scripts-assistant/internal/brain/config"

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

	_, err := b.changeConfigLocked(func(cfg *config.Config) error {
		cfg.Profiles, cfg.ProfilesChosen = chosen, true

		return nil
	})

	// Applied under the lock, like SetExtra: the registry and the preferred
	// skills always say what the settings say.
	if err == nil {
		if b.Agent != nil && b.Agent.Registry != nil {
			b.Agent.Registry.ApplyExtras(b.extrasNow(extrasOn(b.Cfg)))
		}

		b.preferProfileSkills(b.Cfg.Profiles)
	}

	b.mu.Unlock()

	if err != nil {
		return fmt.Errorf("that could not be saved: %w", err)
	}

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

/*
 * ChangeConfig changes settings by one function, saves them and keeps them,
 * all under the lock SetExtra and SetProfiles take. A page that copied the
 * settings, changed one and wrote the copy back could otherwise put back the
 * profiles and switches of a moment before (a note of the review of 1.6.0):
 * a group just switched off by hand would come back on at the next start.
 * Nothing is kept when saving fails.
 *
 * Since 1.6.0 this is the only way the brain's settings are written while
 * it runs (TestOnlyChangeConfigWritesTheSettings): no other code assigns to
 * b.Cfg or saves it. Two writers at once also shared the file's temporary
 * name, so one of them failed to save at all.
 *
 * The function must not take b.mu (it is held) and must replace a list
 * rather than change it in place: the copy it is given shares its lists
 * with the settings in use until the save has succeeded.
 */
func (b *Brain) ChangeConfig(change func(*config.Config)) (config.Config, error) {
	return b.ChangeConfigChecked(func(cfg *config.Config) error {
		change(cfg)

		return nil
	})
}

// Settings is a copy of the settings in use, read under the lock.
func (b *Brain) Settings() config.Config {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.Cfg
}

/*
 * ChangeConfigChecked is ChangeConfig for a change that may turn out not to
 * be wanted once the settings are read under the lock: when the function
 * returns an error, nothing is saved or kept and that error is returned.
 */
func (b *Brain) ChangeConfigChecked(change func(*config.Config) error) (config.Config, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.changeConfigLocked(change)
}

/*
 * ChangeConfigForThisRun is ChangeConfig for something that has already
 * happened and must be believed for the rest of this run even when it
 * cannot be written down (the memories re-embedded, the model in use, what
 * the first conversation settled): the change is kept in memory and the
 * error of the save is returned.
 */
func (b *Brain) ChangeConfigForThisRun(change func(*config.Config)) (config.Config, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	cfg := b.Cfg
	change(&cfg)

	err := cfg.Save(b.Root)

	b.takeConfig(cfg)

	return cfg, err
}

/*
 * changeConfigLocked is the one place b.Cfg is changed and saved; the
 * caller holds b.mu. Nothing is kept when the change refuses or the save
 * fails.
 */
func (b *Brain) changeConfigLocked(change func(*config.Config) error) (config.Config, error) {
	cfg := b.Cfg

	if err := change(&cfg); err != nil {
		return b.Cfg, err
	}

	if err := cfg.Save(b.Root); err != nil {
		return b.Cfg, err
	}

	b.takeConfig(cfg)

	return cfg, nil
}

/*
 * takeConfig keeps changed settings, field by field (config.TakeChanges),
 * so a reader of one field that does not hold the lock is not written over
 * by a change to another. quietMu is taken as well, because QuietHours
 * reads its field under that lock alone (b.mu, then quietMu: nothing
 * holding quietMu takes b.mu). The caller holds b.mu.
 */
func (b *Brain) takeConfig(cfg config.Config) {
	b.quietMu.Lock()
	b.Cfg.TakeChanges(cfg)
	b.quietMu.Unlock()
}
