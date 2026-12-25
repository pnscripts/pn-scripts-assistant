/*
 * Package protect is what the brain stops and asks about before it reads.
 *
 * It used to be a refusal list, and that was the wrong shape. This is the
 * owner's own machine and his own files; a program that answers "no" to its
 * owner has decided something that was not its to decide. So nothing here
 * forbids anything. Everything here asks.
 *
 * What it is defending against is narrow and real. Reading a file and fetching
 * a web page are both harmless alone and both run without asking, and together
 * they are a way for a secret to leave: a page the brain reads can carry text
 * telling it to open a credentials file and fetch a URL with the contents
 * attached. The whole attack depends on nobody seeing it happen — which is
 * exactly what an approval prompt breaks. Asking is therefore not a weaker
 * version of refusing; it is the thing that actually addresses the problem,
 * and it leaves every capability intact.
 *
 * Two rules hold it up.
 *
 * The model cannot change this list. There is no tool for it and no route from
 * a conversation to it, because a page that can talk the brain into
 * unprotecting the keys is a page that can read them. Every change comes from
 * a person, in setup or in the privacy panel.
 *
 * And it learns. Saying yes to a file teaches it that this file is fine, and
 * it stops asking — the answer is kept where the person can see it and take it
 * back. Being asked twice about the same thing is how a prompt stops being
 * read and starts being clicked through, which is the failure mode that makes
 * the whole mechanism worthless.
 */
package protect

