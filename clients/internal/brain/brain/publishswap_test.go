package brain

import (
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/seat"
)

/*
 * What was looked at is what is published (review of 2.0.2, F7). Between the
 * look at a file and its opening, somebody who may write in its folder could
 * put a link to a key in its place, and the key went to the whole office.
 */
func TestAFileSwappedAfterItWasLookedAtIsNotPublished(t *testing.T) {
	w := newOfficeWorld(t)
	admin := w.start(5)

	dir := t.TempDir()
	notes := filepath.Join(dir, "notes.txt")
	key := filepath.Join(dir, "secret")

	os.WriteFile(notes, []byte("notes"), 0o600)
	os.WriteFile(key, []byte("a private key"), 0o600)

	t.Cleanup(func() { beforeAPublishedFileIsOpened = func() {} })

	beforeAPublishedFileIsOpened = func() {
		os.Remove(notes)

		if err := os.Symlink(key, notes); err != nil {
			t.Skip("no links here:", err)
		}
	}

	if _, err := admin.PublishToOffice(library.Document, notes); seat.Why(err) != seat.NotAFile {
		t.Errorf("a file swapped for a link to another was published: %v", err)
	}

	beforeAPublishedFileIsOpened = func() {}

	os.Remove(notes)
	os.WriteFile(notes, []byte("notes"), 0o600)

	if _, err := admin.PublishToOffice(library.Document, notes); err != nil {
		t.Errorf("an ordinary file was not published: %v", err)
	}
}
