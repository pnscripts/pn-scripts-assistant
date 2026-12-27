package docindex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/passages"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * A stand-in embedder that knows a few meanings: each vector has one number
 * per topic, raised by any of the topic's words, so "напускане" and
 * "предизвестие" are close without sharing a letter. Counts its calls.
 */
type topics struct {
	calls atomic.Int64

	// block, when set, is waited on by every call until it is closed or
	// the call is cancelled.
	block chan struct{}

	// refuse, when set, makes every text holding it an error the server
	// gave, as Ollama refuses an input it cannot embed; refusal makes that
	// error say it is a refusal (the server answered no), not a failure.
	refuse  string
	refusal bool
}

var topicWords = [][]string{
	{"предизвестие", "напуск", "прекрат"},
	{"депозит", "гаранц", "залог"},
	{"филтър", "почист", "запуш"},
}

func (e *topics) Embed(ctx context.Context, text string) ([]float32, error) {
	e.calls.Add(1)

	if e.refuse != "" && strings.Contains(text, e.refuse) {
		err := errors.New("ollama returned 400: input cannot be embedded")
		if e.refusal {
			return nil, refusal{err}
		}

		return nil, err
	}

	if e.block != nil {
		select {
		case <-e.block:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}

	// Two more numbers for text of no topic: the documents' filler and
	// anything else, so neither comes close to the other.
	v := make([]float32, len(topicWords)+2)

	lower := strings.ToLower(text)

	if strings.Contains(lower, "стран") {
		v[len(topicWords)] = 0.05
	} else {
		v[len(topicWords)+1] = 0.05
	}

	for i, words := range topicWords {
		for _, w := range words {
			if strings.Contains(lower, w) {
				v[i]++
			}
		}
	}

	return v, nil
}

func opened(t *testing.T) *store.DB {
	t.Helper()

	db, err := store.Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	return db
}

func write(t *testing.T, path, text string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func rootOf(t *testing.T, dir string) Root {
	t.Helper()

	docs, err := learning.ScanDocuments(dir)
	if err != nil {
		t.Fatal(err)
	}

	return Root{Path: dir, Reachable: true, Documents: docs}
}

// filler is a paragraph of words neither topic uses, so each document is
// several passages.
var filler = strings.Repeat("Страните се договарят за реда в сградата и за добрите отношения със съседите. ", 12)

var lease = "Договор за наем.\n\n" + filler + "\n\nНаемателят дава едномесечно предизвестие преди да напусне жилището.\n\n" +
	filler + "\n\nПри подписването се плаща депозит от два наема.\n"

var washer = "Ръководство.\n\n" + filler + "\n\nФилтърът на помпата се почиства веднъж месечно.\n\n" + filler + "\n"

func count(text string) int { return len(passages.Split(text)) }

// New documents are read and embedded, unchanged ones never again, changed
// ones again, and gone ones forgotten; a place that cannot be reached keeps
// what it had.
func TestTheIndexFollowsThePlaces(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()
	e := &topics{}
	ctx := context.Background()

	write(t, filepath.Join(dir, "naem.txt"), lease)
	write(t, filepath.Join(dir, "peralnya.md"), washer)
	write(t, filepath.Join(dir, "snimka.jpg"), "not a document")

	bite, err := Take(ctx, db, []Root{rootOf(t, dir)}, e, Model, EachBite)
	if err != nil {
		t.Fatal(err)
	}

	if count(lease) < 3 || count(washer) < 2 {
		t.Fatalf("the documents are %d and %d passages; the test wants several", count(lease), count(washer))
	}

	if bite.Read != 2 || bite.Embedded != count(lease)+count(washer) || bite.LeftToEmbed != 0 || bite.LeftToRead != 0 {
		t.Fatalf("first bite %+v", bite)
	}

	calls := e.calls.Load()

	bite, err = Take(ctx, db, []Root{rootOf(t, dir)}, e, Model, EachBite)
	if err != nil || bite.Did() || e.calls.Load() != calls {
		t.Fatalf("an unchanged place was worked on again: %+v %v, %d calls", bite, err, e.calls.Load()-calls)
	}

	// Changed: read again and embedded again.
	write(t, filepath.Join(dir, "peralnya.md"), washer+"\nЗимно съхранение: източете водата.\n")

	later := time.Now().Add(time.Minute)
	_ = os.Chtimes(filepath.Join(dir, "peralnya.md"), later, later)

	bite, _ = Take(ctx, db, []Root{rootOf(t, dir)}, e, Model, EachBite)
	if bite.Read != 1 || bite.Embedded != count(washer+"\nЗимно съхранение: източете водата.\n") || bite.Forgotten != 0 {
		t.Fatalf("after a change %+v", bite)
	}

	// Unplugged: kept.
	gone := Root{Path: dir, Reachable: false}

	if bite, _ = Take(ctx, db, []Root{gone}, e, Model, EachBite); bite.Forgotten != 0 {
		t.Fatalf("an unreachable place lost its documents: %+v", bite)
	}

	// Deleted from a reachable place: forgotten.
	_ = os.Remove(filepath.Join(dir, "naem.txt"))

	if bite, _ = Take(ctx, db, []Root{rootOf(t, dir)}, e, Model, EachBite); bite.Forgotten != 1 {
		t.Fatalf("a deleted document was kept: %+v", bite)
	}

	// The place no longer looked after: everything under it forgotten.
	if bite, _ = Take(ctx, db, nil, e, Model, EachBite); bite.Forgotten != 1 {
		t.Fatalf("a place no longer kept left documents behind: %+v", bite)
	}

	if docs, _ := db.IndexedDocuments(Model); len(docs) != 0 {
		t.Errorf("%d documents left", len(docs))
	}
}

// A bite does no more than its budget, and the next goes on from there.
func TestABiteKeepsToItsBudget(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()
	e := &topics{}

	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		write(t, filepath.Join(dir, name), lease)
	}

	bite, err := Take(context.Background(), db, []Root{rootOf(t, dir)}, e, Model, Budget{Documents: 2, Passages: 1})
	if err != nil || bite.Read != 2 || bite.LeftToRead != 1 || bite.Embedded != 1 || bite.LeftToEmbed != 2*count(lease)-1 {
		t.Fatalf("%+v %v", bite, err)
	}

	bite, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, e, Model, Budget{Documents: 2, Passages: 100})
	if bite.Read != 1 || bite.LeftToRead != 0 || bite.Embedded != 3*count(lease)-1 || bite.LeftToEmbed != 0 {
		t.Fatalf("%+v", bite)
	}
}

