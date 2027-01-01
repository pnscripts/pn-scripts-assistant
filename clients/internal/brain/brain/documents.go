package brain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/quiethours"
	"pn-scripts-assistant/internal/brain/seed"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"

	"pn-scripts-assistant/internal/brain/inroot"
)

/*
 * The Documents screen (interface 2.0, step 2): the documents it learns
 * from, each with a state a person understands; a pause that holds all the
 * reading; reading again what would not read; documents added from the
 * screen into the knowledge folder; and the text of a scan recognised when
 * its person asks. Everything here reads the passage index (docindex) and
 * the places; nothing new runs on its own.
 */

// The states of a document, as the screen says them.
const (
	DocReady       = "ready"       // read; its words, and its meaning when embedded, can be searched
	DocReading     = "reading"     // being read now, or its meaning still being taken in
	DocRecognising = "recognising" // the text of a scan being recognised on request
	DocScan        = "scan"        // a PDF with pictures of pages and no text
	DocEmpty       = "empty"       // opened, and nothing readable in it
	DocLocked      = "locked"      // protected with a password
	DocUnreadable  = "unreadable"  // would not open
)

// DocumentRow is one document on the screen.
type DocumentRow struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Folder string `json:"folder"`
	State  string `json:"state"`

	// Percent is how much of its meaning is taken in, while reading.
	Percent  int `json:"percent"`
	Pages    int `json:"pages"`
	Passages int `json:"passages"`

	// Recognised is a scan whose text was recognised on request.
	Recognised bool `json:"recognised,omitempty"`

	// Part is why only a part of it was read: "long" or "damaged".
	Part string `json:"part,omitempty"`

	// Now: being read or recognised at this moment, at its person's
	// request, also while the reading in the background is paused.
	Now bool `json:"now,omitempty"`

	// Said is how recognising it last ended when it did not: "noReader"
	// (nothing here reads pictures) or "failed".
	Said string `json:"said,omitempty"`
}

// DocumentsView is the screen's list and what is said above it.
type DocumentsView struct {
	Documents []DocumentRow `json:"documents"`
	Total     int           `json:"total"`
	Reading   int           `json:"reading"`

	// Waiting is how many of its person's documents are not read yet.
	Waiting int  `json:"waiting"`
	Paused  bool `json:"paused"`

	// Quiet: reading waits for the quiet hours set in Settings.
	Quiet bool `json:"quiet"`

	// Meaning: "yes" the model for meaning is here, "no" words alone
	// search, "" not asked yet.
	Meaning string `json:"meaning"`
}

// MostAddedBytes is the largest document taken from the screen: the largest
// one the learning opens at all.
const MostAddedBytes = learning.BiggestWorthOpening

// readingWake is woken to look at the places now rather than at the end of
// the wait: a pause lifted, "Read again", a document added.
func (b *Brain) readingWake() chan struct{} {
	b.passageIdx.wakeOnce.Do(func() { b.passageIdx.wake = make(chan struct{}, 1) })

	return b.passageIdx.wake
}

func (b *Brain) wakeReading() {
	select {
	case b.readingWake() <- struct{}{}:
	default:
	}
}

/*
 * readingRound is one round of reading the places, in the order somebody
 * misses it, and nothing at all while its person has paused the reading:
 *
 *  1. the words of every document its person or their office put there, the
 *     newest first. No model is asked, so it is quick, and from then on a
 *     question finds them;
 *  2. a bite of their meaning (bge-m3);
 *  3. a bite of the learning, theirs before the program's own guides;
 *  4. when the learning had nothing to do, the guides into the index.
 *
 * One after the other, never two at once. Until 2.0.5 the index came only
 * after all the learning, the guides' included: hours on a processor.
 */
