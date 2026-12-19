package seat

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * The review's finding 11: a step in the folder that comes back after its
 * caller gave up. What it found is never read, and what it wrote is
 * either taken up or taken back.
 */

// idle waits until no step of k is in the folder any more.
func idle(t *testing.T, k *Keeper) {
	t.Helper()

	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if k.resting() {
			return
		}
	}

	t.Fatal("a step never came back")
}

// Run under the race detector: every step is given up on while it is
// still at work, and what it finds afterwards is written down by it.
func TestWhatALateStepFoundIsNeverRead(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	pat := w.joined(admin, "Pat", office.Member, true)

	for _, name := range []string{"a.md", "b.md", "c.md"} {
		must[library.Entry](t)(pat.Publish(library.Skill, name, []byte("how to "+name)))
	}

	for i := 0; i < 3; i++ {
		pat.Note(audit.Setting, "privacy", "done", "a setting")
	}

	slow := func(k *Keeper) {
		slowSteps(k, 60*time.Millisecond)
		k.Wait, k.LongWait = 10*time.Millisecond, 10*time.Millisecond
	}

	slow(pat)
	slow(admin)

	into := filepath.Join(t.TempDir(), "office")

	if _, err := pat.Mirror(into); Why(err) != FolderAway {
		t.Errorf("a mirror given up on: %v", err)
	}

	idle(t, pat)

	if n, err := pat.FlushAudit(nil); Why(err) != FolderAway || n != 0 {
		t.Errorf("a log given up on: %d lines, %v", n, err)
	}

	idle(t, pat)

	// Not known to be written, so still waiting: a line twice is better
	// than a line lost.
	if st := pat.Status(); st.WaitingLines == 0 {
		t.Error("lines whose writing was given up on were taken off the queue")
	}

	pat.Refresh()
	idle(t, pat)

	if _, _, err := pat.Library(); Why(err) != FolderAway {
		t.Errorf("a library given up on: %v", err)
	}

	idle(t, pat)

	if _, _, err := admin.Joiners(); Why(err) != FolderAway {
		t.Errorf("joiners given up on: %v", err)
	}

	idle(t, admin)

	fresh := w.keeper()
	slow(fresh)

	if _, err := fresh.Look(w.folder); Why(err) != FolderAway {
		t.Errorf("a look given up on: %v", err)
	}

	idle(t, fresh)

	if _, err := pat.WaitingForMe(); Why(err) != FolderAway {
		t.Errorf("a count given up on: %v", err)
	}

	idle(t, pat)
}

// A start whose writing came back late: this computer made the office's
// key for it, so the office is either this computer's or not there.
func TestAStartThatCameBackLateIsTakenUpOrTakenBack(t *testing.T) {
	w := newWorld(t)
	admin := w.keeper()

	slowSteps(admin, 60*time.Millisecond)
	admin.Wait = 10 * time.Millisecond

	if _, err := admin.Start(w.folder, "Example Office", w.key(5, "2027-12-31"), "Vera"); Why(err) != FolderAway {
		t.Fatalf("a start given up on: %v", err)
	}

	idle(t, admin)

	admin.inStep.Store(nil)
	admin.Wait = 5 * time.Second

	_, err := office.ReadManifest(w.folder)
	there := !errors.Is(err, fs.ErrNotExist)

	if st := admin.Status(); there != (st.State == StateAdmin) {
		t.Fatalf("an office in the folder: %v; this computer's state: %s (its key was thrown away)", there, st.State)
	}

	// Whichever way it went, the folder is not lost to the person.
	if !there {
		if _, err := admin.Start(w.folder, "Example Office", w.key(5, "2027-12-31"), "Vera"); err != nil {
			t.Errorf("starting again: %v", err)
		}
	} else if _, err := admin.Rename("Example Office Two"); err != nil {
		t.Errorf("the office that was taken up cannot be changed: %v", err)
	}
}

// A change that landed after "away" was said is the office's from then
// on, with no second look.
func TestAChangeThatCameBackLateIsKept(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)

	slowSteps(admin, 60*time.Millisecond)
	admin.Wait = 10 * time.Millisecond

	if _, err := admin.Rename("Another Name"); Why(err) != FolderAway {
		t.Fatalf("a change given up on: %v", err)
	}

	idle(t, admin)

	m := must[office.Manifest](t)(office.ReadManifest(w.folder))
	if st := admin.Status(); st.Office != m.Name || st.Version != m.Version {
		t.Errorf("the folder holds %q (version %d), this computer believes %q (version %d)", m.Name, m.Version, st.Office, st.Version)
	}
}

// A large document over a slow share: it comes in pieces, it is given as
// long as it keeps coming, and nobody else is told "away" meanwhile.
func TestALargeFileComesInPiecesAndHoldsNobodyUp(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	pat := w.joined(admin, "Pat", office.Member, true)

	big := make([]byte, 3<<20)
	for i := range big {
		big[i] = byte(i * 7)
	}

	must[library.Entry](t)(admin.Publish(library.Document, "handbook.pdf", big))

	// Every piece takes longer than a short step may, and all of them
	// together far longer than a long one.
	var pieces atomic.Int64

	pat.Wait, pat.LongWait = 150*time.Millisecond, 300*time.Millisecond
	slowPieces(pat, 40*time.Millisecond, &pieces)

	into := filepath.Join(t.TempDir(), "office")
	done := make(chan error, 1)

	go func() {
		_, err := pat.Mirror(into)
		done <- err
	}()

	// While it comes over, a look at the folder is answered.
	time.Sleep(100 * time.Millisecond)

	for i := 0; i < 3; i++ {
		pat.Refresh()

		if st := pat.Status(); st.Reach != "reachable" {
			t.Fatalf("a look beside a large file being brought over: %s (%s)", st.Reach, st.AwayWhy)
		}

		time.Sleep(50 * time.Millisecond)
	}

	if err := <-done; err != nil {
		t.Fatalf("the large file did not come over: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(into, "documents", "handbook.pdf"))
	if err != nil || len(got) != len(big) {
		t.Fatalf("the mirror's copy: %d bytes, %v", len(got), err)
	}

	if pieces.Load() < 6 {
		t.Errorf("3 MB came over in %d pieces", pieces.Load())
	}
}
