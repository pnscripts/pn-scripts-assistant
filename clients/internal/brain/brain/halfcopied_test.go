package brain

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Soak 12h-1, 21:54: the drive came back and the brain was copied back
 * onto it while the program ran. The program opened the database while
 * it was only partly written, wrote what was said meanwhile into it, and
 * every write after failed with "disk I/O error (522)" (a short read)
 * until it was killed. A brain is opened again only when the file at its
 * place is whole: while it is still being copied the drive counts as
 * away, nothing is written into the file, and it is opened once whole.
 */
func TestABrainCopiedBackOnlyPartlyIsNotOpenedUntilWhole(t *testing.T) {
	for _, id := range []string{"this-brain", ""} {
		for _, cut := range []string{"at a page", "inside a page"} {
			t.Run(fmt.Sprintf("id %q, cut %s", id, cut), func(t *testing.T) {
				b := testBrain(t)
				b.Finding.ID = id

				place := filepath.Join(b.Root, ".brain-root.json")
				marker := []byte(`{"id":"this-brain"}`)

				if err := os.WriteFile(place, marker, 0o600); err != nil {
					t.Fatal(err)
				}

				// Enough in it that half the file lacks pages the first
				// page says it has.
				for i := 0; i < 300; i++ {
					if _, err := b.DB.NewConversation(fmt.Sprintf("conversation %d with something in it to take room", i)); err != nil {
						t.Fatal(err)
					}
				}

				if _, err := b.DB.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
					t.Fatal(err)
				}

				b.lookAtTheDrive()

				file := filepath.Join(b.Root, "brain.sqlite")

				whole, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}

				// The drive leaves.
				os.Rename(file, file+".left")
				os.Remove(file + "-wal")
				os.Remove(file + "-shm")
				os.Remove(place)
				b.lookAtTheDrive()

				if gone, _ := b.DriveGone(); !gone {
					t.Fatal("the drive leaving was not seen")
				}

				// It comes back and the brain is being copied onto it: the
				// marker first, the database half written.
				n := len(whole) / 2
				if cut == "at a page" {
					n -= n % 4096
				} else {
					n = n - n%4096 + 1000
				}

				half := append([]byte(nil), whole[:n]...)

				if err := os.WriteFile(place, marker, 0o600); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(file, half, 0o600); err != nil {
					t.Fatal(err)
				}

				for i := 0; i < 3; i++ {
					b.lookAtTheDrive()
				}

				if gone, _ := b.DriveGone(); !gone {
					t.Error("a database copied back only partly was opened")
				}

				if now, _ := os.ReadFile(file); !bytes.Equal(now, half) {
					t.Error("the partly copied database was written into")
				}

				if _, err := os.Stat(file + "-wal"); err == nil {
					t.Error("the partly copied database was opened for writing (a write-ahead file is there)")
				}

				// The copy ends: whole, it is opened, and written there.
				if err := os.WriteFile(file, whole, 0o600); err != nil {
					t.Fatal(err)
				}

				for i := 0; i < 3; i++ {
					b.lookAtTheDrive()
				}

				if gone, _ := b.DriveGone(); gone {
					t.Fatal("the whole database back was not opened")
				}

				c, err := b.DB.NewConversation("After")
				if err != nil {
					t.Fatal(err)
				}

				if _, err := b.DB.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
					t.Fatal(err)
				}

				back, err := store.Open(file)
				if err != nil {
					t.Fatal(err)
				}
				defer back.Close()

				if ok, _ := back.ConversationExists(c); !ok {
					t.Error("what was said after the copy ended is not in the brain")
				}
			})
		}
	}
}
