/*
Package recipes is how the assistant uses a program that works from the
command line: declared, never coded.

A recipe is a small file that names a program and the few things the
assistant may ask of it (its verbs): resize a picture, save a document as a
PDF. Each verb says which values it takes and of what kind, the exact
arguments the program is started with, and the words a person is asked in.
So a new program needs a recipe and a test, never a new release, and what a
person says yes to is the whole of what can happen.

What a recipe cannot do is decided here, when it is read, and not left to
whoever wrote it:

  - the program is started by its name with a list of arguments, never
    through a shell;
  - a value is a file with one of the endings listed, a whole number
    between two limits that are not negative, or one word of a fixed list.
    There is no free text, so no value can be read as an option;
  - the program never sees a place of the person's. Every file is brought
    into a scratch folder under a name chosen here (Bring), the program
    works there, and what it made is taken out afterwards (Take) to a name
    that must be new. A file name with a line break, a wildcard or a
    percent sign in it therefore never reaches a program that would read
    something into it, and a program that overwrites without asking has
    nothing of the person's to overwrite;
  - the only variables a recipe sets begin with PNSA_;
  - nothing is changed in place: a verb reads, or it makes a new file.

What this package cannot know is what a program does with the arguments a
recipe fixes, or with what is inside a file. So two things are owed by
whoever carries a plan out: the program runs shut in (no network, nothing
of the person's within reach but the scratch folder), and a recipe that did
not come with the program is shown whole, program and arguments, before it
is ever used. Parse refuses what it can tell by looking (a shell or an
interpreter as the program, a fixed argument that names a place outside the
scratch folder or an address), and that is a help, not the fence.

A program that picks how to read a file by what is in it, whatever its
name says, is told the kind in so many words where it can be
({input:kind} is the ending that was checked): a drawing with instructions
in it, named photo.png, is then read as a PNG and refused.

Plan turns a verb and its values into that list of steps. Nothing in this
package starts a program, reads a file or looks at the disk: whoever carries
a plan out makes the scratch folder, brings, runs, and takes, and must
refuse to take over a file that exists.
*/
package recipes

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Format is the only shape of recipe this program reads.
const Format = 1

// MostBytes is the largest recipe file that is read at all.
const MostBytes = 64 << 10

// The limits a recipe is held to.
const (
	mostCommands = 4
	mostVerbs    = 24
	mostParams   = 8
	mostArgs     = 64
	mostArgBytes = 4096
	mostEndings  = 40
	mostChoices  = 40
	mostFolders  = 4
	mostSeconds  = 900
	mostWords    = 200
	mostNumber   = 1_000_000_000

	// mostPlace and mostName are the longest path and the longest single
	// name in it, in bytes.
	mostPlace = 4096
	mostName  = 255
)

// Class is what a verb does to the person's files.
type Class string

const (
	// Read tells something about a file and writes nothing.
	Read Class = "read"

	// Export makes a new file from one that exists.
	Export Class = "export"
)

// Kind is what a value is.
type Kind string

const (
	// File is a file that exists and is only read.
	File Kind = "file"

	// NewFile is where the result goes: a name nothing has yet.
	NewFile Kind = "new-file"

	// Int is a whole number between Min and Max.
	Int Kind = "int"

	// Choice is one word of Values.
	Choice Kind = "choice"
)

// Words is one sentence in the two languages of the pages.
type Words struct {
	EN string `json:"en"`
	BG string `json:"bg"`
}

// Param is one value a verb takes.
type Param struct {
	Name string `json:"name"`
	Kind Kind   `json:"kind"`

	// Ext is the file endings taken, lower case, without the dot.
	Ext []string `json:"ext,omitempty"`

	// Min and Max hold a number.
	Min *int `json:"min,omitempty"`
	Max *int `json:"max,omitempty"`

	// Values is the words a choice may be.
	Values []string `json:"values,omitempty"`

	/*
	 * LeftAt is where, inside the scratch folder, the program leaves this
	 * new file when it chooses the name itself (LibreOffice names a
	 * converted file after its source).
	 */
	LeftAt string `json:"left_at,omitempty"`
}

// Verb is one thing a program can be asked to do.
type Verb struct {
	ID      string            `json:"id"`
	Class   Class             `json:"class"`
	Says    Words             `json:"says"`
	Params  []Param           `json:"params"`
	Env     map[string]string `json:"env,omitempty"`
	Folders []string          `json:"folders,omitempty"`
	Args    []string          `json:"args"`

	// Seconds is the longest the program may take.
	Seconds int `json:"seconds"`
}

