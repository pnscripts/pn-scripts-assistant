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

// soon waits for something another goroutine does.
func soon(t *testing.T, most time.Duration, otherwise string, ready func() bool) {
	t.Helper()

	for until := time.Now().Add(most); !ready(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal(otherwise)
		}
	}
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
	b.ollama.BaseURL = "http://127.0.0.1:9" // no model server, whatever runs here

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

	soon(t, 10*time.Second, "the document came over and still waits for the learning", func() bool {
		return inTheIndex(t, b, filepath.Join(places.Office(b.Root), "Цени 2027.txt"))
	})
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

// What gave no words (empty, a scan, locked) never stops the model: it
// answers, is told, and a line under the answer says why nothing is known of
// the document. Only while no readable document has that name.
func TestADocumentWithNoWordsIsSaidAndNeverBlocks(t *testing.T) {
	b := newlyInstalled(t)
	delivered(t, b, "Цени 2027.txt", "  \n")

	model := &citing{reply: "Не знам."}
	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
	b.Agent.Model = nil

	ask := func(message string) string {
		t.Helper()

		reply, err := b.Chat(context.Background(), ChatRequest{Message: message, Provider: "ollama"})
		if err != nil {
			t.Fatal(err)
		}

		return reply.Reply
	}

	// The first question reads it, the second finds it read and empty.
	for range 2 {
		if got := ask(pricesQuestion); !strings.HasPrefix(got, "Не знам.") || !strings.Contains(got, "В документа „Цени 2027.txt“ няма текст") {
			t.Errorf("%q", got)
		}
	}

	if !model.wasShown("(it cannot be read)") {
		t.Error("the model was not told")
	}

	written(t, filepath.Join(places.Knowledge(b.Root), "Цени 2027.md"), pricesText)

	if got := ask(pricesQuestion); got != "Не знам." || !model.wasShown("180 евро") {
		t.Errorf("with a readable one of the same name: %q", got)
	}

	for _, why := range []string{"no-text", "locked", "unreadable"} {
		for _, lang := range []string{"bg", "en"} {
			if line := (waitingDocuments{shut: "a.pdf", why: why, shutNamed: true}).said("", lang, nil); !strings.Contains(line, "a.pdf") || strings.ContainsAny(line, "–—") {
				t.Errorf("%q", line)
			}
		}
	}
}

/*
 * The questions and requests the review found refused for good (26.12.2026):
 * an empty or scanned file whose name is made of ordinary words stood in
 * their way. All of them reach the model.
 */
func TestAFileWithAnOrdinaryNameBlocksNoQuestion(t *testing.T) {
	b := newlyInstalled(t)

	model := &citing{reply: "Done."}
	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
	b.Agent.Model = nil

	for _, c := range []struct {
		name, text, message string
		paused              bool
	}{
		{"shopping list.txt", "", "Put milk on my shopping list", false},
		{"Списък за пазаруване.txt", "", "Добави мляко в списъка за пазаруване", false},
		{"Project plan.txt", "", "Remember that the project plan changed: we start on Monday.", false},
		{"Office rent.txt", "", "How much rent does our office pay?", false},
		{"Air conditioner.txt", "", "What size of air conditioner does a 20 m2 room need?", false},
		{"Климатик монтаж.txt", "", "Как се прави монтаж на климатик?", false},
		{"Marketing.txt", "", "What should a good marketing profile say?", false},
		{"Marketing.txt", "unread", "What should a good marketing profile say?", true},
		{"Sofia weather.txt", "unread", "What is the weather in Sofia today?", true},
	} {
		path := delivered(t, b, c.name, c.text)

		if err := b.PauseDocuments(c.paused); err != nil {
			t.Fatal(err)
		}

		reply, err := b.Chat(context.Background(), ChatRequest{Message: c.message, Provider: "ollama"})
		if err != nil {
			t.Fatal(err)
		}

		if !strings.HasPrefix(reply.Reply, "Done.") {
			t.Errorf("%s: %q is answered by the program: %q", c.name, c.message, reply.Reply)
		}

		if strings.Contains(reply.Reply, "Remember") || strings.HasPrefix(c.message, "Put") && reply.Reply != "Done." {
			t.Errorf("%s: a line was put under what was only told: %q", c.name, reply.Reply)
		}

		os.Remove(path)
	}
}

