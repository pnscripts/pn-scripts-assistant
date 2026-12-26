package brain

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/passages"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * What a person or their office put there to be read comes before the
 * program's own guides, and a question about a document that still waits is
 * never answered with an invented figure.
 *
 * Seen on 26.12.2026 while the demonstration of Business was rehearsed on
 * 2.0.4: a fresh installation of four cores read its own guides first; a
 * minute after the office's library delivered "Prices 2027" the assistant
 * said an installation costs 10,000 leva (the document says 180 euro), and
 * after eleven minutes its Documents page still showed no document at all.
 */

const pricesText = "Цени за 2027 г.\n\nМонтаж на климатик: 180 евро без ДДС.\n" +
	"Профилактика на климатик: 45 евро без ДДС.\nВсяка оферта важи 30 дни от датата си.\n"

const pricesQuestion = "Колко струва монтажът на климатик според документа „Цени 2027“?"

// newlyInstalled is a brain on its first day: the guides it ships are in
// its knowledge folder, unread, and its folder is protected as it is in the
// running program.
func newlyInstalled(t *testing.T) *Brain {
	t.Helper()

	b := quietBrain(t)
	b.Learner.Curator.Embedder = fixedEmbedder{}

	protect.OwnFolder(b.Root)
	learning.SetBrainRoot(b.Root)
	t.Cleanup(func() { protect.OwnFolder(""); learning.SetBrainRoot("") })

	b.installSeed()

	return b
}

// delivered puts a document where the office's library is kept, as a round
// of the office does.
func delivered(t *testing.T, b *Brain, name, text string) string {
	t.Helper()

	return written(t, filepath.Join(places.Office(b.Root), name), text)
}

