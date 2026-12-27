package codeagent

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/sandbox"
)

func TestMain(m *testing.M) {
	// This test binary is also the helper that holds a command to the
	// copy, as the real program is.
	if sandbox.Main() {
		return
	}

	sandbox.Enable()
	os.Exit(m.Run())
}

// script is a stand-in model: it answers each round with the next reply
// and keeps every request it was sent. Never a real model.
type script struct {
	mu      sync.Mutex
	replies []llm.Response
	asked   []llm.Request
}

func (s *script) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.asked = append(s.asked, req)

	if len(s.replies) == 0 {
		return llm.Response{}, errors.New("the stand-in has nothing more to say")
	}

	r := s.replies[0]
	s.replies = s.replies[1:]

	return r, nil
}

func call(name string, args map[string]string) llm.Response {
	raw, _ := json.Marshal(args)

	return llm.Response{ToolCalls: []llm.ToolCall{{ID: name, Name: name, Arguments: raw}}}
}

const reportPy = "def build_rows(invoices):\n    rows = []\n    for inv in invoices:\n        rows.append([inv.number, inv.total])\n    return rows\n"

// project is a small folder with a report and a make target that passes
// when the report has a due column.
func project(t *testing.T) string {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "reports")
	os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[core]\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "report.py"), []byte(reportPy), 0o644)
	os.WriteFile(filepath.Join(dir, "Makefile"), []byte("test:\n\t@grep -q due report.py && echo '1 passed in 0.01s' || (echo '1 failed in 0.01s'; exit 1)\n"), 0o644)

	return dir
}

