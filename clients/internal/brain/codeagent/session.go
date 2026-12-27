package codeagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/llm"
)

// How far the agent may reach, as the screen names them.
const (
	// ReadOnly reads the folder and answers.
	ReadOnly = "read"

	// InFolder may change files, in the copy, for its person to accept.
	InFolder = "folder"

	// Full may also run commands in the copy, each one asked first.
	Full = "full"
)

// States of a session.
const (
	Working  = "working"
	Asking   = "asking"   // a command waits for its person's yes
	Ready    = "ready"    // changes wait to be accepted
	Answered = "answered" // finished with nothing to accept
	Failed   = "failed"
	Stopped  = "stopped"
	Accepted = "accepted"
	Rejected = "rejected"
)

// Chatter is the model the agent works with.
type Chatter interface {
	Chat(ctx context.Context, req llm.Request) (llm.Response, error)
}

// Model is the model chosen for one task.
type Model struct {
	Chatter Chatter `json:"-"`

	// Name is what the provider is asked for, Label what the person sees.
	Name  string `json:"name"`
	Label string `json:"label"`

	// Local is a model on this computer; otherwise what the agent reads
	// goes to the service of the person's key.
	Local bool `json:"local"`
}

// Step is one line of what the agent did.
type Step struct {
	Kind  string        `json:"kind"`
	N     int           `json:"n,omitempty"`
	Text  string        `json:"text,omitempty"`
	Tests *TestRun      `json:"tests,omitempty"`
	State string        `json:"state"`
	Took  time.Duration `json:"took"`

	files map[string]bool
}

// Step kinds.
const (
	StepRead    = "read"
	StepWrote   = "wrote"
	StepTests   = "tests"
	StepNoTests = "notests"
	StepCommand = "command"
	StepFix     = "fix"
	StepWaits   = "waits"
	StepFailed  = "failed"
	StepAgent   = "agent"
)

// Pending is a command waiting for its person; Tests marks the run of
// the tests on a computer that cannot close them in.
type Pending struct {
	ID      int    `json:"id"`
	Command string `json:"command"`
	Tests   bool   `json:"tests,omitempty"`
}

// Config is what a session is made with.
type Config struct {
	ID     string
	Folder string

	// Work is a folder of the session's own (it must not exist): the copy
	// goes in Work/files and its temporary folder in Work/tmp.
	Work string

	Task   string
	Access string
	Model  Model

	// Link is whether dependency folders may be linked rather than
	// copied (see Copy): the kernel holds commands to the copy here, and
	// the work is the agent's own.
	Link bool

	// Closed is whether this computer can close the tests in (no network,
	// reading only Readable): when it cannot, they are asked about.
	Closed   bool
	Readable []string

	// Rules is the person's rules, as a block for the instructions.
	Rules string

	// Lang is the page's language, for how the agent answers.
	Lang string

	// Most is how many rounds with the model one piece of work may take.
	Most int

	/*
	 * Agent, when set, is another coding agent doing the work instead of
	 * the model (Claude Code, Codex, Cursor's agent, signed in by the
	 * person): it is given the copy's folder and the task, and whatever
	 * differs in the copy afterwards is its work, shown and accepted the
	 * same way. AgentLabel names it on the screen.
	 */
	Agent      func(ctx context.Context, dir, task string) (string, error)
	AgentLabel string
}

// Session is one task for the agent.
type Session struct {
	cfg Config

	Base     Base
	Commands Commands
	Test     TestCommand
	HasTests bool

	Started time.Time

	// working is a Work under way: Close waits for it.
	working sync.WaitGroup

	mu        sync.Mutex
	state     string
	steps     []Step
	summary   string
	problem   string
	touched   map[string]bool
	changes   []FileChange
	changeSeq int
	tests     *TestRun
	testsSeq  int
	pending   *Pending
	answer    chan bool
	asks      int
	messages  []llm.Message
	fixes     []string
	stop      context.CancelFunc
}

