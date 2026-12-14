package finder

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

/*
 * Budget is what the daily look may take of the computer.
 *
 * Processor: at most CPUShare of one core, measured over the look, by
 * resting after each batch of folders as long as it needs to. Disk: at
 * most FoldersASecond folders read a second, which is what the disk sees
 * of it (a folder's names, and for a brain its small marker and a read of
 * its database without a lock). The look stops when the person is using
 * the program, the computer runs on battery or is busy with something
 * else, and is taken up again where it stopped.
 */
type Budget struct {
	CPUShare       float64
	FoldersASecond int

	// Rest is how long it waits between two looks at whether it may go
	// on; Give up after this long of waiting, and finish another day.
	Rest   time.Duration
	GiveUp time.Duration
}

// The daily look's budget.
const (
	SweepCPUShare       = 0.05
	SweepFoldersASecond = 150
	SweepBatch          = 512
)

func (b Budget) withDefaults() Budget {
	if b.CPUShare == 0 {
		b.CPUShare = SweepCPUShare
	}

	if b.FoldersASecond == 0 {
		b.FoldersASecond = SweepFoldersASecond
	}

	if b.Rest == 0 {
		b.Rest = 5 * time.Second
	}

	if b.GiveUp == 0 {
		b.GiveUp = 30 * time.Minute
	}

	return b
}

// ErrPaused stops the look where it is, to be taken up again.
var ErrPaused = errors.New("paused")

// PauseFile is the file whose presence asks the daily look to wait: the
// program writes it while the person uses it, and removes it after.
const PauseFile = "finder.pause"

// PausePath is where it is.
func PausePath() (string, error) {
	ix, err := IndexPath()
	if err != nil {
		return "", err
	}

	return filepath.Join(filepath.Dir(ix), PauseFile), nil
}

// Pause asks a running daily look to wait (true) or to go on (false).
func Pause(on bool) {
	p, err := PausePath()
	if err != nil {
		return
	}

	if on {
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		_ = os.WriteFile(p, nil, 0o600)

		return
	}

	_ = os.Remove(p)
}

func pausedByTheProgram() bool {
	p, err := PausePath()
	if err != nil {
		return false
	}

	_, err = os.Stat(p)

	return err == nil
}

// Report is what one daily look did and what it cost.
type Report struct {
	Looked   int           `json:"looked"`
	Brains   int           `json:"brains"`
	Skills   int           `json:"skills"`
	Done     bool          `json:"done"`
	Took     time.Duration `json:"took"`
	CPU      time.Duration `json:"cpu"`
	Waited   time.Duration `json:"waited"`
	ReadByte int64         `json:"read_bytes"`
}

/*
 * SweepNow is the daily look, in this process: from where the last one
 * stopped, or from the beginning, a batch of folders at a time, within
 * the budget, writing down where it got to after every batch. busy may be
 * nil (the program says so through the pause file instead).
 */
