package brain

import (
	"context"
	"errors"
	"fmt"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/store"
)

// LessonDecision is what happened to a proposed lesson.
type LessonDecision struct {
	ID        int64  `json:"id"`
	Status    string `json:"status"`
	FactID    int64  `json:"fact_id,omitempty"`
	Duplicate bool   `json:"duplicate,omitempty"`

	// NotKept is why a yes kept nothing: learning.NotKept*.
	NotKept string `json:"not_kept,omitempty"`
	Message string `json:"message"`
}

// DecideLesson accepts or rejects something the brain proposed to remember.
//
// Accepting runs the same Curator as an automatic promotion, so a lesson a
// person approves is still checked for being something already known. Without
// that, the one path a human touches would be the one path that can create
// duplicates.
func (b *Brain) DecideLesson(ctx context.Context, id int64, accept bool) (LessonDecision, error) {
	return b.decideLesson(ctx, id, accept, false)
}

/*
 * DecideLessonInTheWindow is DecideLesson for an answer given on the
 * lesson's own card in the assistant's window (the server takes it with
 * the window's key). The only way something another program told the
 * assistant to remember is accepted: every other way of saying yes (out
 * loud, typed to the assistant, "remember them all", the queue worked
 * through in the background) leaves it where it is, because none of them
 * shows its person that one thing with who told it.
 */
func (b *Brain) DecideLessonInTheWindow(ctx context.Context, id int64, accept bool) (LessonDecision, error) {
	return b.decideLesson(ctx, id, accept, true)
}

// ErrToldInTheWindow is a yes, given anywhere but on its card, to
// something another program told the assistant to remember.
var ErrToldInTheWindow = errors.New("what another program told me to remember is accepted on its card in the assistant's window")

func (b *Brain) decideLesson(ctx context.Context, id int64, accept, inTheWindow bool) (LessonDecision, error) {
	lesson, err := b.DB.Lesson(id)
	if err != nil {
		return LessonDecision{}, err
	}

	if lesson == nil {
		return LessonDecision{}, fmt.Errorf("there is no lesson with id %d", id)
	}

	// Its document changed while the card was on the screen.
	withdrawn := lesson.Status == learning.StatusRejected && b.Learner != nil && b.Learner.Curator.NoLongerSaid(*lesson)
	if withdrawn && accept {
		return LessonDecision{ID: id, Status: learning.StatusRejected, NotKept: learning.NotKeptNoLongerSaid,
			Message: "The document no longer says that, so it was not stored."}, nil
	}

	if lesson.Status != learning.StatusProposed && !withdrawn {
		return LessonDecision{}, fmt.Errorf(
			"that lesson was already %s and cannot be decided again", lesson.Status)
	}

	if accept && !inTheWindow && ToldByAnotherProgram(*lesson) {
		return LessonDecision{}, ErrToldInTheWindow
	}

	if lesson.Confidence == store.Unsaid {
		return b.decideUnsaid(*lesson, accept)
	}

	if !accept {
		// Marked as its person's no, so a reading of the same document
		// does not ask it again.
		if err := b.DB.DeclineLesson(id); err != nil {
			return LessonDecision{}, err
		}

		return LessonDecision{ID: id, Status: learning.StatusRejected,
			Message: "Rejected. The brain will not remember it."}, nil
	}

	kept, err := b.Learner.Curator.PromoteFor(ctx, *lesson)
	if err != nil {
		return LessonDecision{}, fmt.Errorf("could not store that: %w", err)
	}

	// The office may have been left, or its document taken back, while the
	// yes was being stored.
	if kept.ID != 0 && b.ofTheOffice(lesson.Source) {
		b.forgetOfficeStrays()

		if believed, err := b.DB.Believed(kept.ID); err == nil && !believed {
			kept = learning.Promotion{NotKept: learning.NotKeptNoLongerSaid}
		}
	}

	switch kept.NotKept {
	case "":
	case learning.NotKeptNoLongerSaid:
		return LessonDecision{ID: id, Status: learning.StatusRejected, NotKept: kept.NotKept,
			Message: "The document no longer says that, so it was not stored."}, nil
	case learning.NotKeptCorrected:
		return LessonDecision{ID: id, Status: learning.StatusRejected, NotKept: kept.NotKept,
			Message: "You corrected or forgot that wording before, so it was not stored."}, nil
	default:
		return LessonDecision{ID: id, Status: learning.StatusRejected, Duplicate: true, NotKept: kept.NotKept,
			Message: "The brain already knew that, so it was not stored twice."}, nil
	}

	return LessonDecision{ID: id, Status: learning.StatusPromoted, FactID: kept.ID,
		Message: "Remembered."}, nil
}

/*
 * decideUnsaid answers the card about a line its document no longer says:
 * kept as its person's own, or let go.
 */
func (b *Brain) decideUnsaid(lesson store.Lesson, keep bool) (LessonDecision, error) {
	if !keep {
		if err := b.DB.LetGo(lesson.ID); err != nil {
			return LessonDecision{}, err
		}

		return LessonDecision{ID: lesson.ID, Status: learning.StatusRejected, Message: "Let go: the document no longer says it."}, nil
	}

	fact, kept, err := b.DB.KeepAnyway(lesson.ID)
	if err != nil {
		return LessonDecision{}, err
	}

	// The office may have been left in this moment.
	if kept && b.ofTheOffice(lesson.Source) {
		b.forgetOfficeStrays()

		if kept, err = b.DB.Believed(fact); err != nil {
			return LessonDecision{}, err
		}
	}

	if !kept {
		return LessonDecision{ID: lesson.ID, Status: learning.StatusRejected, NotKept: learning.NotKeptNoLongerSaid,
			Message: "That was decided otherwise meanwhile, so nothing was stored."}, nil
	}

	return LessonDecision{ID: lesson.ID, Status: learning.StatusPromoted, FactID: fact, Message: "Remembered."}, nil
}
