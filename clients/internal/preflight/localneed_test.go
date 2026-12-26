package preflight

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/modeldefaults"
)

func needResults(ollama, chat, memory State) []Result {
	var out []Result

	for _, req := range Requirements() {
		switch req.Name {
		case "Ollama":
			out = append(out, Result{Requirement: req, State: ollama})
		case "Chat model":
			out = append(out, Result{Requirement: req, State: chat})
		case "Embedding model":
			out = append(out, Result{Requirement: req, State: memory})
		}
	}

	return out
}

func freeIs(t *testing.T, free uint64, err error) {
	t.Helper()

	was := freeOn
	freeOn = func(string) (uint64, uint64, error) { return 1 << 40, free, err }

	t.Cleanup(func() { freeOn = was })
}

// What the button names is what is missing: every part with its pinned size,
// all of it together, and the room it needs at its fullest.
func TestTheNeedNamesEveryPartAndItsPinnedSize(t *testing.T) {
	program, err := OllamaProgram()
	if err != nil {
		t.Skip("no Ollama is installed by this program here: ", err)
	}

	freeIs(t, 500e9, nil)

	memory, _ := memoryModelWanted()
	chat := RecommendModel(DetectHardware()).Model
	memoryBytes, chatBytes := modeldefaults.DownloadBytes(memory), modeldefaults.DownloadBytes(chat)

	if memoryBytes == 0 || chatBytes == 0 || program.Size == 0 || program.Unpacked <= program.Size {
		t.Fatalf("a size is not pinned: %s %d, %s %d, Ollama %d unpacked %d",
			memory, memoryBytes, chat, chatBytes, program.Size, program.Unpacked)
	}

	for _, c := range []struct {
		name                 string
		ollama, chat, memory State
		paid                 bool
		want                 string
		total, room          int64
	}{
		{"nothing is here", Missing, Unknown, Unknown, false, "Ollama," + memory + "," + chat,
			program.Size + memoryBytes + chatBytes, program.Unpacked + max(program.Size, memoryBytes+chatBytes)},
		{"only the models", OK, Missing, Missing, false, memory + "," + chat, memoryBytes + chatBytes, memoryBytes + chatBytes},
		{"only the one that answers", OK, Missing, OK, false, chat, chatBytes, chatBytes},
		{"everything is here", OK, OK, OK, false, "", 0, 0},
		{"an online model answers", Missing, Unknown, Unknown, true, "", 0, 0},
		{"an online model answers, Ollama is here", OK, Missing, Missing, true, memory, memoryBytes, memoryBytes},
	} {
		n := NeedOf(needResults(c.ollama, c.chat, c.memory), c.paid)

		if got := strings.Join(n.Names(), ","); got != c.want || n.Total != c.total || n.Room != c.room || !n.Enough {
			t.Errorf("%s: %s, %d bytes, room %d, enough %v; want %s, %d, %d", c.name, got, n.Total, n.Room, n.Enough, c.want, c.total, c.room)
		}
	}
}

// Too little room is said before the download, and a disk that cannot be
// asked is not said to be full.
func TestTheNeedSaysWhenThereIsNoRoom(t *testing.T) {
	if _, err := OllamaProgram(); err != nil {
		t.Skip(err)
	}

	freeIs(t, 3e9, nil)

	if n := NeedOf(needResults(Missing, Unknown, Unknown), false); n.Enough || n.Free != 3e9 {
		t.Errorf("3 GB free for %d: enough %v, free %d", n.Room, n.Enough, n.Free)
	}

	freeIs(t, 0, errors.New("no such disk"))

	if n := NeedOf(needResults(Missing, Unknown, Unknown), false); !n.Enough || n.Free != 0 {
		t.Errorf("a disk that did not answer: enough %v, free %d", n.Enough, n.Free)
	}
}

// The size setup's list says for Ollama is the pinned archive's own.
func TestOllamasSizeInTheListIsThePins(t *testing.T) {
	program, err := OllamaProgram()
	if err != nil {
		t.Skip(err)
	}

	for _, req := range Requirements() {
		if want := fmt.Sprintf("%.1fGB", float64(program.Size)/1e9); req.Name == "Ollama" && req.Size != want {
			t.Errorf("the list says %s and the archive is %s", req.Size, want)
		}
	}

	for name, builds := range map[string]map[string]struct {
		asset string
		sum   string
		size  int64
		room  int64
	}{"linux": ollamaBuilds, "windows": ollamaWindowsBuilds} {
		for processor, b := range builds {
			if b.room <= b.size {
				t.Errorf("%s %s: %d unpacked of an archive of %d", name, processor, b.room, b.size)
			}
		}
	}
}
