package modeldefaults_test

import (
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/modeldefaults"
	"pn-scripts-assistant/internal/preflight"
)

const gib = 1 << 30

// One computer of each class, as setup sees it and as the running program
// sees it.
var computers = []struct {
	class modeldefaults.Class
	setup preflight.Hardware
	run   models.Power
}{
	{modeldefaults.Tiny, preflight.Hardware{RAMGB: 7}, models.Power{Cores: 4, RAMBytes: 7*gib + gib/2}},
	{modeldefaults.Small, preflight.Hardware{RAMGB: 8}, models.Power{Cores: 4, RAMBytes: 8 * gib}},
	{modeldefaults.Small, preflight.Hardware{RAMGB: 15}, models.Power{Cores: 8, RAMBytes: 15*gib + gib/2}},
	{modeldefaults.Capable, preflight.Hardware{RAMGB: 31}, models.Power{Cores: 4, RAMBytes: 31 * gib}},
	{modeldefaults.Generous, preflight.Hardware{RAMGB: 32, HasGPU: true},
		models.Power{Cores: 8, RAMBytes: 32 * gib, VRAMBytes: 8 * gib, Accelerated: true}},
}

/*
 * Every place that names a default model names the table's.
 *
 * Before 1.6 the settings began with one model, setup recommended another
 * for the same computer, setup downloaded a third for memory whatever the
 * documents were embedded with, and the running program led with a fourth.
 * Each was right when it was written. This holds them to one table
 * (docs/decisions/0012-default-models-for-1.6.md has the measurements).
 */
func TestEveryPlaceNamesTheTablesModel(t *testing.T) {
	for _, c := range computers {
		want := modeldefaults.For(c.class)

		if want.Chat == "" || want.Embedder == "" || want.ChatSize == "" || want.EmbedderSize == "" || want.Speed == "" {
			t.Fatalf("the table has no whole row for a %s computer: %+v", c.class, want)
		}

		// Setup and the running program put one computer in one class.
		if got := modeldefaults.ClassOf(c.setup.RAMGB, c.setup.HasGPU); got != c.class {
			t.Errorf("setup takes %d GB (card %v) for %s, want %s", c.setup.RAMGB, c.setup.HasGPU, got, c.class)
		}

		if got := c.run.Class(); got != c.class {
			t.Errorf("the running program takes %s for %s, want %s", c.run.Describe(), got, c.class)
		}

		// What setup recommends and says of it.
		rec := preflight.RecommendModel(c.setup)
		if rec.Model != want.Chat || rec.SizeNote != want.ChatSize || rec.SpeedNote != want.Speed {
			t.Errorf("%s: setup recommends %+v; the table says %s, %s, %q", c.class, rec, want.Chat, want.ChatSize, want.Speed)
		}

		// What setup downloads for memory.
		if model, size := preflight.RecommendMemoryModel(c.setup); model != want.Embedder || size != want.EmbedderSize {
			t.Errorf("%s: setup's memory model is %s (%s); the table says %s (%s)", c.class, model, size, want.Embedder, want.EmbedderSize)
		}

		// The list setup shows marks that one, once, and says the same size.
		marked := 0

		for _, o := range preflight.ModelOptions(c.setup) {
			if !o.Recommended {
				continue
			}

			marked++

			if o.Model != want.Chat || o.SizeNote != want.ChatSize {
				t.Errorf("%s: setup's list marks %s (%s); the table says %s (%s)", c.class, o.Model, o.SizeNote, want.Chat, want.ChatSize)
			}

			if !o.Fits {
				t.Errorf("%s: the recommended model is said not to fit this computer", c.class)
			}
		}

		if marked != 1 {
			t.Errorf("%s: setup's list marks %d models as recommended", c.class, marked)
		}

		// What the running program prefers. With a card the tier's own
		// order stands (no such computer was measured for 1.6), and the
		// table's model is held to be one it can pick.
		tier, _, _ := llm.ForMachine(string(c.run.Tier()))
		order := c.run.WorkOrder(tier)

		if !c.run.Accelerated {
			if len(order) == 0 || order[0] != want.Chat {
				t.Errorf("%s: the running program leads with %v; the table says %s", c.class, order, want.Chat)
			}

			if got := llm.PickFor(order, []string{"qwen2.5-coder:7b", "llama3.2:3b", "qwen3:8b", "qwen3:4b", "llama3.2:1b", want.Chat}); got != want.Chat {
				t.Errorf("%s: with every candidate installed it answers with %s; the table says %s", c.class, got, want.Chat)
			}
		}

		if got := llm.PickFor(order, []string{want.Chat, want.Embedder}); got != want.Chat {
			t.Errorf("%s: with only the table's models installed the program picks %q", c.class, got)
		}

		if len(order) != len(unique(order)) {
			t.Errorf("%s: the order names a model twice: %v", c.class, order)
		}
	}
}

