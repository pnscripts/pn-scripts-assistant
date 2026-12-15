package server

import (
	"regexp"
	"strings"
	"testing"
)

/*
 * Nothing a person reads under 13px (interface 2.0 audit, 15.12.2026). The
 * first walk opened the views without their menu entry, so the views that
 * load on that press were empty and their small words were not measured;
 * opened the way a person opens them, Programs, Operations, Updates, Skills,
 * Rules and Plan still wrote 10 to 12.5px. Each is raised in the readable
 * sizes block at the end of console.css, after the rules that set it.
 */
func TestTheWordsTheWalkFoundSmallAreRaised(t *testing.T) {
	css, _ := assets.ReadFile("assets/css/console.css")
	s := string(css)

	at := strings.Index(s, "---------- readable sizes (audit 15.12.2026)")
	if at < 0 {
		t.Fatal("the readable sizes block is gone")
	}

	// Comments out, so a selector is only a selector.
	block := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(s[at:], "")
	rule := regexp.MustCompile(`([^{}]+)\{[^}]*font-size: (1[3-9])px`)

	raised := map[string]bool{}
	for _, m := range rule.FindAllStringSubmatch(block, -1) {
		for _, sel := range strings.Split(m[1], ",") {
			raised[strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(sel), "[data-theme]"))] = true
		}
	}

	for _, sel := range []string{
		".programs-stop-said", ".programs-keeping li", ".outside-label", ".outside-state", ".outside-switch span",
		".outside-means", ".ops-chip", ".ops-chip b", ".ops-gpu-name", ".ops-gpu-figures", ".ops-bar-value",
		".ops-legend span", ".ops-table td", ".study-stats", ".study-meta", ".sk-badge", ".deeds-counts",
	} {
		if !raised[sel] {
			t.Errorf("%s is not raised to 13px or more in the readable sizes block", sel)
		}
	}
}
