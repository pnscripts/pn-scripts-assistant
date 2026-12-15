package inroot_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/inroot"
)

// made is what the program's writers make in a brain, as the brain
// package names it to FoldIn.
var made = []string{"skills", "agents", "voice", "brain.conf"}

// moved is a moment before every file a test writes: the brain moved away
// before the ghost was written.
var moved = time.Now().Add(-time.Hour)

func put(t *testing.T, path, text string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "<" + err.Error() + ">"
	}

	return string(raw)
}

/*
 * The second half of review 7.1: whatever made the brain's folder again at
 * the place it left (a writer inroot does not stand in front of, or a
 * version before it), the next opening where the brain went folds that
 * ghost in. What only the ghost holds goes into the brain; what both hold
 * alike is let go; what both hold differently is kept beside the brain,
 * never over what it has; the notes a session leaves are let go; the
 * ghost is gone afterwards. Nothing is lost on the way.
 */
func TestAGhostWhereTheBrainWasIsFoldedIntoIt(t *testing.T) {
	into := t.TempDir()
	put(t, filepath.Join(into, ".brain-root.json"), `{"id":"1"}`)
	put(t, filepath.Join(into, "brain.sqlite"), "the brain")
	put(t, filepath.Join(into, "agents", "alex.md"), "alex as the brain has him")
	put(t, filepath.Join(into, "brain.conf"), "BRAIN_FREEDOM=ask\n")

	ghost := filepath.Join(t.TempDir(), "Brain")
	put(t, filepath.Join(ghost, "skills", "travel.md"), "a skill saved while the brain was away")
	put(t, filepath.Join(ghost, "brain.conf"), "BRAIN_FREEDOM=ask\n")
	put(t, filepath.Join(ghost, "agents", "alex.md"), "alex as the ghost has him")
	put(t, filepath.Join(ghost, ".session.json"), `{"pid":1}`)
	put(t, filepath.Join(ghost, ".brain-running"), "1")
	os.MkdirAll(filepath.Join(ghost, "voice", "empty"), 0o700)

	folded, err := inroot.FoldIn(ghost, into, made, moved)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(ghost); err == nil {
		t.Error("the ghost is still there")
	}

	if got := read(filepath.Join(into, "skills", "travel.md")); got != "a skill saved while the brain was away" {
		t.Errorf("what only the ghost had is not in the brain: %s", got)
	}

	if got := read(filepath.Join(into, "agents", "alex.md")); got != "alex as the brain has him" {
		t.Errorf("what the brain had was written over: %s", got)
	}

	if folded.Aside == "" || read(filepath.Join(folded.Aside, "agents", "alex.md")) != "alex as the ghost has him" {
		t.Errorf("what the ghost had differently was not kept beside the brain: %+v", folded)
	}

	if !folded.Folded() || len(folded.Moved) != 1 || len(folded.Kept) != 1 {
		t.Errorf("the account of it: %+v", folded)
	}

	for _, gone := range []string{".session.json", ".brain-running"} {
		if _, err := os.Stat(filepath.Join(into, gone)); err == nil {
			t.Errorf("the ghost's %s went into the brain", gone)
		}
	}
}

// A folder that is a brain, or a copy of one, at the old place is never a
// ghost: it is left as it is, whatever it holds.
func TestABrainAtTheOldPlaceIsNoGhost(t *testing.T) {
	into := t.TempDir()
	put(t, filepath.Join(into, ".brain-root.json"), `{"id":"1"}`)

	for name, mark := range map[string]string{
		"a marked brain":       ".brain-root.json",
		"a brain without mark": "brain.sqlite",
		"its write-ahead file": "brain.sqlite-wal",
		"a copy":               ".brain-copy.json",
	} {
		old := filepath.Join(t.TempDir(), "Brain")
		put(t, filepath.Join(old, mark), "x")
		put(t, filepath.Join(old, "skills", "travel.md"), "mine")

		folded, err := inroot.FoldIn(old, into, made, moved)
		if err != nil || folded.Folded() {
			t.Errorf("%s at the old place was folded in: %+v %v", name, folded, err)
		}

		if read(filepath.Join(old, "skills", "travel.md")) != "mine" {
			t.Errorf("%s at the old place was changed", name)
		}

		if _, err := os.Stat(filepath.Join(into, "skills", "travel.md")); err == nil {
			t.Errorf("%s at the old place gave the brain its files", name)
		}
	}

	// Nor is the brain itself, a folder inside it or one it is inside.
	put(t, filepath.Join(into, "skills", "travel.md"), "mine")

	for _, old := range []string{into, filepath.Join(into, "skills"), filepath.Dir(into)} {
		if folded, _ := inroot.FoldIn(old, into, made, moved); folded.Folded() {
			t.Errorf("%s was folded into %s", old, into)
		}
	}

	if read(filepath.Join(into, "skills", "travel.md")) != "mine" {
		t.Error("the brain was changed")
	}

	// And a place that is not there is nothing to do.
	if folded, err := inroot.FoldIn(filepath.Join(t.TempDir(), "nothing"), into, made, moved); err != nil || folded.Folded() {
		t.Errorf("nothing at the old place: %+v %v", folded, err)
	}
}

