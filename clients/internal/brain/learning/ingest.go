package learning

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"pn-scripts-assistant/internal/brain/store"
)

// IngestReport says what a scan actually changed.
type IngestReport struct {
	// Seen is how many observations were gone through: all of them, or as
	// far as it got when the context ended the run early.
	Seen       int
	Recorded   int
	Rejected   int
	Promoted   int
	Duplicates int

	// Waiting is what was recorded but needs a person before it becomes
	// knowledge.
	Waiting int
	Failed  int
}

// Ingest records observations and runs them through the pipeline.
//
// A scanned observation names a path, so the Validator can recheck it against
// disk and it can be promoted without a person — unlike a claim a model made
// up, which waits. That distinction is the reason the pipeline has stages at
// all, and it is why this can run over thousands of files unattended.
//
// progress is called after each observation so a long scan can say where it is;
// nil is fine.
func (w *Worker) Ingest(ctx context.Context, observations Observations, progress func(IngestReport)) (IngestReport, error) {
	var rep IngestReport

	rep.Seen = len(observations)

	/*
	 * Reported after every observation, whatever became of it.
	 *
	 * The call used to sit at the bottom of the loop, after Promoted++, so
	 * only an observation that became a new fact ever reported anything. Every
	 * other outcome — rejected, waiting, failed, and above all duplicate —
	 * reaches a continue first and says nothing.
	 *
	 * Which made the progress line stop exactly when it was most needed.
	 * Learning a folder a second time is mostly duplicates: three hundred
	 * already-known documents in a row, each taking its two seconds to embed
	 * and compare, and not one of them reporting. Ten minutes of real work
	 * behind a line that had not moved since it appeared, which is
	 * indistinguishable from the thing having hung.
	 */
	report := func() {
		if progress != nil {
			progress(rep)
		}
	}

	/*
	 * Everything one place says in a row is one reading of it: its lines
	 * keep each other (see Curator.Promote), and what it said before that
	 * is not said again is what goes.
	 *
	 * All of a reading is recorded, in one transaction, before any of it is
	 * promoted: a line is promoted against everything its reading says, and
	 * a person deciding a card from an earlier reading meanwhile sees the
	 * newer one whole or not at all.
	 */
	for start := 0; start < len(observations); {
		end := start + 1
		for end < len(observations) && observations[end].Source == observations[start].Source {
			end++
		}

		if err := ctx.Err(); err != nil {
			// Seen says how far it got, so a caller can tell what was taken
			// in from what was never reached. See places.Look.
			rep.Seen = start

			return rep, err
		}

		if err := w.ingestReading(ctx, observations[start:end], &rep, report); err != nil {
			rep.Seen = start

			return rep, err
		}

		start = end
	}

	return rep, nil
}

// onRecordOnly is a line of a form (Observation.Common) among what becomes of
// the lines of a reading. Not in the report: nothing was found in it.
const onRecordOnly = "on record only"

