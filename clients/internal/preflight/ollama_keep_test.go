package preflight

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/ollamachild"
)

/*
 * The assistant's own Ollama: started by it where nothing else would,
 * stopped by it, and never in the way of one the person runs (1.6.0,
 * ADR 0011).
 *
 * Every test here runs the stand-in from package ollamachild (no model, no
 * download) on an address of its own, in a home of its own. The systemctl
 * of the machine is never run: a recorder stands where it would be.
 */

var (
	standInOnce sync.Once
	standInPath string
	standInErr  error
)

// standIn builds the stand-in ollama once for the package.
func standIn(t *testing.T) string {
	t.Helper()

	standInOnce.Do(func() {
		dir, err := os.MkdirTemp("", "pn-preflight-standin-")
		if err != nil {
			standInErr = err

			return
		}

		standInPath = filepath.Join(dir, "ollama-standin")
		if runtime.GOOS == "windows" {
			standInPath += ".exe"
		}

		build := exec.Command("go", "build", "-o", standInPath, "../ollamachild/testdata/standin")
		build.Env = append(os.Environ(), "CGO_ENABLED=0")

		if out, err := build.CombinedOutput(); err != nil {
			standInErr = fmt.Errorf("the stand-in could not be built: %v\n%s", err, out)
		}
	})

	if standInErr != nil {
		t.Fatal(standInErr)
	}

	return standInPath
}

func TestMain(m *testing.M) {
	/*
	 * No test of this package talks to an Ollama it did not make. Unless a
	 * test names an address of its own, Ollama's address is one on this
	 * computer where nothing listens, never the usual one, where the
	 * machine's own Ollama may be running.
	 */
	if os.Getenv("OLLAMA_BASE_URL") == "" && os.Getenv("PN_SCRIPTS_ASSISTANT_LIVE_INSTALL") == "" {
		if l, err := net.Listen("tcp", "127.0.0.1:0"); err == nil {
			os.Setenv("OLLAMA_BASE_URL", "http://"+l.Addr().String())
			l.Close()
		}
	}

	// And none asks the machine's own systemd for anything: a test that
	// needs a systemd has its own (aKeptMachine).
	userService = func(args ...string) ([]byte, error) {
		return []byte("no systemd in a test\n"), errors.New("no systemd in a test")
	}

	code := m.Run()

	ollamachild.Default.Stop()

	if standInPath != "" {
		os.RemoveAll(filepath.Dir(standInPath))
	}

	os.Exit(code)
}

type keptMachine struct {
	home, address, hostPort, note string

	mu       sync.Mutex
	asked    [][]string
	services func(args []string) error
}

func (m *keptMachine) calls() [][]string {
	m.mu.Lock()
	defer m.mu.Unlock()

	return append([][]string{}, m.asked...)
}