// A ghost on another drive than the brain (the brain moved off a stick):
// its files are copied whole and flushed, then taken from the ghost.
func TestAGhostOnAnotherDriveIsFoldedInToo(t *testing.T) {
	other, err := os.MkdirTemp("/dev/shm", "pn-ghost-")
	if err != nil {
		t.Skip("no second drive here:", err)
	}
	t.Cleanup(func() { os.RemoveAll(other) })

	into := t.TempDir()

	var a, b syscallStat
	if !sameDevice(into, other, &a, &b) {
		ghost := filepath.Join(other, "Brain")
		put(t, filepath.Join(ghost, "skills", "travel.md"), "a skill saved while the brain was away")

		folded, err := inroot.FoldIn(ghost, into, made, moved)
		if err != nil || len(folded.Moved) != 1 || !folded.Removed {
			t.Fatalf("%+v %v", folded, err)
		}

		if got := read(filepath.Join(into, "skills", "travel.md")); got != "a skill saved while the brain was away" {
			t.Errorf("the brain has %s", got)
		}

		return
	}

	t.Skip("the temporary folder and /dev/shm are one drive here")
}

/*
 * Review 8.1: a brain may have been kept among a person's own files (the
 * root of a stick with their photos). After it moved and the old brain's
 * files were deleted by hand, that folder is not a ghost: it holds what
 * the program never makes. Left exactly as it is, nothing moved.
 */
func TestAFolderWithThePersonsOwnFilesIsNoGhost(t *testing.T) {
	into := t.TempDir()
	put(t, filepath.Join(into, ".brain-root.json"), `{"id":"1"}`)

	old := filepath.Join(t.TempDir(), "USB")
	put(t, filepath.Join(old, "Photos", "sea.jpg"), "a photo")
	put(t, filepath.Join(old, "skills", "travel.md"), "a skill")
	put(t, filepath.Join(old, "notes.txt"), "mine")

	folded, err := inroot.FoldIn(old, into, made, moved)
	if err != nil || folded.Folded() || folded.Foreign == "" {
		t.Errorf("a folder with the person's files was taken for a ghost: %+v %v", folded, err)
	}

	for rel, want := range map[string]string{"Photos/sea.jpg": "a photo", "skills/travel.md": "a skill", "notes.txt": "mine"} {
		if got := read(filepath.Join(old, rel)); got != want {
			t.Errorf("%s at the old place is %q", rel, got)
		}
	}

	if _, err := os.Stat(filepath.Join(into, "skills")); err == nil {
		t.Error("the brain was given the folder's files")
	}

	// The notes a writer leaves while it writes (.brain.conf.123) and the
	// notes of a run are the program's too.
	ghost := filepath.Join(t.TempDir(), "Brain")
	put(t, filepath.Join(ghost, ".brain.conf.4711"), "half")
	put(t, filepath.Join(ghost, ".session.json"), "{}")
	put(t, filepath.Join(ghost, "skills", "a.md"), "a")

	if folded, err := inroot.FoldIn(ghost, into, made, moved); err != nil || !folded.Removed {
		t.Errorf("a ghost of the program's own files was not folded: %+v %v", folded, err)
	}
}

/*
 * Coordinator 15.12.2026 on reviews 9.2 and 10.1: names alone are not
 * enough (a person's own folder called skills on a stick). A ghost is by
 * definition written after the brain moved away: a file from before that
 * moment (the person's, or the old brain's leftovers), or anything not a
 * plain file or folder (a link, a pipe), is not one, and the folder is
 * left as it is.
 */
func TestAGhostIsOnlyWhatWasWrittenAfterTheBrainMovedAway(t *testing.T) {
	into := t.TempDir()
	put(t, filepath.Join(into, ".brain-root.json"), `{"id":"1"}`)

	older := filepath.Join(t.TempDir(), "USB")
	put(t, filepath.Join(older, "skills", "mine.md"), "the person's, from before")

	after := time.Now().Add(time.Minute)
	if folded, err := inroot.FoldIn(older, into, made, after); err != nil || folded.Folded() || folded.Foreign == "" {
		t.Errorf("a file from before the brain moved away was folded in: %+v %v", folded, err)
	}

	if read(filepath.Join(older, "skills", "mine.md")) != "the person's, from before" {
		t.Error("the person's file was touched")
	}

	linked := filepath.Join(t.TempDir(), "Brain")
	put(t, filepath.Join(linked, "skills", "a.md"), "a")
	os.Symlink(t.TempDir(), filepath.Join(linked, "agents"))

	if folded, err := inroot.FoldIn(linked, into, made, moved); err != nil || folded.Folded() || folded.Foreign == "" {
		t.Errorf("a link was taken for the program's own: %+v %v", folded, err)
	}

	// Never a moment known: nothing is taken for a ghost.
	ghost := filepath.Join(t.TempDir(), "Brain")
	put(t, filepath.Join(ghost, "skills", "b.md"), "b")

	if folded, _ := inroot.FoldIn(ghost, into, made, time.Time{}); folded.Folded() {
		t.Error("with no moment known, a folder was folded in")
	}

	// Written after the move: the ghost, folded in.
	if folded, err := inroot.FoldIn(ghost, into, made, moved); err != nil || !folded.Removed {
		t.Errorf("a ghost written after the move was not folded in: %+v %v", folded, err)
	}
}