// Recipe is one program and what may be asked of it.
type Recipe struct {
	Format int    `json:"format"`
	ID     string `json:"id"`
	Name   string `json:"name"`

	// Commands is the names the program goes by, the first found is used.
	Commands []string `json:"commands"`

	// From is the oldest version the recipe was written for.
	From string `json:"from,omitempty"`

	// Needs is what the program must be given by the place it is started
	// in, in words of a closed list (OwnTmp).
	Needs []string `json:"needs,omitempty"`

	Verbs []Verb `json:"verbs"`
}

/*
 * OwnTmp is the need of a program that makes a socket in the temporary
 * folder of everybody (/tmp) to talk to its own helpers, wherever it is
 * told its temporary files go: it is started only where it can be shown a
 * temporary folder of its own in that place.
 */
const OwnTmp = "own-tmp"

// Bring is a file of the person's and the name it has in the scratch folder.
type Bring struct {
	From string
	As   string
}

// Take is a file the program made and the new name it is to have.
type Take struct {
	Made string
	To   string
}

// Plan is everything that happens when a verb is carried out.
type Plan struct {
	Recipe string
	Verb   string
	Class  Class

	// Commands is the names to look the program up by, in order.
	Commands []string

	// Needs is what the program must be given where it is started.
	Needs []string

	Args []string

	// Env is the variables to add, as NAME=value, in order of name.
	Env []string

	// Folders is the folders to make in the scratch folder first.
	Folders []string

	Brings []Bring
	Takes  []Take

	Seconds int

	// Says is what a person is asked, with the real places in it.
	Says Words
}

/*
 * Refusal is why a plan was not made, as a key a page can say in its own
 * language and as English.
 */
type Refusal struct {
	Key  string
	Args map[string]string
	text string
}

func (r *Refusal) Error() string { return r.text }

// RefusalKeys is every key a Refusal can carry.
func RefusalKeys() []string {
	return []string{"verb", "unknown", "missing", "number", "range", "choice", "place", "kind", "same", "scratch"}
}

func refuse(key, name, format string, a ...any) *Refusal {
	r := &Refusal{Key: key, Args: map[string]string{}, text: fmt.Sprintf(format, a...)}
	if name != "" {
		r.Args["name"] = name
	}

	return r
}

