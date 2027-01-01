package learning

import (
	"errors"
	"slices"
	"strings"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * A memory whose document no longer says it may be said somewhere else.
 *
 * Two documents that say one thing are remembered once, for the first of
 * them. When that one changed or was deleted the memory went with it, though
 * the other stood where it stood and said it still, and was not read again
 * (seventh review, 28.12.2026). So before a memory goes, whoever else said it
 * is asked for: a line that was turned away as known takes it over.
 */

// Elsewhere finds who else says a memory. The lines turned away are read once,
// and only when there is a memory to find somebody for.
type Elsewhere struct {
	w     *Worker
	lines map[string][]store.TurnedAway
	holds map[int64][]store.TurnedAway
}

func (w *Worker) Elsewhere() *Elsewhere { return &Elsewhere{w: w} }

func (e *Elsewhere) look() error {
	if e.lines != nil {
		return nil
	}

	all, err := e.w.DB.LinesTurnedAway()
	if err != nil {
		return err
	}

	e.lines, e.holds = map[string][]store.TurnedAway{}, map[int64][]store.TurnedAway{}

	for _, l := range all {
		if l.Holds > 0 {
			e.holds[l.Holds] = append(e.holds[l.Holds], l)
		}

		key := words(l.Content)
		e.lines[key] = append(e.lines[key], l)
	}

	return nil
}

func words(content string) string {
	line, _ := lineOf(content)

	return strings.Join(wordsIn(line), " ")
}

/*
 * TakesOver gives a memory of a document, about to go, to somebody else who
 * says it, and is whether somebody did. What its person corrected or kept
 * was about that document: it goes only to a line that is on record as held
 * by this very memory. What an office shares stays with the office's, and
 * one's own with one's own.
 */
func (e *Elsewhere) TakesOver(id int64, source, content string) (bool, error) {
	place, theirs := strings.CutPrefix(source, store.CorrectedFrom)
	if !strings.HasPrefix(place, "reading:") || nothingInside(content) {
		return false, nil
	}

	if err := e.look(); err != nil {
		return false, err
	}

	key := words(content)

	for _, l := range append(append([]store.TurnedAway{}, e.holds[id]...), e.lines[key]...) {
		if l.Source == place || words(l.Content) != key || theirs && l.Holds != id {
			continue
		}

		if lent := e.w.Curator.Lent; lent != nil && lent(l.Source) != lent(place) {
			continue
		}

		says, err := e.stillSays(l, l.Holds == id)
		if err != nil {
			return false, err
		}

		if !says {
			continue
		}

		// Believed of that document itself, by another model for the memory:
		// one line twice, and no document would let go of the second.
		if !theirs {
			own, err := e.w.heldFrom(l.Source)
			if err != nil {
				return false, err
			}

			if slices.ContainsFunc(own, func(f store.Fact) bool { return f.ID != id && sameSaid(f.Content, content) }) {
				continue
			}
		}

		if done, err := e.w.DB.HandOver(id, l, categoryFor(l.Source)); err != nil || done {
			return done, err
		}
	}

	return false, nil
}

// stillSays is whether a line that was turned away stands: known is whether
// it is on record that this very memory held it.
func (e *Elsewhere) stillSays(l store.TurnedAway, known bool) (bool, error) {
	// Said in a conversation, and agreed to: theirs whatever becomes of files.
	if l.Source == "" {
		return known, nil
	}

	if !strings.HasPrefix(l.Source, "reading:") {
		return false, nil
	}

	newest, err := e.w.DB.NewestReading(l.Source)
	if err != nil || newest != l.Reading {
		return false, err
	}

	switch e.w.Validator.StatusFor(l.Source) {
	case StatusRejected:
		// Not here now, on a drive in a drawer or deleted: if it comes back
		// it is read again.
		return false, e.w.DB.ReadAgain(l.Source)
	case StatusProposed:
		// Turned away for another reason, or not agreed to: not known.
		if !known {
			return false, nil
		}
	}

	if down, err := e.w.turnedDownFor(l); err != nil || down {
		return false, err
	}

	// Turned down for some other document: that one asks (theirword.go).
	if down, err := e.w.turnedDown(l.Content); err != nil || down {
		return false, errors.Join(err, e.w.DB.ReadAgain(l.Source))
	}

	return true, nil
}
