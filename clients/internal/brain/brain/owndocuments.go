package brain

import (
	"context"
	"path/filepath"
	"time"

	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/quiethours"
)

/*
 * The person's own documents come before the guides the program carries.
 *
 * A folder of five documents added on the Documents screen waited behind
 * the learning from some ninety guides of the program's own, and the screen
 * said "No documents yet" for the minutes that took. Taking the text of a
 * document is quick (the learning and the vectors are what is slow), so it is
 * done first and at once: the documents are listed, and found by their
 * words, while the rest goes on at its own pace.
 */

// OwnEachBite is how many of its person's documents are read before the
// reading looks up again: a pause pressed meanwhile is seen here.
const OwnEachBite = 20

// OwnCountedFor is how long the number of documents waiting is believed
// before the folders are walked again for it. The screen asks every five
// seconds, and a folder may hold thousands.
const OwnCountedFor = 30 * time.Second

func (b *Brain) ownWake() chan struct{} {
	b.passageIdx.ownOnce.Do(func() { b.passageIdx.own = make(chan struct{}, 1) })

	return b.passageIdx.own
}

// PlaceAdded reads what a place holds now, not at the end of the wait.
func (b *Brain) PlaceAdded() {
	b.passageIdx.mu.Lock()
	b.passageIdx.ownCounted = time.Time{}
	b.passageIdx.mu.Unlock()

	select {
	case b.ownWake() <- struct{}{}:
	default:
	}

	b.wakeReading()
}

// keepOwnDocuments reads what was just added, also while a long round of
// learning is under way.
func (b *Brain) keepOwnDocuments(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-b.ownWake():
			b.readOwnDocuments(ctx)
		}
	}
}

/*
 * readOwnDocuments takes the text of every document of its person that is
 * not in the index yet, under the conditions of indexPassages. No vector is
 * made here. Reports whether it read anything.
 */
func (b *Brain) readOwnDocuments(ctx context.Context) bool {
	if b.DB == nil {
		return false
	}

	did := false

	for ctx.Err() == nil {
		if gone, _ := b.DriveGone(); gone || b.Settings().PauseReading {
			return did
		}

		if waits, _ := quiethours.Waits(b.QuietHours(), time.Now()); waits {
			return did
		}

		roots, err := b.documentRoots()
		if err != nil {
			return did
		}

		shipped := b.shippedGuides()

		bite, err := docindex.Take(learning.InBackground(ctx), b.DB, roots, nil, docindex.Model, docindex.Budget{
			Documents: OwnEachBite,
			Skip:      func(path string) bool { return shipped[path] },
			Tries:     &b.passageIdx.tries,
			Working:   func() { progress.Aside("learning", "Reading documents into the passage index") },
		})

		if bite.Read+bite.Unreadable > 0 {
			progress.BackgroundDone()

			did = true

			b.Log.Info("read the person's documents", "read", bite.Read, "unreadable", bite.Unreadable, "left to read", bite.LeftToRead)
		}

		if err != nil {
			b.Log.Warn("the person's documents could not be read", "error", err)

			return did
		}

		b.passageIdx.mu.Lock()
		b.passageIdx.ownLeft, b.passageIdx.ownCounted = bite.LeftToRead+bite.RanOut, time.Now()
		b.passageIdx.mu.Unlock()

		// Done, or nothing would read: what ran out of time is for the next
		// round, not for this one again and again.
		if bite.LeftToRead == 0 || bite.Read+bite.Unreadable == 0 {
			return did
		}
	}

	return did
}

// ownWaiting is how many of its person's documents are not read yet.
func (b *Brain) ownWaiting() int {
	b.passageIdx.mu.Lock()
	left, fresh := b.passageIdx.ownLeft, time.Since(b.passageIdx.ownCounted) < OwnCountedFor
	b.passageIdx.mu.Unlock()

	if fresh {
		return left
	}

	began := time.Now()

	roots, err := b.documentRoots()
	if err != nil {
		return left
	}

	waiting, err := docindex.Waiting(b.DB, roots, docindex.Model)
	if err != nil {
		return left
	}

	shipped := b.shippedGuides()
	left = 0

	for _, path := range waiting {
		if !shipped[filepath.Clean(path)] {
			left++
		}
	}

	b.passageIdx.mu.Lock()
	defer b.passageIdx.mu.Unlock()

	// A bite that ended meanwhile knows better.
	if b.passageIdx.ownCounted.After(began) {
		return b.passageIdx.ownLeft
	}

	b.passageIdx.ownLeft, b.passageIdx.ownCounted = left, time.Now()

	return left
}

// DocumentsWaitingIn is how many documents of a folder just added are not
// read yet: what its person is told is waiting is documents, not the two
// things the learning notes about each of them.
func (b *Brain) DocumentsWaitingIn(folder string) int {
	roots, err := b.documentRoots()
	if err != nil || b.DB == nil {
		return 0
	}

	var its []docindex.Root

	for _, r := range roots {
		if filepath.Clean(r.Path) == filepath.Clean(folder) {
			its = append(its, r)
		}
	}

	waiting, err := docindex.Waiting(b.DB, its, docindex.Model)
	if err != nil {
		return 0
	}

	return len(waiting)
}