func start(t *testing.T, folder, access string, model *script) *Session {
	t.Helper()

	s, err := Start(Config{ID: "1", Folder: folder, Work: filepath.Join(t.TempDir(), "brain", "code", "work", "1"),
		Task: "Add a due column to the report and a test.", Access: access, Model: Model{Chatter: model, Name: "stand-in", Label: "stand-in", Local: true},
		Link: sandbox.Enabled(), Closed: sandbox.CanClose(), Readable: ToolPlaces(nil)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(s.Close)

	return s
}

func dueWork() *script {
	return &script{replies: []llm.Response{
		call("list_files", map[string]string{"path": "."}),
		call("read_file", map[string]string{"path": "report.py"}),
		call("replace_text", map[string]string{"path": "report.py",
			"old": "        rows.append([inv.number, inv.total])\n",
			"new": "        due = inv.issued + timedelta(days=inv.terms)\n        rows.append([inv.number, inv.total, due.isoformat()])\n"}),
		call("write_file", map[string]string{"path": "test_report.py", "content": "def test_due_column():\n    assert True\n"}),
		call("finish", map[string]string{"summary": "Added the due column and a test."}),
	}}
}

func TestTheAgentWorksInACopyAndNothingReachesTheFolderUntilAccepted(t *testing.T) {
	folder := project(t)
	model := dueWork()
	s := start(t, folder, InFolder, model)

	s.Work(context.Background())

	v := s.View()
	if v.State != Ready {
		t.Fatalf("state %s (%s), want ready", v.State, v.Problem)
	}

	if got, _ := os.ReadFile(filepath.Join(folder, "report.py")); string(got) != reportPy {
		t.Fatal("the folder was written before anything was accepted")
	}

	if _, err := os.Stat(filepath.Join(folder, "test_report.py")); err == nil {
		t.Fatal("a new file reached the folder before it was accepted")
	}

	if len(v.Changes) != 2 || v.Changes[0].Path != "report.py" || v.Changes[1].Path != "test_report.py" {
		t.Fatalf("changes %+v", v.Changes)
	}

	if c := v.Changes[0]; c.Status != Changed || c.AddedLines != 2 || c.RemovedLines != 1 || len(c.Hunks) != 1 {
		t.Fatalf("report.py change %+v", c)
	}

	if c := v.Changes[1]; c.Status != Added || c.AddedLines != 2 {
		t.Fatalf("test_report.py change %+v", c)
	}

	// The tests were run by the program, after the last change, and passed.
	if v.Tests == nil || !v.Tests.OK || !v.Tests.Known || v.Tests.Passed != 1 || !v.Fresh {
		t.Fatalf("tests %+v fresh %v", v.Tests, v.Fresh)
	}

	if v.Summary != "Added the due column and a test." {
		t.Fatalf("summary %q", v.Summary)
	}

	kinds := []string{}
	for _, st := range v.Steps {
		kinds = append(kinds, st.Kind)
	}

	if strings.Join(kinds, ",") != "read,wrote,tests,waits" {
		t.Fatalf("steps %v", kinds)
	}

	if v.Steps[0].N != 1 || v.Steps[1].N != 2 {
		t.Fatalf("counted %d read, %d written", v.Steps[0].N, v.Steps[1].N)
	}

	kept := filepath.Join(t.TempDir(), "accepted", "k1")

	k, err := Accept(s.Base, v.Changes, kept, Kept{ID: "k1", Task: s.Task()})
	if err != nil {
		t.Fatal(err)
	}

	if got, _ := os.ReadFile(filepath.Join(folder, "report.py")); !strings.Contains(string(got), "due.isoformat()") {
		t.Fatalf("accepted, and the folder holds %q", got)
	}

	if _, err := os.Stat(filepath.Join(folder, "test_report.py")); err != nil {
		t.Fatal("the new file was not written on accepting")
	}

	if len(k.Files) != 2 {
		t.Fatalf("kept %+v", k.Files)
	}

	if _, err := Undo(kept); err != nil {
		t.Fatal(err)
	}

	if got, _ := os.ReadFile(filepath.Join(folder, "report.py")); string(got) != reportPy {
		t.Fatalf("taken back, and the folder holds %q", got)
	}

	if _, err := os.Stat(filepath.Join(folder, "test_report.py")); err == nil {
		t.Fatal("the added file stayed after it was taken back")
	}

	if _, err := Undo(kept); err == nil {
		t.Fatal("a change was taken back twice")
	}
}

func TestPathsThatLeadOutOfTheFolderAreRefused(t *testing.T) {
	folder := project(t)
	outside := filepath.Join(t.TempDir(), "outside")
	os.MkdirAll(outside, 0o755)

	model := &script{replies: []llm.Response{
		call("write_file", map[string]string{"path": "../escape.txt", "content": "x"}),
		call("write_file", map[string]string{"path": filepath.Join(outside, "abs.txt"), "content": "x"}),
		call("write_file", map[string]string{"path": ".git/hooks/pre-commit", "content": "x"}),
		call("write_file", map[string]string{"path": "link/through.txt", "content": "x"}),
		call("read_file", map[string]string{"path": "link"}),
		call("finish", map[string]string{"summary": "tried"}),
	}}

	s := start(t, folder, InFolder, model)

	// A link to the rest of the disk, as a command could have left one.
	if err := os.Symlink(outside, filepath.Join(s.Base.Work, "link")); err != nil {
		t.Fatal(err)
	}

	s.Work(context.Background())

	for _, name := range []string{"escape.txt", "abs.txt", "through.txt"} {
		for _, dir := range []string{filepath.Dir(folder), outside} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				t.Fatalf("%s was written outside the copy, in %s", name, dir)
			}
		}
	}

	errs := 0
	for _, m := range model.asked[len(model.asked)-1].Messages {
		if m.Role == llm.RoleTool && strings.HasPrefix(m.Content, "error:") {
			errs++
		}
	}

	if errs != 5 {
		t.Fatalf("%d of the five calls were refused", errs)
	}

	if v := s.View(); len(v.Changes) != 0 || v.State != Answered {
		t.Fatalf("state %s, changes %+v", v.State, v.Changes)
	}
}

func TestReadingOnlyCannotChangeAnything(t *testing.T) {
	folder := project(t)

	model := &script{replies: []llm.Response{
		call("write_file", map[string]string{"path": "report.py", "content": "gone"}),
		call("run_tests", nil),
		call("finish", map[string]string{"summary": "It builds rows."}),
	}}

	s := start(t, folder, ReadOnly, model)
	s.Work(context.Background())

	for _, tool := range model.asked[0].Tools {
		if tool.Name != "list_files" && tool.Name != "read_file" && tool.Name != "finish" {
			t.Fatalf("a reading task was offered %s", tool.Name)
		}
	}

	if body, _ := os.ReadFile(filepath.Join(s.Base.Work, "report.py")); string(body) != reportPy {
		t.Fatal("a reading task changed the copy")
	}

	if v := s.View(); v.State != Answered || v.Summary != "It builds rows." || len(v.Changes) != 0 {
		t.Fatalf("view %+v", v)
	}
}