// A word like "sending" or "opening" in a question about a document is no
// order: while the document waits, no model is asked for the figure.
func TestAQuestionWithATaskWordInItIsStillAQuestion(t *testing.T) {
	b := newlyInstalled(t)
	delivered(t, b, "Prices 2027.txt", "Sending a parcel: 7 euro.\n")
	delivered(t, b, "Цени 2027.txt", "Изпращане: 7 евро.\n")

	if err := b.PauseDocuments(true); err != nil {
		t.Fatal(err)
	}

	model := &citing{reply: "10 000."}
	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
	b.Agent.Model = nil

	for _, c := range []struct{ message, says string }{
		{"What does sending a parcel cost in the document Prices 2027?", "has not been read yet"},
		{"What are the opening hours in the document Prices 2027?", "has not been read yet"},
		{"Колко струва изпращането според документа Цени 2027?", "още не е прочетен"},
		// An order may have a question in it, and its answer would be sent.
		{"Write to Ivan how much a parcel costs in the document Prices 2027", "has not been read yet"},
	} {
		reply, err := b.Chat(context.Background(), ChatRequest{Message: c.message, Provider: "ollama"})
		if err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(reply.Reply, c.says) || strings.Contains(reply.Reply, "10 000") {
			t.Errorf("%q is answered %q", c.message, reply.Reply)
		}
	}
}

