package tools

import (
	"regexp"
	"strings"
)

/*
 * Installs is why a command puts a program on this computer or takes one off
 * it, or empty.
 *
 * The Permissions screen says installing is asked every time, whatever was
 * allowed. The assistant's own installing tools always were; since 2.0.3 so
 * is a command that does the same: a package manager, a language's own
 * installer when it installs for the whole account (npm -g, pip outside a
 * project's environment), and a script fetched and handed to a shell.
 *
 * What a project needs, in the project's folder (npm install, composer
 * install, pip of a virtual environment), is not a program installed. An
 * installer that is a program of its own cannot be told from any other
 * program: said in the known limits.
 *
 * Read generously, like Destructive: a question too many costs one press.
 */
func Installs(argv []string) string { return installs(argv, false, false, 0, budgetFor(argv)) }

// installs is Installs of what a command line runs. text is commandsIn's, and
// own is a line that has entered a project's own environment.
func installs(argv []string, text, own bool, depth int, left *budget) string {
	if len(argv) == 0 {
		return ""
	}

	if depth > mostDeep || !left.command(argv) {
		return Unread
	}

	if commands, _, ok := commandsIn(argv, text); ok {
		if fetchedIntoAShell(commands) {
			return "installing software"
		}

		text = text || readsALine(argv)

		for _, command := range commands {
			if entersAnEnvironment(command) {
				own = true

				continue
			}

			if ProgramName(command0(command)) == "deactivate" {
				own = false
			}

			if why := installs(command, text, own, depth+1, left); why != "" {
				return why
			}
		}

		return ""
	}

	// find and fd install through what they run.
	runs, _ := findRuns(argv[1:])

	if program := ProgramName(argv[0]); program != "find" {
		runs = nil

		if h := handsNames(program, argv[1:], text); h != nil {
			runs = h.commands
		}
	}

	for _, command := range runs {
		if why := installs(command, text, own, depth+1, left); why != "" {
			return why
		}
	}

	switch puts, takes := packageVerb(argv, own); {
	case puts:
		return "installing software"
	case takes:
		return "removing software from this machine"
	}

	return ""
}

func command0(argv []string) string {
	if len(argv) == 0 {
		return ""
	}

	return argv[0]
}

// verbs are the words a package manager installs and removes by.
type verbs struct{ puts, takes string }

func (v verbs) of(word string) (puts, takes bool) {
	return word != "" && strings.Contains(" "+v.puts+" ", " "+word+" "),
		word != "" && strings.Contains(" "+v.takes+" ", " "+word+" ")
}

var ordinary = verbs{"install reinstall", "uninstall remove"}

// forTheComputer are the programs whose verb alone says it: whatever they
// install is for the computer or the whole account.
var forTheComputer = map[string]verbs{
	"apt": {"install reinstall", "remove purge autoremove"}, "apt-get": {"install reinstall", "remove purge autoremove"},
	"aptitude": {"install reinstall", "remove purge"},
	"dnf":      {"install reinstall localinstall", "remove erase autoremove"}, "yum": {"install reinstall localinstall", "remove erase autoremove"},
	"dnf5": {"install reinstall localinstall", "remove erase autoremove"}, "microdnf": {"install reinstall", "remove"},
	"zypper": {"install in", "remove rm"}, "apk": {"add", "del"}, "snap": ordinary, "flatpak": ordinary, "brew": ordinary,
	"port": ordinary, "conda": ordinary, "mamba": ordinary, "pip": ordinary, "pipx": ordinary, "gem": ordinary, "cargo": ordinary,
	"go":     {"install", ""},
	"winget": {"install add upgrade update import", "uninstall remove rm"}, "choco": {"install upgrade", "uninstall"},
	"scoop": ordinary, "ollama": {"pull", ""},
	"install-module": {"*", ""}, "install-package": {"*", ""}, "install-script": {"*", ""}, "add-appxpackage": {"*", ""},
	"uninstall-module": {"", "*"}, "uninstall-package": {"", "*"}, "uninstall-script": {"", "*"}, "remove-appxpackage": {"", "*"},
}

// forAProject are the programs that install into the project they stand in,
// unless they are told "global".
var forAProject = map[string]verbs{
	"npm": {"install i in ins add", "uninstall un remove rm r"}, "pnpm": {"install i add", "uninstall un remove rm"},
	"bun": {"install i add", "remove rm"},
}

var (
	pipName    = regexp.MustCompile(`^pip[0-9.]*$`)
	pythonName = regexp.MustCompile(`^(python[0-9.]*|py)$`)

	// inAnEnvironment is a program of a project's own environment: in a
	// folder called env, in one with venv in its name, or in one that
	// virtualenvwrapper keeps.
	inAnEnvironment = regexp.MustCompile(`(?i)(^|[/\\])(\.?env|[^/\\]*venv[^/\\]*|\.?virtualenvs[/\\][^/\\]+)[/\\](bin|scripts)[/\\]`)

	// everywhere is npm's -g, alone or among other letters.
	everywhere = regexp.MustCompile(`^-[A-Za-z]*g[A-Za-z]*$`)
)

