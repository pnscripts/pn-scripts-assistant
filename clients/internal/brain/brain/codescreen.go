package brain

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/codeagent"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/orchestrator"
	"pn-scripts-assistant/internal/brain/rules"
	"pn-scripts-assistant/internal/brain/sandbox"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The Code screen (interface 2.0 step 6): the assistant's own coding agent
 * (package codeagent) given one task in a folder its person chose, with a
 * model chosen for that task (one on this computer, or one reached with the
 * person's own key, through the router, which privacy decides), and how far
 * it may reach: only reading, changing files, or also commands, each one
 * asked. It works in a copy; what it changed waits on the screen with the
 * tests the program ran, and reaches the folder only when its person
 * accepts it. Accepted changes are kept so that each can be taken back.
 *
 * One task at a time. The same task may go to another coding agent on this
 * computer (Claude Code, Codex, Cursor's agent): it works in a copy too,
 * and what it did waits the same way.
 */

// codeDesk is the screen's agent and what the person last chose.
type codeDesk struct {
	mu      sync.Mutex
	run     *codeagent.Session
	chosen  string
	recent  []string
	cleaned bool

	// starting is a task whose copy is being made, outside the lock;
	// cancelled is that task turned down before its copy was made.
	starting, cancelled bool

	// elsewhere is whether the task in run was given to a model or an
	// agent that answers from a service (asked again before every fix).
	elsewhere bool

	// problem is why the last task could not start (its copy), problemKey
	// the word the page says it by.
	problem, problemKey string
}

// CodeModel is one model the agent can work with.
type CodeModel struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Label string `json:"label"`
	Local bool   `json:"local"`

	// Service names the company of a key ("Anthropic").
	Service string `json:"service,omitempty"`
}

// CodeAccepted is one accepted change on the screen.
type CodeAccepted struct {
	ID      string    `json:"id"`
	Task    string    `json:"task"`
	Summary string    `json:"summary,omitempty"`
	Folder  string    `json:"folder"`
	At      time.Time `json:"at"`
	Files   []string  `json:"files"`
	Model   string    `json:"model,omitempty"`
}

// CodeScreen is everything the screen shows.
type CodeScreen struct {
	Models []CodeModel `json:"models"`
	Chosen string      `json:"chosen,omitempty"`

	// Recent is the folders tasks were given in, newest first.
	Recent []string `json:"recent"`

	Run *codeagent.View `json:"run,omitempty"`

	// Starting is a task whose working copy is being made.
	Starting bool `json:"starting"`

	// Problem is why the last task could not start, ProblemKey its word.
	Problem    string `json:"problem,omitempty"`
	ProblemKey string `json:"problem_key,omitempty"`

	Accepted []CodeAccepted `json:"accepted"`

	// Kernel is whether the kernel holds commands to the copy here, and
	// Closed whether the tests can also be kept from the network and the
	// person's files (otherwise they are asked about).
	Kernel bool `json:"kernel"`
	Closed bool `json:"closed"`

	// Agents are the other coding agents on this computer.
	Agents []tools.CodingAgent `json:"agents"`

	// Privacy is the privacy mode, for why a key cannot be used.
	Privacy string `json:"privacy"`

	// Home is the person's home folder, for writing a folder in it as ~.
	Home string `json:"home"`

	// KeysHeld is the services with a key here that privacy keeps this
	// program's own model calls from, by name: the screen says why "your
	// key" is not among the models.
	KeysHeld []string `json:"keys_held"`
}

/*
 * ErrPrivacyKeepsItHere is a model elsewhere refused by privacy on a road
 * that is not the router's: a coding agent signed in to its own service, or
 * the person's own Claude. Open privacy, in the window, is what allows it.
 */
var ErrPrivacyKeepsItHere = errors.New("privacy keeps this on this computer: it would go to a service elsewhere. " +
	"Set Privacy to Open in Settings, in the assistant's own window, to allow it")

// The screen's errors a page says in its own words.
var (
	ErrCodeBusy    = errors.New("the agent is already working on a task")
	ErrCodeWaiting = errors.New("accept or cancel the changes that are waiting first")
	ErrCodeNoRun   = errors.New("there is no task on the screen")
	ErrCodeModel   = errors.New("that model cannot be used for the agent here")
	ErrCodeUntried = errors.New("the tests have not passed since the last change")
	ErrCodeShown   = errors.New("the changes are not the ones shown any more; look at them again")
	ErrCodePrivacy = errors.New("privacy keeps the folder on this computer, and another agent sends what it reads to its own service")
)

func (b *Brain) codeDir(parts ...string) string {
	return filepath.Join(append([]string{b.Root, "code"}, parts...)...)
}

// CodeModels is every model the agent can work with: models on this
// computer that can use tools, and the services of the person's keys that
// privacy lets this program reach.
func (b *Brain) CodeModels(ctx context.Context) []CodeModel {
	list, _ := b.Orchestrator().Resources(ctx)

	var out []CodeModel

	for _, r := range list {
		if r.Kind != orchestrator.Model || r.Can["tools"] == 0 || !r.State.Usable() {
			continue
		}

		switch {
		case strings.HasPrefix(r.ID, "ollama:"):
			out = append(out, CodeModel{ID: r.ID, Name: r.Model, Label: r.Model, Local: true})
		case strings.HasPrefix(r.ID, "api:"):
			// The owner's policy may keep work on this machine, or away
			// from this service.
			if b.Orchestrator().Policy().Refuses(r.ID) {
				continue
			}

			id := strings.TrimPrefix(r.ID, "api:")

			s, ok := llm.ServiceByID(id)
			if !ok {
				continue
			}

			model := r.Model
			if model == "" {
				model = s.Model
			}

			out = append(out, CodeModel{ID: r.ID, Name: model, Label: model, Service: s.Name})
		}
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].Local && !out[j].Local })

	return out
}

