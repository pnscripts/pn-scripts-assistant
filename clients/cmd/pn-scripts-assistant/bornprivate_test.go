package main

import (
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Which default a brain with no settings file is read with (ADR 0011): one
 * made by this release is private; one that was here before, and has never
 * had its meaning written into a file, is as open as it was read until now.
 * The steps are the ones openDB takes, in its order.
 */
func TestABrainWithNoSettingsFileIsReadAsItsReleaseReadIt(t *testing.T) {
	for _, key := range []string{"BRAIN_PRIVACY", "BRAIN_PROFILE_TO_HOSTED"} {
		t.Setenv(key, "")
	}

	privacyOf := func(root string) string {
		cfg, err := config.Load(root)
		if err != nil {
			t.Fatal(err)
		}

		return cfg.Privacy
	}

	start := func(root string) *store.DB {
		database := filepath.Join(root, "brain.sqlite")

		existed, err := sayANewBrainIsNew(root, database)
		if err != nil {
			t.Fatal(err)
		}

		db, err := store.Open(database)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { db.Close() })

		if existed {
			sayWhenTheBrainIsFrom(db, root)
		}

		return db
	}

	// Made now: private, on this start and on every later one, whatever
	// is done once in it meanwhile.
	fresh := t.TempDir()

	db := start(fresh)

	if got := privacyOf(fresh); got != "private" {
		t.Errorf("a brain made now reads as %q", got)
	}

	if err := db.MarkChore("something this release did once"); err != nil {
		t.Fatal(err)
	}

	start(fresh)

	if got := privacyOf(fresh); got != "private" {
		t.Errorf("a brain made by this release reads as %q on its second start", got)
	}

	if got := config.Born(fresh); got != config.BornNew {
		t.Errorf("a brain made by this release is said to be %q", got)
	}

	/*
	 * A first start that ended between the word and the database, or
	 * right after the database was made: the next start still finds a new
	 * brain. Marked after the database, it was taken for an older one.
	 */
	cut := t.TempDir()

	if _, err := sayANewBrainIsNew(cut, filepath.Join(cut, "brain.sqlite")); err != nil {
		t.Fatal(err)
	}

	if got := privacyOf(cut); got != "private" {
		t.Errorf("a first start cut short before the database: %q", got)
	}

	early, err := store.Open(filepath.Join(cut, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	early.Close()

	start(cut)

	if got := privacyOf(cut); got != "private" {
		t.Errorf("a first start cut short after the database: %q", got)
	}

	/*
	 * Somebody starts over in an older brain's folder by taking its
	 * database away: what is made now is a new brain, whatever word the
	 * old one left.
	 */
	over := t.TempDir()

	if err := config.WriteBorn(over, config.BornBeforeOpened); err != nil {
		t.Fatal(err)
	}

	start(over)

	if got := config.Born(over); got != config.BornNew {
		t.Errorf("a brain made now in an older brain's folder is said to be %q", got)
	}

	// A new brain whose word cannot be written is not made.
	if os.Getuid() != 0 {
		closed := t.TempDir()

		if err := os.Chmod(closed, 0o500); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { os.Chmod(closed, 0o700) })

		if _, err := sayANewBrainIsNew(closed, filepath.Join(closed, "brain.sqlite")); err == nil {
			t.Error("a new brain that cannot be said to be new is started all the same")
		}
	}

	// Here before, with no file and nothing an earlier release marked:
	// open, as it was, on every start.
	old := t.TempDir()

	made, err := store.Open(filepath.Join(old, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	made.Close()

	for n := 1; n <= 2; n++ {
		late := start(old)

		if got := privacyOf(old); got != "open" {
			t.Errorf("start %d: a brain from before with no settings file reads as %q", n, got)
		}

		if got := config.Born(old); got != config.BornBefore {
			t.Errorf("start %d: it is said to be %q", n, got)
		}

		// What this release does once does not change when it is from.
		if err := late.MarkChore("something this release did once"); err != nil {
			t.Fatal(err)
		}
	}

	// Here before, and a release that left a mark of its own had run it.
	ran := t.TempDir()

	made, err = store.Open(filepath.Join(ran, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	if err := made.MarkChore("something an earlier release did once"); err != nil {
		t.Fatal(err)
	}

	made.Close()

	start(ran)

	if got := config.Born(ran); got != config.BornBeforeOpened {
		t.Errorf("a brain an earlier release had marked is said to be %q", got)
	}
}
