package finder_test

import (
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/store"
)

func brainWith(t *testing.T, dir string, facts ...string) string {
	t.Helper()

	path := filepath.Join(dir, "brain.sqlite")

	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, f := range facts {
		if _, err := db.AddFact("person", f, nil); err != nil {
			t.Fatal(err)
		}
	}

	db.SQL().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)

	return path
}

/*
 * Review 10.2: a copy is behind the brain when the brain holds every
 * remembered thing, lesson and message it holds (a backup taken before
 * the brain went on); one holding something the brain does not (written
 * on elsewhere, whatever its count) has grown apart from it.
 */
func TestACopyIsBehindOnlyWhenTheBrainHoldsAllItHolds(t *testing.T) {
	// Copies as they are made: the file copied, then written on.
	copyOf := func(db string, facts ...string) string {
		raw, err := os.ReadFile(db)
		if err != nil {
			t.Fatal(err)
		}

		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "brain.sqlite"), raw, 0o600); err != nil {
			t.Fatal(err)
		}

		return brainWith(t, dir, facts...)
	}

	brain := brainWith(t, t.TempDir(), "the sea")
	less := copyOf(brain)
	apart := copyOf(brain, "a longer thing said elsewhere")
	brainWith(t, filepath.Dir(brain), "the hills")
	same := copyOf(brain)
	more := copyOf(brain, "the laptop's own")

	for name, c := range map[string]struct {
		copy string
		want bool
	}{
		"the same":             {same, true},
		"taken before":         {less, true},
		"written on further":   {more, false},
		"grown apart, as many": {apart, false},
	} {
		behind, err := finder.Behind(c.copy, brain)
		if err != nil || behind != c.want {
			t.Errorf("%s: behind %v %v, want %v", name, behind, err, c.want)
		}
	}

	if _, err := finder.Behind(filepath.Join(t.TempDir(), "none.sqlite"), brain); err == nil {
		t.Error("a database that is not there is said to be behind")
	}
}
