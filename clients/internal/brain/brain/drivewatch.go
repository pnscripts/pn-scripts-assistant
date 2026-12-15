package brain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/brain/store"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/paths"
)

/*
 * Noticing that the brain's own drive has been pulled out.
 *
 * Everything the brain does — remembering, recalling, even the record of the
 * conversation on screen — is a write to a file on the drive it lives on. When
 * that drive is a removable one it can leave in the middle of any of them,
 * and what happened then was nothing: no message, no pause, just writes
 * failing one at a time somewhere behind an interface that carried on looking
 * like it was working. The worst of it is that the failure is invisible in the
 * one direction that matters, since a brain that cannot save what it learns
 * still answers perfectly well.
 *
 * Checked rather than waited on. inotify does not fire for a disappearing
 * mount point, and polling a single stat every few seconds costs nothing
 * against being wrong about whether the last hour was recorded.
 */

// HowOftenToCheckTheDrive is the gap between stats. Long enough to be free,
// short enough that nobody has a long conversation with a brain that cannot
// keep it.
const HowOftenToCheckTheDrive = 4 * time.Second

type driveState struct {
	mu    sync.Mutex
	gone  bool
	since time.Time

	// marker is the brain's own marker as last read, so it is read again
	// only when another file is at its place; other: another brain was
	// seen at the place (said once in the log, not every look).
	marker os.FileInfo
	other  bool

	// twins are the places with the very same numbers seen with the brain
	// (paths.Twins), looked for again only when the index of what was found
	// changed (twinIndex) or a twin seen goes; copy is the brain's copy
	// number, read once.
	twins     []string
	twinIndex string
	copy      string
	twinAhead bool

	// notWhole: the database back at the place was seen still being
	// copied (said once in the log, not every look).
	notWhole bool

	// lastLook is the sizes and times at the brain's place at the last
	// look while it was back but not yet opened (placeSettled).
	lastLook string

	// zeros is how many settled looks saw the write-ahead file's last
	// frame still zeros (review 23.2).
	zeros int
}

var errStillFilling = errors.New("the brain's write-ahead file at its place is still being filled")

// zerosSeen counts one more settled look at a write-ahead file whose last
// frame is still zeros, and says how many there have been.
func (b *Brain) zerosSeen() int {
	b.drive.mu.Lock()
	defer b.drive.mu.Unlock()

	b.drive.zeros++

	return b.drive.zeros
}

var errStillChanging = errors.New("the brain at its place is still changing")

/*
 * zerosWaitedFor is how many looks a write-ahead file whose last frame is
 * still zeros is waited for (review 23.2: a copier that set the whole size
 * first and fills it after); past it, the zeros are taken for what a power
 * cut left, and SQLite drops them.
 */
const zerosWaitedFor = 15

/*
 * placeSettled reports whether the database, its write-ahead and shared
 * memory files and the marker have the same sizes and times as at the
 * last look: nothing is
 * writing there any more. Looks are HowOftenToCheckTheDrive apart, more
 * than the 2 s a FAT stick keeps times to.
 */
func (b *Brain) placeSettled(db string) bool {
	now := ""

	for _, p := range []string{db, db + "-wal", db + "-shm", filepath.Join(b.Root, finder.Marker)} {
		if info, err := os.Stat(p); err == nil {
			now += fmt.Sprintf("%d/%d ", info.Size(), info.ModTime().UnixNano())
		} else {
			now += "- "
		}
	}

	b.drive.mu.Lock()
	defer b.drive.mu.Unlock()

	settled := b.drive.lastLook == now
	b.drive.lastLook = now

	// The looks at a log still zeros are counted in a row (review 24.1).
	if !settled {
		b.drive.zeros = 0
	}

	return settled
}

// wasGone reports whether the drive was missed at the last look.
func (b *Brain) wasGone() bool {
	b.drive.mu.Lock()
	defer b.drive.mu.Unlock()

	return b.drive.gone
}

// notWholeOnce says once in the log that the database back at the
// brain's place is not all there yet.
func (b *Brain) notWholeOnce(err error) {
	b.drive.mu.Lock()
	first := !b.drive.notWhole
	b.drive.notWhole = true
	b.drive.mu.Unlock()

	if first {
		b.Log.Warn("the brain is back at its place but not all there yet; waiting for it to be whole",
			"root", b.Root, "error", err)
	}
}

// DriveGone reports whether the place the brain keeps everything has stopped
// being reachable, and since when.
func (b *Brain) DriveGone() (bool, time.Time) {
	b.drive.mu.Lock()
	defer b.drive.mu.Unlock()

	return b.drive.gone, b.drive.since
}

