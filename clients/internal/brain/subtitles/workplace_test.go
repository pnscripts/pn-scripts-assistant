package subtitles

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// On every system: the folder of a run is cleared away when nothing holds it
// any more, as the system lets go of it when a program is ended, and not before.
func TestAFolderNobodyHoldsIsClearedAway(t *testing.T) {
	film := filepath.Join(t.TempDir(), "film.mkv")

	place, err := newWorkplace(film, Path(film))
	if err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(place.dir, madeName), []byte("half"), 0o644)

	clearAbandoned(filepath.Dir(film))

	if _, err := os.Stat(filepath.Join(place.dir, madeName)); err != nil {
		t.Fatalf("cleared away while a run held it: %v", err)
	}

	if place.lock == nil {
		t.Fatal("the folder is not marked as in use")
	}

	place.lock.Close()
	clearAbandoned(filepath.Dir(film))

	if _, err := os.Stat(place.dir); !os.IsNotExist(err) {
		t.Errorf("still there when nobody holds it: %v", err)
	}

	// And one whose run ended as it should leaves nothing either.
	if place, err = newWorkplace(film, Path(film)); err != nil {
		t.Fatal(err)
	}

	place.done()

	if _, err := os.Stat(place.dir); !os.IsNotExist(err) {
		t.Errorf("still there after the run: %v", err)
	}
}

// I of review pass 12: a name is taken in the step that finds it free.
func TestNoFileIsReplacedWhenSubtitlesArePutAside(t *testing.T) {
	folder := t.TempDir()
	wanted := filepath.Join(folder, "Film.srt")

	for round := range 40 {
		var all sync.WaitGroup

		start := make(chan bool)
		at := make([]string, 8)

		for n := range at {
			made := filepath.Join(t.TempDir(), "film.srt")
			os.WriteFile(made, []byte(fmt.Sprint(n)), 0o644)
			all.Add(1)

			go func() {
				defer all.Done()
				<-start
				at[n] = putAside(made, wanted)
			}()
		}

		close(start)
		all.Wait()

		for n, path := range at {
			if raw, _ := os.ReadFile(path); string(raw) != fmt.Sprint(n) {
				t.Fatalf("round %d: %s holds %q and not %d", round, path, raw, n)
			}

			os.Remove(path)
		}
	}
}

// Review 1 of fix/after-2.0.4, note 2: writing over a file with two names
// changes both.
func TestAFileWithASecondNameIsKnown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "film.srt")
	os.WriteFile(path, []byte("words"), 0o644)

	one := func() bool {
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()

		return hasOneName(f)
	}

	if !one() {
		t.Error("a file with one name was taken for one with two")
	}

	if err := os.Link(path, path+".other"); err != nil {
		t.Skipf("hard links cannot be made here: %v", err)
	}

	if one() {
		t.Error("the second name was not seen")
	}
}
