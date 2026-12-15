package brain

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// backAgain is a brain whose drive left and came back with the files given
// (nil: not there), for the looks that follow.
func backAgain(t *testing.T) (b *Brain, files map[string][]byte, leave func(), back func(map[string][]byte)) {
	t.Helper()

	b = testBrain(t)
	b.Finding.ID = "this-brain"

	root := b.Root
	place := filepath.Join(root, ".brain-root.json")
	file := filepath.Join(root, "brain.sqlite")
	marker := []byte(`{"id":"this-brain"}`)

	if err := os.WriteFile(place, marker, 0o600); err != nil {
		t.Fatal(err)
	}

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

	files = map[string][]byte{"marker": marker}

	for name, p := range map[string]string{"main": file, "wal": file + "-wal"} {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}

		files[name] = raw
	}

	leave = func() {
		os.Rename(file, file+".left")
		os.Rename(file+"-wal", file+".left-wal")
		os.Remove(file + "-shm")
		os.Remove(place)
		b.lookAtTheDrive()

		if gone, _ := b.DriveGone(); !gone {
			t.Fatal("the drive leaving was not seen")
		}
	}

	back = func(now map[string][]byte) {
		for name, p := range map[string]string{"main": file, "wal": file + "-wal", "marker": place} {
			if now[name] == nil {
				os.Remove(p)

				continue
			}

			if err := os.WriteFile(p, now[name], 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}

	return b, files, leave, back
}

/*
 * Review 23.1: a copier that walks the folder in its own order finished
 * the database, and the write-ahead file comes later. Opened at the first
 * look, SQLite makes a write-ahead file of its own, which the copier then
 * writes over. What came back is opened only after two looks in a row
 * have seen the place unchanged; the write-ahead file arriving meanwhile
 * is waited for too.
 */
func TestWhatComesBackIsOpenedOnlyOnceTheCopyHasStopped(t *testing.T) {
	b, files, leave, back := backAgain(t)

	leave()
	back(map[string][]byte{"main": files["main"], "marker": files["marker"]})

	b.lookAtTheDrive()

	if gone, _ := b.DriveGone(); !gone {
		t.Fatal("the database back without its write-ahead file yet was opened at the first look")
	}

	// The copier writes the write-ahead file now.
	back(files)
	b.lookAtTheDrive()

	if gone, _ := b.DriveGone(); !gone {
		t.Fatal("opened at a look that saw the place change")
	}

	b.lookAtTheDrive()

	if gone, _ := b.DriveGone(); gone {
		t.Fatal("the place unchanged across two looks was not opened")
	}

	if ok, err := b.DB.ConversationExists(50); err != nil || !ok {
		t.Errorf("what was in the write-ahead file is not there: %v %v", ok, err)
	}
}

/*
 * Review 23.2: a copier that sets the write-ahead file to its whole size
 * first and fills it after (Windows, rsync --preallocate) can leave size
 * and time the same across two looks while its last frames are still
 * zeros. A last frame of zeros is waited for; for a while only, so a file
 * a power cut left with zeros at its end is still opened.
 */
func TestAWriteAheadFileStillBeingFilledIsWaitedFor(t *testing.T) {
	b, files, leave, back := backAgain(t)

	leave()

	filling := append([]byte(nil), files["wal"]...)
	half := 32 + ((len(filling)-32)/(4096+24)/2)*(4096+24)

	for i := half; i < len(filling); i++ {
		filling[i] = 0
	}

	back(map[string][]byte{"main": files["main"], "wal": filling, "marker": files["marker"]})

	for i := 0; i < 4; i++ {
		b.lookAtTheDrive()
	}

	if gone, _ := b.DriveGone(); !gone {
		t.Fatal("a write-ahead file whose end is still zeros was opened")
	}

	// Filled.
	back(files)
	b.lookAtTheDrive()
	b.lookAtTheDrive()

	if gone, _ := b.DriveGone(); gone {
		t.Fatal("the write-ahead file filled and unchanged was not opened")
	}

	// Zeros that stay: opened after a while, never waited for for good.
	leave()
	back(map[string][]byte{"main": files["main"], "wal": filling, "marker": files["marker"]})

	for i := 0; i < zerosWaitedFor+2; i++ {
		b.lookAtTheDrive()
	}

	if gone, _ := b.DriveGone(); gone {
		t.Error("a write-ahead file left with zeros at its end is waited for for good")
	}
}

// Review 24.1: the looks at a log still zeros are counted in a row; a look
// that saw the copy go on starts the count again.
func TestTheLooksAtZerosAreCountedInARow(t *testing.T) {
	b, files, leave, back := backAgain(t)

	leave()

	filling := append([]byte(nil), files["wal"]...)
	half := 32 + ((len(filling)-32)/(4096+24)/2)*(4096+24)

	for i := half; i < len(filling); i++ {
		filling[i] = 0
	}

	back(map[string][]byte{"main": files["main"], "wal": filling, "marker": files["marker"]})

	for i := 0; i < zerosWaitedFor-2; i++ {
		b.lookAtTheDrive()
	}

	// The copy goes on (another byte filled), and pauses again.
	filling[half] = 1
	back(map[string][]byte{"main": files["main"], "wal": filling, "marker": files["marker"]})

	for i := 0; i < zerosWaitedFor-2; i++ {
		b.lookAtTheDrive()
	}

	if gone, _ := b.DriveGone(); !gone {
		t.Error("looks at zeros from two pauses of one copy were added up, and the log still being filled was opened")
	}
}
