package learning

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * LookWhoElseSays makes good what earlier versions did not write down: which
 * documents of the knowledge folder say a line that three others said before
 * them (boilerplate.go). A document that did not change is not read again, so
 * without this a memory of theirs is forgotten when those three drop it,
 * though the fourth says it still (eleventh review, 01.01.2027).
 *
 * Each is opened once and no model is asked, so it is not a reading. Most
 * memories have no line that three documents say, and then nothing is opened
 * at all. What is left when the time is over is for the next round; one that
 * cannot be opened now is tried again when the program starts again.
 */
func (w *Worker) LookWhoElseSays(ctx context.Context, within time.Duration, held func() bool) error {
	list, err := w.DB.SaysUnknown()
	if err != nil {
		return err
	}

	list = slices.DeleteFunc(list, func(source string) bool { return w.unopened[source] })
	if len(list) == 0 {
		return nil
	}

	s, err := w.sharedLines()
	if err != nil {
		return err
	}

	if len(s.lines) == 0 {
		return w.DB.SaysKnown(list...)
	}

	var (
		says        []store.TurnedAway
		again, done []string
	)

	for began := time.Now(); len(list) > 0 && time.Since(began) < within && !held(); list = list[1:] {
		source := list[0]

		// Before three others said one: it was asked about all it says.
		if s.newest[source] <= s.since {
			done = append(done, source)

			continue
		}

		some, lost, err := w.saysOf(ctx, source, s)
		if ctx.Err() != nil {
			break
		}

		switch {
		case os.IsNotExist(err):
			// Nobody says it there.
		case err != nil:
			if w.unopened == nil {
				w.unopened = map[string]bool{}
			}

			w.unopened[source] = true

			continue
		case lost:
			again = append(again, source)
		}

		says = append(says, some...)
		done = append(done, source)
	}

	// In this order: stopped between two of them, it is looked at again.
	if err := w.DB.SaysToo(says); err != nil {
		return err
	}

	if err := w.DB.ReadAgain(again...); err != nil {
		return err
	}

	return w.DB.SaysKnown(done...)
}

// shared is the lines that as many documents say as make them a form's.
type shared struct {
	// Each by its words, and whether it is believed now.
	lines map[string]bool

	// since is the reading with which the first of them became one.
	since int64

	newest   map[string]int64
	onRecord map[string]map[string]bool // by document
}

func (w *Worker) sharedLines() (shared, error) {
	s := shared{lines: map[string]bool{}, newest: map[string]int64{}, onRecord: map[string]map[string]bool{}}

	all, err := w.DB.LinesOfDocuments()
	if err != nil {
		return s, err
	}

	many := map[string]int{}

	for _, l := range all {
		s.newest[l.Source] = max(s.newest[l.Source], l.Reading)

		if nothingInside(l.Content) {
			continue
		}

		if s.onRecord[l.Source] == nil {
			s.onRecord[l.Source] = map[string]bool{}
		}

		key := words(l.Content)
		if s.onRecord[l.Source][key] {
			continue
		}

		s.onRecord[l.Source][key] = true

		if many[key]++; many[key] != SeenInThisManyDocuments {
			continue
		}

		down, err := w.turnedDown(l.Content)
		if err != nil {
			return s, err
		}

		if !down {
			s.lines[key] = false

			if s.since == 0 {
				s.since = l.Reading
			}
		}
	}

	if len(s.lines) == 0 {
		return s, nil
	}

	facts, err := w.DB.AllFacts()
	if err != nil {
		return s, err
	}

	for _, f := range facts {
		if key := words(f.Content); key != "" {
			if _, is := s.lines[key]; is {
				s.lines[key] = true
			}
		}
	}

	return s, nil
}

// saysOf is the shared lines that one document says and is not on record
// for. lost is whether one of them is believed nowhere any more: then the
// document is to be read again, and its line is its own.
func (w *Worker) saysOf(ctx context.Context, source string, s shared) (says []store.TurnedAway, lost bool, err error) {
	path := Resolve(strings.TrimPrefix(source, "reading:"))

	text, err := TextOf(ctx, path)
	if err != nil {
		return nil, false, err
	}

	var known *decided

	status := w.Validator.StatusFor(source)
	d := Document{Name: filepath.Base(path), Path: path, Kind: KindOf(path)}

	for _, line := range worthKeeping(text) {
		key := words(d.says(line))

		believed, is := s.lines[key]
		if !is || s.onRecord[source][key] || len(says) == FactsPerDocument {
			continue
		}

		if known == nil {
			if known, err = w.decidedOf(source); err != nil {
				return nil, false, err
			}
		}

		record, err := known.common(d.says(line), status)
		if err != nil {
			return nil, false, err
		}

		switch {
		case !record:
		case believed:
			says = append(says, store.TurnedAway{Source: source, Content: d.says(line), Reading: s.newest[source]})
		default:
			lost = true
		}
	}

	return says, lost, nil
}
