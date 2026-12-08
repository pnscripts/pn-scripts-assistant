package permits

import (
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/risk"
)

/*
 * „Само за важното“ (1.6.0, ADR 0009): known, and decided here exactly like
 * "granted". What it lets through on top (a change that can be put back) is
 * decided by the loop, which sees the call's arguments; any other path that
 * asks this book reads it as the stricter "granted", which only asks more.
 */
func TestOnlyWhatMattersIsKnownAndDecidedLikeGranted(t *testing.T) {
	if !Known(OnlyWhatMatters) || OnlyWhatMatters != "important" {
		t.Fatalf("important is not a freedom this program has: %q", OnlyWhatMatters)
	}

	b, _ := Load(t.TempDir())

	if got := b.Decide("", "write_calendar", true, OnlyWhatMatters); got != Ask {
		t.Errorf("a change nothing allowed ran under important: %v", got)
	}

	if got := b.Decide("", "list_directory", false, OnlyWhatMatters); got != Allow {
		t.Errorf("a read was asked under important: %v", got)
	}

	if err := b.Remember("write_calendar", Allow, "always"); err != nil {
		t.Fatal(err)
	}

	if got := b.Decide("", "write_calendar", true, OnlyWhatMatters); got != Allow {
		t.Errorf("a standing yes was not honoured under important: %v", got)
	}

	if got := b.DecideAt("", "write_calendar", true, OnlyWhatMatters, risk.Critical); got != Ask {
		t.Errorf("a critical call went through a grant under important: %v", got)
	}

	if err := b.Remember("write_calendar", Refuse, "never"); err != nil {
		t.Fatal(err)
	}

	if got := b.Decide("", "write_calendar", true, OnlyWhatMatters); got != Refuse {
		t.Errorf("a refusal did not win under important: %v", got)
	}

	if m := Means(OnlyWhatMatters); !strings.Contains(m, "earlier version is kept") {
		t.Errorf("important is described as %q", m)
	}
}
