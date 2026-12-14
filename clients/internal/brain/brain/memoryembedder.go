package brain

import (
	"log/slog"
	"strings"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * memoryModel is the model this brain's memory is asked with: the one that
 * made its vectors.
 *
 * A question is compared with every remembered thing at once, and vectors
 * of two models are not comparable: the result would be a ranking by which
 * model happened to write each row, and nothing would look wrong. The
 * vectors themselves say only how long they are, so two models of the same
 * length could not be told apart at all.
 *
 * The store writes the model down the first time a brain starts on 1.6
 * (for a brain from before, that is the model its settings name, which is
 * the one that made its memory). After that the store is believed over the
 * settings: a line changed by hand, a variable in the environment or a new
 * default cannot make the memory be asked with another model. Only
 * re-indexing every memory (ReEmbed) moves the name.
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

	if made == "" {
		if named != "" {
			if err := db.SetMemoryEmbedder(named); err != nil {
				log.Warn("could not write down which model the memory is made by", "model", named, "error", err)
			}
		}

		return named
	}

	if made != named {
		log.Warn("the settings name another model for memory than the one that made it; the memory's own model stays in use until the memories are re-indexed",
			"settings", named, "memory", made)
	}

	return made
}