// Start copies the folder and makes the session; the work itself is
// Work's.
func Start(cfg Config) (*Session, error) {
	switch cfg.Access {
	case ReadOnly, InFolder, Full:
	default:
		return nil, fmt.Errorf("access is read, folder or full, not %q", cfg.Access)
	}

	if strings.TrimSpace(cfg.Task) == "" {
		return nil, errors.New("say what the agent should do")
	}

	if cfg.Model.Chatter == nil && cfg.Agent == nil {
		return nil, errors.New("no model was chosen")
	}

	if cfg.Most <= 0 {
		cfg.Most = 40
	}

	if err := os.MkdirAll(filepath.Dir(cfg.Work), 0o700); err != nil {
		return nil, err
	}

	if err := os.Mkdir(cfg.Work, 0o700); err != nil {
		return nil, err
	}

	files, tmp, cache := filepath.Join(cfg.Work, "files"), filepath.Join(cfg.Work, "tmp"), filepath.Join(cfg.Work, "cache")

	for _, d := range []string{tmp, cache} {
		if err := os.Mkdir(d, 0o700); err != nil {
			os.RemoveAll(cfg.Work)

			return nil, err
		}
	}

	base, err := Copy(cfg.Folder, files, cfg.Link)
	if err != nil {
		os.RemoveAll(cfg.Work)

		return nil, err
	}

	s := &Session{cfg: cfg, Base: base, Started: time.Now(), state: Working, touched: map[string]bool{}}

	// Writing: the copy, its temporary folder and caches, nothing else.
	readable := append([]string{}, cfg.Readable...)
	for _, l := range base.Linked {
		readable = append(readable, filepath.Join(cfg.Folder, filepath.FromSlash(l)))
	}

	s.Commands = Commands{Writable: []string{files, tmp, cache, "/dev"}, Tmp: tmp, Cache: cache, Readable: readable, Closed: cfg.Closed}
	s.Test, s.HasTests = DetectTests(files)

	s.messages = []llm.Message{
		{Role: llm.RoleSystem, Content: instructions(cfg, base)},
		{Role: llm.RoleUser, Content: strings.TrimSpace(cfg.Task)},
	}

	return s, nil
}

// instructions are what the model is told about the work.
func instructions(cfg Config, base Base) string {
	var b strings.Builder

	b.WriteString("You are a coding agent working on a project for this computer's user. ")
	b.WriteString("You work in a copy of their folder; paths are relative to the project's top folder (\".\"). ")
	b.WriteString("Use the tools to look at the files and to change them. Read a file before you change it. ")

	switch cfg.Access {
	case ReadOnly:
		b.WriteString("You may ONLY READ: do not change, create or remove any file. Answer the task from what you read.\n")
	case InFolder:
		b.WriteString("You may change, create and remove files in the folder. You cannot run commands. ")
		b.WriteString("The program runs the project's tests itself (run_tests); its result, not yours, decides whether the work is done.\n")
	case Full:
		b.WriteString("You may change files, and you may run a command in the folder with run_command when the work needs one: ")
		b.WriteString("the user is asked before every command and may refuse it. The program runs the project's tests itself (run_tests).\n")
	}

	if cfg.Access != ReadOnly {
		b.WriteString("When the task asks for a feature or a fix, add or change a test for it when the project has tests. ")
		b.WriteString("Nothing you write reaches the user's folder until they accept it.\n")
	}

	if left := base.Secrets(); len(left) > 0 {
		b.WriteString("These files look like they hold passwords or keys and are left out of the copy; they exist in the real folder, do not create or replace them: " +
			strings.Join(left, ", ") + ".\n")
	}

	if len(base.Linked) > 0 {
		b.WriteString("These folders are the project's dependencies and are not yours to read or change: " + strings.Join(base.Linked, ", ") + ".\n")
	}

	if cfg.Rules != "" {
		b.WriteString("\n" + cfg.Rules + "\n")
	}

	lang := "the language the task is written in"
	if cfg.Lang == "bg" {
		lang = "Bulgarian"
	}

	b.WriteString("\nWhen you have finished, call finish with two or three sentences in " + lang + ": what you found or did, and which files you changed.")

	return b.String()
}