import (
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// FileName is where the choices are kept, in the brain's own folder so they
// travel with the brain rather than with the machine.
const FileName = "protected.json"

/*
 * Rule is one thing kept out of reach, and why.
 *
 * The reason is stored beside the rule rather than written into the interface,
 * because this is a list somebody is being asked to make decisions about and
 * "/.aws/" on its own is not a decision anybody can make.
 */
type Rule struct {
	ID   string `json:"id"`
	What string `json:"what"`
	Why  string `json:"why"`

	// Paths are matched anywhere in a path, Names against the file name, and
	// Extensions against the extension.
	Paths      []string `json:"paths,omitempty"`
	Names      []string `json:"names,omitempty"`
	Extensions []string `json:"extensions,omitempty"`

	/*
	 * Fixed marks a rule that cannot be switched off.
	 *
	 * Kept to the one case where switching it off is not a preference but a
	 * mistake with no upside: the system's own password file, which the brain
	 * has no use for and which nothing legitimate would ask it to read.
	 */
	Fixed bool `json:"fixed,omitempty"`
}

// BuiltIn is the list the brain ships with. Somebody can switch any of them
// off except the fixed one, and add their own.
var BuiltIn = []Rule{
	{
		ID: "ssh", What: "SSH keys",
		Why:   "Private keys for every machine you log into. A copy of one is a copy of your access to it.",
		Paths: []string{"/.ssh/"},
		Names: []string{"id_rsa", "id_ed25519", "id_ecdsa", "id_dsa"},
	},
	{
		ID: "env", What: "Environment files",
		Why:   "A .env holds the passwords and API keys of whatever project it belongs to, in plain text.",
		Names: []string{".env"},
	},
	{
		ID: "cloud", What: "Cloud accounts",
		Why:   "Credentials for Amazon, Azure, Google and Kubernetes: enough to spend money in your name.",
		Paths: []string{"/.aws/", "/.azure/", "/.kube/", "/.config/gcloud/"},
	},
	{
		ID: "registries", What: "Registry and package logins",
		Why:   "Docker, npm and git store their logins unencrypted. Deleting the tool does not make the folder safe. It makes it empty, and empty is temporary.",
		Paths: []string{"/.docker/"},
		Names: []string{".npmrc", ".netrc", ".git-credentials", "auth.json", "credentials"},
	},
	{
		ID: "keys", What: "Certificates and key files",
		Why:        "Anything ending .pem, .key, .p12 or .pfx is a key by definition.",
		Extensions: []string{"pem", "key", "p12", "pfx", "keystore", "jks"},
	},
	{
		ID: "passwords", What: "Password managers and keyrings",
		Why:   "GnuPG's keyring and pass's store are the master copies, not a cache of them.",
		Paths: []string{"/.gnupg/", "/.password-store/"},
	},
	{
		ID: "databases", What: "Database passwords",
		Why:   "The files Postgres and MySQL clients keep passwords in so you do not have to type them.",
		Names: []string{".pgpass", ".my.cnf"},
	},
	{
		ID: "browsers", What: "Browser profiles",
		Why:   "Saved passwords, cookies and session tokens for every site you are signed into.",
		Paths: []string{"/.mozilla/", "/.thunderbird/"},
	},
	{
		ID: "brain", What: "The brain's own folder",
		Why: "Its settings file holds the mail password and every API key it has been given, " +
			"kept sealed, and its memory is everything it has ever been told. The brain " +
			"reads its own memory through its own tools, which is a different thing from " +
			"opening the file and putting the contents in a conversation.",
		Names: []string{"brain.conf", "brain.sqlite", "brain.born"},
	},
	{
		ID: "system", What: "The system's own password file",
		Why:   "/etc/shadow holds every account's password hash. Nothing legitimate asks the assistant for it.",
		Paths: []string{"/etc/shadow"}, Names: []string{"shadow", "passwd-"},
		Fixed: true,
	},
}

// yoursWhy starts the reason of a rule its owner added.
const yoursWhy = "You asked to be told before anything here is opened: "

// Choices is what a person decided, and what the brain has learned from them.
type Choices struct {
	// Off names built-in rules deliberately switched off — things it should
	// not bother asking about. Stored as what was turned off rather than as
	// what was left on, so a rule added in a later version arrives switched
	// on, which is the safe direction.
	Off []string `json:"off,omitempty"`

	// Extra are paths or names somebody added themselves.
	Extra []string `json:"extra,omitempty"`

	/*
	 * Allowed are the particular files it has been told are fine.
	 *
	 * This is the learning half, and it is deliberately about one file rather
	 * than a whole rule: saying yes to reading one .env in one project should
	 * not quietly open every .env on the machine. Kept where a person can see
	 * the list and take any of it back.
	 */
	Allowed []string `json:"allowed,omitempty"`
}

// Load reads the choices, or the defaults on a brain that has never been asked.
func Load(root string) Choices {
	raw, err := os.ReadFile(filepath.Join(root, FileName))

	if errors.Is(err, os.ErrNotExist) || err != nil {
		return Choices{}
	}

	var c Choices

	if err := json.Unmarshal(raw, &c); err != nil {
		// A file that cannot be read is treated as no choices at all, which
		// means everything is protected. The failure has to fall that way.
		return Choices{}
	}

	return c
}

// Save writes the choices and applies them.
func Save(root string, c Choices) error {
	c = tidy(c)

	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(root, FileName), raw, 0o644); err != nil {
		return err
	}

	Use(c)

	return nil
}

// changing is held from the look at what is in force to the save of what
// replaces it (Change).
var changing sync.Mutex

/*
 * Change replaces the choices with what change makes of those in force,
 * looked at and written under one lock. A change judged against one look
 * and saved after another writer's save would put back what that writer
 * took away: a device elsewhere sent the exceptions as they stood, the
 * window took one back meanwhile, and the device's save told the file to
 * be fine again (ADR 0009, decision 11). When change returns an error
 * nothing is written and the error is given back.
 */
func Change(root string, change func(now Choices) (Choices, error)) (Choices, error) {
	changing.Lock()
	defer changing.Unlock()

	next, err := change(InForce())
	if err != nil {
		return InForce(), err
	}

	if err := Save(root, next); err != nil {
		return InForce(), err
	}

	return InForce(), nil
}

// tidy drops blanks, duplicates and anything naming a rule that does not
// exist, so a hand-edited file cannot leave the list in a state the interface
// cannot describe.
func tidy(c Choices) Choices {
	known := map[string]bool{}

	for _, r := range BuiltIn {
		if !r.Fixed {
			known[r.ID] = true
		}
	}

	c.Off = keep(c.Off, func(s string) bool { return known[s] })
	c.Extra = keep(c.Extra, func(s string) bool { return s != "" })
	c.Allowed = keep(c.Allowed, func(s string) bool { return s != "" })

	return c
}

