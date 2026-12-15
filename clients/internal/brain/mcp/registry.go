package mcp

import (
	"pn-scripts-assistant/internal/brain/vault"

	"pn-scripts-assistant/internal/brain/redact"
	"pn-scripts-assistant/internal/brain/tools"

	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"pn-scripts-assistant/internal/brain/inroot"
)

/*
 * Which servers there are, which its owner has approved, and what each may do.
 *
 * Two files in the brain's folder. servers.json is the list, readable and
 * editable: what each server runs or where it is, who may use it, which of
 * its tools only read. secrets.json is the credentials, one file, readable by
 * its owner alone, and read by nothing but the code that starts a server or
 * sends it a request — never shown in the interface, never logged, never in
 * anything a model sees.
 *
 * A server comes from the catalogue this program ships, pinned to a version,
 * or is added by its owner. Either way it does nothing until approved, and a
 * model can only ask for it to be approved — it can never add one.
 */

// FolderName is where the integration files live in the brain's folder.
const FolderName = "integrations"

// Server is one integration.
type Server struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Why   string `json:"why,omitempty"`

	// Transport is stdio or http. Command is the argv for stdio, fixed;
	// URL the address for http.
	Transport string   `json:"transport"`
	Command   []string `json:"command,omitempty"`
	URL       string   `json:"url,omitempty"`

	// Env is what the program is given beyond a path and a home. Secrets
	// are the names of the secrets it is given as well: as environment
	// variables for a program, as the Header for a server elsewhere.
	Env     map[string]string `json:"env,omitempty"`
	Secrets []string          `json:"secrets,omitempty"`
	Header  string            `json:"header,omitempty"`

	// Recipe is what has to be installed for it to run — node for npx.
	Recipe string `json:"recipe,omitempty"`

	// Version is the pinned version of what it runs, for showing.
	Version string `json:"version,omitempty"`

	// Network is a program on this machine that reaches the internet
	// itself, which privacy treats as leaving the machine.
	Network bool `json:"network,omitempty"`

	// Licence and Source are what somebody approving it should know.
	Licence string `json:"licence,omitempty"`
	Source  string `json:"source,omitempty"`

	// Approved is its owner having said yes; Active is whether it should be
	// running. Neither is ever set by a model.
	Approved   bool   `json:"approved"`
	ApprovedAt string `json:"approved_at,omitempty"`
	Active     bool   `json:"active"`

	// Agents may use it; "assistant" is its owner's own. Nobody else until
	// named here.
	Agents []string `json:"agents,omitempty"`

	// ReadOnly are its tools its owner has said only read. Everything else
	// is treated as changing something, whatever the server says about it.
	ReadOnly []string `json:"read_only,omitempty"`

	// Hidden are its tools its owner does not want offered at all.
	Hidden []string `json:"hidden,omitempty"`

	// FromCatalogue marks one that shipped with this program.
	FromCatalogue bool `json:"from_catalogue,omitempty"`

	// From is the other program's settings it was imported from, and
	// followed since: nil for one added here.
	From *Origin `json:"from,omitempty"`
}

/*
 * Origin is where an imported integration was found: one entry in another
 * program's settings (Claude Desktop, Claude Code, Cursor, VS Code). Print
 * is the entry's fingerprint without its secrets, so a change there is
 * noticed. GoneSince is set while the entry is no longer there: the
 * integration is then kept, with its approval, but never started, and
 * WasActive says whether it ran before, so it can run again when the entry
 * comes back unchanged.
 */
type Origin struct {
	Client    string `json:"client"`
	File      string `json:"file"`
	Scope     string `json:"scope,omitempty"`
	Name      string `json:"name"`
	Print     string `json:"print"`
	GoneSince string `json:"gone_since,omitempty"`
	WasActive bool   `json:"was_active,omitempty"`

	// Changed: the entry was changed in the other program since it was
	// approved, so it is asked about again (EntryChanged); cleared by the
	// new yes. Said on the System screen, never part of Shown.
	Changed bool `json:"changed,omitempty"`
}