// CodeScreenNow is the screen as things stand.
func (b *Brain) CodeScreenNow(ctx context.Context) CodeScreen {
	b.codeTidy()

	s := CodeScreen{Models: b.CodeModels(ctx), Kernel: sandbox.Enabled(), Closed: sandbox.CanClose(), Agents: b.CodingAgents(),
		Accepted: b.codeAccepted()}

	s.KeysHeld = []string{}

	if b.Router != nil {
		s.Privacy = string(b.Router.Mode())

		cfg := b.Settings()

		for _, svc := range llm.Services() {
			if strings.TrimSpace(cfg.ProviderKeys[svc.ID]) != "" && !b.Router.Mode().AllowsProvider(svc.ID) {
				s.KeysHeld = append(s.KeysHeld, svc.Name)
			}
		}
	}

	if home, err := account.Home(); err == nil {
		if real, err := filepath.EvalSymlinks(home); err == nil {
			home = real
		}

		s.Home = home
	}

	b.code.mu.Lock()
	s.Recent = append([]string{}, b.code.recent...)
	s.Chosen = b.code.chosen
	s.Starting = b.code.starting
	s.Problem, s.ProblemKey = b.code.problem, b.code.problemKey
	run := b.code.run
	b.code.mu.Unlock()

	if run != nil {
		v := run.View()
		s.Run = &v
	}

	found := false

	for _, m := range s.Models {
		found = found || m.ID == s.Chosen
	}

	if !found {
		s.Chosen = ""

		// The model kept for work, when it is among them; else the first.
		work := b.modelRoles().Work

		for _, m := range s.Models {
			if m.Local && m.Name == work {
				s.Chosen = m.ID
			}
		}

		if s.Chosen == "" && len(s.Models) > 0 {
			s.Chosen = s.Models[0].ID
		}
	}

	if s.Recent == nil {
		s.Recent = []string{}
	}

	return s
}