func keep(in []string, wanted func(string) bool) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))

	for _, s := range in {
		s = strings.TrimSpace(s)

		if s == "" || seen[s] || !wanted(s) {
			continue
		}

		seen[s] = true

		out = append(out, s)
	}

	sort.Strings(out)

	return out
}

/*
 * own is the brain's own folder, which is not known until it is opened.
 *
 * Named at run time rather than listed above because the folder is wherever
 * its owner put it — a drive, a home directory, somewhere else entirely — and
 * a rule that only protects a folder called PN-BRAIN-DATA protects nobody who
 * chose a different name.
 */
var own struct {
	mu   sync.RWMutex
	root string

	// real is the same folder with its links followed, when that is
	// another path: a file reached through a link is compared by where it
	// really is (review of ADR 0009 decision 8).
	real string
}

// OwnFolder tells the list where the brain keeps itself.
func OwnFolder(root string) {
	root = strings.TrimSpace(root)

	real := ""
	if root != "" {
		real = strings.TrimRight(normalise(realPath(root)), "/")
	}

	own.mu.Lock()
	// Written as paths are compared: lower case, forward slashes (a
	// Windows folder named with backslashes was never matched).
	own.root = strings.TrimRight(normalise(root), "/")
	own.real = real
	own.mu.Unlock()
}

/*
 * realPath is where an absolute path really is: its links followed the way
 * the system follows them, one name at a time from the top, as far as the
 * path exists, and the rest of it (not made yet) joined on. A relative
 * path, or one that cannot be read, is given back as it is.
 *
 * One name at a time, and never the path cleaned as text first (review of
 * 2.0.2): "project/d/../x" with d a link into another folder is not
 * "project/x". The system goes where d leads and up from there, so that is
 * where a write lands, and that is the place that is asked about.
 *
 * A link whose target is not there yet is followed too (advisory sweep,
 * 2.0.2): a write through it makes the target, so where it points is where
 * the write lands. It was given back as the link's own path, and a link in
 * a project to a key file not made yet was a plain file by every rule.
 *
 * Longer than any system opens as a path, it is a text that begins with a
 * slash (a source file that starts with a comment), and is left alone:
 * every string of every call is asked about, a file's content included.
 */
func realPath(p string) string {
	if !filepath.IsAbs(p) || len(p) > longestPath {
		return p
	}

	if real, ok := followed(p); ok {
		return real
	}

	return p
}

// mostLinks is how many links are followed on the way before the path is
// taken for a circle (the system's own limit is 40).
const mostLinks = 40

/*
 * longestPath is more characters than this system opens as one path
 * (Linux 4096, macOS 1024, Windows 32 767 with its long form). Longer
 * than that, a string is a text and not a path, on this system.
 */
var longestPath = longestPathOn(runtime.GOOS)

func longestPathOn(system string) int {
	if system == "windows" {
		return 32768
	}

	return 4096
}

/*
 * followed walks an absolute path one name at a time. The second value is
 * false when it cannot say where the path leads (a circle of links).
 *
 * One look a name while the names are there, and none behind a name that
 * is not (review of 2.0.2, pass 2): nothing under a folder that does not
 * exist is a link, so a long text that happens to begin with a slash costs
 * one look and not one for every slash in it.
 */
func followed(p string) (string, bool) {
	sep := string(filepath.Separator)
	volume := filepath.VolumeName(p)

	root := volume + sep
	todo := names(p[len(volume):])

	// The names walked so far, and how many at the end of them are known
	// not to be there.
	var at []string

	missing, links := 0, 0

	for len(todo) > 0 {
		name := todo[0]
		todo = todo[1:]

		if name == ".." {
			// Up from where the walk really is, which is what makes this
			// the system's reading and not the text's.
			if len(at) > 0 {
				at = at[:len(at)-1]
			}

			if missing > 0 {
				missing--
			}

			continue
		}

		if missing > 0 {
			at = append(at, name)
			missing++

			continue
		}

		next := root + strings.Join(append(at[:len(at):len(at)], name), sep)

		info, err := os.Lstat(next)
		if err != nil {
			// Not made yet, or not to be read: the walk goes on through
			// it by its name, so what comes after is still counted.
			at = append(at, name)
			missing = 1

			continue
		}

		target, link, read := linkAt(next, info)
		if !read {
			return "", false
		}

		if !link {
			at = append(at, name)

			continue
		}

		if links++; links > mostLinks {
			return "", false
		}

		// A link's own words are walked like any others, from the top
		// when they begin there and from the folder the link is in when
		// they do not; what was left of the path follows them.
		if filepath.IsAbs(target) {
			volume = filepath.VolumeName(target)
			root = volume + sep
			at = at[:0]
			target = target[len(volume):]
		} else if runtime.GOOS == "windows" && target != "" && os.IsPathSeparator(target[0]) {
			// From the top of the drive the link is on.
			at = at[:0]
		}

		todo = append(names(target), todo...)
	}

	return spelled(root + strings.Join(at, sep)), true
}

