package brain

import (
	"context"
	"path/filepath"
	"time"

	"pn-scripts-assistant/internal/brain/docindex"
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
 * readOwnDocuments reads the words of every document of its person that is
 * not in the index yet, bite after bite (readTheirs), under the conditions
 * of a round. No vector is made here.
 */
func (b *Brain) readOwnDocuments(ctx context.Context) {
	for ctx.Err() == nil && !b.readingHeld() {
		// Walked again each time: more may have been added meanwhile.
		roots, may := b.toIndex()

		// Nothing left, or nothing that would read: what ran out of time is
		// for the next round, not for this one again and again.
		if !may || !b.readTheirs(ctx, roots) {
			return
		}
	}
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