func (b *Brain) readingRound(ctx context.Context) bool {
	b.readingMu.Lock()
	defer b.readingMu.Unlock()

	// What a bite of learning, a yes or a document that was opening made
	// after the office's document was gone: before the round and after it.
	b.forgetOfficeStrays()
	defer b.forgetOfficeStrays()

	if b.Settings().PauseReading {
		return false
	}

	// The places are walked through once for the first two.
	roots, may := b.toIndex()

	did := may && b.readTheirs(ctx, roots)

	if may {
		bite, _ := b.indexBite(ctx, roots, docindex.Budget{Passages: docindex.EachBite.Passages, First: true}, true)
		did = did || bite.Did()
	}

	// Paused, or out of the quiet hours, since the round began.
	if b.readingHeld() {
		return did
	}

	b.giveBackOffice(ctx)
	b.lookWhoElseSays(ctx)

	if b.lookAtOnePlace(ctx) {
		return true
	}

	return !b.readingHeld() && b.indexPassages(ctx) || did
}

// readingHeld is whether nothing is to be read now: paused by its person,
// or waiting for the quiet hours.
func (b *Brain) readingHeld() bool {
	cfg := b.Settings()
	waits, _ := quiethours.Waits(cfg.QuietHours, time.Now())

	return cfg.PauseReading || waits
}

/*
 * pausable is the learner for the reading in the background: it takes one
 * document at a time and stops before the next when the reading is held.
 */
type pausable struct {
	learner places.Reads
	held    func() bool
}

func (p pausable) Ingest(ctx context.Context, all learning.Observations, progress func(learning.IngestReport)) (learning.IngestReport, error) {
	var sum learning.IngestReport

	for start := 0; start < len(all) && !p.held(); {
		end := start + 1
		for end < len(all) && all[end].Source == all[start].Source {
			end++
		}

		rep, err := p.learner.Ingest(ctx, all[start:end], progress)
		sum.Seen += rep.Seen
		sum.Recorded += rep.Recorded
		sum.Rejected += rep.Rejected
		sum.Promoted += rep.Promoted
		sum.Duplicates += rep.Duplicates
		sum.Waiting += rep.Waiting
		sum.Failed += rep.Failed

		if err != nil {
			return sum, err
		}

		start = end
	}

	return sum, nil
}

// WordsFor bounds how long one round reads the words of documents before
// the learning gets its turn: a drive of thousands is read over many.
const WordsFor = time.Minute

// DeliveredFor bounds reading what has just arrived beside the round under
// way; the round after goes on with the rest.
const DeliveredFor = 30 * time.Second

/*
 * readTheirs reads the words of the documents of the person and the office
 * into the index, until none waits or the time for it is over. The first bite (ten
 * documents, the newest) does not give way to an answer being made: it asks
 * no model, and it may hold what the next question is about. The bites
 * after it do.
 */
func (b *Brain) readTheirs(ctx context.Context, roots []docindex.Root) bool {
	did := false

	for began := time.Now(); ctx.Err() == nil && time.Since(began) < WordsFor; {
		bite, ok := b.indexBite(ctx, roots, docindex.Budget{Documents: docindex.EachBite.Documents, First: true}, did)
		did = did || bite.Did()

		if !ok || !bite.Did() || len(bite.Waiting) == 0 {
			break
		}
	}

	return did
}

/*
 * readDelivered reads what has just arrived without waiting for the round
 * under way: a bite of learning is minutes on a processor, and longer while
 * questions are asked. Under the same conditions as a round, and waited for
 * by nobody: it goes on by itself, one at a time, and what arrives meanwhile
 * is read after it.
 */
func (b *Brain) readDelivered() {
	if b.passageIdx.arrived.Add(1) > 1 {
		return
	}

	go func() {
		for more := int64(1); more > 0; {
			seen := b.passageIdx.arrived.Load()

			if roots, may := b.toIndex(); may && !b.readingHeld() {
				ctx, cancel := context.WithTimeout(context.Background(), DeliveredFor)
				b.readTheirs(ctx, roots)
				b.giveBackOffice(ctx)
				cancel()
			}

			more = b.passageIdx.arrived.Add(-seen)
		}
	}()
}

// PauseDocuments holds the reading of documents, or lifts the hold. Kept in
// the settings, so a pause stays over a restart.
func (b *Brain) PauseDocuments(paused bool) error {
	if _, err := b.ChangeConfig(func(cfg *config.Config) { cfg.PauseReading = paused }); err != nil {
		return err
	}

	if !paused {
		b.wakeReading()
	}

	return nil
}

