package server

import (
	"bytes"
	"encoding/json"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

type extrasAnswer struct {
	Groups []struct {
		ID    string   `json:"id"`
		On    bool     `json:"on"`
		Tools []string `json:"tools"`
	} `json:"groups"`
	Offered int `json:"offered"`
}

func windowPost(t *testing.T, url, body string, into any) int {
	t.Helper()

	// http.DefaultClient is the window in this package (TestMain).
	res, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	if into != nil {
		_ = json.NewDecoder(res.Body).Decode(into)
	}

	return res.StatusCode
}

func TestMoreToolsAreOffAndSwitchedOnInTheWindow(t *testing.T) {
	ts, _, b := newServer(t)

	var now extrasAnswer

	getJSON(t, ts.URL+"/api/extras", &now)

	// 58: the program's own tools, without the skills it ships with.
	if len(now.Groups) != len(tools.Extras()) || now.Offered != 58 {
		t.Fatalf("the page is told of %d groups and %d tools", len(now.Groups), now.Offered)
	}

	for _, g := range now.Groups {
		if g.On {
			t.Errorf("%s is on in a new brain", g.ID)
		}

		if len(g.Tools) == 0 {
			t.Errorf("%s names no tools", g.ID)
		}
	}

	// No group is marked as leaving since 2.0.0: every group has a profile
	// that switches it on, or was promised to stay. The page is not told a
	// word it would have to explain.
	var raw struct {
		Groups []map[string]json.RawMessage `json:"groups"`
	}

	getJSON(t, ts.URL+"/api/extras", &raw)

	for _, g := range raw.Groups {
		if _, said := g["leaving"]; said {
			t.Errorf("a group is still said to be leaving: %s", g["id"])
		}
	}

	before := now.Offered

	var after extrasAnswer

	if status := windowPost(t, ts.URL+"/api/extras", `{"id":"computer","on":true}`, &after); status != http.StatusOK {
		t.Fatalf("switching on in the window: %d", status)
	}

	if after.Offered != before+6 {
		t.Errorf("offered went from %d to %d, want six more", before, after.Offered)
	}

	if !b.Agent.Registry.IsOffered("click") || b.Agent.OffLimits("click") {
		t.Error("click is not offered after its group was switched on")
	}

	// Still asked about, every time: switching the group on is not a yes
	// to a click.
	if tool, _ := b.Agent.Registry.Get("click"); tool == nil || tool.Risk() != tools.Mutating {
		t.Error("click runs without asking")
	}

	cfg, err := config.Load(b.Root)
	if err != nil || strings.Join(cfg.Extras, ",") != "computer" {
		t.Errorf("the settings file holds %v (%v)", cfg.Extras, err)
	}

	if status := windowPost(t, ts.URL+"/api/extras", `{"id":"computer","on":false}`, &after); status != http.StatusOK || after.Offered != before {
		t.Errorf("switching off: %d, offered %d, want %d", status, after.Offered, before)
	}

	if status := windowPost(t, ts.URL+"/api/extras", `{"id":"everything","on":true}`, nil); status != http.StatusBadRequest {
		t.Errorf("a group nobody has: %d, want 400", status)
	}

	if status := windowPost(t, ts.URL+"/api/extras", `not json`, nil); status != http.StatusBadRequest {
		t.Errorf("a body that is not JSON: %d, want 400", status)
	}
}

/*
 * Another program on this computer cannot switch a group on.
 *
 * It can post to this address as easily as the page can. If it could switch
 * "computer" or "admin" on, it would do that first and then ask through the
 * door. The switch needs the window's key, and the refusal says why.
 */
func TestAProgramThatIsNotTheWindowCannotSwitchAGroupOn(t *testing.T) {
	ts, _, b := newServer(t)

	for _, body := range []string{`{"id":"computer","on":true}`, `{"id":"admin","on":true}`, `{"id":"browser","on":true}`} {
		status, said := barePost(t, ts.URL+"/api/extras", body)

		if status != http.StatusForbidden || !strings.Contains(said, `"not the window"`) {
			t.Errorf("%s: %d %s, want a refusal that says it is not the window", body, status, said)
		}
	}

	if len(b.Cfg.Extras) != 0 {
		t.Fatalf("a group was switched on without the window's key: %v", b.Cfg.Extras)
	}

	for _, name := range []string{"click", "type_text", "run_as_admin", "drive_browser"} {
		if b.Agent.Registry.IsOffered(name) || !b.Agent.OffLimits(name) {
			t.Errorf("%s is offered or may run", name)
		}
	}

	// And it is on the two lists that say so, by name: the key, and never
	// from a device elsewhere.
	if !listed(fromTheWindowOnly, "/api/extras") || !hereOnly("/api/extras") {
		t.Error("/api/extras is not held to the window and to this computer")
	}
}

func listed(list []string, path string) bool {
	for _, each := range list {
		if each == path {
			return true
		}
	}

	return false
}

// Nothing the model is offered can switch a group on: not a tool of its own,
// and not a setting of change_a_setting.
func TestNoToolSwitchesAGroupOn(t *testing.T) {
	_, _, b := newServer(t)

	for _, e := range tools.Extras() {
		_ = b.SetExtra(e.ID, true)
	}

	for _, tool := range b.Agent.Registry.Callable() {
		text := strings.ToLower(tool.Name() + " " + tool.Description() + " " + string(tool.Parameters()))

		for _, word := range []string{"more tools", "brain_extras", "group of tools", "/api/extras", "brain_profiles", "/api/profiles"} {
			if strings.Contains(text, word) {
				t.Errorf("%s speaks of %q: switching groups is not the model's to do", tool.Name(), word)
			}
		}
	}

	setting, _ := b.Agent.Registry.Get("change_a_setting")

	for _, id := range tools.ExtraIDs() {
		if strings.Contains(string(setting.Parameters()), `"`+id+`"`) {
			t.Errorf("change_a_setting can be asked for %q", id)
		}
	}
}

func TestTheCountIsShownWithWhereEachNameStands(t *testing.T) {
	ts, db, b := newServer(t)

	for _, call := range [][2]string{
		{"read_file", ""}, {"read_file", ""},
		{"list_todos", "todo"},
		{"list_todos", ""},
		{"lesson", ""},
		{"click", ""},
		{store.CountedSkill, ""},

		// Counted by 1.5.0 or 1.6.0, which still ran it by name.
		{"stop_leftover", ""},
	} {
		if err := db.CountToolUse(call[0], call[1]); err != nil {
			t.Fatal(err)
		}
	}

	var got struct {
		Used []struct {
			Name    string `json:"name"`
			Through string `json:"through"`
			Times   int    `json:"times"`
			Last    string `json:"last"`
			State   string `json:"state"`
		} `json:"used"`
		Total int      `json:"total"`
		Never []string `json:"never"`
	}

	getJSON(t, ts.URL+"/api/upkeep/use", &got)

	if got.Total != 8 || len(got.Used) != 7 {
		t.Fatalf("total %d in %d lines, want 8 in 7: %+v", got.Total, len(got.Used), got.Used)
	}

	states := map[string]string{}

	for _, u := range got.Used {
		states[u.Name+"<"+u.Through] = u.State

		if len(u.Last) != 10 {
			t.Errorf("%s was last used %q, want a day and no more", u.Name, u.Last)
		}
	}

	for key, want := range map[string]string{
		"read_file<":             "offered",
		"list_todos<todo":        "offered", // reached through the merged tool
		"list_todos<":            "old",     // called by its old name
		"lesson<":                "off",     // no group is "leaving" since 2.0.0
		"click<":                 "off",
		"stop_leftover<":         "removed",
		store.CountedSkill + "<": "other",
	} {
		if states[key] != want {
			t.Errorf("%s stands as %q, want %q", key, states[key], want)
		}
	}

	// What was never called is said too: 37 in groups, two of them called.
	if len(got.Never) != 35 {
		t.Errorf("%d names never called, want 35", len(got.Never))
	}

	for _, name := range got.Never {
		if name == "click" || name == "lesson" {
			t.Errorf("%s was called and is listed as never called", name)
		}
	}

	// Not by a program that is not the window: the count decides what a
	// later version removes, and is its owner's to empty.
	if status, said := barePost(t, ts.URL+"/api/upkeep/use/forget", ``); status != http.StatusForbidden || !strings.Contains(said, `"not the window"`) {
		t.Errorf("emptying without the window's key: %d %s", status, said)
	}

	getJSON(t, ts.URL+"/api/upkeep/use", &got)

	if got.Total != 8 {
		t.Fatalf("the count was emptied without the window's key: %d left", got.Total)
	}

	// Emptied by its owner, from the page.
	var forgot struct {
		Forgotten int `json:"forgotten"`
	}

	if status := windowPost(t, ts.URL+"/api/upkeep/use/forget", ``, &forgot); status != http.StatusOK || forgot.Forgotten != 7 {
		t.Fatalf("emptying: %d, %d lines", status, forgot.Forgotten)
	}

	getJSON(t, ts.URL+"/api/upkeep/use", &got)

	if got.Total != 0 || len(got.Used) != 0 || len(got.Never) != 37 {
		t.Errorf("after emptying: total %d, %d lines, %d never", got.Total, len(got.Used), len(got.Never))
	}

	_ = b
}

/*
 * The count is sent nowhere.
 *
 * Held by reading the program: the count is touched in four files and by
 * the two pages' own route, and none of those files can make a request to
 * anywhere. A new reader of the table has to be added to this list by
 * somebody who has looked at what it does with it.
 */
func TestTheCountsAreSentNowhere(t *testing.T) {
	mayTouch := map[string]bool{
		"internal/brain/store/tooluse.go": true, // keeps it
		"internal/brain/store/store.go":   true, // the table
		"internal/brain/agent/agent.go":   true, // counts a call
		"internal/brain/brain/extras.go":  true, // hands it to the page
		"internal/brain/server/extras.go": true, // the Upkeep page's route
		"internal/brain/server/server.go": true, // names the route
	}

	// What reads or writes the count, by name.
	// (The bare words tool_use are also what hosted models call a tool
	// call, so the table is named by how it is read and written.)
	words := []string{"CountToolUse", ".ToolUse()", "ForgetToolUse", "FROM tool_use", "INTO tool_use",
		"EXISTS tool_use", "ToolUsed", "handleToolUse"}

	// What a file would need in order to send anything anywhere.
	sends := []string{"http.Get(", "http.Post(", "http.NewRequest", "http.Client", ".Do(", "net.Dial", "smtp.", "exec.Command", "websocket"}

	root := filepath.Join("..", "..", "..")
	touched := map[string]bool{}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))

		for _, word := range words {
			if !bytes.Contains(raw, []byte(word)) {
				continue
			}

			touched[rel] = true

			if !mayTouch[rel] {
				t.Errorf("%s touches the count (%s) and is not one of the files known to keep it here", rel, word)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for rel := range mayTouch {
		if !touched[rel] {
			t.Errorf("%s no longer touches the count: take it off the list", rel)
		}
	}

	// The three that do something with it send nothing. (agent.go and
	// server.go do many other things; what they do with the count is one
	// call each, checked by name below.)
	for _, rel := range []string{"internal/brain/store/tooluse.go", "internal/brain/brain/extras.go", "internal/brain/server/extras.go"} {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}

		for _, send := range sends {
			if bytes.Contains(raw, []byte(send)) {
				t.Errorf("%s has %q in it: a file that holds the count must not be able to send", rel, send)
			}
		}

		file, err := parser.ParseFile(token.NewFileSet(), rel, raw, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}

		var imports []string

		for _, imp := range file.Imports {
			imports = append(imports, strings.Trim(imp.Path.Value, `"`))
		}

		sort.Strings(imports)

		for _, imp := range imports {
			switch imp {
			case "net", "net/smtp", "net/rpc", "os/exec", "net/url":
				t.Errorf("%s imports %s", rel, imp)
			}

			// net/http is the server's own, to answer the page: allowed in
			// the route file only.
			if imp == "net/http" && rel != "internal/brain/server/extras.go" {
				t.Errorf("%s imports net/http", rel)
			}
		}
	}

	for rel, once := range map[string]string{
		"internal/brain/agent/agent.go":   ".CountToolUse(",
		"internal/brain/server/server.go": "handleToolUse",
	} {
		raw, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))

		if n := bytes.Count(raw, []byte(once)); n != 2 && rel == "internal/brain/server/server.go" {
			t.Errorf("%s names %s %d times, want the two routes", rel, once, n)
		} else if n != 1 && rel == "internal/brain/agent/agent.go" {
			t.Errorf("%s calls %s %d times, want once", rel, once, n)
		}
	}

	// And nothing another program or a paired device is handed by the
	// assistant's own tools for them names it.
	for _, dir := range []string{"mcpserve", "otherprograms", "pair", "tunnel", "latest", "selfupdate", "copies"} {
		entries, _ := os.ReadDir(filepath.Join(root, "internal", "brain", dir))

		for _, e := range entries {
			if touched["internal/brain/"+dir+"/"+e.Name()] {
				t.Errorf("%s/%s touches the count", dir, e.Name())
			}
		}
	}
}