// aKeptMachine is a home, an address and a systemd that belong to the test.
// With installed, the stand-in is where setup puts Ollama.
func aKeptMachine(t *testing.T, installed bool) *keptMachine {
	t.Helper()

	program := standIn(t)

	m := &keptMachine{home: t.TempDir()}

	t.Setenv("HOME", m.home)
	t.Setenv("USERPROFILE", m.home)
	t.Setenv("LOCALAPPDATA", filepath.Join(m.home, "AppData", "Local"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(m.home, ".cache"))
	t.Setenv("OLLAMA_MODELS", filepath.Join(m.home, "models"))

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	m.hostPort = l.Addr().String()
	m.address = "http://" + m.hostPort
	l.Close()

	t.Setenv("OLLAMA_BASE_URL", m.address)

	m.note = filepath.Join(t.TempDir(), "note")
	t.Setenv("STANDIN_NOTE", m.note)

	// No systemd of the person's unless the test says so.
	m.services = func([]string) error { return errors.New("Failed to connect to bus: No medium found") }

	was, settles, wait := userService, serviceSettles, serviceWait

	userService = func(args ...string) ([]byte, error) {
		m.mu.Lock()
		m.asked = append(m.asked, args)
		say := m.services
		m.mu.Unlock()

		if err := say(args); err != nil {
			return []byte(err.Error() + "\n"), err
		}

		return nil, nil
	}

	serviceSettles, serviceWait = 0, 3*time.Second

	t.Cleanup(func() {
		ollamachild.Default.Stop()

		userService, serviceSettles, serviceWait = was, settles, wait
	})

	if installed {
		ours := ourOllama()

		if err := os.MkdirAll(filepath.Dir(ours), 0o755); err != nil {
			t.Fatal(err)
		}

		body, err := os.ReadFile(program)
		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(ours, body, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	return m
}

func noteLines(path, key string) []string {
	raw, _ := os.ReadFile(path)

	var out []string

	for _, line := range strings.Split(string(raw), "\n") {
		if v, ok := strings.CutPrefix(line, key+"="); ok {
			out = append(out, strings.TrimSpace(v))
		}
	}

	return out
}

func within(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()

	until := time.Now().Add(d)

	for time.Now().Before(until) {
		if ok() {
			return
		}

		time.Sleep(50 * time.Millisecond)
	}

	t.Fatalf("not within %s: %s", d, what)
}

// The failure this is for: no user services, so nothing kept Ollama
// running, and the first question had nothing to answer it.
func TestWhereNothingElseKeepsOllamaTheAssistantStartsItsOwn(t *testing.T) {
	m := aKeptMachine(t, true)

	var log strings.Builder

	if err := startOllama(ourOllama(), &log); err != nil {
		t.Fatal(err)
	}

	if !ollamachild.Answering(m.address) || !ollamachild.Default.Ours() {
		t.Fatalf("nothing answers after the install started it:\n%s", log.String())
	}

	if !strings.Contains(log.String(), "the assistant starts it when it opens and stops it when it closes") {
		t.Errorf("the install does not say who keeps it running:\n%s", log.String())
	}

	// Its own address, and the person's models folder as they set it.
	if got := noteLines(m.note, "host"); len(got) != 1 || got[0] != m.hostPort {
		t.Errorf("it listens on %v, want %s", got, m.hostPort)
	}

	if env := strings.Join(noteLines(m.note, "env"), "\n"); !strings.Contains(env, "OLLAMA_MODELS="+filepath.Join(m.home, "models")) {
		t.Error("the child was not given the person's models folder")
	}

	StopOllama()

	if ollamachild.Answering(m.address) {
		t.Error("it still answers after the assistant stopped it")
	}
}

// Off Ollama's usual address the service is not the answer at all: it
// listens on the usual one only. systemd is not asked.
func TestTheServiceIsOnlyForOllamasUsualAddress(t *testing.T) {
	m := aKeptMachine(t, true)
	m.services = func([]string) error { return nil }

	if err := startOllama(ourOllama(), io.Discard); err != nil {
		t.Fatal(err)
	}

	if calls := m.calls(); len(calls) != 0 {
		t.Errorf("systemd was asked %v for an address its service does not listen on", calls)
	}

	if !ollamachild.Default.Ours() {
		t.Error("nothing was started for the address in use")
	}
}

// With user services, on the usual address, the person's systemd keeps it,
// as before, and the assistant starts nothing of its own.
func TestWithUserServicesTheServiceKeepsIt(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("user services are a Linux matter")
	}

	m := aKeptMachine(t, true)
	m.services = func([]string) error { return nil }

	_, port, _ := net.SplitHostPort(m.hostPort)

	was := usualOllamaPort
	usualOllamaPort = port

	t.Cleanup(func() { usualOllamaPort = was })

	var log strings.Builder

	if err := startOllama(ourOllama(), &log); err != nil {
		t.Fatal(err)
	}

	want := [][]string{{"daemon-reload"}, {"enable", "ollama.service"}, {"restart", "ollama.service"}}

	if got := m.calls(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("systemd was asked %v, want %v", got, want)
	}

	if ollamachild.Default.Ours() {
		t.Error("a child was started beside the service")
	}

	unit, err := os.ReadFile(ollamaUnit())
	if err != nil || !strings.Contains(string(unit), "ExecStart="+ourOllama()+" serve") {
		t.Errorf("the service was not written: %v\n%s", err, unit)
	}

	if !strings.Contains(log.String(), "will start with your session") {
		t.Errorf("the install does not say so:\n%s", log.String())
	}
}

// A systemd that will not take it leaves no service behind to say it did.
func TestAServiceThatWasNotTakenIsNotLeftBehind(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("user services are a Linux matter")
	}

	m := aKeptMachine(t, true)

	_, port, _ := net.SplitHostPort(m.hostPort)

	was := usualOllamaPort
	usualOllamaPort = port

	t.Cleanup(func() { usualOllamaPort = was })

	var log strings.Builder

	if err := startOllama(ourOllama(), &log); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(ollamaUnit()); err == nil {
		t.Error("the service file is still there, and nothing keeps it")
	}

	if !ollamachild.Default.Ours() || !ollamachild.Answering(m.address) {
		t.Errorf("the assistant did not start its own:\n%s", log.String())
	}

	if !strings.Contains(log.String(), "No medium found") {
		t.Errorf("what systemd said is not shown:\n%s", log.String())
	}
}

func TestWhenTheAssistantStartsItStartsItsOwnOllama(t *testing.T) {
	m := aKeptMachine(t, true)

	var log strings.Builder

	KeepOllamaRunning(m.address, &log)

	if !ollamachild.Default.Ours() || !ollamachild.Answering(m.address) {
		t.Fatalf("nothing was started:\n%s", log.String())
	}

	if !strings.Contains(log.String(), "the assistant started its own") {
		t.Errorf("it does not say what it did:\n%s", log.String())
	}

	// Asked again, there is still one.
	KeepOllamaRunning(m.address, &log)

	if got := noteLines(m.note, "pid"); len(got) != 1 {
		t.Errorf("%d were started, want 1", len(got))
	}
}

// The person's own Ollama, already answering: used as it is, and still
// there after the assistant has stopped.
func TestAnOllamaThePersonRunsIsNeverTouched(t *testing.T) {
	m := aKeptMachine(t, true)

	listener, err := net.Listen("tcp", m.hostPort)
	if err != nil {
		t.Fatal(err)
	}

	theirs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"version":"0.41.0"}`)
	})}

	go theirs.Serve(listener)
	defer theirs.Close()

	var log strings.Builder

	KeepOllamaRunning(m.address, &log)

	if err := startOllama(ourOllama(), &log); err != nil {
		t.Fatal(err)
	}

	if ollamachild.Default.Ours() {
		t.Error("the assistant calls the person's Ollama its own")
	}

	if _, err := os.Stat(m.note); err == nil {
		t.Errorf("the assistant ran its own program beside the person's: %v", noteLines(m.note, "pid"))
	}

	if calls := m.calls(); len(calls) != 0 {
		t.Errorf("systemd was asked %v", calls)
	}

	StopOllama()

	if !ollamachild.Answering(m.address) {
		t.Fatal("the person's Ollama does not answer after the assistant stopped")
	}
}

// An Ollama the person installed themselves is theirs to run: with none of
// the assistant's own installed, nothing is started, whatever is on PATH.
func TestACopyThePersonInstalledIsNotStartedForThem(t *testing.T) {
	m := aKeptMachine(t, false)

	theirs := t.TempDir()

	body, _ := os.ReadFile(standIn(t))

	name := "ollama"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}

	if err := os.WriteFile(filepath.Join(theirs, name), body, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", theirs)

	var log strings.Builder

	KeepOllamaRunning(m.address, &log)

	if ollamachild.Default.Ours() || ollamachild.Answering(m.address) || log.Len() != 0 {
		t.Errorf("something was started or said: %q", log.String())
	}

	if _, err := os.Stat(m.note); err == nil {
		t.Error("the person's program was run")
	}
}

func TestNothingIsStartedForAnOllamaOnAnotherComputer(t *testing.T) {
	m := aKeptMachine(t, true)

	var log strings.Builder

	KeepOllamaRunning("http://192.0.2.7:11434", &log)

	if ollamachild.Default.Ours() || log.Len() != 0 {
		t.Errorf("something was started or said: %q", log.String())
	}

	if _, err := os.Stat(m.note); err == nil {
		t.Error("the program was run")
	}
}

/*
 * The service setup wrote, enabled: systemd keeps it. The assistant asks
 * it to start once, when it starts itself, and starts nothing of its own;
 * while it runs it leaves a stopped service stopped.
 */
func TestAnEnabledServiceIsSystemdsToKeep(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("user services are a Linux matter")
	}

	m := aKeptMachine(t, true)

	_, port, _ := net.SplitHostPort(m.hostPort)

	was := usualOllamaPort
	usualOllamaPort = port

	t.Cleanup(func() { usualOllamaPort = was })

	if err := os.MkdirAll(filepath.Dir(ollamaUnit()), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(ollamaUnit(), []byte("[Service]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var service *http.Server

	defer func() {
		if service != nil {
			service.Close()
		}
	}()

	m.services = func(args []string) error {
		if args[0] != "start" {
			return nil
		}

		// systemd starts the service: something answers on the address.
		listener, err := net.Listen("tcp", m.hostPort)
		if err != nil {
			return err
		}

		service = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"version":"0.40.17"}`)
		})}

		go service.Serve(listener)

		return nil
	}

	// While running, with the service stopped: left stopped.
	keepOllama(m.address, io.Discard, false)

	if got, want := fmt.Sprint(m.calls()), "[[is-enabled ollama.service]]"; got != want {
		t.Errorf("while running, systemd was asked %s, want %s", got, want)
	}

	if ollamachild.Default.Ours() || ollamachild.Answering(m.address) {
		t.Fatal("a service the person stopped was started again, or a child beside it")
	}

	// At the start: asked once.
	var log strings.Builder

	KeepOllamaRunning(m.address, &log)

	if got, want := fmt.Sprint(m.calls()[1:]), "[[is-enabled ollama.service] [start ollama.service]]"; got != want {
		t.Errorf("at the start, systemd was asked %s, want %s", got, want)
	}

	if ollamachild.Default.Ours() {
		t.Error("a child was started beside the service")
	}

	if _, err := os.Stat(m.note); err == nil {
		t.Error("the assistant ran the program itself")
	}

	if !ollamachild.Answering(m.address) || log.Len() != 0 {
		t.Errorf("the service does not answer, or something was said: %q", log.String())
	}
}

