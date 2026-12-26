package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/sandbox"
	"pn-scripts-assistant/internal/brain/terms"
	"pn-scripts-assistant/internal/brain/vault"
	"pn-scripts-assistant/internal/setup"
)

// asTheProgram, set, makes this test binary the program itself: what follows
// is its command line. So a test starts the real program, in a process and a
// home of its own, without building it a second time.
const asTheProgram = "PN_TEST_AS_THE_PROGRAM"

// asStarted is what the program started so leaves in it for the ones it
// starts itself (find-sweep, relaunch-after): the program too, with the
// command line they were given and not with their parent's.
const asStarted = "as started"

func TestMain(m *testing.M) {
	switch line := os.Getenv(asTheProgram); line {
	case "":
		os.Exit(m.Run())
	case asStarted:
	default:
		os.Args = append([]string{os.Args[0]}, strings.Split(line, "\n")...)
		os.Setenv(asTheProgram, asStarted)
	}

	main()
}

// aProgram is the environment of the program in a home of its own: nothing
// of this account, no display, no sound server, its key in a file and not in
// the system's keyring.
func aProgram(t *testing.T, ollama string) []string {
	t.Helper()

	home := t.TempDir()
	brain := filepath.Join(home, "brain")

	if _, err := paths.Create(brain); err != nil {
		t.Fatal(err)
	}

	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home, "USERPROFILE=" + home,
		"APPDATA=" + filepath.Join(home, "config"), "LOCALAPPDATA=" + filepath.Join(home, "local"),
		"XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "XDG_DATA_HOME=" + filepath.Join(home, "data"),
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"), "XDG_STATE_HOME=" + filepath.Join(home, "state"),
		"XDG_RUNTIME_DIR=" + filepath.Join(home, "none"),
		"PN_SCRIPTS_ASSISTANT_DATA_ROOT=" + brain,
		"PN_SCRIPTS_ASSISTANT_DRIVES=none",
		"PN_SCRIPTS_ASSISTANT_SILENT=1",
		"PN_SCRIPTS_ASSISTANT_AGENT_SKILLS=-",
		vault.KeyringEnv + "=file",

		// Started by a test that moved away already: what is said here is
		// followed (package account).
		account.TestMark + "=" + os.Getenv(account.TestMark),
		"OLLAMA_BASE_URL=" + ollama,

		// The words of a greeting come from the model, as for a person: a test
		// binary keeps the plain ones otherwise (wording.Quiet).
		"PN_TEST_WORDING=1",
	}

	for _, keep := range []string{"SystemRoot", "SYSTEMROOT", "windir", "ComSpec", "PATHEXT", "TEMP", "TMP", "TMPDIR"} {
		if v := os.Getenv(keep); v != "" {
			env = append(env, keep+"="+v)
		}
	}

	return env
}

func theProgram(env []string, args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(append([]string{}, env...), asTheProgram+"="+strings.Join(args, "\n"))
	cmd.WaitDelay = 10 * time.Second

	return cmd
}

/*
 * endProgram asks the program to stop, which stops what it started, waits
 * for it, and then sees that nothing of its group is left. Killed alone it
 * left a helper of its own writing into the home the test was removing.
 */
func endProgram(t *testing.T, cmd *exec.Cmd) {
	t.Helper()

	ended := make(chan struct{})

	go func() {
		cmd.Wait()
		close(ended)
	}()

	if runtime.GOOS == "windows" {
		// Nothing there asks a program with no window to stop.
		sandbox.KillGroup(cmd.Process.Pid)
	} else {
		sandbox.StopGroup(cmd.Process.Pid)
	}

	select {
	case <-ended:
	case <-time.After(30 * time.Second):
		t.Error("the program did not stop within 30 s of being asked")
		sandbox.KillGroup(cmd.Process.Pid)
		<-ended
	}

	if runtime.GOOS == "windows" {
		return
	}

	for deadline := time.Now().Add(10 * time.Second); sandbox.KillGroup(cmd.Process.Pid) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Error("something the program started does not end")

			return
		}
	}
}

// said is what a program wrote, read while it writes.
type said struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *said) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.buf.Write(p)
}

func (s *said) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.buf.String()
}

/*
 * No model works before the terms are accepted, and it does after (review of
 * 2.0.2, F22). The real program, served, with a stand-in Ollama that writes
 * down what it is asked: looking which models there are is allowed, making
 * one write, embed or arrive is not.
 */
