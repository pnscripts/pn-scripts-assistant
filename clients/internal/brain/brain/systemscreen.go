package brain

import (
	"context"
	"sort"
	"strings"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/mcp"
	"pn-scripts-assistant/internal/brain/pictures"
	"pn-scripts-assistant/internal/brain/profiles"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The System screen (interface 2.0, step 8; server/systemscreen.go,
 * assets/js/system.js): what is switched on, in plain words, for somebody
 * who is not a programmer.
 *
 *   - the groups of tools that are off until switched on, each with the
 *     profiles that switch it on and why it is on or off now;
 *   - the connections with other programs (integrations), each with one
 *     state a person can act on: it works, it waits for you, it needs a
 *     sign-in, it is stopped, it was found in another program and not
 *     brought in, or it is gone from there;
 *   - which model does which kind of work, as "quick" or "careful" and
 *     "on this computer" or "with your key", the names behind Details.
 *
 * Only what the program really does: every word is computed from the same
 * state the program acts on, nothing is drawn from the mock-up's examples.
 * Read by the window and by a paired device; changing anything stays on the
 * routes that already guard it (extras, profiles, integrations, sign-in:
 * the window only, ADR 0009).
 */

// SystemScreen is the screen as things stand.
type SystemScreen struct {
	Groups      []SystemGroup      `json:"groups"`
	Profiles    SystemProfiles     `json:"profiles"`
	Connections []SystemConnection `json:"connections"`
	Models      []TaskModel        `json:"models"`
}

// SystemGroup is one group of tools that is off until switched on.
type SystemGroup struct {
	ExtraState

	// Givers are every profile that switches it on, chosen or not, by
	// name; From (in ExtraState) are the chosen ones, by key.
	Givers []ProfileName `json:"givers,omitempty"`
}

// ProfileName is a profile's key and its two names.
type ProfileName struct {
	Key    string `json:"key"`
	EN     string `json:"en"`
	BG     string `json:"bg"`
	Chosen bool   `json:"chosen,omitempty"`
}

// SystemProfiles is the profiles as the System screen lists them.
type SystemProfiles struct {
	// Shown are the popular ones, then any other chosen one.
	Shown []ProfileName `json:"shown"`
	// All: every profile is chosen ("Everything").
	All   bool `json:"all"`
	Count int  `json:"count"`
}

// The states a connection is said to be in, one word each.
const (
	ConnWorks    = "works"    // running
	ConnWaits    = "waits"    // added or imported, waits for its person's yes
	ConnSignIn   = "signin"   // approved, a server elsewhere asked for a sign-in
	ConnSigning  = "signing"  // a sign-in is under way
	ConnStopped  = "stopped"  // approved, not running
	ConnMissing  = "missing"  // approved, a part it needs is not installed
	ConnGone     = "gone"     // its entry is gone from the other program
	ConnFound    = "found"    // found in another program, not brought in
	ConnUnusable = "unusable" // found, but cannot be brought in as written
)

// SystemConnection is one connection with another program.
type SystemConnection struct {
	ID    string `json:"id,omitempty"`
	Title string `json:"title"`
	State string `json:"state"`

	// Client is the program it came from or was found in, by its own
	// name (the same in every language); Changed: changed there since it
	// was approved, so it is asked about again.
	Client  string `json:"client,omitempty"`
	Changed bool   `json:"changed,omitempty"`

	// Remote: what it is sent leaves this computer.
	Remote bool `json:"remote"`

	// Calls is how often the assistant used it (its record of calls).
	Calls int `json:"calls"`

	// What a yes is given for, shown before it is given: how it is
	// reached and run, and the names of its settings. Shown is the card's
	// fingerprint (approve), Key and Print the found entry's (import).
	Transport string   `json:"transport,omitempty"`
	URL       string   `json:"url,omitempty"`
	Command   []string `json:"command,omitempty"`
	Network   bool     `json:"network,omitempty"`
	Settings  []string `json:"settings,omitempty"`
	Secrets   []string `json:"secrets,omitempty"`

	// Agents are who it is granted to: a new yes keeps them (EntryChanged
	// keeps them for it).
	Agents []string `json:"agents,omitempty"`
	Shown  string   `json:"shown,omitempty"`
	Key    string   `json:"key,omitempty"`
	Print  string   `json:"print,omitempty"`

	// Missing is the part it needs, Problem why a found entry cannot be
	// brought in (mcpimport's word).
	Missing string `json:"missing,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// Where a kind of work is done, and how it is said.
const (
	ModelHere    = "here"    // a model on this computer
	ModelKey     = "key"     // a company's model, with the person's key
	ModelOff     = "off"     // the work is switched off
	ModelMissing = "missing" // nothing here can do it yet
	ModelStopped = "stopped" // the program on this computer is not running
	ModelBlocked = "blocked" // privacy keeps it from the chosen service
)

// TaskModel is which model does one kind of work.
type TaskModel struct {
	// Task: talk, documents, code, pictures.
	Task  string `json:"task"`
	Where string `json:"where"`

	// Speed: quick or careful, when it can be said honestly.
	Speed string `json:"speed,omitempty"`

	// Auto: ordinary turns take the quick model and the few that need
	// care the careful one (Careful names it).
	Auto    bool   `json:"auto,omitempty"`
	Careful string `json:"careful,omitempty"`

	// The technical names, behind Details.
	Model   string `json:"model,omitempty"`
	Service string `json:"service,omitempty"`
}

// SystemNow is the System screen.
func (b *Brain) SystemNow(ctx context.Context) SystemScreen {
	cfg := b.Settings()

	s := SystemScreen{Profiles: systemProfiles(cfg.Profiles), Connections: b.systemConnections()}

	for _, g := range b.ExtrasNow() {
		s.Groups = append(s.Groups, SystemGroup{ExtraState: g, Givers: giversOf(g.ID)})
	}

	s.Models = b.modelsPerTask(ctx, tools.Listed(b.extrasNow(extrasOn(cfg)), "pictures"))

	return s
}

func giversOf(group string) []ProfileName {
	var out []ProfileName

	for _, p := range profiles.Every() {
		if tools.Listed(p.Extras, group) {
			out = append(out, ProfileName{Key: p.Key, EN: p.EN, BG: p.BG})
		}
	}

	return out
}

func systemProfiles(chosen []string) SystemProfiles {
	all := len(chosen) == 1 && chosen[0] == profiles.All
	cat := profiles.Read()

	out := SystemProfiles{All: all, Count: len(profiles.Every()), Shown: []ProfileName{}}
	keys := append([]string{}, cat.Popular...)

	for _, k := range chosen {
		if k != profiles.All && !tools.Listed(keys, k) {
			keys = append(keys, k)
		}
	}

	for _, k := range keys {
		if p, ok := profiles.Get(k); ok {
			out.Shown = append(out.Shown, ProfileName{Key: p.Key, EN: p.EN, BG: p.BG, Chosen: !all && tools.Listed(chosen, k)})
		}
	}

	return out
}

/*
 * systemConnections is every integration added (the catalogue's offers
 * that nobody added are not connections), then every server found in
 * another program's settings that was not brought in.
 */
func (b *Brain) systemConnections() []SystemConnection {
	out := []SystemConnection{}

	if b.Integrations == nil {
		return out
	}

	calls := map[string]int{}
	if b.DB != nil {
		calls, _ = b.DB.IntegrationCalls()
	}

	for _, v := range b.Integrations.List() {
		if !v.Listed {
			continue
		}

		c := SystemConnection{ID: v.ID, Title: v.Title, State: connectionState(v), Remote: v.Leaves, Calls: calls[v.ID],
			Missing: v.Missing}

		if v.From != nil {
			c.Client = mcp.ClientTitle(v.From.Client)
			c.Changed = v.From.Changed
		}

		if c.State == ConnWaits {
			c.Transport, c.URL, c.Command, c.Network, c.Shown = v.Transport, v.URL, v.Command, v.Network, v.Shown
			c.Settings, c.Secrets, c.Agents = settingsOf(v.Server), secretNames(v.Server), v.Agents
		}

		out = append(out, c)
	}

	found, _, _ := b.MCPImports()

	for _, f := range found {
		if f.Imported != "" {
			continue
		}

		c := SystemConnection{Title: f.Name, State: ConnFound, Client: f.Client.Title(), Remote: f.Leaves, Key: f.Key,
			Print: f.Print}

		if f.Problem != "" {
			c.State, c.Problem, c.Key, c.Print = ConnUnusable, f.Problem, "", ""
		}

		out = append(out, c)
	}

	return out
}

// connectionState is the one word for an integration that was added.
func connectionState(v mcp.View) string {
	switch {
	case v.Gone():
		return ConnGone
	case !v.Approved:
		return ConnWaits
	case v.SigningIn:
		return ConnSigning
	case v.NeedsSignIn:
		return ConnSignIn
	case v.Running:
		return ConnWorks
	case v.Missing != "":
		return ConnMissing
	default:
		return ConnStopped
	}
}

/*
 * settingsOf is what a server is given beside its secrets, NAME=value as
 * the card's fingerprint covers it (Server.Shown): a value can change what
 * the command runs (NODE_OPTIONS, PYTHONPATH), so it is shown before a yes
 * (review of step 8). secretNames are the secrets, by name only.
 */
func settingsOf(s mcp.Server) []string {
	var out []string

	for k, v := range s.Env {
		out = append(out, k+"="+v)
	}

	sort.Strings(out)

	return out
}

func secretNames(s mcp.Server) []string {
	out := append([]string{}, s.Secrets...)

	if s.Header != "" {
		out = append(out, s.Header)
	}

	sort.Strings(out)

	return out
}

/*
 * modelsPerTask says which model does each kind of work. Quick and careful
 * are said only where the program itself chose between them (its roles):
 * the careful one is the best this computer can run, the quick one what
 * ordinary turns take. A model it has no word for is said only as where it
 * runs.
 */
func (b *Brain) modelsPerTask(ctx context.Context, picturesOn bool) []TaskModel {
	cfg := b.Settings()
	roles := b.modelRoles()

	talk := TaskModel{Task: "talk", Where: ModelHere}

	if p := strings.TrimSpace(cfg.DefaultProvider); p != "" && p != "ollama" {
		talk.Where, talk.Service = ModelKey, serviceName(p)

		if b.Router != nil && b.Router.Mode().GuardProvider(p) != nil {
			talk.Where = ModelBlocked
		}
	} else {
		talk.Model = roles.Work
		talk.Speed = speedOf(roles.Work, roles)

		if cfg.AutoModel && roles.Best != "" && roles.Best != roles.Work {
			talk.Auto, talk.Careful = true, roles.Best
		}

		if talk.Model == "" {
			talk.Where = ModelMissing
		}
	}

	// Documents and memory are searched by the embedding model, which
	// stays on this computer in every mode (llm.Router.Embedder).
	docs := TaskModel{Task: "documents", Where: ModelHere, Speed: "quick", Model: cfg.EmbedModel}
	if strings.TrimSpace(cfg.EmbedModel) == "" {
		docs = TaskModel{Task: "documents", Where: ModelMissing}
	}

	return []TaskModel{talk, docs, b.codeTaskModel(ctx, roles), b.pictureModel(picturesOn)}
}

// codeTaskModel is the model the Code screen would give the next task.
func (b *Brain) codeTaskModel(ctx context.Context, roles llm.Sizes) TaskModel {
	list := b.CodeModels(ctx)

	b.code.mu.Lock()
	chosen := b.code.chosen
	b.code.mu.Unlock()

	var pick *CodeModel

	for i := range list {
		if list[i].ID == chosen {
			pick = &list[i]
		}
	}

	// As the Code screen chooses when nothing was: the working model, else
	// the first.
	for i := range list {
		if pick == nil && list[i].Local && list[i].Name == roles.Work {
			pick = &list[i]
		}
	}

	if pick == nil && len(list) > 0 {
		pick = &list[0]
	}

	if pick == nil {
		return TaskModel{Task: "code", Where: ModelMissing}
	}

	if !pick.Local {
		return TaskModel{Task: "code", Where: ModelKey, Model: pick.Name, Service: pick.Service}
	}

	return TaskModel{Task: "code", Where: ModelHere, Model: pick.Name, Speed: speedOf(pick.Name, roles)}
}

// pictureModel is where a picture would be made now.
func (b *Brain) pictureModel(on bool) TaskModel {
	if !on {
		return TaskModel{Task: "pictures", Where: ModelOff}
	}

	painter, err := studioOf{b}.Painter()
	if err != nil {
		return TaskModel{Task: "pictures", Where: ModelMissing}
	}

	if paid, ok := painter.(pictures.Paid); ok {
		return TaskModel{Task: "pictures", Where: ModelKey, Service: serviceName(paid.ProviderName), Model: paid.Model}
	}

	// With privacy open Painter answers "this computer" only when its image
	// server answered; private mode answers it without asking, so the
	// screen asks (once either way).
	if !b.Mode().AllowsProvider("openai") && !pictures.Reachable(b.Settings().PicturesURL) {
		return TaskModel{Task: "pictures", Where: ModelStopped}
	}

	return TaskModel{Task: "pictures", Where: ModelHere}
}

// speedOf is "quick" or "careful" for a model the program gave a role.
func speedOf(model string, r llm.Sizes) string {
	switch {
	case model == "":
		return ""
	case r.Best != "" && model == r.Best && r.Best != r.Quick:
		return "careful"
	case model == r.Quick || model == r.Talk:
		return "quick"
	default:
		return ""
	}
}

// serviceName is a company's name for a provider's id ("Anthropic").
func serviceName(id string) string {
	if s, ok := llm.ServiceByID(id); ok {
		return s.Name
	}

	return id
}