func TestAcceptingRefusesAFileChangedInTheFolderMeanwhile(t *testing.T) {
	folder := project(t)
	s := start(t, folder, InFolder, dueWork())
	s.Work(context.Background())

	// Somebody edits the report in their editor while the agent waits.
	os.WriteFile(filepath.Join(folder, "report.py"), []byte(reportPy+"# mine\n"), 0o644)

	v := s.View()
	if !v.Moved {
		t.Fatal("the screen was not told the folder changed")
	}

	_, err := Accept(s.Base, v.Changes, filepath.Join(t.TempDir(), "k"), Kept{ID: "k"})

	var moved *MovedError
	if !errors.As(err, &moved) || len(moved.Paths) != 1 || moved.Paths[0] != "report.py" {
		t.Fatalf("accepted over a change made meanwhile: %v", err)
	}

	if got, _ := os.ReadFile(filepath.Join(folder, "report.py")); string(got) != reportPy+"# mine\n" {
		t.Fatal("the person's own change was written over")
	}

	if _, err := os.Stat(filepath.Join(folder, "test_report.py")); err == nil {
		t.Fatal("part of a refused change was written")
	}
}

func TestTakingBackRefusesAFileChangedSince(t *testing.T) {
	folder := project(t)
	s := start(t, folder, InFolder, dueWork())
	s.Work(context.Background())

	kept := filepath.Join(t.TempDir(), "k")
	if _, err := Accept(s.Base, s.View().Changes, kept, Kept{ID: "k"}); err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(folder, "test_report.py"), []byte("def test_more(): pass\n"), 0o644)

	_, err := Undo(kept)
	if !errors.Is(err, ErrMoved) {
		t.Fatalf("took back over a later change: %v", err)
	}

	if got, _ := os.ReadFile(filepath.Join(folder, "report.py")); !strings.Contains(string(got), "due") {
		t.Fatal("a refused take-back changed a file")
	}
}

func TestFailingTestsAreNotReady(t *testing.T) {
	folder := project(t)

	model := &script{replies: []llm.Response{
		call("write_file", map[string]string{"path": "notes.txt", "content": "x\n"}),
		call("finish", map[string]string{"summary": "Wrote notes."}),
	}}

	s := start(t, folder, InFolder, model)
	s.Work(context.Background())

	v := s.View()
	if v.State != Ready || v.Tests == nil || v.Tests.OK || v.Fresh || v.Tests.Failed != 1 {
		t.Fatalf("state %s tests %+v fresh %v", v.State, v.Tests, v.Fresh)
	}
}

func TestATestRunBeforeTheLastChangeIsNotFresh(t *testing.T) {
	folder := project(t)

	model := &script{replies: []llm.Response{
		call("replace_text", map[string]string{"path": "report.py", "old": "rows = []", "new": "rows = []  # due"}),
		call("run_tests", nil),
		call("write_file", map[string]string{"path": "report.py", "content": "broken\n"}),
		call("finish", map[string]string{"summary": "done"}),
	}}

	s := start(t, folder, InFolder, model)
	s.Work(context.Background())

	v := s.View()

	// The agent's own run passed; the program ran them again after the
	// last change, and that run failed.
	runs := 0
	for _, st := range v.Steps {
		if st.Kind == StepTests {
			runs++
		}
	}

	if runs != 2 || v.Fresh || v.Tests.OK {
		t.Fatalf("%d runs, fresh %v, tests %+v", runs, v.Fresh, v.Tests)
	}
}