func TestNoModelWorksBeforeTheTermsAreAccepted(t *testing.T) {
	var (
		mu     sync.Mutex
		worked []string
	)

	work := regexp.MustCompile(`^/(api/(chat|generate|embed|embeddings|pull)|v1/)`)

	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if work.MatchString(r.URL.Path) {
			mu.Lock()
			worked = append(worked, r.Method+" "+r.URL.Path)
			mu.Unlock()
		}

		switch r.URL.Path {
		case "/":
			io.WriteString(w, "Ollama is running")
		case "/api/version":
			io.WriteString(w, `{"version":"0.40.17"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"llama3.2:3b","model":"llama3.2:3b","size":2000000000},{"name":"bge-m3:latest","model":"bge-m3:latest","size":1200000000}]}`)
		case "/api/ps":
			io.WriteString(w, `{"models":[]}`)
		default:
			http.Error(w, `{"error":"a stand-in"}`, http.StatusInternalServerError)
		}
	}))
	defer ollama.Close()

	seen := func() string {
		mu.Lock()
		defer mu.Unlock()

		return strings.Join(worked, ", ")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	addr := ln.Addr().String()
	ln.Close()

	var out said

	cmd := theProgram(aProgram(t, ollama.URL), "serve", "-addr", addr)
	cmd.Stdout, cmd.Stderr = &out, &out

	sandbox.OwnGroup(cmd)

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	defer func() {
		endProgram(t, cmd)

		if t.Failed() {
			t.Logf("the program said:\n%s", out.String())
		}
	}()

	up := false

	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline) && !up; time.Sleep(100 * time.Millisecond) {
		if res, err := http.Get("http://" + addr + "/api/terms"); err == nil {
			var got struct{ Accepted bool }

			json.NewDecoder(res.Body).Decode(&got)
			res.Body.Close()

			up = res.StatusCode == 200

			if got.Accepted {
				t.Fatal("a new brain says its terms are accepted")
			}
		}
	}

	if !up {
		t.Fatal("the program did not answer")
	}

	time.Sleep(3 * time.Second)

	if got := seen(); got != "" {
		t.Fatalf("before the terms were accepted a model was asked to work: %s", got)
	}

	res, err := http.Post("http://"+addr+"/api/terms", "application/json",
		strings.NewReader(fmt.Sprintf(`{"version":%d,"language":"en"}`, terms.Version)))
	if err != nil {
		t.Fatal(err)
	}

	res.Body.Close()

	if res.StatusCode != 200 {
		t.Fatalf("accepting answered %d", res.StatusCode)
	}

	for deadline := time.Now().Add(60 * time.Second); seen() == ""; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("after the terms were accepted no model was asked to work")
		}
	}
}

/*
 * What learns or embeds from a terminal says to accept the terms first, and
 * leaves the look of what would be learned (-dry-run) refused as well: it
 * reads the same files.
 */
func TestTheCommandsThatLearnWaitForTheTerms(t *testing.T) {
	env := aProgram(t, "http://127.0.0.1:9")

	for _, args := range [][]string{
		{"ingest", t.TempDir()},
		{"ingest", "-dry-run", t.TempDir()},
		{"ingest", "-browser"},
		{"promote"},
		{"places", "-read", "Documents"},
		{"rewrite-paths", "-map", "/old=/new"},
		{"mic-test"},
	} {
		out, err := theProgram(env, args...).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "terms of use have not been accepted") {
			t.Errorf("%v before the terms were accepted: %v\n%s", args, err, out)
		}
	}

	// Looking at what there is asks for nothing.
	for _, args := range [][]string{{"places"}, {"rewrite-paths", "-dry-run", "-map", "/old=/new"}} {
		if out, err := theProgram(env, args...).CombinedOutput(); err != nil {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
}

/*
 * Neither way of starting the program does any of this itself: all of it is
 * in agreedwork.go, given to WhenAgreed. The windowed start cannot run in a
 * test, so its text is held instead.
 */
func TestTheStartLeavesItsWorkToTheTerms(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"runServe", "runApp"} {
		body := regexp.MustCompile(`(?s)\nfunc ` + name + `\(.*?\n}\n`).FindString(string(src))
		if body == "" {
			t.Fatalf("%s is not in main.go", name)
		}

		for _, early := range []string{"ImportDownloaded(", "WarmWorld(", "WarmGreeting(", "WarmIntroduction(",
			"PromoteValidated(", "EnsureAllowed(", "GoOnDownloading("} {
			if strings.Contains(body, early) {
				t.Errorf("%s calls %s itself, before the terms are asked about", name, early)
			}
		}

		if !strings.Contains(body, "WhenAgreed(") {
			t.Errorf("%s gives nothing to WhenAgreed", name)
		}
	}
}

