/*
 * Package ollamachild runs the program's own Ollama as a child process, on
 * machines where nothing else keeps it running.
 *
 * On a Linux desktop setup hands Ollama to the person's own systemd, which
 * starts it with the session. Not every machine has that: a container, a
 * desktop without user services, and every Windows, where Ollama is unpacked
 * for one person and nothing starts it at sign-in. There the assistant starts
 * "ollama serve" itself, on the loopback address it talks to, keeps it
 * running while the assistant is open, and stops it when the assistant
 * stops.
 *
 * Three rules, each with a test:
 *
 *   - An Ollama that already answers on the address is the person's own, or
 *     somebody else's. It is used as it is and never started, restarted or
 *     stopped from here.
 *   - Only what this started is stopped, and all of it: the server and the
 *     model runners it started. It does not outlive the assistant, also
 *     when the assistant is killed (the kernel ends it: a parent-death
 *     signal on Linux, a job object on Windows).
 *   - Nothing is started for an address that is not this computer.
 */
package ollamachild

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/sandbox"
)

// Default is the one keeper of a process: setup starts the child through it
// and the program that follows in the same process goes on keeping it.
var Default = &Keeper{}

// ErrNotThisComputer is an address the child is never started for.
var ErrNotThisComputer = errors.New("the address is not on this computer, so no Ollama is started for it")

// Keeper starts, watches and stops one child.
type Keeper struct {
	// Log is told what happens, in plain words; nil is silence.
	Log func(line string)

	// How long a start may take, how long a stop waits before it ends the
	// child by force, and the pause before a child that died is started
	// again. Zero means the usual: 30 s, 5 s, 2 s.
	StartWait, StopWait, Again time.Duration

	// OutputWait is how long the child's output is waited for after the
	// child itself has ended (a runner it started may still hold it
	// open). Zero means 3 s.
	OutputWait time.Duration

	mu       sync.Mutex
	binary   string
	address  string
	cmd      *exec.Cmd
	held     holder
	done     chan struct{}
	stopping bool

	// served is whether the child has answered: one that ends before it
	// ever did is a start that failed, said once, and not tried again.
	served bool

	// gaveUp: see GaveUp.
	gaveUp bool

	tail tail
}

// GaveUp is whether the last start failed, or the child died too often
// to be started again. Asking for a start by name tries again.
func (k *Keeper) GaveUp() bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	return k.gaveUp
}

func (k *Keeper) say(format string, args ...any) {
	if k.Log != nil {
		k.Log(fmt.Sprintf(format, args...))
	}
}

func orUsual(d, usual time.Duration) time.Duration {
	if d > 0 {
		return d
	}

	return usual
}

/*
 * HostPort is the host and port of an Ollama address when it is this
 * computer's own loopback, and false otherwise.
 *
 * A name is not resolved: "localhost" and a loopback number are this
 * computer, and anything else is treated as another machine, whatever it
 * would resolve to today.
 */
func HostPort(address string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}

	host, port := u.Hostname(), u.Port()
	if port == "" {
		// Ollama's own port when none is written.
		port = "11434"
	}

	if !strings.EqualFold(host, "localhost") {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return "", false
		}
	}

	return net.JoinHostPort(host, port), true
}

// Answering is whether an Ollama answers on the address now.
func Answering(address string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(strings.TrimSpace(address), "/")+"/api/version", nil)
	if err != nil {
		return false
	}

	// Its own client: no proxy from the environment stands between this
	// program and an address on this computer.
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}

	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	return resp.StatusCode == http.StatusOK
}

// Ours is whether a child this keeper started is running.
func (k *Keeper) Ours() bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	return k.cmd != nil
}

// answered marks the running child as one that has answered, and says
// whether there still is one.
func (k *Keeper) answered() bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.cmd == nil {
		return false
	}

	k.served = true

	return true
}

/*
 * Start makes sure an Ollama answers on the address, starting the binary as
 * a child when nothing does.
 *
 * started is true only when the Ollama answering is this keeper's child.
 * An Ollama that already answers, or that takes the address while the
 * child is starting, is left alone: started is false and there is no error.
 */
