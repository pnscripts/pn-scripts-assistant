package tools

import (
	"path/filepath"
	"regexp"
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
	case "find", "sudo", "doas", "pkexec", "su", "runuser", "run0":
		// Judged by themselves (destructive).
		return nil, false, false
	}

	if line, ok := lineOf(named); ok {
		commands, hidden, _ := Inline([]string{"sh", "-c", line})

		return commands, hidden, true
	}

	if inside, was := insideOf(named); was {
		return [][]string{inside}, false, true
	}

	return nil, false, false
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
var setsAVariable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)

/*
 * pastShellWords is a command without what a shell reads before it:
 * settings, the words of its own language, and the words that run what
 * follows them. keepEval leaves eval in place, for the question whether
 * something fetched is handed to it.
 */
func pastShellWords(argv []string, keepEval bool) (rest []string, stripped bool) {
	for len(argv) > 0 {
		word := argv[0]

		// "@" before a command in a batch line only keeps it quiet.
		if quiet := strings.TrimLeft(word, "@"); quiet != word && quiet != "" {
			argv, stripped = append([]string{quiet}, argv[1:]...), true

			continue
		}

		if setsAVariable.MatchString(word) {
			argv, stripped = argv[1:], true

			continue
		}

		switch ProgramName(word) {
		case "eval":
			if keepEval {
				return argv, stripped
			}

			argv = argv[1:]
		case "if", "then", "elif", "else", "do", "while", "until", "!", "coproc", "builtin", "call":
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
		for depth := 0; depth < 12; depth++ {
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
// its pip and python are the project's own.
func entersAnEnvironment(argv []string) bool {
	if len(argv) == 0 {
		return false
	}

	place := argv[0]

	if program := ProgramName(argv[0]); program == "source" || program == "." {
		if len(argv) < 2 {
			return false
		}

		place = argv[1]
	}

	place = strings.ReplaceAll(strings.ToLower(place), `\`, "/")
	folder := filepath.Base(filepath.Dir(place))

	return strings.HasPrefix(filepath.Base(place), "activate") && (folder == "bin" || folder == "scripts")
}