// ingestReading records one reading of one place and promotes what of it
// needs no person.
func (w *Worker) ingestReading(ctx context.Context, observations Observations, rep *IngestReport, report func()) error {
	source := observations[0].Source

	var (
		lines    []store.NewLesson
		statuses []string

		// Which memory of another document holds a line, 0 for none.
		holds []int64

		// What its person decided about its lines: looked up once.
		known *decided
	)

	for _, o := range observations {
		/*
		 * An observation with nothing in it is a mark, not a fact.
		 *
		 * The scan leaves one behind for each document whose insides are still
		 * to be read, and something is meant to have replaced it with what the
		 * document says before it reaches here. If one slips through, storing
		 * it would put an empty lesson in somebody's memory — which is worse
		 * than losing it, because nothing downstream can tell an empty fact
		 * from a broken one.
		 */
		if strings.TrimSpace(o.Content) == "" {
			continue
		}

		status := w.Validator.StatusFor(o.Source)

		// A path that vanished between the scan and now is recorded as
		// rejected rather than dropped, so the history shows what was seen.
		if status == StatusRejected {
			rep.Rejected++

			report()

			continue
		}

		/*
		 * Read again, a document asks only about what changed. A line its
		 * person already said yes to from this same file goes in: the file
		 * saying it is what was agreed to. A line still on a card from an
		 * earlier reading, one on record as held by a memory, or one its
		 * person turned down for this file, is recorded as said by this
		 * reading and not asked again. What they turned down for another
		 * file is asked about, whatever the place (theirword.go).
		 */
		asked, fact := false, int64(0)

		if strings.HasPrefix(o.Source, "reading:") {
			if known == nil {
				var err error
				if known, err = w.decidedOf(o.Source); err != nil {
					return fmt.Errorf("what was decided about a document: %w", err)
				}
			}

			if o.Common {
				record, err := known.common(o.Content, status)
				if err != nil {
					return fmt.Errorf("what was decided about a document: %w", err)
				}

				if record {
					lines = append(lines, store.NewLesson{Content: o.Content, Status: StatusRejected, Confidence: "high"})
					statuses = append(statuses, onRecordOnly)
					holds = append(holds, 0)
				}

				continue
			}

			var err error
			if status, fact, err = known.status(o.Content, status); err != nil {
				return fmt.Errorf("what was decided about a document: %w", err)
			}

			asked = status == StatusRejected
		}

		lines = append(lines, store.NewLesson{Content: o.Content, Status: status, Confidence: "high"})

		if asked {
			status = ""
		}

		statuses = append(statuses, status)
		holds = append(holds, fact)
	}

	if len(lines) == 0 {
		return nil
	}

	// It was put off because the memory's model did not answer: first
	// whether it does, or every round would put the same lines on record.
	if slices.Contains(statuses, StatusValidated) && w.putOff.has(source) {
		if err := w.answers(ctx); err != nil {
			rep.Failed++

			return err
		}
	}

	// On the list of those to read again until the end of this: stopped in
	// the middle, by whatever it is, it is read whole on the next pass.
	ids, err := w.DB.BeginReading(source, lines, observations[0].Mark())
	if err != nil {
		return fmt.Errorf("recording an observation: %w", err)
	}

	if err := w.follow(ctx, source, ids[0], observations, rep); err != nil {
		return fmt.Errorf("what a document no longer says: %w", err)
	}

	// Held as before, and on record as that: when that memory goes, this
	// document still says it.
	for i, fact := range holds {
		if fact > 0 {
			if err := w.DB.TurnAway(ids[i], fact); err != nil {
				return err
			}
		}
	}

	for _, status := range statuses {
		switch status {
		case "":
			rep.Rejected++
		case onRecordOnly:
			continue
		case StatusValidated:
			rep.Recorded++

			continue
		default:
			// Recorded but not promoted: it is waiting for a person. Counted
			// separately, because a report saying "learned 0, known 0" when 33
			// things went into a review queue is a report that lies by omission.
			rep.Recorded++
			rep.Waiting++
		}

		report()
	}

	held, err := w.heldFrom(source)
	if err != nil {
		return err
	}

	missed := false

	for i, id := range ids {
		if statuses[i] != StatusValidated {
			continue
		}

		/*
		 * Stopped in the middle of a reading: what it said is on record,
		 * but not all of it went into memory. It is read whole again on the
		 * next pass (BeginReading).
		 */
		if err := ctx.Err(); err != nil {
			return err
		}

		// Remembered from this very document: no model is needed for it.
		if at := slices.IndexFunc(held, func(f store.Fact) bool { return sameSaid(f.Content, lines[i].Content) }); at >= 0 {
			if err := w.DB.TurnAway(id, held[at].ID); err != nil {
				return err
			}

			rep.Duplicates++

			report()

			continue
		}

		// The model fell over at it again and again: let be, or it would
		// hold up everything behind it.
		if w.putOff.gaveUp(source, lines[i].Content) {
			rep.Failed++

			report()

			continue
		}

		lesson, err := w.DB.Lesson(id)
		if err != nil || lesson == nil {
			rep.Failed++

			report()

			continue
		}

		// Background reading gives way to a question here, before the one
		// thing in the loop that costs seconds: see yield.go.
		factID, err := yielding(ctx, func(ctx context.Context) (int64, error) {
			return w.Curator.Promote(ctx, *lesson)
		})
		if err != nil {
			// Stopped during this line, the last one too: the same.
			if ctx.Err() != nil {
				return ctx.Err()
			}

			rep.Failed++

			report()

			// Nothing can be taken in now, of this place or the next.
			if err := w.answers(ctx); err != nil {
				w.putOff.add(source)
				w.putOff.fell(source, lines[i].Content)

				return err
			}

			// One unembeddable observation must not end a scan of thousands.
			w.Log.Warn("could not promote an observation", "lesson", id, "error", err)

			missed = true

			continue
		}

		if factID == 0 {
			rep.Duplicates++

			report()

			continue
		}

		rep.Promoted++

		report()
	}

	// A line the model would not take, though it answers: tried again a few
	// times, with what the document said before still believed, and then let be.
	if missed && w.putOff.add(source) < MostMisses {
		return nil
	}

	w.putOff.done(source)

	if err := w.letGo(source, ids[0]); err != nil {
		return err
	}

	return w.DB.ReadAgainDone(source)
}

