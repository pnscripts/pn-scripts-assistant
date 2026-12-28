/*
 * Package docindex keeps the passages of every document the assistant learns
 * from, so a question finds the clause on page forty of any of them, with its
 * place.
 *
 * Built a bite at a time, and only while nobody is waiting: reading a PDF is a
 * program run on the processor and embedding a passage is some two thirds of
 * a second of it (bge-m3 on four cores), so a bite gives way before each
 * document and each passage, and a question that arrives in the middle of an
 * embedding stops it and has it done again afterwards (learning.Yielding).
 * Incremental: a document is read again only when its size or modification
 * time changed, and taken out when it is gone from a place that can be
 * reached; a drive that is unplugged keeps its passages until it is back.
 *
 * Searched by meaning and by words, in turn. Measured on the second Bulgarian
 * set (passages/testdata/bg2: 12 documents, 147 passages, 106 questions, 65
 * of them reworded), meaning alone (bge-m3) put the answer first for 64 and
 * in the first three for 84; words alone 34 and 40; reciprocal rank fusion of
 * the two only 36 and 46, because a passage that shares a stray word with a
 * reworded question is in both rankings and so always outranks the right one
 * that only meaning found. Taking from each ranking in turn, meaning first,
 * kept meaning's 64 first and put 85 in the first three, every question asked
 * with the document's words among them. Without a model for meaning the
 * index is searched by words alone, and says so.
 */
package docindex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/passages"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/modeldefaults"
)

// Model is the embedder chosen for passages (milestone 2 of 1.6: best on the
// Bulgarian checks, MIT licence, 1024 numbers a vector, no prefixes needed).
const Model = modeldefaults.DocumentEmbedder

// Embedder turns text into a vector.
type Embedder interface {
	Embed(ctx context.Context, text string) ([]float32, error)
}

// Root is a folder documents are learned from, whether it can be reached
// now, and the documents in it as the learning lists them.
type Root struct {
	Path      string
	Reachable bool
	Documents []learning.Document

	// Hidden is a path that must not be in the index (a protected file);
	// nil is none. One already in it is taken out.
	Hidden func(path string) bool

	// Later is a document that waits until every other one is read (the
	// program's own guides); nil is none.
	Later func(path string) bool
}

// readText reads a whole document; a test puts a reader that fails in its
// place.
var readText = learning.WholeTextOf

// ErrNoModel is what an Embedder answers when the model for meaning is not
// installed: the bite stops embedding, quietly, and words alone search.
var ErrNoModel = errors.New("the model for meaning is not installed")

// Refusal is an error by which the model server refused one input (it
// answered, and said no), as against one that did not answer.
type Refusal interface {
	Refused() bool
}

// MostFailuresInARow is how many passages in a row may fail to embed before
// a bite stops: one passage the model refuses is skipped, a model server
// that has stopped answering is not asked again and again.
const MostFailuresInARow = 3

// Budget is how much one bite may do: documents read, passages embedded.
type Budget struct {
	Documents int
	Passages  int

	// First leaves the documents that wait (Root.Later) for another bite:
	// neither read nor embedded in this one.
	First bool

	// Stop is asked before every document and passage: true ends the bite
	// there (its person paused the reading); nil never does.
	Stop func() bool

	// Working is called once, when the bite first reads or embeds, so it
	// can say on the screen that it is working; nil is fine.
	Working func()

	// Tries remembers, from round to round, documents whose reading ran out
	// of time; nil forgets them (each is then tried again for ever).
	Tries *Tries
}

// MostTimeouts is how many rounds a document may run out of time before it
// is kept as read and empty until it changes.
const MostTimeouts = 3

// Tries counts, per document as it is on the disk, the reads that ran out
// of time.
type Tries struct {
	mu    sync.Mutex
	times map[string]int
}

