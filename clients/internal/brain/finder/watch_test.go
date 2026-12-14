package finder

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

// idleComputer says the computer is on mains and not busy, for one test.
func idleComputer(t *testing.T) {
	was := computerBusy
	computerBusy = func() bool { return false }

	t.Cleanup(func() { computerBusy = was })
}

// tree makes n folders three deep under root, with a brain at the end.
func tree(t *testing.T, root string, n int) {
	t.Helper()

	for i := 0; i < n; i++ {
		if err := os.MkdirAll(filepath.Join(root, "a"+itoa3(i%40), "b"+itoa3(i), "c"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func itoa3(i int) string {
	return string(rune('0'+i/100%10)) + string(rune('0'+i/10%10)) + string(rune('0'+i%10))
}

/*
 * The daily look keeps to its budget: no more than its share of the
 * processor over the whole look, no more folders a second than allowed.
 * Measured on a tree of a few thousand folders, with a share and a rate
 * small enough that a look that ignored them would be far over.
 */
func TestTheDailyLookKeepsToItsBudget(t *testing.T) {
	if testing.Short() || raceOn {
		t.Skip("measures time; not under -short or the race detector")
	}

	keptHere(t)
	idleComputer(t)

	root := t.TempDir()
	t.Setenv("PN_SCRIPTS_ASSISTANT_SEARCH_PATHS", root)
	accountAt(t, t.TempDir())

	tree(t, root, 900)
	brainAt(t, filepath.Join(root, "a007", "b007", "c", "brain"), "77", []string{"x"}, nil)

	budget := Budget{CPUShare: 0.10, FoldersASecond: 1500}
	rep := SweepNow(context.Background(), nil, budget, nil)

	if !rep.Done || rep.Brains != 1 {
		t.Fatalf("the look did not finish or did not find the brain: %+v", rep)
	}

	share := float64(rep.CPU) / float64(rep.Took)
	rate := float64(rep.Looked) / rep.Took.Seconds()

	t.Logf("%d folders in %v, processor %v (%.1f %%), %.0f folders a second", rep.Looked, rep.Took, rep.CPU, share*100, rate)

	// A little over is the last batch's own work, measured after it.
	if share > budget.CPUShare*1.5 {
		t.Errorf("the look used %.1f %% of a core, its budget is %.1f %%", share*100, budget.CPUShare*100)
	}

	if rate > float64(budget.FoldersASecond)*1.1 {
		t.Errorf("%.0f folders a second, the budget is %d", rate, budget.FoldersASecond)
	}

	ix := LoadIndex()
	if ix.Sweep.Last.IsZero() || len(ix.Sweep.Left) != 0 || len(ix.Brains) != 1 {
		t.Errorf("the index after the look: %+v", ix.Sweep)
	}
}

// The program's word, the person's use and a full computer pause it; it
// goes on from where it stopped.
func TestTheDailyLookWaitsAndGoesOnWhereItStopped(t *testing.T) {
	keptHere(t)
	idleComputer(t)
	idleComputer(t)

	root := t.TempDir()
	t.Setenv("PN_SCRIPTS_ASSISTANT_SEARCH_PATHS", root)
	accountAt(t, t.TempDir())

	tree(t, root, 1200)
	brainAt(t, filepath.Join(root, "a039", "b1199", "c", "brain"), "78", nil, nil)

	var mu sync.Mutex

	busy := false
	looked := 0

	isBusy := func() bool {
		mu.Lock()
		defer mu.Unlock()

		looked++
		if looked == 8 {
			busy = true
		}

		return busy
	}

	first := SweepNow(context.Background(), nil, Budget{CPUShare: 1, FoldersASecond: 1 << 20, Rest: time.Millisecond, GiveUp: 20 * time.Millisecond}, isBusy)

	if first.Done || first.Looked == 0 {
		t.Fatalf("the person was busy and the look went on: %+v", first)
	}

	if ix := LoadIndex(); len(ix.Sweep.Left) == 0 || !ix.Sweep.Last.IsZero() {
		t.Fatalf("where it stopped was not written down")
	}

	// The program's own word: the pause file.
	Pause(true)

	held := SweepNow(context.Background(), nil, Budget{CPUShare: 1, FoldersASecond: 1 << 20, Rest: time.Millisecond, GiveUp: 10 * time.Millisecond}, nil)
	if held.Looked != 0 {
		t.Errorf("paused by the program, it looked at %d folders", held.Looked)
	}

	Pause(false)

	second := SweepNow(context.Background(), nil, Budget{CPUShare: 1, FoldersASecond: 1 << 20}, nil)

	if !second.Done || second.Brains != 1 {
		t.Fatalf("taken up again: %+v", second)
	}

	if total := first.Looked + second.Looked; total > 1+40+1200*2+5 {
		t.Errorf("%d folders looked at for a tree of %d: it began again instead of going on", total, 1+40+1200*2)
	}
}

/*
 * A skills folder moved by hand is found where it went, by what is in
 * it, and the program is told once.
 */
func TestASkillsFolderThatMovedIsFollowed(t *testing.T) {
	keptHere(t)

	home := t.TempDir()
	accountAt(t, home)
	t.Setenv("PN_SCRIPTS_ASSISTANT_SEARCH_PATHS", "")

	was := filepath.Join(home, ".claude", "skills")
	for _, n := range []string{"tidy", "plan"} {
		os.MkdirAll(filepath.Join(was, n), 0o700)
		os.WriteFile(filepath.Join(was, n, SkillFile), []byte("---\nname: "+n+"\n---\nsteps"), 0o644)
	}

	UpdateIndex(func(ix *Index) { ix.NoteSkills(ReadSkills(was)) })

	now := filepath.Join(home, "Documents", "my-skills")
	os.MkdirAll(filepath.Dir(now), 0o700)

	if err := os.Rename(was, now); err != nil {
		t.Fatal(err)
	}

	var moved [][2]string

	w := &Watch{Changes: Changes{SkillsMoved: func(a, b string) { moved = append(moved, [2]string{a, b}) }}}
	w.Refresh(context.Background())

	if len(moved) != 1 || moved[0] != [2]string{was, now} {
		t.Errorf("told %v, want the move from %s to %s", moved, was, now)
	}

	// The second look says nothing new.
	w.Refresh(context.Background())

	if len(moved) != 1 {
		t.Errorf("told again: %v", moved)
	}
}

/*
 * The open brain moved while the program runs: found where it went (by
 * id and contents) and the program told; a backup beside it is not taken
 * for it.
 */
func TestTheOpenBrainMovedIsFoundWhereItWent(t *testing.T) {
	keptHere(t)

	home := t.TempDir()
	accountAt(t, home)
	t.Setenv("PN_SCRIPTS_ASSISTANT_SEARCH_PATHS", "")

	open := filepath.Join(home, "brain")
	brainAt(t, open, "55", []string{"a"}, nil)

	now := filepath.Join(home, "Documents", "brain")
	os.MkdirAll(filepath.Dir(now), 0o700)
	os.Rename(open, now)

	var told [][2]string

	w := &Watch{
		Open:    func() (string, string) { return open, "55" },
		Changes: Changes{BrainGone: func(a, b string) { told = append(told, [2]string{a, b}) }},
	}
	w.Refresh(context.Background())

	if len(told) != 1 || told[0] != [2]string{open, now} {
		t.Errorf("told %v", told)
	}
}

/*
 * Review 1: a drive mounted where this computer does not know drives
 * leaves (the folder the brain was in is gone with it), and a backup and
 * an older copy of the brain are in the home folder: neither is followed.
 */
func TestADriveThatLeftIsNotFollowedToACopy(t *testing.T) {
	keptHere(t)

	home := t.TempDir()
	accountAt(t, home)
	t.Setenv("PN_SCRIPTS_ASSISTANT_SEARCH_PATHS", "")

	drive := filepath.Join(t.TempDir(), "elsewhere", "STICK")
	open := filepath.Join(drive, "brain")
	brainAt(t, open, "55", []string{"a"}, nil)
	brainAt(t, filepath.Join(home, "Brain-backup"), "55", []string{"a"}, nil)
	brainAt(t, filepath.Join(home, "Documents", "brain"), "55", []string{"a"}, nil)

	var told [][2]string

	w := &Watch{
		Open:    func() (string, string) { return open, "55" },
		Changes: Changes{BrainGone: func(a, b string) { told = append(told, [2]string{a, b}) }},
	}
	w.Refresh(context.Background())

	// The drive leaves.
	os.RemoveAll(filepath.Dir(drive))
	w.Refresh(context.Background())

	if len(told) != 0 {
		t.Errorf("a drive that left was followed: %v", told)
	}
}

// The same database file, renamed: followed even with a copy beside it.
func TestABrainRenamedIsFollowedByItsFileNotByACopy(t *testing.T) {
	keptHere(t)

	home := t.TempDir()
	accountAt(t, home)
	t.Setenv("PN_SCRIPTS_ASSISTANT_SEARCH_PATHS", "")

	open := filepath.Join(home, "brain")
	brainAt(t, open, "55", []string{"a"}, nil)
	brainAt(t, filepath.Join(home, "old", "brain"), "55", []string{"b"}, nil)

	var told [][2]string

	w := &Watch{
		Open:    func() (string, string) { return open, "55" },
		Changes: Changes{BrainGone: func(a, b string) { told = append(told, [2]string{a, b}) }},
	}
	w.Refresh(context.Background())

	now := filepath.Join(home, "Documents", "brain")
	os.MkdirAll(filepath.Dir(now), 0o700)
	os.Rename(open, now)
	w.Refresh(context.Background())

	if len(told) != 1 || told[0] != [2]string{open, now} {
		t.Errorf("told %v", told)
	}
}

// inotify: a rename in a watched folder is an event for that folder.
func TestARenameNextToAKnownBrainIsNoticed(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the events are Linux's")
	}

	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "brain"), 0o700)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	changed := make(chan string, 8)

	go watchFolders(ctx, func() []string { return []string{dir} }, changed)

	time.Sleep(200 * time.Millisecond)
	os.Rename(filepath.Join(dir, "brain"), filepath.Join(dir, "brain2"))

	select {
	case got := <-changed:
		if got != dir {
			t.Errorf("an event for %s, want %s", got, dir)
		}
	case <-time.After(5 * time.Second):
		t.Error("no event for a rename")
	}
}

// A computer on battery or busy with something else holds the look.
func TestABusyComputerHoldsTheDailyLook(t *testing.T) {
	keptHere(t)

	root := t.TempDir()
	t.Setenv("PN_SCRIPTS_ASSISTANT_SEARCH_PATHS", root)
	accountAt(t, t.TempDir())
	tree(t, root, 50)

	was := computerBusy
	computerBusy = func() bool { return true }

	t.Cleanup(func() { computerBusy = was })

	if rep := SweepNow(context.Background(), nil, Budget{Rest: time.Millisecond, GiveUp: 5 * time.Millisecond}, nil); rep.Looked != 0 {
		t.Errorf("looked at %d folders on a busy computer", rep.Looked)
	}
}

// accountAt puts the account's home and settings in home for one test,
// under the names every system reads them by.
func accountAt(t *testing.T, home string) {
	t.Helper()

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("APPDATA", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, ".local", "share"))
}