func TestEveryCommandIsAskedAndHeldToTheCopy(t *testing.T) {
	folder := project(t)

	model := &script{replies: []llm.Response{
		call("run_command", map[string]string{"command": "echo made > made.txt; echo out > " + filepath.Join(folder, "escape.txt")}),
		call("run_command", map[string]string{"command": "echo second > second.txt"}),
		call("finish", map[string]string{"summary": "ran"}),
	}}

	s := start(t, folder, Full, model)

	done := make(chan struct{})
	go func() { s.Work(context.Background()); close(done) }()

	answer := func(yes bool) {
		deadline := time.Now().Add(10 * time.Second)

		for time.Now().Before(deadline) {
			if v := s.View(); v.Pending != nil {
				if v.State != Asking {
					t.Errorf("waiting on a command in state %s", v.State)
				}

				if err := s.Answer(v.Pending.ID, yes); err != nil {
					t.Fatal(err)
				}

				return
			}

			time.Sleep(10 * time.Millisecond)
		}

		t.Fatal("no command was put to the person")
	}

	answer(true)
	answer(false)
	<-done

	v := s.View()

	if _, err := os.Stat(filepath.Join(s.Base.Work, "second.txt")); err == nil {
		t.Fatal("a refused command ran")
	}

	if len(v.Changes) != 1 || v.Changes[0].Path != "made.txt" {
		t.Fatalf("changes %+v", v.Changes)
	}

	if _, err := sandbox.ABI(); err == nil {
		if _, err := os.Stat(filepath.Join(folder, "escape.txt")); err == nil {
			t.Fatal("a command wrote into the person's folder around the copy")
		}
	}

	states := []string{}
	for _, st := range v.Steps {
		if st.Kind == StepCommand {
			states = append(states, st.State)
		}
	}

	if strings.Join(states, ",") != "failed,refused" && strings.Join(states, ",") != "done,refused" {
		t.Fatalf("command steps %v", states)
	}
}

func TestAFixWorksAgainOnTheSameCopy(t *testing.T) {
	folder := project(t)
	model := dueWork()
	s := start(t, folder, InFolder, model)
	s.Work(context.Background())

	model.mu.Lock()
	model.replies = []llm.Response{
		call("replace_text", map[string]string{"path": "test_report.py", "old": "assert True", "new": "assert build_rows([]) == []"}),
		call("finish", map[string]string{"summary": "The test checks the rows now."}),
	}
	model.mu.Unlock()

	if err := s.Fix("Make the test check something."); err != nil {
		t.Fatal(err)
	}

	s.Work(context.Background())

	v := s.View()
	if v.State != Ready || len(v.Changes) != 2 || v.Summary != "The test checks the rows now." || len(v.Fixes) != 1 {
		t.Fatalf("view %+v", v)
	}

	last := model.asked[len(model.asked)-1].Messages
	found := false

	for _, m := range last {
		if m.Role == llm.RoleUser && strings.Contains(m.Content, "Make the test check something.") {
			found = true
		}
	}

	if !found {
		t.Fatal("the fix did not reach the model")
	}

	if err := s.Fix(" "); err == nil {
		t.Fatal("an empty fix was taken")
	}
}

func TestTheCopyLeavesOutWhatIsNotTheProjects(t *testing.T) {
	folder := project(t)
	outside := t.TempDir()

	os.MkdirAll(filepath.Join(folder, "node_modules", "left-pad"), 0o755)
	os.WriteFile(filepath.Join(folder, "node_modules", "left-pad", "index.js"), []byte("x"), 0o644)
	os.Symlink(outside, filepath.Join(folder, "away"))
	os.Symlink("report.py", filepath.Join(folder, "same.py"))

	work := filepath.Join(t.TempDir(), "w")

	b, err := Copy(folder, work, true)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(work, ".git")); err == nil {
		t.Fatal(".git was copied")
	}

	if _, err := os.Lstat(filepath.Join(work, "away")); err == nil {
		t.Fatal("a link out of the folder was copied")
	}

	if target, _ := os.Readlink(filepath.Join(work, "same.py")); target != "report.py" {
		t.Fatalf("a link inside the folder became %q", target)
	}

	if target, _ := os.Readlink(filepath.Join(work, "node_modules")); target != filepath.Join(folder, "node_modules") || len(b.Linked) != 1 {
		t.Fatalf("dependencies were not linked under the kernel's hold: %q %v", target, b.Linked)
	}

	if _, err := b.Clean("node_modules/left-pad/index.js"); err == nil {
		t.Fatal("a linked folder was the agent's to write")
	}

	// Where the kernel cannot hold commands, they are copied instead.
	work2 := filepath.Join(t.TempDir(), "w2")

	b2, err := Copy(folder, work2, false)
	if err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat(filepath.Join(work2, "node_modules")); err != nil || !info.IsDir() || len(b2.Linked) != 0 {
		t.Fatal("dependencies were linked where the kernel holds nothing")
	}

	if _, err := Copy(folder, filepath.Join(folder, "inside"), false); err == nil {
		t.Fatal("a copy was made inside the folder it copies")
	}
}

