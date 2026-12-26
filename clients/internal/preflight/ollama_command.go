package preflight

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/ollamachild"
)

/*
 * OllamaCommand is one of Ollama's own commands, asked of the Ollama the
 * assistant itself asks.
 *
 * The command knows only OLLAMA_HOST. Without it a model was looked for at
 * the address in the settings and then downloaded into another Ollama, the
 * one at the usual address, or not at all. An OLLAMA_HOST its person set is
 * left alone while the settings name no address of their own.
 */
func OllamaCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "ollama", args...)

	if address := OllamaURL(); os.Getenv("OLLAMA_HOST") == "" || address != account.UsualOllama() {
		cmd.Env = append(os.Environ(), "OLLAMA_HOST="+address)
	}

	return cmd
}

// RemoveModel takes a model out of the Ollama the assistant asks, by its own
// command or, where that is not here, over its address. One that is not there
// is removed already.
func RemoveModel(name string) error {
	if !commandExists("ollama") {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()

		err := models.New(OllamaURL()).Delete(ctx, name)
		if err != nil && strings.Contains(strings.ToLower(err.Error()), "not found") {
			return nil
		}

		return err
	}

	out, err := OllamaCommand(context.Background(), "rm", name).CombinedOutput()
	if err != nil && !strings.Contains(strings.ToLower(string(out)), "not found") {
		return fmt.Errorf("%w %s", err, strings.TrimSpace(string(out)))
	}

	return nil
}

// systemStore is where Ollama installed by its own Linux script, as a service
// of the system, keeps its models; a variable for the tests.
var systemStore = "/usr/share/ollama/.ollama/models"

// modelStore is the folder the models really go to: ModelDir, unless the
// Ollama here is the system's.
func modelStore() string {
	if os.Getenv("OLLAMA_MODELS") == "" && runtime.GOOS == "linux" {
		_, ours := os.Stat(ourOllama())
		_, theirs := os.Stat(filepath.Dir(filepath.Dir(systemStore)))

		if ours != nil && theirs == nil && ollamaHere() {
			return systemStore
		}
	}

	return ModelDir()
}

// blobOf is a file of a model as its manifest names it.
var blobOf = regexp.MustCompile(`sha256:([0-9a-f]{64})`)

// UnfinishedFiles are what the Ollama on this computer keeps of models it has
// not all of, whichever they are; none when the one asked is elsewhere. Parts
// of a file, and whole files that no model names: one is whole for a while
// before Ollama has checked it and written the model down.
func UnfinishedFiles() map[string]bool {
	out := map[string]bool{}

	if _, onThisComputer := ollamachild.HostPort(OllamaURL()); !onThisComputer {
		return out
	}

	files, _ := filepath.Glob(filepath.Join(modelStore(), "blobs", "sha256-*-partial*"))
	for _, at := range files {
		out[at] = true
	}

	named := map[string]bool{}

	// Only with every manifest read is a file known to be nobody's.
	if filepath.WalkDir(filepath.Join(modelStore(), "manifests"), func(at string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			if os.IsNotExist(err) {
				return nil
			}

			return err
		}

		raw, err := os.ReadFile(at)
		for _, m := range blobOf.FindAllSubmatch(raw, -1) {
			named["sha256-"+string(m[1])] = true
		}

		return err
	}) != nil {
		return out
	}

	whole, _ := filepath.Glob(filepath.Join(modelStore(), "blobs", "sha256-*"))
	for _, at := range whole {
		if name := filepath.Base(at); len(name) == len("sha256-")+64 && !named[name] {
			out[at] = true
		}
	}

	return out
}

// InstalledModels is what the Ollama the assistant asks has.
func InstalledModels() []string { return installedModels() }

// pullOverHTTP is "ollama pull" where the command is not here and an Ollama
// answers: a service, or one on another computer.
func pullOverHTTP(ctx context.Context, model string, w io.Writer) error {
	last := ""

	return models.New(OllamaURL()).PullCounted(ctx, model, func(u models.PullUpdate) {
		line := u.Status
		if u.Total > 0 {
			line = fmt.Sprintf("%s: %d%%", u.Status, 100*u.Completed/u.Total)
		}

		if line != last {
			last = line
			fmt.Fprintln(w, line)
		}
	})
}
