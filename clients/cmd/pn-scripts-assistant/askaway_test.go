package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/paths"
)

/*
 * Review 20.2: the brain's drive is away and the same brain is elsewhere,
 * and the person says the place is gone. As in the waiting window, only
 * the note of the drive is let go of: no new, empty brain is noted at
 * once (the drive back before the next start would have opened that
 * empty one by its note), and the program is not started again on it.
 */
func TestTheDriveAwayAskLetsGoOfTheNoteOnly(t *testing.T) {
	home := moveHome(t)

	r, err := paths.Create(filepath.Join(home, "Brain"))
	if err != nil {
		t.Fatal(err)
	}

	paths.Remember(r)

	restarted := 0
	was := startAgainSelf
	startAgainSelf = func() error { restarted++; return nil }
	t.Cleanup(func() { startAgainSelf = was })

	err = afterAsk(finder.WhyDriveAwayCopyElsewhere, "", true)
	if !errors.Is(err, errNothingMore) {
		t.Errorf("afterAsk: %v, want the program to end", err)
	}

	if at, ok := paths.LastKnown(); ok {
		t.Errorf("the note names %s, want no note (only let go of)", at)
	}

	if restarted != 0 {
		t.Errorf("started again %d times, want none", restarted)
	}

	ix := finder.LoadIndex()
	if len(ix.Opened) != 0 {
		t.Errorf("the brains opened before are still waited for: %+v", ix.Opened)
	}

	// The terminal says the same ways out.
	text := askText(&paths.AskError{Why: finder.WhyDriveAwayCopyElsewhere})
	if !strings.Contains(text, "pn-scripts-assistant start-again") || strings.Contains(text, "where --new") {
		t.Errorf("the terminal offers other ways out:\n%s", text)
	}

	// Any other ask: a new brain, as before, and started again on it.
	paths.Remember(r)

	if err := afterAsk("more than one brain", "", true); err != nil {
		t.Fatal(err)
	}

	if at, ok := paths.LastKnown(); !ok || at == r.Path {
		t.Errorf("another ask's new brain: the note names %q", at)
	}

	if restarted != 1 {
		t.Errorf("another ask's new brain was started %d times, want once", restarted)
	}
}
