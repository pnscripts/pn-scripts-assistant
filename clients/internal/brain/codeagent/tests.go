package codeagent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/sandbox"
)

/*
 * The tests are the program's to run, never the model's to report: the
 * agent may ask for them while it works and is told what they said, and
 * when it has finished the program runs them once more on what it left.
 * Only that last run decides whether the work is ready, and only while
 * nothing has changed since (Session.Ready).
 */

// TestCommand is how a project's tests are run.
type TestCommand struct {
	Argv []string `json:"argv"`
	Kind string   `json:"kind"`
}

// String is the command as a person would type it.
func (c TestCommand) String() string { return strings.Join(c.Argv, " ") }

// TestRun is what one run of the tests said.
type TestRun struct {
	Command string `json:"command"`
	OK      bool   `json:"ok"`

	// Known is whether the counts were read from what the tests said.
	Known  bool `json:"known"`
	Passed int  `json:"passed"`
	Failed int  `json:"failed"`

	Took time.Duration `json:"took"`

	// Tail is the end of what they printed, for the agent and for Details.
	Tail string `json:"tail,omitempty"`

	// Error is why they could not be run at all.
	Error string `json:"error,omitempty"`
}

// TestTimeout is the longest one run of the tests may take.
const TestTimeout = 10 * time.Minute

var makeTest = regexp.MustCompile(`(?m)^test\s*:`)

// DetectTests is the command that runs the tests of the project in dir.
func DetectTests(dir string) (TestCommand, bool) {
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))

		return err == nil
	}

	for _, name := range []string{"Makefile", "makefile", "GNUmakefile"} {
		if raw, err := os.ReadFile(filepath.Join(dir, name)); err == nil && makeTest.Match(raw) {
			return TestCommand{Argv: []string{"make", "test"}, Kind: "make"}, true
		}
	}

	if has("go.mod") {
		return TestCommand{Argv: []string{"go", "test", "-json", "./..."}, Kind: "go"}, true
	}

	if raw, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var p struct {
			Scripts map[string]string `json:"scripts"`
		}

		if json.Unmarshal(raw, &p) == nil {
			if t := p.Scripts["test"]; t != "" && !strings.Contains(t, "no test specified") {
				return TestCommand{Argv: []string{"npm", "test", "--silent"}, Kind: "npm"}, true
			}
		}
	}

	if has("Cargo.toml") {
		return TestCommand{Argv: []string{"cargo", "test"}, Kind: "cargo"}, true
	}

	if has("composer.json") && has("vendor/bin/phpunit") {
		return TestCommand{Argv: []string{"vendor/bin/phpunit"}, Kind: "phpunit"}, true
	}

	if has("pytest.ini") || has("pyproject.toml") || has("setup.cfg") || has("tox.ini") || pythonTests(dir) {
		return TestCommand{Argv: []string{"python3", "-m", "pytest", "-q"}, Kind: "pytest"}, true
	}

	return TestCommand{}, false
}

// pythonTests is whether dir holds a test_*.py or *_test.py, two levels deep.
func pythonTests(dir string) bool {
	for _, pattern := range []string{"test_*.py", "*_test.py", "*/test_*.py", "*/*_test.py"} {
		if m, _ := filepath.Glob(filepath.Join(dir, pattern)); len(m) > 0 {
			return true
		}
	}

	return false
}

/*
 * Commands is how a command is started in a copy.
 *
 * Whatever it is, it may write only in the copy, the copy's temporary
 * folder and its caches (Writable), where the kernel can hold it to that.
 * The tests the program runs unasked are closed in further (Closed): they
 * read only the system's folders, the copy and the tools a project builds
 * with (Readable), and reach no network, so tests the agent wrote cannot
 * read the person's files or send anything anywhere. Where this computer
 * cannot close a program in, the tests are asked about like a command.
 */
type Commands struct {
	Writable []string

	// Tmp and Cache are the copy's own temporary folder and caches.
	Tmp, Cache string

	// Readable is what closed tests may read besides Writable.
	Readable []string

	// Closed is whether tests can be closed in on this computer.
	Closed bool
}

// mostOutput is how much of what a command prints is kept.
const mostOutput = 1 << 20

/*
 * Run starts argv in dir under the kernel's hold (sandbox.Command: its own
 * process group, a clean environment without keys, writing only where
 * Writable says when this computer can hold it) and gives back its exit
 * code and the end of what it printed.
 */
func (c Commands) Run(ctx context.Context, dir string, limit time.Duration, closed bool, argv ...string) (int, string, error) {
	ctx, stop := context.WithTimeout(ctx, limit)
	defer stop()

	env := []string{"CI=1", "NO_COLOR=1", "GOTOOLCHAIN=local", "PYTHONDONTWRITEBYTECODE=1"}
	if c.Tmp != "" {
		env = append(env, "TMPDIR="+c.Tmp)
	}

	// The copy's own caches: the person's are not the copy's to write.
	if c.Cache != "" {
		env = append(env, "XDG_CACHE_HOME="+c.Cache, "GOCACHE="+filepath.Join(c.Cache, "go-build"),
			"npm_config_cache="+filepath.Join(c.Cache, "npm"), "PIP_CACHE_DIR="+filepath.Join(c.Cache, "pip"))
	}

	spec := sandbox.Spec{Dir: dir, Writable: c.Writable, Env: env}

	if closed {
		// npm's settings file in the home folder holds tokens; npm gets
		// the copy's own, empty.
		if c.Cache != "" {
			npmrc := filepath.Join(c.Cache, "npmrc")
			_ = os.WriteFile(npmrc, nil, 0o600)
			spec.Env = append(spec.Env, "npm_config_userconfig="+npmrc)
		}

		spec.Closed, spec.Readable = true, append(sandbox.System(), c.Readable...)
		spec.Env = append(spec.Env, "GOPROXY=off")
	}

	cmd, err := sandbox.Command(ctx, spec, argv...)
	if err != nil {
		return -1, "", err
	}

	var out tailBuffer

	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.Stdin = nil

	err = cmd.Run()

	if ctx.Err() == context.DeadlineExceeded {
		return -1, out.String(), errors.New("it was still running after " + limit.String() + " and was stopped")
	}

	code := 0

	var exit *exec.ExitError

	switch {
	case errors.As(err, &exit):
		code = exit.ExitCode()
	case errors.Is(err, exec.ErrWaitDelay):
		// Ended, with a child still holding the output: its code stands.
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
	case err != nil:
		return -1, out.String(), err
	}

	return code, out.String(), nil
}

