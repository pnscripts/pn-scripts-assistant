package brain

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Review 22.1: the drive was pulled out while a frame of the write-ahead
 * file was being written, so the file on it ends partway through a frame
 * (SQLite drops such a tail by design). Plugged back in and left alone,
 * the brain is opened again: a shape that is not whole only waits for the
 * place to stop changing (two looks the same), never refuses for good.
 * And a write-ahead file of whole frames that is still being copied (the
 * copier paused on a frame boundary) is not opened at the first look.
 */
func TestADriveBackWithATornWriteAheadFileIsOpenedOnceSettled(t *testing.T) {
	b := testBrain(t)
	b.Finding.ID = "this-brain"

	place := filepath.Join(b.Root, ".brain-root.json")
	marker := []byte(`{"id":"this-brain"}`)

	if err := os.WriteFile(place, marker, 0o600); err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(b.Root, "brain.sqlite")

	if _, err := b.DB.SQL().Exec(`PRAGMA wal_autocheckpoint(0)`); err != nil {
		t.Fatal(err)
	}

	if _, err := b.DB.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 50; i++ {
		if _, err := b.DB.NewConversation(fmt.Sprintf("conversation %d said before the drive left", i)); err != nil {
			t.Fatal(err)
		}
	}

	b.lookAtTheDrive()

	main, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	wal, err := os.ReadFile(file + "-wal")
	if err != nil || len(wal) < 32+2*(4096+24) {
		t.Fatalf("no write-ahead file (%d bytes): %v", len(wal), err)
	}

	leave := func() {
		os.Rename(file, file+".left")
		os.Rename(file+"-wal", file+".left-wal")
		os.Remove(file + "-shm")
		os.Remove(place)
		b.lookAtTheDrive()

		if gone, _ := b.DriveGone(); !gone {
			t.Fatal("the drive leaving was not seen")
		}
	}

	back := func(walBytes []byte) {
		os.Remove(file + ".left")
		os.Remove(file + ".left-wal")

		if err := os.WriteFile(file, main, 0o600); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(file+"-wal", walBytes, 0o600); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(place, marker, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.LooksWhole(file); err != nil {
		t.Fatalf("the brain as it is: %v", err)
	}

	// Torn: pulled out mid-frame, then plugged back in and left alone.
	leave()
	back(wal[:len(wal)-1000])

	for i := 0; i < 3; i++ {
		b.lookAtTheDrive()
	}

	if gone, _ := b.DriveGone(); gone {
		t.Fatal("a drive back with a torn write-ahead file, left alone, is waited for for good")
	}

	if ok, err := b.DB.ConversationExists(1); err != nil || !ok {
		t.Errorf("reopened, what was said before is not there: %v %v", ok, err)
	}

	// Paused on a frame boundary: whole frames, but still being copied.
	leave()

	frames := (len(wal) - 32) / (4096 + 24)
	cut := 32 + (frames/2)*(4096+24)
	back(wal[:cut])

	b.lookAtTheDrive()

	if gone, _ := b.DriveGone(); !gone {
		t.Error("a write-ahead file still being copied was opened at the first look")
	}

	// The copy goes on and ends; once unchanged, opened.
	if err := os.WriteFile(file+"-wal", wal, 0o600); err != nil {
		t.Fatal(err)
	}

	b.lookAtTheDrive()
	b.lookAtTheDrive()

	if gone, _ := b.DriveGone(); gone {
		t.Error("the whole brain back, unchanged across two looks, is not opened")
	}
}