/*
 * ReadDocumentsAgain takes the documents that would not open out of the
 * index, so the next round tries them again (a file that was open in
 * another program, a drive that was busy), lifts a pause and wakes the
 * reading. Scans and locked files are left: reading them again changes
 * nothing until they change. Reports how many were taken back.
 */
func (b *Brain) ReadDocumentsAgain() (int, error) {
	if b.DB == nil {
		return 0, errors.New("there is no memory to read into")
	}

	docs, err := b.DB.IndexedDocuments(docindex.Model)
	if err != nil {
		return 0, err
	}

	n := 0

	for _, d := range docs {
		if d.Reason != store.ReasonUnreadable {
			continue
		}

		if err := b.DB.ForgetIndexedDocument(d.ID); err != nil {
			return n, err
		}

		n++
	}

	// Every try again for what ran out of time.
	b.passageIdx.tries.Forget()
	b.office.opened.forget()

	if b.Settings().PauseReading {
		if _, err := b.ChangeConfig(func(cfg *config.Config) { cfg.PauseReading = false }); err != nil {
			return n, err
		}
	}

	b.wakeReading()

	return n, nil
}

// documentRoots is the places as the passage index sees them, with the
// documents in each.
func (b *Brain) documentRoots() ([]docindex.Root, error) { return b.rootsOf(true) }

// placeRoots is the places alone: enough to read or keep one document of
// them, with no walk through every drive.
func (b *Brain) placeRoots() ([]docindex.Root, error) { return b.rootsOf(false) }

func (b *Brain) rootsOf(listed bool) ([]docindex.Root, error) {
	list, err := places.Status(b.Root)
	if err != nil {
		return nil, err
	}

	var roots []docindex.Root

	guides := b.isShippedGuide()

	for _, p := range list {
		root := docindex.Root{Path: p.Path, Reachable: p.Reachable, Hidden: b.hiddenPassage, Later: guides}

		if p.Reachable && listed {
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

	return roots, nil
}

/*
 * AddDocument keeps a document dropped on the screen in the knowledge
 * folder, which is always read, under its own name (a second one of the
 * same name is "name (2)"). Only the name is taken from what was given, never
 * a folder; only documents it can read are taken, at most MostAddedBytes.
 * Returns where it was kept; ReadAdded reads it.
 */
func (b *Brain) AddDocument(name string, r io.Reader) (string, error) {
	name = filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))

	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, ".") || name == "/" {
		return "", errors.New("that has no name to keep it under")
	}

	// Kept the same on every system: a colon writes into a stream of
	// another file on Windows, and a device's name is a device there.
	if strings.ContainsAny(name, ":\x00") || !filepath.IsLocal(name) || windowsDevice(name) {
		return "", fmt.Errorf("%q cannot be kept under that name", name)
	}

	if !learning.CanRead(name) {
		return "", fmt.Errorf("%s is not a document it can read", name)
	}

	folder := places.Knowledge(b.Root)
	if err := inroot.MkdirAll(b.Root, folder, 0o700); err != nil {
		return "", err
	}

	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)

	var (
		f    *os.File
		path string
		err  error
	)

	for i := 1; i <= 100; i++ {
		path = filepath.Join(folder, name)
		if i > 1 {
			path = filepath.Join(folder, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		}

		f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil || !errors.Is(err, os.ErrExist) {
			break
		}
	}

	if err != nil {
		return "", err
	}

	n, err := io.Copy(f, io.LimitReader(r, MostAddedBytes+1))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}

	if err == nil && n > MostAddedBytes {
		err = fmt.Errorf("%s is larger than %d MB", name, MostAddedBytes>>20)
	}

	if err != nil {
		os.Remove(path)

		return "", err
	}

	return path, nil
}

// windowsDevice reports a name Windows takes for a device (CON, NUL,
// COM1, ...), whatever follows its first dot.
func windowsDevice(name string) bool {
	base := strings.ToUpper(strings.TrimSpace(strings.SplitN(name, ".", 2)[0]))

	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}

	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9' {
		return true
	}

	return false
}

