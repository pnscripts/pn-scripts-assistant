package preflight

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"

	"pn-scripts-assistant/internal/modeldefaults"
)

// Hardware is what the machine can realistically run.
//
// This exists because the honest answer to "which model should I use?" is
// entirely determined by it. Recommending an 8B model to someone with 8GB of
// RAM produces an assistant that swaps to death, and recommending a 1B model to
// someone with a 24GB GPU wastes what they have.
type Hardware struct {
	CPUCores int
	RAMGB    int
	HasGPU   bool
	GPUName  string

	// RAMUnread says the system did not tell how much memory there is, and
	// RAMGB is then 0 and means nothing. It is said, never guessed around:
	// a computer is not called too small for a model on a number nobody read.
	RAMUnread bool
}

func DetectHardware() Hardware {
	hw := Hardware{CPUCores: runtime.NumCPU()}
	if bytes, err := readMemory(); err == nil {
		hw.RAMGB = wholeGB(bytes)
	} else {
		hw.RAMUnread = true
	}
	hw.HasGPU, hw.GPUName = detectGPU()

	return hw
}

// readMemory is how the memory is read; a test puts its own in its place.
var readMemory = totalMemory

// errNoMemoryReader is what a system the program cannot ask answers with.
var errNoMemoryReader = errors.New("this system is not one the program can ask for its memory")

// wholeGB counts memory in whole gigabytes, rounding down: what a computer
// reports is a little under what it is sold as, and the classes are written
// for the reported number (docs/decisions/0012-default-models-for-1.6.md).
func wholeGB(bytes uint64) int {
	return int(bytes >> 30)
}

// memoryInMeminfo is MemTotal of /proc/meminfo, in bytes.
func memoryInMeminfo(text string) (uint64, error) {
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0, errors.New("MemTotal has no number")
		}

		kb, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("MemTotal: %w", err)
		}

		if kb == 0 {
			return 0, errors.New("MemTotal is 0")
		}

		return kb * 1024, nil
	}

	return 0, errors.New("no MemTotal line")
}

// detectGPU looks for a discrete GPU with usable acceleration. Integrated
// graphics are deliberately not counted: they share system memory and give
// almost nothing for language model inference, so treating them as a GPU would
// produce recommendations the machine cannot honour.
func detectGPU() (bool, string) {
	if name := versionOf("nvidia-smi", "--query-gpu=name", "--format=csv,noheader"); name != "" {
		return true, name
	}

	if runtime.GOOS == "darwin" {
		// Apple Silicon shares memory between CPU and GPU, and Ollama uses it
		// well, so it counts.
		if arch := versionOf("uname", "-m"); strings.Contains(arch, "arm64") {
			return true, "Apple Silicon"
		}
	}

	if commandExists("rocm-smi") {
		return true, "AMD ROCm"
	}

	return false, ""
}

// ModelChoice is a recommendation with the reasoning attached, because the
// numbers alone ("7B") mean nothing to most people.
type ModelChoice struct {
	Model     string
	SizeNote  string
	SpeedNote string
}

// recommendModel picks the largest model the machine can run without becoming
// unpleasant. The limits are conservative on purpose: a model that technically
// loads but takes two minutes per reply is worse than a smaller one that
// answers, and someone evaluating a new assistant will judge it on the first
// exchange.
func RecommendModel(hw Hardware) ModelChoice {
	// One table for the settings, setup and the running program
	// (modeldefaults); the reasons and the measurements are there and in
	// docs/decisions/0012-default-models-for-1.6.md.
	d := modeldefaults.For(modeldefaults.ClassOf(hw.RAMGB, hw.HasGPU))

	if hw.RAMUnread {
		// Nothing is known, so nothing is guessed: the model every
		// computer runs, and the reason said with it.
		d = modeldefaults.For(modeldefaults.ClassOf(0, false))

		return ModelChoice{Model: d.Chat, SizeNote: d.ChatSize, SpeedNote: UnreadMemoryNote}
	}

	return ModelChoice{Model: d.Chat, SizeNote: d.ChatSize, SpeedNote: d.Speed}
}

// UnreadMemoryNote is said with the model suggested when the memory of the
// computer could not be read.
const UnreadMemoryNote = "the smallest, suggested because this computer's memory could not be read; " +
	"with 8 GB or more choose a larger one"

// RecommendMemoryModel is the model setup downloads for memory and for
// documents on this machine, and what it costs to download.
func RecommendMemoryModel(hw Hardware) (model, size string) {
	// With the memory unread RAMGB is 0, which is the smallest class here
	// too: the model for memory every computer runs.
	d := modeldefaults.For(modeldefaults.ClassOf(hw.RAMGB, hw.HasGPU))

	return d.Embedder, d.EmbedderSize
}

