package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/finder"
)

func saved(t *testing.T, m finder.Meaning) string {
	t.Helper()

	raw, _ := json.Marshal(m)
	file := filepath.Join(t.TempDir(), "meaning.json")
	os.WriteFile(file, raw, 0o600)

	return file
}

// The same in meaning passes; anything lost, written twice or
// contradicted is an error a script can rely on.
func TestComparingByMeaningFailsOnEveryDifference(t *testing.T) {
	before := finder.Meaning{Facts: map[string]int{"the dentist is on tuesday": 1}, Messages: map[string]int{"user: hello": 1}}

	if err := compareMeanings(saved(t, before), saved(t, before)); err != nil {
		t.Errorf("the same meaning: %v", err)
	}

	for name, after := range map[string]finder.Meaning{
		"lost":         {Facts: map[string]int{"the dentist is on tuesday": 1}},
		"twice":        {Facts: map[string]int{"the dentist is on tuesday": 1}, Messages: map[string]int{"user: hello": 2}},
		"contradicted": {Facts: map[string]int{"the dentist is on friday": 1}, Messages: map[string]int{"user: hello": 1}},
	} {
		err := compareMeanings(saved(t, before), saved(t, after))
		if err == nil || !strings.Contains(err.Error(), "differ in meaning") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
