package tools

import (
	"regexp"
	"slices"
	"strings"
)

/*
 * What a line writes into a shell: echo 'rm -rf x' | bash, bash <<< 'rm -rf
 * x', cat <<EOF | bash. The shell runs it, so it is read as a line of its own.
 * Only what stands in the line is known; what comes out of a file, a program
 * or the network is a script like any other (known limits).
 */

// maybeWritten is a line that may write into a shell. Most do not, and are not
// taken apart for it.
var maybeWritten = regexp.MustCompile(`(?is)(?:\||<<<).*\b(?:sh|bash|dash|zsh|ksh|ash|fish|cmd|powershell|pwsh|stdin|parallel|iex|invoke-expression)\b|\b(?:sh|bash|dash|zsh|ksh|ash|fish)\b.*<<<`)

// writtenIntoShells is what a line writes into the shells in it. A document
// is left out: its lines were read with the rest.
func writtenIntoShells(script string) (lines [][]string) {
	if !maybeWritten.MatchString(script) {
		return nil
	}

	commands := lineWords(script, posixLine)

	for i, c := range commands {
		words := asWritten(c.words)
		if words, _ = pastShellWords(words, true); len(words) == 0 {
			continue
		}

		kind, reads := readsCommands(words)
		if !reads {
			continue
		}

		shell := []string{"sh", "-c"}
		if kind == batchLine {
			shell = []string{"cmd", "/c"}
		}

		written := writtenInto(commands, i, func(words []string) [][]string { return [][]string{asWritten(words)} })

		for _, line := range append(slices.Clone(c.docs), written...) {
			if strings.TrimSpace(line) != "" && !strings.HasSuffix(line, "\n") {
				line := append(shell[:2:2], line)
				if !slices.ContainsFunc(lines, func(other []string) bool { return slices.Equal(other, line) }) {
					lines = append(lines, line)
				}
			}
		}
	}

	return lines
}

// asWritten are words without the reading's own signs.
func asWritten(words []string) []string {
	var out []string

	for _, word := range words {
		out = append(out, plainWord(word))
	}

	return out
}

// readsCommands is whether a command is a shell that runs what is written into
// it, behind whatever stands in front of it, and the kind of its lines.
func readsCommands(argv []string) (kind byte, reads bool) {
	if rest, _ := pastShellWords(argv, true); len(rest) == 1 && runsItsWords(ProgramName(rest[0])) {
		return pwshLine, true
	}

	argv = pastWrappers(argv)
	if len(argv) == 0 {
		return 0, false
	}

	program, args := ProgramName(argv[0]), argv[1:]

	switch {
	case program == "busybox" && len(args) > 0 && shellNames[ProgramName(args[0])]:
		return readsCommands(args)
	case program == "sudo" || program == "doas":
		if inside, was := insideOf(append([]string{program}, args...)); was && len(inside) < len(argv) {
			return readsCommands(inside)
		}
	case program == "parallel":
		// Told no command, it runs each line it is given.
		_, told := parallelLine(args)

		return posixLine, !told
	case program == "xargs":
		// xargs sh -c, xargs -I{} sh -c {}: the names are lines.
		h := xargsHands(args)
		if line, _, given := scriptOf(h.command); given {
			return posixLine, h.put != "" && line == h.put
		}

		return posixLine, len(h.command) > 1 && shellNames[ProgramName(h.command[0])] && strings.HasSuffix(h.command[len(h.command)-1], "c") &&
			strings.HasPrefix(h.command[len(h.command)-1], "-")
	case program == "source" || program == ".":
		return posixLine, len(args) > 0 && (args[0] == "/dev/stdin" || args[0] == "/proc/self/fd/0")
	case program == "cmd":
		_, _, line := scriptOf(argv)

		return batchLine, !line
	case program == "powershell" || program == "pwsh":
		line, hidden, ok := scriptOf(argv)

		return pwshLine, !hidden && (!ok && !slices.ContainsFunc(args, func(word string) bool { return !strings.HasPrefix(word, "-") }) || strings.TrimSpace(line) == "-")
	case shellNames[program]:
		if _, _, line := scriptOf(argv); line {
			return 0, false
		}

		for i, word := range args {
			switch {
			case word == "-s" || word == "--" && i == len(args)-1 || word == "-" || word == "/dev/stdin":
				return posixLine, true
			case word == "-o" || word == "+o" || word == "-O":
				// Its option is the next word.
				if i+2 == len(args) {
					return posixLine, true
				}
			case !strings.HasPrefix(word, "-") && (i == 0 || (args[i-1] != "-o" && args[i-1] != "-O")):
				return 0, false
			}
		}

		return posixLine, true
	}

	return 0, false
}

// writtenInto is what the commands before one in a pipe write, up to a shell
// among them: the words of echo and printf, and the documents given to any.
func writtenInto(commands []*lineCommand, last int, readings func([]string) [][]string) []string {
	var out []string

	for i := last; i > 0 && commands[i].piped && commands[i-1].bracket == 0; i-- {
		before := commands[i-1]
		out = append(out, before.docs...)

		for _, argv := range readings(before.words) {
			if argv, _ = pastShellWords(argv, true); len(argv) == 0 {
				continue
			}

			switch ProgramName(argv[0]) {
			case "echo", "print", "write-output":
				args := argv[1:]
				for len(args) > 0 && (args[0] == "-n" || args[0] == "-e" || args[0] == "-E" || args[0] == "-ne" || args[0] == "-en") {
					args = args[1:]
				}

				out = append(out, endsOfLines.Replace(strings.Join(args, " ")))
			case "printf":
				out = append(out, strings.TrimSuffix(printfWrites(argv[1:]), "\n"))
			default:
				// 'Remove-Item x' | iex
				if len(argv) == 1 && strings.Contains(argv[0], " ") {
					out = append(out, argv[0])
				}
			}
		}

		if _, reads := readsCommands(asWritten(before.words)); reads {
			break
		}
	}

	return out
}

var (
	endsOfLines = strings.NewReplacer(`\n`, "\n", `\t`, "\t")
	placeholder = regexp.MustCompile(`%[-+ 0-9.]*[a-zA-Z]`)
)

// printfWrites is what printf writes: its text with the words after it put in, over
// again while there are more.
func printfWrites(args []string) string {
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}

	if len(args) == 0 {
		return ""
	}

	text, rest := endsOfLines.Replace(args[0]), args[1:]

	var out strings.Builder

	for {
		left := len(rest)

		out.WriteString(placeholder.ReplaceAllStringFunc(text, func(string) string {
			if len(rest) == 0 {
				return ""
			}

			word := rest[0]
			rest = rest[1:]

			return word
		}))

		if len(rest) == 0 || len(rest) == left || out.Len() > longestLine {
			return out.String()
		}
	}
}
