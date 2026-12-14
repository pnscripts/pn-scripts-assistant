package preflight

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pn-scripts-assistant/internal/ollamachild"
)

/*
 * Keeping the assistant's own Ollama running (1.6.0, ADR 0011).
 *
 * Setup installs Ollama for one person and, on a Linux desktop, hands it to
 * that person's systemd. Where there is no such thing (a container, a
 * session without user services, every Windows) nothing started it again
 * after the first day: the program opened, found no model answering, and
 * showed setup. Now the assistant starts it itself, as a child, and stops
 * it when it closes.
 *
 * The rule, in order, stopping at the first line that applies:
 *
 *   1. Something answers on the address: it is used as it is. The person's
 *      own Ollama, a system service, another program's, whatever it is, it
 *      is never started over, restarted or stopped.
 *   2. The address is not this computer: nothing is started for it.
 *   3. Setup never installed an Ollama of the assistant's own here: nothing
 *      is started. A copy the person installed themselves is theirs to run,
 *      their way; starting it for them could collide with however they do.
 *   4. On Linux, at Ollama's usual address, with the service setup wrote
 *      enabled: it is systemd's to keep. It is asked to start it once, when
 *      the assistant starts, and is otherwise left to it (a person who
 *      stopped their service on purpose does not find it running again).
 *   5. Otherwise the assistant starts it as its own child and keeps it
 *      until the assistant stops (ollamachild.Default.Stop).
 */

// serviceWait is how long a service that was started is given to answer.
var serviceWait = 20 * time.Second

// KeepOllamaRunning applies the rule once, when the assistant starts. What
// it did is written to w in plain words; when it did nothing, nothing is.
func KeepOllamaRunning(address string, w io.Writer) {
	keepOllama(address, w, true)
}

var keeping sync.Mutex

func keepOllama(address string, w io.Writer, starting bool) {
	// One at a time: the start and the watch never both start one.
	keeping.Lock()
	defer keeping.Unlock()

	address = strings.TrimSuffix(strings.TrimSpace(address), "/")
	if address == "" {
		address = OllamaURL()
	}

	/*
	 * Another process of this program (setup, opened from the settings) is
	 * changing Ollama's files. This one lets go of them, because its child
	 * holds them open, and starts nothing until that is done; the watch
	 * starts it again afterwards.
	 */
	if changedElsewhere() {
		if ollamachild.Default.Ours() {
			ollamachild.Default.Stop()

			fmt.Fprintln(w, "Ollama is being installed again, so the assistant stopped its own until that is done.")
		}

		return
	}

	// Ours already, and its keeper watches it.
	if ollamachild.Default.Ours() {
		return
	}

	if !starting {
		// Its files are being changed by an install or a removal, which
		// starts it itself when it is whole.
		if changing.Load() > 0 {
			return
		}

		// It was tried and does not run here. Said once; the next start
		// of the assistant, or an install, tries again.
		if ollamachild.Default.GaveUp() {
			return
		}
	}

	hostPort, here := ollamachild.HostPort(address)
	if !here {
		return
	}

	binary := ourOllama()
	if info, err := os.Stat(binary); binary == "" || err != nil || info.IsDir() {
		return
	}

	if ollamachild.Answering(address) {
		return
	}

	if keptBySystemd(hostPort, !starting) {
		if !starting {
			return
		}

		if _, err := userService("start", "ollama.service"); err == nil {
			until := time.Now().Add(serviceWait)

			for time.Now().Before(until) {
				if ollamachild.Answering(address) {
					return
				}

				time.Sleep(250 * time.Millisecond)
			}

			// Started by systemd and not answering yet: it is systemd's to
			// keep, and a second one beside it would only take its port.
			fmt.Fprintln(w, "Ollama was started as your own service and does not answer yet.")

			return
		}

		// Enabled, and systemd would not start it now: the assistant does.
	}

	// Asked again, after the looking above took its seconds: an install
	// may have begun meanwhile.
	if changedElsewhere() || (!starting && changing.Load() > 0) {
		return
	}

	started, err := ollamachild.Default.Start(binary, address)

	switch {
	case err != nil:
		fmt.Fprintf(w, "Ollama could not be started: %v\n", err)
	case started:
		fmt.Fprintf(w, "Ollama was not running, so the assistant started its own (%s) and will stop it when it closes.\n", binary)
	}
}

/*
 * keptBySystemd is whether the person's systemd has the service setup
 * wrote, enabled, for this address.
 *
 * remembered is for the watch: while a service stays stopped it would
 * otherwise run systemctl every twenty seconds to hear the same answer, so
 * a yes is kept for ten minutes. The start of the assistant always asks.
 */
func keptBySystemd(hostPort string, remembered bool) bool {
	if runtime.GOOS != "linux" || !usualOllamaAddress(hostPort) {
		return false
	}

	unit := ollamaUnit()
	if unit == "" {
		return false
	}

	if _, err := os.Stat(unit); err != nil {
		return false
	}

	if remembered && time.Since(systemdSaidYes) < 10*time.Minute {
		return true
	}

	if _, err := userService("is-enabled", "ollama.service"); err != nil {
		systemdSaidYes = time.Time{}

		return false
	}

	systemdSaidYes = time.Now()

	return true
}

// systemdSaidYes is when is-enabled last said yes (read and written under
// the keeping lock).
var systemdSaidYes time.Time

// usualOllamaAddress is the address the service setup writes listens on.
func usualOllamaAddress(hostPort string) bool {
	host, port, err := net.SplitHostPort(hostPort)

	return err == nil && port == usualOllamaPort && (host == "127.0.0.1" || strings.EqualFold(host, "localhost"))
}