// ErrMemoryAway is learning put off because the model that makes a memory
// findable does not answer. What was not learned is read again.
var ErrMemoryAway = errors.New("the model for the memory does not answer, so nothing can be remembered now")

// MostMisses is how often a place is read for a line its model refuses.
const MostMisses = 3

// answers is whether the model for the memory answers at all.
func (w *Worker) answers(ctx context.Context) error {
	if _, err := w.Curator.Embedder.Embed(ctx, "ready"); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		return fmt.Errorf("%w (%v)", ErrMemoryAway, err)
	}

	return nil
}

// heldFrom is what is believed of a document from its own words.
func (w *Worker) heldFrom(source string) ([]store.Fact, error) {
	if !strings.HasPrefix(source, "reading:") {
		return nil, nil
	}

	return w.DB.FactsFromSource(source)
}

// misses counts, for this run of the program, how often a place was put off.
type misses struct {
	mu sync.Mutex
	of map[string]int

	// at is how often the model stopped answering at one line, by its place
	// and its words. A model that is simply away is asked before a line is
	// (answers), so that does not count here again.
	at map[string]int
}

func (m *misses) fell(source, line string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.at == nil {
		m.at = map[string]int{}
	}

	m.at[source+"\x00"+words(line)]++
}

func (m *misses) gaveUp(source, line string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.at[source+"\x00"+words(line)] >= MostMisses
}

func (m *misses) add(source string) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.of == nil {
		m.of = map[string]int{}
	}

	m.of[source]++

	return m.of[source]
}

func (m *misses) has(source string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.of[source] > 0
}

func (m *misses) done(source string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.of, source)

	// Saved again, it is tried again.
	maps.DeleteFunc(m.at, func(key string, _ int) bool { return strings.HasPrefix(key, source+"\x00") })
}

/*
 * follow brings what is known of a document in step with a new reading of it
 * that has just been recorded: a card with a line it no longer says is taken
 * away, and a line its person agreed to or corrected is asked about once more
 * (store.AskToKeep). Their yes was to a document that said it; what they
 * agreed to is still theirs to let go.
 *
 * What was learned of its own accord, from the knowledge folder, is replaced
 * as its lines are taken in (Curator), and let go at the end of the reading
 * where none was (letGo).
 */
func (w *Worker) follow(ctx context.Context, source string, reading int64, said Observations, rep *IngestReport) error {
	if !strings.HasPrefix(source, "reading:") {
		return nil
	}

	waiting, err := w.DB.WaitingLines(source)
	if err != nil {
		return err
	}

	for id, line := range waiting {
		still := said.StillSays(ctx, line)

		// Stopped while the rest of it was looked through: not known.
		if err := ctx.Err(); err != nil {
			return err
		}

		if still {
			// Its yes is to what the document says now, too.
			err = w.DB.CarryLesson(id, reading)
		} else {
			err = w.DB.SetLessonStatus(id, StatusRejected)
		}

		if err != nil {
			return err
		}
	}

	asked, err := w.DB.AskedToKeep(source)
	if err != nil {
		return err
	}

	for _, f := range asked {
		if err := ctx.Err(); err != nil {
			return err
		}

		if said.StillHolds(ctx, f) {
			// Turned down meanwhile for another document: a card of its own
			// asks (decided.status).
			down, err := w.turnedDown(f.Said)
			if err != nil {
				return err
			}

			if down && f.Said == f.Content {
				if err := w.DB.LetGoFor(f.ID); err != nil {
					return err
				}

				continue
			}

			if err := w.DB.SaidAgain(f.ID, reading); err != nil {
				return err
			}
		}
	}

	before, err := w.DB.FactsBeforeReading(source, reading)
	if err != nil {
		return err
	}

	// Lines of it that memory held already are said by this reading too.
	away, err := w.DB.LinesTurnedAway(source)
	if err != nil {
		return err
	}

	seen := map[string]bool{}

	for _, l := range away {
		// Turned away at each reading: the newest of them is enough.
		if key := words(l.Content); l.Reading < reading && !seen[key] {
			seen[key] = true

			if said.StillSays(ctx, l.Content) {
				err = w.DB.CarryLesson(l.ID, reading)
			}

			if err := errors.Join(err, ctx.Err()); err != nil {
				return err
			}
		}
	}

	elsewhere := w.Elsewhere()
	agreed := w.Validator.StatusFor(source) == StatusProposed

	for _, f := range before {
		still := said.StillHolds(ctx, f)

		if err := ctx.Err(); err != nil {
			return err
		}

		if !still {
			taken, err := elsewhere.TakesOver(f.ID, f.Source, f.Content)
			if err != nil {
				return err
			}

			if taken {
				continue
			}
		}

		switch {
		case still:
			err = w.DB.CarryToReading(f.ID, reading)
		case f.Source == source && nothingInside(f.Content):
			// The program's own words, that there was nothing in it.
			err = w.DB.Retire(f.ID, store.ReadAgainWhy+plainSource(source))
		case agreed || f.Source != source:
			var is bool
			if is, err = w.DB.AskToKeep(f); is {
				rep.Waiting++
			}
		}

		if err != nil {
			return err
		}
	}

	return nil
}

