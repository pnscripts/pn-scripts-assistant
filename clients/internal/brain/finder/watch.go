package finder

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"
)

/*
 * Watching, lightly.
 *
 * Owner, 14.12.2026: the brains, skills and the rest may be in different
 * places, so the assistant checks everything by itself, maybe every time,
 * "без обаче да товари". So:
 *
 *   - At a start, nothing is walked: the index (found.json) is read, and
 *     only what it names is looked at, one stat each, a minute after the
 *     start (Refresh).
 *   - Then the program is told when something changes instead of looking:
 *     a drive plugged in or out (the kernel's mount table, mounts_*.go),
 *     a folder holding a known brain or skills renamed, moved or removed
 *     (inotify on Linux, notify_*.go). Only what changed is looked at.
 *   - Once a day the whole computer is looked through (the sweep): in a
 *     process of its own at the lowest priority for processor and disk,
 *     within a budget of both, paused whenever the person is using the
 *     program, on battery or under load, and taken up again where it
 *     stopped.
 *
 * Nothing is ever written into what is found. What the watch learns goes
 * into the index, and what the person must know is said once (Told).
 */

// Changes is what a watch tells the program about.
type Changes struct {
	// BrainGone is the open brain's folder that is not there any more,
	// and BrainAt where the same brain (by id, and by contents) is now,
	// when it was found; empty when it was not (yet).
	BrainGone func(was, now string)

	// SkillsMoved is a skills folder the brain reads from that is gone,
	// and where the same skills are now.
	SkillsMoved func(was, now string)

	// Event is everything else worth a line in the record.
	Event func(Event)
}

// Watch is the light watch over everything the finder knows.
type Watch struct {
	// Open is the brain this program has open: its folder and id.
	Open func() (path, id string)

	// SkillFolders are the skills folders the brain reads from.
	SkillFolders func() []string

	// Busy reports whether the person is using the program now: nothing
	// is looked into while they are, beyond one stat.
	Busy func() bool

	// Sweep starts the daily look in a process of its own and waits for
	// it; nil looks in this process (tests).
	Sweep func(ctx context.Context) error

	Keys    Keys
	Changes Changes

	/*
	 * AnotherDrive reports that the drive a path is on is plugged in and
	 * known by its numbers to be another storage than the brain's (a
	 * stick with the same name): the brain's drive is then away (review
	 * 17.2). Nil: never known.
	 */
	AnotherDrive func(path string) bool

	// Every is how often the watch wakes to look at its clock and its
	// events; DayEvery how long between two sweeps.
	Every    time.Duration
	DayEvery time.Duration

	mu      sync.Mutex
	pending map[string]bool

	// The open brain's database file, by what it is (not its name): a
	// brain renamed or moved within its drive keeps it.
	open    fileKey
	hasOpen bool
}

// Defaults for a Watch.
const (
	WatchEvery = 30 * time.Second
	SweepEvery = 24 * time.Hour
)

/*
 * Run watches until ctx ends. The first look is a minute after the start
 * (a start is never slowed by it), and only at what the index names.
 */
func (w *Watch) Run(ctx context.Context) {
	if w.Every == 0 {
		w.Every = WatchEvery
	}

	if w.DayEvery == 0 {
		w.DayEvery = SweepEvery
	}

	w.pending = map[string]bool{}

	select {
	case <-ctx.Done():
		return
	case <-time.After(minDuration(time.Minute, w.Every)):
	}

	w.Refresh(ctx)

	changed := make(chan string, 64)

	go watchMounts(ctx, changed)
	go watchFolders(ctx, w.folders, changed)

	tick := time.NewTicker(w.Every)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case dir := <-changed:
			w.mu.Lock()
			w.pending[dir] = true
			w.mu.Unlock()

		case <-tick.C:
			if w.Busy != nil && w.Busy() {
				continue
			}

			w.lookAtPending(ctx)

			if due(w.DayEvery) {
				w.sweep(ctx)
			}
		}
	}
}

// due reports whether the daily look is due.
func due(every time.Duration) bool {
	ix := LoadIndex()

	return len(ix.Sweep.Left) > 0 || time.Since(ix.Sweep.Last) >= every
}

func (w *Watch) sweep(ctx context.Context) {
	if w.Sweep != nil {
		if err := w.Sweep(ctx); err != nil && w.Changes.Event != nil {
			w.Changes.Event(Event{What: "the daily look stopped: " + err.Error()})
		}

		return
	}

	_ = SweepNow(ctx, w.Keys, Budget{}, w.Busy)
}

/*
 * folders is what is watched for changes: the folder of every brain and
 * skills folder the index knows, and the folder each is in (a rename or a
 * move shows there).
 */