// usualOllamaPort is Ollama's own; a test names its own here, so that it
// never asks anything of an Ollama that is really running.
var usualOllamaPort = "11434"

// watchEvery is how often the watch looks. A stat of one file when there
// is no Ollama of the assistant's own, nothing at all while its own child
// runs, one request to this computer otherwise (and, where a service of
// the person's is enabled and stopped, one systemctl every ten minutes).
var watchEvery = 20 * time.Second

/*
 * WatchOllama applies the rule again while the assistant runs, until ctx
 * ends.
 *
 * For what happens after the start: setup opened from the running
 * assistant's own settings is another process, and the Ollama it installs
 * and starts ends with it; the assistant that is still running then has to
 * start its own. The child's own keeper restarts a child that dies; this
 * is only for there being none.
 */
func WatchOllama(ctx context.Context, address func() string, w io.Writer) {
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			keepOllama(address(), w, false)
		}
	}
}

// StopOllama stops the Ollama the assistant started itself, if it did.
// One that was already running, or that systemd keeps, is not touched.
func StopOllama() { ollamachild.Default.Stop() }

/*
 * whileChanged is taken by an install or a removal of Ollama for as long as
 * its files are being changed; the returned func gives it back. The watch
 * starts nothing meanwhile: twenty seconds into an install it found the
 * program half-unpacked and started it.
 */
func whileChanged() func() {
	changing.Add(1)

	mark := changeMark()

	if mark != "" {
		mark += "." + strconv.Itoa(os.Getpid())

		if err := os.MkdirAll(filepath.Dir(mark), 0o755); err == nil {
			_ = os.WriteFile(mark, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600)
		}
	}

	var once sync.Once

	return func() {
		once.Do(func() {
			if changing.Add(-1) == 0 && mark != "" {
				_ = os.Remove(mark)
			}
		})
	}
}

var changing atomic.Int32

/*
 * changeMark is a file that says, to other processes of this program, that
 * Ollama's files are being changed. Setup opened from the running
 * assistant's settings is another process: the running one must not start
 * a half-unpacked program, and must let go of the files while they are
 * replaced. Beside the program, where both look.
 */
func changeMark() string {
	binary := ourOllama()
	if binary == "" {
		return ""
	}

	if runtime.GOOS == "windows" {
		// Beside the folder, which is replaced whole.
		return filepath.Dir(binary) + ".changing"
	}

	return filepath.Join(filepath.Dir(binary), ".pn-scripts-assistant-ollama.changing")
}

// changeTakes is how long a mark is believed at most. Putting the files in
// place takes a minute or two.
const changeTakes = 15 * time.Minute

/*
 * changedElsewhere is whether another process of this program is changing
 * Ollama's files.
 *
 * Each process has a mark of its own, named by its number, so one install
 * ending does not take away the mark of another. A mark whose process is
 * gone (a setup that was killed) holds nothing and is cleared at once; one
 * older than changeTakes is cleared too, in case the number went to some
 * other program meanwhile.
 */
func changedElsewhere() bool {
	mark := changeMark()
	if mark == "" {
		return false
	}

	marks, _ := filepath.Glob(mark + ".*")

	elsewhere := false

	for _, file := range marks {
		pid, err := strconv.Atoi(strings.TrimPrefix(file, mark+"."))
		if err != nil {
			continue
		}

		if pid == os.Getpid() {
			// This process's own: counted by changing while an install
			// runs here, and a leftover otherwise.
			if changing.Load() == 0 {
				_ = os.Remove(file)
			}

			continue
		}

		info, err := os.Stat(file)
		if err != nil {
			continue
		}

		if time.Since(info.ModTime()) >= changeTakes || !processAlive(pid) {
			_ = os.Remove(file)

			continue
		}

		elsewhere = true
	}

	return elsewhere
}

/*
 * letGoOfOllama has whatever runs the assistant's own Ollama stop before
 * its files are replaced, after the mark is up and this process's own
 * child is stopped. Written over while it ran, the program could not be
 * replaced at all on Linux ("text file busy"), and its folder could not be
 * moved on Windows.
 *
 * The service setup wrote is asked to stop; the install starts it again.
 * A service the person wrote is theirs and is not touched. An Ollama kept
 * by another process of this program goes when that process sees the mark,
 * within one look of its watch, and is waited for that long. One that
 * still answers after that is somebody's own, running from files of its
 * own, and the install goes on.
 */
func letGoOfOllama(w io.Writer) (stoppedService bool) {
	binary := ourOllama()
	if binary == "" {
		return false
	}

	// Nothing installed yet: nothing runs these files.
	if _, err := os.Stat(binary); err != nil {
		return false
	}

	if runtime.GOOS == "linux" {
		if body, err := os.ReadFile(ollamaUnit()); err == nil && strings.Contains(string(body), "ExecStart="+binary+" ") {
			if _, running := userService("is-active", "ollama.service"); running == nil {
				_, err := userService("stop", "ollama.service")

				stoppedService = err == nil
			}
		}
	}

	address := OllamaURL()

	if _, here := ollamachild.HostPort(address); !here || !ollamachild.Answering(address) {
		return stoppedService
	}

	fmt.Fprintln(w, "Waiting for the running Ollama to let go of its files.")

	until := time.Now().Add(watchEvery + 5*time.Second)

	for time.Now().Before(until) {
		if !ollamachild.Answering(address) {
			return stoppedService
		}

		time.Sleep(250 * time.Millisecond)
	}

	return stoppedService
}