/*
 * A key typed in setup is sealed as it is written, also when setup is opened
 * from Settings (review of 2.0.3, P3). It is a process of its own there and
 * never took the brain's key, so what was typed stood readable in the
 * settings file until the assistant started again.
 */
func TestAKeyTypedInSetupIsSealedAtOnce(t *testing.T) {
	moveHome(t)
	t.Setenv(vault.KeyringEnv, "file")
	t.Cleanup(func() { vault.Use(nil) })

	root, err := paths.Create(filepath.Join(t.TempDir(), "brain"))
	if err != nil {
		t.Fatal(err)
	}

	typed := func(key string) string {
		t.Helper()

		srv, err := setup.New(config.Path(root.Path))
		if err != nil {
			t.Fatal(err)
		}

		// Setup asks for the terms first, and takes nothing before them.
		if _, err := terms.Accept(root.Path, terms.Version, "en", time.Now()); err != nil {
			t.Fatal(err)
		}

		go srv.Serve(func() {})

		res, err := http.Post(strings.TrimRight(srv.URL(), "/")+"/api-key", "application/json",
			strings.NewReader(`{"provider":"openai","key":"`+key+`"}`))
		if err != nil {
			t.Fatal(err)
		}

		answer, _ := io.ReadAll(res.Body)
		res.Body.Close()

		if !strings.Contains(string(answer), `"ok":true`) {
			t.Fatalf("setup did not take the key: %d %s", res.StatusCode, answer)
		}

		raw, _ := os.ReadFile(config.Path(root.Path))

		return string(raw)
	}

	// A brain never opened has no key yet, and setup makes none: the
	// assistant does, and seals the file, when it first starts.
	unlockForSetup(root)

	if vault.Exists(root.Path) || vault.Active() != nil {
		t.Fatal("setup gave the brain a key")
	}

	// The brain as the assistant leaves it: with a key, in this account.
	made, err := vault.Unlock(root.Path, vault.System(), true)
	if err != nil {
		t.Fatal(err)
	}

	vault.Use(nil)
	unlockForSetup(root)

	const secret = "sk-proj-typed-in-setup-0123456789abcdefghijklmnop"

	if raw := typed(secret); strings.Contains(raw, secret) || !strings.Contains(raw, "OPENAI_API_KEY=") {
		t.Errorf("the key stands readable in the settings file:\n%s", raw)
	}

	// And it is sealed with the brain's own key: the assistant reads it.
	vault.Use(made.Key)

	if cfg, err := config.Load(root.Path); err != nil || cfg.OpenAIKey != secret {
		t.Errorf("the assistant reads the key back as %q (%v)", cfg.OpenAIKey, err)
	}

	// A brain from elsewhere, its key not in this account: setup opens all
	// the same and seals nothing with another key.
	vault.Use(nil)

	if err := vault.System().Delete(made.Key.ID()); err != nil {
		t.Fatal(err)
	}

	unlockForSetup(root)

	if vault.Active() != nil {
		t.Error("a key was put in force for a brain whose key is not here")
	}
}

// Setup opened by itself takes the key before its window opens: the window
// cannot open in a test, so its text is held.
func TestSetupTakesTheBrainsKeyBeforeItOpens(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}

	body := regexp.MustCompile(`(?s)\nfunc runSetup\(.*?\n}\n`).FindString(string(src))
	key, opens := strings.Index(body, "unlockForSetup("), strings.Index(body, "runFirstRunSetup(")

	if key < 0 || opens < 0 || key > opens {
		t.Error("runSetup opens setup before the brain's key is in force")
	}

	// With no assistant running nothing else starts its Ollama, and setup
	// would ask the person to start one they have never seen.
	if own := strings.Index(body, "KeepOllamaRunning("); own < 0 || own > opens {
		t.Error("runSetup opens setup before the assistant's own Ollama runs")
	}
}
