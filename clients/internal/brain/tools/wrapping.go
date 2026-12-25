package tools

import (
	"regexp"
	"slices"
	"strings"
)

/*
 * commandsIn is what a command line runs when it is only wrapped around it: the
 * commands of a shell's own line, or the one command a wrapper (env, nice,
 * xargs, flock ...), a setting in front (A=1 tool) or a word of the shell
 * (then, do, eval) stands before. hidden is a line that cannot be read. ok
 * is false for a command that is its own.
 *
 * Both questions about a command are asked through it, whether it deletes
 * (Destructive) and whether it installs (Installs): until 2.0.3 each read
 * only the first word, so "A=1 rm -rf y" in a line, "then rm -rf y" and
 * "env -u A rm -rf y" were nobody's deletion (review of 2.0.3, P2).
 *
 * text says the words come out of a line whose quotes are gone already: a
 * shell in it is then given all the words after its -c.
 */
func commandsIn(argv []string, text bool) (commands [][]string, hidden bool, ok bool) {
	// eval "rm -rf x" in a line, and trap: its line is one word there.
	if rest, _ := pastShellWords(argv, true); len(rest) > 1 {
		switch program := ProgramName(rest[0]); {
		case program == "eval" && text && holdsALine(rest[1]):
			return Inline([]string{"sh", "-c", strings.Join(rest[1:], " ")})
		case runsItsWords(program) && (!text || holdsALine(rest[1])):
			return Inline([]string{"powershell", "-Command", strings.Join(pastCommandSwitch(rest[1:]), " ")})
		case program == "trap" && (!text || holdsALine(rest[1])):
			if line := trapLine(rest[1:]); line != "" {
				return Inline([]string{"sh", "-c", line})
			}
		}
	}

	if rest, stripped := pastShellWords(argv, false); stripped {
		return [][]string{rest}, false, true
	}

	if len(argv) == 0 {
		return nil, false, false
	}

	if text && shellNames[ProgramName(argv[0])] {
		argv = lineJoined(argv)
	}

	if commands, hidden, ok := Inline(argv); ok {
		return commands, hidden, true
	}

	// Named as the wrappers are known, on Windows too.
	named := append([]string{ProgramName(argv[0])}, argv[1:]...)

	switch named[0] {
	case "find", "fd", "fdfind", "forfiles", "sudo", "doas", "pkexec", "su", "runuser", "run0":
		// Judged by themselves (destructive).
		return nil, false, false
	}

	if line, ok := lineOf(named); ok {
		if text {
			line = lineToTheEnd(named, line)
		}

		commands, hidden, _ := Inline([]string{"sh", "-c", line})

		return commands, hidden, true
	}

	if inside, was := insideOf(named); was {
		commands = [][]string{inside}

		if named[0] == "env" {
			if whole := envWhole(named[1:]); !slices.Equal(whole, inside) {
				commands = append(commands, whole)
			}
		}

		return commands, false, true
	}

	return nil, false, false
}

// lineToTheEnd is a wrapper's line with every word after its first: the
// quotes that held them together are gone.
func lineToTheEnd(argv []string, line string) string {
	for i, word := range argv[1:] {
		if word == line {
			return strings.Join(argv[i+1:], " ")
		}
	}

	return line
}

// lineJoined is a shell's words with everything after its -c as one line.
func lineJoined(argv []string) []string {
	for i, word := range argv[1:] {
		if !strings.HasPrefix(word, "-") {
			break
		}

		if !strings.HasPrefix(word, "--") && strings.Contains(word, "c") {
			line := strings.Join(argv[i+2:], " ")

			return append(append([]string{}, argv[:i+2]...), line)
		}
	}

	return argv
}

// setsAVariable is a setting in front of a command: PIP_USER=1.
var setsAVariable = regexp.MustCompile(`^` + nameBegins + nameGoesOn + `\+?=`)

/*
 * pastShellWords is a command without what a shell reads before it:
 * settings, the words of its own language, and the words that run what
 * follows them. keepEval leaves eval in place, for the question whether
 * something fetched is handed to it.
 */
