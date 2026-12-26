package preflight

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"pn-scripts-assistant/internal/brain/storage"
	"pn-scripts-assistant/internal/modeldefaults"
	"pn-scripts-assistant/internal/ollamachild"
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

	// Room is the free space it still takes at its fullest: Ollama's archive
	// is there together with what is unpacked from it, and gone before the
	// models are fetched. What has arrived of a model is not counted again.
	// Where the parts go to different disks, it is the one that is short, or
	// else the one that takes the most.
	Room int64 `json:"room"`

	// Free is what is free on that disk, and Enough whether every disk will
	// do. A disk that cannot be asked is not said to be full.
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
	models -= min(models, arrivedAlready(ModelDir()))
	n.room(archive, unpacks, models)

	return n
}

/*
 * room works out what the parts take on the disks they go to: the archive in
 * the temporary folder, Ollama itself in its own, the models in theirs.
 *
 * The archive is gone before the models are fetched, so a disk that takes
 * both needs room for the larger of the two and not for the sum.
 */
func (n *Need) room(archive, unpacks, models int64) {
	type disk struct{ total, free uint64 }

	first, then := map[disk]int64{}, map[disk]int64{}
	order := []disk{}

	put := func(at string, during map[disk]int64, bytes int64) {
		if bytes == 0 {
			return
		}

		total, free, err := freeOn(at)
		if err != nil {
			return
		}

		// Two folders with the same size and the same free space, to the
		// byte, are on one disk.
		d := disk{total, free}
		if _, met := first[d]; !met {
			first[d], then[d] = 0, 0
			order = append(order, d)
		}

		during[d] += bytes
	}

	put(os.TempDir(), first, archive)
	put(filepath.Dir(ourOllama()), first, unpacks)
	put(filepath.Dir(ourOllama()), then, unpacks)
	put(ModelDir(), then, models)

	n.Enough = true
	n.Room = max(archive+unpacks, unpacks+models)

	for i, d := range order {
		takes := max(first[d], then[d])
		short := int64(d.free) < takes

		if i == 0 || short || takes > n.Room {
			n.Room, n.Free = takes, int64(d.free)
		}

		if short {
			n.Enough = false

			return
		}
	}
}

/*
 * arrivedAlready is how much of an unfinished model download is on the disk.
 *
 * Ollama writes beside the file, for each part of it, how much of that part
 * has come (server/download.go, "-partial-N"). Without this a download cut
 * short near its end is told that there is no room for what is already there.
 */
func arrivedAlready(modelDir string) int64 {
	parts, _ := filepath.Glob(filepath.Join(modelDir, "blobs", "*-partial-*"))

	var all int64

	for _, at := range parts {
		file, err := os.Open(at)
		if err != nil {
			continue
		}

		var part struct{ Completed int64 }

		if json.NewDecoder(io.LimitReader(file, 1<<12)).Decode(&part) == nil && part.Completed > 0 {
			all += part.Completed
		}

		file.Close()
	}

	return all
}

/*
 * LocalNeed is NeedOf for this computer now, asked while the assistant runs
 * and as often as its window is drawn: Ollama is looked for here only, never
 * for a newer release of it on the network, as its own check does.
 *
 * address is the Ollama the assistant's settings name, which the environment
 * may not know of.
 */
func LocalNeed(paid bool, address string) Need {
	var results []Result

	address = strings.TrimSuffix(strings.TrimSpace(address), "/")

	if address != "" && address != OllamaURL() {
		names, answers := ollamaModelsAt(address)
		_, onThisComputer := ollamachild.HostPort(address)

		switch {
		case answers:
			return needOfAnOllama(names, paid, onThisComputer)
		case !onThisComputer:
			return Need{Pieces: []Piece{}, Enough: true, Silent: true}
		}
	}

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

// needOfAnOllama is NeedOf where one answers with these models. On another
// computer the space is that computer's, and is not known here.
func needOfAnOllama(names []string, paid, onThisComputer bool) Need {
	state := func(found string) State {
		if found != "" {
			return OK
		}

		return Missing
	}

	n := NeedOf([]Result{
		{Requirement: Requirement{Name: "Ollama"}, State: OK},
		{Requirement: Requirement{Name: "Chat model"}, State: state(chatModelAmong(names))},
		{Requirement: Requirement{Name: "Embedding model"}, State: state(memoryModelAmong(names))},
	}, paid)

	if !onThisComputer {
		n.Free, n.Enough = 0, true
	}

	return n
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
