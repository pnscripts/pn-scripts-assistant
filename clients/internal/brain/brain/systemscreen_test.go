package brain

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/mcp"
	"pn-scripts-assistant/internal/brain/mcpimport"
	"pn-scripts-assistant/internal/brain/store"
)

func connectionsByTitle(s SystemScreen) map[string]SystemConnection {
	out := map[string]SystemConnection{}
	for _, c := range s.Connections {
		out[c.Title] = c
	}

	return out
}

/*
 * The connections as the System screen says them: found in another
 * program and not brought in (with what to bring in by), one that cannot
 * be brought in as written, one brought in that waits for its yes (with
 * what the yes is for, never a secret's value), approved and stopped,
 * changed in the other program and asked about again, and how often each
 * was used. The catalogue's offers nobody added are not connections.
 */
func TestTheSystemScreenSaysEachConnectionInOneState(t *testing.T) {
	b := quietBrain(t)
	home := t.TempDir()

	env := mcpimport.Env{GOOS: "linux", Home: home}
	b.mcpImports.env = &env

	writeSettings(t, filepath.Join(home, ".config", "Claude", "claude_desktop_config.json"),
		`{"mcpServers": {"filesystem": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem@2026.1.14", "`+
			home+`/Projects"], "env": {"FS_TOKEN": "k1"}}, "wrapped": {"command": "bash", "args": ["-c", "npx thing"]}}}`)

	s := connectionsByTitle(b.SystemNow(context.Background()))

	if len(s) != 2 {
		t.Fatalf("connections %+v", s)
	}

	fs := s["filesystem"]
	if fs.State != ConnFound || fs.Client != "Claude Desktop" || fs.Key == "" || fs.Print == "" || !fs.Remote {
		t.Errorf("found as %+v", fs)
	}

	if w := s["wrapped"]; w.State != ConnUnusable || w.Problem != mcpimport.ProblemShell || w.Key != "" {
		t.Errorf("a shell entry as %+v", w)
	}

	if _, err := b.ImportMCPShown(fs.Key, fs.Print); err != nil {
		t.Fatal(err)
	}

	fs = connectionsByTitle(b.SystemNow(context.Background()))["filesystem"]
	if fs.State != ConnWaits || fs.ID != "filesystem" || fs.Shown == "" || fs.Changed || len(fs.Command) == 0 ||
		strings.Join(append(fs.Settings, fs.Secrets...), ",") != "FS_TOKEN" {
		t.Errorf("imported as %+v", fs)
	}

	if _, err := b.Integrations.ApproveShown("filesystem", nil, fs.Shown); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 3; i++ {
		b.DB.NoteIntegration(store.IntegrationEvent{Server: "filesystem", Event: "call", Tool: "read_file"})
	}

	fs = connectionsByTitle(b.SystemNow(context.Background()))["filesystem"]
	if fs.State != ConnStopped || fs.Calls != 3 || fs.Shown != "" || len(fs.Command) != 0 {
		t.Errorf("approved as %+v", fs)
	}

	next := importedServer(t, b, "filesystem")
	from := *next.From
	from.Print = "changed"
	next.From = &from
	next.Command = append(next.Command, "--more")

	if err := b.Integrations.EntryChanged(next, nil); err != nil {
		t.Fatal(err)
	}

	if fs = connectionsByTitle(b.SystemNow(context.Background()))["filesystem"]; fs.State != ConnWaits || !fs.Changed {
		t.Errorf("changed as %+v", fs)
	}

	// Gone from the other program: said, not offered.
	gone := importedServer(t, b, "filesystem")
	g := *gone.From
	g.GoneSince = "2026-12-07T10:00:00Z"
	gone.From = &g

	if err := b.Integrations.Book.Put(gone); err != nil {
		t.Fatal(err)
	}

	if fs = connectionsByTitle(b.SystemNow(context.Background()))["filesystem"]; fs.State != ConnGone {
		t.Errorf("gone as %+v", fs)
	}
}