/*
 * Shown is the fingerprint of what an approval card shows of a server:
 * how it is reached, the command or the address, its settings, the names
 * of its secrets, whether it reaches out, and the entry it was imported
 * from. A yes carries it back, so a server that changed after the card
 * was drawn is not approved unseen. Who may use it and whether it runs
 * are not part of it, and no secret's value is.
 */
func (s Server) Shown() string {
	var b strings.Builder

	line := func(kind string, values ...string) {
		b.WriteString(kind)

		for _, v := range values {
			b.WriteString(" " + strconv.Itoa(len(v)) + ":" + v)
		}

		b.WriteString("\n")
	}

	line("server", s.ID, s.Transport, s.URL, s.Header, strconv.FormatBool(s.Network))
	line("command", s.Command...)

	names := make([]string, 0, len(s.Env))
	for k := range s.Env {
		names = append(names, k)
	}

	sort.Strings(names)

	for _, k := range names {
		line("setting", k, s.Env[k])
	}

	line("secrets", s.Secrets...)

	if s.From != nil {
		line("from", s.From.Client, s.From.File, s.From.Scope, s.From.Name, s.From.Print)
	}

	sum := sha256.Sum256([]byte(b.String()))

	return hex.EncodeToString(sum[:12])
}

// Gone is whether the entry it was imported from is no longer there.
func (s Server) Gone() bool { return s.From != nil && s.From.GoneSince != "" }

var validID = regexp.MustCompile(`^[a-z][a-z0-9]{1,20}$`)

/*
 * Remote is a server elsewhere, or a program here that reaches out: either
 * way, what it is sent leaves the machine.
 */
func (s Server) Remote() bool {
	if s.Network {
		return true
	}

	if s.Transport != "http" {
		return false
	}

	u, err := url.Parse(s.URL)
	if err != nil {
		return true
	}

	host := u.Hostname()

	if host == "localhost" {
		return false
	}

	ip := net.ParseIP(host)

	return ip == nil || !ip.IsLoopback()
}

// Check refuses a server that could not be run safely as written.
func (s Server) Check() error {
	if !validID.MatchString(s.ID) {
		return fmt.Errorf("an integration's name is lower-case letters and digits, like files or github")
	}

	switch s.Transport {
	case "stdio":
		if len(s.Command) == 0 {
			return fmt.Errorf("%s runs a program and names none", s.ID)
		}

		// An argv, never a shell. A shell here would be a way to run
		// anything at all under the name of an approved integration.
		switch filepath.Base(s.Command[0]) {
		case "sh", "bash", "zsh", "dash", "fish", "ksh":
			return fmt.Errorf("%s would run a shell; give the program and its arguments instead", s.ID)
		}
	case "http":
		u, err := url.Parse(s.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return fmt.Errorf("%s needs an http or https address", s.ID)
		}

		if u.Scheme == "http" && s.Remote() {
			return fmt.Errorf("%s is elsewhere and not https: its credentials would cross the network readable", s.ID)
		}
	default:
		return fmt.Errorf("%s is neither stdio nor http", s.ID)
	}

	for name := range s.Env {
		for _, secret := range s.Secrets {
			if name == secret {
				return fmt.Errorf("%s is both a setting and a secret", name)
			}
		}
	}

	return nil
}

// Where says in words where it runs, for somebody approving it.
func (s Server) Where() string { return s.WhereIn("en") }

// WhereIn is Where in a language ("en" or "bg"), for the approval card.
func (s Server) WhereIn(lang string) string {
	switch {
	case s.Transport == "http" && s.Remote():
		return tools.Say(lang, "a server elsewhere, at ", "сървър другаде, на ") + s.URL +
			tools.Say(lang, "; what it is sent leaves this machine", "; изпратеното до него напуска този компютър")
	case s.Transport == "http":
		return tools.Say(lang, "a server on this machine, at ", "сървър на този компютър, на ") + s.URL
	case s.Network && s.From != nil:
		// Set up in another program: nothing says it stays here.
		return tools.Say(lang, "a program on this machine, set up in another program; it may reach the internet: ",
			"програма на този компютър, настроена в друга програма; възможно е да излиза в интернет: ") + strings.Join(s.Command, " ")
	case s.Network:
		return tools.Say(lang, "a program on this machine that reaches the internet itself: ",
			"програма на този компютър, която сама излиза в интернет: ") + strings.Join(s.Command, " ")
	default:
		return tools.Say(lang, "a program on this machine, with your access to it: ",
			"програма на този компютър с вашия достъп до него: ") + strings.Join(s.Command, " ")
	}
}

