package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * Private by default (1.6.0, ADR 0011).
 *
 * A new brain keeps everything on this computer: the model is the local
 * one, nothing of the profile goes to a hosted model, the web is off. A
 * brain that was here before keeps exactly what its settings file meant
 * when it was written, in both directions: one that said open stays open,
 * one that said nothing at a time when nothing meant open stays open, and
 * one that said private stays private. Nothing about what leaves the
 * computer is changed by an upgrade.
 */

func noPrivacyInTheEnvironment(t *testing.T) {
	t.Helper()

	for _, key := range []string{"BRAIN_PRIVACY", "BRAIN_PROFILE_TO_HOSTED", "BRAIN_LOOK_ONLINE", "BRAIN_FREEDOM", "BRAIN_CONFINE"} {
		t.Setenv(key, "")
	}
}

func TestANewBrainIsPrivate(t *testing.T) {
	noPrivacyInTheEnvironment(t)

	d := Default()

	if d.Privacy != "private" || d.ProfileToHosted {
		t.Errorf("a new brain starts with privacy %q and the profile to a hosted model %v; want private and false",
			d.Privacy, d.ProfileToHosted)
	}

	// Looking up its own updates and the list of models carries nothing of
	// the person's and is its own switch: still on.
	if !d.LookOnline {
		t.Error("a new brain may no longer look up its own updates; that is a separate switch and stays on")
	}

	root := t.TempDir()

	cfg, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if !cfg.New || cfg.Privacy != "private" || cfg.ProfileToHosted {
		t.Fatalf("no settings file: new %v, privacy %q, profile %v", cfg.New, cfg.Privacy, cfg.ProfileToHosted)
	}

	if err := cfg.Save(root); err != nil {
		t.Fatal(err)
	}

	again, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if again.Privacy != "private" || again.ProfileToHosted {
		t.Errorf("a new brain read back as privacy %q, profile %v", again.Privacy, again.ProfileToHosted)
	}

	raw, _ := os.ReadFile(filepath.Join(root, FileName))
	if !strings.Contains(string(raw), PrivateByDefaultKey+"=1") {
		t.Errorf("a saved file does not say it was written with private as the default:\n%s", raw)
	}
}

// What an older file said, in so many words, is what it still says.
func TestAnUpgradedBrainKeepsWhatItsFileSaysMayLeave(t *testing.T) {
	noPrivacyInTheEnvironment(t)

	for _, tc := range []struct {
		name, file, privacy string
		profile             bool
	}{
		{"open with the profile, as 1.5 saved it",
			OpenedKey + "=1\nBRAIN_FREEDOM_CHOSEN=1\nBRAIN_FREEDOM=granted\nBRAIN_PRIVACY=open\nBRAIN_PROFILE_TO_HOSTED=1\n", "open", true},
		{"open without the profile",
			OpenedKey + "=1\nBRAIN_PRIVACY=open\nBRAIN_PROFILE_TO_HOSTED=0\n", "open", false},
		{"research",
			OpenedKey + "=1\nBRAIN_PRIVACY=research\nBRAIN_PROFILE_TO_HOSTED=1\n", "research", true},
		{"private, chosen",
			OpenedKey + "=1\nBRAIN_PRIVACY=private\nBRAIN_PROFILE_TO_HOSTED=0\n", "private", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, path := writeConf(t, tc.file)

			for round := 1; round <= 2; round++ {
				got, err := Load(root)
				if err != nil {
					t.Fatal(err)
				}

				if got.Privacy != tc.privacy || got.ProfileToHosted != tc.profile {
					t.Fatalf("load %d: privacy %q, profile %v; want %q, %v",
						round, got.Privacy, got.ProfileToHosted, tc.privacy, tc.profile)
				}
			}

			raw, _ := os.ReadFile(path)
			if !strings.Contains(string(raw), PrivateByDefaultKey+"=1") {
				t.Errorf("the file was not marked as weighed:\n%s", raw)
			}
		})
	}
}

/*
 * A file from 1.5 and before that has no privacy line meant open: that was
 * the default it was read with (setup wrote such files whenever nobody
 * touched the privacy step). It still means open, and now says so.
 */