// ranOut counts one more read of path (as it is now) that ran out of time,
// and reports whether that is the last one allowed.
func (t *Tries) ranOut(path string, size int64, modified time.Time) bool {
	if t == nil {
		return false
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.times == nil {
		t.times = map[string]int{}
	}

	key := fmt.Sprintf("%s\x00%d\x00%d", path, size, modified.UnixNano())
	t.times[key]++

	if t.times[key] >= MostTimeouts {
		delete(t.times, key)

		return true
	}

	return false
}

// Forget lets every document that ran out of time have all its tries
// again ("Read again" on the Documents screen).
func (t *Tries) Forget() {
	if t == nil {
		return
	}

	t.mu.Lock()
	t.times = nil
	t.mu.Unlock()
}

// EachBite is a bite: about twenty seconds of embedding here, and a few
// documents read, between the learning's own pauses.
var EachBite = Budget{Documents: 10, Passages: 24}

// Bite is what one bite did and what is left.
type Bite struct {
	Read, Forgotten, Embedded int
	LeftToRead, LeftToEmbed   int
	RanOut                    int // took too long, and is tried again next round

	// Waiting is the documents still to be read that are not among those
	// that wait for the others (Root.Later), in the order they will be.
	Waiting []string

	// Unreadable is documents that would not read: kept as read and empty
	// until they change, so they are not opened on every round.
	Unreadable int
}

// Did reports whether the bite did any work.
func (b Bite) Did() bool { return b.Read+b.Forgotten+b.Embedded+b.Unreadable > 0 }

// Store is the part of the database the index needs.
type Store interface {
	IndexedDocuments(model string) ([]store.IndexedDocument, error)
	IndexDocumentWhy(id int64, path string, size int64, modified time.Time, ps []store.DocPassage, reason string) (int64, error)
	ForgetIndexedDocument(ids ...int64) error
	PassagesToEmbed(model string, most int, later ...int64) ([]store.DocPassage, error)
	CountPassagesToEmbed(model string) (int, error)
	SetPassageVector(id int64, model string, vector []float32) error
	SetPassageRefused(id int64, model string) error
	PassagesOfToEmbed(doc int64, model string, most int) ([]store.DocPassage, error)
	IndexedPassages(model string) ([]store.IndexedPassage, error)
	PassageIndexGeneration() (store.IndexGeneration, error)
}

/*
 * Take does one bite of keeping the index: forgets what is gone, reads what
 * is new or changed (at most budget.Documents), then embeds passages with no
 * vector of model (at most budget.Passages) when there is an embedder. ctx
 * should carry learning.InBackground: then every step gives way to a
 * question first.
 *
 * What a person or their office put there comes before what the program
 * brought (Root.Later), the newest first, in both: on a first day the guides
 * are a hundred files, and the one document somebody asks about came last.
 */
func Take(ctx context.Context, db Store, roots []Root, embedder Embedder, model string, budget Budget) (Bite, error) {
	var bite Bite

	said := false
	working := func() {
		if !said && budget.Working != nil {
			budget.Working()
		}

		said = true
	}

	wanted, later := documentsOf(roots)

	have, forgotten, err := inStep(ctx, db, model, wanted, roots)
	bite.Forgotten = forgotten

	if err != nil {
		return bite, err
	}

	changed := toRead(wanted, later, have)

	tried := 0
	held := func() bool { return budget.Stop != nil && budget.Stop() }

	for i, path := range changed {
		// Every attempt counts, a document that would not read as well.
		if tried >= budget.Documents || held() || budget.First && later[path] {
			bite.LeftToRead = len(changed) - i

			for _, p := range changed[i:] {
				if !later[p] {
					bite.Waiting = append(bite.Waiting, p)
				}
			}

			break
		}

		if err := ctx.Err(); err != nil {
			return bite, err
		}

		if learning.IsBackground(ctx) {
			learning.GiveWay(ctx)
		}

		did, err := takeOne(ctx, db, model, path, budget.Tries, working)
		if err != nil {
			return bite, err
		}

		switch did {
		case tookNothing:
			continue
		case tookTime:
			bite.RanOut++

			if !later[path] {
				bite.Waiting = append(bite.Waiting, path)
			}
		case tookRead:
			bite.Read++
		case tookUnreadable:
			bite.Unreadable++
		}

		tried++
	}

	if embedder != nil && budget.Passages > 0 {
		todo, err := toEmbed(db, model, later, budget)
		if err != nil {
			return bite, err
		}

		if len(todo) > 0 {
			working()
		}

		failed := 0

		var stopped error

		for _, p := range todo {
			if held() {
				break
			}

			vector, err := learning.Yielding(ctx, func(ctx context.Context) ([]float32, error) {
				return embedder.Embed(ctx, p.Text)
			})
			if err != nil {
				if errors.Is(err, learning.ErrGaveWay) || errors.Is(err, ErrNoModel) || ctx.Err() != nil {
					break
				}

				// The server said no to this passage: set aside until its
				// document changes, never asked for again before that.
				var said Refusal
				if errors.As(err, &said) && said.Refused() {
					if err := db.SetPassageRefused(p.ID, model); err != nil {
						return bite, err
					}

					failed = 0

					continue
				}

				// One passage refused is skipped (it is asked for again
				// next bite); several in a row is a server not answering.
				if failed++; failed >= MostFailuresInARow {
					stopped = err

					break
				}

				continue
			}

			failed = 0

			if err := db.SetPassageVector(p.ID, model, vector); err != nil {
				return bite, err
			}

			bite.Embedded++
		}

		left, err := db.CountPassagesToEmbed(model)
		if err != nil {
			return bite, err
		}

		bite.LeftToEmbed = left

		if stopped != nil {
			return bite, stopped
		}
	}

	return bite, nil
}

// inStep takes out of the index what is gone or may not be in it, and
// gives what it holds, by path.
func inStep(ctx context.Context, db Store, model string, wanted map[string]learning.Document, roots []Root) (map[string]store.IndexedDocument, int, error) {
	if err := writing.take(ctx); err != nil {
		return nil, 0, err
	}
	defer writing.leave()

	known, err := db.IndexedDocuments(model)
	if err != nil {
		return nil, 0, err
	}

	have := map[string]store.IndexedDocument{}
	forgotten := 0

	for _, k := range known {
		path := filepath.Clean(k.Path)

		if _, still := wanted[path]; !still && gone(path, roots) || hidden(path, roots) {
			if err := db.ForgetIndexedDocument(k.ID); err != nil {
				return nil, forgotten, err
			}

			forgotten++

			continue
		}

		have[path] = k
	}

	return have, forgotten, nil
}

// What became of a document a bite took up.
type took int

const (
	tookNothing    took = iota // gone, or read by somebody else meanwhile
	tookTime                   // out of time, or changed under the reading: tried again
	tookRead                   // read
	tookUnreadable             // kept as read and empty
)

/*
 * takeOne reads one document into the index, as the only writer of it for
 * as long as that takes (writing) and no longer: a document that arrives
 * waits for the one being read, never for a whole bite and its embedding.
 * Its row is looked up under the lock, because another writer may have made
 * it since the bite listed what there is.
 */
func takeOne(ctx context.Context, db Store, model, path string, tries *Tries, working func()) (took, error) {
	if err := writing.take(ctx); err != nil {
		return tookNothing, err
	}
	defer writing.leave()

	info, err := os.Stat(path)
	if err != nil {
		return tookNothing, nil
	}

	was, err := rowOf(db, model, path)
	if err != nil {
		return tookNothing, err
	}

	if was.ID != 0 && was.Size == info.Size() && was.Modified.Equal(info.ModTime()) {
		return tookNothing, nil
	}

	working()

	began := time.Now()

	text, part, err := readOrPart(ctx, path)
	if err == nil {
		return tookRead, keep(db, was.ID, path, info, text, part)
	}

	if ctx.Err() != nil {
		return tookNothing, ctx.Err()
	}

	// Out of time (a long PDF on a busy machine) is not a broken file: it
	// is tried again next round, up to MostTimeouts rounds.
	if errors.Is(err, context.DeadlineExceeded) || time.Since(began) >= learning.ReadingTimeout {
		if !tries.ranOut(path, info.Size(), info.ModTime()) {
			return tookTime, nil
		}
	}

	/*
	 * Still there and still as it was: a broken or locked file, kept as
	 * read with nothing in it until it changes, so it is not opened on
	 * every round. Gone or changed while it was read (a drive unplugged):
	 * tried again next time.
	 */
	if again, err := os.Stat(path); err != nil || again.Size() != info.Size() || !again.ModTime().Equal(info.ModTime()) {
		return tookTime, nil
	}

	_, keepErr := db.IndexDocumentWhy(was.ID, path, info.Size(), info.ModTime(), nil, whyNot(path, err))

	return tookUnreadable, keepErr
}

// rowOf is the document of the index at path, or one with no ID. Paths are
// sealed, so it is found in the list and not by the database.
func rowOf(db Store, model, path string) (store.IndexedDocument, error) {
	known, err := db.IndexedDocuments(model)
	if err != nil {
		return store.IndexedDocument{}, err
	}

	for _, k := range known {
		if filepath.Clean(k.Path) == path {
			return k, nil
		}
	}

	return store.IndexedDocument{}, nil
}

/*
 * toEmbed is the passages a bite embeds: those of the documents that do not
 * wait for the others first, the newest document first, then the rest in
 * the order they were stored (none of them for a bite of the first only).
 */
func toEmbed(db Store, model string, later map[string]bool, budget Budget) ([]store.DocPassage, error) {
	known, err := db.IndexedDocuments(model)
	if err != nil {
		return nil, err
	}

	var todo []store.DocPassage

	have := map[int64]bool{}

	for i := len(known) - 1; i >= 0 && len(todo) < budget.Passages; i-- {
		k := known[i]
		if later[filepath.Clean(k.Path)] || k.Embedded >= k.Passages {
			continue
		}

		some, err := db.PassagesOfToEmbed(k.ID, model, budget.Passages-len(todo))
		if err != nil {
			return nil, err
		}

		for _, p := range some {
			have[p.ID] = true
		}

		todo = append(todo, some...)
	}

	if budget.First || len(todo) >= budget.Passages {
		return todo, nil
	}

	var last []int64

	for _, k := range known {
		if later[filepath.Clean(k.Path)] {
			last = append(last, k.ID)
		}
	}

	rest, err := db.PassagesToEmbed(model, budget.Passages+len(todo), last...)
	if err != nil {
		return nil, err
	}

	for _, p := range rest {
		if len(todo) == budget.Passages {
			break
		}

		if !have[p.ID] {
			todo = append(todo, p)
		}
	}

	return todo, nil
}

// documentsOf is every document the index should hold, by its path, and
// which of them wait for the others (Root.Later).
func documentsOf(roots []Root) (wanted map[string]learning.Document, later map[string]bool) {
	wanted, later = map[string]learning.Document{}, map[string]bool{}

	for _, r := range roots {
		if !r.Reachable {
			continue
		}

		for _, d := range r.Documents {
			if learning.CanRead(d.Path) && (r.Hidden == nil || !r.Hidden(d.Path)) {
				path := filepath.Clean(d.Path)
				wanted[path], later[path] = d, r.Later != nil && r.Later(d.Path)
			}
		}
	}

	return wanted, later
}

// toRead is what is new or changed, the newest first and what waits for the
// others last: the same order every time, so a long list is worked through
// rather than started again at random.
func toRead(wanted map[string]learning.Document, later map[string]bool, have map[string]store.IndexedDocument) []string {
	var changed []string

	for path, d := range wanted {
		k, ok := have[path]
		if !ok || changedSince(k, d) {
			changed = append(changed, path)
		}
	}

	sort.Slice(changed, func(i, j int) bool {
		a, c := changed[i], changed[j]

		if later[a] != later[c] {
			return later[c]
		}

		if at, ct := wanted[a].Modified, wanted[c].Modified; !later[a] && !at.Equal(ct) {
			return at.After(ct)
		}

		return a < c
	})

	return changed
}

// Waiting is the documents a bite would read that do not wait for the others
// (Root.Later), without reading any.
func Waiting(db Store, roots []Root, model string) ([]string, error) {
	known, err := db.IndexedDocuments(model)
	if err != nil {
		return nil, err
	}

	have := map[string]store.IndexedDocument{}

	for _, k := range known {
		have[filepath.Clean(k.Path)] = k
	}

	wanted, later := documentsOf(roots)

	return slices.DeleteFunc(toRead(wanted, later, have), func(path string) bool { return later[path] }), nil
}

// readOrPart reads a document, and says why only a part of it was read.
func readOrPart(ctx context.Context, path string) (text, part string, err error) {
	text, err = readText(ctx, path)

	var some learning.PartError

	if !errors.As(err, &some) {
		return text, "", err
	}

	// Damaged from the first word on: it did not open.
	if some.Damaged && strings.TrimSpace(text) == "" {
		return "", "", err
	}

	if some.Damaged {
		return text, store.ReasonDamaged, nil
	}

	return text, store.ReasonLong, nil
}

// keep stores what a document said; nothing readable in it is kept as
// read, with that reason, and a part of it with why it is a part.
func keep(db Store, id int64, path string, info os.FileInfo, text, part string) error {
	ps := stored(passages.Split(text))

	reason := part
	if len(ps) == 0 {
		reason = store.ReasonNoText
	}

	_, err := db.IndexDocumentWhy(id, path, info.Size(), info.ModTime(), ps, reason)

	return err
}

// whyNot is the reason a document that would not read is kept empty. One that
// ran out of time is not opened once more to look for a password.
func whyNot(path string, err error) string {
	if !errors.Is(err, context.DeadlineExceeded) && learning.Locked(path) {
		return store.ReasonLocked
	}

	return store.ReasonUnreadable
}

/*
 * writing keeps the three writers of the index apart: a round (Take), a
 * document added from the screen (ReadOne) and a recognised scan
 * (KeepRecognised). Each looks a document up and then writes it; two at
 * once on the same new file made two rows for it, and a round reading a
 * scan while its text was recognised wrote "no text" over it (review,
 * 06.12.2026). Held for one document at a time, and given up on when the
 * caller's time is over: a question that waits for its document does not
 * wait for somebody else's long PDF.
 */
var writing = turnstile(make(chan struct{}, 1))

type turnstile chan struct{}

func (t turnstile) take(ctx context.Context) error {
	select {
	case t <- struct{}{}:
		return nil
	default:
	}

	select {
	case t <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t turnstile) leave() { <-t }

// ErrNotAPlace refuses a document under no place it learns from: the next
// round would forget it again.
var ErrNotAPlace = errors.New("that document is not in a folder it reads")

// placed finds the document's row in the index (0 for none), refusing one
// under no reachable place or kept out by a place's rule.
func placed(db Store, roots []Root, path string) (int64, error) {
	path = filepath.Clean(path)
	inside := false

	for _, r := range roots {
		if r.Reachable && under(path, r.Path) {
			inside = true
		}
	}

	if !inside || hidden(path, roots) || !learning.CanRead(path) {
		return 0, ErrNotAPlace
	}

	was, err := rowOf(db, Model, path)

	return was.ID, err
}

/*
 * ReadOne reads one document into the index now, for one added from the
 * Documents screen: it would otherwise wait for the next round. Its passages
 * are embedded by the rounds after, like any. A document that will not read
 * is kept with its reason; one under no place is refused.
 */
func ReadOne(ctx context.Context, db Store, roots []Root, path string) error {
	if err := writing.take(ctx); err != nil {
		return err
	}
	defer writing.leave()

	id, err := placed(db, roots, path)
	if err != nil {
		return err
	}

	path = filepath.Clean(path)

	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	text, part, err := readOrPart(ctx, path)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		_, err = db.IndexDocumentWhy(id, path, info.Size(), info.ModTime(), nil, whyNot(path, err))

		return err
	}

	return keep(db, id, path, info, text, part)
}

/*
 * KeepRecognised keeps the text recognised in a scan, a page each, as the
 * document's passages (store.ReasonRecognised). The document is as it was on
 * the disk, so the rounds after leave it be until it changes.
 */
func KeepRecognised(db Store, roots []Root, path string, pages []string) error {
	if err := writing.take(context.Background()); err != nil {
		return err
	}
	defer writing.leave()

	id, err := placed(db, roots, path)
	if err != nil {
		return err
	}

	path = filepath.Clean(path)

	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	// Each page ends with a form feed, as pdftotext gives them, so the
	// passages carry their page.
	var text strings.Builder

	for _, page := range pages {
		text.WriteString(strings.ReplaceAll(page, "\f", ""))
		text.WriteString("\f")
	}

	ps := stored(passages.Split(text.String()))
	if len(ps) == 0 {
		return errors.New("no text was recognised")
	}

	_, err = db.IndexDocumentWhy(id, path, info.Size(), info.ModTime(), ps, store.ReasonRecognised)

	return err
}

/*
 * gone reports whether a document that was not listed no longer belongs in
 * the index: it is under no place at all, or the file is not on the disk and
 * its place is. A document under a place that cannot be reached is kept, and
 * so is one still on the disk (a listing that failed part way), or one whose
 * place has vanished with it (a drive unplugged after it was listed).
 */
func gone(path string, roots []Root) bool {
	for _, r := range roots {
		if !under(path, r.Path) {
			continue
		}

		if !r.Reachable {
			return false
		}

		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return false
		}

		if info, err := os.Stat(r.Path); err != nil || !info.IsDir() {
			return false
		}
	}

	return true
}

// hidden reports whether a place's own rule keeps a document out.
func hidden(path string, roots []Root) bool {
	for _, r := range roots {
		if under(path, r.Path) && r.Hidden != nil && r.Hidden(path) {
			return true
		}
	}

	return false
}

func under(path, root string) bool {
	root = filepath.Clean(root)

	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

// changedSince reports whether a document is not as it was when indexed.
func changedSince(k store.IndexedDocument, d learning.Document) bool {
	info, err := os.Stat(d.Path)
	if err != nil {
		return false
	}

	return info.Size() != k.Size || !info.ModTime().Equal(k.Modified)
}

func stored(ps []passages.Passage) []store.DocPassage {
	out := make([]store.DocPassage, len(ps))

	for i, p := range ps {
		out[i] = store.DocPassage{N: p.N, Page: p.Page, FirstLine: p.FirstLine, LastLine: p.LastLine, Text: p.Text}
	}

	return out
}