// Setup opened from the running assistant is another process, and the
// Ollama it starts ends with it. The assistant that is still running then
// starts its own.
func TestWhileItRunsTheAssistantStartsOllamaWhenThereIsNone(t *testing.T) {
	m := aKeptMachine(t, false)

	was := watchEvery
	watchEvery = 100 * time.Millisecond

	t.Cleanup(func() { watchEvery = was })

	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan struct{})

	var (
		mu  sync.Mutex
		log strings.Builder
	)

	go func() {
		defer close(done)

		WatchOllama(ctx, func() string { return m.address }, writerFunc(func(p []byte) (int, error) {
			mu.Lock()
			defer mu.Unlock()

			return log.Write(p)
		}))
	}()

	// Nothing installed: nothing happens.
	time.Sleep(400 * time.Millisecond)

	if ollamachild.Default.Ours() {
		t.Fatal("something was started with nothing installed")
	}

	// Setup installs it (and its own process has ended).
	body, _ := os.ReadFile(standIn(t))

	if err := os.MkdirAll(filepath.Dir(ourOllama()), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(ourOllama(), body, 0o755); err != nil {
		t.Fatal(err)
	}

	within(t, "the assistant starts its own", 15*time.Second, func() bool {
		return ollamachild.Default.Ours() && ollamachild.Answering(m.address)
	})

	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the watch did not end with its context")
	}

	mu.Lock()
	said := log.String()
	mu.Unlock()

	if !strings.Contains(said, "the assistant started its own") {
		t.Errorf("it does not say what it did: %q", said)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// Removing Ollama stops the one the assistant keeps before its files go.
func TestRemovingOllamaStopsTheAssistantsOwnFirst(t *testing.T) {
	m := aKeptMachine(t, true)

	KeepOllamaRunning(m.address, io.Discard)

	if !ollamachild.Default.Ours() {
		t.Fatal("nothing was started")
	}

	var log strings.Builder

	if err := removeOllama(&log); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}

	if ollamachild.Default.Ours() || ollamachild.Answering(m.address) {
		t.Error("it still runs after it was removed")
	}

	if _, err := os.Stat(ourOllama()); err == nil {
		t.Error("the program is still there")
	}
}

