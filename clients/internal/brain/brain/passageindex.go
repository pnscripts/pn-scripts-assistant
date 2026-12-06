package brain

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/quiethours"
)

/*
 * The passage index of the documents it learns from (1.6): kept a bite at a
 * time in the same rhythm as the learning, after it and only when the
 * learning had nothing to do, so the two never run at once; searched by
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

// MeaningWait bounds embedding a question somebody is waiting on: the first
// after a while also loads the model (2.5 s here), and a turn must not wait
// longer than that for passages it may not need.
const MeaningWait = 8 * time.Second

type passageIndex struct {
	once  sync.Once
	index *docindex.Index

	mu      sync.Mutex
	checked time.Time
	have    bool
}

func (b *Brain) passages() *docindex.Index {
	b.passageIdx.once.Do(func() {
		b.passageIdx.index = &docindex.Index{DB: b.DB, Model: docindex.Model}
	})

	return b.passageIdx.index
}

/*
 * passageEmbedder is the model for meaning, or nil when it is not installed
 * (nothing is downloaded for it: words alone still search) or there is no
 * local model server.
 */
func (b *Brain) passageEmbedder(ctx context.Context) docindex.Embedder {
	if b.ollama == nil {
		return nil
	}

	b.passageIdx.mu.Lock()
	defer b.passageIdx.mu.Unlock()

	if time.Since(b.passageIdx.checked) > passageModelCheck {
		ask, cancel := context.WithTimeout(ctx, 5*time.Second)
		b.passageIdx.have = models.New(b.ollama.BaseURL).Has(ask, docindex.Model)
		cancel()

		b.passageIdx.checked = time.Now()
	}

	if !b.passageIdx.have {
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

/*
 * indexPassages takes one bite of keeping the passage index, under the same
 * conditions as reading a place: not while the drive is gone, only inside
 * the quiet hours when they are set, and giving way to every question.
 * Reports whether it did anything.
 */
func (b *Brain) indexPassages(ctx context.Context) bool {
	if b.DB == nil {
		return false
	}

	if gone, _ := b.DriveGone(); gone {
		return false
	}

	if waits, _ := quiethours.Waits(b.QuietHours(), time.Now()); waits {
		return false
	}

	list, err := places.Status(b.Root)
	if err != nil {
		return false
	}

	var roots []docindex.Root

	for _, p := range list {
		root := docindex.Root{Path: p.Path, Reachable: p.Reachable}

		if p.Reachable {
			docs, err := places.DocumentsIn(p)
			if err != nil {
				// Not read this time: kept as if it could not be reached,
				// rather than every document of it forgotten.
				root.Reachable = false
			}

			root.Documents = docs
		}

		roots = append(roots, root)
	}

	budget := docindex.EachBite
	budget.Working = func() { progress.Aside("learning", "Reading documents into the passage index") }

	bite, err := docindex.Take(learning.InBackground(ctx), b.DB, roots, b.passageEmbedder(ctx), docindex.Model, budget)
	if bite.Did() || err != nil {
		progress.BackgroundDone()
	}

	if err != nil {
		b.Log.Warn("the passage index could not be kept", "error", err)

		return false
	}

	if bite.Did() {
		b.Log.Info("kept the passage index", "read", bite.Read, "forgotten", bite.Forgotten,
			"embedded", bite.Embedded, "left to read", bite.LeftToRead, "left to embed", bite.LeftToEmbed)
	}

	return bite.Did()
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

	ask, cancel := context.WithTimeout(ctx, MeaningWait)
	defer cancel()

	var out []cite.Offered

	for _, h := range b.passages().OfferWith(ask, question, func() docindex.Embedder { return b.passageEmbedder(ctx) }, most) {
		out = append(out, cite.Offered{Path: h.Path, Passage: h.Passage})
	}

	return out
}