// tools are what the model may call for the access chosen.
func (s *Session) tools() []llm.ToolSpec {
	path := `{"type":"object","properties":{"path":{"type":"string","description":"Path inside the project, e.g. src/main.py"}},"required":["path"]}`

	list := []llm.ToolSpec{
		{Name: "list_files", Description: "List the files under a folder of the project (\".\" for all of it).", Parameters: json.RawMessage(path)},
		{Name: "read_file", Description: "Read one file of the project.", Parameters: json.RawMessage(path)},
	}

	if s.cfg.Access != ReadOnly {
		list = append(list,
			llm.ToolSpec{Name: "write_file", Description: "Write a whole file (new, or replacing what it held).",
				Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string","description":"The whole new content of the file."}},"required":["path","content"]}`)},
			llm.ToolSpec{Name: "replace_text", Description: "Replace one exact piece of text in a file with another. The old text must appear exactly once.",
				Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"old":{"type":"string"},"new":{"type":"string"}},"required":["path","old","new"]}`)},
			llm.ToolSpec{Name: "delete_file", Description: "Remove one file of the project.", Parameters: json.RawMessage(path)},
			llm.ToolSpec{Name: "run_tests", Description: "Have the program run the project's tests and tell you what they said.",
				Parameters: json.RawMessage(`{"type":"object","properties":{}}`)},
		)
	}

	if s.cfg.Access == Full {
		list = append(list, llm.ToolSpec{Name: "run_command",
			Description: "Run one shell command in the project folder. The user is asked first, every time, and may refuse.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}`)})
	}

	return append(list, llm.ToolSpec{Name: "finish", Description: "Say you have finished, with a short summary for the user.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"summary":{"type":"string"}},"required":["summary"]}`)})
}

// Go starts Work in the background; Close waits for it to end.
func (s *Session) Go(ctx context.Context) {
	s.working.Add(1)

	go func() {
		defer s.working.Done()

		s.Work(ctx)
	}()
}

// Work lets the agent work until it finishes, fails or is stopped. It is
// called once by whoever started the session, and again for each fix.
func (s *Session) Work(parent context.Context) {
	ctx, stop := context.WithTimeout(parent, 30*time.Minute)
	defer stop()

	s.mu.Lock()
	s.stop = stop
	s.mu.Unlock()

	var err error

	if s.cfg.Agent != nil {
		err = s.byAgent(ctx)
	} else {
		err = s.loop(ctx)
	}

	s.mu.Lock()
	stopped := s.state == Stopped
	s.mu.Unlock()

	if stopped {
		return
	}

	if err != nil {
		s.fail(err)

		return
	}

	if s.cfg.Access == ReadOnly {
		s.set(Answered)

		return
	}

	if len(Changes(s.Base, s.touchedList())) == 0 {
		s.set(Answered)

		return
	}

	s.mu.Lock()
	fresh := s.tests != nil && s.testsSeq == s.changeSeq
	s.mu.Unlock()

	// The program's own run, on what the agent left, unless the last run
	// was already after the last change.
	if !fresh {
		s.testsNow(ctx)
	}

	if ctx.Err() != nil {
		s.fail(ctx.Err())

		return
	}

	// What is shown is read after the tests: a runner that formats or
	// rewrites a file has had its say, and Accept writes only what was
	// shown (FileChange.Hash).
	changes := Changes(s.Base, s.touchedList())

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.state == Stopped {
		return
	}

	s.changes = changes

	if len(changes) == 0 {
		s.state = Answered

		return
	}

	s.steps = append(s.steps, Step{Kind: StepWaits, State: "waiting"})
	s.state = Ready
}

// byAgent has the other agent do the work in the copy.
func (s *Session) byAgent(ctx context.Context) error {
	s.mu.Lock()
	task := s.cfg.Task
	for _, f := range s.fixes {
		task += "\n\nThe user looked at your work and asks for this:\n" + f
	}
	s.addStep(Step{Kind: StepAgent, Text: s.cfg.AgentLabel, State: "working"})
	at := len(s.steps) - 1
	s.mu.Unlock()

	started := time.Now()
	said, err := s.cfg.Agent(ctx, s.Base.Work, task)

	s.mu.Lock()
	s.steps[at].Took, s.steps[at].State = time.Since(started), "done"
	if err != nil {
		s.steps[at].State = "failed"
	}
	s.mu.Unlock()

	// Whatever differs in the copy now is its work, said or not.
	now := snapshot(s.Base)

	s.mu.Lock()
	for p, h := range now {
		if s.Base.Files[p] != h && !s.touched[p] {
			s.touched[p] = true
			s.changeSeq++
		}
	}

	for p := range s.Base.Files {
		if _, ok := now[p]; !ok && !s.touched[p] {
			s.touched[p] = true
			s.changeSeq++
		}
	}
	s.mu.Unlock()

	if err != nil {
		return err
	}

	s.said(said)

	return nil
}

func (s *Session) loop(ctx context.Context) error {
	root, err := os.OpenRoot(s.Base.Work)
	if err != nil {
		return err
	}
	defer root.Close()

	for round := 0; round < s.cfg.Most; round++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		s.mu.Lock()
		s.trim()
		messages := append([]llm.Message{}, s.messages...)
		s.mu.Unlock()

		// The model's time is the step's it led to: reading and writing
		// take the model longer than the disk.
		started := time.Now()

		reply, err := s.cfg.Model.Chatter.Chat(ctx, llm.Request{Model: s.cfg.Model.Name, Messages: messages, Tools: s.tools()})
		if err != nil {
			return fmt.Errorf("the model did not answer: %w", err)
		}

		s.mu.Lock()
		s.messages = append(s.messages, llm.Message{Role: llm.RoleAssistant, Content: reply.Content, ToolCalls: reply.ToolCalls})
		s.mu.Unlock()

		if len(reply.ToolCalls) == 0 && reply.OutOfRoom {
			if len(Changes(s.Base, s.touchedList())) == 0 {
				return llm.ErrCutShort(llm.SaysBulgarian(s.cfg.Task))
			}

			// What it did is there to be tested and looked at all the same.
			s.said(reply.Content + "\n\n" + llm.WorkCutShort(s.cfg.Task))

			return nil
		}

		if len(reply.ToolCalls) == 0 {
			// Words without a call: that is its answer.
			s.said(reply.Content)

			return nil
		}

		for _, call := range reply.ToolCalls {
			if call.Name == "finish" {
				var a struct {
					Summary string `json:"summary"`
				}

				_ = json.Unmarshal(call.Arguments, &a)
				s.said(orElse(a.Summary, reply.Content))
				s.result(call, "finished")

				return nil
			}

			out, err := s.call(ctx, root, call)

			if err != nil {
				out = "error: " + err.Error()
			}

			// Reading and writing are timed here; tests and commands time
			// themselves.
			s.mu.Lock()
			if n := len(s.steps); n > 0 && s.steps[n-1].State == "done" &&
				(s.steps[n-1].Kind == StepRead || s.steps[n-1].Kind == StepWrote) {
				s.steps[n-1].Took += time.Since(started)
			}
			s.mu.Unlock()

			started = time.Now()

			s.result(call, out)
		}
	}

	return fmt.Errorf("it took more than %d rounds without finishing", s.cfg.Most)
}