// ReadAdded reads a document added from the screen into the index now.
func (b *Brain) ReadAdded(ctx context.Context, path string) error {
	if b.DB == nil {
		return errors.New("there is no memory to read into")
	}

	path = filepath.Clean(path)

	b.markDocument(path, DocReading)
	defer b.markDocument(path, "")

	roots, err := b.placeRoots()
	if err != nil {
		return err
	}

	err = docindex.ReadOne(ctx, b.DB, roots, path)

	// Its meaning is taken in by the rounds after: one now.
	b.wakeReading()

	return err
}

// markDocument says what is being done to a document right now ("" for
// nothing), for the screen.
func (b *Brain) markDocument(path, doing string) {
	b.passageIdx.mu.Lock()
	defer b.passageIdx.mu.Unlock()

	if b.passageIdx.busy == nil {
		b.passageIdx.busy = map[string]string{}
	}

	if doing == "" {
		delete(b.passageIdx.busy, path)
	} else {
		b.passageIdx.busy[path] = doing
	}
}

// indexedDocument is the document of the index at path, when it is there
// and may be shown.
func (b *Brain) indexedDocument(path string) (store.IndexedDocument, error) {
	if b.DB == nil {
		return store.IndexedDocument{}, errors.New("there is no memory")
	}

	path = filepath.Clean(path)

	docs, err := b.DB.IndexedDocuments(docindex.Model)
	if err != nil {
		return store.IndexedDocument{}, err
	}

	for _, d := range docs {
		if filepath.Clean(d.Path) == path && !b.hiddenPassage(d.Path) {
			return d, nil
		}
	}

	return store.IndexedDocument{}, ErrNotADocument
}

// ErrNotADocument is a path that is not among the documents it learned.
var ErrNotADocument = errors.New("that is not one of the documents it learns from")

// ErrNotAScan refuses recognising a document that is not a scanned PDF.
var ErrNotAScan = errors.New("only a scanned PDF with no text can be recognised")

// ErrRecognising refuses a second scan while one is being recognised: each
// is minutes of the processor.
var ErrRecognising = errors.New("a scan is already being recognised")

/*
 * StartRecognising recognises the text of a scan in the background, for
 * "Recognise" on the screen: the screen shows it as being recognised, then
 * as read, or says why not.
 */
func (b *Brain) StartRecognising(path string) error {
	doc, err := b.indexedDocument(path)
	if err != nil {
		return err
	}

	// Only a scan: recognising a PDF that has text would write guesses
	// over its real words.
	if doc.Reason != store.ReasonNoText || !strings.EqualFold(filepath.Ext(doc.Path), ".pdf") {
		return ErrNotAScan
	}

	// Looked for and marked under one lock, so two presses at once start
	// one (review, 06.12.2026); marked before the answer goes back, so the
	// next list shows it.
	b.passageIdx.mu.Lock()
	if b.passageIdx.recognising != "" {
		b.passageIdx.mu.Unlock()

		return ErrRecognising
	}

	b.passageIdx.recognising = filepath.Clean(path)
	b.passageIdx.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), RecogniseFor)
		defer cancel()

		if err := b.recogniseNow(ctx, path); err != nil {
			b.Log.Info("a scan was not recognised", "error", err)
		}
	}()

	return nil
}

// RecogniseFor bounds recognising one scan (tools.MaxScanPages pages).
const RecogniseFor = 15 * time.Minute

