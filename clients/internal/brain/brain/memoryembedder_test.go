package brain

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/modeldefaults"
	"pn-scripts-assistant/internal/preflight"
)

// embedStandIn answers /api/embed and says which models were asked; it
// refuses once failAt questions have been answered (0: never).
type embedStandIn struct {
	mu     sync.Mutex
	asked  []string
	failAt int
	server *httptest.Server

	// before is called ahead of each answer with how many were asked.
	before func(n int)
}

func newEmbedStandIn(t *testing.T) *embedStandIn {
	t.Helper()

	s := &embedStandIn{}

	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}

		_ = json.NewDecoder(r.Body).Decode(&body)

		s.mu.Lock()
		s.asked = append(s.asked, body.Model)
		n, failAt, before := len(s.asked), s.failAt, s.before
		s.mu.Unlock()

		if before != nil {
			before(n)
		}

		if failAt > 0 && n >= failAt {
			http.Error(w, `{"error":"the model went away"}`, http.StatusInternalServerError)

			return
		}

		// A vector that says which model made it: its first number.
		first := 1.0
		if body.Model == "another-model" {
			first = -1.0
		}

		fmt.Fprintf(w, `{"embeddings":[[%v,0.5,0.25]],"embedding":[%v,0.5,0.25]}`, first, first)
	}))

	t.Cleanup(s.server.Close)

	return s
}

func (s *embedStandIn) models() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string{}, s.asked...)
}

