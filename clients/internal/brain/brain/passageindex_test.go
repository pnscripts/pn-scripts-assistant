package brain

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/progress"
	"pn-scripts-assistant/internal/brain/protect"
)

/*
 * A stand-in Ollama with the model for meaning installed: one number per
 * topic, so a question in other words still comes close to its passage.
 */
func fakeMeaning(t *testing.T, installed bool) (*httptest.Server, *atomic.Int64) {
	t.Helper()

	var embeds atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			list := `{"models":[]}`
			if installed {
				list = `{"models":[{"name":"bge-m3:latest","size":1}]}`
			}

			_, _ = w.Write([]byte(list))

		case "/api/embeddings":
			var req struct {
				Model  string `json:"model"`
				Prompt string `json:"prompt"`
			}

			_ = json.NewDecoder(r.Body).Decode(&req)

			if req.Model != docindex.Model {
				http.Error(w, "wrong model "+req.Model, http.StatusBadRequest)

				return
			}

			embeds.Add(1)

			v := []float32{0, 0, 0.05}
			lower := strings.ToLower(req.Prompt)

			if strings.Contains(lower, "предизвестие") || strings.Contains(lower, "напускам") {
				v[0] = 1
			}

			if strings.Contains(lower, "филтър") {
				v[1] = 1
			}

			_ = json.NewEncoder(w).Encode(map[string]any{"embedding": v})

		default:
			http.NotFound(w, r)
		}
	}))

	t.Cleanup(srv.Close)

	return srv, &embeds
}

func learnedDocument(t *testing.T, b *Brain) string {
	t.Helper()

	folder := places.Knowledge(b.Root)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(folder, "naem.txt")

	text := "Договор за наем на жилище.\n\nНаемателят дава едномесечно писмено предизвестие, преди да напусне.\n\n" +
		"Депозитът се връща в срок от седем дни след предаването на ключовете.\n"

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

// The brain's own knowledge folder is indexed in a bite, embedded with the
// model for meaning, and a question in other words finds the passage with
// its file.
func TestTheBrainIndexesItsDocumentsAndFindsThemByMeaning(t *testing.T) {
	b := quietBrain(t)
	srv, embeds := fakeMeaning(t, true)
	b.ollama.BaseURL = srv.URL

	path := learnedDocument(t, b)

	if !b.indexPassages(context.Background()) {
		t.Fatal("the first bite did nothing")
	}

	if embeds.Load() == 0 {
		t.Fatal("nothing was embedded")
	}

	indexAll(t, b)

	if b.indexPassages(context.Background()) {
		t.Error("a bite worked on an unchanged folder")
	}

	out, err := b.SearchLearnedDocuments(context.Background(), "Кога казвам, че напускам?")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "searched by meaning and by words") || !strings.Contains(out, "предизвестие") ||
		!strings.Contains(out, `at "`+path+`"`) {
		t.Errorf("%s", out)
	}
}

// Without the model nothing is downloaded and words alone search, saying so.
func TestWithoutTheModelTheBrainSearchesByWords(t *testing.T) {
	b := quietBrain(t)
	srv, embeds := fakeMeaning(t, false)
	b.ollama.BaseURL = srv.URL

	learnedDocument(t, b)

	indexAll(t, b)

	out, _ := b.SearchLearnedDocuments(context.Background(), "Кога се връща депозитът?")

	if embeds.Load() != 0 || !strings.Contains(out, "by words only, because no model for meaning (bge-m3) is installed") ||
		!strings.Contains(out, "седем дни") {
		t.Errorf("%d embeddings:\n%s", embeds.Load(), out)
	}
}