func pastShellWords(argv []string, keepEval bool) (rest []string, stripped bool) {
	copied := false

	for len(argv) > 0 {
		word := argv[0]

		// "@" before a command in a batch line only keeps it quiet.
		if quiet := strings.TrimLeft(word, "@"); quiet != word {
			stripped = true

			switch {
			case quiet == "":
				argv = argv[1:]
			case !copied:
				argv, copied = append([]string{quiet}, argv[1:]...), true
			default:
				argv[0] = quiet
			}

			continue
		}

		// One that opens a quote is not the whole of its value: the line was
		// read once more with that value as one word (readBothWays).
		if setsAVariable.MatchString(word) && !strings.Contains(word, `="`) && !strings.Contains(word, `='`) {
			argv, stripped = argv[1:], true

			continue
		}

		switch ProgramName(word) {
		case "eval":
			if keepEval {
				return argv, stripped
			}

			argv = argv[1:]
		case "iex", "invoke-expression":
			if keepEval {
				return argv, stripped
			}

			argv = pastCommandSwitch(argv[1:])
		case "-exec", "-execdir", "-ok", "-okdir":
			// find's second command: the line was cut at the ; of the first.
			argv = argv[1:]
		case "-x", "--exec", "--exec-batch":
			// And that of fd.
			argv = argv[1:]
		case "+":
			// And at the braces before the + of the first.
			if len(argv) < 2 || !strings.HasPrefix(argv[1], "-exec") && !strings.HasPrefix(argv[1], "-ok") {
				return argv, stripped
			}

			argv = argv[1:]
		case "if":
			argv = pastCondition(argv[1:])
		case "trap":
			if keepEval {
				return argv, stripped
			}

			if argv = argv[1:]; len(argv) > 0 && argv[0] == "--" {
				argv = argv[1:]
			}
		case "then", "elif", "else", "do", "while", "until", "!", "coproc", "builtin", "call":
			argv = argv[1:]
		case "exec":
			argv = pastOptions(argv[1:], "a")
		case "command":
			if len(argv) > 1 && (argv[1] == "-v" || argv[1] == "-V") {
				// Only says where a program is.
				return nil, true
			}

			argv = pastOptions(argv[1:], "")
		case "start", "start-process", "saps":
			// How it starts something is a question of its own ("-verb
			// runas"), so what stood before it is taken off first.
			if stripped {
				return argv, true
			}

			argv = pastStart(argv[1:])
		default:
			return argv, stripped
		}

		stripped = true
	}

	return argv, stripped
}

// runsItsWords is whether a command is PowerShell's Invoke-Expression, which
// runs the text it is given.
func runsItsWords(program string) bool { return program == "iex" || program == "invoke-expression" }

// pastCommandSwitch is what Invoke-Expression runs, without its -Command.
func pastCommandSwitch(words []string) []string {
	if len(words) > 0 && len(words[0]) > 1 && strings.HasPrefix("-command", strings.ToLower(words[0])) {
		return words[1:]
	}

	return words
}

// trapLine is the line trap is given to run later, or "" when it only takes
// one back or lists them.
func trapLine(args []string) string {
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}

	if len(args) < 2 || strings.HasPrefix(args[0], "-") {
		return ""
	}

	return args[0]
}

/*
 * pastCondition is what cmd's if runs when what it asks is so: "if exist x del
 * y", "if not defined A del y", "if /i a==b del y", "if 1 equ 1 del y". The if
 * of another shell runs its condition, which stays.
 */
func pastCondition(argv []string) []string {
	rest := argv

	if len(rest) > 0 && strings.EqualFold(rest[0], "/i") {
		rest = rest[1:]
	}

	if len(rest) > 0 && strings.EqualFold(rest[0], "not") {
		rest = rest[1:]
	}

	if len(rest) < 2 {
		return argv
	}

	switch strings.ToLower(rest[0]) {
	case "exist", "defined", "errorlevel", "cmdextversion":
		return rest[2:]
	}

	if strings.Contains(rest[0], "==") && !strings.HasPrefix(rest[0], "==") && !strings.HasSuffix(rest[0], "==") {
		return rest[1:]
	}

	if len(rest) > 2 {
		switch strings.ToLower(rest[1]) {
		case "==", "equ", "neq", "lss", "leq", "gtr", "geq":
			return rest[3:]
		}
	}

	if strings.HasSuffix(rest[0], "==") || strings.HasPrefix(rest[1], "==") {
		return rest[2:]
	}

	return argv
}

