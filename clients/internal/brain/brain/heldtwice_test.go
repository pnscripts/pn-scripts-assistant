package brain

import (
	"context"
	"sync/atomic"
	"testing"
)

// longer is a model for the memory whose vectors are of another size, so
// that it finds nothing in what the one before it made.
type longer struct{ away }

func (l longer) Embed(ctx context.Context, text string) ([]float32, error) {
	v, err := l.away.Embed(ctx, text)

	return append(v, 0), err
}

/*
 * After a change of the model for the memory a line can be believed twice,
 * once by each model. When the documents of the first let it go, it is not
 * handed to a document that believes it itself: that would be one document
 * with one line twice, for good (eleventh review, 01.01.2027, its third run).
 */
func TestAMemoryIsNotHandedToADocumentThatHasIt(t *testing.T) {
	q := newSequence(t)

	want := func(when, believed string) {
		t.Helper()

		if got, asked := q.state(); got != believed || asked != "" {
			t.Errorf("%s: believed %q, asked %q, want %q and nothing", when, got, asked, believed)
		}
	}

	for _, step := range []string{"K=300", "L=300", "M=300", "N=300", "K=-"} {
		q.do(step)
	}

	want("three of four say it", "300")

	q.b.Learner.Curator.Embedder = longer{away{is: new(atomic.Bool)}}
	q.do("N=300")
	want("read again by another model", "300, 300")

	q.do("L=-")
	q.do("M=-")
	want("only N says it", "300")

	q.do("N=-")
	want("nobody says it", "")
}