// What makes a document clearly the one that is meant, and what does not.
func TestWhichWaitingDocumentAQuestionIsAbout(t *testing.T) {
	for _, c := range []struct {
		message, name string
		want          closeness
	}{
		{pricesQuestion, "Цени 2027.txt", named},
		{"Колко е според документа за цени 2027", "Цени 2027.txt", named},
		{"Какво пише в цени 2027.txt", "Цени 2027.txt", named},
		{"What does the Prices 2027 file say?", "Prices 2027.docx", named},
		{"What is in the document Prices?", "Prices.docx", named},
		{"What is in \"Prices\"?", "Prices.docx", named},
		{"What are our prices for 2027?", "Prices 2027.docx", whole},
		{"What should a good marketing file say?", "Marketing.txt", whole},
		{"What is in mydata.txt?", "data.txt", apart},
		{"Are prices rising in Europe?", "Prices 2027.docx", near},
		{"Какво се случи през 2027 г.?", "Цени 2027.txt", apart},
		{"Какво се случи през 2027 г.?", "2027.txt", apart},
		{"Коя е столицата на Франция?", "Цени 2027.txt", apart},
	} {
		if got := heard(c.message).names(c.name); got != c.want {
			t.Errorf("%q and %s: %d, want %d", c.message, c.name, got, c.want)
		}
	}

	for text, want := range map[string]bool{
		"Can you delete the document Prices 2027?":     false,
		"Изпрати файла Цени 2027.txt на Иван":          false,
		"Можеш ли да изтриеш документа Цени 2027?":     false,
		"Remember that the document Prices 2027 moved": false,
		"Opening hours in the document Prices 2027?":   true,
		"Кажи ми колко струва според документа Цени":   true,
	} {
		if got := asksSomething(text); got != want {
			t.Errorf("%q asks: %v", text, got)
		}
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

/*
 * Leaving the office, or taking a document out of its library, takes it out
 * of every answer at once: a pause of the reading holds up none of it.
 */
func TestWhatTheOfficeTookBackIsGoneWhileTheReadingIsPaused(t *testing.T) {
	for _, leaves := range []bool{true, false} {
		w := newOfficeWorld(t)
		admin := w.start(3)
		b := w.brain()
		w.join(admin, b, "Maria", office.Member, false)
		b.ollama.BaseURL = "http://127.0.0.1:9" // no model server, whatever runs here

		protect.OwnFolder(b.Root)
		learning.SetBrainRoot(b.Root)
		t.Cleanup(func() { protect.OwnFolder(""); learning.SetBrainRoot("") })

		ctx := context.Background()

		entry, err := admin.PublishToOffice(library.Document, written(t, filepath.Join(t.TempDir(), "Цени 2027.txt"), pricesText))
		if err != nil {
			t.Fatal(err)
		}

		b.OfficeRound(ctx)

		path := filepath.Join(places.Office(b.Root), "Цени 2027.txt")
		soon(t, 10*time.Second, "it was never read", func() bool { return inTheIndex(t, b, path) })

		// And a line of it its person agreed to.
		fact, err := b.DB.AddFactFrom("document", "Монтаж на климатик: 180 евро.", "reading:"+learning.Portable(path), []float32{1, 0})
		if err != nil {
			t.Fatal(err)
		}

		if err := b.PauseDocuments(true); err != nil {
			t.Fatal(err)
		}

		if leaves {
			err = b.LeaveOffice(false)
		} else if err = admin.RemoveFromOfficeLibrary(entry.ID); err == nil {
			b.OfficeRound(ctx)
		}

		if err != nil {
			t.Fatal(err)
		}

		view, _ := b.DocumentsOverview()
		hits, _, _ := b.SearchDocuments(ctx, "монтаж на климатик")
		text, _ := b.DocumentText(path)

		if inTheIndex(t, b, path) || len(view.Documents)+len(hits)+len(text)+len(b.offerPassages(ctx, pricesQuestion, false)) != 0 || living(t, b, fact) {
			t.Errorf("left %v: in the index %v, shown %d, found %d, text %d, remembered %v",
				leaves, inTheIndex(t, b, path), len(view.Documents), len(hits), len(text), living(t, b, fact))
		}
	}
}

// Nothing behind a link that leads out of the two folders in the brain is
// read: not into the index and not into memory. One inside them is.
func TestALinkOutOfTheBrainsFoldersIsNotRead(t *testing.T) {
	b := newlyInstalled(t)

	outside := t.TempDir()
	secrets := []string{
		written(t, filepath.Join(b.Root, "brain.conf"), "mail_password = SECRET-CONF\n"),
		written(t, filepath.Join(b.Root, "office.json"), "SECRET-SEAT\n"),
		written(t, filepath.Join(outside, "private.txt"), "SECRET-PRIVATE\n"),
	}

	var links []string

	for _, folder := range []string{places.Office(b.Root), places.Knowledge(b.Root)} {
		good := written(t, filepath.Join(folder, "good.txt"), "A good document about zebras.\n")

		for i, to := range append([]string{good}, secrets...) {
			link := filepath.Join(folder, "link"+string(rune('0'+i))+".txt")
			if err := os.Symlink(to, link); err != nil {
				t.Skip("no links here: ", err)
			}

			if i > 0 {
				links = append(links, link)
			} else if b.hiddenPassage(link) {
				t.Errorf("a link that stays in the folder is hidden: %s", link)
			}
		}
	}

	for range 200 {
		if !b.readingRound(context.Background()) {
			break
		}
	}

	for _, link := range links {
		if inTheIndex(t, b, link) || !b.hiddenPassage(link) || b.ReadAdded(context.Background(), link) == nil {
			t.Errorf("%s was read", link)
		}

		for _, source := range []string{"document:", "reading:"} {
			if seen, _ := b.DB.SourcesSeenAt(learning.Portable(filepath.Dir(link))); !seen[source+learning.Portable(link)].IsZero() {
				t.Errorf("%s%s was learned", source, link)
			}
		}
	}

	if hits, _, _ := b.SearchDocuments(context.Background(), "SECRET zebras"); len(hits) == 0 || strings.Contains(hits[0].Text, "SECRET") {
		t.Errorf("found: %+v", hits)
	}
}

// A pause holds after the document being read, in the words and in the
// learning.
func TestAPauseStopsTheRoundUnderWay(t *testing.T) {
	b := newlyInstalled(t)

	for i := range 40 {
		delivered(t, b, "doc "+string(rune('A'+i))+".txt", "One line of text here.\n")
	}

	ctx := context.Background()
	over := make(chan struct{})

	go func() {
		defer close(over)
		b.readingRound(ctx)
	}()

	count := func() int {
		docs, _ := b.DB.IndexedDocuments(docindex.Model)

		return len(docs)
	}

	soon(t, 10*time.Second, "nothing was read", func() bool { return count() > 0 })

	if err := b.PauseDocuments(true); err != nil {
		t.Fatal(err)
	}

	// The one under way may end; no other begins.
	at := count()

	select {
	case <-over:
	case <-time.After(10 * time.Second):
		t.Fatal("the round did not end")
	}

	if now := count(); at < 40 && now > at+1 {
		t.Errorf("paused at %d documents, it went on to %d", at, now)
	}

	seen, _ := b.DB.SourcesSeenAt("")
	if len(seen) > 0 && at < 40 {
		t.Errorf("the learning began after the pause: %d", len(seen))
	}

	// And a bite of learning ends before the next document.
	held := false
	reads := &oneThenPause{held: &held}

	rep, err := pausable{reads, func() bool { return held }}.Ingest(ctx, learning.Observations{
		{Source: "a", Content: "1"}, {Source: "a", Content: "2"}, {Source: "b", Content: "3"},
	}, nil)
	if err != nil || rep.Seen != 2 || reads.times != 1 {
		t.Errorf("%+v, %v, asked %d times", rep, err, reads.times)
	}
}

type oneThenPause struct {
	held  *bool
	times int
}

func (o *oneThenPause) Ingest(_ context.Context, obs learning.Observations, _ func(learning.IngestReport)) (learning.IngestReport, error) {
	o.times++
	*o.held = true

	return learning.IngestReport{Seen: len(obs), Recorded: len(obs)}, nil
}