func TestAnUpgradedBrainThatNeverSaidStaysAsOpenAsItWas(t *testing.T) {
	noPrivacyInTheEnvironment(t)

	for _, file := range []string{
		"# mine\n" + OpenedKey + "=1\nBRAIN_FREEDOM_CHOSEN=0\nBRAIN_NAME=Ada\nMAIL_PASSWORD=s3cret\n",
		OpenedKey + "=1\nBRAIN_PRIVACY=\nBRAIN_PROFILE_TO_HOSTED=\nBRAIN_NAME=Ada\nMAIL_PASSWORD=s3cret\n",
	} {
		root, path := writeConf(t, file)

		got, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}

		if got.Privacy != "open" || !got.ProfileToHosted {
			t.Fatalf("a file with no privacy line became privacy %q, profile %v; it meant open and true\n%s",
				got.Privacy, got.ProfileToHosted, file)
		}

		raw, _ := os.ReadFile(path)

		for _, kept := range []string{"BRAIN_NAME=Ada", "MAIL_PASSWORD=s3cret", OpenedKey + "=1",
			"BRAIN_PRIVACY=open", "BRAIN_PROFILE_TO_HOSTED=1", PrivateByDefaultKey + "=1"} {
			if !strings.Contains(string(raw), kept) {
				t.Errorf("%q is missing after the upgrade:\n%s", kept, raw)
			}
		}

		if strings.Contains(file, "# mine") && !strings.Contains(string(raw), "# mine") {
			t.Errorf("a comment was lost:\n%s", raw)
		}

		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Errorf("the upgrade changed the file's permissions to %v", info.Mode().Perm())
		}

		// Its person then chooses private; the next start leaves that alone.
		got.Privacy, got.ProfileToHosted = "private", false

		if err := got.Save(root); err != nil {
			t.Fatal(err)
		}

		again, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}

		if again.Privacy != "private" || again.ProfileToHosted {
			t.Errorf("a choice made after the upgrade was moved: %q, %v", again.Privacy, again.ProfileToHosted)
		}
	}
}

// A file that cannot be written still reads as what it meant.
func TestAReadOnlyOlderFileStillMeansOpen(t *testing.T) {
	noPrivacyInTheEnvironment(t)

	if os.Getuid() == 0 {
		t.Skip("root writes read-only files")
	}

	root, path := writeConf(t, OpenedKey+"=1\nBRAIN_FREEDOM_CHOSEN=1\nBRAIN_FREEDOM=ask\n")

	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { os.Chmod(root, 0o700) })

	got, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if got.Privacy != "open" || !got.ProfileToHosted {
		t.Errorf("a read-only older file read as privacy %q, profile %v; it meant open and true", got.Privacy, got.ProfileToHosted)
	}
}

/*
 * And the other direction. A file from before ADR 0007 (0.2 and 0.3) was
 * written when the default was private. ADR 0007 opened such a file on
 * upgrade; since 1.6.0 nothing that leaves the computer is widened by an
 * upgrade, so it stays as private as it says, or as it meant by saying
 * nothing.
 */
func TestAFileFromBeforeEverythingWasOpenedStaysPrivate(t *testing.T) {
	noPrivacyInTheEnvironment(t)

	for _, file := range []string{
		"BRAIN_NAME=Ada\nBRAIN_PRIVACY=private\nBRAIN_PROFILE_TO_HOSTED=0\n",
		"BRAIN_NAME=Ada\n",
		"BRAIN_NAME=Ada\nBRAIN_PRIVACY=research\n",
	} {
		root, path := writeConf(t, file)

		want := "private"
		if strings.Contains(file, "research") {
			want = "research"
		}

		for round := 1; round <= 2; round++ {
			got, err := Load(root)
			if err != nil {
				t.Fatal(err)
			}

			if got.Privacy != want || got.ProfileToHosted {
				t.Fatalf("load %d of %q: privacy %q, profile %v; want %s and false", round, file, got.Privacy, got.ProfileToHosted, want)
			}
		}

		raw, _ := os.ReadFile(path)
		if strings.Contains(string(raw), "BRAIN_PRIVACY=open") || strings.Contains(string(raw), "BRAIN_PROFILE_TO_HOSTED=1") {
			t.Errorf("the upgrade wrote something more open into the file:\n%s", raw)
		}
	}
}

