package places

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * The office's shared documents are a place for as long as the folder is
 * in the brain: listed without being added, back on the list after being
 * taken off it, written relative to the brain so the list reads the same
 * wherever the brain is opened, and gone when the folder is (the person
 * left the office).
 */
func TestTheOfficesDocumentsAreAPlaceWhileTheyAreThere(t *testing.T) {
	root := t.TempDir()

	if list, _ := List(root); len(list) != 0 {
		t.Fatalf("a brain with no office has places: %+v", list)
	}

	shared := Office(root)
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}

	has := func() (Place, bool) {
		list, err := List(root)
		if err != nil {
			t.Fatal(err)
		}

		for _, p := range list {
			if p.Path == shared {
				return p, true
			}
		}

		return Place{}, false
	}

	p, ok := has()
	if !ok || p.Name != OfficeName || p.Kind != Documents {
		t.Fatalf("the office's documents are not a place: %+v", p)
	}

	if err := CanWatch(root, shared); err != nil {
		t.Errorf("it is refused as the brain's own folder: %v", err)
	}

	// The rest of the mirror is the program's, not a place to learn from.
	if err := CanWatch(root, filepath.Join(root, OfficeFolder)); err == nil {
		t.Error("the whole mirror can be learned from")
	}

	if err := Forget(root, shared); err != nil {
		t.Fatal(err)
	}

	if _, ok := has(); !ok {
		t.Fatal("the office's documents were taken off the list while the folder is there")
	}

	// Noted as read, and the list on disk names it relative to the brain.
	p.Learned = 3
	if err := Note(root, p); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(root, ListFile))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(raw), filepath.ToSlash(root)) || !strings.Contains(string(raw), `"office/documents"`) {
		t.Errorf("the list on disk names it as:\n%s", raw)
	}

	if p, _ := has(); p.Learned != 3 {
		t.Errorf("what was noted is not read back: %+v", p)
	}

	if err := os.RemoveAll(filepath.Join(root, OfficeFolder)); err != nil {
		t.Fatal(err)
	}

	if err := Forget(root, shared); err != nil {
		t.Fatal(err)
	}

	if _, ok := has(); ok {
		t.Error("the office's documents are a place after the folder is gone")
	}
}