/*
 * What setup installs is found by the program that installed it. On a new
 * account ~/.local/bin is not on a desktop program's PATH, and the step
 * after installing Ollama ("ollama pull") failed with "executable file not
 * found".
 */
func TestWhatSetupInstalledIsFoundByTheProgram(t *testing.T) {
	aKeptMachine(t, true)

	elsewhere := t.TempDir()
	t.Setenv("PATH", elsewhere)

	if _, err := exec.LookPath("ollama"); err == nil {
		t.Fatal("the test's PATH already has an ollama")
	}

	PutOwnProgramsOnPath()

	found, err := exec.LookPath("ollama")
	if err != nil || found != ourOllama() {
		t.Fatalf("found %q, %v; want %s", found, err, ourOllama())
	}

	// Once, however often it is asked.
	PutOwnProgramsOnPath()

	if got := strings.Count(os.Getenv("PATH"), filepath.Dir(ourOllama())); got != 1 {
		t.Errorf("the folder is on PATH %d times", got)
	}

	// And last: a copy the person put on their PATH is still found first.
	body, _ := os.ReadFile(ourOllama())

	name := filepath.Base(ourOllama())
	if err := os.WriteFile(filepath.Join(elsewhere, name), body, 0o755); err != nil {
		t.Fatal(err)
	}

	if found, _ := exec.LookPath("ollama"); found != filepath.Join(elsewhere, name) {
		t.Errorf("found %q, want the person's own in %s", found, elsewhere)
	}
}

/*
 * Windows (1.6.0): the release's standalone zip, for one person, with no
 * installer and no administrator.
 */

func TestOllamaForWindowsIsPinnedToTheSameReleaseAndAChecksum(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		p, err := ollamaProgramFor("windows", arch)
		if err != nil {
			t.Errorf("windows/%s: %v", arch, err)

			continue
		}

		if !strings.HasSuffix(p.URL, "/download/"+OllamaVersion+"/ollama-windows-"+arch+".zip") || strings.Contains(p.URL, "/latest/") {
			t.Errorf("windows/%s comes from %s", arch, p.URL)
		}

		if p.Algorithm != "sha256" || !hexDigest.MatchString(p.Sum) {
			t.Errorf("windows/%s has no whole SHA-256: %+v", arch, p)
		}

		// The size is the download's bound.
		if p.Size < 100<<20 || p.Size > mostBytes {
			t.Errorf("windows/%s is said to be %d bytes", arch, p.Size)
		}

		if err := allowed(p.URL); err != nil {
			t.Error(err)
		}

		linux, _ := ollamaProgramFor("linux", arch)
		if linux.Sum == p.Sum {
			t.Errorf("windows/%s carries the Linux digest", arch)
		}
	}

	for _, nowhere := range [][2]string{{"darwin", "arm64"}, {"windows", "386"}, {"linux", "riscv64"}} {
		if _, err := ollamaProgramFor(nowhere[0], nowhere[1]); err == nil {
			t.Errorf("%s/%s has a pinned Ollama, and nothing here installs one", nowhere[0], nowhere[1])
		}
	}
}

type zipped struct {
	name string
	body []byte
}

func aZip(t *testing.T, entries []zipped) []byte {
	t.Helper()

	var packed bytes.Buffer

	w := zip.NewWriter(&packed)

	for _, e := range entries {
		header := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		header.SetMode(0o755)

		f, err := w.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := f.Write(e.body); err != nil {
			t.Fatal(err)
		}
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	return packed.Bytes()
}

// theWindowsRelease is a zip made the way the release is: the program at
// the top, its libraries under lib/ollama.
func theWindowsRelease(t *testing.T) []byte {
	t.Helper()

	program, err := os.ReadFile(standIn(t))
	if err != nil {
		t.Fatal(err)
	}

	return aZip(t, []zipped{
		{"ollama.exe", program},
		{"lib/ollama/ggml-base.dll", bytes.Repeat([]byte("library "), 4096)},
		{"lib/ollama/cuda_v12/ggml-cuda.dll", []byte("another")},
	})
}

// served is the archive on a server of the test's own, fetched the way a
// release is: its size bounded and its SHA-256 checked before it is given
// its name. said is the digest the program was pinned to.
func served(t *testing.T, archive []byte, said string) (fetched *int) {
	t.Helper()

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive)
	}))
	t.Cleanup(server.Close)

	was, start := ollamaFetch, ollamaStart

	t.Cleanup(func() { ollamaFetch, ollamaStart = was, start })

	count := 0

	ollamaFetch = func(p Pinned, to string, w io.Writer) error {
		count++

		if p.Sum == "" || p.Algorithm != "sha256" {
			return errors.New("the install asked for a download with no checksum")
		}

		return downloadVia(server.Client(), server.URL+"/"+filepath.Base(p.URL), to,
			expect{algorithm: "sha256", sum: said, most: int64(len(archive))}, w)
	}

	return &count
}