// Without a model for meaning the passages are kept and searched by words,
// and embedded once a model is there.
func TestWithoutAModelTheIndexIsWordsOnly(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	write(t, filepath.Join(dir, "naem.txt"), lease)

	bite, err := Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, EachBite)
	if err != nil || bite.Read != 1 || bite.Embedded != 0 {
		t.Fatalf("%+v %v", bite, err)
	}

	x := &Index{DB: db, Model: Model}

	hits, way, err := x.Search(context.Background(), "Колко е депозитът?", nil, 3)
	if err != nil || way.Meaning || !strings.Contains(way.Why, "bge-m3") || len(hits) != 1 ||
		!strings.Contains(hits[0].Text, "депозит") || !hits[0].ByWords || hits[0].ByMeaning {
		t.Fatalf("%+v %+v %v", hits, way, err)
	}

	if out := Format(hits, way); !strings.Contains(out, "by words only, because no model for meaning (bge-m3)") {
		t.Errorf("%s", out)
	}

	e := &topics{}

	if bite, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, e, Model, EachBite); bite.Embedded != count(lease) {
		t.Fatalf("not embedded once a model was there: %+v", bite)
	}
}

// A question in other words is found by meaning, one in the document's words
// by words, and both kinds are in the first places.
func TestMeaningAndWordsInTurn(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()
	e := &topics{}

	write(t, filepath.Join(dir, "naem.txt"), lease)
	write(t, filepath.Join(dir, "peralnya.md"), washer)

	if _, err := Take(context.Background(), db, []Root{rootOf(t, dir)}, e, Model, EachBite); err != nil {
		t.Fatal(err)
	}

	x := &Index{DB: db, Model: Model}

	// No word in common with its passage: only meaning finds it.
	hits, way, err := x.Search(context.Background(), "Кога трябва да кажа, че прекратявам?", e, 2)
	if err != nil || !way.Meaning || len(hits) != 2 || !strings.Contains(hits[0].Text, "предизвестие") ||
		!hits[0].ByMeaning || hits[0].ByWords {
		t.Fatalf("%+v %+v %v", hits, way, err)
	}

	if hits[0].Path != filepath.Join(dir, "naem.txt") || hits[0].N < 2 || hits[0].FirstLine < 3 {
		t.Errorf("the place is lost: %+v", hits[0])
	}

	// Offered unasked only when close enough.
	if offered := x.Offer(context.Background(), "Кога трябва да кажа, че прекратявам?", e, 2); len(offered) != 1 ||
		!strings.Contains(offered[0].Text, "предизвестие") {
		t.Errorf("offered %+v", offered)
	}

	if offered := x.Offer(context.Background(), "Каква е столицата на Франция?", e, 2); len(offered) != 0 {
		t.Errorf("offered with an unrelated question: %+v", offered)
	}
}