// recogniseNow recognises the text of a scan in the index and keeps it as
// its passages.
func (b *Brain) recogniseNow(ctx context.Context, path string) error {
	path = filepath.Clean(path)

	// Its own mark, apart from the readings' (a reading of the same file
	// ending must not take it away: review pass 2, 06.12.2026).
	b.passageIdx.mu.Lock()
	b.passageIdx.recognising = path
	b.passageIdx.mu.Unlock()

	defer func() {
		b.passageIdx.mu.Lock()
		if b.passageIdx.recognising == path {
			b.passageIdx.recognising = ""
		}
		b.passageIdx.mu.Unlock()
	}()

	if _, err := b.indexedDocument(path); err != nil {
		return err
	}

	said := func(word string) {
		b.passageIdx.mu.Lock()
		defer b.passageIdx.mu.Unlock()

		if b.passageIdx.said == nil {
			b.passageIdx.said = map[string]string{}
		}

		if word == "" {
			delete(b.passageIdx.said, path)
		} else {
			b.passageIdx.said[path] = word
		}
	}

	reader := tools.ReadDocument{OllamaURL: b.Settings().OllamaURL}

	pages, err := reader.RecognisePages(ctx, path)
	if err == nil {
		var roots []docindex.Root

		if roots, err = b.placeRoots(); err == nil {
			err = docindex.KeepRecognised(b.DB, roots, path, pages)
		}
	}

	switch {
	case err == nil:
		said("")
		b.wakeReading()
	case errors.Is(err, tools.ErrNoReader):
		said("noReader")
	default:
		said("failed")
	}

	return err
}

// DocumentsOverview is the list for the screen.
func (b *Brain) DocumentsOverview() (DocumentsView, error) {
	view := DocumentsView{Documents: []DocumentRow{}}

	if b.DB == nil {
		return view, nil
	}

	docs, err := b.DB.IndexedDocuments(docindex.Model)
	if err != nil {
		return view, err
	}

	cfg := b.Settings()
	view.Paused = cfg.PauseReading
	view.Quiet, _ = quiethours.Waits(cfg.QuietHours, time.Now())

	b.passageIdx.mu.Lock()
	meaning := ""
	if !b.passageIdx.checked.IsZero() {
		meaning = "no"
		if b.passageIdx.have {
			meaning = "yes"
		}
	}

	busy := map[string]string{}
	for k, v := range b.passageIdx.busy {
		busy[k] = v
	}

	if b.passageIdx.recognising != "" {
		busy[b.passageIdx.recognising] = DocRecognising
	}

	said := map[string]string{}
	for k, v := range b.passageIdx.said {
		said[k] = v
	}

	b.passageIdx.mu.Unlock()

	view.Waiting = b.ownWaiting()

	view.Meaning = meaning

	placeList, _ := places.Status(b.Root)

	shipped := b.shippedGuides()

	for _, d := range docs {
		if b.hiddenPassage(d.Path) || shipped[filepath.Clean(d.Path)] {
			continue
		}

		path := filepath.Clean(d.Path)
		row := DocumentRow{
			Path:       path,
			Name:       filepath.Base(path),
			Folder:     folderOf(path, placeList, places.Knowledge(b.Root)),
			Pages:      d.Pages,
			Passages:   d.Passages,
			Recognised: d.Reason == store.ReasonRecognised,
			Said:       said[path],
		}

		switch d.Reason {
		case store.ReasonLong:
			row.Part = "long"
		case store.ReasonDamaged:
			row.Part = "damaged"
		}

		switch {
		case busy[path] != "":
			row.State = busy[path]
			row.Now = true
		case d.Reason == store.ReasonNoText && strings.EqualFold(filepath.Ext(path), ".pdf"):
			row.State = DocScan
		case d.Reason == store.ReasonNoText:
			row.State = DocEmpty
		case d.Reason == store.ReasonLocked:
			row.State = DocLocked
		case d.Reason == store.ReasonUnreadable:
			row.State = DocUnreadable
		case meaning == "yes" && d.Passages > 0 && d.Embedded < d.Passages:
			row.State = DocReading
			row.Percent = d.Embedded * 100 / d.Passages
		default:
			row.State = DocReady
		}

		if row.State == DocReading || row.State == DocRecognising {
			view.Reading++
		}

		view.Documents = append(view.Documents, row)
	}

	// Ones being read, then ones that need their person, then the rest,
	// each by name.
	order := map[string]int{DocRecognising: 0, DocReading: 0, DocScan: 1, DocLocked: 1, DocUnreadable: 2, DocEmpty: 2, DocReady: 3}

	sort.SliceStable(view.Documents, func(i, j int) bool {
		a, c := view.Documents[i], view.Documents[j]
		if order[a.State] != order[c.State] {
			return order[a.State] < order[c.State]
		}

		return strings.ToLower(a.Name) < strings.ToLower(c.Name)
	})

	view.Total = len(view.Documents)

	return view, nil
}

