package brain

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/licence"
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
 * way (minutes, on a processor) does not wait for the end of it: it is read
 * beside the learning, right after the round of the office that brought it.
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
		// An order to tell is a question too.
		{"Tell me the price of a parcel in the document Prices 2027", "has not been read yet"},
		{"Кажи ми цената за изпращане от документа Цени 2027", "още не е прочетен"},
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

/*
 * While a document waits, which sentences the program answers itself (it
 * was not read, no guess) and which go to the model. The first 27 of the
 * second list are the ordinary sentences of the second review (26.12.2026),
 * 16 of which were refused; when in doubt a sentence goes to the model, with
 * a line under the answer.
 */
func TestWhichSentencesTheProgramAnswersWhileADocumentWaits(t *testing.T) {
	refused := func(sentence, file string) (bool, closeness) {
		w := waitingDocuments{question: asksSomething(sentence)}

		how := heard(sentence).names(file)
		if how == named {
			w.named = []string{file}
		}

		return w.asked(), how
	}

	for _, c := range [][2]string{
		{"What does fitting cost in the document Prices 2027?", "Prices 2027.txt"},
		{"What does fitting cost according to Prices 2027.txt?", "Prices 2027.txt"},
		{"What does our Prices 2027 document say about fitting?", "Prices 2027.txt"},
		{"What does the price list document say?", "Price list.txt"},
		{"What is in the file List of prices?", "List of prices.txt"},
		{"What does \"Prices 2027\" say about fitting?", "Prices 2027.txt"},
		{"What does sending a parcel cost in the document Prices 2027?", "Prices 2027.txt"},
		{"Tell me the price of fitting in the document Prices 2027", "Prices 2027.txt"},
		{"Give me the price of fitting from the document Prices 2027.", "Prices 2027.txt"},
		{"Summarise the document Prices 2027", "Prices 2027.txt"},
		{"I need the price of fitting from the document Prices 2027", "Prices 2027.txt"},
		{"Open the document Prices 2027 and tell me the price of fitting", "Prices 2027.txt"},
		{"Кажи ми цената за монтаж от документа Цени 2027", "Цени 2027.txt"},
		{"Дай ми цената за монтаж по документа Цени 2027.", "Цени 2027.txt"},
		{"Обобщи документа Цени 2027", "Цени 2027.txt"},
		{"Каква е цената за монтаж в документа „Цени 2027“?", "Цени 2027.txt"},
		{"Какво пише в новия документ Цени 2027?", "Цени 2027.txt"},
		{"Какво пише във файла цени_2027?", "Цени_2027.txt"},
		{"Кой подписа документа Договор Янко?", "Договор Янко.docx"},
		{"По документа Цени 2027 монтажът колко е?", "Цени 2027.txt"},
		{"Пише ли нещо за монтаж в документа Цени 2027", "Цени 2027.txt"},
		{"Има ли монтаж в документа Цени 2027", "Цени 2027.txt"},
		{"Приложен ли е ДДС в документа Цени 2027", "Цени 2027.txt"},
		{"Какво има в документа Списък за пазаруване?", "Списък за пазаруване.txt"},
		// Asked in other words (third review, 26.12.2026).
		{"What does document Prices 2027 say?", "Prices 2027.txt"},
		{"What does file Prices 2027 say about fitting?", "Prices 2027.txt"},
		{"What does Anna's document Prices 2027 say?", "Prices 2027.txt"},
		{"What does Anna’s document Prices 2027 say?", "Prices 2027.txt"},
		{"Какво казва документ Цени 2027?", "Цени 2027.txt"},
		{"Какво пише в моя документ Цени 2027?", "Цени 2027.txt"},
		{"Find the price of fitting in the document Prices 2027", "Prices 2027.txt"},
		{"Look up the price of fitting in the document Prices 2027", "Prices 2027.txt"},
		{"List the prices from the document Prices 2027", "Prices 2027.txt"},
		{"Намери цената за монтаж в документа Цени 2027", "Цени 2027.txt"},
		{"Провери цената за монтаж по документа Цени 2027", "Цени 2027.txt"},
		{"Изброй цените от документа Цени 2027", "Цени 2027.txt"},
		// An order to tell that does not stand first.
		{"In the document Prices 2027, tell me the price of fitting", "Prices 2027.txt"},
		{"Hello, please tell me the price of fitting in the document Prices 2027", "Prices 2027.txt"},
		{"По документа Цени 2027 кажи ми цената за монтаж", "Цени 2027.txt"},
		{"Искам да ми кажеш цената за монтаж от документа Цени 2027", "Цени 2027.txt"},
		{"I want to know the price of fitting in the document Prices 2027", "Prices 2027.txt"},
		{"Трябва ми цената за монтаж от документа Цени 2027", "Цени 2027.txt"},
		{"Remind me what fitting costs in the document Prices 2027", "Prices 2027.txt"},
		{"Can you remind me how much fitting costs in the document Prices 2027?", "Prices 2027.txt"},
		{"Напомни ми колко струва монтажът по документа Цени 2027", "Цени 2027.txt"},
		// About the file, and about what is in it too.
		{"Where is the document Prices 2027 and what does fitting cost in it?", "Prices 2027.txt"},
		{"Did you read in the document Prices 2027 that fitting costs 180?", "Prices 2027.txt"},
		{"Where is fitting mentioned in the document Prices 2027?", "Prices 2027.txt"},
		{"When was the price of fitting changed in the document Prices 2027?", "Prices 2027.txt"},
		{"Къде в документа Цени 2027 пише за монтаж?", "Цени 2027.txt"},
	} {
		if got, how := refused(c[0], c[1]); !got {
			t.Errorf("a guess is allowed about %s: %q (%d)", c[1], c[0], how)
		}
	}

	for _, c := range [][2]string{
		{"How do I file taxes in Bulgaria?", "Taxes.pdf"},
		{"How do I file a complaint?", "Complaint.docx"},
		{"When should we file the annual report?", "Annual report.pdf"},
		{"What documents does a contract need?", "Contract.docx"},
		{"Which documents do I need for a loan?", "Loan.pdf"},
		{"What documents are needed for a visa?", "Visa.pdf"},
		{"Can I use a file cabinet for invoices?", "Cabinet.txt"},
		{"How do I document code well?", "Code.md"},
		{"How big can a file upload be?", "Upload.txt"},
		{"What is a document management system?", "Management.docx"},
		{"What does \"marketing\" mean?", "Marketing.txt"},
		{"What does the word 'budget' mean?", "Budget.xlsx"},
		{"Is \"The Contract\" a good film?", "Contract.docx"},
		{"What is the project plan for next week?", "Project plan.docx"},
		{"How much rent does our office pay?", "Office rent.txt"},
		{"What is on my to do list?", "List.txt"},
		{"Why is my profile picture blurry?", "Picture.txt"},
		{"Какви документи за кредит са нужни?", "Кредит.pdf"},
		{"Какви документи трябват за фирма?", "Фирма.docx"},
		{"Какви документи за фирма се подават?", "Фирма.docx"},
		{"Кои документи по договор се пазят 5 години?", "Договор.docx"},
		{"Как да отворя файл с таблица?", "Таблица.xlsx"},
		{"Какво значи „маркетинг“?", "Маркетинг.txt"},
		{"Какъв е планът за проекта?", "План проект.docx"},
		{"Колко е наемът на офиса?", "Наем офис.txt"},
		{"Кога се подава годишен отчет?", "Годишен отчет.pdf"},
		{"Как се прави файл с фактури?", "Фактури.xlsx"},
		{"Should I file tax returns online?", "Tax returns.pdf"},
		{"What documents Annual report needs?", "Annual report.pdf"},
		{"Which file? Price list or invoice?", "Price list.txt"},
		{"Какви документи годишен отчет изисква?", "Годишен отчет.pdf"},
		{"Как се прави документ годишен отчет?", "Годишен отчет.pdf"},
		{"What does the Prices document say about fitting?", "Prices.txt"},
		{"What does the document called Prices 2027 say?", "Prices 2027.txt"},
		{"Каква е цената за монтаж в документа с цените за 2027?", "Цени 2027.txt"},
		{"Каква е цената в документа, който се казва Цени 2027?", "Цени 2027.txt"},
		{"Which price stands in Prices 2027?", "Prices 2027.txt"},
		{"Print the price of fitting from the document Prices 2027?", "Prices 2027.txt"},
		{"Can you delete the document Prices 2027?", "Prices 2027.txt"},
		{"Write an offer from the document Prices 2027", "Prices 2027.txt"},
		{"Write to Ivan how much a parcel costs in the document Prices 2027", "Prices 2027.txt"},
		{"Remember that the document Prices 2027 moved", "Prices 2027.txt"},
		{"Изпрати файла Цени 2027.txt на Иван", "Цени 2027.txt"},
		{"Искам да изпратиш документа Цени 2027 на Иван", "Цени 2027.txt"},
		{"Можеш ли да изтриеш документа Цени 2027?", "Цени 2027.txt"},
		{"Напиши оферта по документа Цени 2027", "Цени 2027.txt"},
		{"Запомни, че документът Цени 2027 е стар", "Цени 2027.txt"},
		// Reminders and statements (third review, 26.12.2026).
		{"Remind me to give Ivan the document Prices 2027", "Prices 2027.txt"},
		{"Can you remind me to give Ivan the document Prices 2027?", "Prices 2027.txt"},
		{"Remind me when the document Prices 2027 arrives", "Prices 2027.txt"},
		{"Ivan needs the document Prices 2027 by Friday", "Prices 2027.txt"},
		{"We need to give Ivan the document Prices 2027", "Prices 2027.txt"},
		{"I need to give Ivan the document Prices 2027", "Prices 2027.txt"},
		{"I need the document Prices 2027 by Friday", "Prices 2027.txt"},
		{"Add a task: give Ivan the document Prices 2027", "Prices 2027.txt"},
		{"I will show Ivan the document Prices 2027 tomorrow", "Prices 2027.txt"},
		{"Напомни ми, че трябва да разпечатам документа Цени 2027", "Цени 2027.txt"},
		{"Напомни ми да дам на Иван документа Цени 2027", "Цени 2027.txt"},
		{"Иван трябва да получи документа Цени 2027 до петък.", "Цени 2027.txt"},
		{"Трябва да разпечатам документа Цени 2027", "Цени 2027.txt"},
		{"Трябва ми документа Цени 2027 до петък", "Цени 2027.txt"},
		{"Иван иска документа Цени 2027", "Цени 2027.txt"},
		// About the file itself.
		{"Where is the file Prices 2027.txt?", "Prices 2027.txt"},
		{"Where did you put the document Prices 2027?", "Prices 2027.txt"},
		{"Did you read the document Prices 2027?", "Prices 2027.txt"},
		{"Have you already read our document Prices 2027?", "Prices 2027.txt"},
		{"When was the document Prices 2027 added?", "Prices 2027.txt"},
		{"Who added the document Prices 2027?", "Prices 2027.txt"},
		{"Къде е файлът Цени 2027.txt?", "Цени 2027.txt"},
		{"Прочете ли документа Цени 2027?", "Цени 2027.txt"},
		{"Прочел ли си документа Цени 2027?", "Цени 2027.txt"},
		{"Кога е добавен документът Цени 2027?", "Цени 2027.txt"},
		{"Find the document Prices 2027", "Prices 2027.txt"},
		{"Check that Ivan has the document Prices 2027", "Prices 2027.txt"},
		{"Провери дали Иван е получил документа Цени 2027", "Цени 2027.txt"},
		{"Намери документа Цени 2027", "Цени 2027.txt"},
		// "File" and "document" as verbs, and any document of a kind.
		{"Let's file tax returns today, shall we?", "Tax returns.pdf"},
		{"Do we file tax returns in March?", "Tax returns.pdf"},
		{"How do we document price changes?", "Price changes.docx"},
		{"Why does document version control matter?", "Version control.docx"},
		{"What's document version control?", "Version control.docx"},
		{"Print the document Prices 2027, Ivan needs it", "Prices 2027.txt"},
		{"Print the document Prices 2027 and give it to Ivan", "Prices 2027.txt"},
		{"I read the document Prices 2027 yesterday", "Prices 2027.txt"},
		{"Изпрати документа Цени 2027 на Иван, трябва му", "Цени 2027.txt"},
		{"Кой прави документ годишен отчет?", "Годишен отчет.pdf"},
		{"Какво съдържа документ годишен отчет?", "Годишен отчет.pdf"},
	} {
		if got, how := refused(c[0], c[1]); got {
			t.Errorf("refused because of %s: %q (%d)", c[1], c[0], how)
		}
	}

	// How close the others are decides the line under the answer.
	for _, c := range []struct {
		message, name string
		want          closeness
	}{
		{"What does the document called Prices 2027 say?", "Prices 2027.txt", whole},
		{"What does the Prices document say?", "Prices.txt", meant},
		{"Напиши оферта по документа Цени", "Цени.txt", meant},
		{"Are prices rising in Europe?", "Prices 2027.docx", near},
		{"What is in mydata.txt?", "data.txt", apart},
		{"Какво се случи през 2027 г.?", "Цени 2027.txt", apart},
		{"Какво се случи през 2027 г.?", "2027.txt", apart},
	} {
		if got := heard(c.message).names(c.name); got != c.want {
			t.Errorf("%q and %s: %d, want %d", c.message, c.name, got, c.want)
		}
	}
}