// canRunLocalModels reports whether local inference is worth suggesting at all.
// Below this, the honest advice is to use an API rather than to sell someone a
// local setup that will disappoint them.
func CanRunLocalModels(hw Hardware) bool {
	// Memory nobody read is not little memory.
	return hw.RAMUnread || hw.RAMGB >= 6
}

/*
 * Offering a few models rather than one.
 *
 * RecommendModel answers "what should I install" with a single name, and that
 * is the right answer for somebody who has no way to judge between eight of
 * them. But it is the only answer they were given, and the trade it makes on
 * their behalf — a larger model that answers well and slowly — is exactly the
 * one people differ on. Somebody who wants a reply in two seconds and somebody
 * who wants the best answer this machine can produce are both served badly by
 * a single choice made for them.
 *
 * So: three, in the order they matter, with the recommendation still marked.
 * Three is few enough to read at a glance and wide enough to cover the
 * disagreement. Anything more is the list that made a single suggestion the
 * better design in the first place.
 */

// ModelOption is one model somebody could install, and why they might.
type ModelOption struct {
	ModelChoice

	// Label is what the difference is, in a word: what somebody is choosing
	// between rather than what they are getting.
	Label string

	// Recommended marks the one RecommendModel would have picked alone.
	Recommended bool

	/*
	 * Fits is whether this machine has the memory to run it without suffering.
	 *
	 * Listed rather than hidden when it does not. A list filtered down to what
	 * fits cannot be told apart from a short list, and somebody about to add
	 * memory — or wondering why their machine is not offered the big one —
	 * gets no answer from an absence. Shown, marked, and left choosable: it is
	 * their machine.
	 */
	Fits bool

	// NeedsGB is roughly what it wants free to answer at a sensible speed.
	NeedsGB int
}

/*
 * ModelOptions is what to offer this machine, best first.
 *
 * The recommendation keeps its place in the order rather than being lifted to
 * the top: on a machine where the sensible default is the middle one, showing
 * it first would hide that something faster exists, which is the choice most
 * people actually want to make.
 */
func ModelOptions(hw Hardware) []ModelOption {
	recommended := RecommendModel(hw)

	/*
	 * The models offered by name, smallest first.
	 *
	 * A written list rather than everything ollama publishes: the library runs
	 * to a few hundred entries and most of the difference between them does
	 * not matter to somebody setting a program up for the first time. What
	 * matters is size, speed and whether it handles tools, so the list is
	 * short, ordered by what it costs to run, and says the one thing about
	 * each that would change somebody's mind.
	 *
	 * Anything not here is still installable once the program is running,
	 * where the whole library is listed and can be searched.
	 */
	catalogue := []struct {
		label, model, size, speed string
		needsGB                   int
	}{
		{"Smallest", "llama3.2:1b", "~1.3GB",
			"answers immediately, and is easily confused", 4},
		{"Quickest", "llama3.2:3b", "~2GB",
			"the quickest to load and to start writing, and weaker in Bulgarian", 8},
		{"Balanced", "qwen2.5-coder:7b", "~4.7GB",
			"slower to load, and better in Bulgarian", 16},
		{"Newer", "qwen3:8b", "~5.2GB",
			"asks for its tools in the proper form, and takes about 1 GB more memory", 16},
		{"General", "qwen2.5:7b", "~4.7GB",
			"the same size, tuned for conversation rather than code", 16},
		{"Mistral", "mistral:7b", "~4.1GB",
			"good at European languages", 16},
		{"Gemma", "gemma2:9b", "~5.4GB",
			"Google's open model, strong at summarising", 20},
		{"Reasoning", "deepseek-r1:8b", "~4.9GB",
			"works problems through step by step, and takes its time", 20},
		{"Largest", "qwen2.5:14b", "~9GB",
			"the best answers this can run locally, if you have the memory", 32},
	}

	options := make([]ModelOption, 0, len(catalogue))

	for _, c := range catalogue {
		options = append(options, ModelOption{
			ModelChoice: ModelChoice{Model: c.model, SizeNote: c.size, SpeedNote: c.speed},
			Label:       c.label,
			Recommended: c.model == recommended.Model,
			Fits:        hw.RAMGB >= c.needsGB,
			NeedsGB:     c.needsGB,
		})
	}

	/*
	 * And if the recommendation is not among them, it is added.
	 *
	 * A list that omits the model the rest of the program would have chosen is
	 * a list that disagrees with itself, and the disagreement would only show
	 * up on hardware nobody tested.
	 */
	var has bool

	for _, o := range options {
		if o.Recommended {
			has = true
		}
	}

	if !has {
		options = append(options, ModelOption{
			ModelChoice: recommended,
			Label:       "Suggested",
			Recommended: true,
			Fits:        true,
		})
	}

	return options
}