func unique(names []string) []string {
	seen := map[string]bool{}

	var out []string

	for _, name := range names {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}

	return out
}

func TestTheSettingsAndTheDocumentsAskTheTable(t *testing.T) {
	d := config.Default()

	if want := modeldefaults.Unknown(); d.OllamaModel != want.Chat || d.EmbedModel != want.Embedder {
		t.Errorf("the settings begin with %s and %s; the table says %s and %s", d.OllamaModel, d.EmbedModel, want.Chat, want.Embedder)
	}

	if docindex.Model != modeldefaults.DocumentEmbedder {
		t.Errorf("documents are embedded with %s; the table says %s", docindex.Model, modeldefaults.DocumentEmbedder)
	}

	/*
	 * The last resort (nothing installed, and what the settings name could
	 * not be had) is the model for a computer nothing is known of, as it
	 * was before 1.6, whatever this computer is: on 16 GB the class's own
	 * model is more than twice the download, and where it is also what the
	 * settings name it is the pull that has just failed.
	 */
	if got, want := models.RecommendedHere(), modeldefaults.Unknown().Chat; got != want {
		t.Errorf("with nothing installed the program would fetch %s; before 1.6 it fetched %s", got, want)
	}

	if config.ChatModelBefore16 != modeldefaults.ChatBefore16 || config.EmbedModelBefore16 != modeldefaults.EmbedderBefore16 {
		t.Error("the names an older install ran on are written twice and differ")
	}
}

func oneOfTheTable(name string) bool {
	for _, c := range modeldefaults.Classes() {
		if modeldefaults.For(c).Chat == name {
			return true
		}
	}

	return false
}

/*
 * The table itself: a model for talking is not an embedding model and the
 * other way round, sizes are written the way setup says them, and nothing
 * in it is a model that cannot use tools on Ollama.
 */
func TestTheTableIsWellFormed(t *testing.T) {
	if len(modeldefaults.Classes()) != 4 {
		t.Fatalf("%d classes", len(modeldefaults.Classes()))
	}

	for _, class := range modeldefaults.Classes() {
		d := modeldefaults.For(class)

		if d.Class != class {
			t.Errorf("the row for %s says it is for %s", class, d.Class)
		}

		if modeldefaults.Embeds(d.Chat) || !modeldefaults.Embeds(d.Embedder) {
			t.Errorf("%s: %s to talk and %s to remember", class, d.Chat, d.Embedder)
		}

		if !strings.HasPrefix(d.ChatSize, "~") || !strings.HasSuffix(d.ChatSize, "GB") || d.ChatGB <= 0 {
			t.Errorf("%s: the download is written %q (%v GB)", class, d.ChatSize, d.ChatGB)
		}

		// gemma3 and deepseek-r1 answer and cannot use a tool on Ollama
		// (its library page for gemma3 has no "tools"; llm's own test
		// holds deepseek-r1 out of the list).
		for _, cannot := range []string{"gemma", "deepseek"} {
			if strings.Contains(d.Chat, cannot) {
				t.Errorf("%s: %s cannot use tools", class, d.Chat)
			}
		}

		if strings.ContainsAny(d.Speed, "–—") {
			t.Errorf("%s: a dash in what a person reads: %q", class, d.Speed)
		}
	}

	// Named blind, the settings' model is fetched at a start that does not
	// find it: it is the small class's, which every class above runs too.
	if modeldefaults.Unknown().Class != modeldefaults.Small {
		t.Errorf("a computer nothing is known of is taken for %s", modeldefaults.Unknown().Class)
	}

	for _, class := range []modeldefaults.Class{modeldefaults.Capable, modeldefaults.Generous} {
		if modeldefaults.For(class).ChatGB < modeldefaults.Unknown().ChatGB {
			t.Errorf("the model named blind is a larger download than the %s class's", class)
		}
	}
}