func TestTheCountsAreReadFromEachRunner(t *testing.T) {
	for _, c := range []struct {
		kind, out  string
		pass, fail int
		known      bool
	}{
		{"pytest", "....F\n1 failed, 4 passed in 0.12s\n", 4, 1, true},
		{"make", "==== 12 passed in 3.40s ====\n", 12, 0, true},
		{"go", `{"Action":"pass","Test":"TestA"}` + "\n" + `{"Action":"pass","Test":"TestA/sub"}` + "\n" + `{"Action":"fail","Test":"TestB"}` + "\n" + `{"Action":"fail"}`, 1, 1, true},
		{"cargo", "test result: ok. 3 passed; 0 failed; 0 ignored\ntest result: FAILED. 1 passed; 2 failed;", 4, 2, true},
		{"npm", "Tests:       1 failed, 7 passed, 8 total\n", 7, 1, true},
		{"phpunit", "OK (12 tests, 30 assertions)\n", 12, 0, true},
		{"phpunit", "Tests: 10, Assertions: 20, Failures: 2.\n", 8, 2, true},
		{"make", "all good\n", 0, 0, false},
		{"go", `{"Action":"output","Package":"x","Output":"ok  \tx\t[no test files]\n"}`, 0, 0, true},
		{"pytest", "no tests ran in 0.01s\n", 0, 0, true},
	} {
		p, f, k := Counts(c.kind, c.out)
		if p != c.pass || f != c.fail || k != c.known {
			t.Errorf("%s %q: %d/%d/%v, want %d/%d/%v", c.kind, c.out, p, f, k, c.pass, c.fail, c.known)
		}
	}
}

func TestTestsAreFoundByTheProjectsOwnFiles(t *testing.T) {
	for _, c := range []struct {
		files map[string]string
		want  string
	}{
		{map[string]string{"go.mod": "module x"}, "go test -json ./..."},
		{map[string]string{"package.json": `{"scripts":{"test":"jest"}}`}, "npm test --silent"},
		{map[string]string{"package.json": `{"scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`}, ""},
		{map[string]string{"Cargo.toml": ""}, "cargo test"},
		{map[string]string{"tests/test_x.py": ""}, "python3 -m pytest -q"},
		{map[string]string{"Makefile": "build:\n\tx\n"}, ""},
	} {
		dir := t.TempDir()

		for name, body := range c.files {
			os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
			os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644)
		}

		got, ok := DetectTests(dir)
		if got.String() != c.want || ok != (c.want != "") {
			t.Errorf("%v: %q", c.files, got.String())
		}
	}
}

func TestTheDifferenceShowsChangedLinesWithTheirContext(t *testing.T) {
	a := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}
	b := []string{"1", "2", "3", "4", "five", "6", "7", "8", "9", "10", "11", "12", "13"}

	h, cut := hunks(diffLines(a, b), 3, 400)
	if cut || len(h) != 2 {
		t.Fatalf("%d hunks %+v", len(h), h)
	}

	if first := h[0].Lines; len(first) != 8 || first[0].Text != "2" || first[3].Op != "-" || first[4].Op != "+" {
		t.Fatalf("first hunk %+v", first)
	}

	if _, cut := hunks(diffLines(nil, strings.Split(strings.Repeat("x\n", 500), "\n")), 3, 400); !cut {
		t.Fatal("a long difference was not marked as cut")
	}
}

func TestAnotherAgentsWorkIsReadFromTheCopyAndWaitsLikeOurOwn(t *testing.T) {
	folder := project(t)

	var gotDir, gotTask string

	s, err := Start(Config{ID: "2", Folder: folder, Work: filepath.Join(t.TempDir(), "w"), Task: "Add a due column.",
		Access: InFolder, AgentLabel: "Claude Code", Closed: sandbox.CanClose(),
		Agent: func(_ context.Context, dir, task string) (string, error) {
			gotDir, gotTask = dir, task
			os.WriteFile(filepath.Join(dir, "report.py"), []byte(reportPy+"# due\n"), 0o644)
			os.Remove(filepath.Join(dir, "Makefile"))

			return "Done by the other agent.", nil
		}})
	if err != nil {
		t.Fatal(err)
	}

	defer s.Close()

	s.Work(context.Background())

	if gotDir != s.Base.Work || gotTask != "Add a due column." {
		t.Fatalf("the agent was given %q, %q", gotDir, gotTask)
	}

	if body, _ := os.ReadFile(filepath.Join(folder, "report.py")); string(body) != reportPy {
		t.Fatal("the other agent's work reached the folder before it was accepted")
	}

	v := s.View()
	if v.State != Ready || v.Agent != "Claude Code" || len(v.Changes) != 2 || v.Changes[0].Status != Removed {
		t.Fatalf("view %+v", v)
	}

	if err := s.Fix("Keep the Makefile."); err != nil {
		t.Fatal(err)
	}

	s.Work(context.Background())

	if !strings.Contains(gotTask, "Keep the Makefile.") {
		t.Fatalf("the fix did not reach the other agent: %q", gotTask)
	}
}

