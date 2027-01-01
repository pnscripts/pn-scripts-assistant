package learning

import (
	"context"
	"fmt"
	"log/slog"
	"pn-scripts-assistant/internal/brain/progress"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/store"
)

// Worker runs the learning pipeline in the background.
//
// A goroutine and a channel, not a queue and a second process: there is exactly
// one machine, one brain and one process, and a job that arrives in the same
// program that will run it does not need a broker in between to be told about
// it.
//
// Nothing here runs when nothing is happening. Work arrives on a channel and
// the worker waits on it, so an idle brain costs an idle goroutine — which is
// the point of doing it this way rather than polling something.
type Worker struct {
	DB        *store.DB
	Extractor Extractor
	Curator   Curator
	Validator Validator
	Log       *slog.Logger

	// Timeout bounds one extraction. A local model on a CPU can take minutes,
	// and a hung call must not pin a goroutine for the life of the process.
	Timeout time.Duration

	// putOff is places whose lines could not all be taken in.
	putOff misses

	// unopened is documents that LookWhoElseSays could not open, in this run
	// of the program.
	unopened map[string]bool

	// theirWord is what its person turned down, by its words.
	theirWord theirWord

	queue chan int64
	wg    sync.WaitGroup
	once  sync.Once
}

// QueueDepth is how many conversations may be waiting to be learned from.
//
// Small on purpose. If extraction falls this far behind, dropping the oldest
// request is better than growing without limit: the conversation is still on
// disk and can be learned from later, whereas an unbounded queue on a machine
// that is already too slow ends as memory exhaustion.
const QueueDepth = 32

// Start begins processing. Safe to call more than once.
func (w *Worker) Start(ctx context.Context) {
	w.once.Do(func() {
		if w.Timeout == 0 {
			w.Timeout = 10 * time.Minute
		}

		w.queue = make(chan int64, QueueDepth)
		w.wg.Add(1)

		go w.run(ctx)
	})
}

// Learn asks for a conversation to be considered, without waiting.
//
// Never blocks. A reply to the user must not wait on the brain deciding what to
// remember, and a full queue means learning is behind, not that the answer
// should be delayed.
func (w *Worker) Learn(conversationID int64) {
	if w.queue == nil {
		return
	}

	select {
	case w.queue <- conversationID:
	default:
		w.Log.Warn("learning queue is full; skipping", "conversation", conversationID)
	}
}

// Stop waits for in-flight work to finish.
func (w *Worker) Stop() {
	if w.queue == nil {
		return
	}

	close(w.queue)
	w.wg.Wait()
}

func (w *Worker) run(ctx context.Context) {
	defer w.wg.Done()

	// Nobody is waiting on any of this.
	ctx = InBackground(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case id, open := <-w.queue:
			if !open {
				return
			}

			// Nothing anybody asked for depends on this, so it gives way to
			// anything that does. Learning runs a model call, and it is queued
			// the instant a reply is finished — which is the instant the
			// microphone reopens for the next thing said. The two were
			// competing for four cores, and the one that lost was the
			// transcription somebody was waiting on. See yield.go: it waits
			// for a question to finish, and stops for one that starts.
			GiveWay(ctx)

			// Said out loud, because it was not.
			//
			// Learning runs a model call and reported nothing while it did, so
			// the interface showed an idle brain on a machine that was clearly
			// working — which reads as stuck. Anything that takes a minute of
			// this machine has to say it is happening.
			progress.Aside("learning", "Learning from the last conversation")

			err := w.process(ctx, id)

			progress.BackgroundDone()

			if err != nil {
				// A failure to learn is not a failure of the brain. It is
				// logged and the conversation is left alone; nothing the user
				// asked for depends on this.
				w.Log.Warn("learning from a conversation failed",
					"conversation", id, "error", err)
			}
		}
	}
}