/*
 * Reaching the assistant from elsewhere is off until its owner opens it.
 *
 * Not a tool and not a group: a new installation answers on this computer
 * only, has no tunnel and no paired device, and each of the three ways to
 * change that is pressed in the assistant's own window. Written down in
 * 1.5.0 beside the other things that are off by default, so that a change
 * to any of them has to change this test.
 */
func TestANewInstallationIsReachedFromNowhereElse(t *testing.T) {
	ts, _, b := newServer(t)

	if cfg := config.Default(); cfg.Reach != config.ReachHere || cfg.OpenToNetwork() {
		t.Fatalf("a new installation's reach is %q", cfg.Reach)
	}

	if b.Cfg.OpenToNetwork() {
		t.Fatal("a new brain is open to the network")
	}

	var tunnelNow struct {
		Started bool `json:"started"`
		Up      bool `json:"up"`
	}

	getJSON(t, ts.URL+"/api/tunnel", &tunnelNow)

	if tunnelNow.Started {
		t.Error("a new brain has a tunnel set up")
	}

	for _, path := range []string{"/api/reach", "/api/tunnel", "/api/pair/offer"} {
		if !listed(fromTheWindowOnly, path) {
			t.Errorf("%s is not the window's own", path)
		}
	}

	// And none of them is opened by a program that is not the window.
	for _, call := range [][2]string{
		{"/api/reach", `{"reach":"network"}`},
		{"/api/tunnel/setup", `{"endpoint":"vpn.example.com:51820"}`},
		{"/api/pair/offer", `{}`},
	} {
		status, said := barePost(t, ts.URL+call[0], call[1])

		if status != http.StatusForbidden || !strings.Contains(said, `"not the window"`) {
			t.Errorf("%s without the window's key: %d %s", call[0], status, said)
		}
	}

	if b.Cfg.OpenToNetwork() {
		t.Error("the refused requests opened it")
	}
}