// The words of the program about what was not read.
func TestTheWordsAboutWhatWasNotRead(t *testing.T) {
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

/*
 * What its person agreed to from a document of the office comes back with
 * the document, asked of nobody again: a licence that ran out and was
 * renewed, a document published again. What the document says no more does
 * not. And what still waited on a card goes with the document.
 */
func TestWhatWasAgreedComesBackWithTheOfficesDocument(t *testing.T) {
	ctx := context.Background()

	const terms = "Монтажът на климатик в жилище струва 180 евро без данък добавена стойност.\n\n" +
		"Профилактиката на климатик се прави всяка пролет и струва 45 евро.\n\n" +
		"Всяка оферта на фирмата важи тридесет дни от датата на издаване.\n"

	for _, c := range []struct {
		name  string
		again string // what the document says when it is back
	}{{"renewed", terms}, {"republished", terms}, {"changed", "Монтажът на климатик в жилище струва 200 евро без данък добавена стойност.\n"}} {
		t.Run(c.name, func(t *testing.T) {
			w := newOfficeWorld(t)
			admin := w.start(3)
			b := w.brain()
			w.join(admin, b, "Maria", office.Member, false)
			b.ollama.BaseURL = "http://127.0.0.1:9" // no model server, whatever runs here
			b.Learner.Curator.Embedder = fixedEmbedder{}

			protect.OwnFolder(b.Root)
			learning.SetBrainRoot(b.Root)
			t.Cleanup(func() { protect.OwnFolder(""); learning.SetBrainRoot("") })

			publish := func(text string) string {
				t.Helper()

				e, err := admin.PublishToOffice(library.Document, written(t, filepath.Join(t.TempDir(), "Цени 2027.txt"), text))
				if err != nil {
					t.Fatal(err)
				}

				return e.ID
			}

			id := publish(terms)
			b.OfficeRound(ctx)

			path := filepath.Join(places.Office(b.Root), "Цени 2027.txt")
			source := "reading:" + learning.Portable(path)

			waiting := func() []store.Lesson {
				all, err := b.DB.LessonsByStatus(learning.StatusProposed, 100)
				if err != nil {
					t.Fatal(err)
				}

				return slices.DeleteFunc(all, func(l store.Lesson) bool { return l.Source != source })
			}

			read := func() {
				for range 30 {
					if !b.readingRound(ctx) {
						return
					}
				}
			}

			read()

			cards := waiting()
			if len(cards) < 2 {
				t.Fatalf("the document put %d lines on cards", len(cards))
			}

			// One agreed to as it is, one corrected, the rest wait.
			agreed, err := b.decideLesson(ctx, cards[0].ID, true, true)
			if err != nil {
				t.Fatal(err)
			}

			second, err := b.decideLesson(ctx, cards[1].ID, true, true)
			if err != nil {
				t.Fatal(err)
			}

			corrected, err := b.CorrectFact(ctx, second.FactID, "My own words about the second line.")
			if err != nil {
				t.Fatal(err)
			}

			if c.name == "renewed" {
				w.at(time.Date(2028, 3, 20, 12, 0, 0, 0, time.UTC))
			} else {
				w.at(w.clock().Add(time.Hour))

				if err := admin.RemoveFromOfficeLibrary(id); err != nil {
					t.Fatal(err)
				}
			}

			b.OfficeRound(ctx)

			if living(t, b, agreed.FactID) || living(t, b, corrected) || len(waiting()) != 0 {
				t.Errorf("gone: agreed %v, corrected %v, %d cards", living(t, b, agreed.FactID), living(t, b, corrected), len(waiting()))
			}

			if _, err := b.decideLesson(ctx, cards[len(cards)-1].ID, true, true); err == nil && len(cards) > 2 {
				t.Error("a card of a document that is gone could be accepted")
			}

			// A round while it is away changes nothing.
			b.readingRound(ctx)

			if c.name == "renewed" {
				key, err := licence.Issue(licence.Licence{V: 1, ID: "B-2028-0042", Kid: officeTestKid, Company: "Example Office Ltd", Seats: 3,
					From: "2028-01-01", Until: "2028-12-31", Edition: licence.Edition, Issued: "2028-01-01"}, w.issuer)
				if err != nil {
					t.Fatal(err)
				}

				if _, err := admin.SetOfficeLicence(key); err != nil {
					t.Fatal(err)
				}
			} else {
				w.at(w.clock().Add(time.Hour))
				publish(c.again)
			}

			b.OfficeRound(ctx)
			b.OfficeRound(ctx)
			soon(t, 10*time.Second, "what came back was not read", func() bool { return b.passageIdx.arrived.Load() == 0 && inTheIndex(t, b, path) })
			read()

			want := c.name != "changed"
			if living(t, b, agreed.FactID) != want || living(t, b, corrected) != want {
				t.Errorf("back: agreed %v, corrected %v, want %v", living(t, b, agreed.FactID), living(t, b, corrected), want)
			}

			for _, l := range waiting() {
				if want && (l.Content == cards[0].Content || l.Content == cards[1].Content) {
					t.Errorf("asked again: %q", l.Content)
				}
			}

			facts, _ := b.DB.FactsFromSource(source)
			for i, f := range facts {
				for _, g := range facts[:i] {
					if store.SameWording(f.Content, g.Content) {
						t.Errorf("believed twice: %q", f.Content)
					}
				}
			}
		})
	}
}
