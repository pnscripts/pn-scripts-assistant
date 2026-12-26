package preflight

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// What has already come of a model is not asked for a second time: 6.5 GB
// free were enough at the press, and are still when most of it is here.
func TestWhatHasArrivedNeedsNoRoomAgain(t *testing.T) {
	models := t.TempDir()
	t.Setenv("OLLAMA_MODELS", models)

	if err := os.MkdirAll(filepath.Join(models, "blobs"), 0o755); err != nil {
		t.Fatal(err)
	}

	bytes := modeldefaults.DownloadBytes(RecommendModel(DetectHardware()).Model)
	freeIs(t, uint64(bytes/2), nil)

	if n := NeedOf(needResults(OK, Missing, OK), false); n.Enough || n.Room != bytes {
		t.Fatalf("with nothing here: room %d, enough %v", n.Room, n.Enough)
	}

	// As Ollama writes them: one file for each part, and the data beside.
	for i, done := range []int64{bytes / 3, bytes / 3} {
		at := filepath.Join(models, "blobs", fmt.Sprintf("sha256-"+modeldefaults.WeightsOf(RecommendModel(DetectHardware()).Model)+"-partial-%d", i))
		if err := os.WriteFile(at, []byte(fmt.Sprintf(`{"N":%d,"Offset":0,"Size":%d,"Completed":%d}`, i, bytes/2, done)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if n := NeedOf(needResults(OK, Missing, OK), false); !n.Enough || n.Room != bytes-2*(bytes/3) || n.Total != bytes {
		t.Errorf("with two thirds here: room %d, enough %v, total %d", n.Room, n.Enough, n.Total)
	}
}

// On more than one disk the numbers said are of one disk, and every disk is
// asked, the temporary folder's too.
func TestEveryDiskIsAskedAndTheShortOneIsNamed(t *testing.T) {
	program, err := OllamaProgram()
	if err != nil {
		t.Skip(err)
	}

	models := t.TempDir()
	t.Setenv("OLLAMA_MODELS", models)

	was, diskWas := freeOn, diskOf
	t.Cleanup(func() { freeOn, diskOf = was, diskWas })

	diskOf = func(at string) string { return at }

	free := map[string]uint64{}
	freeOn = func(at string) (uint64, uint64, error) {
		switch at {
		case models:
			return 1 << 41, free["models"], nil
		case os.TempDir():
			return 1 << 39, free["temp"], nil
		}

		return 1 << 40, free["own"], nil
	}

	for _, c := range []struct {
		name              string
		temp, own, models uint64
		enough            bool
		says              uint64
	}{
		{"all have room", 100e9, 101e9, 102e9, true, 102e9},
		{"the models' is short", 100e9, 101e9, 1e9, false, 1e9},
		{"Ollama's own is short", 100e9, 1e9, 102e9, false, 1e9},
		{"the temporary folder's is short", 1e9, 101e9, 102e9, false, 1e9},
	} {
		free["temp"], free["own"], free["models"] = c.temp, c.own, c.models

		n := NeedOf(needResults(Missing, Unknown, Unknown), false)
		if n.Enough != c.enough || n.Free != int64(c.says) || (n.Free < n.Room) == c.enough {
			t.Errorf("%s: enough %v, it needs %d and %d is free (archive %d)", c.name, n.Enough, n.Room, n.Free, program.Size)
		}
	}
}

// The Ollama the settings name is the one asked, where the environment does
// not know of it; one on another computer that is silent is not replaced.
func TestTheOllamaOfTheSettingsIsAsked(t *testing.T) {
	t.Cleanup(func() { ollamaAsked.Store(nil) })

	memory, _ := memoryModelWanted()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"models":[{"name":%q},{"name":"mistral:7b"}]}`, memory)
	}))
	defer ts.Close()

	if n := LocalNeed(false, ts.URL+"/"); len(n.Pieces) != 0 || n.Silent {
		t.Errorf("with everything there it says %+v", n)
	}

	if n := LocalNeed(false, "http://ollama.invalid:11434"); !n.Silent || len(n.Pieces) != 0 {
		t.Errorf("another computer that does not answer: %+v", n)
	}

	freeIs(t, 1, nil)

	if n := needOfAnOllama(nil, false, false); len(n.Pieces) != 2 || !n.Enough || n.Free != 0 {
		t.Errorf("the space of another computer is taken from this one: %+v", n)
	}
}

// Another model's unfinished files are not taken for this one's, and folders
// on one disk share its room though something else writes there meanwhile.
func TestTheRoomIsNotUnderstated(t *testing.T) {
	models := t.TempDir()
	t.Setenv("OLLAMA_MODELS", models)

	if err := os.MkdirAll(filepath.Join(models, "blobs"), 0o755); err != nil {
		t.Fatal(err)
	}

	left := filepath.Join(models, "blobs", "sha256-"+strings.Repeat("c", 64)+"-partial-0")
	if err := os.WriteFile(left, []byte(`{"N":0,"Offset":0,"Size":9000000000,"Completed":9000000000}`), 0o644); err != nil {
		t.Fatal(err)
	}

	freeIs(t, 500e9, nil)

	if n := NeedOf(needResults(OK, Missing, OK), false); n.Room != n.Total {
		t.Errorf("room %d for a download of %d", n.Room, n.Total)
	}

	program, err := OllamaProgram()
	if err != nil {
		t.Skip(err)
	}

	was := diskOf
	diskOf = func(string) string { return "one" }
	t.Cleanup(func() { diskOf = was })

	free := uint64(program.Unpacked + program.Size/2)
	freeOn = func(string) (uint64, uint64, error) { free -= 4096; return 1 << 40, free, nil }

	if n := NeedOf(needResults(Missing, OK, OK), false); n.Enough {
		t.Errorf("Ollama and its archive need %d, %d is free and it is said to be enough", n.Room, n.Free)
	}
}

// An Ollama on another computer, named in the environment: silent, it is not
// replaced by one here; answering, this computer's disk is not judged.
func TestAnOllamaElsewhereIsNotThisComputers(t *testing.T) {
	t.Setenv("OLLAMA_BASE_URL", "http://ollama.invalid:11434")
	freeIs(t, 1, nil)

	if n := LocalNeed(false, "http://ollama.invalid:11434"); !n.Silent || len(n.Pieces) != 0 {
		t.Errorf("a silent one elsewhere: %+v", n)
	}
}

// Ollama's own command is asked of the Ollama the settings name.
func TestOllamasCommandGoesWhereTheAssistantAsks(t *testing.T) {
	t.Setenv("OLLAMA_HOST", "0.0.0.0:1")
	t.Cleanup(func() { ollamaAsked.Store(nil) })
	AskOllamaAt("http://127.0.0.1:11500/")

	env := OllamaCommand(context.Background(), "list").Env

	if last := env[len(env)-1]; last != "OLLAMA_HOST=http://127.0.0.1:11500" {
		t.Errorf("the command is asked with %s", last)
	}

	freeIs(t, 1, nil)
	AskOllamaAt("http://ollama.invalid:11434")

	if n := NeedInSetup(needResults(OK, Missing, OK), false); !n.Silent {
		t.Errorf("a silent one elsewhere: %+v", n)
	}
}

// Where Ollama has no build for this program to install, nothing is offered.
func TestNothingIsOfferedWhereOllamaCannotBeInstalled(t *testing.T) {
	was := programHere
	t.Cleanup(func() { programHere = was })
	programHere = func() (Pinned, error) { return ollamaProgramFor("darwin", "arm64") }

	if n := NeedOf(needResults(Missing, Missing, Missing), false); len(n.Pieces) != 0 {
		t.Errorf("it offers %v", n.Names())
	}
}