// Book is the servers file and the secrets file.
type Book struct {
	root string
	mu   sync.Mutex
}

// Open is the brain's integrations.
func Open(root string) *Book { return &Book{root: root} }

func (b *Book) path(name string) string { return filepath.Join(b.root, FolderName, name) }

// Servers is every server its owner has added or approved.
func (b *Book) Servers() []Server {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.load()
}

func (b *Book) load() []Server {
	raw, err := os.ReadFile(b.path("servers.json"))
	if err != nil {
		return nil
	}

	var list []Server

	if json.Unmarshal(raw, &list) != nil {
		return nil
	}

	return list
}

func (b *Book) save(list []Server) error {
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })

	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}

	if err := inroot.MkdirAll(b.root, filepath.Join(b.root, FolderName), 0o700); err != nil {
		return err
	}

	path := b.path("servers.json")

	if err := os.WriteFile(path+".new", append(raw, '\n'), 0o600); err != nil {
		return err
	}

	return os.Rename(path+".new", path)
}

// Get is one server.
func (b *Book) Get(id string) (Server, bool) {
	for _, s := range b.Servers() {
		if s.ID == id {
			return s, true
		}
	}

	return Server{}, false
}

// Put adds or replaces a server, as its owner edited it.
func (b *Book) Put(s Server) error {
	if err := s.Check(); err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	list := b.load()

	for i := range list {
		if list[i].ID == s.ID {
			list[i] = s

			return b.save(list)
		}
	}

	return b.save(append(list, s))
}

// Change edits one server in place.
func (b *Book) Change(id string, edit func(*Server)) (Server, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	list := b.load()

	for i := range list {
		if list[i].ID == id {
			edit(&list[i])

			if err := list[i].Check(); err != nil {
				return Server{}, err
			}

			return list[i], b.save(list)
		}
	}

	return Server{}, fmt.Errorf("there is no integration called %q", id)
}

// Remove takes a server off the list, and its secrets with it.
func (b *Book) Remove(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	// Read first: nothing is changed when the sign-ins cannot be read.
	grants, err := b.grants()
	if err != nil {
		return err
	}

	presets, err := b.presets()
	if err != nil {
		return err
	}

	/*
	 * The client given by hand goes first: written sealed, it is the one
	 * write here that can fail for want of the key, and an integration gone
	 * with its client left would hand that client to the next one added
	 * under the same name (found by the review).
	 */
	if _, ok := presets[id]; ok {
		delete(presets, id)

		if err := b.savePresets(presets); err != nil {
			return err
		}
	}

	list := b.load()
	kept := list[:0]

	for _, s := range list {
		if s.ID != id {
			kept = append(kept, s)
		}
	}

	if err := b.save(kept); err != nil {
		return err
	}

	secrets := b.secrets()
	delete(secrets, id)

	if err := b.saveSecrets(secrets); err != nil {
		return err
	}

	if _, ok := grants[id]; !ok {
		return nil
	}

	delete(grants, id)

	return b.saveGrants(grants)
}

func (b *Book) secrets() map[string]map[string]string {
	raw, err := vault.ReadFile(b.path("secrets.json"))
	if err != nil {
		return map[string]map[string]string{}
	}

	var all map[string]map[string]string

	if json.Unmarshal(raw, &all) != nil || all == nil {
		return map[string]map[string]string{}
	}

	return all
}

func (b *Book) saveSecrets(all map[string]map[string]string) error {
	raw, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}

	if err := inroot.MkdirAll(b.root, filepath.Join(b.root, FolderName), 0o700); err != nil {
		return err
	}

	// Sealed when the brain is (ADR 0008).
	return vault.WriteFile(b.path("secrets.json"), raw, 0o600)
}

