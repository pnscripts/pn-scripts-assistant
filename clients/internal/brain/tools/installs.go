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
func Installs(argv []string) string { return installs(argv, 0) }

func installs(argv []string, depth int) string {
	if len(argv) == 0 || depth > 4 {
		return ""
	}

	if commands, _, ok := Inline(argv); ok {
		if fetchedIntoAShell(commands) {
			return "installing software"
		}

		for _, command := range commands {
			if why := installs(command, depth+1); why != "" {
				return why
			}
		}

		return ""
	}

	if rest, ok := runsTheRest(argv); ok {
		return installs(rest, depth+1)
	}

	switch puts, takes := packageVerb(argv); {
	case puts:
		return "installing software"
	case takes:
		return "removing software from this machine"
	}

	return ""
}

/*
 * runsTheRest is the command a program runs out of the rest of its
 * arguments: xargs, env, timeout and the like. ok is false for any other
 * program.
 */
func runsTheRest(argv []string) (rest []string, ok bool) {
	program := ProgramName(argv[0])

	switch program {
	case "xargs", "env", "nohup", "nice", "timeout", "time", "exec", "command", "builtin", "stdbuf", "ionice":
	default:
		return nil, false
	}

	rest = argv[1:]
	for len(rest) > 0 && (strings.HasPrefix(rest[0], "-") || strings.Contains(rest[0], "=") ||
		(program == "timeout" && len(rest[0]) > 0 && rest[0][0] >= '0' && rest[0][0] <= '9')) {
		rest = rest[1:]
	}

	return rest, true
}

// fetchedIntoAShell is "curl … | sh" and its relatives: something fetched
// from the network, and a shell in the same line with no script of its own.
func fetchedIntoAShell(commands [][]string) bool {
	fetched, shell := false, false

	for _, c := range commands {
		switch ProgramName(c[0]) {
		case "curl", "wget", "iwr", "irm", "invoke-webrequest", "invoke-restmethod":
			fetched = true
		case "iex", "invoke-expression":
			shell = true
		case "sh", "bash", "dash", "zsh", "ksh", "ash":
			script := false

			for _, a := range c[1:] {
				if a == "--" || a == "-s" {
					break
				}

				if !strings.HasPrefix(a, "-") && a != "<" {
					script = true
				}
			}

			shell = shell || !script
		}
	}

	return fetched && shell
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

	// inAnEnvironment is a program of a project's own environment.
	inAnEnvironment = regexp.MustCompile(`(?i)(^|[/\\])\.?v?env[/\\](bin|scripts)[/\\]`)
)

// packageVerb is whether a command installs a program or removes one.
func packageVerb(argv []string) (puts, takes bool) {
	program, args := ProgramName(argv[0]), argv[1:]

	if pythonName.MatchString(program) {
		for i, a := range args {
			if a == "-m" && i+1 < len(args) {
				if inAnEnvironment.MatchString(argv[0]) {
					return false, false
				}

				return packageVerb(args[i+1:])
			}

			if !strings.HasPrefix(a, "-") {
				break
			}
		}

		return false, false
	}

	if pipName.MatchString(program) {
		if inAnEnvironment.MatchString(argv[0]) {
			return false, false
		}

		program = "pip"
	}

	words := wordsOf(args)

	first, second := "", ""
	if len(words) > 0 {
		first = words[0]
	}

	if len(words) > 1 {
		second = words[1]
	}

	// has is whether one of the arguments is exactly this, in any case.
	has := func(flags ...string) bool {
		for _, a := range args {
			for _, f := range flags {
				if strings.EqualFold(a, f) {
					return true
				}
			}
		}

		return false
	}

	// starts is whether the first argument is short flags led by one of these.
	starts := func(letters string) bool {
		return len(args) > 0 && len(args[0]) > 1 && args[0][0] == '-' && strings.ContainsRune(letters, rune(args[0][1]))
	}

	if v, ok := forTheComputer[program]; ok {
		if v.puts == "*" || v.takes == "*" {
			return v.puts == "*", v.takes == "*"
		}

		return v.of(verbAfterFlags(args, first, second, v))
	}

	if v, ok := forAProject[program]; ok {
		if !has("-g", "--global", "--location=global") && !followed(args, "--location", "global") {
			return false, false
		}

		return v.of(verbAfterFlags(args, first, second, v))
	}

	switch program {
	case "yarn", "composer":
		if first == "global" {
			return verbs{"add require install", "remove"}.of(second)
		}
	case "uv", "dotnet":
		if first == "tool" {
			return ordinary.of(second)
		}
	case "nix":
		if first == "profile" {
			return verbs{"install add", "remove"}.of(second)
		}
	case "nix-env":
		return starts("i") || has("--install"), starts("e") || has("--uninstall")
	case "pacman", "yay", "paru":
		if has("--sync", "--upgrade") {
			return true, false
		}

		// -S installs; -Ss, -Si, -Sl, -Sg only look.
		return starts("U") || (starts("S") && !strings.ContainsAny(args[0], "silg")), starts("R") || has("--remove")
	case "dpkg":
		return starts("i") || has("--install"), starts("rP") || has("--remove", "--purge")
	case "rpm":
		return starts("iUF") || has("--install", "--upgrade"), starts("e") || has("--erase")
	case "msiexec":
		return has("/i", "-i", "/package", "-package"), has("/x", "-x", "/uninstall", "-uninstall")
	case "make", "gmake", "ninja", "meson":
		for _, w := range words {
			if w == "install" {
				return true, false
			}
		}
	case "cmake":
		return has("--install"), false
	case "installer":
		return has("-pkg"), false
	case "code", "codium", "cursor":
		return has("--install-extension"), has("--uninstall-extension")
	}

	return false, false
}

// verbAfterFlags is the word that says what is done: the first one, or,
// where a flag stands before it, the second (the first may be the flag's
// own value: "npm --location global add").
func verbAfterFlags(args []string, first, second string, v verbs) string {
	if puts, takes := v.of(first); puts || takes || len(args) == 0 || !strings.HasPrefix(args[0], "-") {
		return first
	}

	return second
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