// The weighing never writes down what only the environment said.
func TestKeepingWhatMayLeaveDoesNotWriteTheEnvironmentDown(t *testing.T) {
	noPrivacyInTheEnvironment(t)
	t.Setenv("BRAIN_PRIVACY", "research")
	t.Setenv("BRAIN_PROFILE_TO_HOSTED", "0")

	root, path := writeConf(t, OpenedKey+"=1\nBRAIN_NAME=Ada\n")

	got, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if got.Privacy != "research" || got.ProfileToHosted {
		t.Errorf("the environment did not win: %q, %v", got.Privacy, got.ProfileToHosted)
	}

	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "research") || !strings.Contains(string(raw), "BRAIN_PRIVACY=open") ||
		!strings.Contains(string(raw), "BRAIN_PROFILE_TO_HOSTED=1") {
		t.Errorf("the file should say what it meant, open and 1, and nothing from the environment:\n%s", raw)
	}
}

// A word the program does not know reads as private, before and after.
func TestAnUnknownPrivacyWordIsLeftAsItIs(t *testing.T) {
	noPrivacyInTheEnvironment(t)

	root, path := writeConf(t, OpenedKey+"=1\nBRAIN_PRIVACY=opne\n")

	got, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if got.Privacy != "opne" {
		t.Errorf("the word was rewritten to %q", got.Privacy)
	}

	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "BRAIN_PRIVACY=opne") {
		t.Errorf("the line was changed:\n%s", raw)
	}
}

/*
 * The steps of an upgrade are separate rewrites of the file, and a start
 * can end between two of them (the program is killed, the disk is full for
 * one write, a second copy starts at the same moment). A file from before
 * everything was opened, caught after the first step only, carried the mark
 * of an opened file and no privacy line: the next start read that as "an
 * earlier release had it open" and opened a brain that had always been
 * private. The first step writes the mark of this release with its own.
 */
func TestAnUpgradeCutShortDoesNotOpenAPrivateBrain(t *testing.T) {
	noPrivacyInTheEnvironment(t)

	for name, before := range map[string]string{
		"it said nothing":       "BRAIN_NAME=Ada\nBRAIN_FREEDOM=ask\n",
		"it said private":       "BRAIN_NAME=Ada\nBRAIN_PRIVACY=private\n",
		"it said open, no more": "BRAIN_NAME=Ada\nBRAIN_PRIVACY=open\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), FileName)

			if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
				t.Fatal(err)
			}

			// The first step, and then the program is gone.
			if err := openUp(path); err != nil {
				t.Fatal(err)
			}

			cfg, err := LoadFrom(path)
			if err != nil {
				t.Fatal(err)
			}

			want := "private"
			if strings.Contains(before, "BRAIN_PRIVACY=open") {
				want = "open"
			}

			if cfg.Privacy != want {
				t.Errorf("privacy is %q after an upgrade cut short, want %q", cfg.Privacy, want)
			}

			// The profile was never sent from a brain of before; it is
			// not sent now, whatever privacy says.
			if cfg.ProfileToHosted {
				t.Error("the profile goes to a hosted model after an upgrade cut short")
			}

			text, _ := os.ReadFile(path)
			if strings.Contains(string(text), "BRAIN_PROFILE_TO_HOSTED=1") {
				t.Errorf("the file was given the profile line:\n%s", text)
			}
		})
	}
}

/*
 * A brain that was here before 1.6.0 and has no settings file at all (it is
 * run with its settings in the environment, or the file was removed) was
 * read with the defaults of its release, which were open. Its folder says
 * it is from before (a database with no word beside it, or the word), and
 * it keeps that meaning until a file says otherwise.
 */
