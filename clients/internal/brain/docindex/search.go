package docindex

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/passages"
	"pn-scripts-assistant/internal/brain/store"
)

// Hit is a passage of a learned document that answers a question.
type Hit struct {
	Path string
	passages.Passage

	// ByMeaning and ByWords say which ranking it came from; Similarity is
	// its cosine to the question when it has a vector.
	ByMeaning  bool
	ByWords    bool
	Similarity float64

	// Part is why only a part of its document was read, or nothing.
	Part string
}

// Way is how a search was made.
type Way struct {
	Meaning bool

	// Why is why meaning was not used, when it was not.
	Why string

	Documents, Passages, Embedded int

	// Part is the documents read only in part, by the path: what is not
	// found may stand in the rest of one of them.
	Part []string
}

/*
 * OfferFloor is how close by meaning a passage must come to a question to be
 * offered with it unasked, for bge-m3. Measured on bg2 (see
 * passages/bg2_meaning_test.go): the best passage of a question none of the
 * twelve documents answers came at most 0.507 close (twelve such questions,
 * half 0.416), the right one when found first at least 0.492 and half 0.609.
 * Above all the unanswerable ones, losing a few right ones; a passage
 * offered unasked costs prompt on every turn, so an unneeded one costs more
 * than a missed one, which the search tool still finds.
 */
const OfferFloor = 0.52

// KeptInMemory is how long the index stays loaded after its last search.
var KeptInMemory = 10 * time.Minute

/*
 * RefreshVectorsAfter is how stale the vectors of a loaded index may grow:
 * while the index is being embedded every bite adds some, and loading and
 * unsealing all of it again for each question would cost more than the few
 * new vectors bring. A document that came or went is taken in at once.
 */
var RefreshVectorsAfter = 2 * time.Minute

// Index is the passage index loaded for searching, kept until it changes or
// has not been searched for KeptInMemory.
type Index struct {
	DB    Store
	Model string

	// Hidden is a path never to find or offer (a protected file), asked at
	// every search because the rules can change after a file was indexed;
	// nil is none.
	Hidden func(path string) bool

	mu      sync.Mutex
	gen     store.IndexGeneration
	loaded  time.Time
	list    []store.IndexedPassage
	corpus  *passages.Corpus
	docs    int
	vectors int
	drop    *time.Timer

	// part is why a document was read only in part, by its path.
	part map[string]string
}

// load is the index as it is now, loaded again only when it changed.
func (x *Index) load() ([]store.IndexedPassage, *passages.Corpus, int, int, error) {
	gen, err := x.DB.PassageIndexGeneration()
	if err != nil {
		return nil, nil, 0, 0, err
	}

	x.mu.Lock()
	defer x.mu.Unlock()

	stale := x.corpus == nil || gen.Documents != x.gen.Documents ||
		gen.Vectors != x.gen.Vectors && time.Since(x.loaded) >= RefreshVectorsAfter

	if stale {
		list, err := x.DB.IndexedPassages(x.Model)
		if err != nil {
			return nil, nil, 0, 0, err
		}

		plain := make([]passages.Passage, len(list))
		docs := map[string]bool{}
		vectors := 0

		for i, p := range list {
			plain[i] = passages.Passage{N: p.N, Text: p.Text, Page: p.Page, FirstLine: p.FirstLine, LastLine: p.LastLine}
			docs[p.Path] = true

			if p.Vector != nil {
				vectors++
			}
		}

		known, err := x.DB.IndexedDocuments(x.Model)
		if err != nil {
			return nil, nil, 0, 0, err
		}

		x.part = map[string]string{}

		for _, d := range known {
			if store.PartRead(d.Reason) {
				x.part[d.Path] = d.Reason
			}
		}

		x.gen, x.list, x.corpus, x.docs, x.vectors = gen, list, passages.NewCorpus(plain), len(docs), vectors
		x.loaded = time.Now()
	}

	if x.drop == nil {
		x.drop = time.AfterFunc(KeptInMemory, x.forget)
	} else {
		x.drop.Reset(KeptInMemory)
	}

	return x.list, x.corpus, x.docs, x.vectors, nil
}

