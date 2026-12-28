package brain

import (
	"strings"
	"testing"
)

// Each blank of the persona holds what belongs there: the paragraph about
// asking stood where the name goes ("Address Anything that changes
// something"), and the name stood alone where the paragraph goes.
func TestThePersonaHasTheNameWhereTheNameGoes(t *testing.T) {
	b := quietBrain(t)
	said := b.steadyPersona()

	for _, want := range []string{
		"Address Alex\ndirectly.", "You remember things\nabout Alex across", "that you have tools.\n\n" + b.howItActs("Alex") + "\n\nSome things",
		"private about Alex", "put the choice to Alex.", "the checking — Alex can see",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("the persona does not say %q", want)
		}
	}

	if strings.Contains(said, "%!") || strings.Contains(said, "\n\nAlex\n") {
		t.Error("a blank of the persona is filled wrong")
	}
}
