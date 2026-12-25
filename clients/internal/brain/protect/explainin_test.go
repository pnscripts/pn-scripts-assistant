package protect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
)

func cyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}

	return false
}

// Every built-in rule is explained in Bulgarian on a Bulgarian card, with
// the path as it came and the English card unchanged.
func TestEveryRuleIsExplainedInBulgarian(t *testing.T) {
	for _, r := range append(BuiltIn, Rule{ID: "yours", What: "Something you added", Why: yoursWhy + "taxes"}) {
		bg := ExplainIn("Read /home/you/x", "/home/you/x", r, "bg")

		if !cyrillic(bg) || !strings.Contains(bg, "/home/you/x") || strings.Contains(bg, r.Why) {
			t.Errorf("%s: %q", r.ID, bg)
		}

		if ExplainIn("Read", "/p", r, "en") != Explain("Read", "/p", r) {
			t.Errorf("%s: the English card changed", r.ID)
		}
	}

	if got := ExplainIn("Read", "/p", BuiltIn[0], "bg"); !strings.Contains(got, "(SSH ключове)") {
		t.Errorf("an abbreviation was lowered: %q", got)
	}
}

// The question says where a link leads, in both languages, and says nothing
// of the kind about a path that is what it says.
func TestTheQuestionSaysWhereALinkLeads(t *testing.T) {
	base := t.TempDir()
	if real, err := filepath.EvalSymlinks(base); err == nil {
		base = real
	}

	keys, out := filepath.Join(base, ".ssh"), filepath.Join(base, "out")
	os.Mkdir(keys, 0o700)

	if err := os.Symlink(keys, out); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}

	if got := Explain("Build", out, BuiltIn[0]); !strings.Contains(got, "It leads to "+keys+".") {
		t.Errorf("%q", got)
	}

	if got := ExplainIn("Изграждане", out, BuiltIn[0], "bg"); !strings.Contains(got, "Води до "+keys+".") {
		t.Errorf("%q", got)
	}

	if got := Explain("Build", keys, BuiltIn[0]); strings.Contains(got, "leads to") {
		t.Errorf("%q", got)
	}
}