// PartOf is why only a part of a document was read, or nothing.
func (x *Index) PartOf(path string) string {
	x.mu.Lock()
	defer x.mu.Unlock()

	return x.part[path]
}

// forget lets the loaded index go, so a resting assistant holds none of it.
func (x *Index) forget() {
	x.mu.Lock()
	defer x.mu.Unlock()

	x.gen, x.list, x.corpus, x.docs, x.vectors = store.IndexGeneration{}, nil, nil, 0, 0
}

// Loaded reports whether the index is held in memory now.
func (x *Index) Loaded() bool {
	x.mu.Lock()
	defer x.mu.Unlock()

	return x.corpus != nil
}

/*
 * Search is the passages of every learned document that answer a question
 * best, at most most of them: by meaning and by words in turn, meaning first,
 * when embedder is there and passages carry its vectors; by words alone
 * otherwise. A passage that shares no word with the question is found by
 * meaning only.
 */
func (x *Index) Search(ctx context.Context, question string, embedder Embedder, most int) ([]Hit, Way, error) {
	return x.SearchWith(ctx, question, func() Embedder { return embedder }, most)
}

// SearchWith is Search asking for the embedder only when there are vectors
// to compare with, so an empty index asks the model server nothing.
func (x *Index) SearchWith(ctx context.Context, question string, embedderFor func() Embedder, most int) ([]Hit, Way, error) {
	list, corpus, docs, vectors, err := x.load()
	if err != nil {
		return nil, Way{}, err
	}

	way := Way{Documents: docs, Passages: len(list), Embedded: vectors}

	if len(list) == 0 || most <= 0 {
		return nil, way, nil
	}

	x.mu.Lock()
	part := x.part
	x.mu.Unlock()

	for path := range part {
		if x.Hidden == nil || !x.Hidden(path) {
			way.Part = append(way.Part, path)
		}
	}

	sort.Strings(way.Part)

	var byWords []int

	words := map[int]bool{}

	// Asked once per document, not once per passage.
	hiddenPath := map[string]bool{}
	hide := func(i int) bool {
		if x.Hidden == nil {
			return false
		}

		path := list[i].Path

		h, asked := hiddenPath[path]
		if !asked {
			h = x.Hidden(path)
			hiddenPath[path] = h
		}

		return h
	}

	for _, s := range corpus.BestIndexes(question, len(list)) {
		if !hide(s.At) {
			byWords = append(byWords, s.At)
			words[s.At] = true
		}
	}

	similarity := map[int]float64{}

	var (
		byMeaning []int
		embedder  Embedder
	)

	if vectors > 0 && embedderFor != nil {
		embedder = embedderFor()
	}

	switch {
	case vectors == 0 && embedderFor != nil && embedderFor() == nil:
		way.Why = "no model for meaning (" + x.Model + ") is installed"
	case vectors == 0:
		way.Why = "no passage is embedded yet"
	case embedder == nil:
		way.Why = "no model for meaning (" + x.Model + ") is installed"
	default:
		asked, err := embedder.Embed(ctx, question)
		if err != nil {
			way.Why = "the model for meaning did not answer: " + err.Error()

			break
		}

		way.Meaning = true

		for i, p := range list {
			if p.Vector != nil && !hide(i) {
				similarity[i] = cosine(asked, p.Vector)
				byMeaning = append(byMeaning, i)
			}
		}

		sort.SliceStable(byMeaning, func(a, b int) bool {
			return similarity[byMeaning[a]] > similarity[byMeaning[b]]
		})
	}

	order := passages.Interleave(byMeaning, byWords)

	var hits []Hit

	for _, i := range order {
		if len(hits) == most {
			break
		}

		p := list[i]
		_, meant := similarity[i]

		hits = append(hits, Hit{
			Path:       p.Path,
			Passage:    passages.Passage{N: p.N, Text: p.Text, Page: p.Page, FirstLine: p.FirstLine, LastLine: p.LastLine},
			ByMeaning:  meant && way.Meaning,
			ByWords:    words[i],
			Similarity: similarity[i],
			Part:       part[p.Path],
		})
	}

	return hits, way, nil
}

