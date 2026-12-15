package setup

import (
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/org"
	"pn-scripts-assistant/internal/brain/team"
)

/*
 * One reason, said once (owner 15.12.2026: the Ready page repeated "the web
 * is closed while privacy is private" for about fifteen specialists).
 *
 * Every specialist held back by the same thing is one group: one plain
 * sentence with how many, one action that fixes it, and the names only
 * behind the details. The sentence has a key and numbers, so the page says it
 * in Bulgarian too.
 */
func TestHeldBackSpecialistsAreGroupedByReasonWithOneAction(t *testing.T) {
	machine := here{
		privacy:  llm.ModePrivate,
		godot:    func() bool { return false },
		pictures: func() bool { return true },
	}

	got := canWorkHere(org.BuiltIn(), team.BuiltIn(), jobsThatShip(), machine)

	if got.State != "skip" {
		t.Fatalf("state is %q, want the warning mark: %+v", got.State, got)
	}

	if n := strings.Count(got.Note, "web"); n > 1 {
		t.Errorf("the web reason is said %d times, want once: %q", n, got.Note)
	}

	byKey := map[string]group{}
	for _, g := range got.Groups {
		if _, twice := byKey[g.Key]; twice {
			t.Errorf("reason %q is two groups", g.Key)
		}
		byKey[g.Key] = g
	}

	web, ok := byKey["work.web"]
	if !ok {
		t.Fatalf("no group for the closed web: %+v", got.Groups)
	}

	if web.Count < 2 || web.Count != len(web.Who) {
		t.Errorf("web group counts %d for %d names", web.Count, len(web.Who))
	}

	if web.Action != "leave" {
		t.Errorf("the web group's action is %q, want the What may leave step", web.Action)
	}

	if !strings.Contains(web.Says, "web") || strings.Contains(web.Says, "privacy is private") {
		t.Errorf("the web sentence is not plain: %q", web.Says)
	}

	foundResearcher := false
	for _, who := range web.Who {
		if who == "Researcher" {
			foundResearcher = true
		}
		if who == "Assistant" {
			t.Errorf("the generalist was named as held back")
		}
	}

	if !foundResearcher {
		t.Errorf("the researcher is not among those the web holds back: %v", web.Who)
	}

	godotGroup, ok := byKey["work.godot"]
	if !ok || !contains(godotGroup.Who, "Game developer") {
		t.Errorf("the game developer without Godot is not a group of its own: %+v", godotGroup)
	}

	// One sentence per group in the note, nothing per person.
	if strings.Contains(got.Note, "Researcher") {
		t.Errorf("names are in the sentence instead of behind the details: %q", got.Note)
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}

	return false
}