// The one word for each state of an integration added.
func TestConnectionStateWords(t *testing.T) {
	base := mcp.View{Server: mcp.Server{ID: "x", Approved: true}, Listed: true}

	cases := []struct {
		name string
		edit func(*mcp.View)
		want string
	}{
		{"not approved", func(v *mcp.View) { v.Approved = false }, ConnWaits},
		{"running", func(v *mcp.View) { v.Running = true }, ConnWorks},
		{"asks for a sign-in", func(v *mcp.View) { v.NeedsSignIn = true }, ConnSignIn},
		{"signing in", func(v *mcp.View) { v.SigningIn, v.NeedsSignIn = true, true }, ConnSigning},
		{"a part missing", func(v *mcp.View) { v.Missing = "node" }, ConnMissing},
		{"stopped", func(v *mcp.View) {}, ConnStopped},
		{"gone", func(v *mcp.View) { v.From = &mcp.Origin{Client: "cursor", GoneSince: "x"}; v.Running = true }, ConnGone},
	}

	for _, c := range cases {
		v := base
		c.edit(&v)

		if got := connectionState(v); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

/*
 * Which model does what, in the words the program can stand behind: the
 * quick model for ordinary turns and the careful one when it is chosen,
 * a company's model said with its name and stopped by privacy when privacy
 * keeps it here, documents always on this computer, pictures off until
 * switched on and then not running when nothing answers.
 */
func TestTheModelForEachTaskInPlainWords(t *testing.T) {
	b := quietBrain(t)
	b.rolesOnce.Do(func() {})
	b.roles = llm.Sizes{Talk: "small", Quick: "quick", Best: "big"}

	_, _ = b.ChangeConfig(func(cfg *config.Config) { cfg.PicturesURL = "http://127.0.0.1:9" })

	byTask := func() map[string]TaskModel {
		out := map[string]TaskModel{}
		for _, m := range b.SystemNow(context.Background()).Models {
			out[m.Task] = m
		}

		return out
	}

	m := byTask()
	if talk := m["talk"]; talk.Where != ModelHere || talk.Speed != "quick" || talk.Model != "quick" || !talk.Auto || talk.Careful != "big" {
		t.Errorf("talk %+v", talk)
	}

	if d := m["documents"]; d.Where != ModelHere || d.Model == "" {
		t.Errorf("documents %+v", d)
	}

	if c := m["code"]; c.Where != ModelMissing {
		t.Errorf("code with no model %+v", c)
	}

	if p := m["pictures"]; p.Where != ModelOff {
		t.Errorf("pictures while off %+v", p)
	}

	_, _ = b.ChangeConfig(func(cfg *config.Config) { cfg.ModelChosen, cfg.OllamaModel, cfg.AutoModel = true, "big", false })

	if talk := byTask()["talk"]; talk.Speed != "careful" || talk.Auto {
		t.Errorf("the careful model chosen %+v", talk)
	}

	_, _ = b.ChangeConfig(func(cfg *config.Config) { cfg.DefaultProvider = "anthropic" })

	if _, err := b.UsePrivacy("open"); err != nil {
		t.Fatal(err)
	}

	if talk := byTask()["talk"]; talk.Where != ModelKey || talk.Service != "Anthropic" {
		t.Errorf("a company's model with open privacy %+v", talk)
	}

	// Pictures on with privacy open and nothing to make them: not ready.
	if err := b.SetExtra("pictures", true); err != nil {
		t.Fatal(err)
	}

	if p := byTask()["pictures"]; p.Where != ModelMissing {
		t.Errorf("pictures on, open, nothing anywhere %+v", p)
	}

	if _, err := b.UsePrivacy("private"); err != nil {
		t.Fatal(err)
	}

	if talk := byTask()["talk"]; talk.Where != ModelBlocked || talk.Service != "Anthropic" {
		t.Errorf("a company's model kept away by privacy %+v", talk)
	}

	if p := byTask()["pictures"]; p.Where != ModelStopped {
		t.Errorf("pictures on, nothing running %+v", p)
	}
}

func TestSpeedIsSaidOnlyForARole(t *testing.T) {
	r := llm.Sizes{Work: "quick", Talk: "small", Quick: "quick", Best: "big"}

	for model, want := range map[string]string{"quick": "quick", "small": "quick", "big": "careful", "other": "", "": ""} {
		if got := speedOf(model, r); got != want {
			t.Errorf("%q: %q, want %q", model, got, want)
		}
	}

	// One model only: quick, never "careful" of the same one.
	one := llm.Sizes{Work: "m", Quick: "m", Best: "m"}
	if got := speedOf("m", one); got != "quick" {
		t.Errorf("the only model is %q", got)
	}
}

// Every group with the profiles that switch it on, and the profiles shown.
func TestTheSystemScreenNamesTheGroupsAndProfiles(t *testing.T) {
	b := quietBrain(t)

	if err := b.SetProfiles([]string{"office"}); err != nil {
		t.Skip("no profile called office: ", err)
	}

	s := b.SystemNow(context.Background())

	if len(s.Groups) != 9 {
		t.Errorf("%d groups", len(s.Groups))
	}

	for _, g := range s.Groups {
		if g.ID == "books" && len(g.Givers) == 0 {
			t.Error("Invoices and VAT has no profile that switches it on")
		}
	}

	chosen := 0
	for _, p := range s.Profiles.Shown {
		if p.Chosen {
			chosen++
		}

		if p.EN == "" || p.BG == "" {
			t.Errorf("a profile without both names: %+v", p)
		}
	}

	if chosen != 1 || s.Profiles.All || s.Profiles.Count != 30 {
		t.Errorf("profiles %+v", s.Profiles)
	}
}

/*
 * Review of step 8: what Approve shows is what the fingerprint covers. A
 * setting's value can change what the command runs (NODE_OPTIONS,
 * PYTHONPATH, LD_PRELOAD), so it is shown with its value; a secret only by
 * its name. And who it was granted to before is carried to the new yes.
 */
func TestApproveShowsSettingsWithTheirValuesAndKeepsGrants(t *testing.T) {
	b := quietBrain(t)

	s := mcp.Server{ID: "tool", Title: "tool", Transport: "stdio", Command: []string{"node", "server.js"},
		Env: map[string]string{"NODE_OPTIONS": "--require /tmp/x.js", "LANG": "C"}, Secrets: []string{"API_KEY"},
		Agents: []string{"assistant", "researcher"}}

	if err := b.Integrations.AddOwn(s); err != nil {
		t.Fatal(err)
	}

	_, _ = b.Integrations.Book.Change("tool", func(v *mcp.Server) { v.Agents = []string{"assistant", "researcher"} })

	c := connectionsByTitle(b.SystemNow(context.Background()))["tool"]

	if strings.Join(c.Settings, ";") != "LANG=C;NODE_OPTIONS=--require /tmp/x.js" || strings.Join(c.Secrets, ",") != "API_KEY" {
		t.Errorf("settings %q, secrets %q", c.Settings, c.Secrets)
	}

	if strings.Join(c.Agents, ",") != "assistant,researcher" {
		t.Errorf("grants %q", c.Agents)
	}
}

// Only an entry that had a yes is said to ask again; a fresh import that
// changed before anybody approved it simply waits.
func TestOnlyAnApprovedEntryAsksAgain(t *testing.T) {
	b := quietBrain(t)
	home := t.TempDir()

	env := mcpimport.Env{GOOS: "linux", Home: home}
	b.mcpImports.env = &env

	writeSettings(t, filepath.Join(home, ".config", "Claude", "claude_desktop_config.json"),
		`{"mcpServers": {"notes": {"command": "npx", "args": ["-y", "notes-mcp@1.0.0"]}}}`)

	fs := connectionsByTitle(b.SystemNow(context.Background()))["notes"]
	if _, err := b.ImportMCPShown(fs.Key, fs.Print); err != nil {
		t.Fatal(err)
	}

	next := importedServer(t, b, "notes")
	from := *next.From
	from.Print = "changed"
	next.From = &from
	next.Command = append(next.Command, "--more")

	if err := b.Integrations.EntryChanged(next, nil); err != nil {
		t.Fatal(err)
	}

	if c := connectionsByTitle(b.SystemNow(context.Background()))["notes"]; c.State != ConnWaits || c.Changed {
		t.Errorf("never approved, said to ask again: %+v", c)
	}
}

// A model the owner chose on the Models page is not "quick" because it
// does the work: quick is only what the program found quick.
func TestAChosenWorkModelIsNotCalledQuick(t *testing.T) {
	r := llm.Sizes{Work: "chosen-big", Talk: "small", Quick: "quick", Best: "best"}

	if got := speedOf("chosen-big", r); got != "" {
		t.Errorf("the chosen model is %q", got)
	}
}
