package brain

import (
	"context"
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/brain/learning"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
)

// SaysFor bounds how long one round looks who else says a memory.
const SaysFor = 20 * time.Second

/*
 * lookWhoElseSays finds the documents that say a memory of another one and
 * that an earlier version did not write down. It comes before anything is
 * read or forgotten, because that is when they are asked for.
 */
func (b *Brain) lookWhoElseSays(ctx context.Context) {
	if gone, _ := b.DriveGone(); gone || b.Learner == nil || b.readingHeld() {
		return
	}

	b.saysMu.Lock()
	defer b.saysMu.Unlock()

	if err := b.Learner.LookWhoElseSays(ctx, SaysFor, b.readingHeld); err != nil {
		b.Log.Warn("which documents say the same could not be looked up", "error", err)
	}
}

/*
 * Forgetting what is no longer there.
 *
 * Half of getting sharper is stopping being wrong, and a memory that only ever
 * grows cannot do that. A document deleted last year is still quoted with
 * complete confidence, because the sentence about it is still the best match
 * for a question about it.
 *
 * The dangerous version of this is obvious and must never happen: the brain
 * lives on a removable drive, and the places it learns from are often on that
 * drive or another one. A sweep that retired everything it could not stat
 * would empty somebody's memory the first time they unplugged a disk, silently,
 * and the only symptom would be an assistant that had forgotten their work.
 *
 * So nothing is retired unless the place it came from is attached right now
 * and says so. A place in a drawer is not a place that is gone.
 */
func (b *Brain) forgetWhatIsGone() {
	watched, err := places.Status(b.Root)
	if err != nil {
		b.Log.Warn("could not check which places are attached", "error", err)

		return
	}

	// Only the ones plugged in. A drive in a drawer tells us nothing about
	// whether the files on it still exist.
	var attached []string

	for _, p := range watched {
		if p.Reachable {
			attached = append(attached, p.Path)
		}
	}

	if len(attached) == 0 {
		return
	}

	b.forgetGoneUnder(attached)
}

// forgetGoneUnder retires what came from files under these folders that are
// no longer there. The folders are known to be attached.
func (b *Brain) forgetGoneUnder(attached []string) {
	sources, err := b.DB.LivingSources()
	if err != nil {
		b.Log.Warn("could not read where its memories came from", "error", err)

		return
	}

	gone := map[int64]string{}

	var (
		nowhere   []string
		elsewhere *learning.Elsewhere
	)

	if b.Learner != nil {
		elsewhere = b.Learner.Elsewhere()
	}

	for _, source := range sources {
		path, ok := pathOf(source)
		if !ok {
			// A conversation, or a website. Neither has a file to have lost.
			continue
		}

		if !under(path, attached) {
			continue
		}

		if _, err := os.Stat(path); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			// Unreadable is not the same as absent — a permission that changed
			// is not a file that was deleted.
			continue
		}

		facts, err := b.DB.FactsFromSource(source)
		if err != nil {
			continue
		}

		why := "it came from " + path + ", which is no longer there"

		if under(path, []string{places.Office(b.Root)}) {
			// What went with the office can come back with it
			// (giveBackOffice), and is then read again (readAgainWhenBack).
			why = store.OfficeTookBack
		} else {
			// Nothing left there to read again either.
			nowhere = append(nowhere, source)
		}

		for _, fact := range facts {
			// Another document may say it, or its person did.
			if elsewhere != nil {
				if taken, err := elsewhere.TakesOver(fact.ID, fact.Source, fact.Content); err != nil {
					b.Log.Warn("who else says a memory could not be looked up", "fact", fact.ID, "error", err)
				} else if taken {
					continue
				}
			}

			gone[fact.ID] = why
		}
	}

	if err := b.DB.ReadAgainDone(nowhere...); err != nil {
		b.Log.Warn("could not take gone documents off the list to read again", "error", err)
	}

	if len(gone) == 0 {
		return
	}

	if err := b.DB.RetireAll(gone); err != nil {
		b.Log.Warn("could not retire memories whose source is gone", "error", err)

		return
	}

	b.Log.Info("stopped believing things whose source is gone", "memories", len(gone))
}

// pathOf is the file or folder a source refers to, or false when it refers to
// no file at all.
func pathOf(source string) (string, bool) {
	// A correction its person made is about the place the fact came from.
	source = strings.TrimPrefix(source, store.CorrectedFrom)

	// "reading:" is what a document says: it goes with the document. It
	// was left out, so every line read from a deleted file stayed believed.
	for _, prefix := range []string{"document:", "reading:", "project:"} {
		if rest, found := strings.CutPrefix(source, prefix); found {
			return learning.Resolve(rest), rest != ""
		}
	}

	return "", false
}

// ofTheOffice is whether a source is a document the office shares.
func (b *Brain) ofTheOffice(source string) bool {
	path, ok := pathOf(source)

	return ok && under(path, []string{places.Office(b.Root)})
}

// under reports whether a path lies inside one of the attached places, so a
// sweep never reasons about a disk it cannot see.
func under(path string, attached []string) bool {
	for _, place := range attached {
		if path == place || strings.HasPrefix(path, strings.TrimSuffix(place, string(filepath.Separator))+string(filepath.Separator)) {
			return true
		}
	}

	return false
}