// mostSaid is how much the messages may hold before older tool results
// are dropped: forty rounds of whole files would outgrow any model.
const mostSaid = 1 << 20

// trim drops the oldest tool results, keeping their place, while the
// messages hold more than mostSaid. Called with s.mu held.
func (s *Session) trim() {
	total := 0
	for _, m := range s.messages {
		total += len(m.Content)
	}

	for i := range s.messages {
		if total <= mostSaid {
			return
		}

		if m := s.messages[i]; m.Role == llm.RoleTool && len(m.Content) > 200 {
			total -= len(m.Content)
			s.messages[i].Content = "[read earlier; dropped to save room. Read it again if you need it.]"
			total += len(s.messages[i].Content)
		}
	}
}

func (s *Session) result(call llm.ToolCall, out string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.messages = append(s.messages, llm.Message{Role: llm.RoleTool, ToolCallID: call.ID, Name: call.Name, Content: out})
}

func (s *Session) said(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.summary = strings.TrimSpace(text)
}

// mostRead is how much of one file the model is given.
const mostRead = 200 << 10

func (s *Session) call(ctx context.Context, root *os.Root, call llm.ToolCall) (string, error) {
	var a struct {
		Path    string `json:"path"`
		Content string `json:"content"`
		Old     string `json:"old"`
		New     string `json:"new"`
		Command string `json:"command"`
	}

	if err := json.Unmarshal(call.Arguments, &a); err != nil && len(call.Arguments) > 0 {
		return "", fmt.Errorf("the arguments are not JSON: %v", err)
	}

	writes := map[string]bool{"write_file": true, "replace_text": true, "delete_file": true, "run_tests": true}

	if writes[call.Name] && s.cfg.Access == ReadOnly {
		return "", errors.New("this task may only read")
	}

	if call.Name == "run_command" && s.cfg.Access != Full {
		return "", errors.New("this task may not run commands")
	}

	switch call.Name {
	case "list_files":
		rel, err := s.Base.Clean(a.Path)
		if err != nil {
			return "", err
		}

		return s.list(root, rel)

	case "read_file":
		rel, err := s.Base.Clean(a.Path)
		if err != nil {
			return "", err
		}

		info, err := root.Lstat(rel)
		if err != nil {
			return "", fmt.Errorf("there is no file %s", rel)
		}

		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("%s is not a file", rel)
		}

		if secret(rel) {
			return "", fmt.Errorf("%s looks like it holds passwords or keys, so it is not given to you; work without it", rel)
		}

		body, err := root.ReadFile(rel)
		if err != nil {
			return "", err
		}

		s.step(StepRead, rel, 0)

		if !text(body) {
			return fmt.Sprintf("%s is not a text file (%d bytes)", rel, len(body)), nil
		}

		if len(body) > mostRead {
			return string(body[:mostRead]) + fmt.Sprintf("\n[only the first %d of %d bytes shown]", mostRead, len(body)), nil
		}

		return string(body), nil

	case "write_file", "replace_text", "delete_file":
		rel, err := s.Base.Clean(a.Path)
		if err != nil {
			return "", err
		}

		if rel == "." {
			return "", errors.New("name a file")
		}

		if err := s.write(root, call.Name, rel, a.Content, a.Old, a.New); err != nil {
			return "", err
		}

		return "done", nil

	case "run_tests":
		if !s.HasTests {
			s.mu.Lock()
			s.addStep(Step{Kind: StepNoTests, State: "done"})
			s.mu.Unlock()

			return "the program found no tests to run in this project", nil
		}

		r := s.testsNow(ctx)

		return testsSaid(r), nil

	case "run_command":
		return s.command(ctx, strings.TrimSpace(a.Command))
	}

	return "", fmt.Errorf("there is no tool %q", call.Name)
}