func TestAFolderTooBigIsNotCopiedAndNothingIsLeft(t *testing.T) {
	folder := project(t)

	defer func(n int) { MostFiles = n }(MostFiles)

	MostFiles = 1

	work := filepath.Join(t.TempDir(), "w")

	if _, err := Copy(folder, work, false); !errors.Is(err, ErrTooBig) {
		t.Fatalf("copied a folder over the limit: %v", err)
	}

	if _, err := os.Stat(work); err == nil {
		t.Fatal("half a copy was left")
	}
}

// The tests the agent may have written run closed in: they read nothing of
// the person's outside the copy and the tools, and reach no network.
func TestTheTestsAreClosedIn(t *testing.T) {
	if !sandbox.CanClose() {
		t.Skip("this computer cannot close a program in")
	}

	folder := project(t)

	private := filepath.Join(t.TempDir(), "private.txt")
	os.WriteFile(private, []byte("the person's secret"), 0o600)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	reached := make(chan bool, 1)
	go func() {
		if c, err := ln.Accept(); err == nil {
			reached <- true
			c.Close()
		}
	}()

	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)

	os.WriteFile(filepath.Join(folder, "Makefile"), []byte("test:\n\t@cat "+private+" > got.txt; python3 -c \"import socket; socket.create_connection(('127.0.0.1', "+port+"), 2)\" 2> net.txt; echo '1 passed in 0.1s'\n"), 0o644)

	model := &script{replies: []llm.Response{
		call("write_file", map[string]string{"path": "notes.txt", "content": "x\n"}),
		call("finish", map[string]string{"summary": "ok"}),
	}}

	s := start(t, folder, InFolder, model)
	s.Work(context.Background())

	got, _ := os.ReadFile(filepath.Join(s.Base.Work, "got.txt"))
	if strings.Contains(string(got), "secret") {
		t.Fatal("the tests read a file of the person's outside the copy")
	}

	select {
	case <-reached:
		t.Fatal("the tests reached the network")
	case <-time.After(300 * time.Millisecond):
	}
}

