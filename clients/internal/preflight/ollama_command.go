package preflight

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/modeldefaults"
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

// unfinishedFiles are what Ollama keeps of a model it has not all of.
func unfinishedFiles(model string) []string {
	digest := modeldefaults.WeightsOf(model)
	if digest == "" {
		return nil
	}

	files, _ := filepath.Glob(filepath.Join(modelStore(), "blobs", "sha256-"+digest+"-partial*"))

	return files
}

// UnfinishedModels are those this program chooses by itself of which only a
// part is here.
func UnfinishedModels() map[string]bool {
	out := map[string]bool{}

	for _, model := range modeldefaults.Priced() {
		if len(unfinishedFiles(model)) > 0 {
			out[model] = true
		}
	}

	return out
}

// DropUnfinished deletes the part of a model that is here.
func DropUnfinished(model string) error {
	var last error

	for _, at := range unfinishedFiles(model) {
		if err := os.Remove(at); err != nil && !os.IsNotExist(err) {
			last = err
		}
	}

	return last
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