func (s *Session) list(root *os.Root, rel string) (string, error) {
	var out []string

	err := fs.WalkDir(root.FS(), rel, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if p == rel && d.IsDir() {
			return nil
		}

		if _, bad := s.Base.Clean(p); bad != nil {
			if d.IsDir() {
				return fs.SkipDir
			}

			return nil
		}

		if len(out) >= 500 {
			return fs.SkipAll
		}

		if d.IsDir() {
			out = append(out, p+"/")
		} else if d.Type()&fs.ModeSymlink == 0 {
			out = append(out, p)
		}

		return nil
	})
	if err != nil {
		return "", err
	}

	if len(out) == 0 {
		return "(no files)", nil
	}

	s.step(StepRead, "", 0)

	if len(out) >= 500 {
		out = append(out, "[more files not listed]")
	}

	return strings.Join(out, "\n"), nil
}

func (s *Session) write(root *os.Root, how, rel, content, old, replacement string) error {
	info, err := root.Lstat(rel)

	exists := err == nil

	if exists && !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", rel)
	}

	mode := fs.FileMode(0o644)
	if exists {
		mode = info.Mode().Perm()
	}

	switch how {
	case "delete_file":
		if !exists {
			return fmt.Errorf("there is no file %s", rel)
		}

		if err := root.Remove(rel); err != nil {
			return err
		}

	case "replace_text":
		if !exists {
			return fmt.Errorf("there is no file %s", rel)
		}

		body, err := root.ReadFile(rel)
		if err != nil {
			return err
		}

		if old == "" {
			return errors.New("say which text to replace")
		}

		switch n := strings.Count(string(body), old); n {
		case 0:
			return fmt.Errorf("the text to replace is not in %s; read the file again", rel)
		case 1:
		default:
			return fmt.Errorf("the text to replace is in %s %d times; give more of it", rel, n)
		}

		if err := root.WriteFile(rel, []byte(strings.Replace(string(body), old, replacement, 1)), mode); err != nil {
			return err
		}

	default:
		if dir := filepath.Dir(rel); dir != "." {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}

		if err := root.WriteFile(rel, []byte(content), mode); err != nil {
			return err
		}
	}

	s.mu.Lock()
	s.touched[rel] = true
	s.changeSeq++
	s.mu.Unlock()

	s.step(StepWrote, rel, 0)

	return nil
}

