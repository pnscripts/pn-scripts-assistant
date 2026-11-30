package recipes

import (
	"strings"
	"testing"
)

const needy = `{"format":1,"id":"office","name":"Office","commands":["office"],"needs":[NEEDS],"verbs":[
 {"id":"measure","class":"read","says":{"en":"Read {input}","bg":"Четене на {input}"},
  "params":[{"name":"input","kind":"file","ext":["txt"]}],"args":["{input}"],"seconds":10}]}`

/*
 * What a program needs from the place it is started in is said by its
 * recipe in words of a closed list, so whoever carries the plan out can
 * tell beforehand whether this computer can give it, and say so instead of
 * starting a program that would only fail.
 */
func TestARecipeSaysWhatItsProgramNeeds(t *testing.T) {
	r := parsed(t, strings.Replace(needy, "NEEDS", `"own-tmp"`, 1))

	plan, err := r.Plan("measure", values(t, map[string]any{"input": "/home/you/a.txt"}), "/var/tmp/s")
	if err != nil {
		t.Fatal(err)
	}

	if len(plan.Needs) != 1 || plan.Needs[0] != OwnTmp {
		t.Fatalf("the plan does not say what the program needs: %v", plan.Needs)
	}

	// A plan is the caller's: changing it changes no recipe.
	plan.Needs[0] = "x"

	if r.Needs[0] != OwnTmp {
		t.Fatal("the recipe was changed through its plan")
	}
}

func TestANeedNobodyKnowsIsRefused(t *testing.T) {
	for give, why := range map[string]string{
		`"network"`:           "not something",
		`"own-tmp","own-tmp"`: "twice",
		`"OWN-TMP"`:           "not something",
		`""`:                  "not something",
	} {
		_, err := Parse([]byte(strings.Replace(needy, "NEEDS", give, 1)))
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("needs %s: %v (want a refusal saying %q)", give, err, why)
		}
	}
}

func TestLibreOfficeSaysItNeedsATemporaryFolderOfItsOwn(t *testing.T) {
	all, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range all {
		has := len(r.Needs) == 1 && r.Needs[0] == OwnTmp

		// Measured 30.11.2026: LibreOffice 26.2 makes its socket in /tmp
		// whatever TMPDIR says; the other three make none.
		if has != (r.ID == "libreoffice") {
			t.Errorf("%s: needs %v", r.ID, r.Needs)
		}
	}
}
