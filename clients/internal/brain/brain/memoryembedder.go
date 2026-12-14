package brain

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"

	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/modeldefaults"
	"pn-scripts-assistant/internal/preflight"
)

/*
 * memoryModel is the model this brain's memory is asked with: the one that
 * made its vectors.
 *
 * A question is compared with every remembered thing at once, and vectors
 * of two models are not comparable: the result would be a ranking by which
 * model happened to write each row, and nothing would look wrong.
 *
 * The store writes the model down, and once there are vectors the store is
 * believed over the settings: a line changed by hand, a variable in the
 * environment or a new default cannot make the memory be asked with
 * another model. Only working every vector out again (ReEmbed) moves the
 * name.
 *
 * Two cases where the name written down is not the last word:
 *
 * Nothing is remembered yet. The name protects vectors, and where there
 * are none the settings are followed and written down in its place.
 *
 * There are vectors and no name: a brain from before 1.6 at its first
 * start, or one made by a build of 1.6 from before the name was kept. The
 * vectors say only how long they are. Where the settings name a model
 * whose length is known and is not theirs, they cannot have made them, and
 * the model of this program's own that writes that length is taken: an
 * old memory of 768 numbers stays with nomic-embed-text whatever the
 * default has become. A model this program knows nothing of is believed.
 *
 * Whatever is settled here is also what the pages that list this
 * computer's parts ask for (preflight.RememberWith): they were told the
 * settings' name before the store could be opened.
 */
func memoryModel(db *store.DB, named string, log *slog.Logger) string {
	named = strings.TrimSpace(named)

	if db == nil {
		return named
	}

	made, err := db.MemoryEmbedder()
	if err != nil {
		log.Warn("could not read which model the memory was made by; the settings are believed", "error", err)

		return named
	}

	vectors, length, err := db.MemoryVectors()
	if err != nil {
		log.Warn("could not count the memory's vectors; the settings are believed", "error", err)

		return named
	}

	write := func(model string) {
		if model == "" || model == made {
			return
		}

		if err := db.SetMemoryEmbedder(model); err != nil {
			log.Warn("could not write down which model the memory is made by", "model", model, "error", err)
		}
	}

	switch {
	case vectors == 0:
		write(named)
		preflight.RememberWith(named)

		return named

	case made != "":
		if made != named {
			log.Warn("the settings name another model for memory than the one that made it; the memory's own model stays in use until every memory is worked out again",
				"settings", named, "memory", made)
		}

		preflight.RememberWith(made)

		return made
	}

	maker := named

	if theirs := modeldefaults.VectorLength(named); theirs != 0 && theirs != length {
		if known := modeldefaults.EmbedderOfLength(length); known != "" {
			log.Warn("the settings name a model for memory that cannot have made it; the model that writes vectors of this length stays in use",
				"settings", named, "its vectors", theirs, "the memory's", length, "memory", known)

			maker = known
		}
	}

	write(maker)
	preflight.RememberWith(maker)

	return maker
}

/*
 * memoryOfNow embeds with the model the brain asks its memory with at this
 * moment.
 *
 * Learning and corrections were handed the embedder of the day the brain
 * started, and kept it: after the providers were rebuilt (any change of a
 * model setting) or the memory was worked out again with another model,
 * they went on asking the old one.
 */
type memoryOfNow struct{ b *Brain }

func (m memoryOfNow) Embed(ctx context.Context, text string) ([]float32, error) {
	m.b.mu.Lock()
	ollama := m.b.ollama
	m.b.mu.Unlock()

	if ollama == nil {
		return nil, errors.New("there is no local provider to embed with")
	}

	return ollama.Embed(ctx, text)
}

// EmbedModel names the model asked at this moment.
func (m memoryOfNow) EmbedModel() string {
	m.b.mu.Lock()
	ollama := m.b.ollama
	m.b.mu.Unlock()

	if ollama == nil {
		return ""
	}

	return ollama.EmbedModel()
}

/*
 * holdTheMemory is taken by whatever asks for a vector in order to store
 * it in the memory, from before the question until the vector is stored;
 * the function it returns lets go. Any number may hold it at once. A
 * change of the memory's model waits for all of them (changeTheMemory), so
 * no vector of the old model is stored after the new ones.
 */
func (b *Brain) holdTheMemory() func() {
	b.remembering.RLock()

	return b.remembering.RUnlock
}

/*
 * changeTheMemory stores the new vectors and the name of the model that
 * made them, and makes that model the one asked, while nothing else is
 * being embedded for the memory.
 *
 * The provider is replaced and not changed in place: one that is in the
 * middle of a question goes on being read by it.
 */
func (b *Brain) changeTheMemory(model string, vectors map[int64][]float32) error {
	b.remembering.Lock()
	defer b.remembering.Unlock()

	if err := b.DB.ReplaceEmbeddings(model, vectors); err != nil {
		return err
	}

	/*
	 * Written down in the settings as well (1.6.0): before, only the next
	 * save of some other setting wrote it. The store names the model too,
	 * and is the one believed at the next start.
	 */
	if _, err := b.ChangeConfigForThisRun(func(cfg *config.Config) { cfg.EmbedModel = model }); err != nil {
		b.Log.Warn("memories re-indexed and in use, but the model could not be written down", "model", model, "error", err)
	}

	b.askTheMemoryWith(model)

	return nil
}

// askTheMemoryWith makes model the one the memory is asked with from here
// on. Called with remembering held alone.
func (b *Brain) askTheMemoryWith(model string) {
	b.mu.Lock()
	cfg := b.Cfg
	mode := b.Router.Mode()
	b.mu.Unlock()

	// A copy of the connection in use, so what the program has learned of
	// this computer stays: how large a window a model may be given, and
	// which window each model was last asked with.
	b.mu.Lock()
	ollama := b.ollama.RememberingWith(model)
	b.mu.Unlock()

	router := llm.NewRouter(mode, cfg.DefaultProvider, providersFor(cfg, ollama)...)

	b.mu.Lock()
	b.ollama = ollama
	b.Router = router
	b.mu.Unlock()

	preflight.RememberWith(model)
}
