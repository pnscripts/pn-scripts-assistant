package preflight

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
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

	var once sync.Once

	return func() { once.Do(func() { changing.Add(-1) }) }
}

var changing atomic.Int32