func digestOf(b []byte) string {
	sum := sha256.Sum256(b)

	return hex.EncodeToString(sum[:])
}

// installForWindows is the install as Windows runs it. On Windows it goes
// in by the front door; elsewhere the Windows half is called by name, with
// the Windows release's pin.
func installForWindows(t *testing.T, w io.Writer) error {
	t.Helper()

	if runtime.GOOS == "windows" {
		return installOllama(w)
	}

	program, err := ollamaProgramFor("windows", "amd64")
	if err != nil {
		t.Fatal(err)
	}

	return installOllamaZip(program, w)
}

func TestOllamaIsInstalledOnWindowsForOnePersonAndStarted(t *testing.T) {
	m := aKeptMachine(t, false)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("STANDIN_VERSION", pinnedNumber())

	release := theWindowsRelease(t)
	fetched := served(t, release, digestOf(release))

	var log strings.Builder

	if err := installForWindows(t, &log); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}

	folder := filepath.Join(m.home, "AppData", "Local", "pn-scripts-assistant", "ollama")
	binary := filepath.Join(folder, "ollama.exe")

	if ownOllamaFolder() != folder {
		t.Fatalf("the program's own folder for Ollama is %s, want %s", ownOllamaFolder(), folder)
	}

	if runtime.GOOS == "windows" && ourOllama() != binary {
		t.Fatalf("the program's own Ollama is %s, want %s", ourOllama(), binary)
	}

	for _, want := range []string{"ollama.exe", "lib/ollama/ggml-base.dll", "lib/ollama/cuda_v12/ggml-cuda.dll"} {
		if _, err := os.Stat(filepath.Join(folder, filepath.FromSlash(want))); err != nil {
			t.Errorf("%s was not unpacked: %v", want, err)
		}
	}

	if *fetched != 1 {
		t.Errorf("the archive was fetched %d times", *fetched)
	}

	// Started by the assistant, as its own, on the address in use.
	if !ollamachild.Default.Ours() || !ollamachild.Answering(m.address) {
		t.Fatalf("it was installed and does not run:\n%s", log.String())
	}

	if got := ollamaBinaryVersion(binary); got != pinnedNumber() {
		t.Errorf("the installed program says %q, want %s", got, pinnedNumber())
	}

	if got := ollamaServerVersion(); got == "" {
		t.Error("the running one does not say its version")
	}

	for _, never := range []string{"administrator", "sudo", "password", "installer"} {
		if strings.Contains(strings.ToLower(log.String()), never) {
			t.Errorf("the install said %q:\n%s", never, log.String())
		}
	}

	// Nothing half-made beside it, and no archive left behind.
	if left, _ := filepath.Glob(folder + ".*"); len(left) > 0 {
		t.Errorf("left beside the folder: %v", left)
	}

	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "pn-scripts-assistant-ollama-*")); len(left) > 0 {
		t.Errorf("left in the temporary folder: %v", left)
	}

	// Installing again with it already here and as new: used as it is, on
	// Windows as on Linux. (Elsewhere the front door is Linux's.)
	if runtime.GOOS == "windows" {
		PutOwnProgramsOnPath()

		log.Reset()

		if err := installOllama(&log); err != nil || *fetched != 1 {
			t.Errorf("a second install fetched again (%d) or failed: %v\n%s", *fetched, err, log.String())
		}
	}

	// And removed: stopped first, then the one folder.
	if runtime.GOOS == "windows" {
		if err := removeOllama(&log); err != nil {
			t.Fatalf("%v\n%s", err, log.String())
		}

		if _, err := os.Stat(folder); err == nil {
			t.Error("the folder is still there after removing")
		}

		if ollamachild.Answering(m.address) {
			t.Error("it still answers after removing")
		}
	}
}

// An archive that is not the pinned one is never unpacked, and what was
// installed before stays exactly as it was.
func TestAWindowsArchiveThatIsNotThePinnedOneChangesNothing(t *testing.T) {
	m := aKeptMachine(t, false)
	t.Setenv("PATH", t.TempDir())

	folder := filepath.Join(m.home, "AppData", "Local", "pn-scripts-assistant", "ollama")

	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(folder, "ollama.exe"), []byte("the one before"), 0o755); err != nil {
		t.Fatal(err)
	}

	release := theWindowsRelease(t)
	changed := append([]byte{}, release...)
	changed[len(changed)/3] ^= 0x01

	for name, archive := range map[string][]byte{
		"one byte changed": changed,
		"cut short":        release[:len(release)/2],
		"longer":           append(append([]byte{}, release...), "more"...),
	} {
		t.Run(name, func(t *testing.T) {
			served(t, archive, digestOf(release))

			var log strings.Builder

			err := installForWindows(t, &log)
			if err == nil {
				t.Fatalf("it was installed:\n%s", log.String())
			}

			if strings.Contains(log.String(), "Unpacking") {
				t.Errorf("unpacking began before the checksum was known:\n%s", log.String())
			}

			if body, _ := os.ReadFile(filepath.Join(folder, "ollama.exe")); string(body) != "the one before" {
				t.Error("the Ollama that was here was changed")
			}

			if left, _ := filepath.Glob(folder + ".*"); len(left) > 0 {
				t.Errorf("left beside the folder: %v", left)
			}

			if ollamachild.Default.Ours() {
				t.Error("something was started")
			}
		})
	}
}