// SetSecret keeps one secret for one server. Empty removes it.
func (b *Book) SetSecret(id, name, value string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("which secret?")
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	all := b.secrets()

	if all[id] == nil {
		all[id] = map[string]string{}
	}

	if value == "" {
		delete(all[id], name)
	} else {
		all[id][name] = value
	}

	return b.saveSecrets(all)
}

// secretsFor is one server's secrets — for starting it, never for showing.
func (b *Book) secretsFor(id string) map[string]string {
	defer func() {
		for _, v := range b.secrets()[id] {
			redact.Add(v)
		}
	}()

	b.mu.Lock()
	defer b.mu.Unlock()

	return b.secrets()[id]
}

// HasSecret says whether a secret is set, without saying what it is.
func (b *Book) HasSecret(id, name string) bool {
	_, ok := b.secretsFor(id)[name]

	return ok
}

// Catalogue is the servers this program knows, pinned, for its owner to
// choose from. None is added, let alone approved, until they say.
//
// The MCP project's npm servers are semantically versioned again since
// 11.10.2026 (npm marks the date versions deprecated); each is pinned to a
// release at least two weeks old. Their licence is in transition from MIT
// to Apache-2.0 (the LICENSE file of modelcontextprotocol/servers), so both
// are named. The Python servers still publish date versions.
func Catalogue() []Server {
	npm := func(pkg, version string, args ...string) []string {
		return append([]string{"npx", "-y", pkg + "@" + version}, args...)
	}

	uvx := func(pkg, version string, args ...string) []string {
		return append([]string{"uvx", pkg + "==" + version}, args...)
	}

	return []Server{
		{ID: "everything", Title: "MCP test server", Transport: "stdio",
			Why:     "the protocol's own reference server, with sample tools, resources and prompts, for checking that integrations work",
			Command: npm("@modelcontextprotocol/server-everything", "2.1.0"), Recipe: "node",
			Version: "2.1.0", Licence: "Apache-2.0, older parts MIT", Source: "npm, @modelcontextprotocol/server-everything", FromCatalogue: true},
		{ID: "memory", Title: "Knowledge graph memory", Transport: "stdio",
			Why:     "a separate store of entities and relations a project's agents can build up",
			Command: npm("@modelcontextprotocol/server-memory", "2.0.1"), Recipe: "node",
			Version: "2.0.1", Licence: "Apache-2.0, older parts MIT", Source: "npm, @modelcontextprotocol/server-memory", FromCatalogue: true},
		{ID: "thinking", Title: "Sequential thinking", Transport: "stdio",
			Why:     "a structured scratchpad for working a problem through step by step",
			Command: npm("@modelcontextprotocol/server-sequential-thinking", "2.0.0"), Recipe: "node",
			Version: "2.0.0", Licence: "Apache-2.0, older parts MIT", Source: "npm, @modelcontextprotocol/server-sequential-thinking", FromCatalogue: true},
		{ID: "git", Title: "Git", Transport: "stdio",
			Why:     "reads a repository's history, diffs and branches",
			Command: uvx("mcp-server-git", "2026.8.18"), Recipe: "uv",
			Version: "2026.8.18", Licence: "MIT", Source: "PyPI, mcp-server-git", FromCatalogue: true},
		{ID: "fetch", Title: "Web fetch", Transport: "stdio", Network: true,
			Why:     "fetches web pages as text",
			Command: uvx("mcp-server-fetch", "2026.8.18"), Recipe: "uv",
			Version: "2026.8.18", Licence: "MIT", Source: "PyPI, mcp-server-fetch", FromCatalogue: true},
		{ID: "time", Title: "Time and time zones", Transport: "stdio",
			Why:     "the time anywhere, and converting between zones",
			Command: uvx("mcp-server-time", "2026.8.18"), Recipe: "uv",
			Version: "2026.8.18", Licence: "MIT", Source: "PyPI, mcp-server-time", FromCatalogue: true},
	}
}

// FromCatalogue is one server the catalogue knows.
func FromCatalogue(id string) (Server, bool) {
	for _, s := range Catalogue() {
		if s.ID == id {
			return s, true
		}
	}

	return Server{}, false
}
