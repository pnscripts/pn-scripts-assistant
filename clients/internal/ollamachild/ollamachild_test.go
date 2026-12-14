package ollamachild

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

/*
 * Every test here runs a stand-in for the ollama program (testdata/standin,
 * built once): no model, no download, an address of the test's own. The
 * person's Ollama and their models are never part of it.
 */

var standIn string

func TestMain(m *testing.M) {
	// The process a test kills to see what its Ollama does: it keeps one
	// and waits to be killed.
	if os.Getenv("KEEPER_HELPER") == "1" {
		k := &Keeper{}

		if started, err := k.Start(os.Getenv("KEEPER_BINARY"), os.Getenv("KEEPER_ADDRESS")); err != nil || !started {
			fmt.Println("not started:", started, err)
			os.Exit(3)
		}

		fmt.Println("keeping")
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	}

	dir, err := os.MkdirTemp("", "pn-standin-ollama-")
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	name := "ollama"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}

	standIn = filepath.Join(dir, name)

	build := exec.Command("go", "build", "-o", standIn, "./testdata/standin")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")

	if out, err := build.CombinedOutput(); err != nil {
		fmt.Printf("the stand-in could not be built: %v\n%s", err, out)
		os.RemoveAll(dir)
		os.Exit(1)
	}

	code := m.Run()

	os.RemoveAll(dir)
	os.Exit(code)
}

// anAddress is a loopback address nothing listens on.
func anAddress(t *testing.T) string {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	addr := l.Addr().String()
	l.Close()

	return "http://" + addr
}

// aNote is where the stand-in writes what it was started with.
func aNote(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "note")
	t.Setenv("STANDIN_NOTE", path)

	return path
}

func noted(path, key string) []string {
	raw, _ := os.ReadFile(path)

	var out []string

	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(line, key+"="); ok {
			out = append(out, strings.TrimSpace(v))
		}
	}

	return out
}

func pidOf(t *testing.T, note, key string, nth int) int {
	t.Helper()

	got := noted(note, key)
	if len(got) <= nth {
		t.Fatalf("the stand-in noted %d %q lines, want at least %d", len(got), key, nth+1)
	}

	pid, err := strconv.Atoi(got[nth])
	if err != nil {
		t.Fatal(err)
	}

	return pid
}

func eventually(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()

	until := time.Now().Add(within)

	for time.Now().Before(until) {
		if ok() {
			return
		}

		time.Sleep(50 * time.Millisecond)
	}

	t.Fatalf("not within %s: %s", within, what)
}

func aKeeper(t *testing.T) *Keeper {
	t.Helper()

	k := &Keeper{StartWait: 20 * time.Second, StopWait: 3 * time.Second, Again: 300 * time.Millisecond}
	t.Cleanup(k.Stop)

	return k
}

func TestItStartsItsOwnOllamaAndStopsWhatItStarted(t *testing.T) {
	note, address := aNote(t), anAddress(t)
	t.Setenv("STANDIN_RUNNER", "1")

	k := aKeeper(t)

	started, err := k.Start(standIn, address)
	if err != nil || !started {
		t.Fatalf("started %v, %v", started, err)
	}

	if !Answering(address) || !k.Ours() {
		t.Fatal("it says it started Ollama, and nothing answers or it is not its own")
	}

	// On the address it was told, and that address only.
	if got := noted(note, "host"); len(got) != 1 || "http://"+got[0] != address {
		t.Errorf("the child listened on %v, want %s", got, address)
	}

	// A second start is the same child, not a second one.
	if again, err := k.Start(standIn, address); err != nil || !again {
		t.Fatalf("a second start: %v, %v", again, err)
	}

	if got := noted(note, "pid"); len(got) != 1 {
		t.Fatalf("%d children were started, want 1", len(got))
	}

	child, runner := pidOf(t, note, "pid", 0), 0

	eventually(t, "the runner was noted", 5*time.Second, func() bool { return len(noted(note, "runner")) == 1 })

	runner = pidOf(t, note, "runner", 0)

	if !alive(child) || !alive(runner) {
		t.Fatal("the child or its runner is not running")
	}

	k.Stop()

	if k.Ours() {
		t.Error("after a stop it still says the child is its own")
	}

	eventually(t, "the child and the runner it started are gone", 10*time.Second,
		func() bool { return !alive(child) && !alive(runner) })

	if Answering(address) {
		t.Error("something still answers on the address after the stop")
	}

	// A stop with nothing to stop does nothing, twice over.
	k.Stop()
	k.Stop()
}

