package main

import (
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Which default a brain with no settings file is read with (ADR 0011): one
 * made by this release is private; one that was here before, and has never
 * had its meaning written into a file, is as open as it was read until now.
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

	open := func(root string) *store.DB {
		db, err := store.Open(filepath.Join(root, "brain.sqlite"))
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { db.Close() })

		return db
	}

	// Made now: private, on this start and on every later one.
	fresh := t.TempDir()

	if err := noteWhenTheBrainIsFrom(open(fresh), fresh, false); err != nil {
		t.Fatal(err)
	}

	if got := privacyOf(fresh); got != "private" {
		t.Errorf("a brain made now reads as %q", got)
	}

	if err := noteWhenTheBrainIsFrom(open(fresh), fresh, true); err != nil {
		t.Fatal(err)
	}

	if got := privacyOf(fresh); got != "private" {
		t.Errorf("a brain made by this release reads as %q on its second start", got)
	}

	// Here before, with no file: open, as it was, on every start.
	old := t.TempDir()

	for start := 1; start <= 2; start++ {
		if err := noteWhenTheBrainIsFrom(open(old), old, true); err != nil {
			t.Fatal(err)
		}

		if got := privacyOf(old); got != "open" {
			t.Errorf("start %d: a brain from before with no settings file reads as %q", start, got)
		}
	}

	// Here before, and a release that left a mark of its own had run it:
	// that is told too, and stays told on later starts, when this
	// release's own marks are in the database as well.
	ran := t.TempDir()

	db := open(ran)
	if err := db.MarkChore("something an earlier release did once"); err != nil {
		t.Fatal(err)
	}

	for start := 1; start <= 2; start++ {
		if err := noteWhenTheBrainIsFrom(open(ran), ran, true); err != nil {
			t.Fatal(err)
		}

		if done, _ := db.ChoreDone(ranOpened); !done {
			t.Errorf("start %d: it is not remembered that an earlier release ran this brain", start)
		}
	}

	// And one no release had marked is not said to have been.
	if done, _ := open(old).ChoreDone(ranOpened); done {
		t.Error("a brain nothing had marked is said to have run under an earlier release")
	}

	// A brain made by this release never becomes one from before, whatever
	// is done once in it later.
	if err := open(fresh).MarkChore("something this release did once"); err != nil {
		t.Fatal(err)
	}

	if err := noteWhenTheBrainIsFrom(open(fresh), fresh, true); err != nil {
		t.Fatal(err)
	}

	if got := privacyOf(fresh); got != "private" {
		t.Errorf("a brain made by this release reads as %q after a later start", got)
	}
}
