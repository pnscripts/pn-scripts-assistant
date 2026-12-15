package server

import (
	"strings"
	"testing"
)

// A copy built by hand said why it cannot be compared in English on a
// Bulgarian page (audit 15.12.2026): every known reason has a key, and the
// key has words in both languages.
func TestEveryReasonACopyCannotBeComparedIsSaidInBothLanguages(t *testing.T) {
	words := readAsset(t, "js/i18n.js")

	for why, key := range selfWhyKeys {
		if why == "" || key == "" {
			t.Fatalf("empty reason or key: %q %q", why, key)
		}

		if !strings.Contains(words, "'"+key+"': ['") {
			t.Errorf("%q has no words in i18n.js", key)
		}
	}

	if len(selfWhyKeys) != 3 {
		t.Errorf("%d reasons have keys, want the three selfupdate gives", len(selfWhyKeys))
	}
}
