package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/protect"
)

/*
 * Why the brain's own folder is asked about, wherever it is said: the
 * settings are sealed since 0.9 (ADR 0008), and three places still said they
 * held the passwords "in plain text" (review of 2.0.2, F23).
 */
func TestNothingSaysTheBrainsOwnSettingsAreInPlainText(t *testing.T) {
	setup, err := os.ReadFile(filepath.Join("..", "..", "setup", "words.go"))
	if err != nil {
		t.Fatal(err)
	}

	en, bg := strings2(t, readAsset(t, filepath.Join("js", "i18n.js")), "prv.rule.brain.why")

	why := ""

	for _, r := range protect.BuiltIn {
		if r.ID == "brain" {
			why = r.Why
		}
	}

	if why == "" || en != why {
		t.Errorf("the page and the rule say different things:\n%s\n%s", en, why)
	}

	line := ""

	for _, l := range strings.Split(string(setup), "\n") {
		if strings.Contains(l, "Its settings file holds the mail password") {
			line = l
		}
	}

	if !strings.Contains(line, `"`+why+`"`) {
		t.Errorf("setup translates another sentence:\n%s", line)
	}

	for what, said := range map[string]string{"the rule": why, "the page": bg, "setup": line} {
		if strings.Contains(said, "plain text") || strings.Contains(said, "обикновен текст") {
			t.Errorf("%s says the sealed settings are in plain text: %s", what, said)
		}

		if !strings.Contains(said, "sealed") && !strings.Contains(said, "запечатан") {
			t.Errorf("%s does not say they are sealed: %s", what, said)
		}
	}
}