// An Ollama that already answers is the person's own: never started over,
// never restarted, never stopped.
func TestAnOllamaAlreadyAnsweringIsLeftAlone(t *testing.T) {
	note := aNote(t)

	asked := 0

	theirs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++

		fmt.Fprint(w, `{"version":"0.41.0"}`)
	}))
	defer theirs.Close()

	k := aKeeper(t)

	started, err := k.Start(standIn, theirs.URL)
	if err != nil || started {
		t.Fatalf("with an Ollama answering: started %v, %v; want false and no error", started, err)
	}

	if k.Ours() {
		t.Error("it calls the person's Ollama its own")
	}

	if _, err := os.Stat(note); err == nil {
		t.Errorf("the program was run although an Ollama answered: %v", noted(note, "pid"))
	}

	k.Stop()

	if !Answering(theirs.URL) {
		t.Fatal("the person's Ollama no longer answers after the keeper's stop")
	}
}

// Nothing is started for another machine, or for a name that only may be
// this one.
func TestNothingIsStartedForAnAddressThatIsNotThisComputer(t *testing.T) {
	note := aNote(t)

	for _, address := range []string{
		"http://192.0.2.10:11434", "http://example.test:11434", "http://0.0.0.0:11434",
		"http://[2001:db8::1]:11434", "ftp://127.0.0.1:11434", "127.0.0.1:11434", "",
	} {
		k := aKeeper(t)

		if started, err := k.Start(standIn, address); started || err == nil {
			t.Errorf("%q: started %v, %v; want a refusal", address, started, err)
		}
	}

	if _, err := os.Stat(note); err == nil {
		t.Error("the program was run for an address that is not this computer")
	}

	for address, want := range map[string]string{
		"http://127.0.0.1:11434":  "127.0.0.1:11434",
		"http://localhost:11434/": "localhost:11434",
		"http://[::1]:7000":       "[::1]:7000",
		"http://127.0.0.1":        "127.0.0.1:11434",
	} {
		if got, ok := HostPort(address); !ok || got != want {
			t.Errorf("HostPort(%q) = %q, %v; want %q", address, got, ok, want)
		}
	}
}

// The child that dies is started again, and a stop still ends the new one.
func TestAChildThatDiesIsStartedAgain(t *testing.T) {
	note, address := aNote(t), anAddress(t)

	k := aKeeper(t)

	if started, err := k.Start(standIn, address); err != nil || !started {
		t.Fatalf("started %v, %v", started, err)
	}

	first := pidOf(t, note, "pid", 0)

	process, err := os.FindProcess(first)
	if err != nil {
		t.Fatal(err)
	}

	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}

	eventually(t, "a second child answers", 15*time.Second, func() bool {
		return len(noted(note, "serving")) == 2 && Answering(address) && k.Ours()
	})

	second := pidOf(t, note, "pid", 1)
	if second == first {
		t.Fatal("the same pid twice")
	}

	k.Stop()

	eventually(t, "the second child is gone", 10*time.Second, func() bool { return !alive(second) })
}

/*
 * The child died and the person's own Ollama took the address before it was
 * started again: theirs stays, nothing more is started, and the keeper's
 * stop does not touch it.
 */