// step adds a line, or counts into the last one when it is the same kind.
func (s *Session) step(kind, file string, took time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if n := len(s.steps); n > 0 && s.steps[n-1].Kind == kind && s.steps[n-1].State == "done" {
		last := &s.steps[n-1]

		if file != "" && !last.files[file] {
			last.files[file] = true
			last.N++
		}

		last.Took += took

		return
	}

	st := Step{Kind: kind, State: "done", Took: took, files: map[string]bool{}}

	if file != "" {
		st.files[file] = true
		st.N = 1
	}

	s.addStep(st)
}

func (s *Session) addStep(st Step) { s.steps = append(s.steps, st) }

// testsNow runs the tests of the copy as a step.
func (s *Session) testsNow(ctx context.Context) *TestRun {
	if !s.HasTests {
		s.mu.Lock()
		s.addStep(Step{Kind: StepNoTests, State: "done"})
		s.mu.Unlock()

		return nil
	}

	// Where they cannot be closed in, the tests are a command like any
	// other: the agent may have written them, so they are asked about.
	if !s.Commands.Closed {
		yes, err := s.ask(ctx, s.Test.String(), true)
		if err != nil || !yes {
			return nil
		}
	}

	s.mu.Lock()
	seq := s.changeSeq
	s.addStep(Step{Kind: StepTests, State: "working", Text: s.Test.String()})
	at := len(s.steps) - 1
	s.mu.Unlock()

	r := s.Commands.RunTests(ctx, s.Base.Work, s.Test, s.Commands.Closed)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.steps[at].Tests = &r
	s.steps[at].Took = r.Took
	s.steps[at].State = "done"

	if !r.OK {
		s.steps[at].State = "failed"
	}

	s.tests, s.testsSeq = &r, seq

	return &r
}

func testsSaid(r *TestRun) string {
	if r == nil {
		return "no tests"
	}

	var b strings.Builder

	switch {
	case r.Error != "":
		b.WriteString("The tests could not be run: " + r.Error)
	case r.OK:
		b.WriteString("The tests passed")
	default:
		b.WriteString("The tests FAILED")
	}

	if r.Known {
		fmt.Fprintf(&b, " (%d passed, %d failed)", r.Passed, r.Failed)
	}

	b.WriteString(".\n" + r.Tail)

	return b.String()
}

/*
 * ask puts one command to its person and waits for the answer: a command
 * the agent asked for, or the tests where they cannot be closed in. The
 * question is a step that says how it was answered.
 */
func (s *Session) ask(ctx context.Context, command string, tests bool) (bool, error) {
	kind := StepCommand
	if tests {
		kind = StepTests
	}

	s.mu.Lock()
	s.asks++
	s.pending = &Pending{ID: s.asks, Command: command, Tests: tests}
	s.answer = make(chan bool, 1)
	answer := s.answer
	s.addStep(Step{Kind: kind, Text: command, State: "waiting"})
	at := len(s.steps) - 1
	s.state = Asking
	s.mu.Unlock()

	var yes bool

	select {
	case yes = <-answer:
	case <-ctx.Done():
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.pending, s.answer = nil, nil

	if s.state == Asking {
		s.state = Working
	}

	if ctx.Err() != nil {
		s.steps[at].State = "refused"

		return false, ctx.Err()
	}

	if !yes {
		s.steps[at].State = "refused"

		return false, nil
	}

	if tests {
		// The run itself is the next line.
		s.steps = append(s.steps[:at], s.steps[at+1:]...)
	}

	return true, nil
}

/*
 * command asks its person about one command and runs it in the copy on a
 * yes, writing only in the copy; whatever it changed there is the agent's
 * work from then on.
 */
func (s *Session) command(ctx context.Context, command string) (string, error) {
	if command == "" {
		return "", errors.New("say which command")
	}

	yes, err := s.ask(ctx, command, false)
	if err != nil {
		return "", err
	}

	if !yes {
		return "the user refused this command; do the work without it, or finish and say what is missing", nil
	}

	s.mu.Lock()
	at := len(s.steps) - 1
	s.steps[at].State = "working"
	s.mu.Unlock()

	before := snapshot(s.Base)
	started := time.Now()

	code, out, err := s.Commands.Run(ctx, s.Base.Work, 5*time.Minute, false, "sh", "-c", command)

	after := snapshot(s.Base)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.steps[at].Took = time.Since(started)
	s.steps[at].State = "done"

	for p, h := range after {
		if before[p] != h {
			s.touched[p] = true
			s.changeSeq++
		}
	}

	for p := range before {
		if _, ok := after[p]; !ok {
			s.touched[p] = true
			s.changeSeq++
		}
	}

	if err != nil {
		s.steps[at].State = "failed"

		return "", err
	}

	if code != 0 {
		s.steps[at].State = "failed"
	}

	return fmt.Sprintf("exit code %d\n%s", code, tail(out, 60, 8000)), nil
}

// snapshot is every file of the copy the agent may write, by its hash.
func snapshot(b Base) map[string]string {
	out := map[string]string{}

	filepath.WalkDir(b.Work, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == b.Work {
			return nil
		}

		rel, _ := filepath.Rel(b.Work, p)

		if _, bad := b.Clean(rel); bad != nil {
			if d.IsDir() {
				return fs.SkipDir
			}

			return nil
		}

		if d.Type().IsRegular() {
			if body, err := os.ReadFile(p); err == nil {
				out[filepath.ToSlash(rel)] = Hash(body)
			}
		}

		return nil
	})

	return out
}