func (w *Watch) folders() []string {
	seen := map[string]bool{}

	var out []string

	add := func(p string) {
		for _, d := range []string{p, filepath.Dir(p)} {
			if d != "" && !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}

	ix := LoadIndex()

	for _, b := range ix.Brains {
		if !b.Temporary {
			add(b.Path)
		}
	}

	for _, s := range ix.Skills {
		add(s.Path)
	}

	if w.Open != nil {
		if p, _ := w.Open(); p != "" {
			add(p)
		}
	}

	if w.SkillFolders != nil {
		for _, s := range w.SkillFolders() {
			add(s)
		}
	}

	return out
}

/*
 * Refresh looks at everything the index names, one stat each, and writes
 * down what is gone and what is back. Then it follows what went.
 */
func (w *Watch) Refresh(ctx context.Context) {
	var gone []string

	_ = UpdateIndex(func(ix *Index) {
		for i := range ix.Skills {
			s := &ix.Skills[i]
			_, err := os.Stat(s.Path)

			switch {
			case err != nil && !s.Gone:
				s.Gone = true
				ix.Add(Event{What: "skills folder gone", Path: s.Path})
				gone = append(gone, s.Path)
			case err == nil && s.Gone:
				s.Gone = false
				s.LastThere = time.Now()
				ix.Add(Event{What: "skills folder back", Path: s.Path})
			case err == nil:
				s.LastThere = time.Now()
			}
		}

		ix.Seen = time.Now()
	})

	w.followTheOpenBrain(ctx)
	w.followSkills(ctx, gone)
}

// lookAtPending looks at the folders events named since the last time.
func (w *Watch) lookAtPending(ctx context.Context) {
	w.mu.Lock()
	dirs := w.pending
	w.pending = map[string]bool{}
	w.mu.Unlock()

	if len(dirs) == 0 {
		return
	}

	var start []Pending
	for d := range dirs {
		if _, err := os.Stat(d); err == nil {
			start = append(start, Pending{Path: d})
		}
	}

	found := Look(ctx, start, Limits{Depth: QuickDepth, Most: QuickMost, Until: time.Now().Add(QuickTime)}, w.Keys)

	_ = UpdateIndex(func(ix *Index) {
		for _, b := range found.Brains {
			ix.Note(b)
		}

		for _, s := range found.Skills {
			ix.NoteSkills(s)
		}
	})

	w.Refresh(ctx)
}

/*
 * followTheOpenBrain: the open brain's folder is gone (moved, renamed,
 * its drive pulled out). Where the same brain is now is looked for (the
 * index, then the places a brain is kept); BrainGone is told either way.
 */
func (w *Watch) followTheOpenBrain(ctx context.Context) {
	if w.Open == nil || w.Changes.BrainGone == nil {
		return
	}

	path, id := w.Open()
	if path == "" || id == "" {
		return
	}

	if _, err := os.Stat(filepath.Join(path, Marker)); err == nil {
		if info, err := os.Stat(filepath.Join(path, Database)); err == nil {
			if k, ok := keyOf(filepath.Join(path, Database), info); ok {
				w.mu.Lock()
				w.open, w.hasOpen = k, true
				w.mu.Unlock()
			}
		}

		return
	}

	// A drive pulled out is not a move: the drive watch says so and the
	// journal keeps the conversation (brain/journal.go).
	if OnADriveThatIsAway(path) || (w.AnotherDrive != nil && w.AnotherDrive(path)) {
		return
	}

	found := Quick(ctx, w.Keys)

	var same []Brain

	for _, b := range found.Brains {
		if b.ID == id && b.Ordinary() && filepath.Clean(b.Path) != filepath.Clean(path) {
			same = append(same, b)
		}
	}

	// The same database file, moved or renamed: certainly this brain.
	w.mu.Lock()
	open, hasOpen := w.open, w.hasOpen
	w.mu.Unlock()

	for _, b := range same {
		if info, err := os.Stat(filepath.Join(b.Path, Database)); err == nil && hasOpen {
			if k, ok := keyOf(filepath.Join(b.Path, Database), info); ok && k == open {
				w.Changes.BrainGone(path, b.Path)

				return
			}
		}
	}

	/*
	 * Otherwise only when the place it was in is still there (a folder
	 * moved by hand, by copying): when that is gone too it is a drive
	 * that left, wherever it was mounted, and a copy elsewhere is not
	 * taken for it.
	 */
	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		return
	}

	if d, ok := oneOf(same); ok {
		w.Changes.BrainGone(path, d.Open)

		return
	}

	w.Changes.BrainGone(path, "")
}

// followSkills finds, for each skills folder gone, the same skills
// elsewhere (by fingerprint).
func (w *Watch) followSkills(ctx context.Context, gone []string) {
	if len(gone) == 0 || w.Changes.SkillsMoved == nil {
		return
	}

	ix := LoadIndex()
	prints := map[string]string{}

	for _, s := range ix.Skills {
		if s.Print != "" {
			prints[s.Path] = s.Print
		}
	}

	found := Quick(ctx, w.Keys)

	for _, was := range gone {
		want := prints[was]
		if want == "" {
			continue
		}

		for _, s := range found.Skills {
			if s.Print == want && s.Path != was {
				w.Changes.SkillsMoved(was, s.Path)

				break
			}
		}
	}
}

// NoteSkills puts a skills folder as found now in the index.
func (ix *Index) NoteSkills(s Skills) {
	for i := range ix.Skills {
		if ix.Skills[i].Path == s.Path {
			ix.Skills[i] = s

			return
		}
	}

	ix.Skills = append(ix.Skills, s)
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}

	return b
}