/*
 * rootIsThere asks the only question that matters, in the cheapest way.
 *
 * The marker file rather than the directory: an unmounted drive very often
 * leaves its mount point behind as an empty directory owned by root, so the
 * folder existing proves nothing. The marker is written by this program and is
 * on the drive itself, so it goes when the drive does.
 */
func (b *Brain) rootIsThere() bool {
	if b.Root == "" {
		return true
	}

	place := filepath.Join(b.Root, finder.Marker)

	info, err := os.Stat(place)
	if err != nil {
		return false
	}

	/*
	 * And it is this brain (review 4.1). Another stick with the same
	 * drive name comes at the same place, and a brain in the same folder
	 * on it has a marker too: opened, it would be taken for this brain and
	 * given what was said while the drive was out. A marker naming another
	 * brain, or one that is not a marker, is the drive still away. Read
	 * only while the drive is missed or the file at the place is another
	 * one, so the look every few seconds stays one stat.
	 */
	if b.Finding.ID == "" {
		return true
	}

	b.drive.mu.Lock()
	seen := b.drive.marker
	gone := b.drive.gone
	b.drive.mu.Unlock()

	if !gone && seen != nil && os.SameFile(seen, info) && !b.DB.Replaced() {
		return true
	}

	ok := b.ourMarker(place)
	if ok {
		b.drive.mu.Lock()
		b.drive.marker = info
		b.drive.mu.Unlock()
	}

	return ok
}

// ourMarker reports whether the marker at place names the open brain.
func (b *Brain) ourMarker(place string) bool {
	f, err := os.Open(place)
	if err != nil {
		return false
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, finder.MostMarkerBytes+1))
	if err != nil || len(raw) > finder.MostMarkerBytes {
		return false
	}

	mark, err := finder.ParseMarker(raw)
	ours := err == nil && mark.ID == b.Finding.ID

	b.drive.mu.Lock()
	first := !ours && !b.drive.other
	b.drive.other = !ours
	b.drive.mu.Unlock()

	if first {
		b.Log.Warn("another brain is where the brain's drive was; waiting for the drive",
			"root", b.Root, "id", mark.ID, "error", err)
	}

	return ours
}

func (b *Brain) watchTheDrive(ctx context.Context) {
	tick := time.NewTicker(HowOftenToCheckTheDrive)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case <-tick.C:
			b.lookAtTheDrive()
		}
	}
}