// CodeTask is a task as the screen gives it.
type CodeTask struct {
	Folder string `json:"folder"`
	Task   string `json:"task"`
	Model  string `json:"model"`
	Access string `json:"access"`
	Lang   string `json:"lang"`

	// Agent, when set, hands the task to another coding agent by its id.
	Agent string `json:"agent,omitempty"`
}

func reachOf(access string) (string, error) {
	switch access {
	case codeagent.ReadOnly:
		return tools.ReachRead, nil
	case codeagent.InFolder:
		return tools.ReachFolder, nil
	case codeagent.Full:
		return tools.ReachFull, nil
	}

	return "", fmt.Errorf("access is read, folder or full, not %q", access)
}

/*
 * StartCode gives the agent a task. The folder is checked as for any coding
 * agent (a real folder, never the disk, the home folder or a system folder
 * for one that may write, never this assistant's own data); the copy is
 * made before this returns and the work goes on in the background.
 */
func (b *Brain) StartCode(ctx context.Context, t CodeTask) error {
	reach, err := reachOf(t.Access)
	if err != nil {
		return err
	}

	folder, err := b.agentFolder(t.Folder, reach)
	if err != nil {
		return err
	}

	b.code.mu.Lock()

	if b.code.starting {
		b.code.mu.Unlock()

		return ErrCodeBusy
	}

	if b.code.run != nil {
		switch b.code.run.State() {
		case codeagent.Working, codeagent.Asking:
			b.code.mu.Unlock()

			return ErrCodeBusy
		case codeagent.Ready:
			b.code.mu.Unlock()

			return ErrCodeWaiting
		}
	}

	b.code.starting, b.code.cancelled = true, false
	b.code.mu.Unlock()

	cfg, chosen, err := b.codeConfig(ctx, t, folder)
	if err != nil {
		b.code.mu.Lock()
		b.code.starting = false
		b.code.mu.Unlock()

		return err
	}

	b.code.mu.Lock()

	// Asked again: a fix may have started the last task meanwhile.
	if b.code.run != nil {
		switch b.code.run.State() {
		case codeagent.Working, codeagent.Asking, codeagent.Ready:
			b.code.starting = false
			b.code.mu.Unlock()

			return ErrCodeBusy
		}

		go b.code.run.Close()
		b.code.run = nil
	}

	b.code.problem, b.code.problemKey = "", ""

	if chosen != "" {
		b.code.chosen = chosen
	}

	b.code.recent = append([]string{folder}, withoutFolder(b.code.recent, folder)...)

	if len(b.code.recent) > 5 {
		b.code.recent = b.code.recent[:5]
	}

	b.code.mu.Unlock()

	// The copy may take a while: it is made behind the screen, which says
	// so meanwhile, and a copy that cannot be made is said there.
	go func() {
		run, err := codeagent.Start(cfg)

		b.code.mu.Lock()
		defer b.code.mu.Unlock()

		b.code.starting = false

		if err != nil {
			b.code.problem = err.Error()

			if errors.Is(err, codeagent.ErrTooBig) {
				b.code.problemKey = "toobig"
			}

			return
		}

		// Turned down while its copy was being made.
		if b.code.cancelled {
			b.code.cancelled = false

			go run.Close()

			return
		}

		b.code.run = run
		b.code.elsewhere = cfg.Agent != nil || !cfg.Model.Local

		run.Go(context.Background())
	}()

	return nil
}

