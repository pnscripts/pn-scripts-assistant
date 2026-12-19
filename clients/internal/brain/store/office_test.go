package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheOfficesMarkerIsKeptAndRemoved(t *testing.T) {
	db := open(t)

	if raw, err := db.OfficeMarker(); err != nil || raw != nil {
		t.Fatalf("a brain in no office: %q, %v", raw, err)
	}

	if err := db.SetOfficeMarker([]byte(`{"v":1,"seat":"s-ann"}`)); err != nil {
		t.Fatal(err)
	}

	if err := db.SetOfficeMarker([]byte(`{"v":1,"seat":"s-ann","folder":"/srv/office"}`)); err != nil {
		t.Fatal(err)
	}

	if raw, err := db.OfficeMarker(); err != nil || string(raw) != `{"v":1,"seat":"s-ann","folder":"/srv/office"}` {
		t.Fatalf("the marker: %q, %v", raw, err)
	}

	if err := db.SetOfficeMarker(nil); err != nil {
		t.Fatal(err)
	}

	if raw, err := db.OfficeMarker(); err != nil || raw != nil {
		t.Fatalf("after leaving: %q, %v", raw, err)
	}
}

// The seat's key is in the marker: not readable on disk in a sealed brain.
func TestTheOfficesMarkerIsSealed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain.sqlite")

	d, err := OpenSealed(path, sealKey(t))
	if err != nil {
		t.Fatal(err)
	}

	if err := d.SetOfficeMarker([]byte(`{"v":1,"seat_key":"SEATKEYSEATKEY","folder":"/srv/the-office-share"}`)); err != nil {
		t.Fatal(err)
	}

	if raw, err := d.OfficeMarker(); err != nil || !strings.Contains(string(raw), "SEATKEYSEATKEY") {
		t.Fatalf("%q, %v", raw, err)
	}

	d.Close()

	raw, _ := os.ReadFile(path)
	wal, _ := os.ReadFile(path + "-wal")

	for _, word := range []string{"SEATKEYSEATKEY", "the-office-share"} {
		if strings.Contains(string(raw)+string(wal), word) {
			t.Errorf("%q is readable on disk", word)
		}
	}
}
