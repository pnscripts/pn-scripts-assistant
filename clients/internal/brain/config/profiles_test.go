package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The profiles, whether they were chosen, and the groups switched off by
// hand survive a restart, and emptying a list empties it (1.6.0).
func TestProfilesAndSwitchesOffAreRemembered(t *testing.T) {
	root := t.TempDir()

	cfg := Default()

	if len(cfg.Profiles) != 0 || cfg.ProfilesChosen || len(cfg.ExtrasOff) != 0 {
		t.Fatalf("a fresh brain has profiles %v (chosen %v), off by hand %v", cfg.Profiles, cfg.ProfilesChosen, cfg.ExtrasOff)
	}

	cfg.Profiles = []string{"office", "smallbiz"}
	cfg.ProfilesChosen = true
	cfg.ExtrasOff = []string{"books"}

	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	back, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(back.Profiles, []string{"office", "smallbiz"}) || !back.ProfilesChosen || !reflect.DeepEqual(back.ExtrasOff, []string{"books"}) {
		t.Fatalf("came back as %v, %v, %v", back.Profiles, back.ProfilesChosen, back.ExtrasOff)
	}

	back.Profiles = nil
	back.ExtrasOff = nil

	if err := back.Save(root); err != nil {
		t.Fatal(err)
	}

	again, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if len(again.Profiles) != 0 || len(again.ExtrasOff) != 0 || !again.ProfilesChosen {
		t.Errorf("emptied lists came back as %v, %v (chosen %v)", again.Profiles, again.ExtrasOff, again.ProfilesChosen)
	}
}

/*
 * A settings file from 1.5.0 has no profiles: nothing chosen, nothing
 * given, its groups on by hand as they were. A file that names one profile
 * the older way, or with an older word, is read as the list it means.
 */
func TestOlderSettingsAreReadAsTheProfilesTheyMeant(t *testing.T) {
	cases := []struct {
		file   string
		want   []string
		chosen bool
		extras []string
	}{
		{"BRAIN_EXTRAS=books,computer\n", nil, false, []string{"books", "computer"}},
		{"BRAIN_PROFILE=office\n", []string{"office"}, true, nil},
		{"BRAIN_PROFILE=Everything\n", []string{"all"}, true, nil},
		{"BRAIN_PROFILE=programmer\n", []string{"developer"}, true, nil},
		{"BRAIN_PROFILE=no-such-thing\n", []string{}, false, nil},
		{"BRAIN_PROFILES=home, Programmer ,office,office\nBRAIN_PROFILES_CHOSEN=yes\n", []string{"office", "developer", "home"}, true, nil},
		{"BRAIN_PROFILE=office\nBRAIN_PROFILES=developer\nBRAIN_PROFILES_CHOSEN=yes\n", []string{"developer"}, true, nil},
	}

	for _, c := range cases {
		root := t.TempDir()

		if err := os.WriteFile(filepath.Join(root, FileName), []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}

		cfg, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}

		if len(cfg.Profiles) != len(c.want) || (len(c.want) > 0 && !reflect.DeepEqual(cfg.Profiles, c.want)) {
			t.Errorf("%q: profiles %v, want %v", c.file, cfg.Profiles, c.want)
		}

		if cfg.ProfilesChosen != c.chosen {
			t.Errorf("%q: chosen %v, want %v", c.file, cfg.ProfilesChosen, c.chosen)
		}

		if !reflect.DeepEqual(cfg.Extras, c.extras) {
			t.Errorf("%q: on by hand %v, want %v", c.file, cfg.Extras, c.extras)
		}
	}
}

/*
 * The first run's steps 2 and 3 after setup (73CM, FirstRun): the setup
 * window asks step 1, and the program's guide goes on at the step written
 * here until it is finished. Kept across a save, cleared by writing 0.
 */
func TestTheGuideGoesOnWhereSetupLeftIt(t *testing.T) {
	root := t.TempDir()

	cfg := Default()

	if cfg.FirstRunFrom != 0 {
		t.Fatalf("a fresh brain goes on with its guide at step %d", cfg.FirstRunFrom)
	}

	cfg.FirstRunFrom = 2

	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	back, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if back.FirstRunFrom != 2 {
		t.Fatalf("came back at step %d", back.FirstRunFrom)
	}

	back.FirstRunFrom = 0

	if err := back.Save(root); err != nil {
		t.Fatal(err)
	}

	if again, _ := Load(root); again.FirstRunFrom != 0 {
		t.Fatalf("a finished guide came back at step %d", again.FirstRunFrom)
	}

	// Only the guide's later steps: anything else is read as nothing.
	for _, v := range []string{"1", "4", "x", "-2"} {
		if got := firstRunStep(v); got != 0 {
			t.Errorf("%q was read as step %d", v, got)
		}
	}
}