// codeConfig is the session as it will be made: the model or the other
// agent, the folder, the rules.
func (b *Brain) codeConfig(ctx context.Context, t CodeTask, folder string) (codeagent.Config, string, error) {
	chosen := ""

	id := strconv.FormatInt(time.Now().UnixNano(), 36)

	cfg := codeagent.Config{ID: id, Folder: folder, Work: b.codeDir("work", id), Task: t.Task, Access: t.Access,
		Link: sandbox.Enabled(), Closed: sandbox.CanClose(), Readable: codeagent.ToolPlaces([]string{b.Root}),
		Lang: t.Lang, Rules: rules.Block(b.LiveRules(), RulesInPrompt)}

	if strings.TrimSpace(t.Task) == "" {
		return cfg, "", errors.New("say what the agent should do")
	}

	if t.Agent != "" {
		if err := b.codeByAgent(&cfg, t.Agent); err != nil {
			return cfg, "", err
		}
	} else {
		model, chatter, err := b.codeModel(ctx, t.Model)
		if err != nil {
			return cfg, "", err
		}

		cfg.Model = codeagent.Model{Chatter: chatter, Name: model.Name, Label: model.Label, Local: model.Local}
		chosen = model.ID
	}

	return cfg, chosen, nil
}

func withoutFolder(list []string, s string) []string {
	var out []string

	for _, v := range list {
		if v != s {
			out = append(out, v)
		}
	}

	return out
}

// codeModel is the model chosen, and how to talk to it: through the
// router, which refuses a service privacy keeps this program from.
func (b *Brain) codeModel(ctx context.Context, id string) (CodeModel, codeagent.Chatter, error) {
	for _, m := range b.CodeModels(ctx) {
		if m.ID != id {
			continue
		}

		if b.Router == nil {
			return m, nil, ErrNoModel
		}

		provider := llm.Local
		if !m.Local {
			provider = strings.TrimPrefix(m.ID, "api:")
		}

		if _, err := b.Router.Provider(provider); err != nil {
			return m, nil, fmt.Errorf("%w: %v", ErrCodeModel, err)
		}

		return m, b.codeChatter(provider), nil
	}

	return CodeModel{}, nil, ErrCodeModel
}

/*
 * codeByAgent makes cfg a task for another coding agent, working in the
 * copy. It never gets more than changing files: "full" for another agent
 * is everything its person could do anywhere, which this screen does not
 * give; the conversation's ask_coding_agent asks for that every time.
 */
func (b *Brain) codeByAgent(cfg *codeagent.Config, id string) error {
	var agent tools.CodingAgent

	for _, a := range b.CodingAgents() {
		if a.ID == id {
			agent = a
		}
	}

	// What it reads goes to its own service: as for a key of the person's,
	// only when privacy lets the folder leave this computer. Asked before
	// whether it is ready, because privacy is why it is not (the list
	// shows it held back) and the page has that sentence of its own.
	if agent.ID != "" && (!b.mayReachAModelElsewhere() || b.Orchestrator().Policy().Refuses(id)) {
		return ErrCodePrivacy
	}

	if agent.ID == "" || !agent.Ready {
		return fmt.Errorf("%s cannot be asked now", orElse(agent.Title, id))
	}

	list, _ := b.Orchestrator().Resources(context.Background())

	var resource orchestrator.Resource

	for _, r := range list {
		if r.ID == id {
			resource = r
		}
	}

	executor, ok := b.Orchestrator().ExecutorFor(resource)
	if !ok {
		return fmt.Errorf("%s cannot be asked from here", agent.Title)
	}

	if cfg.Access == codeagent.Full {
		cfg.Access = codeagent.InFolder
	}

	// Its dependency folders are copied, never linked: it is not held by
	// the kernel, and a link would be a way into the person's folder.
	cfg.Link = false

	live := b.LiveRules()
	reach, _ := reachOf(cfg.Access)

	cfg.AgentLabel = agent.Title
	cfg.Agent = func(ctx context.Context, dir, task string) (string, error) {
		if !agentRun.TryLock() {
			return "", errors.New("a coding agent is already working on a task; ask again when it has finished")
		}
		defer agentRun.Unlock()

		outcome := executor.Run(ctx, orchestrator.Job{Dir: dir, Prompt: agentBrief(task, dir, reach, live),
			Access: reach, Timeout: AgentTimeout})

		if outcome.Failure != "" {
			return outcome.Said, errors.New(agentFailure(agent.Title, id, outcome, 0))
		}

		return outcome.Said, nil
	}

	return nil
}