func brainWith(t *testing.T, root string, cfg config.Config) *Brain {
	t.Helper()

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	return New(db, cfg, root, filepath.Join(root, "brain.sqlite"), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

/*
 * A brain from before 1.6 goes on remembering with the model that made its
 * memory, and the store writes that model down at the first start.
 */
func TestABrainFromBeforeKeepsTheModelItsMemoryWasMadeBy(t *testing.T) {
	root := t.TempDir()

	cfg := config.Default()
	cfg.EmbedModel = config.EmbedModelBefore16

	b := brainWith(t, root, cfg)

	if got := b.ollama.EmbedName; got != config.EmbedModelBefore16 {
		t.Errorf("it embeds with %q", got)
	}

	if made, err := b.DB.MemoryEmbedder(); err != nil || made != config.EmbedModelBefore16 {
		t.Errorf("the store names %q: %v", made, err)
	}

	if got := b.Settings().EmbedModel; got != config.EmbedModelBefore16 {
		t.Errorf("the settings name %q", got)
	}
}

/*
 * Where the settings name another model than the one that made the memory
 * (a line changed by hand, a variable in the environment, a new default),
 * the question is still embedded by the memory's model: vectors of two
 * models are never compared. Only re-indexing changes the model.
 */
func TestTheMemorysOwnModelIsAskedWhateverTheSettingsName(t *testing.T) {
	standIn := newEmbedStandIn(t)
	root := t.TempDir()

	cfg := config.Default()
	cfg.OllamaURL = standIn.server.URL
	cfg.EmbedModel = "first-model"

	first := brainWith(t, root, cfg)

	if _, err := first.DB.AddFact("note", "the office is on Lipa street", []float32{1, 0.5, 0.25}); err != nil {
		t.Fatal(err)
	}

	first.DB.Close()

	cfg.EmbedModel = "another-model"

	second := brainWith(t, root, cfg)

	if found := second.Search(context.Background(), "where is the office", 5); len(found) != 1 {
		t.Errorf("%d things recalled", len(found))
	}

	for _, model := range standIn.models() {
		if model != "first-model" {
			t.Errorf("the question was embedded by %q, the memory was made by first-model", model)
		}
	}

	if len(standIn.models()) == 0 {
		t.Error("nothing was embedded at all")
	}

	if got := second.Settings().EmbedModel; got != "first-model" {
		t.Errorf("the settings in use name %q", got)
	}

	if made, _ := second.DB.MemoryEmbedder(); made != "first-model" {
		t.Errorf("the store names %q", made)
	}
}

/*
 * Re-indexing that stops half way changes nothing: every vector and the
 * name are as they were, and the old model is still the one asked.
 */
func TestReindexingThatStopsHalfWayChangesNothing(t *testing.T) {
	standIn := newEmbedStandIn(t)
	root := t.TempDir()

	cfg := config.Default()
	cfg.OllamaURL = standIn.server.URL
	cfg.EmbedModel = "first-model"

	b := brainWith(t, root, cfg)

	for _, text := range []string{"one", "two", "three"} {
		if _, err := b.DB.AddFact("note", text, []float32{1, 0.5, 0.25}); err != nil {
			t.Fatal(err)
		}
	}

	standIn.mu.Lock()
	standIn.failAt = 2
	standIn.mu.Unlock()

	if _, err := b.ReEmbed(context.Background(), "another-model", nil); err == nil {
		t.Fatal("re-indexing said it worked though the model went away")
	}

	if made, _ := b.DB.MemoryEmbedder(); made != "first-model" {
		t.Errorf("the store names %q after a failed re-indexing", made)
	}

	if got := b.ollama.EmbedName; got != "first-model" {
		t.Errorf("it embeds with %q after a failed re-indexing", got)
	}

	// another-model writes -1 first; nothing of it may be in the store.
	if found, err := b.DB.Search([]float32{1, 0.5, 0.25}, 10, 0.99); err != nil || len(found) != 3 {
		t.Errorf("%d of 3 facts still carry the first model's vector: %v", len(found), err)
	}

	standIn.mu.Lock()
	standIn.failAt = 0
	standIn.mu.Unlock()

	n, err := b.ReEmbed(context.Background(), "another-model", nil)
	if err != nil || n != 3 {
		t.Fatalf("re-indexed %d: %v", n, err)
	}

	if made, _ := b.DB.MemoryEmbedder(); made != "another-model" {
		t.Errorf("the store names %q after re-indexing", made)
	}

	if found, err := b.DB.Search([]float32{-1, 0.5, 0.25}, 10, 0.99); err != nil || len(found) != 3 {
		t.Errorf("%d of 3 facts carry the new model's vector: %v", len(found), err)
	}

	if got := b.Settings().EmbedModel; got != "another-model" {
		t.Errorf("the settings name %q after re-indexing", got)
	}
}

/*
 * Re-indexing leaves no vector of the old model behind: not on a fact that
 * was retired and is restored afterwards, and not on one learned while the
 * new vectors were being worked out.
 */
func TestReindexingReachesWhatWasRetiredAndWhatWasLearnedMeanwhile(t *testing.T) {
	standIn := newEmbedStandIn(t)
	root := t.TempDir()

	cfg := config.Default()
	cfg.OllamaURL = standIn.server.URL
	cfg.EmbedModel = "first-model"

	b := brainWith(t, root, cfg)

	old := []float32{1, 0.5, 0.25}

	for _, text := range []string{"one", "two"} {
		if _, err := b.DB.AddFact("note", text, old); err != nil {
			t.Fatal(err)
		}
	}

	retired, err := b.DB.AddFact("note", "three, said to be wrong", old)
	if err != nil {
		t.Fatal(err)
	}

	if err := b.DB.Retire(retired, "said to be wrong"); err != nil {
		t.Fatal(err)
	}

	// While the second vector is being worked out, something is learned
	// with the model still in use.
	var once sync.Once

	standIn.mu.Lock()
	standIn.before = func(n int) {
		if n == 2 {
			once.Do(func() {
				if _, err := b.DB.AddFact("note", "four, learned meanwhile", old); err != nil {
					t.Error(err)
				}
			})
		}
	}
	standIn.mu.Unlock()

	n, err := b.ReEmbed(context.Background(), "another-model", nil)
	if err != nil {
		t.Fatal(err)
	}

	if n != 4 {
		t.Errorf("%d facts were given a new vector, of 4 that carry one", n)
	}

	if err := b.DB.Restore(retired); err != nil {
		t.Fatal(err)
	}

	// another-model writes -1 first, first-model 1.
	if found, err := b.DB.Search([]float32{-1, 0.5, 0.25}, 10, 0.99); err != nil || len(found) != 4 {
		t.Errorf("%d of 4 facts carry the new model's vector: %v", len(found), err)
	}

	if found, err := b.DB.Search(old, 10, 0.99); err != nil || len(found) != 0 {
		t.Errorf("%d facts still carry a vector of the old model: %v", len(found), err)
	}

	for _, model := range standIn.models() {
		if model != "another-model" {
			t.Errorf("%q was asked during re-indexing", model)
		}
	}
}

/*
 * A memory nobody wrote a name for is asked with the model that can have
 * made it, not with whatever the settings name today.
 *
 * A brain made by a build of 1.6 before the store wrote the name down has
 * vectors of nomic-embed-text (768 numbers) and settings that, with no
 * line of their own, now say bge-m3 (1,024). Believed, the settings would
 * have every old memory skipped at recall as the wrong length, new ones
 * written beside them by another model, and 1.2 GB fetched for it.
 */
func TestAMemoryWithNoNameIsAskedWithTheModelThatCanHaveMadeIt(t *testing.T) {
	root := t.TempDir()

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := db.AddFact("note", "the office is on Lipa street", make([]float32, 768)); err != nil {
		t.Fatal(err)
	}

	db.Close()

	cfg := config.Default()
	cfg.EmbedModel = modeldefaults.DocumentEmbedder

	b := brainWith(t, root, cfg)

	if got := b.ollama.EmbedName; got != modeldefaults.EmbedderBefore16 {
		t.Errorf("a memory of 768 numbers is asked with %q", got)
	}

	if made, err := b.DB.MemoryEmbedder(); err != nil || made != modeldefaults.EmbedderBefore16 {
		t.Errorf("the store names %q: %v", made, err)
	}

	if got := b.Settings().EmbedModel; got != modeldefaults.EmbedderBefore16 {
		t.Errorf("the settings in use name %q, so that one would be fetched", got)
	}
}

// The other way round too: vectors of 1,024 numbers and settings that
// name the older model.
func TestAMemoryOfTheNewLengthIsNotAskedWithTheOlderModel(t *testing.T) {
	root := t.TempDir()

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := db.AddFact("note", "the office is on Lipa street", make([]float32, 1024)); err != nil {
		t.Fatal(err)
	}

	db.Close()

	cfg := config.Default()
	cfg.EmbedModel = modeldefaults.EmbedderBefore16

	b := brainWith(t, root, cfg)

	if got := b.ollama.EmbedName; got != modeldefaults.DocumentEmbedder {
		t.Errorf("a memory of 1,024 numbers is asked with %q", got)
	}
}

// A model this program knows nothing of is believed, as it always was:
// there is nothing to tell it by.
func TestAMemoryWithNoNameAndAModelNotKnownBelievesTheSettings(t *testing.T) {
	root := t.TempDir()

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := db.AddFact("note", "the office is on Lipa street", make([]float32, 768)); err != nil {
		t.Fatal(err)
	}

	db.Close()

	cfg := config.Default()
	cfg.EmbedModel = "somebody-elses-embedder"

	if got := brainWith(t, root, cfg).ollama.EmbedName; got != "somebody-elses-embedder" {
		t.Errorf("asked with %q", got)
	}
}

/*
 * A memory with nothing in it follows the settings.
 *
 * The name written down protects vectors. Where there are none it protects
 * nothing, and holding to it meant a new brain was tied for good to the
 * model named on the day it first started: a line in the settings naming
 * another was ignored, with only a line in the log to say so.
 */
func TestAnEmptyMemoryFollowsTheSettings(t *testing.T) {
	root := t.TempDir()

	cfg := config.Default()
	cfg.EmbedModel = "first-model"

	first := brainWith(t, root, cfg)
	first.DB.Close()

	cfg.EmbedModel = "another-model"

	second := brainWith(t, root, cfg)

	if got := second.ollama.EmbedName; got != "another-model" {
		t.Errorf("nothing is remembered yet and it embeds with %q; the settings name another-model", got)
	}

	if made, _ := second.DB.MemoryEmbedder(); made != "another-model" {
		t.Errorf("the store names %q", made)
	}
}

/*
 * What is learned after the memory changed its model is embedded by the
 * new one.
 *
 * Learning and corrections kept the embedder they were given when the
 * brain started. After the memory was worked out again with another model
 * (and after any settings change that rebuilt the providers) they went on
 * asking the old one, and wrote its vectors beside the new ones.
 */
func TestWhatIsLearnedAfterTheMemoryChangedIsEmbeddedByTheNewModel(t *testing.T) {
	standIn := newEmbedStandIn(t)
	root := t.TempDir()

	cfg := config.Default()
	cfg.OllamaURL = standIn.server.URL
	cfg.EmbedModel = "first-model"

	b := brainWith(t, root, cfg)

	id, err := b.DB.AddFact("note", "the office is on Lipa street", []float32{1, 0.5, 0.25})
	if err != nil {
		t.Fatal(err)
	}

	b.ReloadProviders()

	if _, err := b.ReEmbed(context.Background(), "another-model", nil); err != nil {
		t.Fatal(err)
	}

	before := len(standIn.models())

	if _, err := b.CorrectFact(context.Background(), id, "the office is on Dub street"); err != nil {
		t.Fatal(err)
	}

	asked := standIn.models()[before:]
	if len(asked) == 0 {
		t.Fatal("the correction was not embedded at all")
	}

	for _, model := range asked {
		if model != "another-model" {
			t.Errorf("the correction was embedded by %q; the memory is made by another-model", model)
		}
	}

	if found, err := b.DB.Search([]float32{1, 0.5, 0.25}, 10, 0.99); err != nil || len(found) != 0 {
		t.Errorf("%d facts in use carry a vector of the old model: %v", len(found), err)
	}

	// And a change of the providers alone does not move the memory's
	// model either way.
	b.ReloadProviders()

	if got := b.ollama.EmbedModel(); got != "another-model" {
		t.Errorf("after the providers were rebuilt the memory is asked with %q", got)
	}
}

/*
 * Something being learned while the memory changes its model does not land
 * beside the new vectors with a vector of the old model.
 *
 * A correction asks the old model for its vector, and stores it when the
 * answer comes. Where the change of model finished in between, the store
 * held one vector of the old model among the new ones, and nothing said
 * so. The change now waits for what is being stored, and takes it along.
 */
func TestSomethingLearnedDuringTheChangeDoesNotKeepTheOldModelsVector(t *testing.T) {
	standIn := newEmbedStandIn(t)
	root := t.TempDir()

	cfg := config.Default()
	cfg.OllamaURL = standIn.server.URL
	cfg.EmbedModel = "first-model"

	b := brainWith(t, root, cfg)

	old := []float32{1, 0.5, 0.25}

	var ids []int64

	for _, text := range []string{"one", "two"} {
		id, err := b.DB.AddFact("note", text, old)
		if err != nil {
			t.Fatal(err)
		}

		ids = append(ids, id)
	}

	// The first question (the correction's, to the old model) is held
	// until the change of model is over, or has plainly stopped to wait.
	asking := make(chan struct{})
	changed := make(chan struct{})

	var once sync.Once

	standIn.mu.Lock()
	standIn.before = func(n int) {
		if n == 1 {
			once.Do(func() {
				close(asking)

				select {
				case <-changed:
				case <-time.After(1500 * time.Millisecond):
				}
			})
		}
	}
	standIn.mu.Unlock()

	corrected := make(chan error, 1)

	go func() {
		_, err := b.CorrectFact(context.Background(), ids[0], "one, said better")
		corrected <- err
	}()

	<-asking

	reindexed := make(chan error, 1)

	go func() {
		_, err := b.ReEmbed(context.Background(), "another-model", nil)
		close(changed)
		reindexed <- err
	}()

	if err := <-corrected; err != nil {
		t.Fatal(err)
	}

	if err := <-reindexed; err != nil {
		t.Fatal(err)
	}

	if found, err := b.DB.Search(old, 10, 0.99); err != nil || len(found) != 0 {
		t.Errorf("%d facts in use carry a vector of the old model after the change: %v", len(found), err)
	}

	if found, err := b.DB.Search([]float32{-1, 0.5, 0.25}, 10, 0.99); err != nil || len(found) != 2 {
		t.Errorf("%d of the 2 facts in use carry the new model's vector: %v", len(found), err)
	}
}

/*
 * A path repaired while the memory changes its model is embedded by the
 * new model.
 *
 * The repair took its embedder first and held the memory still afterwards.
 * A change of model that finished between the two left it storing vectors
 * of the old model beside the new ones. The test stands where the change
 * stands: it holds the memory alone, lets the repair begin, makes the
 * other model the one asked, and lets go.
 */
func TestARepairedPathIsNotEmbeddedByTheModelOfBeforeTheChange(t *testing.T) {
	standIn := newEmbedStandIn(t)
	root := t.TempDir()

	cfg := config.Default()
	cfg.OllamaURL = standIn.server.URL
	cfg.EmbedModel = "first-model"

	b := brainWith(t, root, cfg)

	if _, err := b.DB.AddFact("note", "the plan is in /old/disk/plan.txt", []float32{1, 0.5, 0.25}); err != nil {
		t.Fatal(err)
	}

	b.remembering.Lock()

	repaired := make(chan error, 1)

	go func() {
		_, _, err := b.RepairJourney(context.Background(), Journey{OldPrefix: "/old/disk", NewPrefix: "/new/disk"})
		repaired <- err
	}()

	// Long enough for the repair to have rewritten the text and to be
	// waiting for the memory.
	time.Sleep(500 * time.Millisecond)

	b.askTheMemoryWith("another-model")
	b.remembering.Unlock()

	if err := <-repaired; err != nil {
		t.Fatal(err)
	}

	asked := standIn.models()
	if len(asked) == 0 {
		t.Fatal("the repaired memory was not embedded at all")
	}

	for _, model := range asked {
		if model != "another-model" {
			t.Errorf("the repaired memory was embedded by %q after the memory had gone over to another-model", model)
		}
	}
}

/*
 * A change of the memory's model keeps what the program knows of the
 * model that answers: how large a window this computer may give it.
 *
 * The change made a new connection to Ollama from the settings alone, and
 * the most a model may read fell back to the largest there is, whatever
 * the memory of the computer.
 */
func TestAChangeOfTheMemorysModelKeepsTheWindowTheComputerAllows(t *testing.T) {
	standIn := newEmbedStandIn(t)
	root := t.TempDir()

	cfg := config.Default()
	cfg.OllamaURL = standIn.server.URL
	cfg.EmbedModel = "first-model"

	b := brainWith(t, root, cfg)

	if _, err := b.DB.AddFact("note", "one", []float32{1, 0.5, 0.25}); err != nil {
		t.Fatal(err)
	}

	b.ollama.MostRoom = 8192
	b.ollama.KeepAlive = "7m"

	if _, err := b.ReEmbed(context.Background(), "another-model", nil); err != nil {
		t.Fatal(err)
	}

	if got := b.ollama.MostRoom; got != 8192 {
		t.Errorf("after the change a model may read %d tokens; this computer allows 8192", got)
	}

	if got := b.ollama.KeepAlive; got != "7m" {
		t.Errorf("after the change models are kept for %q", got)
	}

	if got := b.ollama.EmbedModel(); got != "another-model" {
		t.Errorf("the memory is asked with %q", got)
	}
}

/*
 * The pages that list what this computer has ask for the model this
 * brain's memory was made by.
 *
 * They were told the settings' name before the brain was opened, and not
 * again: a brain whose memory was made by another model than its settings
 * name was shown the settings' model as missing, with a button that
 * downloads it.
 */
func TestThePartsAskForTheModelTheMemoryWasMadeBy(t *testing.T) {
	t.Cleanup(func() { preflight.RememberWith("") })

	asksFor := func() string {
		for _, r := range preflight.Requirements() {
			if r.Name == "Embedding model" {
				if cmd := r.InstallCmd(); len(cmd) == 3 {
					return cmd[2]
				}
			}
		}

		return ""
	}

	standIn := newEmbedStandIn(t)
	root := t.TempDir()

	cfg := config.Default()
	cfg.OllamaURL = standIn.server.URL
	cfg.EmbedModel = "first-model"

	first := brainWith(t, root, cfg)

	if _, err := first.DB.AddFact("note", "one", []float32{1, 0.5, 0.25}); err != nil {
		t.Fatal(err)
	}

	first.DB.Close()

	// The settings come to name another model; the memory stays with its own.
	cfg.EmbedModel = "another-model"
	preflight.RememberWith(cfg.EmbedModel)

	second := brainWith(t, root, cfg)

	if got := asksFor(); got != "first-model" {
		t.Errorf("the parts ask for %q; the memory was made by first-model", got)
	}

	if _, err := second.ReEmbed(context.Background(), "another-model", nil); err != nil {
		t.Fatal(err)
	}

	if got := asksFor(); got != "another-model" {
		t.Errorf("after the memory went over to another-model the parts ask for %q", got)
	}
}