func TestAnOllamaThatTakesTheAddressAfterTheChildDiedIsNotFought(t *testing.T) {
	note, address := aNote(t), anAddress(t)

	k := aKeeper(t)
	k.Again = 1500 * time.Millisecond

	if started, err := k.Start(standIn, address); err != nil || !started {
		t.Fatalf("started %v, %v", started, err)
	}

	first := pidOf(t, note, "pid", 0)

	process, _ := os.FindProcess(first)
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}

	hostPort, _ := HostPort(address)

	var listener net.Listener

	eventually(t, "the address is free for the person's own", 5*time.Second, func() bool {
		l, err := net.Listen("tcp", hostPort)
		if err != nil {
			return false
		}

		listener = l

		return true
	})

	theirs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"version":"0.41.0"}`)
	})}

	go theirs.Serve(listener)
	defer theirs.Close()

	eventually(t, "the keeper lets go", 10*time.Second, func() bool { return k.gone() })

	if k.Ours() {
		t.Error("it calls the person's Ollama its own")
	}

	if got := noted(note, "pid"); len(got) != 1 {
		t.Errorf("the child was started %d times, want 1: the address was taken", len(got))
	}

	if got := noted(note, "refused"); len(got) != 0 {
		t.Errorf("a child was started against the person's Ollama and refused the address %d times", len(got))
	}

	k.Stop()

	if !Answering(address) {
		t.Fatal("the person's Ollama no longer answers after the keeper's stop")
	}
}

// The child is given where to answer and room for three models, and none
// of the assistant's own keys.
func TestTheChildIsGivenNoneOfTheAssistantsKeys(t *testing.T) {
	note, address := aNote(t), anAddress(t)

	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-not-for-ollama")
	t.Setenv("OPENAI_API_KEY", "sk-not-for-ollama")
	t.Setenv("MAIL_PASSWORD", "not-for-ollama")
	t.Setenv("OLLAMA_MAX_LOADED_MODELS", "")
	t.Setenv("OLLAMA_MODELS", filepath.Join(t.TempDir(), "their-models"))
	t.Setenv("OLLAMA_HOST", "0.0.0.0:1")

	k := aKeeper(t)

	if started, err := k.Start(standIn, address); err != nil || !started {
		t.Fatalf("started %v, %v", started, err)
	}

	env := strings.Join(noted(note, "env"), "\n")

	for _, never := range []string{"not-for-ollama", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "MAIL_PASSWORD", "0.0.0.0"} {
		if strings.Contains(env, never) {
			t.Errorf("the child was given %s", never)
		}
	}

	hostPort, _ := HostPort(address)

	for _, want := range []string{"OLLAMA_HOST=" + hostPort, "OLLAMA_MAX_LOADED_MODELS=3", "OLLAMA_MODELS=" + os.Getenv("OLLAMA_MODELS")} {
		if !strings.Contains(env, want) {
			t.Errorf("the child was not given %s", want)
		}
	}
}

// A program that is not there, or that ends at once, is an error that says
// so, and nothing is left running.
func TestAProgramThatDoesNotRunIsSaid(t *testing.T) {
	address := anAddress(t)

	k := aKeeper(t)

	if started, err := k.Start(filepath.Join(t.TempDir(), "no-such-ollama"), address); started || err == nil {
		t.Errorf("a missing program: started %v, %v", started, err)
	}

	if k.Ours() || !k.gone() {
		t.Error("something is kept after a start that failed")
	}

	// One that cannot take the address (it is in use by something that is
	// not an Ollama and answers nothing).
	hostPort, _ := HostPort(address)

	squatter, err := net.Listen("tcp", hostPort)
	if err != nil {
		t.Fatal(err)
	}
	defer squatter.Close()

	note := aNote(t)

	started, err := k.Start(standIn, address)
	if started || err == nil {
		t.Errorf("an address in use: started %v, %v", started, err)
	}

	if err != nil && !strings.Contains(err.Error(), "address already in use") {
		t.Errorf("the error does not carry what the program said: %v", err)
	}

	eventually(t, "nothing is kept", 5*time.Second, func() bool { return !k.Ours() && k.gone() })

	if got := noted(note, "refused"); len(got) != 1 {
		t.Errorf("the program was tried %d times against a taken address, want once", len(got))
	}
}

/*
 * A killed assistant takes its Ollama with it: the kernel ends the child
 * (a parent-death signal on Linux, a job object on Windows). On other
 * systems nothing does, and no release installs Ollama there.
 */
func TestAnOllamaItStartedDoesNotOutliveAnAssistantThatWasKilled(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("the kernel ends the child only on Linux and Windows")
	}

	note, address := aNote(t), anAddress(t)
	t.Setenv("STANDIN_RUNNER", "1")

	assistant := exec.Command(os.Args[0], "-test.run=^$")
	assistant.Env = append(os.Environ(), "KEEPER_HELPER=1", "KEEPER_BINARY="+standIn, "KEEPER_ADDRESS="+address)

	if err := assistant.Start(); err != nil {
		t.Fatal(err)
	}

	killed := false

	defer func() {
		if !killed {
			assistant.Process.Kill()
			assistant.Wait()
		}
	}()

	eventually(t, "the assistant's Ollama answers", 30*time.Second, func() bool {
		return len(noted(note, "runner")) == 1 && Answering(address)
	})

	child, runner := pidOf(t, note, "pid", 0), pidOf(t, note, "runner", 0)

	// Killed, with no chance to stop anything itself.
	if err := assistant.Process.Kill(); err != nil {
		t.Fatal(err)
	}

	assistant.Wait()

	killed = true

	eventually(t, "the Ollama of a killed assistant is gone", 15*time.Second, func() bool {
		return !alive(child) && !Answering(address)
	})

	// Its runner as well where the system holds them together (Windows).
	// On Linux the runner is Ollama's own to stop when it is asked to end,
	// which the real program does and the stand-in does not.
	if runtime.GOOS == "windows" {
		eventually(t, "the runner is gone", 10*time.Second, func() bool { return !alive(runner) })
	} else if alive(runner) {
		if p, err := os.FindProcess(runner); err == nil {
			p.Kill()
		}
	}
}

/*
 * Asked to start while it is between two starts of its own child (the child
 * died a moment ago and is about to be started again), the keeper answers
 * when that child is there, which is a pause away. It used to wait for the
 * child's whole life, and then start a new one after it had been told to
 * stop.
 */
func TestAskedWhileTheChildIsBeingStartedAgainItDoesNotWaitOrOutliveAStop(t *testing.T) {
	note, address := aNote(t), anAddress(t)

	k := aKeeper(t)
	k.Again = time.Second

	if started, err := k.Start(standIn, address); err != nil || !started {
		t.Fatalf("started %v, %v", started, err)
	}

	process, _ := os.FindProcess(pidOf(t, note, "pid", 0))
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}

	eventually(t, "the child is gone and not yet started again", 2*time.Second, func() bool { return !k.Ours() })

	answered := make(chan bool, 1)

	go func() {
		started, _ := k.Start(standIn, address)
		answered <- started
	}()

	select {
	case started := <-answered:
		// Said to be its own only when it is: the child is there again.
		if !started || !k.Ours() || !Answering(address) {
			t.Errorf("it says %v with its child there %v, answering %v", started, k.Ours(), Answering(address))
		}
	case <-time.After(8 * time.Second):
		t.Error("a start asked for between two starts of the child waits for the child to end")
	}

	k.Stop()

	starts := len(noted(note, "pid"))

	// Past the moment a child would have been started again.
	time.Sleep(2500 * time.Millisecond)

	if got := len(noted(note, "pid")); got != starts {
		t.Errorf("after the stop a child was started again: %d starts, were %d", got, starts)
	}

	if Answering(address) || k.Ours() {
		t.Error("something of the keeper's answers after it was stopped")
	}
}

/*
 * Between two starts of its child, somebody else's Ollama takes the
 * address. The keeper ends, and a start asked for in that pause says what
 * is true: the Ollama answering is not the assistant's own.
 */
func TestAskedWhileAnotherOllamaTakesTheAddressItSaysNotItsOwn(t *testing.T) {
	note, address := aNote(t), anAddress(t)

	k := aKeeper(t)
	k.Again = 1500 * time.Millisecond

	if started, err := k.Start(standIn, address); err != nil || !started {
		t.Fatalf("started %v, %v", started, err)
	}

	process, _ := os.FindProcess(pidOf(t, note, "pid", 0))
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}

	eventually(t, "the child is gone", 2*time.Second, func() bool { return !k.Ours() })

	theirs := someoneElsesOllama(t, address)
	defer theirs.Close()

	started, err := k.Start(standIn, address)
	if err != nil || started {
		t.Errorf("with another Ollama on the address it says its own %v, %v", started, err)
	}

	if k.GaveUp() {
		t.Error("another Ollama taking the address is remembered as a program that does not run")
	}
}

// A start that a stop overtook is not a program that does not run.
func TestAStartOvertakenByAStopIsNotRememberedAsBroken(t *testing.T) {
	_, address := aNote(t), anAddress(t)

	for round := 0; round < 30; round++ {
		k := aKeeper(t)

		done := make(chan struct{})

		go func() {
			k.Start(standIn, address)
			close(done)
		}()

		time.Sleep(time.Duration(round%4) * 300 * time.Microsecond)
		k.Stop()
		<-done
		k.Stop()

		if k.GaveUp() {
			t.Fatalf("round %d: a start that was stopped is remembered as broken", round)
		}
	}
}

/*
 * The server is killed while a runner it started still holds its output
 * open (Ollama's runners write where the server writes). The keeper must
 * see the death all the same, end the runner and start the server again;
 * it used to wait for the runner, with no Ollama, for as long as that lived.
 */
func TestTheServerDyingIsSeenWhileItsRunnerHoldsTheOutput(t *testing.T) {
	note, address := aNote(t), anAddress(t)
	t.Setenv("STANDIN_RUNNER", "inherit")

	k := aKeeper(t)
	k.OutputWait = 500 * time.Millisecond

	if started, err := k.Start(standIn, address); err != nil || !started {
		t.Fatalf("started %v, %v", started, err)
	}

	eventually(t, "the runner was noted", 5*time.Second, func() bool { return len(noted(note, "runner")) == 1 })

	server, runner := pidOf(t, note, "pid", 0), pidOf(t, note, "runner", 0)

	process, _ := os.FindProcess(server)
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}

	eventually(t, "the server is started again", 15*time.Second, func() bool {
		return len(noted(note, "serving")) == 2 && Answering(address)
	})

	if alive(runner) {
		t.Error("the runner of the server that died is still running")
	}
}

// A program that does not run here is remembered as that, so that whoever
// looks again later does not start it for ever.
func TestAProgramThatDoesNotRunIsRemembered(t *testing.T) {
	note, address := aNote(t), anAddress(t)

	k := aKeeper(t)

	if k.GaveUp() {
		t.Fatal("a new keeper says it gave up")
	}

	hostPort, _ := HostPort(address)

	squatter, err := net.Listen("tcp", hostPort)
	if err != nil {
		t.Fatal(err)
	}

	if started, err := k.Start(standIn, address); started || err == nil {
		t.Fatalf("started %v, %v against a taken address", started, err)
	}

	if !k.GaveUp() {
		t.Error("a start that failed is not remembered")
	}

	// Asked for by name again (an install, the next start of the
	// assistant), it is tried again, and a start that works forgets.
	squatter.Close()

	if started, err := k.Start(standIn, address); err != nil || !started {
		t.Fatalf("started %v, %v", started, err)
	}

	if k.GaveUp() {
		t.Error("it still says it gave up while its child runs")
	}

	_ = note
}

// Nothing that looks like a key, a token or a password goes to the child,
// whatever it is called.
func TestNoKeyOfAnyNameGoesToTheChild(t *testing.T) {
	note, address := aNote(t), anAddress(t)

	for _, name := range []string{"BRAVE_SEARCH_KEY", "GITHUB_TOKEN", "SOME_SECRET", "SMTP_PASSWD", "MY_PASSWORD", "AWS_SECRET_ACCESS_KEY", "X_CREDENTIALS"} {
		t.Setenv(name, "not-for-ollama")
	}

	// Ollama's own settings are its own, whatever they are called.
	t.Setenv("OLLAMA_KEEP_ALIVE", "5m")

	k := aKeeper(t)

	if started, err := k.Start(standIn, address); err != nil || !started {
		t.Fatalf("started %v, %v", started, err)
	}

	env := strings.Join(noted(note, "env"), "\n")

	if strings.Contains(env, "not-for-ollama") {
		for _, line := range noted(note, "env") {
			if strings.Contains(line, "not-for-ollama") {
				t.Errorf("the child was given %s", line)
			}
		}
	}

	if !strings.Contains(env, "OLLAMA_KEEP_ALIVE=5m") {
		t.Error("the child was not given Ollama's own setting")
	}
}

// someoneElsesOllama answers on an address the way an Ollama the person
// runs would.
func someoneElsesOllama(t *testing.T, address string) *http.Server {
	t.Helper()

	hostPort, _ := HostPort(address)

	listener, err := net.Listen("tcp", hostPort)
	if err != nil {
		t.Fatal(err)
	}

	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"version":"0.41.0"}`)
	})}

	go server.Serve(listener)

	return server
}