// The archive is the pinned one and still must be what it is said to be:
// the program at its top, and no path outside the folder.
func TestAWindowsArchiveIsPutInPlaceWholeOrNotAtAll(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "local", "pn-scripts-assistant", "ollama")

	place := func(entries []zipped) error {
		archive := filepath.Join(root, "release.zip")

		if err := os.WriteFile(archive, aZip(t, entries), 0o600); err != nil {
			t.Fatal(err)
		}

		return placeOllamaFolder(archive, folder, "ollama.exe", io.Discard, nil)
	}

	if err := place([]zipped{{"ollama.exe", []byte("one")}, {"lib/ollama/old.dll", []byte("old")}}); err != nil {
		t.Fatal(err)
	}

	// A newer one replaces the folder whole: nothing of the old stays.
	if err := place([]zipped{{"ollama.exe", []byte("two")}, {"lib/ollama/new.dll", []byte("new")}}); err != nil {
		t.Fatal(err)
	}

	if body, _ := os.ReadFile(filepath.Join(folder, "ollama.exe")); string(body) != "two" {
		t.Errorf("the program is %q, want the newer", body)
	}

	if _, err := os.Stat(filepath.Join(folder, "lib", "ollama", "old.dll")); err == nil {
		t.Error("a library of the release before is still there")
	}

	for name, entries := range map[string][]zipped{
		"no program at the top":      {{"bin/ollama.exe", []byte("three")}, {"lib/ollama/x.dll", []byte("x")}},
		"a path above the folder":    {{"ollama.exe", []byte("three")}, {"../../outside.txt", []byte("escaped")}},
		"an absolute path":           {{"ollama.exe", []byte("three")}, {"/outside.txt", []byte("escaped")}},
		"a path with a drive letter": {{"ollama.exe", []byte("three")}, {`..\..\outside.txt`, []byte("escaped")}},
	} {
		t.Run(name, func(t *testing.T) {
			// From the same beginning each time: an archive that was let
			// in a moment ago is not what this one is measured against.
			if err := place([]zipped{{"ollama.exe", []byte("two")}, {"lib/ollama/new.dll", []byte("new")}}); err != nil {
				t.Fatal(err)
			}

			err := place(entries)

			var outside []string

			filepath.WalkDir(root, func(path string, d os.DirEntry, _ error) error {
				if d != nil && !d.IsDir() && strings.HasSuffix(path, "outside.txt") {
					if rel, relErr := filepath.Rel(folder, path); relErr != nil || rel == ".." ||
						strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
						outside = append(outside, path)
					}
				}

				return nil
			})

			if len(outside) > 0 {
				t.Errorf("written outside the folder: %v", outside)
			}

			// On Linux a backslash is a letter of a file name, and the
			// file lands inside the folder under that name: not an escape.
			if err == nil && !(runtime.GOOS != "windows" && name == "a path with a drive letter") &&
				name != "an absolute path" {
				t.Error("it was put in place without an error")
			}

			if err != nil {
				if body, _ := os.ReadFile(filepath.Join(folder, "ollama.exe")); string(body) != "two" {
					t.Errorf("the Ollama that was here was changed: %q", body)
				}
			}

			if left, _ := filepath.Glob(folder + ".*"); len(left) > 0 {
				t.Errorf("left beside the folder: %v", left)
			}
		})
	}
}

/*
 * While Ollama's files are being unpacked or removed the watch starts
 * nothing: it used to find the program half-written, twenty seconds into an
 * install, and start it.
 */
func TestWhileOllamaIsBeingInstalledTheWatchStartsNothing(t *testing.T) {
	m := aKeptMachine(t, true)

	done := whileChanged()

	keepOllama(m.address, io.Discard, false)

	if ollamachild.Default.Ours() || ollamachild.Answering(m.address) {
		done()
		t.Fatal("the watch started Ollama while its files were being changed")
	}

	done()

	keepOllama(m.address, io.Discard, false)

	if !ollamachild.Default.Ours() {
		t.Error("after the install the watch does not start it")
	}
}

// A program that does not run here is tried once by the watch, not every
// twenty seconds for as long as the assistant is open.
func TestTheWatchDoesNotStartABrokenOllamaForEver(t *testing.T) {
	m := aKeptMachine(t, true)

	// Something that is not an Ollama has the address: the program cannot
	// take it and ends at once.
	squatter, err := net.Listen("tcp", m.hostPort)
	if err != nil {
		t.Fatal(err)
	}
	defer squatter.Close()

	var log strings.Builder

	for i := 0; i < 3; i++ {
		keepOllama(m.address, &log, false)
	}

	if got := noteLines(m.note, "refused"); len(got) != 1 {
		t.Errorf("the program was started %d times, want once:\n%s", len(got), log.String())
	}

	if got := strings.Count(log.String(), "could not be started"); got != 1 {
		t.Errorf("it was said %d times, want once", got)
	}

	// The next start of the assistant, or an install, tries again.
	KeepOllamaRunning(m.address, &log)

	if got := noteLines(m.note, "refused"); len(got) != 2 {
		t.Errorf("asked for at the start, it was tried %d times in all, want 2", len(got))
	}
}

