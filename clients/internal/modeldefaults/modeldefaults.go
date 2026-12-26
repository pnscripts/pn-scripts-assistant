// Package modeldefaults is the one place that says which models a new
// install runs on, by the kind of computer it is.
//
// Before 1.6 four places each named a model of their own: the settings'
// default, setup's recommendation, what setup downloaded for memory, and
// what the running program preferred. They disagreed. Now each of them asks
// here, and a test in this package holds them to it.
//
// The choices are measured, not assumed: docs/decisions/0012-default-models-for-1.6.md
// has the table (four processor threads, no graphics card), and says what
// was not measured.
//
// Nothing here changes an install that already has settings: its file names
// its models and they stay (see config.LoadFrom and Brain's memory model).
package modeldefaults

import (
	"sort"
	"strings"
)

// Class is a kind of computer, as far as running a model on it goes.
type Class string

const (
	// Tiny has under 8 GB of memory.
	Tiny Class = "tiny"

	// Small has 8 GB or more and under 16.
	Small Class = "small"

	// Capable has 16 GB or more and no graphics card that runs models.
	Capable Class = "capable"

	// Generous has 16 GB or more and a graphics card that runs models.
	Generous Class = "generous"
)

// ClassOf is the class of a computer with this much memory, with or
// without a graphics card that runs models.
func ClassOf(memoryGB int, card bool) Class {
	switch {
	case memoryGB >= 16 && card:
		return Generous
	case memoryGB >= 16:
		return Capable
	case memoryGB >= 8:
		return Small
	default:
		return Tiny
	}
}

// Default is what one class of computer is given.
type Default struct {
	Class Class

	// Chat is the model that answers and uses the tools, as Ollama names it.
	Chat string

	// ChatSize is its download, as setup says it ("~2.5GB"), and ChatGB the
	// same as a number.
	ChatSize string
	ChatGB   float64

	// Speed is what setup says about waiting for it.
	Speed string

	// Embedder is the model that turns text into vectors, for memory and
	// for documents alike.
	Embedder string

	// EmbedderSize is its download, as setup says it.
	EmbedderSize string
}

// DocumentEmbedder is the model learned documents are embedded with, on
// every install (chosen on the Bulgarian checks of 06.12.2026: best there,
// MIT licence, 1024 numbers a vector). Passages are stored with the name
// of the model that made their vector, so this is a constant of the
// program and not a setting.
const DocumentEmbedder = "bge-m3"

// EmbedderBefore16 is what memory was embedded with by default before 1.6.
// Documents were never embedded with it (see docindex.Model).
const EmbedderBefore16 = "nomic-embed-text"

// EmbedderBefore16Size is what that model costs to download.
const EmbedderBefore16Size = "274MB"

// ChatBefore16 is the settings' default before 1.6.
const ChatBefore16 = "qwen2.5-coder:7b"

// Classes is every class, smallest first.
func Classes() []Class { return []Class{Tiny, Small, Capable, Generous} }

// For is what a class of computer is given.
func For(class Class) Default {
	for _, d := range table {
		if d.Class == class {
			return d
		}
	}

	return For(Small)
}

/*
 * Unknown is what is named when nothing is known about the computer: the
 * settings' default before setup has looked, and what is offered where the
 * memory cannot be read.
 *
 * The small class's row: named blind, it has to be one that runs on every
 * computer that can run a model at all, and the smallest download that
 * does. Setup, which reads the memory, writes the class's own model
 * into the settings.
 */
func Unknown() Default { return For(Small) }

// Chats is every default chat model, without repeats, smallest class first.
func Chats() []string {
	var out []string

	seen := map[string]bool{}

	for _, d := range table {
		if !seen[d.Chat] {
			seen[d.Chat] = true
			out = append(out, d.Chat)
		}
	}

	return out
}

/*
 * Embeds is whether a model, by its name, turns text into vectors and so
 * cannot hold a conversation.
 *
 * Asked in four places that each had a list of their own (setup, the first
 * start, the routing of a turn, the Settings cards). Setup's knew only the
 * word "embed", so a machine with bge-m3 and nothing else was told it had a
 * model to talk to.
 */
func Embeds(name string) bool {
	lower := strings.ToLower(name)

	for _, mark := range []string{"embed", "bge", "minilm", "e5-"} {
		if strings.Contains(lower, mark) {
			return true
		}
	}

	return false
}

/*
 * vectorLengths is how many numbers each embedding model this program has
 * ever named by default writes for a text. The only thing a stored vector
 * says about the model that made it is its length, so this is what an old
 * memory with no name written beside it can be told by.
 */
var vectorLengths = map[string]int{
	EmbedderBefore16: 768,
	DocumentEmbedder: 1024,
}

// VectorLength is how long the vectors of an embedding model are, or 0 for
// a model this program does not know.
func VectorLength(model string) int {
	return vectorLengths[strings.TrimSuffix(strings.TrimSpace(model), ":latest")]
}

// EmbedderOfLength is the embedding model of this program's own that
// writes vectors of that length, or "" when there is none.
func EmbedderOfLength(length int) string {
	for _, name := range []string{EmbedderBefore16, DocumentEmbedder} {
		if vectorLengths[name] == length {
			return name
		}
	}

	return ""
}

/*
 * downloads is what each model this program chooses by itself costs to
 * download, in bytes: its configuration and its layers, as the registry's
 * manifest (registry.ollama.ai/v2/library/<name>/manifests/<tag>) listed
 * them on 26.12.2026. The first screen of setup and Settings name these
 * numbers before anything is fetched, so they are written here and not
 * guessed; the words of the table are held to them by a test, and a live
 * test compares them with the registry.
 */
var downloads = map[string]int64{
	"llama3.2:1b":      1321098329,
	"llama3.2:3b":      2019393189,
	"qwen2.5-coder:7b": 4683087561,
	"qwen2.5:7b":       4683087332,
	DocumentEmbedder:   1157672605,
	EmbedderBefore16:   274302450,
}

// DownloadBytes is what a model costs to download, or 0 for one this program
// has no number for.
func DownloadBytes(model string) int64 {
	return downloads[strings.TrimSuffix(strings.TrimSpace(model), ":latest")]
}

/*
 * weights is the one large file of each of them, by its digest in the same
 * manifest: Ollama names what it is still downloading by it, and that is how
 * much of a model has arrived is told from what another one left.
 */
var weights = map[string]string{
	"llama3.2:1b":      "74701a8c35f6c8d9a4b91f3f3497643001d63e0c7a84e085bed452548fa88d45",
	"llama3.2:3b":      "dde5aa3fc5ffc17176b5e8bdc82f587b24b2678c6c66101bf7da77af9f7ccdff",
	"qwen2.5-coder:7b": "60e05f2100071479f596b964f89f510f057ce397ea22f2833a0cfe029bfc2463",
	"qwen2.5:7b":       "2bada8a7450677000f678be90653b85d364de7db25eb5ea54136ada5f3933730",
	DocumentEmbedder:   "daec91ffb5dd0c27411bd71f29932917c49cf529a641d0168496c3a501e3062c",
	EmbedderBefore16:   "970aa74c0a90ef7482477cf803618e776e173c007bf957f635f1015bfcfef0e6",
}

// WeightsOf is the SHA-256 of a model's large file, or "" when not known.
func WeightsOf(model string) string {
	return weights[strings.TrimSuffix(strings.TrimSpace(model), ":latest")]
}

// Priced is every model with a number, for the test that asks the registry.
func Priced() []string {
	out := make([]string, 0, len(downloads))

	for name := range downloads {
		out = append(out, name)
	}

	sort.Strings(out)

	return out
}