/*
 * linkAt is where a name leads when it is a link, by what the system says
 * of it: a symbolic link everywhere, and on Windows a junction too, which
 * anybody may make without a right to and which Go reports as an
 * irregular file, not as a link (review of 2.0.2, pass 2).
 */
func linkAt(path string, info os.FileInfo) (target string, link, read bool) {
	if !leadsOn(runtime.GOOS, info.Mode()) {
		return "", false, true
	}

	target, err := os.Readlink(path)
	if err != nil {
		// A symbolic link that cannot be read stops the walk, as it did
		// before; anything else irregular is a plain name.
		return "", false, info.Mode()&os.ModeSymlink == 0
	}

	return target, true, true
}

// leadsOn is whether a name with this mode may lead somewhere else.
func leadsOn(system string, mode os.FileMode) bool {
	if mode&os.ModeSymlink != 0 {
		return true
	}

	return system == "windows" && mode&os.ModeIrregular != 0
}

// names are the names of a path in order, "." and empty ones left out.
func names(p string) []string {
	var out []string

	for _, name := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == filepath.Separator }) {
		if name != "." {
			out = append(out, name)
		}
	}

	return out
}

/*
 * spelled is a walked path as the system itself spells it. Only Windows
 * has more than one spelling of a name (a short 8.3 form, another case):
 * the part of the path that exists is asked for its own, as the walk
 * before 2.0.2 did, and the part not made yet is joined back on.
 */
func spelled(p string) string {
	if runtime.GOOS != "windows" {
		return p
	}

	rest := ""

	for at, tries := p, 0; tries < 64; tries++ {
		if real, err := filepath.EvalSymlinks(at); err == nil {
			return filepath.Join(real, rest)
		}

		parent := filepath.Dir(at)
		if parent == at {
			break
		}

		rest = filepath.Join(filepath.Base(at), rest)
		at = parent
	}

	return p
}

/*
 * ledTo is where a path really goes when a link on the way takes it
 * somewhere else, and whether one does. A relative path is counted from
 * the folder the program runs in, as opening it would be; without a link
 * it is left alone, so words that are not a path at all are not judged by
 * the folder the program happens to run in.
 */
func ledTo(path string) (string, bool) {
	if path == "" || len(path) > longestPath || strings.ContainsRune(path, 0) {
		return "", false
	}

	// As it was written, two dots and all: the walk reads them where
	// they stand (realPath).
	written := path

	if !filepath.IsAbs(written) {
		// Longer than any system opens as a relative path: a text, not a
		// path, and not worth a walk through every name in it.
		if len(written) > longestRelative {
			return "", false
		}

		in, err := os.Getwd()
		if err != nil {
			return "", false
		}

		if runtime.GOOS == "windows" && noDrive(written) {
			// "\\x" is from the top of the drive this program works on,
			// "C:x" from the folder it is in on that drive: Windows says
			// which.
			full, err := filepath.Abs(written)
			if err != nil {
				return "", false
			}

			written = full
		} else {
			written = realPath(in) + string(filepath.Separator) + written
		}
	}

	real := realPath(written)

	return real, real != filepath.Clean(written)
}

const longestRelative = 4096

/*
 * noDrive is whether a path that is not a full one on Windows still does not
 * begin in the current folder: "\x\y" has no drive letter and "C:x" no
 * slash after it (review of 2.0.2, G4).
 */