/*
 * Offer is what is offered with a question nobody asked to search for: at
 * most most passages, each close by meaning (OfferFloor, for the model it
 * was measured on) or, without meaning, sharing at least two different words
 * with the question. A passage whose own meaning is not taken in yet (a
 * document that has just arrived) is judged by its words, whatever is known
 * of the others.
 */
func (x *Index) Offer(ctx context.Context, question string, embedder Embedder, most int) []Hit {
	return x.OfferWith(ctx, question, func() Embedder { return embedder }, most)
}

// OfferWith is Offer asking for the embedder only when it is needed.
func (x *Index) OfferWith(ctx context.Context, question string, embedderFor func() Embedder, most int) []Hit {
	hits, way, err := x.SearchWith(ctx, question, embedderFor, most*3)
	if err != nil {
		return nil
	}

	var out []Hit

	for _, h := range hits {
		if len(out) == most {
			break
		}

		close := way.Meaning && x.Model == Model && h.Similarity >= OfferFloor
		worded := (!way.Meaning || !h.ByMeaning) && sharedTerms(question, h.Text) >= 2

		if close || worded {
			out = append(out, h)
		}
	}

	return out
}

func sharedTerms(a, b string) int {
	in := map[string]bool{}
	for _, t := range passages.Terms(b) {
		in[t] = true
	}

	seen := map[string]bool{}

	for _, t := range passages.Terms(a) {
		if in[t] {
			seen[t] = true
		}
	}

	return len(seen)
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}

	var dot, na, nb float64

	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}

	if na == 0 || nb == 0 {
		return 0
	}

	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

/*
 * Format writes hits as the search tool gives them to the model: a line on
 * what was searched and how, then each document's passages under a line
 * naming it, both names quoted (a name is the one part somebody else chose,
 * and quoted, no line of it can stand as a passage or a document), and each
 * passage as passages.Block writes it. The citation ledger reads it back.
 */
func Format(hits []Hit, way Way) string {
	var b strings.Builder

	how := "by meaning and by words"
	if !way.Meaning {
		how = "by words only, because " + way.Why
	}

	if way.Passages == 0 {
		return "No document has been read into the passage index yet. The places the assistant learns from " +
			"are read while nobody is waiting; read_document reads one document now."
	}

	if len(hits) == 0 {
		fmt.Fprintf(&b, "No passage of the %d learned documents (%d passages) answers the question, searched %s.",
			way.Documents, way.Passages, how)

		if len(way.Part) > 0 {
			b.WriteString(" " + partNote(way.Part))
		}

		return b.String()
	}

	fmt.Fprintf(&b, "Passages of the learned documents that best answer the question, best first "+
		"(%d of %d passages in %d documents, searched %s).\n", len(hits), way.Passages, way.Documents, how)

	if way.Meaning && way.Embedded < way.Passages {
		fmt.Fprintf(&b, "%d passages are not embedded yet and were searched by words only.\n", way.Passages-way.Embedded)
	}

	if len(way.Part) > 0 {
		b.WriteString(partNote(way.Part) + "\n")
	}

	for _, h := range hits {
		fmt.Fprintf(&b, "\nFrom %q at %q:\n", filepath.Base(h.Path), h.Path)
		b.WriteString(passages.Block(h.Passage))
	}

	return b.String()
}

// partNote says which documents were read only in part, and what follows.
func partNote(paths []string) string {
	names := make([]string, 0, 5)

	for _, p := range paths[:min(len(paths), 5)] {
		names = append(names, strconv.Quote(filepath.Base(p)))
	}

	list := strings.Join(names, ", ")
	if more := len(paths) - len(names); more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	}

	return "Read only in part, because they are very long or damaged: " + list + ". What is not found may stand in the rest of them; say so."
}