func (b *Brain) codeRun() (*codeagent.Session, error) {
	b.code.mu.Lock()
	defer b.code.mu.Unlock()

	if b.code.run == nil {
		return nil, ErrCodeNoRun
	}

	return b.code.run, nil
}

// AnswerCode is the person's answer to the command waiting.
func (b *Brain) AnswerCode(id int, yes bool) error {
	run, err := b.codeRun()
	if err != nil {
		return err
	}

	return run.Answer(id, yes)
}

// FixCode asks the agent to change its work, and lets it work again.
func (b *Brain) FixCode(words string) (codeagent.View, error) {
	b.code.mu.Lock()
	defer b.code.mu.Unlock()

	run := b.code.run
	if run == nil {
		return codeagent.View{}, ErrCodeNoRun
	}

	// The task was given to a model or an agent elsewhere while that was
	// allowed. It is not any more: nothing further is handed over, and
	// what was done still waits to be accepted or turned down.
	if b.code.elsewhere && !b.mayReachAModelElsewhere() {
		return codeagent.View{}, ErrCodePrivacy
	}

	if err := run.Fix(words); err != nil {
		return codeagent.View{}, err
	}

	run.Go(context.Background())

	return run.View(), nil
}

// CancelCode stops the work, or turns down the changes waiting: the copy
// goes and nothing reaches the folder.
func (b *Brain) CancelCode() error {
	b.code.mu.Lock()
	defer b.code.mu.Unlock()

	if b.code.run == nil {
		// A task whose copy is still being made is turned down too.
		if b.code.starting {
			b.code.cancelled = true

			return nil
		}

		return ErrCodeNoRun
	}

	run := b.code.run
	run.Stop()

	if run.State() == codeagent.Ready {
		_, _ = b.DB.AddDeed(store.Deed{Tool: "code_agent", Summary: "Code agent: changes turned down in " + run.View().Folder,
			SummaryBG: "Агент за код: промените са отказани в " + run.View().Folder, Specialist: "you, from the Code page",
			Outcome: "refused"})
	}

	run.Mark(codeagent.Rejected)
	b.code.run = nil

	// Waits for the work to end before the copy goes: not under the lock.
	go run.Close()

	return nil
}

/*
 * AcceptCode writes what the agent changed into the folder (codeagent.
 * Accept: only files unchanged there meanwhile, what they held kept for
 * Undo). Work whose tests have not passed since its last change is
 * accepted only when its person says so a second time (anyway).
 */
func (b *Brain) AcceptCode(seen string, anyway bool) (CodeAccepted, error) {
	b.code.mu.Lock()
	defer b.code.mu.Unlock()

	run := b.code.run
	if run == nil {
		return CodeAccepted{}, ErrCodeNoRun
	}

	v := run.View()

	if v.State != codeagent.Ready {
		return CodeAccepted{}, errors.New("there are no changes waiting to be accepted")
	}

	// What the person looked at is what is accepted.
	if seen != v.Seen {
		return CodeAccepted{}, ErrCodeShown
	}

	if !v.Fresh && !v.NoTests && !anyway {
		return CodeAccepted{}, ErrCodeUntried
	}

	label := v.Model.Label
	if v.Agent != "" {
		label = v.Agent
	}

	k, err := codeagent.Accept(run.Base, v.Changes, b.codeDir("accepted", v.ID),
		codeagent.Kept{ID: v.ID, Task: v.Task, Summary: v.Summary, Model: label})
	if errors.Is(err, codeagent.ErrNotShown) {
		return CodeAccepted{}, fmt.Errorf("%w: %v", ErrCodeShown, err)
	}

	if err != nil {
		return CodeAccepted{}, err
	}

	files := keptPaths(k)

	_, _ = b.DB.AddDeed(store.Deed{Tool: "code_agent",
		Summary:   fmt.Sprintf("Code agent: changes accepted in %s (%s)", v.Folder, strings.Join(files, ", ")),
		SummaryBG: fmt.Sprintf("Агент за код: приети промени в %s (%s)", v.Folder, strings.Join(files, ", ")),
		Changes:   true, Specialist: "you, from the Code page", Model: label, Outcome: "done",
		Result: fmt.Sprintf("%d files written; kept for Undo", len(files))})

	run.Mark(codeagent.Accepted)
	run.Close()
	b.code.run = nil

	return acceptedOf(k), nil
}