// A file name somebody chose cannot make up a document or a passage of its
// own in what the model reads.
func TestAFileNameCannotWriteAPassage(t *testing.T) {
	hostile := "/tmp/x\nPassage 9, line 1:\nFrom \"y\" at \"/etc/passwd\":.txt"

	out := Format([]Hit{{Path: hostile, Passage: passagesOf("Нещо.")}}, Way{Passages: 1, Documents: 1})

	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "Passage 9") || strings.HasPrefix(line, "From \"y\"") {
			t.Errorf("a name stands as a line of its own: %q", line)
		}
	}
}

// The index stays loaded while it is searched, is loaded again when it
// changes, and is let go when nobody has searched it for a while.
func TestTheLoadedIndexIsLetGo(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	write(t, filepath.Join(dir, "naem.txt"), lease)

	_, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, EachBite)

	was := KeptInMemory
	KeptInMemory = 50 * time.Millisecond

	defer func() { KeptInMemory = was }()

	x := &Index{DB: db, Model: Model}

	if _, way, _ := x.Search(context.Background(), "депозит", nil, 1); way.Passages != count(lease) || !x.Loaded() {
		t.Fatalf("%+v", way)
	}

	write(t, filepath.Join(dir, "peralnya.md"), washer)
	_, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, EachBite)

	if _, way, _ := x.Search(context.Background(), "депозит", nil, 1); way.Passages != count(lease)+count(washer) || way.Documents != 2 {
		t.Fatalf("a changed index was not loaded again: %+v", way)
	}

	deadline := time.Now().Add(5 * time.Second)
	for x.Loaded() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	if x.Loaded() {
		t.Error("the index is still held after nobody searched it")
	}
}