var (
	recipeID  = regexp.MustCompile(`^[a-z][a-z0-9-]{1,30}$`)
	verbID    = regexp.MustCompile(`^[a-z][a-z0-9_]{1,30}$`)
	paramName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,20}$`)
	field     = regexp.MustCompile(`^[a-z_]+$`)
	holder    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,20}(:kind)?$`)
	command   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,40}$`)
	ending    = regexp.MustCompile(`^[a-z0-9]{1,8}$`)
	choice    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,40}$`)
	variable  = regexp.MustCompile(`^PNSA_[A-Z0-9_]{1,40}$`)
	folder    = regexp.MustCompile(`^[a-z][a-z0-9-]{0,20}$`)
	leftAt    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,40}(/[a-z0-9][a-z0-9._-]{0,40})?$`)
	version   = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,6}){0,3}$`)
	leading   = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,9})*`)
	epoch     = regexp.MustCompile(`^[0-9]+:`)
	whole     = regexp.MustCompile(`^-?[0-9]{1,10}$`)
	trailing  = regexp.MustCompile(`[0-9.]+$`)

	// inScratch is the scratch folder (marked, see fixedInside) and a path
	// inside it; besideScratch is the scratch folder with more of a name
	// written straight after it.
	inScratch     = regexp.MustCompile(`\x01(/[A-Za-z0-9._-]+)*`)
	besideScratch = regexp.MustCompile(`\x01[^/]`)
)

// scratchOK is the letters a scratch folder may be written in: nothing a
// program reads more into than a name.
var scratchOK = func() *regexp.Regexp {
	if runtime.GOOS == "windows" {
		return regexp.MustCompile(`^[A-Za-z]:\\[A-Za-z0-9._~\\-]+$`)
	}

	return regexp.MustCompile(`^/[A-Za-z0-9._~/-]+$`)
}()

/*
 * notPrograms is what a recipe may not name as its program: whatever runs
 * what it is handed (a shell, an interpreter, a program that starts
 * another), reaches the network, or removes. A recipe is for a program
 * that works on a file. The list helps and is not the fence: see the
 * package comment.
 */
var notPrograms = map[string]bool{
	"sh": true, "bash": true, "dash": true, "zsh": true, "fish": true, "ksh": true, "csh": true, "tcsh": true,
	"busybox": true, "env": true, "sudo": true, "su": true, "doas": true, "pkexec": true, "xargs": true,
	"find": true, "nice": true, "nohup": true, "timeout": true, "setsid": true, "stdbuf": true, "watch": true,
	"python": true, "perl": true, "ruby": true, "node": true, "nodejs": true, "deno": true, "bun": true,
	"php": true, "lua": true, "awk": true, "gawk": true, "mawk": true, "sed": true, "tclsh": true, "wish": true,
	"make": true, "git": true, "ssh": true, "scp": true, "curl": true, "wget": true, "nc": true, "rm": true,
	"dd": true, "osascript": true, "cmd": true, "powershell": true, "pwsh": true, "wscript": true,
	"cscript": true, "mshta": true, "rundll": true, "regsvr": true, "start": true, "flatpak": true, "snap": true,
	"docker": true, "podman": true, "systemd-run": true, "gtk-launch": true, "xdg-open": true,
}

// notProgram is whether a command is one of notPrograms, whatever version
// its name ends in, or a script Windows would hand to an interpreter.
func notProgram(name string) bool {
	low := strings.ToLower(name)

	for _, script := range []string{".bat", ".cmd", ".ps1", ".vbs", ".js", ".sh", ".py", ".pl", ".rb"} {
		if strings.HasSuffix(low, script) {
			return true
		}
	}

	low = strings.TrimSuffix(low, ".exe")

	return notPrograms[low] || notPrograms[trailing.ReplaceAllString(low, "")]
}

// device is a name Windows keeps for a device, whatever ending it is given.
func device(name string) bool {
	stem, _, _ := strings.Cut(strings.ToLower(name), ".")

	switch stem {
	case "con", "prn", "aux", "nul":
		return true
	}

	return len(stem) == 4 && (strings.HasPrefix(stem, "com") || strings.HasPrefix(stem, "lpt")) && stem[3] >= '0' && stem[3] <= '9'
}

// scratchName is the one name a recipe uses that is not a value of its own.
const scratchName = "scratch"

// Parse reads one recipe and refuses it whole when anything in it is not
// as the package says.
func Parse(data []byte) (Recipe, error) {
	var r Recipe

	if len(data) > MostBytes {
		return r, fmt.Errorf("a recipe is at most %d bytes, this one has %d", MostBytes, len(data))
	}

	if err := plainKeys(data); err != nil {
		return r, fmt.Errorf("the recipe cannot be read: %w", err)
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&r); err != nil {
		return Recipe{}, fmt.Errorf("the recipe cannot be read: %w", err)
	}

	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Recipe{}, errors.New("something follows the recipe in its file")
	}

	if err := r.check(); err != nil {
		return Recipe{}, fmt.Errorf("recipe %q: %w", r.ID, err)
	}

	return r, nil
}

/*
 * plainKeys refuses a file that says one thing twice, or names a field in
 * other letters than its own: Go would read "COMMANDS", or "args" written
 * with a long s, as the field, and keep the last of two, and another
 * reader of the same file would see another recipe.
 */
func plainKeys(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))

	var walk func(depth int, variables bool) error

	walk = func(depth int, variables bool) error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}

		delim, ok := tok.(json.Delim)
		if !ok {
			return nil
		}

		if depth > 8 {
			return errors.New("too deep")
		}

		seen := map[string]bool{}

		for dec.More() {
			name := ""

			if delim == '{' {
				key, err := dec.Token()
				if err != nil {
					return err
				}

				name, _ = key.(string)
				if seen[strings.ToLower(name)] {
					return fmt.Errorf("%q is given twice", name)
				}

				seen[strings.ToLower(name)] = true

				// The names of variables are held to their own shape later.
				if !variables && !field.MatchString(name) {
					return fmt.Errorf("%q is not a field of a recipe", name)
				}
			}

			if err := walk(depth+1, delim == '{' && name == "env"); err != nil {
				return err
			}
		}

		_, err = dec.Token()

		return err
	}

	return walk(0, false)
}

func (r Recipe) check() error {
	if r.Format != Format {
		return fmt.Errorf("format %d is not one this program reads (it reads %d)", r.Format, Format)
	}

	if !recipeID.MatchString(r.ID) {
		return errors.New("the id is lower case letters, digits and hyphens")
	}

	if err := plainWords(r.Name, 60); err != nil {
		return fmt.Errorf("the name: %w", err)
	}

	if r.From != "" && !version.MatchString(r.From) {
		return fmt.Errorf("the version %q is not numbers with dots", r.From)
	}

	if len(r.Commands) == 0 || len(r.Commands) > mostCommands {
		return fmt.Errorf("one to %d commands", mostCommands)
	}

	if err := each("command", r.Commands, command); err != nil {
		return err
	}

	for _, c := range r.Commands {
		if notProgram(c) || device(c) {
			return fmt.Errorf("%q runs what it is handed, or is no program to work on a file with: a recipe cannot name it", c)
		}
	}

	needs := map[string]bool{}

	for _, n := range r.Needs {
		if n != OwnTmp {
			return fmt.Errorf("%q is not something a program can be given", n)
		}

		if needs[n] {
			return fmt.Errorf("the need %q is given twice", n)
		}

		needs[n] = true
	}

	if len(r.Verbs) == 0 || len(r.Verbs) > mostVerbs {
		return fmt.Errorf("one to %d verbs", mostVerbs)
	}

	seen := map[string]bool{}

	for _, v := range r.Verbs {
		if !verbID.MatchString(v.ID) {
			return fmt.Errorf("the verb id %q is lower case letters, digits and underscores", v.ID)
		}

		if seen[v.ID] {
			return fmt.Errorf("the verb %q is given twice", v.ID)
		}

		seen[v.ID] = true

		if err := v.check(); err != nil {
			return fmt.Errorf("verb %q: %w", v.ID, err)
		}
	}

	return nil
}

// each holds every word of a list to a shape, once.
func each(what string, list []string, shape *regexp.Regexp) error {
	seen := map[string]bool{}

	for _, w := range list {
		if !shape.MatchString(w) {
			return fmt.Errorf("the %s %q is not a plain name", what, w)
		}

		if seen[w] {
			return fmt.Errorf("the %s %q is given twice", what, w)
		}

		seen[w] = true
	}

	return nil
}

// plainWords is text a person reads on one line.
func plainWords(s string, most int) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("is empty")
	}

	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > most {
		return fmt.Errorf("is longer than %d characters or not text", most)
	}

	for _, c := range s {
		if unseen(c) {
			return errors.New("has a character nobody would see")
		}

		if c == '\u2013' || c == '\u2014' {
			return errors.New("has a dash; use a comma or a full stop")
		}
	}

	return nil
}

/*
 * unseen is a character that changes what a line looks like without being
 * seen: control and format characters, line breaks, every space but the
 * plain one, blanks that are letters by name only, characters nobody has
 * given a meaning to.
 */
func unseen(c rune) bool {
	return c == utf8.RuneError || c == '\u2800' || !unicode.IsPrint(c) ||
		unicode.In(c, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

func (v Verb) check() error {
	if v.Class != Read && v.Class != Export {
		return fmt.Errorf("the class %q is not one a recipe may have: a verb reads or makes a new file", v.Class)
	}

	if v.Seconds < 1 || v.Seconds > mostSeconds {
		return fmt.Errorf("the time limit is 1 to %d seconds", mostSeconds)
	}

	if len(v.Params) == 0 || len(v.Params) > mostParams {
		return fmt.Errorf("one to %d values", mostParams)
	}

	if len(v.Folders) > mostFolders {
		return fmt.Errorf("at most %d folders", mostFolders)
	}

	if err := each("folder", v.Folders, folder); err != nil {
		return err
	}

	for _, f := range v.Folders {
		if device(f) {
			return fmt.Errorf("the folder %q is the name of a device", f)
		}
	}

	kinds := map[string]Kind{}
	writes := 0

	for _, p := range v.Params {
		if !paramName.MatchString(p.Name) || p.Name == scratchName {
			return fmt.Errorf("the value name %q cannot be used", p.Name)
		}

		if _, twice := kinds[p.Name]; twice {
			return fmt.Errorf("the value %q is given twice", p.Name)
		}

		if err := p.check(v.Folders); err != nil {
			return fmt.Errorf("value %q: %w", p.Name, err)
		}

		kinds[p.Name] = p.Kind

		if p.Kind == NewFile {
			writes++
		}
	}

	if err := v.leftApart(); err != nil {
		return err
	}

	if v.Class == Read && writes > 0 {
		return errors.New("a verb that reads makes no file")
	}

	if v.Class == Export && writes == 0 {
		return errors.New("a verb that makes a file says where")
	}

	used, err := v.checkArgs(kinds)
	if err != nil {
		return err
	}

	for _, p := range v.Params {
		if !used[p.Name] && p.LeftAt == "" {
			return fmt.Errorf("the value %q is asked for and never used", p.Name)
		}
	}

	return v.checkSays(kinds)
}

// checkArgs reads every argument and variable, and says which values they use.
func (v Verb) checkArgs(kinds map[string]Kind) (map[string]bool, error) {
	if len(v.Args) == 0 || len(v.Args) > mostArgs {
		return nil, fmt.Errorf("one to %d arguments", mostArgs)
	}

	used := map[string]bool{}

	texts := append([]string(nil), v.Args...)

	for name, value := range v.Env {
		if !variable.MatchString(name) {
			return nil, fmt.Errorf("the variable %q does not begin with PNSA_", name)
		}

		texts = append(texts, value)
	}

	for _, text := range texts {
		if len(text) > mostArgBytes || !utf8.ValidString(text) {
			return nil, fmt.Errorf("an argument is longer than %d bytes or not text", mostArgBytes)
		}

		for _, c := range text {
			if c != '\n' && c != '\t' && unseen(c) {
				return nil, errors.New("an argument has a character nobody would see")
			}
		}

		holders, err := named(text)
		if err != nil {
			return nil, err
		}

		for _, h := range holders {
			n, _, itsKind := strings.Cut(h, ":")

			kind, ok := kinds[n]
			if !ok && n != scratchName {
				return nil, fmt.Errorf("an argument names the value %q, which the verb does not take", n)
			}

			if itsKind && kind != File && kind != NewFile {
				return nil, fmt.Errorf("%q has no kind: it is not a file", n)
			}

			used[n] = true
		}

		if err := fixedInside(text); err != nil {
			return nil, err
		}
	}

	return used, nil
}

/*
 * fixedInside refuses an argument whose fixed part names a place outside
 * the scratch folder, a way up out of it, or an address. A place can be
 * glued to anything (an option, an at sign), so the rule is about the
 * strokes themselves: a slash belongs to the scratch folder's own path or
 * stands between two spaces (a division in a script); a backslash only
 * writes a line break or a tab; there is no tilde; and the scratch folder
 * is followed by a slash or by nothing, never by more of a name.
 */
func fixedInside(text string) error {
	const mark = "\x01" // no argument has one: unseen characters are refused

	fixed := strings.ReplaceAll(text, "file://{"+scratchName+"}", mark)
	fixed = strings.ReplaceAll(fixed, "{"+scratchName+"}", mark)
	fixed = blanked(fixed)

	switch {
	case strings.Contains(fixed, "://"):
		return fmt.Errorf("the argument %q names an address", clip(text))
	case strings.Contains(fixed, ".."):
		return fmt.Errorf("the argument %q has a way up in it", clip(text))
	}

	away := fmt.Errorf("the argument %q names a place outside the scratch folder", clip(text))

	if besideScratch.MatchString(fixed) {
		return away
	}

	fixed = inScratch.ReplaceAllString(fixed, "S")

	for i := 0; i < len(fixed); i++ {
		switch fixed[i] {
		case '~':
			return away
		case '/':
			if i == 0 || i == len(fixed)-1 || !blank(fixed[i-1]) || !blank(fixed[i+1]) {
				return away
			}
		case '\\':
			writes := i+1 < len(fixed) && (fixed[i+1] == 'n' || fixed[i+1] == 't')
			if !writes || (i+2 < len(fixed) && wordy(fixed[i+2])) {
				return away
			}
		}
	}

	return nil
}

func blank(c byte) bool { return c == ' ' || c == '\n' || c == '\t' }

func wordy(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '\\' || c == '/' || c == '_'
}

// blanked is a text with every name in braces replaced by one letter.
func blanked(text string) string {
	var b strings.Builder

	for rest := text; ; {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			b.WriteString(rest)

			return b.String()
		}

		end := strings.IndexByte(rest[open:], '}')
		if end < 0 {
			b.WriteString(rest)

			return b.String()
		}

		b.WriteString(rest[:open])
		b.WriteString("V")
		rest = rest[open+end+1:]
	}
}

// checkSays holds the words a person is asked in to the values there are,
// and to naming every one of them.
func (v Verb) checkSays(kinds map[string]Kind) error {
	for _, words := range []string{v.Says.EN, v.Says.BG} {
		if err := plainWords(words, mostWords); err != nil {
			return fmt.Errorf("the words a person is asked in: %w", err)
		}

		names, err := named(words)
		if err != nil {
			return err
		}

		said := map[string]bool{}

		for _, n := range names {
			if _, ok := kinds[n]; !ok {
				return fmt.Errorf("the words name the value %q, which the verb does not take", n)
			}

			said[n] = true
		}

		// Every value decides something, so every value is said; and the
		// only places in the sentence are the ones the person gave.
		for name := range kinds {
			if !said[name] {
				return fmt.Errorf("the words do not say the value %q", name)
			}
		}

		if strings.ContainsAny(blanked(words), `/\`) {
			return errors.New("the words have a place of their own in them")
		}
	}

	return nil
}

/*
 * leftApart keeps a file the program names itself away from the names
 * chosen here (in-..., out-...) and from another such file.
 */
func (v Verb) leftApart() error {
	left := map[string]bool{}

	for _, p := range v.Params {
		if p.LeftAt == "" {
			continue
		}

		if left[p.LeftAt] {
			return fmt.Errorf("two files are both left at %q", p.LeftAt)
		}

		left[p.LeftAt] = true

		if !strings.Contains(p.LeftAt, "/") && (strings.HasPrefix(p.LeftAt, "in-") || strings.HasPrefix(p.LeftAt, "out-")) {
			return fmt.Errorf("%q is a name kept for the files brought in and taken out", p.LeftAt)
		}
	}

	return nil
}

func (p Param) check(folders []string) error {
	switch p.Kind {
	case File, NewFile:
		if p.Min != nil || p.Max != nil || p.Values != nil {
			return errors.New("a file has endings and nothing else")
		}

		if len(p.Ext) == 0 || len(p.Ext) > mostEndings {
			return fmt.Errorf("one to %d file endings", mostEndings)
		}

		if err := each("file ending", p.Ext, ending); err != nil {
			return err
		}

		return p.checkLeftAt(folders)
	case Int:
		if p.Ext != nil || p.Values != nil || p.LeftAt != "" {
			return errors.New("a number has limits and nothing else")
		}

		if p.Min == nil || p.Max == nil || *p.Min < 0 || *p.Max < *p.Min || *p.Max > mostNumber {
			return fmt.Errorf("a number has two limits, from 0 to %d", mostNumber)
		}

		return nil
	case Choice:
		if p.Ext != nil || p.Min != nil || p.Max != nil || p.LeftAt != "" {
			return errors.New("a choice has its words and nothing else")
		}

		if len(p.Values) == 0 || len(p.Values) > mostChoices {
			return fmt.Errorf("one to %d words to choose from", mostChoices)
		}

		return each("choice", p.Values, choice)
	}

	return fmt.Errorf("the kind %q is not one a value may be", p.Kind)
}

func (p Param) checkLeftAt(folders []string) error {
	if p.LeftAt == "" {
		return nil
	}

	if p.Kind != NewFile {
		return errors.New("only a new file is left somewhere")
	}

	if !leftAt.MatchString(p.LeftAt) {
		return fmt.Errorf("%q is not a place inside the scratch folder", p.LeftAt)
	}

	for _, part := range strings.Split(p.LeftAt, "/") {
		if device(part) {
			return fmt.Errorf("%q is the name of a device", part)
		}
	}

	if len(p.Ext) != 1 || !strings.HasSuffix(p.LeftAt, "."+p.Ext[0]) {
		return errors.New("a file the program names itself has one ending, the one it is left with")
	}

	if dir, _, inside := strings.Cut(p.LeftAt, "/"); inside {
		for _, f := range folders {
			if f == dir {
				return nil
			}
		}

		return fmt.Errorf("the folder %q is not one the verb makes", dir)
	}

	return nil
}

/*
 * named is the names in braces of a text, in order ("input", or
 * "input:kind" for the ending of a file); a brace that does not close
 * around a name is a mistake, there is no way to write a plain one.
 */
func named(text string) ([]string, error) {
	var names []string

	for rest := text; ; {
		open := strings.IndexAny(rest, "{}")
		if open < 0 {
			return names, nil
		}

		if rest[open] == '}' {
			return nil, fmt.Errorf("a closing brace stands alone in %q", clip(text))
		}

		end := strings.IndexAny(rest[open+1:], "{}")
		if end < 0 || rest[open+1+end] == '{' {
			return nil, fmt.Errorf("a brace is left open in %q", clip(text))
		}

		name := rest[open+1 : open+1+end]
		if !holder.MatchString(name) {
			return nil, fmt.Errorf("%q in braces is not the name of a value", clip(name))
		}

		names = append(names, name)
		rest = rest[open+end+2:]
	}
}

func clip(s string) string {
	if utf8.RuneCountInString(s) <= 60 {
		return s
	}

	return string([]rune(s)[:60]) + "..."
}

// filled puts the values into a text that named has already read.
func filled(text string, with map[string]string) string {
	var b strings.Builder

	for rest := text; ; {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			b.WriteString(rest)

			return b.String()
		}

		end := strings.IndexByte(rest[open:], '}')
		b.WriteString(rest[:open])
		b.WriteString(with[rest[open+1:open+end]])
		rest = rest[open+end+1:]
	}
}

// verb finds a verb by its id.
func (r Recipe) verb(id string) (Verb, bool) {
	for _, v := range r.Verbs {
		if v.ID == id {
			return v, true
		}
	}

	return Verb{}, false
}

/*
 * Plan is what carrying out a verb with these values comes to. Scratch is
 * a folder nobody else uses, given whole; it need not exist yet. Nothing
 * is looked at on the disk: that a file to read is there, and that the
 * name of a new one is free, is for whoever carries the plan out to see at
 * the moment it brings and takes.
 */
func (r Recipe) Plan(verbID string, given map[string]json.RawMessage, scratch string) (Plan, error) {
	// A recipe put together by hand, and not read by Parse, is held to
	// the same rules before anything is made of it.
	if err := r.check(); err != nil {
		return Plan{}, fmt.Errorf("recipe %q: %w", r.ID, err)
	}

	v, ok := r.verb(verbID)
	if !ok {
		return Plan{}, refuse("verb", verbID, "%s has no %q", r.Name, verbID)
	}

	if !filepath.IsAbs(scratch) || filepath.Clean(scratch) != scratch || filepath.Dir(scratch) == scratch ||
		len(scratch) > mostPlace/2 || !scratchOK.MatchString(scratch) {
		return Plan{}, refuse("scratch", "", "the scratch folder %q cannot be used", scratch)
	}

	known := map[string]bool{}
	for _, p := range v.Params {
		known[p.Name] = true
	}

	for name := range given {
		if !known[name] {
			return Plan{}, refuse("unknown", name, "%q of %s takes no %q", verbID, r.Name, name)
		}
	}

	plan := Plan{
		Recipe: r.ID, Verb: v.ID, Class: v.Class, Seconds: v.Seconds,
		Commands: append([]string(nil), r.Commands...),
		Needs:    append([]string(nil), r.Needs...),
	}

	inside := map[string]string{scratchName: scratch}  // what the program is told
	en, bg := map[string]string{}, map[string]string{} // what the person is told

	for _, p := range v.Params {
		raw, ok := given[p.Name]
		if !ok {
			return Plan{}, refuse("missing", p.Name, "%q of %s needs %q", verbID, r.Name, p.Name)
		}

		value, err := p.read(raw)
		if err != nil {
			return Plan{}, err
		}

		en[p.Name], bg[p.Name] = value, value
		inside[p.Name] = value

		if p.Kind != File && p.Kind != NewFile {
			continue
		}

		// A place stands in quotation marks, so that where it begins and
		// ends is not for the words inside it to say.
		en[p.Name], bg[p.Name] = `"`+value+`"`, "\u201e"+value+"\u201c"

		ext := endingOf(value)
		inside[p.Name+":kind"] = ext

		switch p.Kind {
		case File:
			as := filepath.Join(scratch, "in-"+p.Name+"."+ext)
			plan.Brings = append(plan.Brings, Bring{From: value, As: as})
			inside[p.Name] = as
		case NewFile:
			made := filepath.Join(scratch, "out-"+p.Name+"."+ext)
			if p.LeftAt != "" {
				made = filepath.Join(scratch, filepath.FromSlash(p.LeftAt))
			}

			plan.Takes = append(plan.Takes, Take{Made: made, To: value})
			inside[p.Name] = made
		}
	}

	if err := plan.apart(); err != nil {
		return Plan{}, err
	}

	for _, a := range v.Args {
		plan.Args = append(plan.Args, filled(a, inside))
	}

	for name, value := range v.Env {
		plan.Env = append(plan.Env, name+"="+filled(value, inside))
	}

	sort.Strings(plan.Env)

	for _, f := range v.Folders {
		plan.Folders = append(plan.Folders, filepath.Join(scratch, f))
	}

	plan.Says = Words{EN: filled(v.Says.EN, en), BG: filled(v.Says.BG, bg)}

	return plan, nil
}

// apart refuses a plan that would write a file it also reads, or one file twice.
func (p Plan) apart() error {
	for i, t := range p.Takes {
		for _, b := range p.Brings {
			if b.From == t.To {
				return refuse("same", "", "the new file %q is a file that is read", t.To)
			}
		}

		for _, other := range p.Takes[:i] {
			if other.To == t.To {
				return refuse("same", "", "two new files are both to be %q", t.To)
			}
		}
	}

	return nil
}

// read is the value as the program or the person is told it, or why not.
func (p Param) read(raw json.RawMessage) (string, error) {
	switch p.Kind {
	case Int:
		text := strings.TrimSpace(string(raw))
		if !whole.MatchString(text) {
			return "", refuse("number", p.Name, "%q is a whole number", p.Name)
		}

		n, err := strconv.Atoi(text)
		if err != nil || n < *p.Min || n > *p.Max {
			return "", &Refusal{
				Key:  "range",
				Args: map[string]string{"name": p.Name, "min": strconv.Itoa(*p.Min), "max": strconv.Itoa(*p.Max)},
				text: fmt.Sprintf("%q is from %d to %d", p.Name, *p.Min, *p.Max),
			}
		}

		return strconv.Itoa(n), nil
	case Choice:
		var word string
		if err := json.Unmarshal(raw, &word); err == nil {
			for _, v := range p.Values {
				if v == word {
					return word, nil
				}
			}
		}

		return "", &Refusal{
			Key:  "choice",
			Args: map[string]string{"name": p.Name, "values": strings.Join(p.Values, ", ")},
			text: fmt.Sprintf("%q is one of: %s", p.Name, strings.Join(p.Values, ", ")),
		}
	}

	var place string
	if err := json.Unmarshal(raw, &place); err != nil || !wholePlace(place) {
		return "", refuse("place", p.Name, "%q is the whole path of a file, written plainly", p.Name)
	}

	ext := endingOf(place)
	for _, e := range p.Ext {
		if e == ext {
			return place, nil
		}
	}

	return "", &Refusal{
		Key:  "kind",
		Args: map[string]string{"name": p.Name, "ext": strings.Join(p.Ext, ", ")},
		text: fmt.Sprintf("%q is a file ending in one of: %s", p.Name, strings.Join(p.Ext, ", ")),
	}
}

/*
 * endingOf is the ending of a file name in lower case, by the plain
 * letters only: an ending written with a letter that merely looks or folds
 * like one (the Kelvin sign for k) is not that ending.
 */
func endingOf(place string) string {
	ext := []byte(strings.TrimPrefix(filepath.Ext(place), "."))

	for i, c := range ext {
		if c >= 'A' && c <= 'Z' {
			ext[i] = c + 'a' - 'A'
		}
	}

	return string(ext)
}

/*
 * wholePlace is a path given from the root, with no way round in it,
 * nothing in it that a person reading it on a card would not see, and of a
 * length a card can show.
 */
func wholePlace(place string) bool {
	if !utf8.ValidString(place) || len(place) > mostPlace || !filepath.IsAbs(place) || filepath.Clean(place) != place {
		return false
	}

	// A quotation mark would end, on the card, the quotation the place
	// stands in.
	for _, c := range place {
		if unseen(c) || strings.ContainsRune("\"\u201e\u201c\u201d\u201f\u00ab\u00bb", c) {
			return false
		}
	}

	for _, name := range strings.FieldsFunc(place, func(c rune) bool { return c == '/' || c == '\\' }) {
		if len(name) > mostName {
			return false
		}
	}

	return runtime.GOOS != "windows" || onADrive(place)
}

/*
 * onADrive is whether a Windows path is a file on a drive of this
 * computer and nothing else: not another computer's share (opening one
 * hands that computer the person's sign-in), not a device or a pipe, not a
 * second stream of a file (name.exe:x.png ends in .png and is not a
 * picture), not a name Windows keeps for a device.
 */
func onADrive(place string) bool {
	if len(place) < 4 || place[1] != ':' || place[2] != '\\' ||
		!(place[0] >= 'A' && place[0] <= 'Z' || place[0] >= 'a' && place[0] <= 'z') {
		return false
	}

	rest := place[3:]
	if strings.ContainsAny(rest, `:/*?"<>|`) {
		return false
	}

	for _, name := range strings.Split(rest, `\`) {
		if name == "" || device(name) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
			return false
		}
	}

	return true
}

/*
 * Fits is whether a program of this version is one the recipe was written
 * for. A version that cannot be read fits: the recipe is still asked for
 * on a card, and a program that does not understand it fails there.
 */