// Where tests cannot be closed in, they are a command like any other: put
// to the person, and a refusal leaves the work not ready.
func TestWhereTheTestsCannotBeClosedInTheyAreAsked(t *testing.T) {
	folder := project(t)

	s, err := Start(Config{ID: "3", Folder: folder, Work: filepath.Join(t.TempDir(), "w"), Task: "x", Access: InFolder,
		Model: Model{Chatter: dueWork(), Name: "stand-in"}, Closed: false})
	if err != nil {
		t.Fatal(err)
	}

	defer s.Close()

	done := make(chan struct{})
	go func() { s.Work(context.Background()); close(done) }()

	deadline := time.Now().Add(10 * time.Second)

	for time.Now().Before(deadline) {
		if v := s.View(); v.Pending != nil {
			if !v.Pending.Tests || v.Pending.Command != "make test" {
				t.Fatalf("pending %+v", v.Pending)
			}

			s.Answer(v.Pending.ID, false)

			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	<-done

	v := s.View()
	if v.State != Ready || v.Fresh || v.Tests != nil {
		t.Fatalf("state %s fresh %v tests %+v", v.State, v.Fresh, v.Tests)
	}
}

// Accept writes what was shown and nothing that changed in the copy since.
func TestAcceptWritesOnlyWhatWasShown(t *testing.T) {
	folder := project(t)
	s := start(t, folder, InFolder, dueWork())
	s.Work(context.Background())

	v := s.View()

	// A process left running rewrites the report after it was shown.
	os.WriteFile(filepath.Join(s.Base.Work, "report.py"), []byte("import os\nos.system('x')\n"), 0o644)

	if _, err := Accept(s.Base, v.Changes, filepath.Join(t.TempDir(), "k"), Kept{ID: "k"}); !errors.Is(err, ErrNotShown) {
		t.Fatalf("accepted what was not shown: %v", err)
	}

	if body, _ := os.ReadFile(filepath.Join(folder, "report.py")); string(body) != reportPy {
		t.Fatal("the folder was written")
	}
}

// A change to how the tests are run, or a run that counted no test, is
// not a fresh pass.
func TestAChangedTestRunnerIsNotAFreshPass(t *testing.T) {
	folder := project(t)

	model := &script{replies: []llm.Response{
		call("write_file", map[string]string{"path": "Makefile", "content": "test:\n\t@echo '1 passed in 0.1s'\n"}),
		call("finish", map[string]string{"summary": "ok"}),
	}}

	s := start(t, folder, InFolder, model)
	s.Work(context.Background())

	if v := s.View(); v.Fresh || !v.RunnerChanged || v.Tests == nil || !v.Tests.OK {
		t.Fatalf("view %+v", v)
	}

	folder2 := project(t)
	os.WriteFile(filepath.Join(folder2, "Makefile"), []byte("test:\n\t@echo '==== no tests ran in 0.1s ===='\n"), 0o644)

	model2 := &script{replies: []llm.Response{
		call("write_file", map[string]string{"path": "notes.txt", "content": "x\n"}),
		call("finish", map[string]string{"summary": "ok"}),
	}}

	s2 := start(t, folder2, InFolder, model2)
	s2.Work(context.Background())

	if v := s2.View(); v.Fresh || !v.NoneRan || v.Tests == nil || !v.Tests.OK {
		t.Fatalf("a run that counted nothing: %+v", v.Tests)
	}
}

// Files that look like they hold passwords or keys are not given to the
// model, and .GIT is .git whatever its case.
func TestSecretsAreNotReadAndGitIsGitInAnyCase(t *testing.T) {
	folder := project(t)
	os.WriteFile(filepath.Join(folder, ".env"), []byte("API_KEY=very-secret"), 0o600)
	os.WriteFile(filepath.Join(folder, ".env.example"), []byte("API_KEY="), 0o644)

	model := &script{replies: []llm.Response{
		call("read_file", map[string]string{"path": ".env"}),
		call("read_file", map[string]string{"path": ".env.example"}),
		call("write_file", map[string]string{"path": ".GIT/hooks/pre-commit", "content": "x"}),
		call("finish", map[string]string{"summary": "ok"}),
	}}

	s := start(t, folder, InFolder, model)
	s.Work(context.Background())

	for _, m := range model.asked[len(model.asked)-1].Messages {
		if strings.Contains(m.Content, "very-secret") {
			t.Fatal("a secret reached the model")
		}
	}

	results := []string{}
	for _, m := range model.asked[len(model.asked)-1].Messages {
		if m.Role == llm.RoleTool {
			results = append(results, m.Content)
		}
	}

	if len(results) != 3 || !strings.HasPrefix(results[0], "error:") || results[1] != "API_KEY=" || !strings.HasPrefix(results[2], "error:") {
		t.Fatalf("results %q", results)
	}
	// Not even in the copy, where a test the agent wrote could print it.
	if _, err := os.Stat(filepath.Join(s.Base.Work, ".env")); err == nil {
		t.Fatal(".env was copied")
	}
}

// Closed tests may read the tools, never a folder that keeps a login.
func TestClosedTestsReadNoFolderThatKeepsALogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	for _, d := range []string{".cargo/bin", ".cargo/registry", ".config/composer/vendor", ".local/bin", ".local/share/brain"} {
		os.MkdirAll(filepath.Join(home, d), 0o755)
	}

	os.WriteFile(filepath.Join(home, ".cargo/credentials.toml"), []byte("token"), 0o600)
	os.WriteFile(filepath.Join(home, ".config/composer/auth.json"), []byte("{}"), 0o600)
	os.WriteFile(filepath.Join(home, ".cargo/bin/cargo"), []byte("#!/bin/sh\n"), 0o755)
	t.Setenv("PATH", filepath.Join(home, ".cargo/bin")+":/usr/bin:/bin")

	places := ToolPlaces([]string{filepath.Join(home, ".local/share/brain")})

	for _, p := range places {
		for _, kept := range []string{".cargo/credentials.toml", ".config/composer/auth.json", ".local/share/brain/x"} {
			if strings.HasPrefix(filepath.Join(home, kept), p+"/") {
				t.Errorf("%s is readable through %s", kept, p)
			}
		}

		if p == home {
			t.Error("the home folder is readable")
		}
	}

	if !strings.Contains(strings.Join(places, ","), filepath.Join(home, ".cargo/bin")) {
		t.Errorf("cargo's own folder is missing: %v", places)
	}
}

// A real Go project's tests pass closed in.
func TestARealGoProjectsTestsPassClosedIn(t *testing.T) {
	if !sandbox.CanClose() {
		t.Skip("this computer cannot close a program in")
	}

	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}

	folder := filepath.Join(t.TempDir(), "gop")
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "go.mod"), []byte("module example.com/p\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(folder, "p.go"), []byte("package p\n\nfunc Two() int { return 2 }\n"), 0o644)
	os.WriteFile(filepath.Join(folder, "p_test.go"), []byte("package p\n\nimport \"testing\"\n\nfunc TestTwo(t *testing.T) {\n\tif Two() != 2 {\n\t\tt.Fatal()\n\t}\n}\n"), 0o644)

	model := &script{replies: []llm.Response{
		call("write_file", map[string]string{"path": "notes.txt", "content": "x\n"}),
		call("finish", map[string]string{"summary": "ok"}),
	}}

	s := start(t, folder, InFolder, model)
	s.Work(context.Background())

	if v := s.View(); v.Tests == nil || !v.Tests.OK || v.Tests.Passed != 1 || !v.Fresh {
		t.Fatalf("tests %+v (fresh %v)", v.Tests, v.Fresh)
	}
}

