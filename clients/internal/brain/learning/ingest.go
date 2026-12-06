package learning

import (
	"context"
	"fmt"
	"strings"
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
	 * Everything one place says in this call is one reading of it: its
	 * lines keep each other (see Curator.Promote), and what it said before
	 * that is not said again is what goes. Numbered by its first lesson.
	 */
	readings := map[string]int64{}
	readBefore := map[string][]string{}
	waitingFrom := map[string][]string{}
	saying := map[string][]string{}

	for _, o := range observations {
		if strings.TrimSpace(o.Content) != "" {
			saying[o.Source] = append(saying[o.Source], o.Content)
		}
	}

	for i, o := range observations {
		if err := ctx.Err(); err != nil {
			/*
			 * Stopped in the middle of a document: what it said is on
			 * record only in part, and a place on record counts as read.
			 * It is read whole again on the next pass.
			 */
			if i > 0 && observations[i-1].Source == o.Source && readings[o.Source] != 0 {
				if err := w.DB.ReadAgain(o.Source); err != nil {
					w.Log.Warn("could not ask for a document to be read again", "error", err)
				}
			}

			// Seen says how far it got, so a caller can tell what was taken
			// in from what was never reached. See places.Look.
			rep.Seen = i

			return rep, err
		}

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
		 * A line its person already said yes to from this same document is
		 * not asked again: read again, the document saying it is what was
		 * agreed to. Only the lines that changed wait for a person.
		 */
		asked := false

		if status == StatusProposed && strings.HasPrefix(o.Source, "reading:") {
			before, ok := readBefore[o.Source]
			if !ok {
				before, _ = w.DB.ReadBefore(o.Source)
				readBefore[o.Source] = before
			}

			waiting, ok := waitingFrom[o.Source]
			if !ok {
				waiting, _ = w.DB.WaitingFrom(o.Source)
				waitingFrom[o.Source] = waiting
			}

			switch {
			case saidIn(before, o.Content):
				status = StatusValidated
			case saidIn(waiting, o.Content):
				// Already on a card from an earlier reading: recorded as
				// said by this one, not asked a second time.
				status, asked = StatusRejected, true
			}
		}

		id, err := w.DB.AddLessonOfReading(0, o.Content, status, "high", o.Source, readings[o.Source])
		if err != nil {
			return rep, fmt.Errorf("recording an observation: %w", err)
		}

		if readings[o.Source] == 0 {
			readings[o.Source] = id

			// Read once more, as an earlier version needed: see
			// store.ReadAgainDone.
			if err := w.DB.ReadAgainDone(o.Source); err != nil {
				return rep, err
			}
		}

		if asked {
			rep.Rejected++

			report()

			continue
		}

		rep.Recorded++

		if status != StatusValidated {
			// Recorded but not promoted: it is waiting for a person. Counted
			// separately, because a report saying "learned 0, known 0" when 33
			// things went into a review queue is a report that lies by omission.
			rep.Waiting++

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
			return w.Curator.PromoteSaying(ctx, *lesson, saying[o.Source])
		})
		if err != nil {
			// One unembeddable observation must not end a scan of thousands.
			w.Log.Warn("could not promote an observation", "lesson", id, "error", err)
			rep.Failed++

			report()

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

	return rep, nil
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
