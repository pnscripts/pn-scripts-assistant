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