func (r Recipe) Fits(have string) bool {
	if r.From == "" {
		return true
	}

	got := leading.FindString(epoch.ReplaceAllString(strings.TrimSpace(have), ""))
	if got == "" {
		return true
	}

	want, has := strings.Split(r.From, "."), strings.Split(got, ".")

	for i, w := range want {
		h := "0"
		if i < len(has) {
			h = has[i]
		}

		wn, _ := strconv.Atoi(w)
		hn, _ := strconv.Atoi(h)

		if hn != wn {
			return hn > wn
		}
	}

	return true
}

// Found is a recipe and the program on this computer it would start.
type Found struct {
	Recipe  Recipe
	Command string
	Program string
	Version string
}

/*
 * Match is the recipes whose program is here. Look says where a command is
 * and, when it can, in which version (the number alone, as the inventory
 * keeps it). Of a recipe's commands the first that is here in a version
 * the recipe fits is taken; of two recipes with one id, the first.
 */
func Match(all []Recipe, look func(command string) (program, version string, ok bool)) []Found {
	var found []Found

	taken := map[string]bool{}

	for _, r := range all {
		if taken[r.ID] {
			continue
		}

		for _, c := range r.Commands {
			program, version, ok := look(c)
			if !ok || !r.Fits(version) {
				continue
			}

			taken[r.ID] = true
			found = append(found, Found{Recipe: r, Command: c, Program: program, Version: version})

			break
		}
	}

	return found
}

//go:embed builtin/*.json
var builtin embed.FS

/*
 * Builtin is the recipes that come with the program, in order of id, read
 * anew each time so that nobody's change reaches the next reader. Each was
 * carried out with the real program before it was put here (real_test.go).
 */
func Builtin() ([]Recipe, error) {
	files, err := builtin.ReadDir("builtin")
	if err != nil {
		return nil, err
	}

	var all []Recipe

	for _, f := range files {
		data, err := builtin.ReadFile("builtin/" + f.Name())
		if err != nil {
			return nil, err
		}

		r, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name(), err)
		}

		if r.ID+".json" != f.Name() {
			return nil, fmt.Errorf("%s holds the recipe %q", f.Name(), r.ID)
		}

		all = append(all, r)
	}

	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })

	return all, nil
}