// Answer is its person's answer to the command waiting.
func (s *Session) Answer(id int, yes bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.pending == nil || s.pending.ID != id || s.answer == nil {
		return errors.New("no command is waiting for an answer")
	}

	s.answer <- yes
	s.answer, s.pending = nil, nil

	return nil
}

/*
 * Fix asks the agent to change its work: its person's words go to it as
 * the next message, and it works again on the same copy. Only a session
 * that has finished can be asked.
 */
func (s *Session) Fix(words string) error {
	words = strings.TrimSpace(words)
	if words == "" {
		return errors.New("say what to fix")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	switch s.state {
	case Ready, Answered, Failed:
	default:
		return errors.New("the agent can be asked for a fix when it has finished")
	}

	s.messages = append(s.messages, llm.Message{Role: llm.RoleUser,
		Content: "The user looked at your work and asks for this:\n" + words})
	s.fixes = append(s.fixes, words)
	s.state, s.problem, s.summary = Working, "", ""
	s.changes = nil

	// What was there is done: the lines of the new work follow the fix.
	for i := range s.steps {
		if s.steps[i].Kind == StepWaits {
			s.steps[i].State = "done"
		}
	}

	s.addStep(Step{Kind: StepFix, Text: words, State: "done"})

	return nil
}

// Stop ends the work where it is.
func (s *Session) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.state == Working || s.state == Asking {
		s.state = Stopped
	}

	if s.stop != nil {
		s.stop()
	}

	if s.answer != nil {
		s.answer <- false
		s.answer = nil
	}
}

func (s *Session) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.state == Stopped {
		return
	}

	s.state, s.problem = Failed, err.Error()
	s.addStep(Step{Kind: StepFailed, Text: err.Error(), State: "failed"})
}

func (s *Session) set(state string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.state != Stopped {
		s.state = state
	}
}

func (s *Session) touchedList() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]string, 0, len(s.touched))
	for p := range s.touched {
		out = append(out, p)
	}

	sort.Strings(out)

	return out
}

// Mark ends a session that was accepted or rejected.
func (s *Session) Mark(state string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.state = state
	for i := range s.steps {
		if s.steps[i].Kind == StepWaits {
			s.steps[i].State = "done"
		}
	}
}

// View is the session as the screen reads it.
type View struct {
	ID      string       `json:"id"`
	Folder  string       `json:"folder"`
	Task    string       `json:"task"`
	Fixes   []string     `json:"fixes,omitempty"`
	Access  string       `json:"access"`
	Model   Model        `json:"model"`
	State   string       `json:"state"`
	Steps   []Step       `json:"steps"`
	Summary string       `json:"summary,omitempty"`
	Problem string       `json:"problem,omitempty"`
	Changes []FileChange `json:"changes,omitempty"`
	Tests   *TestRun     `json:"tests,omitempty"`

	// Fresh is whether the last run of the tests was after the last
	// change and passed: the work is ready only then.
	Fresh bool `json:"fresh"`

	// NoTests is a project in which the program found no tests to run.
	NoTests  bool   `json:"no_tests"`
	TestWith string `json:"test_with,omitempty"`

	Pending *Pending `json:"pending,omitempty"`

	// Moved is a file changed in the folder since the copy was made.
	Moved bool `json:"moved"`

	// RunnerChanged: the agent changed how the tests are run (a Makefile,
	// package.json, conftest.py...); NoneRan: the run counted no test.
	// Either way the pass is not taken as fresh.
	RunnerChanged bool `json:"runner_changed"`
	NoneRan       bool `json:"none_ran"`

	// Seen is a fingerprint of the changes as shown: Accept is given it
	// back and refuses when the changes are not those any more.
	Seen string `json:"seen,omitempty"`

	Linked  []string  `json:"linked,omitempty"`
	Started time.Time `json:"started"`

	// Agent names another agent that did the work, when one did.
	Agent string `json:"agent,omitempty"`
}

