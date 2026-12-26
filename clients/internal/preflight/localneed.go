package preflight

import (
	"fmt"
	"path/filepath"

	"pn-scripts-assistant/internal/brain/storage"
	"pn-scripts-assistant/internal/modeldefaults"
)

/*
 * What thinking on this computer still has to download, with its price.
 *
 * Setup's first screen and Settings ask for one press, and the press is only
 * an answer when the question names what it is for: every part, the size of
 * each, all of it together, and the room it needs on the disk. From 1.6.0 to
 * 2.0.5 the first screen started this download by itself (4 to 7.5 GB) and
 * said none of it.
 *
 * Every number is pinned (pinned.go, modeldefaults): nothing here asks the
 * network, and nothing is estimated.
 */

// Piece is one thing to download.
type Piece struct {
	// Name is Ollama, or a model as Ollama names it.
	Name string `json:"name"`

	// What it is for: PieceRuns, PieceRemembers or PieceAnswers.
	What string `json:"what"`

	// Bytes is the download; 0 is a model whose size is not known (one
	// somebody named in their settings).
	Bytes int64 `json:"bytes"`
}

// What a piece is for.
const (
	PieceRuns      = "runs"
	PieceRemembers = "remembers"
	PieceAnswers   = "answers"
)

// Need is what is missing, together.
type Need struct {
	Pieces []Piece `json:"pieces"`

	// Total is the whole download.
	Total int64 `json:"total"`

	// Room is the free space it takes at its fullest: Ollama's archive is on
	// the disk together with what is unpacked from it, and gone before the
	// models are fetched.
	Room int64 `json:"room"`

	// Free is what is free where it goes, and Enough whether that will do.
	// A disk that cannot be asked is not said to be full.
	Free   int64 `json:"free"`
	Enough bool  `json:"enough"`

	// Silent: Ollama is installed and does not answer just now, so which
	// models are here is not known and nothing is said to be missing
	// (LocalNeed only).
	Silent bool `json:"silent,omitempty"`
}

// Names is every piece by name.
func (n Need) Names() []string {
	out := make([]string, 0, len(n.Pieces))

	for _, p := range n.Pieces {
		out = append(out, p.Name)
	}

	return out
}

// freeOn is the free space where a path is, or will be; a variable for the
// tests.
var freeOn = func(path string) (total, free uint64, err error) { return storage.SpaceOn(path) }

/*
 * NeedOf is what these results say is missing for a model to run here.
 *
 * Only what can be fetched without the administrator's password, which on
 * Linux and Windows is all of it; where Ollama has to be installed by hand
 * nothing is offered that could not run. paid leaves everything out but the
 * memory's model where Ollama is here already: an online model answers, and
 * finding things by meaning is still done on this computer.
 */
func NeedOf(results []Result, paid bool) Need {
	var (
		n                Need
		ollama, chat     = false, false
		runner, memory   = false, false
		archive, unpacks int64
	)

	for _, r := range results {
		switch r.Requirement.Name {
		case "Ollama":
			ollama = r.State == OK
			runner = ollama || (r.Requirement.Installable() && !r.Requirement.NeedsRoot)
		case "Chat model":
			chat = r.State == OK
		case "Embedding model":
			memory = r.State == OK
		}
	}

	if !runner || (paid && !ollama) {
		return Need{Pieces: []Piece{}, Enough: true}
	}

	n.Pieces = []Piece{}

	if !ollama {
		if program, err := OllamaProgram(); err == nil {
			archive, unpacks = program.Size, program.Unpacked
		}

		n.Pieces = append(n.Pieces, Piece{Name: "Ollama", What: PieceRuns, Bytes: archive})
	}

	if !memory {
		model, _ := memoryModelWanted()
		n.Pieces = append(n.Pieces, Piece{Name: model, What: PieceRemembers, Bytes: modeldefaults.DownloadBytes(model)})
	}

	if !chat && !paid {
		model := RecommendModel(DetectHardware()).Model
		n.Pieces = append(n.Pieces, Piece{Name: model, What: PieceAnswers, Bytes: modeldefaults.DownloadBytes(model)})
	}

	for _, p := range n.Pieces {
		n.Total += p.Bytes
	}

	models := n.Total - archive
	n.Room = unpacks + max(archive, models)
	n.Enough = true

	/*
	 * Ollama's own folder and the models' may be on two disks. The one that
	 * is short is the one worth naming; with both on one disk everything
	 * goes there.
	 */
	total, free, err := freeOn(filepath.Dir(ourOllama()))
	modelTotal, modelFree, modelErr := freeOn(ModelDir())

	switch {
	case err != nil && modelErr != nil:
	case modelErr == nil && (err != nil || total != modelTotal || free != modelFree):
		n.Free = int64(modelFree)
		n.Enough = n.Free >= models

		if err == nil && int64(free) < unpacks+archive {
			n.Free, n.Enough = int64(free), false
		}
	default:
		n.Free = int64(free)
		n.Enough = n.Free >= n.Room
	}

	return n
}

/*
 * LocalNeed is NeedOf for this computer now, asked while the assistant runs
 * and as often as its window is drawn: Ollama is looked for here only, never
 * for a newer release of it on the network, as its own check does.
 */
func LocalNeed(paid bool) Need {
	var results []Result

	if commandExists("ollama") && !ollamaAnswering() {
		return Need{Pieces: []Piece{}, Enough: true, Silent: true}
	}

	for _, req := range Requirements() {
		switch req.Name {
		case "Ollama":
			state := Missing
			if ollamaHere() {
				state = OK
			}

			results = append(results, Result{Requirement: req, State: state})
		case "Chat model", "Embedding model":
			state, detail := req.Check()
			results = append(results, Result{Requirement: req, State: state, Detail: detail})
		}
	}

	return NeedOf(results, paid)
}

// ollamaSize is the pinned archive's size for this computer, as setup says
// sizes ("1.5GB").
func ollamaSize() string {
	program, err := OllamaProgram()
	if err != nil {
		return ""
	}

	return fmt.Sprintf("%.1fGB", float64(program.Size)/1e9)
}