func (k *Keeper) Start(binary, address string) (started bool, err error) {
	hostPort, here := HostPort(address)
	if !here {
		return false, ErrNotThisComputer
	}

	/*
	 * A keeper already at work is waited for, briefly, and then believed.
	 * It has a child that answers: the Ollama is this program's own. It has
	 * none at this moment: it is between two starts (the child died and is
	 * about to be started again) or on its way out after a stop, and either
	 * is over within the pause plus one start. Waiting on its end instead
	 * waited for the child's whole life, and then started another child
	 * after a stop; and saying "its own" during the pause was wrong when
	 * somebody else's Ollama took the address meanwhile.
	 */
	patience := time.Now().Add(orUsual(k.Again, 2*time.Second) + orUsual(k.StartWait, 30*time.Second))

	for {
		k.mu.Lock()

		live := k.done != nil

		if live {
			select {
			case <-k.done:
				live = false
			default:
			}
		}

		if !live {
			break
		}

		cmd, kept := k.cmd, k.address
		k.mu.Unlock()

		if cmd != nil && Answering(kept) {
			k.mu.Lock()
			same := k.cmd == cmd
			k.mu.Unlock()

			if same {
				return true, nil
			}
		}

		if time.Now().After(patience) {
			return cmd != nil, nil
		}

		time.Sleep(50 * time.Millisecond)
	}

	if Answering(address) {
		k.mu.Unlock()

		return false, nil
	}

	if info, statErr := os.Stat(binary); statErr != nil || info.IsDir() {
		k.mu.Unlock()

		return false, fmt.Errorf("there is no Ollama program at %s", binary)
	}

	k.binary, k.address, k.stopping, k.served, k.gaveUp = binary, address, false, false, false
	k.done = make(chan struct{})

	first := make(chan error, 1)

	go k.keep(hostPort, first, k.done)

	k.mu.Unlock()

	if err := <-first; err != nil {
		// A stop that overtook the start is not a program that does not
		// run.
		if !errors.Is(err, errStopped) {
			k.giveUp()
		}

		return false, err
	}

	// It runs; whether it is the one answering is the next question.
	deadline := time.Now().Add(orUsual(k.StartWait, 30*time.Second))

	for time.Now().Before(deadline) {
		if Answering(address) {
			// A child that lost the address to somebody else's Ollama
			// ends at once with "address already in use": give it a
			// moment to do so before calling the answer its own.
			time.Sleep(300 * time.Millisecond)

			if k.answered() {
				k.say("Ollama was started by the assistant and answers at %s.", address)

				return true, nil
			}

			return false, nil
		}

		if !k.Ours() && k.gone() {
			if Answering(address) {
				return false, nil
			}

			if k.told() {
				return false, errStopped
			}

			k.giveUp()

			return false, fmt.Errorf("Ollama was started and stopped again at once: %s", k.tail.String())
		}

		time.Sleep(200 * time.Millisecond)
	}

	k.Stop()
	k.giveUp()

	return false, fmt.Errorf("Ollama was started but did not answer at %s in time: %s", address, k.tail.String())
}

// errStopped is a start that a stop overtook.
var errStopped = errors.New("stopped before it started")

// told is whether the keeper has been told to stop.
func (k *Keeper) told() bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	return k.stopping
}

func (k *Keeper) giveUp() {
	k.mu.Lock()
	k.gaveUp = true
	k.mu.Unlock()
}

// gone is whether the keeping goroutine has ended.
func (k *Keeper) gone() bool {
	k.mu.Lock()
	done := k.done
	k.mu.Unlock()

	if done == nil {
		return true
	}

	select {
	case <-done:
		return true
	default:
		return false
	}
}

/*
 * keep starts the child, waits for it, and starts it again when it died
 * while nothing else answers.
 *
 * One goroutine, locked to its thread for as long as it lives: on Linux
 * the kernel ends the child when the thread that started it ends, which is
 * how a killed assistant takes its Ollama with it, and it must not fire
 * because the Go runtime retired a thread.
 */