// tailBuffer keeps the last mostOutput bytes written to it.
type tailBuffer struct{ b []byte }

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)

	if len(t.b) > mostOutput {
		t.b = append([]byte{}, t.b[len(t.b)-mostOutput:]...)
	}

	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.b) }

// RunTests runs the tests of the copy and reads what they said, closed in
// when closed is true.
func (c Commands) RunTests(ctx context.Context, dir string, test TestCommand, closed bool) TestRun {
	started := time.Now()

	code, out, err := c.Run(ctx, dir, TestTimeout, closed, test.Argv...)

	r := TestRun{Command: test.String(), Took: time.Since(started), Tail: tail(out, 40, 4000)}

	if err != nil {
		r.Error = err.Error()

		return r
	}

	r.OK = code == 0
	r.Passed, r.Failed, r.Known = Counts(test.Kind, out)

	// A run that says a test failed did not pass, whatever its exit code.
	if r.Known && r.Failed > 0 {
		r.OK = false
	}

	return r
}

var (
	pyPassed   = regexp.MustCompile(`(\d+) passed`)
	pyFailed   = regexp.MustCompile(`(\d+) (?:failed|errors?)\b`)
	cargoLine  = regexp.MustCompile(`test result: \w+\. (\d+) passed; (\d+) failed`)
	jestLine   = regexp.MustCompile(`(?m)^Tests:\s+(.*)$`)
	jestFailed = regexp.MustCompile(`(\d+) failed`)
	noneRan    = regexp.MustCompile(`(?m)no tests ran\b|^ok\s.*\[no test files\]|^testing: warning: no tests to run`)
	phpOK      = regexp.MustCompile(`OK \((\d+) tests?`)
	phpFailing = regexp.MustCompile(`Tests: (\d+), Assertions: \d+(?:, Failures: (\d+))?(?:, Errors: (\d+))?`)
)

/*
 * Counts reads how many tests passed and failed from what a runner
 * printed, when it says; known is false when it did not (a make target
 * that prints its own words).
 */
func Counts(kind, out string) (passed, failed int, known bool) {
	atoi := func(s string) int { n, _ := strconv.Atoi(s); return n }

	switch kind {
	case "go":
		sc := bufio.NewScanner(strings.NewReader(out))
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)

		for sc.Scan() {
			var ev struct{ Action, Test string }

			if json.Unmarshal(sc.Bytes(), &ev) != nil {
				continue
			}

			// go test -json speaks for every package: a stream with no
			// test in it is zero tests, not an unknown number.
			known = true

			if ev.Test == "" || strings.Contains(ev.Test, "/") {
				continue
			}

			switch ev.Action {
			case "pass":
				passed++
				known = true
			case "fail":
				failed++
				known = true
			}
		}

		return passed, failed, known

	case "cargo":
		for _, m := range cargoLine.FindAllStringSubmatch(out, -1) {
			passed += atoi(m[1])
			failed += atoi(m[2])
			known = true
		}

		return passed, failed, known

	case "npm":
		if m := jestLine.FindAllStringSubmatch(out, -1); len(m) > 0 {
			line := m[len(m)-1][1]

			if p := pyPassed.FindStringSubmatch(line); p != nil {
				passed, known = atoi(p[1]), true
			}

			if f := jestFailed.FindStringSubmatch(line); f != nil {
				failed, known = atoi(f[1]), true
			}

			return passed, failed, known
		}

	case "phpunit":
		if m := phpOK.FindStringSubmatch(out); m != nil {
			return atoi(m[1]), 0, true
		}

		if m := phpFailing.FindStringSubmatch(out); m != nil {
			total := atoi(m[1])
			failed = atoi(m[2]) + atoi(m[3])

			return total - failed, failed, true
		}
	}

	// pytest, and a make target or npm script that runs it.
	if noneRan.MatchString(out) {
		return 0, 0, true
	}

	last := ""

	for _, line := range strings.Split(out, "\n") {
		if pyPassed.MatchString(line) || (pyFailed.MatchString(line) && strings.Contains(line, " in ")) {
			last = line
		}
	}

	if last != "" {
		if p := pyPassed.FindStringSubmatch(last); p != nil {
			passed = atoi(p[1])
		}

		for _, f := range pyFailed.FindAllStringSubmatch(last, -1) {
			failed += atoi(f[1])
		}

		return passed, failed, true
	}

	return 0, 0, false
}

// tail is the last n lines of s, at most most bytes.
func tail(s string, n, most int) string {
	s = strings.TrimRight(s, "\n")

	all := strings.Split(s, "\n")
	if len(all) > n {
		all = all[len(all)-n:]
	}

	s = strings.Join(all, "\n")

	if len(s) > most {
		s = s[len(s)-most:]
	}

	return string(bytes.ToValidUTF8([]byte(s), []byte("?")))
}
