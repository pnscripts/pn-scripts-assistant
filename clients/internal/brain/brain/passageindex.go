package brain

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/quiethours"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The passage index of the documents it learns from (1.6): kept a bite at a
 * time in the same rhythm as the learning, and never beside it (the order of
 * the two is readingRound's, documents.go); searched by
 * read_document with a question and no path, and offered with a question
 * when a passage comes close. See package docindex.
 */

// passageModelCheck is how long the answer to "is the model for meaning
// installed" is trusted, so a turn does not ask Ollama every time.
const passageModelCheck = 5 * time.Minute

// OfferedPassages is how many passages are offered with a typed question,
// and with a spoken one; each is one line of prompt.
const (
	OfferedPassages       = 2
	OfferedPassagesSpoken = 1
)

// OfferedLength is how many characters of the offered passages are shown
// with a typed question, together, and with a spoken one, whose wait is the reading of the prompt.
// Measured: docs/decisions/0014.
const (
	OfferedLength       = 1200
	OfferedLengthSpoken = 300
)

// MeaningWait bounds embedding a question somebody asked to search for: the
// first after a while also loads the model (2.5 s here, more under load).
const MeaningWait = 8 * time.Second

// OfferWait bounds it for the passages offered with every question, which
// nobody asked for: a little more than loading the model takes, and past it
// the turn goes on with words alone.
const OfferWait = 3 * time.Second

type passageIndex struct {
	once  sync.Once
	index *docindex.Index

	mu      sync.Mutex
	checked time.Time
	have    bool

	// tries counts documents that ran out of time, across rounds.
	tries docindex.Tries

	// For the Documents screen (documents.go), under mu: what is being done
	// to a document now, how recognising one last ended when it did not,
	// and how many the last round left to read.
	busy map[string]string
	said map[string]string
	left int

	// waiting is which of them are the person's or the office's.
	waiting []string

	// arrived counts the deliveries not read yet (readDelivered).
	arrived atomic.Int64

	// recognising is the one scan being recognised now ("" for none).
	recognising string

	// wake is a nudge to read now (readingWake).
	wakeOnce sync.Once
	wake     chan struct{}

	// The person's own documents (owndocuments.go): how many wait to be
	// read and when that was counted, under mu, and a nudge to read them.
	ownLeft    int
	ownCounted time.Time
	ownOnce    sync.Once
	own        chan struct{}
}

func (b *Brain) passages() *docindex.Index {
	b.passageIdx.once.Do(func() {
		b.passageIdx.index = &docindex.Index{DB: b.DB, Model: docindex.Model, Hidden: b.hiddenPassage}
	})

	return b.passageIdx.index
}

/*
 * passageEmbedder is the model for meaning, or nil when it is not installed
 * (nothing is downloaded for it: words alone still search) or there is no
 * local model server. Ollama is asked at most once in passageModelCheck,
 * and never while the lock is held, so a turn does not wait behind it.
 */
func (b *Brain) passageEmbedder(ctx context.Context) docindex.Embedder {
	if b.ollama == nil {
		return nil
	}

	b.passageIdx.mu.Lock()
	fresh := time.Since(b.passageIdx.checked) <= passageModelCheck
	have := b.passageIdx.have
	b.passageIdx.mu.Unlock()

	if !fresh {
		ask, cancel := context.WithTimeout(ctx, 5*time.Second)
		have = models.New(b.ollama.BaseURL).Has(ask, docindex.Model)
		cancel()

		b.passageIdx.mu.Lock()
		b.passageIdx.checked, b.passageIdx.have = time.Now(), have
		b.passageIdx.mu.Unlock()
	}

	if !have {
		return nil
	}

	client := b.ollama.HTTPClient
	if client == nil {
		client = &http.Client{}
	}

	// Kept loaded for ten minutes after the last passage or question, not
	// the half hour the chat model is: it is 1.5 GB of memory.
	return &llm.Ollama{BaseURL: b.ollama.BaseURL, EmbedName: docindex.Model, KeepAlive: "10m", HTTPClient: client}
}

// lazyEmbedder asks whether the model is there only when a passage is
// actually to be embedded, so a round with nothing to do sends no request.
type lazyEmbedder struct {
	b   *Brain
	ctx context.Context

	once sync.Once
	e    docindex.Embedder
}

func (l *lazyEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	l.once.Do(func() { l.e = l.b.passageEmbedder(l.ctx) })

	if l.e == nil {
		return nil, docindex.ErrNoModel
	}

	vector, err := l.e.Embed(ctx, text)

	// Removed since it was found installed: nothing is set aside for it,
	// and the next round asks again.
	var status *llm.StatusError
	if errors.As(err, &status) && status.Code == http.StatusNotFound {
		l.b.passageIdx.mu.Lock()
		l.b.passageIdx.checked = time.Time{}
		l.b.passageIdx.mu.Unlock()

		return nil, fmt.Errorf("%w: %v", docindex.ErrNoModel, err)
	}

	return vector, err
}

/*
 * hiddenPassage is a path the index must not hold or show: a protected file
 * (package protect), except that two folders inside the brain's own, which is
 * protected, are there to be read: the knowledge folder, where its owner
 * puts what it should learn from, and the documents the office shares. Until
 * 2.0.5 the second was forgotten here, so no document of an office was ever
 * in the index, on the Documents screen or found by a question. Nothing in
 * them that is a link to somewhere else (places.LeadsOut).
 */
func (b *Brain) hiddenPassage(path string) bool {
	clean := filepath.Clean(path)
	office := filepath.Clean(places.Office(b.Root))
	toRead := false

	for _, folder := range []string{filepath.Clean(places.Knowledge(b.Root)), office} {
		if !strings.HasPrefix(clean, folder+string(filepath.Separator)) {
			continue
		}

		if places.LeadsOut(folder, clean) {
			return true
		}

		// What the office took back, or left behind, is not shown between
		// the file going and the index forgetting it.
		if _, err := os.Lstat(clean); folder == office && (err != nil || places.LeadsOut(b.Root, office)) {
			return true
		}

		toRead = true
	}

	rule, ask := protect.Ask(path)
	if !ask {
		return false
	}

	if rule.ID == "brain" && toRead {
		_, his := protect.AskOwn(path)

		return his
	}

	return true
}

/*
 * indexPassages takes one bite of keeping the passage index, under the same
 * conditions as reading a place: not while the drive is gone, only inside
 * the quiet hours when they are set, and giving way to every question.
 * Reports whether it did anything.
 */
func (b *Brain) indexPassages(ctx context.Context) bool {
	roots, may := b.toIndex()
	if !may {
		return false
	}

	bite, ok := b.indexBite(ctx, roots, docindex.EachBite, true)

	return ok && bite.Did()
}

// toIndex is the places with their documents, when the index may be worked
// on now.
func (b *Brain) toIndex() ([]docindex.Root, bool) {
	if b.DB == nil {
		return nil, false
	}

	if gone, _ := b.DriveGone(); gone {
		return nil, false
	}

	if waits, _ := quiethours.Waits(b.QuietHours(), time.Now()); waits {
		return nil, false
	}

	roots, err := b.documentRoots()

	return roots, err == nil
}

// indexBite is one bite of the passage index within budget, giving way to
// questions when yields; not ok when it could not be taken.
func (b *Brain) indexBite(ctx context.Context, roots []docindex.Root, budget docindex.Budget, yields bool) (docindex.Bite, bool) {
	worked := false

	budget.Tries = &b.passageIdx.tries
	budget.Stop = b.readingHeld
	budget.Working = func() {
		worked = true

		progress.Aside("learning", "Reading documents into the passage index")
	}

	working := ctx
	if yields {
		working = learning.InBackground(ctx)
	}

	bite, err := docindex.Take(working, b.DB, roots, &lazyEmbedder{b: b, ctx: ctx}, docindex.Model, budget)

	b.passageIdx.mu.Lock()
	b.passageIdx.left = bite.LeftToRead

	// One cut short did not see them all: what was known before stands.
	if err == nil {
		b.passageIdx.waiting = bite.Waiting
		b.passageIdx.ownLeft, b.passageIdx.ownCounted = len(bite.Waiting), time.Now()
	}

	b.passageIdx.mu.Unlock()

	// Whatever came of it: a round that began to embed and found no model
	// did nothing, and must not leave its line on the screen.
	if worked || bite.Did() || err != nil {
		progress.BackgroundDone()
	}

	if err != nil {
		// Out of the time it was given: the next round goes on.
		if ctx.Err() == nil {
			b.Log.Warn("the passage index could not be kept", "error", err)
		}

		return bite, false
	}

	if bite.Did() {
		b.Log.Info("kept the passage index", "read", bite.Read, "forgotten", bite.Forgotten,
			"embedded", bite.Embedded, "left to read", bite.LeftToRead, "left to embed", bite.LeftToEmbed)
	}

	return bite, true
}

// SearchLearnedDocuments is read_document asked a question with no path.
func (b *Brain) SearchLearnedDocuments(ctx context.Context, question string) (string, error) {
	if b.DB == nil {
		return "", fmt.Errorf("there is no memory to search")
	}

	ask, cancel := context.WithTimeout(ctx, MeaningWait)
	defer cancel()

	hits, way, err := b.passages().SearchWith(ask, question, func() docindex.Embedder { return b.passageEmbedder(ctx) }, MostOfferedBySearch)
	if err != nil {
		return "", err
	}

	for _, h := range hits {
		if h.Part != "" {
			tools.SaidPartly(ctx, tools.Partly{Path: h.Path, Damaged: h.Part == store.ReasonDamaged})
		}
	}

	return docindex.Format(hits, way), nil
}

// MostOfferedBySearch is how many passages a search of the learned
// documents gives, as many as a search of one document.
const MostOfferedBySearch = 5

// offerPassages is the passages offered with a question nobody asked to
// search for; see docindex.Index.Offer.
func (b *Brain) offerPassages(ctx context.Context, question string, spoken bool) []cite.Offered {
	if b.DB == nil {
		return nil
	}

	most := OfferedPassages
	if spoken {
		most = OfferedPassagesSpoken
	}

	ask, cancel := context.WithTimeout(ctx, OfferWait)
	defer cancel()

	var out []cite.Offered

	for _, h := range b.passages().OfferWith(ask, question, func() docindex.Embedder { return b.passageEmbedder(ctx) }, most) {
		out = append(out, cite.Offered{Path: h.Path, Passage: h.Passage, Part: h.Part != ""})
	}

	return out
}