func written(t *testing.T, path, text string) string {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func inTheIndex(t *testing.T, b *Brain, path string) bool {
	t.Helper()

	docs, err := b.DB.IndexedDocuments(docindex.Model)
	if err != nil {
		t.Fatal(err)
	}

	for _, d := range docs {
		if d.Path == path {
			return true
		}
	}

	return false
}

// The office's documents are in the brain's own folder, which is protected:
// they are read, shown and found all the same, and the rest of the office's
// folder and of the brain is not.
func TestTheOfficesDocumentsAreReadShownAndFound(t *testing.T) {
	b := newlyInstalled(t)
	path := delivered(t, b, "Цени 2027.txt", pricesText)

	indexAll(t, b)

	view, err := b.DocumentsOverview()
	if err != nil || len(view.Documents) != 1 || view.Documents[0].Path != path || view.Documents[0].State != DocReady {
		t.Errorf("the Documents screen shows %+v, %v", view.Documents, err)
	}

	hits, _, err := b.SearchDocuments(context.Background(), "монтаж на климатик")
	if err != nil || len(hits) == 0 || hits[0].Path != path {
		t.Errorf("a search finds %+v, %v", hits, err)
	}

	for _, kept := range []string{
		filepath.Join(b.Root, places.OfficeFolder, "office.json"),
		filepath.Join(places.Office(b.Root), "..", "..", "brain.conf"),
		filepath.Join(places.Office(b.Root), ".env"),
		filepath.Join(b.Root, places.OfficeFolder, "documents-old", "x.txt"),
	} {
		if !b.hiddenPassage(kept) {
			t.Errorf("%s may be read into the index", kept)
		}
	}
}

// One round on the first day: the person's own document and the office's are
// read before any guide of the program's, and the learning takes them first.
func TestTheFirstRoundReadsThePersonsAndTheOfficesDocuments(t *testing.T) {
	b := newlyInstalled(t)

	own := written(t, filepath.Join(places.Knowledge(b.Root), "Янко договор.txt"), "Договорът с Янко е за 12 месеца.\n")
	shared := delivered(t, b, "Цени 2027.txt", pricesText)

	if !b.readingRound(context.Background()) {
		t.Fatal("the first round read nothing")
	}

	for _, path := range []string{own, shared} {
		if !inTheIndex(t, b, path) {
			t.Errorf("%s waits behind the program's own guides", filepath.Base(path))
		}
	}

	seen, err := b.DB.SourcesSeenAt("")
	if err != nil {
		t.Fatal(err)
	}

	for source := range seen {
		if strings.Contains(source, "/guides/") {
			t.Fatalf("a guide of the program's was learned in the first bite: %s", source)
		}
	}
}

// slowLearning is a model for memory that takes as long as the test likes.
type slowLearning struct{ started, release chan struct{} }

func (s slowLearning) EmbedModel() string { return "same" }

func (s slowLearning) Embed(ctx context.Context, _ string) ([]float32, error) {
	select {
	case s.started <- struct{}{}:
	default:
	}

	select {
	case <-s.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	return []float32{1, 0}, nil
}

/*
 * A document the office's library brings while a bite of learning is under
 * way (minutes, on a processor) does not wait for the end of it: at the end
 * of the round of the office that brought it, it is read.
 */
func TestADeliveredDocumentDoesNotWaitForTheBiteUnderWay(t *testing.T) {
	w := newOfficeWorld(t)
	admin := w.start(3)
	b := w.brain()
	w.join(admin, b, "Maria", office.Member, false)

	protect.OwnFolder(b.Root)
	learning.SetBrainRoot(b.Root)
	t.Cleanup(func() { protect.OwnFolder(""); learning.SetBrainRoot("") })

	b.installSeed()

	slow := slowLearning{started: make(chan struct{}, 1), release: make(chan struct{})}
	b.Learner.Curator.Embedder = slow

	ctx, cancel := context.WithCancel(context.Background())
	over := make(chan struct{})

	go func() {
		defer close(over)
		b.readingRound(ctx)
	}()

	defer func() { cancel(); <-over }()

	select {
	case <-slow.started:
	case <-time.After(30 * time.Second):
		t.Fatal("the learning never began")
	}

	prices := written(t, filepath.Join(t.TempDir(), "Цени 2027.txt"), pricesText)
	if _, err := admin.PublishToOffice(library.Document, prices); err != nil {
		t.Fatal(err)
	}

	b.OfficeRound(ctx)

	if !inTheIndex(t, b, filepath.Join(places.Office(b.Root), "Цени 2027.txt")) {
		t.Fatal("the document came over and still waits for the learning")
	}
}

// A document named in the question that was not read yet is read then, and
// the model answers from it.
func TestAQuestionThatNamesAWaitingDocumentReadsItFirst(t *testing.T) {
	b := newlyInstalled(t)
	delivered(t, b, "Цени 2027.txt", pricesText)

	model := &citing{reply: "180 евро без ДДС [1]."}
	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
	b.Agent.Model = nil

	reply, err := b.Chat(context.Background(), ChatRequest{Message: pricesQuestion, Provider: "ollama"})
	if err != nil {
		t.Fatal(err)
	}

	if !model.wasShown("180 евро") {
		t.Error("the model answered without the document")
	}

	if len(reply.Sources) != 1 || reply.Sources[0].Title != "Цени 2027.txt" {
		t.Errorf("the answer's sources: %+v", reply.Sources)
	}
}

func (c *citing) wasShown(words string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, req := range c.seen {
		for _, m := range req.Messages {
			if strings.Contains(m.Content, words) {
				return true
			}
		}
	}

	return false
}

// While it cannot be read (the reading is paused), the answer says so in the
// language of the question, and no model is asked for a figure.
func TestAQuestionAboutADocumentThatWaitsIsNotAnsweredWithAGuess(t *testing.T) {
	for _, c := range []struct{ name, text, question, says string }{
		{"Цени 2027.txt", pricesText, pricesQuestion, "още не е прочетен"},
		{"Prices 2027.txt", "Fitting an air conditioner: 180 euro.\n",
			"What does fitting an air conditioner cost in the document Prices 2027?", "has not been read yet"},
	} {
		b := newlyInstalled(t)
		delivered(t, b, c.name, c.text)

		if err := b.PauseDocuments(true); err != nil {
			t.Fatal(err)
		}

		model := &citing{reply: "10 000 лева."}
		b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
		b.Agent.Model = nil

		reply, err := b.Chat(context.Background(), ChatRequest{Message: c.question, Provider: "ollama"})
		if err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(reply.Reply, c.says) || !strings.Contains(reply.Reply, c.name) || strings.Contains(reply.Reply, "10 000") {
			t.Errorf("%s: the answer is %q", c.name, reply.Reply)
		}

		if strings.ContainsAny(reply.Reply, "–—") {
			t.Errorf("a dash in %q", reply.Reply)
		}
	}
}

// One word shared with the name of a waiting document: it may or may not be
// about it, so the model answers, is told, and the answer says what waits.
func TestAQuestionNearAWaitingDocumentSaysItWaits(t *testing.T) {
	b := newlyInstalled(t)
	delivered(t, b, "Цени 2027.txt", pricesText)

	if err := b.PauseDocuments(true); err != nil {
		t.Fatal(err)
	}

	model := &citing{reply: "Не знам."}
	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
	b.Agent.Model = nil

	reply, err := b.Chat(context.Background(), ChatRequest{Message: "Какви са нашите цени за климатици?", Provider: "ollama"})
	if err != nil {
		t.Fatal(err)
	}

	if !model.wasShown("Цени 2027.txt") || !strings.Contains(reply.Reply, "Не знам.") || !strings.Contains(reply.Reply, "Цени 2027.txt") {
		t.Errorf("told the model: %v; the answer: %q", model.wasShown("Цени 2027.txt"), reply.Reply)
	}

	// And a question about something else is left alone.
	reply, err = b.Chat(context.Background(), ChatRequest{Message: "Коя е столицата на Франция?", Provider: "ollama"})
	if err != nil {
		t.Fatal(err)
	}

	if reply.Reply != "Не знам." {
		t.Errorf("a question about something else is answered %q", reply.Reply)
	}
}

// While the meaning of other documents is taken in and this one's is not
// yet, it is still offered by its words.
func TestAFreshDocumentIsOfferedBeforeItsMeaningIsTakenIn(t *testing.T) {
	b := newlyInstalled(t)
	srv, _ := fakeMeaning(t, true)
	b.ollama.BaseURL = srv.URL

	learnedDocument(t, b)
	indexAll(t, b)

	// In the knowledge folder, as one added from the Documents screen.
	path := written(t, filepath.Join(places.Knowledge(b.Root), "Цени 2027.txt"), pricesText)
	if err := b.ReadAdded(context.Background(), path); err != nil {
		t.Fatal(err)
	}

	for _, o := range b.offerPassages(context.Background(), "Колко струва монтажът на климатик?", false) {
		if o.Path == path {
			return
		}
	}

	t.Error("the passage with the answer was not offered")
}

// A scan, or a file that will not open, gave no words: the same answer, with
// the reason, and only while no readable document has that name.
func TestAQuestionAboutADocumentWithNoWordsIsNotGuessedAt(t *testing.T) {
	b := newlyInstalled(t)
	delivered(t, b, "Цени 2027.txt", "  \n")

	model := &citing{reply: "10 000 лева."}
	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
	b.Agent.Model = nil

	ask := func() string {
		t.Helper()

		// The first question reads it, the second finds it read and empty.
		var last string

		for range 2 {
			reply, err := b.Chat(context.Background(), ChatRequest{Message: pricesQuestion, Provider: "ollama"})
			if err != nil {
				t.Fatal(err)
			}

			last = reply.Reply
		}

		return last
	}

	if got := ask(); !strings.Contains(got, "няма текст") || strings.Contains(got, "10 000") {
		t.Errorf("%q", got)
	}

	written(t, filepath.Join(places.Knowledge(b.Root), "Цени 2027.md"), pricesText)

	if got := ask(); got != "10 000 лева." || !model.wasShown("180 евро") {
		t.Errorf("with a readable one of the same name: %q", got)
	}

	for _, why := range []string{"no-text", "locked", "unreadable"} {
		for _, lang := range []string{"bg", "en"} {
			if line := (waitingDocuments{shut: "a.pdf", why: why}).answer(lang); !strings.Contains(line, "a.pdf") || strings.ContainsAny(line, "–—") {
				t.Errorf("%q", line)
			}
		}
	}
}

// What makes a question one about a waiting document, and what does not.
func TestWhichWaitingDocumentAQuestionIsAbout(t *testing.T) {
	for _, c := range []struct {
		message, name string
		want          closeness
	}{
		{pricesQuestion, "Цени 2027.txt", named},
		{"Какво пише в цени 2027.txt", "Цени 2027.txt", named},
		{"What is in the document Prices?", "Prices.docx", named},
		{"Are prices rising in Europe?", "Prices.docx", near},
		{"Какво се случи през 2027 г.?", "Цени 2027.txt", apart},
		{"Какво се случи през 2027 г.?", "2027.txt", apart},
		{"Коя е столицата на Франция?", "Цени 2027.txt", apart},
	} {
		said := map[string]bool{}
		for _, w := range passages.Terms(c.message) {
			said[w] = true
		}

		if got := nameIn(c.message, said, c.name); got != c.want {
			t.Errorf("%q and %s: %d, want %d", c.message, c.name, got, c.want)
		}
	}

	w := waitingDocuments{named: []string{"Цени 2027.txt"}}
	if w.task = givesATask("Can you delete the document Prices 2027?"); w.asked() {
		t.Error("a task about the file itself is refused because the file is unread")
	}

	if w.task = givesATask("Изпрати файла Цени 2027.txt на Иван"); w.asked() {
		t.Error("sending the file is refused because the file is unread")
	}

	// Every sentence, one document and several, in both languages.
	for _, paused := range []bool{false, true} {
		for _, names := range [][]string{{"a.txt"}, {"a.txt", "b.txt"}} {
			for _, lang := range []string{"bg", "en"} {
				w := waitingDocuments{named: names, paused: paused, question: true}

				for _, line := range []string{w.answer(lang), w.said("", lang, nil), w.note()} {
					if line == "" || strings.ContainsAny(line, "–—") || !strings.Contains(line, names[len(names)-1]) {
						t.Errorf("%q", line)
					}
				}
			}
		}
	}
}