// A service file the person already had is theirs: when systemd does not
// take the one setup writes, theirs is put back as it was.
func TestAServiceFileThePersonHadIsPutBack(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("user services are a Linux matter")
	}

	m := aKeptMachine(t, true)

	_, port, _ := net.SplitHostPort(m.hostPort)

	was := usualOllamaPort
	usualOllamaPort = port

	t.Cleanup(func() { usualOllamaPort = was })

	theirs := "[Unit]\nDescription=Mine\n\n[Service]\nExecStart=/opt/ollama/bin/ollama serve\nEnvironment=\"OLLAMA_KEEP_ALIVE=1h\"\n"

	if err := os.MkdirAll(filepath.Dir(ollamaUnit()), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(ollamaUnit(), []byte(theirs), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := startOllama(ourOllama(), io.Discard); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(ollamaUnit())
	if err != nil || string(got) != theirs {
		t.Errorf("the person's service file is %q (%v), want it as it was", got, err)
	}

	if info, err := os.Stat(ollamaUnit()); err == nil && info.Mode().Perm() != 0o600 {
		t.Errorf("its mode is %v, want as it was", info.Mode().Perm())
	}
}

// What a run that was cut short left beside the Windows folder is cleared
// by the next install, and an Ollama it had moved aside is put back first.
func TestAnInstallCutShortOnWindowsIsMended(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "pn-scripts-assistant")
	folder := filepath.Join(parent, "ollama")

	aside := filepath.Join(parent, "ollama.old-1234")
	half := filepath.Join(parent, "ollama.new-5678")

	for dir, body := range map[string]string{aside: "the one before", half: "half"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(dir, "ollama.exe"), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	archive := filepath.Join(root, "release.zip")

	// An archive that is refused: the mending must not depend on a good one.
	if err := os.WriteFile(archive, aZip(t, []zipped{{"bin/ollama.exe", []byte("x")}}), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := placeOllamaFolder(archive, folder, "ollama.exe", io.Discard, nil); err == nil {
		t.Fatal("an archive without the program was put in place")
	}

	if body, _ := os.ReadFile(filepath.Join(folder, "ollama.exe")); string(body) != "the one before" {
		t.Errorf("the Ollama that was moved aside was not put back: %q", body)
	}

	if left, _ := filepath.Glob(folder + ".*"); len(left) > 0 {
		t.Errorf("left beside the folder: %v", left)
	}

	// And a good archive then replaces it.
	if err := os.WriteFile(archive, aZip(t, []zipped{{"ollama.exe", []byte("new")}}), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := placeOllamaFolder(archive, folder, "ollama.exe", io.Discard, nil); err != nil {
		t.Fatal(err)
	}

	if body, _ := os.ReadFile(filepath.Join(folder, "ollama.exe")); string(body) != "new" {
		t.Errorf("the program is %q, want the new one", body)
	}
}

/*
 * Setup opened from the running assistant's settings is another process.
 * While it replaces Ollama's files the running assistant stands aside: it
 * stops its own child, which holds those files open, and starts nothing
 * until the other is done. A mark left by a setup that was killed does not
 * hold it for ever.
 */
func TestWhileAnotherProcessInstallsOllamaTheAssistantStandsAside(t *testing.T) {
	m := aKeptMachine(t, true)

	keepOllama(m.address, io.Discard, true)

	if !ollamachild.Default.Ours() {
		t.Fatal("the assistant did not start its own")
	}

	// What whileChanged leaves for other processes to see, and takes away.
	done := whileChanged()

	mine := changeMark() + "." + strconv.Itoa(os.Getpid())

	if _, err := os.Stat(mine); err != nil {
		t.Fatalf("an install leaves nothing for another process to see: %v", err)
	}

	done()

	if _, err := os.Stat(mine); err == nil {
		t.Fatal("the mark stays after the install")
	}

	// Another process of this program, alive, installing: seen from here.
	other := exec.Command(os.Args[0], "-test.run=TestHelperThatWaits")
	other.Env = append(os.Environ(), "PREFLIGHT_HELPER_WAITS=1")

	if err := other.Start(); err != nil {
		t.Fatal(err)
	}

	ended := false

	end := func() {
		if !ended {
			ended = true

			other.Process.Kill()
			other.Wait()
		}
	}

	t.Cleanup(end)

	theirs := changeMark() + "." + strconv.Itoa(other.Process.Pid)

	if err := os.WriteFile(theirs, []byte(strconv.Itoa(other.Process.Pid)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// A second install elsewhere that ends first takes only its own mark.
	second := changeMark() + ".1"

	if err := os.WriteFile(second, []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	os.Remove(second)

	keepOllama(m.address, io.Discard, false)

	if ollamachild.Default.Ours() || ollamachild.Answering(m.address) {
		t.Fatal("the assistant's Ollama still runs while another process replaces its files")
	}

	keepOllama(m.address, io.Discard, false)
	keepOllama(m.address, io.Discard, true)

	if ollamachild.Default.Ours() {
		t.Fatal("it was started while another process replaces its files")
	}

	// Done there: started again here.
	if err := os.Remove(theirs); err != nil {
		t.Fatal(err)
	}

	keepOllama(m.address, io.Discard, false)

	if !ollamachild.Default.Ours() {
		t.Fatal("after the other process was done it is not started again")
	}

	/*
	 * A setup that was killed in the middle leaves its mark. It holds
	 * nothing: the process that wrote it is gone, and the assistant
	 * starts its Ollama at once, not a quarter of an hour later.
	 */
	ollamachild.Default.Stop()

	if err := os.WriteFile(theirs, []byte(strconv.Itoa(other.Process.Pid)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	end()

	keepOllama(m.address, io.Discard, true)

	if !ollamachild.Default.Ours() {
		t.Fatal("the mark of a setup that was killed holds the assistant's Ollama back")
	}

	if _, err := os.Stat(theirs); err == nil {
		t.Error("the mark of a process that is gone is left lying")
	}

	// And one whose number now belongs to some other program grows old.
	ollamachild.Default.Stop()

	old := changeMark() + "." + strconv.Itoa(os.Getppid())

	if err := os.WriteFile(old, []byte(strconv.Itoa(os.Getppid())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	long := time.Now().Add(-2 * changeTakes)
	if err := os.Chtimes(old, long, long); err != nil {
		t.Fatal(err)
	}

	keepOllama(m.address, io.Discard, false)

	if !ollamachild.Default.Ours() {
		t.Error("an old mark holds the assistant's Ollama back for ever")
	}
}

// TestHelperThatWaits is another process of this program for the test
// above: it does nothing until it is ended.
func TestHelperThatWaits(t *testing.T) {
	if os.Getenv("PREFLIGHT_HELPER_WAITS") != "1" {
		t.Skip("a helper for another test")
	}

	time.Sleep(time.Minute)
}

/*
 * Before Ollama's files are replaced, whatever runs them lets go: the
 * service setup wrote is asked to stop (a service the person wrote is not
 * touched), and an Ollama kept by another process of this program, which
 * stops it when it sees the mark, is waited for. Written over while it ran,
 * the program could not be replaced at all ("text file busy").
 */
func TestBeforeItsFilesAreReplacedTheRunningOllamaLetsGo(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the service half is a Linux matter")
	}

	m := aKeptMachine(t, true)
	m.services = func([]string) error { return nil }

	_, port, _ := net.SplitHostPort(m.hostPort)

	was, every := usualOllamaPort, watchEvery
	usualOllamaPort, watchEvery = port, 300*time.Millisecond

	t.Cleanup(func() { usualOllamaPort, watchEvery = was, every })

	stops := func() int {
		m.mu.Lock()
		defer m.mu.Unlock()

		n := 0

		for _, args := range m.asked {
			if len(args) == 2 && args[0] == "stop" && args[1] == "ollama.service" {
				n++
			}
		}

		return n
	}

	if err := os.MkdirAll(filepath.Dir(ollamaUnit()), 0o755); err != nil {
		t.Fatal(err)
	}

	// A service of the person's own: not stopped.
	if err := os.WriteFile(ollamaUnit(), []byte("[Service]\nExecStart=/opt/ollama/bin/ollama serve\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	letGoOfOllama(io.Discard)

	if stops() != 0 {
		t.Fatal("a service the person wrote was stopped")
	}

	// The one setup wrote, running this program: stopped.
	if err := os.WriteFile(ollamaUnit(), []byte("[Service]\nExecStart="+ourOllama()+" serve\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	letGoOfOllama(io.Discard)

	if stops() != 1 {
		t.Fatalf("the service setup wrote was asked to stop %d times, want once", stops())
	}

	// Another process's Ollama on the address, which goes when it sees the
	// mark: waited for, and not for long once it is gone.
	listener, err := net.Listen("tcp", m.hostPort)
	if err != nil {
		t.Fatal(err)
	}

	theirs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"version":"0.40.17"}`)
	})}

	go theirs.Serve(listener)

	go func() {
		time.Sleep(700 * time.Millisecond)
		theirs.Close()
	}()

	began := time.Now()

	var said strings.Builder

	letGoOfOllama(&said)

	if ollamachild.Answering(m.address) {
		t.Error("it went on while the other Ollama still ran")
	}

	if took := time.Since(began); took < 500*time.Millisecond || took > 5*time.Second {
		t.Errorf("it waited %s for an Ollama that went after 0.7 s", took)
	}

	if !strings.Contains(said.String(), "let go") {
		t.Errorf("the wait is not said: %q", said.String())
	}
}

// The service that was stopped so its files could be replaced is started
// again when the unpacking fails: it is not left stopped.
func TestAnInstallThatFailsDoesNotLeaveTheServiceStopped(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("user services are a Linux matter")
	}

	m := aKeptMachine(t, true)
	m.services = func([]string) error { return nil }

	// The one that is here is older than the one setup installs.
	t.Setenv("STANDIN_VERSION", "0.1.0")

	if err := os.MkdirAll(filepath.Dir(ollamaUnit()), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(ollamaUnit(), []byte("[Service]\nExecStart="+ourOllama()+" serve\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fetch := ollamaFetch

	ollamaFetch = func(p Pinned, to string, w io.Writer) error {
		return os.WriteFile(to, []byte("not an archive at all"), 0o600)
	}

	t.Cleanup(func() { ollamaFetch = fetch })

	if err := installOllama(io.Discard); err == nil {
		t.Fatal("an archive that is not one was installed")
	}

	var order []string

	for _, args := range m.calls() {
		if len(args) == 2 && args[1] == "ollama.service" && (args[0] == "stop" || args[0] == "start") {
			order = append(order, args[0])
		}
	}

	if strings.Join(order, " ") != "stop start" {
		t.Errorf("the service was asked to %q, want stopped and then started again", strings.Join(order, " "))
	}
}
