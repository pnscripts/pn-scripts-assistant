package preflight

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"

	"pn-scripts-assistant/internal/brain/models"
)

/*
 * OllamaCommand is one of Ollama's own commands, asked of the Ollama the
 * assistant itself asks.
 *
 * The command knows only OLLAMA_HOST. Without it a model was looked for at
 * the address in the settings and then downloaded into another Ollama, the
 * one at the usual address, or not at all.
 */
func OllamaCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "ollama", args...)
	cmd.Env = append(os.Environ(), "OLLAMA_HOST="+OllamaURL())

	return cmd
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
