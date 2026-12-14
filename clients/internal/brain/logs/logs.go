/*
 * Package logs is where this program writes down what it did.
 *
 * Until now everything went to standard error, which is right when somebody
 * started it in a terminal and useless the rest of the time: started from the
 * applications menu, standard error goes nowhere anybody can find. "It did not
 * start" was then a question with no way to answer it — the one moment the
 * record matters most is the one moment there was none.
 *
 * So: the same lines, to a file as well. Under XDG_STATE_HOME, which is where
 * this kind of thing belongs — not the data root, because the data root can be
 * a removable drive that is not plugged in, and a log that disappears with the
 * disk cannot explain why the disk is missing.
 *
 * Kept small by hand. A log nobody rotates is a disk somebody loses, and a
 * dependency for rotating one is a dependency this program does not need: at
 * five megabytes the file is renamed and a new one started, three kept.
 */
package logs

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/account"

	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/vault"
)

const (
	// Biggest is when a log is rotated rather than appended to.
	Biggest = 5 << 20

	// Kept is how many older logs are left beside it.
	Kept = 3
)

// Folder is where the logs live: $XDG_STATE_HOME/pn-scripts-assistant/logs,
// or ~/.local/state/pn-scripts-assistant/logs when that is not set.
func Folder() string {
	if state := account.Env("XDG_STATE_HOME"); state != "" {
		return filepath.Join(state, paths.Name, "logs")
	}

	home, err := account.Home()
	if err != nil {
		return filepath.Join(os.TempDir(), paths.Name, "logs")
	}

	return filepath.Join(home, ".local", "state", paths.Name, "logs")
}

// Scrub wraps a handler so that nothing secret reaches it. See scrub.go.
func Scrub(next slog.Handler) slog.Handler { return scrubbed{next: next} }

// File is the log this run writes to.
func File() string { return filepath.Join(Folder(), paths.Name+".log") }

/*
 * Open starts a logger that writes to standard error and to the file, and
 * says where the file is.
 *
 * Both, not one or the other: somebody who started this in a terminal should
 * still see it there, and somebody who did not should still be able to read it
 * afterwards. A file that cannot be opened is not worth failing over — the
 * program runs, the terminal still has the lines, and the reason the file is
 * missing is itself logged.
 */
func Open(level slog.Level) (*slog.Logger, string) {
	to := io.Writer(os.Stderr)
	where := File()

	file, err := open(where)
	if err != nil {
		logger := slog.New(Scrub(slog.NewTextHandler(to, &slog.HandlerOptions{Level: level})))
		everywhere(logger)
		logger.Warn("could not open the log file; this run is only in the terminal",
			"file", where, "error", err)

		return logger, ""
	}

	// Each line in the file sealed once the brain is unlocked (ADR 0008); the
	// terminal, which keeps nothing, sees it as it is.
	logger := slog.New(Scrub(slog.NewTextHandler(io.MultiWriter(to, &vault.LineSealer{W: file}),
		&slog.HandlerOptions{Level: level})))

	everywhere(logger)

	return logger, where
}

/*
 * everywhere makes this the logger anything else reaches for.
 *
 * Passing it down covers the code that takes a logger; it does not cover the
 * standard library's own, and one line in the speech server used it — so that
 * line went to the terminal only and was never scrubbed. Setting the default
 * sends both through the same handler, to the same file, past the same
 * scrubbing, which is the point of having one.
 */
func everywhere(logger *slog.Logger) { slog.SetDefault(logger) }

func open(where string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(where), 0o700); err != nil {
		return nil, err
	}

	if info, err := os.Stat(where); err == nil && info.Size() >= Biggest {
		rotate(where)
	}

	// 0600: what this program does is nobody else's business on a shared
	// machine, and a log of it is a record of the same thing.
	return os.OpenFile(where, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
}

// rotate moves the log along by one and drops the oldest.
func rotate(where string) {
	os.Remove(fmt.Sprintf("%s.%d", where, Kept))

	for i := Kept - 1; i >= 1; i-- {
		os.Rename(fmt.Sprintf("%s.%d", where, i), fmt.Sprintf("%s.%d", where, i+1))
	}

	os.Rename(where, where+".1")
}