// letGo stops believing what of a document was learned of its own accord and
// its newest reading no longer says, where no line of it took its place. What
// it still says was carried to that reading (follow).
func (w *Worker) letGo(source string, reading int64) error {
	if !strings.HasPrefix(source, "reading:") {
		return nil
	}

	before, err := w.DB.FactsBeforeReading(source, reading)
	if err != nil {
		return err
	}

	gone := map[int64]string{}
	for _, f := range before {
		gone[f.ID] = store.ReadAgainWhy + plainSource(source)
	}

	return w.DB.RetireAll(gone)
}

// PageChunk is how much text goes to the extractor at once.
//
// The extractor returns one proposal per call, so a page has to be broken up
// or a long article yields a single fact. Small enough that each piece is about
// one thing, large enough that a fact is not split across two.
const PageChunk = 1200

// MaxPageChunks bounds what one page can cost.
//
// Each chunk is a model call, and a model call here is tens of seconds. A long
// article would otherwise take the rest of the afternoon, and the first few
// thousand words of a page are almost always the part worth having.
const MaxPageChunks = 6

// LearnFromText runs arbitrary text through the pipeline.
//
// Used for a web page, where there is no filesystem claim for the Validator to
// check. That is why everything from here waits for a person: the brain has
// read something written by someone else, and the difference between "this page
// says so" and "this is true about my owner" is exactly the judgement the
// review queue exists to hold.
func (w *Worker) LearnFromText(ctx context.Context, text, source string, note func(int, int)) (IngestReport, error) {
	var rep IngestReport

	chunks := splitForExtraction(text)

	// One reading of the page: what its passages say keep each other.
	var reading int64

	for i, chunk := range chunks {
		if err := ctx.Err(); err != nil {
			return rep, err
		}

		if note != nil {
			note(i+1, len(chunks))
		}

		rep.Seen++

		proposal, err := w.Extractor.Extract(ctx, chunk)
		if err != nil {
			rep.Failed++

			continue
		}

		// Finding nothing in a passage is the common and correct outcome.
		if proposal == nil {
			continue
		}

		status := w.Validator.StatusFor(source)

		id, err := w.DB.AddLessonOfReading(0, proposal.Lesson, status, proposal.Confidence, source, reading)
		if err != nil {
			rep.Failed++

			continue
		}

		if reading == 0 {
			reading = id
		}

		rep.Recorded++

		if status == StatusProposed {
			rep.Waiting++
		}
	}

	return rep, nil
}

// splitForExtraction breaks text into passages, preferring paragraph breaks.
func splitForExtraction(text string) []string {
	text = strings.TrimSpace(text)

	if text == "" {
		return nil
	}

	var chunks []string

	for len(text) > 0 && len(chunks) < MaxPageChunks {
		if len(text) <= PageChunk {
			chunks = append(chunks, text)

			break
		}

		// Cut at the last paragraph or sentence break inside the budget, so a
		// fact is not sliced in half.
		cut := strings.LastIndex(text[:PageChunk], "\n\n")

		if cut < PageChunk/2 {
			cut = strings.LastIndex(text[:PageChunk], ". ")
		}

		if cut < PageChunk/2 {
			cut = PageChunk
		}

		chunks = append(chunks, strings.TrimSpace(text[:cut]))
		text = strings.TrimSpace(text[cut:])
	}

	return chunks
}

/*
 * ManyToLearn is where a folder stops being a quick job.
 *
 * Every observation is embedded on the processor, so the cost is linear and
 * entirely in the waiting. Below this a scan finishes while somebody is still
 * looking at the screen; above it they should be told how long before it
 * starts rather than finding out by watching.
 */
const ManyToLearn = 200

// SecondsEachHere is what one observation costs to embed on a machine with no
// graphics card, measured rather than assumed: sixty-two projects took a little
// over two minutes.
const SecondsEachHere = 2