func (k *Keeper) keep(hostPort string, first chan<- error, done chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(done)

	told := false

	tell := func(err error) {
		if !told {
			told = true
			first <- err
		}
	}

	var diedAt []time.Time

	for {
		k.mu.Lock()

		if k.stopping {
			k.mu.Unlock()
			tell(errStopped)

			return
		}

		cmd := exec.Command(k.binary, "serve")
		cmd.Env = childEnv(hostPort)
		cmd.Stdin = nil
		cmd.Stdout, cmd.Stderr = &k.tail, &k.tail

		/*
		 * The child's end is the server's end, not the end of everything
		 * that holds its output. A runner the server started writes where
		 * the server writes; with the server killed and a runner left, a
		 * wait for the output to close lasted as long as the runner, with
		 * nothing answering and nothing started again.
		 */
		cmd.WaitDelay = orUsual(k.OutputWait, 3*time.Second)
		prepare(cmd)

		if err := cmd.Start(); err != nil {
			k.mu.Unlock()
			tell(fmt.Errorf("Ollama could not be started: %w", err))

			return
		}

		held, err := hold(cmd)
		if err != nil {
			// Not held together, it could outlive this program: it is
			// not run at all.
			end(cmd, nil)
			_ = cmd.Wait()
			k.mu.Unlock()
			tell(fmt.Errorf("Ollama could not be kept with the assistant, so it was not started: %w", err))

			return
		}

		k.held = held
		k.cmd = cmd
		k.mu.Unlock()

		tell(nil)

		_ = cmd.Wait()

		k.mu.Lock()
		held, stopping, served := k.held, k.stopping, k.served
		k.cmd, k.held = nil, nil
		k.mu.Unlock()

		// Whatever the child started goes with it, however it ended.
		sweep(cmd, held)

		// Stopped on purpose, or it never answered: a start that failed
		// is said by Start and not repeated.
		if stopping || !served {
			return
		}

		// Somebody else's Ollama has the address now: it is theirs, and
		// this keeper is finished.
		if Answering(k.address) {
			k.say("Another Ollama answers at %s now, so the assistant's own is not started again.", k.address)

			return
		}

		// Five deaths in ten minutes is a program that does not run here;
		// starting it for ever would only heat the machine.
		now := time.Now()
		diedAt = append(diedAt, now)

		recent := 0

		for _, at := range diedAt {
			if now.Sub(at) < 10*time.Minute {
				recent++
			}
		}

		if recent >= 5 {
			k.say("Ollama stopped five times in ten minutes and is not started again: %s", k.tail.String())
			k.giveUp()

			return
		}

		k.say("Ollama stopped by itself and is started again: %s", k.tail.String())

		if !k.pause(orUsual(k.Again, 2*time.Second)) {
			return
		}

		if Answering(k.address) {
			return
		}
	}
}

// pause waits, and says false when a stop came meanwhile.
func (k *Keeper) pause(d time.Duration) bool {
	until := time.Now().Add(d)

	for time.Now().Before(until) {
		k.mu.Lock()
		stopping := k.stopping
		k.mu.Unlock()

		if stopping {
			return false
		}

		time.Sleep(50 * time.Millisecond)
	}

	return true
}

/*
 * Stop ends the child this keeper started, and nothing else.
 *
 * Asked to end first, so Ollama can stop its model runners and let go of
 * the memory in its own order; ended by force after a few seconds. With no
 * child of its own it does nothing: an Ollama somebody else runs on the
 * address is never touched.
 */
func (k *Keeper) Stop() {
	k.mu.Lock()
	k.stopping = true
	cmd, held, done := k.cmd, k.held, k.done
	k.mu.Unlock()

	if done == nil {
		return
	}

	if cmd != nil {
		ask(cmd, held)

		select {
		case <-done:
		case <-time.After(orUsual(k.StopWait, 5*time.Second)):
			end(cmd, held)
			<-done
		}

		k.say("The Ollama the assistant started was stopped.")
	} else {
		<-done
	}

	k.mu.Lock()
	if k.done == done {
		k.done = nil
	}
	k.mu.Unlock()
}

/*
 * childEnv is what the child is given: the person's environment without
 * anything that looks like a credential (the assistant's own keys are not
 * Ollama's business), the address to answer on, and room for the three
 * models the assistant uses side by side unless the person set their own.
 * Where the models are kept is left as the person has it (OLLAMA_MODELS,
 * or Ollama's own folder in their home).
 */
func childEnv(hostPort string) []string {
	extra := []string{"OLLAMA_HOST=" + hostPort}

	if os.Getenv("OLLAMA_MAX_LOADED_MODELS") == "" {
		extra = append(extra, "OLLAMA_MAX_LOADED_MODELS=3")
	}

	return sandbox.Scrubbed(withoutSecrets(os.Environ()), extra...)
}

/*
 * withoutSecrets drops what is a key, a token or a password by its name,
 * whatever service it is for. The sandbox's own list knows the usual
 * shapes; this is wider on purpose, because nothing Ollama needs is called
 * that, and a key of the assistant's with an unusual name (the search key)
 * went through. Ollama's own settings stay, whatever they are called.
 */
func withoutSecrets(env []string) []string {
	kept := make([]string, 0, len(env))

	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(name)

		if !strings.HasPrefix(upper, "OLLAMA_") {
			secret := false

			for _, mark := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "PASSWD", "CREDENTIAL"} {
				if strings.Contains(upper, mark) {
					secret = true

					break
				}
			}

			if secret {
				continue
			}
		}

		kept = append(kept, kv)
	}

	return kept
}

// tail keeps the end of what the child printed, for saying why it stopped.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

const tailBytes = 4096

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.buf = append(t.buf, p...)
	if len(t.buf) > tailBytes {
		t.buf = t.buf[len(t.buf)-tailBytes:]
	}

	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()

	lines := strings.Split(strings.TrimSpace(string(t.buf)), "\n")
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}

	said := strings.TrimSpace(strings.Join(lines, " | "))
	if said == "" {
		return "it said nothing"
	}

	return said
}