// pastStart is what start (of cmd or PowerShell) starts, without its own
// switches.
func pastStart(rest []string) []string {
	for len(rest) > 0 && (strings.HasPrefix(rest[0], "/") || strings.HasPrefix(rest[0], "-")) {
		valued := false

		switch strings.ToLower(rest[0]) {
		case "/d", "/node", "/affinity", "-workingdirectory", "-windowstyle", "-verb":
			valued = true
		}

		rest = rest[1:]

		if valued && len(rest) > 0 {
			rest = rest[1:]
		}
	}

	return rest
}

/*
 * fetchedIntoAShell is "curl … | sh" and its relatives: something fetched
 * from the network, and in the same line a shell, eval, source or a language
 * with no script of its own to read.
 */
func fetchedIntoAShell(commands [][]string) bool {
	fetched, reads := false, false

	for _, c := range commands {
		for depth := 0; depth < mostDeep; depth++ {
			rest, stripped := pastShellWords(c, true)
			if len(rest) > 0 && !shellNames[ProgramName(rest[0])] {
				if inside, was := insideOf(append([]string{ProgramName(rest[0])}, rest[1:]...)); was {
					rest, stripped = inside, true
				}
			}

			c = rest

			if !stripped {
				break
			}
		}

		if len(c) == 0 {
			continue
		}

		program, args := ProgramName(c[0]), c[1:]

		switch {
		case fetches[program]:
			fetched = true
		case program == "iex" || program == "invoke-expression":
			reads = true
		case program == "eval":
			reads = reads || len(args) == 0
		case program == "source" || program == ".":
			reads = reads || (len(args) == 1 && args[0] == "<")
		case pythonName.MatchString(program) || program == "node" || program == "perl" || program == "ruby" || program == "php":
			reads = reads || len(args) == 0 || (len(args) == 1 && args[0] == "-")
		case shellNames[program]:
			script := false

			for _, a := range args {
				if a == "--" || a == "-s" {
					break
				}

				if !strings.HasPrefix(a, "-") && a != "<" {
					script = true
				}
			}

			reads = reads || !script
		}
	}

	return fetched && reads
}

var fetches = map[string]bool{"curl": true, "wget": true, "iwr": true, "irm": true, "invoke-webrequest": true, "invoke-restmethod": true}

// entersAnEnvironment is a line's "source .venv/bin/activate", after which
// the pip and python it names without a folder are the project's own. On
// Windows the environment's script is run by its name.
func entersAnEnvironment(argv []string) bool {
	if len(argv) == 0 {
		return false
	}

	place := argv[0]
	read := false

	if program := ProgramName(argv[0]); program == "source" || program == "." {
		if len(argv) < 2 {
			return false
		}

		place, read = argv[1], true
	}

	where := inAnEnvironment.FindStringSubmatch(place)
	if where == nil || !strings.HasPrefix(ProgramName(place), "activate") {
		return false
	}

	return read || strings.EqualFold(where[len(where)-1], "scripts")
}

/*
 * eachCommand says every command a command line comes down to, past whatever
 * stands in front of it: also past the administrator and find -exec, which
 * are said themselves as well.
 */
func eachCommand(argv []string, text bool, depth int, left *budget, say func([]string)) {
	if len(argv) == 0 {
		return
	}

	if depth > mostDeep {
		left.use()
	}

	if !left.command(argv) {
		return
	}

	if commands, _, ok := commandsIn(argv, text); ok {
		text = text || readsALine(argv)

		for _, command := range commands {
			eachCommand(command, text, depth+1, left, say)
		}

		return
	}

	say(argv)

	named := append([]string{ProgramName(argv[0])}, argv[1:]...)

	if h := handsNames(named[0], named[1:], text); h != nil {
		for _, command := range h.commands {
			eachCommand(command, text, depth+1, left, say)
		}
	}

	switch named[0] {
	case "find", "sudo", "doas", "pkexec", "su", "runuser":
		if named[0] == "find" {
			commands, _ := findRuns(named[1:])

			for _, command := range commands {
				eachCommand(command, text, depth+1, left, say)
			}
		} else if line, ok := lineOf(named); ok {
			eachCommand([]string{"sh", "-c", line}, text, depth+1, left, say)
		} else if inside, was := insideOf(named); was {
			eachCommand(inside, text, depth+1, left, say)
		}
	case "run0":
		eachCommand(pastOptions(named[1:], "uDg", "--user", "--group", "--chdir", "--unit", "--property", "--description", "--slice",
			"--nice", "--setenv", "--background"), text, depth+1, left, say)
	}
}