func TestABrainFromBeforeWithNoSettingsFileStaysAsOpenAsItWas(t *testing.T) {
	noPrivacyInTheEnvironment(t)

	for name, mark := range map[string]func(root string){
		"a database and no word": func(root string) {
			if err := os.WriteFile(filepath.Join(root, "brain.sqlite"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"the word": func(root string) {
			if err := WriteBorn(root, BornBefore); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, FileName)

			mark(root)

			cfg, err := LoadFrom(path)
			if err != nil {
				t.Fatal(err)
			}

			if cfg.Privacy != "open" || !cfg.ProfileToHosted {
				t.Errorf("a brain from before with no settings file reads as %q, %v; it was open, true", cfg.Privacy, cfg.ProfileToHosted)
			}

			// What the environment says still wins.
			t.Setenv("BRAIN_PRIVACY", "private")

			if cfg, _ := LoadFrom(path); cfg.Privacy != "private" {
				t.Errorf("the environment says private and it reads as %q", cfg.Privacy)
			}

			t.Setenv("BRAIN_PRIVACY", "")

			// Saved, the file says it, and is a file of this release.
			if err := cfg.Save(root); err != nil {
				t.Fatal(err)
			}

			text, _ := os.ReadFile(path)
			if !strings.Contains(string(text), "BRAIN_PRIVACY=open") || !strings.Contains(string(text), PrivateByDefaultKey+"=1") {
				t.Errorf("the saved file does not say what the brain meant:\n%s", text)
			}
		})
	}

	// A new brain's folder: private, before its database is there and
	// after, because the word is written first.
	fresh := t.TempDir()

	if cfg, _ := LoadFrom(filepath.Join(fresh, FileName)); cfg.Privacy != "private" || cfg.ProfileToHosted {
		t.Errorf("a new brain reads as %q, %v", cfg.Privacy, cfg.ProfileToHosted)
	}

	if err := WriteBorn(fresh, BornNew); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(fresh, "brain.sqlite"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if cfg, _ := LoadFrom(filepath.Join(fresh, FileName)); cfg.Privacy != "private" || cfg.ProfileToHosted {
		t.Errorf("a brain made by this release reads as %q, %v once its database is there", cfg.Privacy, cfg.ProfileToHosted)
	}

	// The word is written once: a later one does not replace it.
	if err := WriteBorn(fresh, BornBefore); err != nil {
		t.Fatal(err)
	}

	if got := Born(fresh); got != BornNew {
		t.Errorf("the word was replaced: %q", got)
	}

	// And a file that is there is read as itself, whenever the brain is from.
	other := t.TempDir()

	if err := WriteBorn(other, BornBeforeOpened); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(other, FileName), []byte(PrivateByDefaultKey+"=1\n"+OpenedKey+"=1\n"+FreedomChosenKey+"=0\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if cfg, _ := LoadFrom(filepath.Join(other, FileName)); cfg.Privacy != "private" {
		t.Errorf("a file of this release with no privacy line reads as %q", cfg.Privacy)
	}
}

/*
 * A settings file from before 0.4.0 that the releases from 0.4.0 to 1.5
 * never wrote their mark into (its folder let nothing be written): they
 * read it as opened at every start, privacy included. Where one of them is
 * known to have run this brain it is still read so, whether or not it can
 * be written now; where none did (the brain comes straight from before
 * 0.4.0), it is as private as it was written.
 */
func TestAFileNoReleaseCouldMarkIsReadAsTheReleasesBeforeReadIt(t *testing.T) {
	noPrivacyInTheEnvironment(t)

	if os.Getuid() == 0 {
		t.Skip("root writes read-only files")
	}

	for _, ran := range []bool{true, false} {
		for _, writable := range []bool{false, true} {
			root, path := writeConf(t, "BRAIN_NAME=Ada\n")

			word := BornBefore
			if ran {
				word = BornBeforeOpened
			}

			if err := WriteBorn(root, word); err != nil {
				t.Fatal(err)
			}

			if !writable {
				if err := os.Chmod(path, 0o400); err != nil {
					t.Fatal(err)
				}

				if err := os.Chmod(root, 0o500); err != nil {
					t.Fatal(err)
				}

				t.Cleanup(func() { os.Chmod(root, 0o700) })
			}

			want := "private"
			if ran {
				want = "open"
			}

			for start := 1; start <= 2; start++ {
				got, err := Load(root)
				if err != nil {
					t.Fatal(err)
				}

				if got.Privacy != want || got.ProfileToHosted != ran {
					t.Errorf("ran under an opening release %v, writable %v, start %d: read as %q, profile %v; want %q, %v",
						ran, writable, start, got.Privacy, got.ProfileToHosted, want, ran)
				}
			}
		}
	}
}