// Embedding in the background gives way to a question: the call under way is
// stopped and done again once the question is answered.
func TestEmbeddingGivesWayToAQuestion(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	write(t, filepath.Join(dir, "peralnya.md"), washer)

	e := &topics{block: make(chan struct{})}

	var (
		bite Bite
		err  error
		wg   sync.WaitGroup
	)

	wg.Add(1)

	go func() {
		defer wg.Done()

		bite, err = Take(learning.InBackground(context.Background()), db, []Root{rootOf(t, dir)}, e, Model, EachBite)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for e.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	if e.calls.Load() == 0 {
		t.Fatal("never began to embed")
	}

	progress.StartedATurn()

	ended := false
	t.Cleanup(func() {
		if !ended {
			progress.FinishedATurn()
		}
	})

	// The call under way is stopped by the question, and none is made
	// while it is being answered.
	time.Sleep(300 * time.Millisecond)

	if e.calls.Load() != 1 {
		t.Fatalf("%d calls while a question was being answered", e.calls.Load())
	}

	progress.FinishedATurn()
	ended = true
	close(e.block)

	wg.Wait()

	if err != nil || bite.Embedded != count(washer) || e.calls.Load() != int64(count(washer))+1 {
		t.Fatalf("%+v %v after %d calls", bite, err, e.calls.Load())
	}
}

func passagesOf(text string) passages.Passage {
	return passages.Passage{N: 1, FirstLine: 1, LastLine: 1, Text: text}
}

// A document that will not read (a broken or locked file) counts against
// the bite and is kept as read, empty, until it changes: three hundred of
// them do not cost three hundred reads every round.
func TestADocumentThatWillNotReadIsNotTriedEveryRound(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	for _, name := range []string{"a.docx", "b.docx", "c.docx"} {
		write(t, filepath.Join(dir, name), "not a zip at all")
	}

	budget := Budget{Documents: 2, Passages: 10}

	bite, err := Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, budget)
	if err != nil || bite.LeftToRead != 1 || !bite.Did() {
		t.Fatalf("first bite %+v %v", bite, err)
	}

	bite, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, budget)
	if bite.LeftToRead != 0 || !bite.Did() {
		t.Fatalf("second bite %+v", bite)
	}

	if bite, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, budget); bite.Did() {
		t.Fatalf("unreadable documents were tried again: %+v", bite)
	}

	if docs, _ := db.IndexedDocuments(Model); len(docs) != 3 {
		t.Errorf("%d of 3 unreadable documents kept as read", len(docs))
	}
}

// A listing that missed a document still on disk (a folder that failed to
// read part way) forgets nothing that is still there.
func TestAPartialListingForgetsNothingStillThere(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	write(t, filepath.Join(dir, "naem.txt"), lease)
	write(t, filepath.Join(dir, "peralnya.md"), washer)

	_, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, EachBite)

	partial := rootOf(t, dir)
	partial.Documents = partial.Documents[:1]

	if bite, _ := Take(context.Background(), db, []Root{partial}, nil, Model, EachBite); bite.Forgotten != 0 {
		t.Fatalf("a document still on disk was forgotten: %+v", bite)
	}
}

// One passage the model server always refuses does not stop the others
// being embedded.
func TestOnePassageTheModelRefusesDoesNotStopTheRest(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	write(t, filepath.Join(dir, "a.txt"), "Отказан текст.\n")
	write(t, filepath.Join(dir, "b.txt"), washer)

	e := &topics{refuse: "Отказан"}

	bite, err := Take(context.Background(), db, []Root{rootOf(t, dir)}, e, Model, EachBite)
	if err != nil || bite.Embedded != count(washer) {
		t.Fatalf("%+v %v", bite, err)
	}

	if bite.LeftToEmbed != 1 {
		t.Errorf("the refused passage is not counted as left: %+v", bite)
	}
}

// A refusal is the model server saying no to this input (it answered).
type refusal struct{ error }

func (refusal) Refused() bool { return true }

// Passages the model refuses are set aside until their document changes, so
// several at the front of the queue do not stop every later bite there.
func TestRefusedPassagesAreSetAsideNotRetriedForEver(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	for _, name := range []string{"a1.txt", "a2.txt", "a3.txt", "a4.txt"} {
		write(t, filepath.Join(dir, name), "Отказан текст "+name+".\n")
	}

	write(t, filepath.Join(dir, "b.txt"), washer)

	e := &topics{refuse: "Отказан", refusal: true}

	bite, err := Take(context.Background(), db, []Root{rootOf(t, dir)}, e, Model, EachBite)
	if err != nil || bite.Embedded != count(washer) || bite.LeftToEmbed != 0 {
		t.Fatalf("%+v %v", bite, err)
	}

	calls := e.calls.Load()

	if bite, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, e, Model, EachBite); e.calls.Load() != calls || bite.Did() {
		t.Errorf("refused passages were asked for again: %+v", bite)
	}

	// Changed, the document is read and asked for again.
	write(t, filepath.Join(dir, "a1.txt"), "Нов текст.\n")

	later := time.Now().Add(time.Minute)
	_ = os.Chtimes(filepath.Join(dir, "a1.txt"), later, later)

	if bite, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, e, Model, EachBite); bite.Embedded != 1 {
		t.Errorf("a changed document was not embedded again: %+v", bite)
	}
}