// shippedGuides is the files the program writes into the knowledge folder
// (package seed): its own guides, searched like any document, but not its
// person's and so not on the Documents screen.
func (b *Brain) shippedGuides() map[string]bool {
	shippedOnce.Do(func() { shippedFiles, _ = seed.Files() })

	out := make(map[string]bool, len(shippedFiles))
	folder := places.Knowledge(b.Root)

	for _, rel := range shippedFiles {
		out[filepath.Join(folder, filepath.FromSlash(rel))] = true
	}

	return out
}

// isShippedGuide is whether a file is one the program wrote into the
// knowledge folder: those are read after everything else.
func (b *Brain) isShippedGuide() func(path string) bool {
	shipped := b.shippedGuides()

	return func(path string) bool { return shipped[filepath.Clean(path)] }
}

// The files the program ships, read once: they are built into it.
var (
	shippedOnce  sync.Once
	shippedFiles []string
)

// folderOf is where a document is, said the way its place is named: the
// folder inside the place, or the place's own name; nothing for one kept
// in the knowledge folder itself (one added from the screen).
func folderOf(path string, list []places.Place, knowledge string) string {
	best := places.Place{}

	for _, p := range list {
		root := filepath.Clean(p.Path)
		if (strings.HasPrefix(path, root+string(filepath.Separator))) && len(root) > len(best.Path) {
			best = p
		}
	}

	if best.Path == "" {
		return filepath.Base(filepath.Dir(path))
	}

	rel, err := filepath.Rel(filepath.Clean(best.Path), filepath.Dir(path))
	if err == nil && rel == "." && filepath.Clean(best.Path) == filepath.Clean(knowledge) {
		return ""
	}

	if err != nil || rel == "." {
		if best.Name != "" {
			return best.Name
		}

		return filepath.Base(best.Path)
	}

	return filepath.ToSlash(rel)
}

// DocumentText is a learned document's passages, for showing it.
func (b *Brain) DocumentText(path string) ([]store.DocPassage, error) {
	d, err := b.indexedDocument(path)
	if err != nil {
		return nil, err
	}

	return b.DB.DocumentPassages(d.ID)
}

// DocumentHit is one place a search of the documents found.
type DocumentHit struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Page    int    `json:"page"`
	Passage int    `json:"passage"`
	Text    string `json:"text"`
}

// MostFoundOnTheScreen is how many places a search on the screen shows.
const MostFoundOnTheScreen = 8

/*
 * SearchDocuments is the screen's search: by meaning and by words in turn,
 * as read_document searches, or by words alone (meaning false) without the
 * model for meaning.
 */
func (b *Brain) SearchDocuments(ctx context.Context, question string) ([]DocumentHit, bool, error) {
	if b.DB == nil {
		return nil, false, errors.New("there is no memory to search")
	}

	ask, cancel := context.WithTimeout(ctx, MeaningWait)
	defer cancel()

	// More than are shown: the program's own guides are taken out after.
	hits, way, err := b.passages().SearchWith(ask, question, func() docindex.Embedder { return b.passageEmbedder(ctx) }, 4*MostFoundOnTheScreen)
	if err != nil {
		return nil, false, err
	}

	out := make([]DocumentHit, 0, len(hits))
	shipped := b.shippedGuides()

	for _, h := range hits {
		if b.hiddenPassage(h.Path) || shipped[filepath.Clean(h.Path)] {
			continue
		}

		if len(out) == MostFoundOnTheScreen {
			break
		}

		out = append(out, DocumentHit{
			Path: h.Path, Name: filepath.Base(h.Path), Page: h.Page, Passage: h.N,
			Text: firstRunes(strings.Join(strings.Fields(h.Text), " "), 240),
		})
	}

	return out, way.Meaning, nil
}

func firstRunes(s string, most int) string {
	if utf8.RuneCountInString(s) <= most {
		return s
	}

	r := []rune(s)

	return strings.TrimSpace(string(r[:most])) + "…"
}