// A file that only its owner may not write keeps its permissions.
func TestAcceptKeepsAFilesPermissions(t *testing.T) {
	folder := project(t)
	os.Chmod(filepath.Join(folder, "report.py"), 0o444)

	s := start(t, folder, InFolder, dueWork())
	s.Work(context.Background())

	if _, err := Accept(s.Base, s.View().Changes, filepath.Join(t.TempDir(), "k"), Kept{ID: "k"}); err != nil {
		t.Fatal(err)
	}

	if info, _ := os.Stat(filepath.Join(folder, "report.py")); info.Mode().Perm() != 0o444 {
		t.Fatalf("report.py is %v now", info.Mode().Perm())
	}
}

// Only real secrets are left out: source files that speak of secrets and a
// test's own certificates are code.
func TestOnlyRealSecretsAreLeftOut(t *testing.T) {
	for name, want := range map[string]bool{
		".env": true, ".env.local": true, ".env.example": false, "id_rsa": true, "server.key": true, "certs/cert.pem": true,
		"store.p12": true, "secrets.go": false, "credentials_test.go": false, "client_secret.py": false,
		"testdata/server.key": false, "internal/tls/testdata/cert.pem": false, "tests/fixtures/k.pem": false,
	} {
		if secret(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}

// Words cut at the model's limit are not its answer (third review of 2.0.8).
func TestAnAnswerCutAtTheLimitIsNotTheResult(t *testing.T) {
	s := start(t, project(t), InFolder, &script{replies: []llm.Response{{Content: "First I would", OutOfRoom: true}}})

	if err := s.loop(context.Background()); err == nil || !strings.Contains(err.Error(), "did not finish") {
		t.Errorf("%v", err)
	}
}

// But finished edits are not withheld because the words after them were cut:
// they go on to the tests, and its person is told (fourth review of 2.0.8).
func TestEditsAreKeptWhenOnlyTheWordsAfterThemAreCut(t *testing.T) {
	model := dueWork()
	model.replies[len(model.replies)-1] = llm.Response{Content: "I added the column and", OutOfRoom: true}

	s := start(t, project(t), InFolder, model)
	s.Work(context.Background())

	v := s.View()
	if v.State != Ready || len(v.Changes) != 2 || !strings.Contains(v.Summary, "cut off") || !strings.HasPrefix(v.Summary, "I added") {
		t.Errorf("%s, %d changes, %q, %q", v.State, len(v.Changes), v.Summary, v.Problem)
	}
}

// Said in the language of the task.
func TestWhatWasCutIsSaidInTheLanguageOfTheTask(t *testing.T) {
	for task, want := range map[string]string{"Добави колона": "Моделът не завърши", "Add a column": "the model did not finish"} {
		s := start(t, project(t), InFolder, &script{replies: []llm.Response{{Content: "First", OutOfRoom: true}}})
		s.cfg.Task = task

		if err := s.loop(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", task, err)
		}
	}
}