func SweepNow(ctx context.Context, keys Keys, budget Budget, busy func() bool) Report {
	budget = budget.withDefaults()

	start := time.Now()
	cpu0 := cpuTime()
	io0 := bytesRead()

	var rep Report

	ix := LoadIndex()
	left := ix.Sweep.Left

	if len(left) == 0 {
		for _, p := range Places() {
			p.Depth = 0
			left = append(left, p)
		}

		_ = UpdateIndex(func(ix *Index) { ix.Sweep.Started = time.Now(); ix.Sweep.Looked = 0 })
	}

	known := map[string]Brain{}
	for _, b := range ix.Brains {
		known[b.Path] = b
	}

	foundBrains := map[string]bool{}

	waitWhile := func(ctx context.Context) error {
		waited := time.Duration(0)

		for mayNotGoOn(busy) {
			if waited >= budget.GiveUp {
				return ErrPaused
			}

			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(budget.Rest):
			}

			waited += budget.Rest
			rep.Waited += budget.Rest
		}

		return nil
	}

	pace := func(ctx context.Context, looked int) error {
		if err := waitWhile(ctx); err != nil {
			return err
		}

		// The processor: rest until this look has used no more than its
		// share of the time since it began.
		if used := cpuTime() - cpu0; used > 0 {
			if need := time.Duration(float64(used)/budget.CPUShare) - time.Since(start); need > 0 {
				if err := sleep(ctx, need); err != nil {
					return err
				}
			}
		}

		// The disk: no more folders a second than allowed.
		if need := time.Duration(float64(rep.Looked+looked)/float64(budget.FoldersASecond)*float64(time.Second)) - time.Since(start); need > 0 {
			if err := sleep(ctx, need); err != nil {
				return err
			}
		}

		return nil
	}

	for len(left) > 0 {
		if err := waitWhile(ctx); err != nil {
			break
		}

		var hits []Hit

		p := Walk(ctx, left, Limits{Depth: SweepDepth, Most: SweepBatch, Pace: pace}, func(h Hit) { hits = append(hits, h) })
		rep.Looked += p.Looked

		var brains []Brain

		var skills []Skills

		for _, h := range hits {
			switch h.Kind {
			case KindBrain, KindCopy:
				foundBrains[h.Path] = true
				brains = append(brains, inspectIfChanged(h.Path, known, keys))
			case KindSkills:
				skills = append(skills, ReadSkills(h.Path))
			}
		}

		rep.Brains += len(brains)
		rep.Skills += len(skills)
		left = p.Left

		_ = UpdateIndex(func(ix *Index) {
			for _, b := range brains {
				ix.Note(b)
			}

			for _, s := range skills {
				ix.NoteSkills(s)
			}

			ix.Sweep.Left = left
			ix.Sweep.Looked += p.Looked
		})

		if p.Stopped == "paused" || p.Stopped == "cancelled" {
			break
		}
	}

	rep.Done = len(left) == 0
	rep.Took = time.Since(start)
	rep.CPU = cpuTime() - cpu0
	rep.ReadByte = bytesRead() - io0

	_ = UpdateIndex(func(ix *Index) {
		if rep.Done {
			ix.Sweep.Last = time.Now()
			ix.Sweep.Left = nil

			// A brain the index knew that this whole look did not find,
			// and whose marker is not there: gone from the list.
			kept := ix.Brains[:0]

			for _, b := range ix.Brains {
				if foundBrains[b.Path] {
					kept = append(kept, b)

					continue
				}

				if _, err := os.Stat(filepath.Join(b.Path, Marker)); err == nil {
					kept = append(kept, b)
				}
			}

			ix.Brains = kept
		}

		ix.Add(Event{What: sweepLine(rep)})
	})

	return rep
}

func sweepLine(r Report) string {
	state := "stopped, to go on later"
	if r.Done {
		state = "done"
	}

	return "daily look " + state + ": " + strconv.Itoa(r.Looked) + " folders, " + strconv.Itoa(r.Brains) + " brains, " +
		strconv.Itoa(r.Skills) + " skills folders, " + r.Took.Round(time.Second).String() + ", processor " +
		r.CPU.Round(time.Millisecond).String()
}

/*
 * inspectIfChanged reads a brain again only when its files changed since
 * the index last saw it: most days, a stat and nothing more.
 */
func inspectIfChanged(path string, known map[string]Brain, keys Keys) Brain {
	if was, ok := known[path]; ok && was.Trouble == "" {
		var bytes int64

		var last time.Time

		for _, f := range []string{Database, Database + "-wal"} {
			if info, err := os.Stat(filepath.Join(path, f)); err == nil {
				bytes += info.Size()

				if info.ModTime().After(last) {
					last = info.ModTime()
				}
			}
		}

		if bytes == was.Bytes && last.Equal(was.LastChange) {
			return was
		}
	}

	return Inspect(path, keys)
}

// mayNotGoOn: the program asked it to wait, the person is busy, the
// computer is on battery or busy with something else.
func mayNotGoOn(busy func() bool) bool {
	return pausedByTheProgram() || (busy != nil && busy()) || computerBusy()
}

// computerBusy is the computer on battery or busy with something else; a
// variable so a test can say what the computer is doing.
var computerBusy = func() bool { return onBattery() || loadIsHigh() }

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