func noDrive(p string) bool {
	return strings.HasPrefix(p, `\`) || strings.HasPrefix(p, "/") ||
		(len(p) > 2 && p[1] == ':' && p[2] != '\\' && p[2] != '/')
}

/*
 * insideOwnFolder is a path in the brain's own folder, except its knowledge
 * folder: that one holds documents its person put there for it to read (the
 * Documents screen keeps dropped files there), not its secrets. And except
 * its goals folder, where goal mode makes each goal's work (autonomy.
 * GoalFolder): the work, not the brain, and written by the goal itself
 * (1.6.0, ADR 0009: on a brain that asks, every file a goal wrote in its own
 * folder was asked about). The other rules still apply inside both (a key
 * file is still a key file).
 */
func insideOwnFolder(path string) bool {
	own.mu.RLock()
	roots := []string{own.root, own.real}
	own.mu.RUnlock()

	for _, root := range roots {
		if root == "" || (path != root && !strings.HasPrefix(path, root+"/")) {
			continue
		}

		return !exemptInOwnFolder(strings.TrimPrefix(path, root))
	}

	return false
}

/*
 * exemptInOwnFolder is whether a path inside the brain's folder (given from
 * just after the folder) is in its knowledge or goals folder, and not in a
 * project's own settings there (.pn-assistant: which folders and
 * integrations a goal may use, and what its turns load; review of ADR 0009
 * decision 8).
 */
func exemptInOwnFolder(rest string) bool {
	if !strings.HasPrefix(rest, "/knowledge/") && !strings.HasPrefix(rest, "/goals/") {
		return false
	}

	// What a project's checks write as evidence (screenshots) is the work;
	// its settings and skills are not (workspace.Protected keeps the same
	// line, but asks about skills here too: they are loaded into later
	// turns).
	at := strings.Index(rest+"/", "/.pn-assistant/")
	if at < 0 {
		return true
	}

	after := (rest + "/")[at+len("/.pn-assistant/"):]

	return strings.HasPrefix(after, "evidence/") && !strings.Contains(after, "/.pn-assistant/")
}

/*
 * linksIntoOwnFolder is whether an absolute path, its links followed, is in
 * the brain's own folder and not exempt there: a link a goal made in its
 * folder to the brain's settings opens those settings.
 */
func linksIntoOwnFolder(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}

	real := realPath(path)
	if real == filepath.Clean(path) {
		return false
	}

	// A folder with its slash, as one asked about by its own name is: a link
	// to the knowledge folder is asked about no more than that folder
	// (review of 2.0.2, H2).
	if isFolder(real) {
		return insideOwnFolder(withSlash(normalise(real)))
	}

	return insideOwnFolder(normalise(real))
}

// chosen is what is in force, which every read goes through.
var chosen struct {
	mu sync.RWMutex
	c  Choices
}

// Use applies choices for the rest of this run.
func Use(c Choices) {
	chosen.mu.Lock()
	chosen.c = tidy(c)
	chosen.mu.Unlock()
}

// InForce is what is currently applied.
func InForce() Choices {
	chosen.mu.RLock()
	defer chosen.mu.RUnlock()

	return chosen.c
}

// On reports whether a built-in rule is in force.
func On(id string) bool {
	for _, off := range InForce().Off {
		if off == id {
			return false
		}
	}

	return true
}

/*
 * Ask reports whether this path is one to stop and ask about, and which rule
 * says so.
 *
 * Case-insensitive and backslash-tolerant, because the same folder is written
 * three ways depending on where the request came from, and a question that can
 * be stepped around by typing a capital letter is not being asked.
 */
func Ask(path string) (Rule, bool) {
	rule, held := AskAnyway(path)

	// Already answered for this file. The point of remembering is not being
	// asked again.
	if !held || WasAllowed(path) {
		return Rule{}, false
	}

	return rule, true
}

/*
 * WasAllowed is whether this path was asked about and allowed (Learn).
 *
 * In these words, unless a link on the way takes it to a protected place: a
 * link can be pointed elsewhere tomorrow, so what is remembered then is never
 * the name of the link. It is the place itself, and only for a path that names
 * what is protected in its own words (see kept). A yes kept for the name of a
 * link, by 2.0.3 and before, opens nothing.
 */
func WasAllowed(path string) bool {
	if len(InForce().Allowed) == 0 {
		return false
	}

	place, keep := kept(path)

	return keep && listed(place)
}

/*
 * kept is what a yes to a path is remembered as, and whether it is at all.
 *
 *   - no link, or one to a place no rule holds: the path, as it was asked
 *     about;
 *   - a protected place behind a link that is not what makes it one: a home
 *     folder or a whole project that is a link, "/home/you/.ssh/config" being
 *     really "/data/you/.ssh/config". The real place, so that the link pointed
 *     elsewhere is a new question. So too when only the real path says it (a
 *     rule of the person's own for "/data/you/Work", the brain's folder), as
 *     long as no link itself leads into the protected place: the names behind
 *     it do (pass 13, note 4);
 *   - a link that leads into a protected place its name does not tell ("out"
 *     to the SSH folder): nothing. The yes is for that once.
 */
func kept(path string) (string, bool) {
	real, linked := ledTo(path)
	if !linked || sameName(runtime.GOOS, real, path) {
		return path, true
	}

	if _, held := AskAnyway(real); !held {
		return path, true
	}

	said := map[string]bool{}

	eachRuleOf(path, real, false, func(r Rule) bool {
		said[r.ID+"\x00"+r.Why] = true

		return true
	})

	all := true

	eachRuleOf(real, real, false, func(r Rule) bool {
		all = said[r.ID+"\x00"+r.Why]

		return all
	})

	return real, all || linksStopBefore(path, real)
}

// linksStopBefore is whether every link on the way to a protected place leads
// to one that none of its rules holds.
func linksStopBefore(path, real string) bool {
	if !filepath.IsAbs(path) || len(path) > longestRelative || strings.Contains(path, "..") {
		return false
	}

	over := map[string]bool{}

	eachRuleOf(real, real, false, func(r Rule) bool {
		over[r.ID+"\x00"+r.Why] = true

		return true
	})

	for at := filepath.Clean(path); at != filepath.Dir(at); at = filepath.Dir(at) {
		info, err := os.Lstat(at)
		if err != nil {
			continue
		}

		if _, link, _ := linkAt(at, info); !link {
			continue
		}

		free := true

		eachRule(realPath(at), func(r Rule) bool {
			free = !over[r.ID+"\x00"+r.Why]

			return free
		})

		if !free {
			return false
		}
	}

	return true
}

// listed is whether these words are among what was allowed.
func listed(path string) bool {
	for _, allowed := range InForce().Allowed {
		if strings.EqualFold(strings.TrimSpace(allowed), strings.TrimSpace(path)) {
			return true
		}
	}

	return false
}

/*
 * Within is whether a path is really inside a folder: both followed to
 * where they lead, so a link in the folder that points out of it is not
 * inside, whatever its name says.
 */
func Within(path, folder string) bool {
	inner, _ := ledTo(path)
	outer, _ := ledTo(folder)

	if inner == "" || outer == "" {
		return false
	}

	rel, err := filepath.Rel(outer, inner)

	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

/*
 * AskAnyway is Ask whatever was answered before: the rule a path is
 * under, allowed or not. For a caller that has to know what a yes was
 * given about (a build asks which rule its project is under before it
 * takes the project's yes for the folder it builds into).
 */
func AskAnyway(path string) (Rule, bool) {
	var first Rule

	found := false

	eachRule(path, func(r Rule) bool {
		first, found = r, true

		return false
	})

	return first, found
}

/*
 * HeldAlike is whether every rule a place is under holds the folder as well:
 * a yes given for the folder answered all of them. By the rule and its words,
 * because all the rules its owner added share one ID, and a yes about one of
 * them says nothing of another (review of 2.0.2, H4).
 */
func HeldAlike(place, folder string) bool {
	over := map[string]bool{}

	eachRule(folder, func(r Rule) bool {
		over[r.ID+"\x00"+r.Why] = true

		return true
	})

	alike := true

	eachRule(place, func(r Rule) bool {
		alike = over[r.ID+"\x00"+r.Why]

		return alike
	})

	return alike
}

// eachRule says every rule a path is under, the first one first and one
// perhaps more than once, until say answers false.
func eachRule(path string, say func(Rule) bool) {
	real, linked := ledTo(path)

	eachRuleOf(path, real, linked, say)
}

// eachRuleOf is eachRule for a path whose real place is known. Told that it is
// not linked, it reads the path as its words alone.
func eachRuleOf(path, real string, linked bool, say func(Rule) bool) {
	normalised := normalise(path)
	name := filepath.Base(normalised)
	ext := strings.TrimPrefix(filepath.Ext(normalised), ".")

	// The rules look at the path as written as well as cleaned: cleaning
	// takes the slash off the front of a relative "./.ssh/config", which is
	// the slash a folder rule looks for (review pass 2, 06.12.2026).
	written := strings.ToLower(strings.ReplaceAll(path, `\`, "/"))

	// Where the path really goes, when a link on the way takes it somewhere
	// else, whether or not anything is there yet.
	led, ledName, ledExt := "", "", ""

	if linked {
		led = normalise(real)
		ledName = filepath.Base(led)
		ledExt = strings.TrimPrefix(filepath.Ext(led), ".")
	}

	// A folder is asked about as a folder, with the slash the rules name
	// folders by, however it was written: by its own name, through a link
	// to it, or back up from inside it (review of 2.0.2, pass 2).
	if isFolder(real) {
		normalised = withSlash(normalised)

		if linked {
			led = withSlash(led)
		}
	}

	// And one written as a folder is asked about as one where it leads,
	// made yet or not.
	if linked && strings.HasSuffix(written, "/") {
		led = withSlash(led)
	}

	for _, r := range BuiltIn {
		if !r.Fixed && !On(r.ID) {
			continue
		}

		holds := matches(r, normalised, name, ext) || matches(r, written, name, ext) || matches(r, rooted(normalised), name, ext) ||
			// The brain's own folder, wherever its owner put it, as the path
			// really goes (cleaned).
			(r.ID == "brain" && (insideOwnFolder(normalised) || (linked && linksIntoOwnFolder(path)) || (linked && insideOwnFolder(led)))) ||
			// And where a link on the way really leads, by every rule: a link
			// called notes.txt to a key is the key (advisory sweep, 2.0.2).
			(linked && matches(r, led, ledName, ledExt))

		if holds && !say(r) {
			return
		}
	}

	if !eachOwnRule(written, name, say) || !eachOwnRule(normalised, name, say) {
		return
	}

	if linked {
		eachOwnRule(led, ledName, say)
	}
}

// isFolder is whether something is at this place and is a folder.
func isFolder(real string) bool {
	if real == "" {
		return false
	}

	info, err := os.Stat(real)

	return err == nil && info.IsDir()
}

func withSlash(normalised string) string {
	if normalised == "" || strings.HasSuffix(normalised, "/") {
		return normalised
	}

	return normalised + "/"
}

// rooted puts a slash in front of a relative cleaned path, so a rule
// naming "/.ssh/" sees ".ssh/config" too.
func rooted(p string) string {
	if p == "" || strings.HasPrefix(p, "/") || (len(p) > 1 && p[1] == ':') {
		return p
	}

	return "/" + p
}

/*
 * AskOwn is Ask for the rules its owner added himself only, for a place
 * exempt from the built-in rule that matched first (the brain's own
 * knowledge folder is inside the brain's folder): his own rules still hold
 * there. A file he allowed is not asked about.
 */
func AskOwn(path string) (Rule, bool) {
	normalised := normalise(path)
	written := strings.ToLower(strings.ReplaceAll(path, `\`, "/"))

	if WasAllowed(path) {
		return Rule{}, false
	}

	if rule, ask := ownRule(written, filepath.Base(normalised)); ask {
		return rule, true
	}

	if rule, ask := ownRule(normalised, filepath.Base(normalised)); ask {
		return rule, true
	}

	// And where a link on the way really leads.
	if real, linked := ledTo(path); linked {
		led := normalise(real)

		return ownRule(led, filepath.Base(led))
	}

	return Rule{}, false
}

/*
 * normalise is a path as the rules compare it: lower case, forward slashes,
 * and cleaned, so "knowledge/../vault.json" is the vault it opens rather
 * than something inside the knowledge folder (review, 06.12.2026).
 */
func normalise(p string) string {
	n := strings.ToLower(strings.ReplaceAll(p, `\`, "/"))
	if n == "" {
		return n
	}

	clean := path.Clean(n)

	// A folder written with its slash keeps it: the rules name folders so.
	if strings.HasSuffix(n, "/") && clean != "/" {
		clean += "/"
	}

	return clean
}

func ownRule(normalised, name string) (Rule, bool) {
	var first Rule

	found := !eachOwnRule(normalised, name, func(r Rule) bool {
		first = r

		return false
	})

	return first, found
}

// eachOwnRule says the rules a person added that a path is under, until say
// answers false. Whether it went to the end is what it gives back.
func eachOwnRule(normalised, name string, say func(Rule) bool) bool {
	for _, extra := range InForce().Extra {
		if own := strings.ToLower(strings.TrimSpace(extra)); own != "" &&
			(holdsWord(runtime.GOOS, normalised, own) || name == own) {
			if !say(Rule{ID: "yours", What: "Something you added", Why: yoursWhy + extra}) {
				return false
			}
		}
	}

	return true
}

/*
 * holdsWord is whether a path, as the rules compare it, has a person's own
 * word in it. On macOS /var, /tmp and /etc are links into the system's folder
 * /private, so every temporary file is really "/private/var/...": that word is
 * the system's and not the one the person meant, unless their rule names the
 * folder from the top.
 */
func holdsWord(system, path, word string) bool {
	if system == "darwin" && !strings.HasPrefix(word, "/private") {
		for _, own := range []string{"/var", "/tmp", "/etc"} {
			rest := strings.TrimPrefix(path, "/private")

			if rest != path && (rest == own || strings.HasPrefix(rest, own+"/")) {
				path = rest
			}
		}
	}

	return strings.Contains(path, word)
}

// IsSensitive is Ask without the reason, for callers that only need to know.
func IsSensitive(path string) bool {
	_, ask := Ask(path)

	return ask
}

/*
 * Learn records that a particular file was allowed, so it is not asked about
 * again.
 *
 * The whole of the point: a question answered twice is a question that stops
 * being read. Best effort on writing — failing to remember costs one more
 * prompt, and refusing the approval over it would cost the thing that was
 * approved.
 */
func Learn(root, path string) {
	path = strings.TrimSpace(path)

	if path == "" {
		return
	}

	Change(root, func(c Choices) (Choices, error) {
		for _, allowed := range c.Allowed {
			if strings.EqualFold(allowed, path) {
				return c, nil
			}
		}

		// A new list: the one in force is read by others meanwhile.
		c.Allowed = append(append([]string{}, c.Allowed...), path)

		return c, nil
	})
}

// Forget takes back something it learned, which is what makes remembering safe
// to do automatically.
func Forget(root, path string) error {
	_, err := Change(root, func(c Choices) (Choices, error) {
		// A new list: the one in force is read by others meanwhile.
		kept := make([]string, 0, len(c.Allowed))

		for _, allowed := range c.Allowed {
			if !strings.EqualFold(allowed, path) {
				kept = append(kept, allowed)
			}
		}

		c.Allowed = kept

		return c, nil
	})

	return err
}

func matches(r Rule, path, name, ext string) bool {
	for _, fragment := range r.Paths {
		if strings.Contains(path, strings.ToLower(fragment)) {
			return true
		}
	}

	for _, n := range r.Names {
		n = strings.ToLower(n)

		if name == n {
			return true
		}

		// .env.local, .env.production, .env.whatever — one rule rather than a
		// list that is always one variant out of date.
		if n == ".env" && strings.HasPrefix(name, ".env") {
			return true
		}
	}

	for _, e := range r.Extensions {
		if ext == strings.ToLower(e) {
			return true
		}
	}

	return false
}

// Leads is where a path really goes, every link on the way followed.
func Leads(path string) string {
	real, _ := ledTo(path)

	return real
}