// View is how the session stands.
func (s *Session) View() View {
	s.mu.Lock()
	defer s.mu.Unlock()

	v := View{Agent: s.cfg.AgentLabel, ID: s.cfg.ID, Folder: s.cfg.Folder, Task: s.cfg.Task, Fixes: append([]string{}, s.fixes...),
		Access: s.cfg.Access, Model: s.cfg.Model, State: s.state, Summary: s.summary, Problem: s.problem,
		Changes: append([]FileChange{}, s.changes...), Tests: s.tests, NoTests: !s.HasTests,
		TestWith: s.Test.String(), Linked: s.Base.Linked, Started: s.Started}

	v.Steps = make([]Step, len(s.steps))
	copy(v.Steps, s.steps)

	if s.pending != nil {
		p := *s.pending
		v.Pending = &p
	}

	for p := range s.touched {
		if runnerFiles[strings.ToLower(filepath.Base(p))] {
			v.RunnerChanged = true
		}
	}

	// A pass whose tests could not be counted is not taken as proof
	// either: the agent could have made the runner exit with 0.
	v.NoneRan = s.tests != nil && s.tests.OK && (!s.tests.Known || s.tests.Passed == 0)

	v.Fresh = s.tests != nil && s.tests.OK && s.testsSeq == s.changeSeq && !v.RunnerChanged && !v.NoneRan
	v.Seen = Fingerprint(s.changes)

	// Whether a file was changed in the folder since the copy is read now,
	// not when the agent finished: the person may be editing it meanwhile.
	for i := range v.Changes {
		v.Changes[i].Moved = s.Base.movedNow(v.Changes[i])

		if v.Changes[i].Moved {
			v.Moved = true
		}
	}

	return v
}

// State is where the session is.
func (s *Session) State() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.state
}

// Changed is what the agent changed, as last read.
func (s *Session) Changed() []FileChange {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]FileChange{}, s.changes...)
}

// Task is what it was asked, and Summary what it said.
func (s *Session) Task() string { return s.cfg.Task }

func (s *Session) Summary() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.summary
}

// Close stops the work, waits for it to end and removes the copy.
func (s *Session) Close() {
	s.Stop()
	s.working.Wait()
	os.RemoveAll(s.cfg.Work)
}

func orElse(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return strings.TrimSpace(fallback)
	}

	return s
}

// movedNow is whether the folder's file is no longer what the copy was
// made from.
func (b Base) movedNow(c FileChange) bool {
	now, err := readRegular(filepath.Join(b.Folder, filepath.FromSlash(c.Path)))

	was, existed := b.Files[c.Path]
	if !existed {
		return err == nil
	}

	return err != nil || Hash(now) != was
}

// runnerFiles are the files that say how a project's tests are run.
var runnerFiles = map[string]bool{
	"makefile": true, "gnumakefile": true, "package.json": true, "go.mod": true, "cargo.toml": true,
	"composer.json": true, "phpunit.xml": true, "phpunit.xml.dist": true, "pytest.ini": true,
	"pyproject.toml": true, "setup.cfg": true, "tox.ini": true, "conftest.py": true,
}

// Fingerprint names a set of changes by their paths, kinds and contents.
func Fingerprint(changes []FileChange) string {
	var b strings.Builder

	for _, c := range changes {
		b.WriteString(c.Path + "\x00" + c.Status + "\x00" + c.Hash + "\n")
	}

	if b.Len() == 0 {
		return ""
	}

	return Hash([]byte(b.String()))[:16]
}
