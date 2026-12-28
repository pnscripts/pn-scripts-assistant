package learning

import (
	"sync"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * A person's word about a memory stands against every document.
 *
 * What they corrected, forgot, said no to or let go is not believed again
 * because a document says it: not the same document, not another one, new or
 * saved again, not one a memory is handed over to, and not after the model
 * was away or an office was joined again. In a document they decided about
 * it, nothing is asked. In any other the line may mean something else (two
 * contracts with the same rent), so it is asked about, once, also in the
 * knowledge folder, where nothing else is. Until review 8 (28.12.2026) their
 * word was looked for in the one document it was given for, and each way a
 * line can come in had its own list of what to look for.
 */
type theirWord struct {
	mu   sync.Mutex
	asOf string
	down map[string]bool
}

// turnedDown is whether its person turned these words down, in any document.
func (w *Worker) turnedDown(content string) (bool, error) {
	w.theirWord.mu.Lock()
	defer w.theirWord.mu.Unlock()

	asOf, err := w.DB.TurnedDownAsOf()
	if err != nil {
		return false, err
	}

	if w.theirWord.down == nil || asOf != w.theirWord.asOf {
		all, err := w.DB.TurnedDown()
		if err != nil {
			return false, err
		}

		w.theirWord.asOf, w.theirWord.down = asOf, make(map[string]bool, len(all))
		for _, one := range all {
			w.theirWord.down[words(one)] = true
		}
	}

	return w.theirWord.down[words(content)], nil
}

// TurnedDown is turnedDown for a memory that is about to be believed again.
func (w *Worker) TurnedDown(content string) (bool, error) { return w.turnedDown(content) }

// decided is what is known of the lines of one document before it is read
// again.
type decided struct {
	w      *Worker
	source string

	believed []string         // of this document, now
	held     map[string]int64 // by a memory of another one, still believed
	before   []string         // agreed to for this document, once
	waiting  []string         // on a card of it
	down     []string         // turned down for this document
}

func (w *Worker) decidedOf(source string) (*decided, error) {
	d := &decided{w: w, source: source}

	facts, err := w.DB.FactsFromSource(source)
	if err != nil {
		return nil, err
	}

	for _, f := range facts {
		d.believed = append(d.believed, f.Content)
	}

	var down []string

	if d.held, down, err = w.DB.HeldElsewhere(source); err != nil {
		return nil, err
	}

	if d.before, err = w.DB.ReadBefore(source); err != nil {
		return nil, err
	}

	if d.waiting, err = w.DB.WaitingFrom(source); err != nil {
		return nil, err
	}

	d.down = down

	for _, of := range []func(string) ([]string, error){w.DB.Declined, w.DB.CorrectedWordings, w.DB.ForgottenWordings} {
		some, err := of(source)
		if err != nil {
			return nil, err
		}

		d.down = append(d.down, some...)
	}

	return d, nil
}

// heldBy is the believed memory of another document that a line is on record
// as held by, or 0.
func (d *decided) heldBy(line string) int64 {
	for content, fact := range d.held {
		if sameSaid(content, line) {
			return fact
		}
	}

	return 0
}

/*
 * status is what becomes of a line of the document: status is what its place
 * alone would make of it. It is taken in, put on a card, or recorded as said
 * and no more (rejected), with the memory that holds it where one does.
 */
func (d *decided) status(line, status string) (string, int64, error) {
	if saidIn(d.believed, line) {
		return StatusValidated, 0, nil
	}

	if saidIn(d.down, line) || saidIn(d.waiting, line) {
		return StatusRejected, 0, nil
	}

	down, err := d.w.turnedDown(line)
	if err != nil {
		return "", 0, err
	}

	if fact := d.heldBy(line); fact > 0 {
		return StatusRejected, fact, nil
	}

	if down {
		return StatusProposed, 0, nil
	}

	if saidIn(d.before, line) {
		return StatusValidated, 0, nil
	}

	return status, 0, nil
}

// turnedDownFor is whether a line was turned down for one document.
func (w *Worker) turnedDownFor(l store.TurnedAway) (bool, error) {
	d, err := w.decidedOf(l.Source)
	if err != nil {
		return false, err
	}

	return saidIn(d.down, l.Content), nil
}