// lookAtTheDrive is one look of watchTheDrive.
func (b *Brain) lookAtTheDrive() {
	there := b.rootIsThere()

	/*
	 * Soak 12h-1: what is back at the brain's place is opened again only
	 * when its database is all there. One still being copied back (the
	 * marker first, the database half written) is the drive still away:
	 * nothing is read from it for its numbers, and nothing written.
	 */
	/*
	 * Review 22.1 and 23.1: what is back is opened only once the place has
	 * stopped changing: the same sizes and times at two looks in a row
	 * (one look, a few seconds, on every plug-in). A copier that walks the
	 * folder in its own order may finish the database, copy other files,
	 * and write the write-ahead file last; one that paused on a frame
	 * boundary looks whole. A shape that is not whole is a reason to wait,
	 * never to refuse for good: a torn tail left by a drive pulled out
	 * mid-write is SQLite's to drop.
	 */
	settled := false

	if there && b.Root != "" && (b.wasGone() || b.DB.Replaced()) {
		db := filepath.Join(b.Root, "brain.sqlite")
		settled = b.placeSettled(db)

		err := store.LooksWhole(db)

		if !settled {
			there = false

			if err == nil {
				err = errStillChanging
			}

			b.notWholeOnce(err)
		} else if !store.WALTailWritten(db) && b.zerosSeen() <= zerosWaitedFor {
			// Review 23.2: its size set first, still being filled.
			there = false

			b.notWholeOnce(errStillFilling)
		}
	}

	/*
	 * Owner 14.12.2026: what is back at the brain's place is opened again
	 * only when its numbers agree with what this computer knows of the
	 * brain: the storage it was on and how far it was written. A clone of
	 * the drive or an older copy is the drive still away, and the person
	 * is told once (starting again asks them which to open).
	 */
	if there && b.Finding.ID != "" && !b.Finding.Borrowed {
		b.drive.mu.Lock()
		missed := b.drive.gone
		b.drive.mu.Unlock()

		if missed || b.DB.Replaced() {
			if v := paths.CheckAt(b.Finding.ID, b.Root); !v.OK {
				there = false

				b.tell(Notice{What: "ask", Was: b.Root, Now: v.Why})
			}
		}
	}

	/*
	 * Coordinator 14.12.2026 (a): another place with the very same
	 * numbers is there with it. Neither is written: the brain is held
	 * back as while its drive is away, and the person told once.
	 */
	if there && b.Finding.ID != "" && !b.Finding.Borrowed {
		if twins, ahead := b.twinsNow(); len(twins) > 0 {
			/*
			 * Held back only by one written further than the brain (it
			 * has been the brain there since, review 8.2); one as far as
			 * the brain is told about, and the brain's next write makes
			 * it the older copy, asked about if it is ever opened.
			 */
			if ahead {
				there = false
			}

			b.tell(Notice{What: "ask", Was: b.Root, Now: paths.WhyTwin})
		}
	}

	b.drive.mu.Lock()
	was := b.drive.gone
	b.drive.gone = !there

	if !there && !was {
		b.drive.since = time.Now()
	}

	b.drive.mu.Unlock()

	if !there && !was {
		b.Log.Error("the drive holding the brain is not there any more",
			"root", b.Root)
	}

	/*
	 * And when it comes back, open it again.
	 *
	 * This used to be a log line and nothing else, on the belief that
	 * SQLite would find the file again by path on the next write. It
	 * does not. A connection holds the file it opened — the inode, not
	 * the name — so after the drive returns the old connection is
	 * still writing to the disk that left, while any connection opened
	 * afterwards writes to the file that is actually there. The brain
	 * then holds two databases and disagrees with itself about what it
	 * knows, which is worse than the outage it was recovering from.
	 *
	 * Measured, not assumed: writes on the surviving connection report
	 * success the whole time the folder is gone.
	 */
	/*
	 * Back between two looks (review 2.7): never seen gone, but the file
	 * at the brain's place is not the one open. The same as coming back.
	 */
	replaced := there && !was && b.DB.Replaced()

	if there && (was || replaced) {
		reopen := b.DB.Reopen
		if settled {
			reopen = b.DB.ReopenSettled
		}

		if err := reopen(); err != nil {
			/*
			 * Not opened: the drive still counts as away, so what is said
			 * meanwhile goes to the journal and not to the file that
			 * left, and the next look tries again.
			 */
			b.drive.mu.Lock()
			if !b.drive.gone {
				b.drive.gone = true
				if b.drive.since.IsZero() || !was {
					b.drive.since = time.Now()
				}
			}
			b.drive.mu.Unlock()

			if errors.Is(err, store.ErrNotWhole) {
				b.notWholeOnce(err)

				return
			}

			b.Log.Error("the drive is back but the database would not open",
				"root", b.Root, "error", err)

			return
		}

		b.drive.mu.Lock()
		b.drive.notWhole = false
		b.drive.lastLook = ""
		b.drive.zeros = 0
		b.drive.mu.Unlock()

		b.Log.Info("the drive is back", "root", b.Root)

		// Held back before and opened now: told again if it is held back
		// another time (review 6.4).
		_ = finder.UpdateIndex(func(ix *finder.Index) { ix.Untell("ask\x00" + b.Root + "\x00") })

		// What was said while it was away is in the journal on this
		// computer: written into the brain now, once.
		b.replayAndSettle()
	}
}

/*
 * twinsNow is the places with the very same numbers as the open brain,
 * kept light for a look every few seconds: a twin seen is looked at again
 * (two stats) until it goes; otherwise the index of what this computer
 * found is read only when it changed (one stat), which is where a drive
 * plugged in or a look's find comes in.
 */
func (b *Brain) twinsNow() (twins []string, ahead bool) {
	b.drive.mu.Lock()
	held := b.drive.twins
	seenIndex := b.drive.twinIndex
	copy := b.drive.copy
	b.drive.mu.Unlock()

	var still []string

	for _, at := range held {
		if _, err := os.Stat(filepath.Join(at, finder.Marker)); err != nil {
			continue
		}

		if _, err := os.Stat(filepath.Join(at, "brain.sqlite")); err == nil {
			still = append(still, at)
		}
	}

	index := "none"
	if path, err := finder.IndexPath(); err == nil {
		if info, err := os.Stat(path); err == nil {
			index = fmt.Sprintf("%d/%d", info.ModTime().UnixNano(), info.Size())
		}
	}

	if len(still) == len(held) && index == seenIndex && seenIndex != "" {
		b.drive.mu.Lock()
		ahead = b.drive.twinAhead
		b.drive.mu.Unlock()

		return still, ahead && len(still) > 0
	}

	// Read in place, never written from here (review 8.6).
	if copy == "" {
		if id, err := store.IdentityOf(filepath.Join(b.Root, "brain.sqlite")); err == nil {
			copy = id.Copy
		}
	}

	twins = paths.Twins(b.Finding.ID, copy, b.Root, false)
	ahead = len(twins) > 0 && len(paths.TwinsAhead(b.Finding.ID, copy, b.Root)) > 0

	b.drive.mu.Lock()
	b.drive.twins, b.drive.twinIndex, b.drive.copy, b.drive.twinAhead = twins, index, copy, ahead
	b.drive.mu.Unlock()

	return twins, ahead
}