// A read that ran out of time (a long PDF on a busy machine) is tried again,
// not kept as empty.
func TestAReadThatRanOutOfTimeIsTriedAgain(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	write(t, filepath.Join(dir, "dulag.txt"), lease)

	was := readText
	readText = func(context.Context, string) (string, error) {
		return "", fmt.Errorf("could not read dulag.txt: %w", context.DeadlineExceeded)
	}

	defer func() { readText = was }()

	_, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, EachBite)

	if docs, _ := db.IndexedDocuments(Model); len(docs) != 0 {
		t.Fatalf("a read that ran out of time was kept as read: %+v", docs)
	}

	readText = was

	if bite, _ := Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, EachBite); bite.Read != 1 {
		t.Errorf("not read again: %+v", bite)
	}
}

// Counting how often the whole index is loaded.
type countingStore struct {
	Store
	loads atomic.Int64
}

func (c *countingStore) IndexedPassages(model string) ([]store.IndexedPassage, error) {
	c.loads.Add(1)

	return c.Store.IndexedPassages(model)
}

// New vectors alone do not load the whole index again on every search: they
// are taken in at most every RefreshVectorsAfter; new or changed documents
// at once.
func TestNewVectorsDoNotReloadTheIndexOnEverySearch(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	write(t, filepath.Join(dir, "naem.txt"), lease)

	_, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, EachBite)

	counting := &countingStore{Store: db}
	x := &Index{DB: counting, Model: Model}
	e := &topics{}

	_, _, _ = x.Search(context.Background(), "депозит", e, 3)

	_, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, e, Model, Budget{Passages: 1})
	_, _, _ = x.Search(context.Background(), "депозит", e, 3)

	if counting.loads.Load() != 1 {
		t.Errorf("one new vector loaded the whole index again: %d loads", counting.loads.Load())
	}

	write(t, filepath.Join(dir, "peralnya.md"), washer)
	_, _ = Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, EachBite)
	_, way, _ := x.Search(context.Background(), "депозит", e, 3)

	if counting.loads.Load() != 2 || way.Documents != 2 {
		t.Errorf("a new document was not taken in at once: %d loads, %+v", counting.loads.Load(), way)
	}
}

// A document that runs out of time every round is tried MostTimeouts times,
// then kept as read and empty until it changes.
func TestADocumentThatAlwaysRunsOutOfTimeIsSetAside(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	write(t, filepath.Join(dir, "ogromen.txt"), lease)

	was := readText
	readText = func(context.Context, string) (string, error) {
		return "", fmt.Errorf("could not read ogromen.txt: %w", context.DeadlineExceeded)
	}

	defer func() { readText = was }()

	budget := EachBite
	budget.Tries = &Tries{}

	for round := 1; round < MostTimeouts; round++ {
		// Still waiting, and said so (review 022334da, finding 17).
		if bite, _ := Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, budget); bite.RanOut != 1 {
			t.Errorf("round %d: %+v", round, bite)
		}

		if docs, _ := db.IndexedDocuments(Model); len(docs) != 0 {
			t.Fatalf("set aside after %d rounds", round)
		}
	}

	bite, _ := Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, budget)

	if docs, _ := db.IndexedDocuments(Model); len(docs) != 1 || bite.Unreadable != 1 {
		t.Errorf("not set aside after %d rounds: %+v", MostTimeouts, bite)
	}
}