// A typed question is shown the passage that comes close, with its file and
// number, and the answer lists it as a source with its place.
func TestATurnIsOfferedThePassageThatAnswersIt(t *testing.T) {
	b := quietBrain(t)
	srv, _ := fakeMeaning(t, true)
	b.ollama.BaseURL = srv.URL

	learnedDocument(t, b)
	indexAll(t, b)

	model := &citing{reply: "A month before [1]."}

	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
	b.Agent.Model = nil

	reply, err := b.Chat(context.Background(), ChatRequest{Message: "Кога казвам, че напускам?", Provider: "ollama"})
	if err != nil {
		t.Fatal(err)
	}

	shown := false

	for _, req := range model.seen {
		for _, m := range req.Messages {
			// Sharing no word with the question, the passage is shown from
			// its beginning, at most 300 characters.
			if strings.Contains(m.Content, `[1] "naem.txt", passage 1: Договор за наем на жилище. Наемателят дава едномесечно писмено предизвестие`) {
				shown = true
			}
		}
	}

	if !shown {
		for _, req := range model.seen {
			for _, m := range req.Messages {
				if strings.Contains(m.Content, "naem.txt") {
					t.Log(m.Content)
				}
			}
		}

		t.Error("the model was not offered the passage")
	}

	if len(reply.Sources) != 1 || !reply.Sources[0].Cited || reply.Sources[0].Title != "naem.txt" || reply.Sources[0].Passage != 1 {
		t.Errorf("sources %+v", reply.Sources)
	}

	// An unrelated question is offered nothing.
	model.seen = nil

	if _, err := b.Chat(context.Background(), ChatRequest{Message: "Колко е висок Мусала?", Provider: "ollama"}); err != nil {
		t.Fatal(err)
	}

	for _, req := range model.seen {
		for _, m := range req.Messages {
			if strings.Contains(m.Content, "naem.txt") {
				t.Errorf("offered with an unrelated question:\n%s", m.Content)
			}
		}
	}
}

// indexAll takes bites until there is nothing left to do (the knowledge
// folder holds the guides the program ships, too).
func indexAll(t *testing.T, b *Brain) {
	t.Helper()

	for range 200 {
		if !b.indexPassages(context.Background()) {
			return
		}
	}

	t.Fatal("the index was still working after 200 bites")
}

// A round with nothing to embed does not ask the model server whether the
// model is installed: at rest the index costs no request.
func TestARoundWithNothingToDoAsksTheModelServerNothing(t *testing.T) {
	b := quietBrain(t)

	var tags atomic.Int64

	meaning, _ := fakeMeaning(t, true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			tags.Add(1)
		}

		// Everything else as the stand-in with the model installed.
		resp, err := http.Post(meaning.URL+r.URL.Path, "application/json", r.Body)
		if r.Method == http.MethodGet {
			resp, err = http.Get(meaning.URL + r.URL.Path)
		}

		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)

			return
		}

		defer resp.Body.Close()

		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(srv.Close)

	b.ollama.BaseURL = srv.URL

	learnedDocument(t, b)
	indexAll(t, b)

	// The answer kept from before has run out.
	b.passageIdx.mu.Lock()
	b.passageIdx.checked = time.Time{}
	b.passageIdx.mu.Unlock()

	before := tags.Load()

	if b.indexPassages(context.Background()) {
		t.Fatal("a bite worked on an unchanged folder")
	}

	if tags.Load() != before {
		t.Errorf("a round with nothing to do asked the model server %d times", tags.Load()-before)
	}
}