// process runs one conversation through Extractor, Validator and Curator.
func (w *Worker) process(ctx context.Context, conversationID int64) error {
	transcript, err := w.transcript(conversationID)
	if err != nil {
		return err
	}

	if transcript == "" {
		return nil
	}

	// The timeout is for one attempt: time spent giving way to a question is
	// not time the model spent hanging.
	proposal, err := yielding(ctx, func(ctx context.Context) (*Proposal, error) {
		ctx, cancel := context.WithTimeout(ctx, w.Timeout)
		defer cancel()

		return w.Extractor.Extract(ctx, transcript)
	})
	if err != nil {
		return err
	}

	// Finding nothing is the common and correct outcome.
	if proposal == nil {
		return nil
	}

	// A lesson drawn from conversation has no filesystem claim to check, so it
	// carries no source and the Validator will leave it for a person.
	status := w.Validator.StatusFor("")

	id, err := w.DB.AddLesson(conversationID, proposal.Lesson, status, proposal.Confidence, "")
	if err != nil {
		return err
	}

	w.Log.Info("learned something worth reviewing",
		"lesson", id, "status", status, "confidence", proposal.Confidence)

	return nil
}

// NotFromThere is in what the program says above an answer whose document was
// not read, in the two languages: a price in such an answer may be a guess,
// and a guess is not learned from.
const (
	NotFromThere   = "Nothing below comes from there"
	NotFromThereBG = "Нищо по-долу не идва оттам"

	// And over the start and the report of a job.
	JobMayGuess   = "Unless the job opens it"
	JobMayGuessBG = "Ако при работата не бъде отворен"
)

func marked(answer string) bool {
	for _, line := range []string{NotFromThere, NotFromThereBG, JobMayGuess, JobMayGuessBG} {
		if strings.Contains(answer, line) {
			return true
		}
	}

	return false
}

// transcript renders the last few turns for the extractor.
//
// Only the recent exchange, and never the system prompt: handing the model its
// own instructions is what produced seventeen lessons describing the assistant.
func (w *Worker) transcript(conversationID int64) (string, error) {
	history, err := w.DB.History(conversationID)
	if err != nil {
		return "", err
	}

	var turns []store.Message

	for _, m := range history {
		if m.Role == llm.RoleSystem || m.Role == llm.RoleAssistant && marked(m.Content) {
			continue
		}

		// A step that failed taught nothing about anybody: from one the
		// extractor proposed "uses imap to keep a draft of an email".
		if m.Role == llm.RoleTool && strings.Contains(m.Content, "]\nError: ") {
			continue
		}

		// What the program wrote above an answer is about its own work, and
		// says nothing of anybody.
		if m.Content = m.Own(); m.Content == "" {
			continue
		}

		turns = append(turns, m)
	}

	const recent = 6

	if len(turns) > recent {
		turns = turns[len(turns)-recent:]
	}

	var b strings.Builder

	for _, m := range turns {
		fmt.Fprintf(&b, "%s: %s\n", m.Role, m.Content)
	}

	return strings.TrimSpace(b.String()), nil
}

// PromoteValidated moves everything the Validator trusted into knowledge.
//
// Run on demand rather than continuously: promotion is where duplicates are
// caught, and doing it in one pass means each new fact is compared against a
// store that already includes the ones promoted just before it.
func (w *Worker) PromoteValidated(ctx context.Context, limit int) (promoted, duplicates int, err error) {
	lessons, err := w.DB.LessonsByStatus(StatusValidated, limit)
	if err != nil {
		return 0, 0, err
	}

	for _, l := range lessons {
		id, err := w.Curator.Promote(ctx, l)
		if err != nil {
			return promoted, duplicates, err
		}

		if id == 0 {
			duplicates++

			continue
		}

		promoted++
	}

	return promoted, duplicates, nil
}

// HoldOff is how long learning will wait for the microphone to close.
//
// Bounded rather than indefinite: a stuck recorder must not mean the brain
// silently stops learning altogether, and a minute is already far longer than
// anybody speaks without a pause. A question being answered is waited for
// longer; see GiveWayAtMost.
var HoldOff = 60 * time.Second