func keptPaths(k codeagent.Kept) []string {
	out := make([]string, len(k.Files))
	for i, f := range k.Files {
		out[i] = f.Path
	}

	return out
}

func acceptedOf(k codeagent.Kept) CodeAccepted {
	return CodeAccepted{ID: k.ID, Task: k.Task, Summary: k.Summary, Folder: k.Folder, At: k.At, Files: keptPaths(k), Model: k.Model}
}

// UndoCode takes one accepted change back.
func (b *Brain) UndoCode(id string) (CodeAccepted, error) {
	if id == "" || strings.ContainsAny(id, `/\.`) {
		return CodeAccepted{}, errors.New("no such change")
	}

	k, err := codeagent.Undo(b.codeDir("accepted", id))
	if err != nil {
		return CodeAccepted{}, err
	}

	files := keptPaths(k)

	_, _ = b.DB.AddDeed(store.Deed{Tool: "code_agent",
		Summary:   fmt.Sprintf("Code agent: change taken back in %s (%s)", k.Folder, strings.Join(files, ", ")),
		SummaryBG: fmt.Sprintf("Агент за код: промяната е върната в %s (%s)", k.Folder, strings.Join(files, ", ")),
		Changes:   true, Specialist: "you, from the Code page", Outcome: "done"})

	return acceptedOf(k), nil
}

// codeAccepted is the changes that can still be taken back.
func (b *Brain) codeAccepted() []CodeAccepted {
	out := []CodeAccepted{}

	for _, k := range codeagent.KeptIn(b.codeDir("accepted")) {
		if k.Undone == nil {
			out = append(out, acceptedOf(k))
		}
	}

	return out
}

/*
 * codeTidy, once a run of the program: working copies left by a run that
 * ended (the program was closed with a task on the screen) are removed,
 * and kept changes beyond the newest thirty or older than thirty days.
 */
func (b *Brain) codeTidy() {
	b.code.mu.Lock()
	defer b.code.mu.Unlock()

	if b.code.cleaned || b.code.starting {
		return
	}

	b.code.cleaned = true

	entries, _ := os.ReadDir(b.codeDir("work"))
	for _, e := range entries {
		if b.code.run == nil || e.Name() != b.code.run.View().ID {
			os.RemoveAll(b.codeDir("work", e.Name()))
		}
	}

	codeagent.Tidy(b.codeDir("accepted"), time.Now())
}

/*
 * codeChatter is the way to a provider for a session on the Code page.
 *
 * The provider is asked for from the router at every turn, never held: a
 * session lives as long as its task waits, and one that kept the provider
 * it was started with went on sending the folder to a service after its
 * person had closed privacy.
 */
func (b *Brain) codeChatter(provider string) codeagent.Chatter {
	return routedChatter{b: b, provider: provider}
}

type routedChatter struct {
	b        *Brain
	provider string
}

func (c routedChatter) Chat(ctx context.Context, req llm.Request) (llm.Response, error) {
	if c.b.Router == nil {
		return llm.Response{}, ErrNoModel
	}

	p, err := c.b.Router.Provider(c.provider)
	if err != nil {
		return llm.Response{}, err
	}

	return p.Chat(ctx, req)
}