// A document under a protected path (here one its owner added) is not read
// into the index, and one indexed before the rule is never offered or found.
func TestAProtectedDocumentIsNeitherIndexedNorFound(t *testing.T) {
	b := quietBrain(t)
	srv, _ := fakeMeaning(t, false)
	b.ollama.BaseURL = srv.URL

	before := protect.InForce()
	t.Cleanup(func() { protect.Use(before) })

	folder := t.TempDir()
	bank := filepath.Join(folder, "Banka")

	if err := os.MkdirAll(bank, 0o700); err != nil {
		t.Fatal(err)
	}

	secret := filepath.Join(bank, "smetki.txt")
	if err := os.WriteFile(secret, []byte("Паролата за онлайн банкирането и депозитът по сметката.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := places.Watch(b.Root, folder, "Документи", places.Documents); err != nil {
		t.Fatal(err)
	}

	indexAll(t, b)

	out, _ := b.SearchLearnedDocuments(context.Background(), "депозитът по сметката банкирането")
	if !strings.Contains(out, "smetki.txt") {
		t.Fatalf("the document was not indexed before the rule; the test proves nothing:\n%s", out)
	}

	protect.Use(protect.Choices{Extra: []string{"banka"}})

	out, _ = b.SearchLearnedDocuments(context.Background(), "депозитът по сметката банкирането")
	if strings.Contains(out, "smetki.txt") || strings.Contains(out, "Паролата") {
		t.Errorf("a protected document was found:\n%s", out)
	}

	if offered := b.offerPassages(context.Background(), "депозитът по сметката банкирането", false); len(offered) != 0 {
		t.Errorf("a protected document was offered: %+v", offered)
	}

	indexAll(t, b)

	docs, _ := b.DB.IndexedDocuments(docindex.Model)
	for _, d := range docs {
		if d.Path == secret {
			t.Errorf("a protected document is still in the index")
		}
	}
}

// In the brain's own knowledge folder a file its owner protected by name is
// kept out too: the folder is exempt from the rule for the brain's folder,
// not from his own rules.
func TestTheOwnersRulesHoldInTheKnowledgeFolder(t *testing.T) {
	b := quietBrain(t)
	srv, _ := fakeMeaning(t, false)
	b.ollama.BaseURL = srv.URL

	before := protect.InForce()
	t.Cleanup(func() { protect.Use(before) })

	protect.OwnFolder(b.Root)
	t.Cleanup(func() { protect.OwnFolder("") })

	path := learnedDocument(t, b)

	protect.Use(protect.Choices{Extra: []string{"naem.txt"}})

	if !b.hiddenPassage(path) {
		t.Error("a file of the knowledge folder its owner protected is not kept out")
	}

	if b.hiddenPassage(filepath.Join(places.Knowledge(b.Root), "drug.txt")) {
		t.Error("the knowledge folder is kept out as a whole")
	}
}

// A round that found passages to embed and no model ends with the brain
// idle, not saying for ever that it is reading documents.
func TestARoundWithoutTheModelLeavesTheBrainIdle(t *testing.T) {
	b := quietBrain(t)
	srv, _ := fakeMeaning(t, false)
	b.ollama.BaseURL = srv.URL

	learnedDocument(t, b)
	indexAll(t, b)

	// Passages wait for a model that is not there; the next round says so
	// and must clear it.
	b.passageIdx.mu.Lock()
	b.passageIdx.checked = time.Time{}
	b.passageIdx.mu.Unlock()

	b.indexPassages(context.Background())

	if now := progress.Now(); now.Busy {
		progress.BackgroundDone()
		t.Errorf("left on the screen: %+v", now)
	}
}

// A model removed while the brain still believes it installed (Ollama
// answers 404) sets no passage aside: once it is back they are embedded.
func TestAModelThatWentAwaySetsNoPassageAside(t *testing.T) {
	b := quietBrain(t)
	meaning, _ := fakeMeaning(t, true)

	var gone atomic.Bool

	gone.Store(true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/embeddings" && gone.Load() {
			http.Error(w, `{"error":"model \"bge-m3\" not found, try pulling it first"}`, http.StatusNotFound)

			return
		}

		resp, err := http.Post(meaning.URL+r.URL.Path, "application/json", r.Body)
		if r.Method == http.MethodGet {
			resp, err = http.Get(meaning.URL + r.URL.Path)
		}

		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)

			return
		}

		defer resp.Body.Close()

		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(srv.Close)

	b.ollama.BaseURL = srv.URL

	learnedDocument(t, b)
	indexAll(t, b)

	gone.Store(false)

	b.passageIdx.mu.Lock()
	b.passageIdx.checked = time.Time{}
	b.passageIdx.mu.Unlock()

	indexAll(t, b)

	if left, _ := b.DB.CountPassagesToEmbed(docindex.Model); left != 0 {
		t.Errorf("%d passages left unembedded after the model came back", left)
	}

	docs, _ := b.DB.IndexedDocuments(docindex.Model)
	for _, d := range docs {
		if d.Embedded != d.Passages {
			t.Errorf("%s: %d of %d embedded", filepath.Base(d.Path), d.Embedded, d.Passages)
		}
	}
}