// packageVerb is whether a command installs a program or removes one. own is
// said of a line in a project's own environment, whose pip and python are
// that project's.
func packageVerb(argv []string, own bool) (puts, takes bool) {
	program, args := ProgramName(argv[0]), argv[1:]

	// The environment's own by its place, or named with no folder in a line
	// that has entered one; and not told to install somewhere else.
	own = inAnEnvironment.MatchString(argv[0]) || (own && !strings.ContainsAny(argv[0], `/\`))
	own = own && !installsElsewhere(args)

	if pythonName.MatchString(program) {
		module := moduleOf(args)
		if own || len(module) == 0 {
			return false, false
		}

		return packageVerb(module, false)
	}

	if pipName.MatchString(program) {
		if own {
			return false, false
		}

		program = "pip"
	}

	if onlySays(program, args) {
		return false, false
	}

	// has is whether one of the arguments is exactly this, in any case, or
	// this with a value after "=".
	has := func(flags ...string) bool {
		for _, a := range args {
			for _, f := range flags {
				if strings.EqualFold(a, f) || (len(a) > len(f) && strings.EqualFold(a[:len(f)+1], f+"=")) {
					return true
				}
			}
		}

		return false
	}

	// starts is whether one of the arguments begins with this, in any case.
	starts := func(with string) bool {
		for _, a := range args {
			if len(a) >= len(with) && strings.EqualFold(a[:len(with)], with) {
				return true
			}
		}

		return false
	}

	if v, ok := forTheComputer[program]; ok {
		if v.puts == "*" || v.takes == "*" {
			return v.puts == "*", v.takes == "*"
		}

		at := verbAt(program, args, v)
		if at < 0 {
			return false, false
		}

		verb := strings.ToLower(args[at])

		// With nothing named it only lists what could be upgraded.
		if program == "winget" && (verb == "upgrade" || verb == "update") &&
			len(wordsOf(args[at+1:])) == 0 && !has("--all", "-r", "--recurse", "--id", "--name", "--moniker", "--query", "-q") {
			return false, false
		}

		return v.of(verb)
	}

	if v, ok := forAProject[program]; ok {
		global := has("--global") || followed(args, "--location", "global")

		for _, a := range args {
			global = global || everywhere.MatchString(a) || a == "--location=global"
		}

		at := verbAt(program, args, v)
		if !global || at < 0 || has("--global=false") {
			return false, false
		}

		return v.of(strings.ToLower(args[at]))
	}

	letters := lettersOf(args)

	switch program {
	case "yarn", "composer":
		return verbAfter(args, "global", verbs{"add require install", "remove"})
	case "uv", "dotnet":
		return verbAfter(args, "tool", ordinary)
	case "nix":
		return verbAfter(args, "profile", verbs{"install add", "remove"})
	case "nix-env":
		if strings.Contains(letters, "q") || has("--query") {
			return false, false
		}

		return strings.Contains(letters, "i") || has("--install"), strings.Contains(letters, "e") || has("--uninstall")
	case "pacman", "yay", "paru":
		// -S installs; -Ss, -Si, -Sl and -Sg only look, -Sc empties the
		// cache of what was fetched.
		looks := strings.ContainsAny(letters, "silgcQFT") || has("--search", "--info", "--list", "--groups", "--clean", "--query")

		return strings.Contains(letters, "U") || has("--upgrade") || (!looks && (strings.Contains(letters, "S") || has("--sync"))),
			strings.Contains(letters, "R") || has("--remove")
	case "dpkg":
		return strings.Contains(letters, "i") || has("--install", "--unpack"), strings.ContainsAny(letters, "rP") || has("--remove", "--purge")
	case "rpm":
		if strings.ContainsAny(letters, "qV") || has("--query", "--verify", "--test") {
			return false, false
		}

		return strings.ContainsAny(letters, "iUF") || has("--install", "--upgrade", "--freshen", "--reinstall"),
			strings.Contains(letters, "e") || has("--erase")
	case "msiexec":
		// The package may be written on to the switch: /ix.msi.
		return starts("/i") || starts("-i") || has("/package", "-package"), starts("/x") || starts("-x") || has("/uninstall", "-uninstall")
	case "make", "gmake", "ninja", "meson":
		for _, w := range wordsOf(args) {
			if w == "install" {
				return true, false
			}
		}
	case "cmake":
		return has("--install") || followed(args, "--target", "install") || followed(args, "-t", "install") || has("--target=install"), false
	case "installer":
		return has("-pkg"), false
	case "code", "codium", "cursor":
		return has("--install-extension"), has("--uninstall-extension")
	}

	return false, false
}

// installsElsewhere is whether pip is told to install outside the environment it
// belongs to.
func installsElsewhere(args []string) bool {
	for _, a := range args {
		name, _, _ := strings.Cut(a, "=")

		switch name {
		case "--user", "--break-system-packages", "--python", "--prefix", "--root", "--target", "-t":
			return true
		}
	}

	return false
}

/*
 * moduleOf is the module python is told to run and its words, or nil: -m in
 * any of its spellings (-m pip, -mpip, -Im pip), past the options before it.
 */
func moduleOf(args []string) []string {
	for i := 0; i < len(args); i++ {
		word := args[i]

		if len(word) < 2 || word[0] != '-' || word[1] == '-' {
			if strings.HasPrefix(word, "--") {
				continue
			}

			return nil
		}

		for at := 1; at < len(word); at++ {
			switch word[at] {
			case 'm':
				if at+1 < len(word) {
					return append([]string{word[at+1:]}, args[i+1:]...)
				}

				return args[i+1:]
			case 'c':
				return nil
			case 'W', 'X', 'Q':
				if at+1 == len(word) {
					i++
				}

				at = len(word)
			}
		}
	}

	return nil
}

// helps are the programs known to print how they are used for --help and do
// nothing else, wherever it stands.
var helps = map[string]bool{"pip": true, "pipx": true, "apt": true, "apt-get": true, "aptitude": true, "dnf": true, "dnf5": true,
	"yum": true, "zypper": true, "brew": true, "flatpak": true, "snap": true, "cargo": true, "gem": true, "conda": true,
	"winget": true, "choco": true, "make": true, "gmake": true}

/*
 * onlySays is whether a command only says what it would do, or how it is
 * used. In doubt it does not: such a word right after another flag may be
 * that flag's value ("--log --help"), and a flag that takes a dry run back
 * ("--no-simulate", "--simulate=false", "-o ...") leaves no exemption (review
 * of 2.0.3, pass 2, Q3).
 */
func onlySays(program string, args []string) bool {
	if !helps[program] {
		return false
	}

	says := map[string]bool{"--help": true}

	var dry []string

	switch program {
	case "pip":
		dry = []string{"--dry-run"}
	case "apt", "apt-get", "aptitude":
		dry = []string{"-s", "--simulate", "--just-print", "--dry-run", "--no-act", "--recon"}
	case "make", "gmake":
		dry = []string{"-n", "--just-print", "--dry-run", "--recon"}
	}

	for _, word := range dry {
		says[word] = true
	}

	for _, a := range args {
		if a == "--" {
			break
		}

		if strings.HasPrefix(a, "-") && !says[a] && (strings.Contains(a, "=") || strings.HasPrefix(a, "--no-") ||
			strings.HasPrefix(a, "-o") || strings.HasPrefix(a, "-c") || strings.HasPrefix(a, "--option") || strings.HasPrefix(a, "--config")) {
			return false
		}
	}

	for i, a := range args {
		if a == "--" {
			return false
		}

		if says[a] && (i == 0 || !strings.HasPrefix(args[i-1], "-")) {
			return true
		}
	}

	return false
}

/*
 * verbAt is where the word stands that says what is done, or -1: the first
 * word that is one of the verbs. A word after a flag may be the flag's own
 * value ("--log a --proxy b install") and is passed over; any other word
 * first is another command of the program's ("run install-check").
 */
func verbAt(program string, args []string, v verbs) int {
	for i, a := range args {
		if a == "--" {
			return -1
		}

		if strings.HasPrefix(a, "-") {
			continue
		}

		if puts, takes := v.of(strings.ToLower(a)); puts || takes {
			return i
		}

		switch {
		case i > 0 && strings.HasPrefix(args[i-1], "-") && !strings.Contains(args[i-1], "="):
		case program == "cargo" && strings.HasPrefix(a, "+"):
		case (program == "dnf" || program == "dnf5" || program == "yum") && strings.HasPrefix(a, "group"):
		default:
			return -1
		}
	}

	return -1
}

// verbAfter is the verb of a program whose first word must be this one
// ("yarn global add").
func verbAfter(args []string, first string, v verbs) (puts, takes bool) {
	at := verbAt("", args, verbs{first, ""})
	if at < 0 {
		return false, false
	}

	if next := verbAt("", args[at+1:], v); next >= 0 {
		return v.of(strings.ToLower(args[at+1+next]))
	}

	return false, false
}

// lettersOf are the letters of every short flag, together: "-Rns", "-v -i".
func lettersOf(args []string) string {
	var b strings.Builder

	for _, a := range args {
		if a == "--" {
			break
		}

		if len(a) > 1 && a[0] == '-' && a[1] != '-' {
			b.WriteString(a[1:])
		}
	}

	return b.String()
}

// followed is whether value comes straight after flag.
func followed(args []string, flag, value string) bool {
	for i, a := range args {
		if a == flag && i+1 < len(args) && args[i+1] == value {
			return true
		}
	}

	return false
}

// wordsOf are the arguments that are not flags, in lower case.
func wordsOf(args []string) []string {
	var out []string

	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			out = append(out, strings.ToLower(a))
		}
	}

	return out
}
