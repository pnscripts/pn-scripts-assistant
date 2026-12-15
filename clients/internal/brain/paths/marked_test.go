package paths

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/deviceid"
	"pn-scripts-assistant/internal/brain/store"
)

func markerOf(t *testing.T, dir string) map[string]any {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join(dir, Marker))
	if err != nil {
		t.Fatal(err)
	}

	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}

	return m
}

func opened(t *testing.T, r Root) {
	t.Helper()

	NoteOpened(r, func() (store.Identity, error) { return store.IdentityOf(r.DatabasePath()) }, func() error { return nil })
}

/*
 * Coordinator 14.12.2026 (b): the brain carries in its own marker the
 * storage it was last opened on, so a computer that has no record of it
 * (another computer, this one after its records were lost) still compares.
 * Written when it is opened and the storage is another than the marker
 * says, whole and atomically, the rest of the marker as it was; never by
 * looking.
 */
func TestTheMarkerCarriesTheStorageItWasLastOpenedOn(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 1)
	withNumbers(t, r, 1, stick)

	// A number in the marker as an older or a later version may write it,
	// larger than a float holds exactly.
	raw, _ := os.ReadFile(filepath.Join(dir, Marker))
	os.WriteFile(filepath.Join(dir, Marker), append(raw[:len(raw)-1], []byte(`,"written":9007199254740993}`)...), 0o644)

	before := markerOf(t, dir)

	if _, err := Find(); err != nil {
		t.Fatal(err)
	}

	if after := markerOf(t, dir); after["device"] != nil {
		t.Fatal("looking for the brain wrote into its marker")
	}

	opened(t, r)

	after := markerOf(t, dir)
	if after["device"] != stick.String() {
		t.Errorf("the marker says %v, the brain was opened on %s", after["device"], stick.String())
	}

	if raw, _ := os.ReadFile(filepath.Join(dir, Marker)); !strings.Contains(string(raw), "9007199254740993") {
		t.Errorf("a large number in the marker was changed: %s", raw)
	}

	for _, k := range []string{"id", "schema", "created"} {
		if after[k] != before[k] {
			t.Errorf("the marker's %s changed: %v -> %v", k, before[k], after[k])
		}
	}

	// On a storage known by nothing, the marker is left as it was.
	onDevice(t, dir, tmpfs)
	opened(t, r)

	if markerOf(t, dir)["device"] != stick.String() {
		t.Error("a weak storage was written into the marker")
	}
}

// A computer without any record of the brain: the marker's storage is
// compared. A clone of the drive is asked about; the drive itself opens.
func TestWithoutARecordTheMarkersStorageIsCompared(t *testing.T) {
	home := machine(t)

	dir := filepath.Join(home, "Brains", "Brain")
	r := withFacts(t, dir, 1)
	Remember(r)
	withNumbers(t, r, 1, stick)
	opened(t, r)

	// The record is lost (another computer, or this one's files gone).
	os.Remove(knownFile())

	onDevice(t, dir, clone)

	var asked *AskError
	if _, err := Find(); !errors.As(err, &asked) || asked.Why != WhyAnotherStorage {
		t.Fatalf("a clone with no record of it on this computer: %v", err)
	}

	onDevice(t, dir, stick)

	if got, err := Find(); err != nil || got.Path != dir {
		t.Fatalf("the brain on its own drive with no record: %v %v", got.Path, err)
	}

	// A marker that names a storage known by nothing compares nothing.
	onDevice(t, dir, deviceid.ID{})

	if _, err := Find(); err != nil {
		t.Errorf("a storage that cannot be told: %v", err)
	}
}
