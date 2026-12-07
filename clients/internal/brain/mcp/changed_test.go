package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

// changedSaid is whether the list says of one integration that its entry
// changed in the other program, as the System screen reads it.
func changedSaid(t *testing.T, g *Gateway, id string) bool {
	t.Helper()

	for _, v := range g.List() {
		if v.ID != id {
			continue
		}

		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}

		return strings.Contains(string(b), `"changed":true`)
	}

	t.Fatalf("%s is not on the list", id)

	return false
}

/*
 * An imported server whose entry was changed in the other program is asked
 * about again (EntryChanged). The System screen says so in words ("changed
 * in Claude Code, asks you again"), which needs the list to say it, not
 * only the record: the flag stays until the new yes, by either way of
 * giving one, and is not part of what a card's fingerprint shows. A fresh
 * import never carries it, whatever it was handed.
 */
func TestAChangedEntryIsSaidUntilItIsApprovedAgain(t *testing.T) {
	g, _ := gateway(t)

	s := importedFake(t)

	if err := g.Import(s, nil); err != nil {
		t.Fatal(err)
	}

	if changedSaid(t, g, "fake") {
		t.Fatal("a fresh import is said to have changed")
	}

	if _, err := g.Approve("fake", nil); err != nil {
		t.Fatal(err)
	}

	next := importedFake(t)
	next.Command = append(next.Command, "--more")
	next.From.Print = "p2"

	if err := g.EntryChanged(next, nil); err != nil {
		t.Fatal(err)
	}

	if !changedSaid(t, g, "fake") {
		t.Fatal("an entry changed in the other program is not said to have changed")
	}

	got, _ := g.Book.Get("fake")
	shown := got.Shown()

	if _, err := g.ApproveShown("fake", nil, shown); err != nil {
		t.Fatal(err)
	}

	if changedSaid(t, g, "fake") {
		t.Error("approved again, still said to have changed")
	}

	// Changed again, and approved the plain way.
	next.From.Print = "p3"

	if err := g.EntryChanged(next, nil); err != nil {
		t.Fatal(err)
	}

	if got, _ := g.Book.Get("fake"); got.Shown() == "" || !changedSaid(t, g, "fake") {
		t.Fatal("the second change is not said")
	}

	if _, err := g.Approve("fake", nil); err != nil {
		t.Fatal(err)
	}

	if changedSaid(t, g, "fake") {
		t.Error("approved again (plain), still said to have changed")
	}

	// A new import never arrives changed.
	other := importedFake(t)
	other.ID = "other"
	other.From.Name = "other"

	raw, _ := json.Marshal(other)
	raw = []byte(strings.Replace(string(raw), `"print":"p1"`, `"print":"p1","changed":true`, 1))

	var forged Server
	if err := json.Unmarshal(raw, &forged); err != nil {
		t.Fatal(err)
	}

	if err := g.Import(forged, nil); err != nil {
		t.Fatal(err)
	}

	if changedSaid(t, g, "other") {
		t.Error("an import arrived already said to have changed")
	}
}

// The flag is not part of what an approval card shows.
func TestTheChangedFlagIsNotInTheFingerprint(t *testing.T) {
	s := importedFake(t)
	before := s.Shown()

	raw, _ := json.Marshal(s)
	raw = []byte(strings.Replace(string(raw), `"print":"p1"`, `"print":"p1","changed":true`, 1))

	var marked Server
	if err := json.Unmarshal(raw, &marked); err != nil {
		t.Fatal(err)
	}

	if marked.Shown() != before {
		t.Error("the fingerprint changed with the flag")
	}
}
