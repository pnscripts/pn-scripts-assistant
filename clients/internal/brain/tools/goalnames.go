package tools

import (
	"path/filepath"
	"strings"
)

/*
 * A goal's folder with a space in its name.
 *
 * A line is read twice in goal mode: roughly, with its quotes dropped
 * (commandsIn), and with its words whole (lineAsks). In the first of these
 * "/goal dir/x" is two words, /goal and dir/x, and the first of them is
 * outside: until 2.0.4 every deletion that named such a folder was asked
 * about. So before the rough reading a path in quotes that is in the goal's
 * folder for certain is written as one word, and is then judged like any
 * other. Every path that is not, and everything in quotes that may be more
 * than one path, stays as it was; the second reading is given the line as it
 * stands.
 */

// goalPathsWhole is a command that hands a shell a line, with the paths in
// the goal's folder as one word each.
func goalPathsWhole(argv []string, dir string, inside func(string) bool) []string {
	if inside == nil || dir == "" || !readsALine(argv) {
		return argv
	}

	posix, given := true, argv

	switch ProgramName(argv[0]) {
	case "cmd":
		posix = false

		if line, _, ok := scriptOf(argv); ok {
			argv = []string{argv[0], "/c", line}
		}
	case "powershell", "pwsh":
		posix = false
	}

	var out []string

	for i, word := range argv {
		if i == 0 || !strings.ContainsAny(word, " \t") || !strings.ContainsAny(word, `"'\`) {
			continue
		}

		if whole := pathsWhole(word, dir, posix, inside); whole != word {
			if out == nil {
				out = append(out, argv...)
			}

			out[i] = whole
		}
	}

	if out == nil {
		return given
	}

	return out
}

/*
 * pathsWhole goes through a line once. A quote is told by the sign and the
 * backslashes before it, so the quotes of a line in a line (\") pair among
 * themselves; what is taken as a path stands right between two that pair.
 */
func pathsWhole(line, dir string, posix bool, inside func(string) bool) string {
	type quote struct {
		sign     string
		from, to int
	}

	var (
		out  strings.Builder
		open []quote
		done = 0
	)

	take := func(from, to int, path string) {
		out.WriteString(line[done:from])
		out.WriteString(pathAsLetters(path))

		done = to
	}

	for i := 0; i < len(line); i++ {
		if line[i] != '"' && line[i] != '\'' {
			if posix && (i == 0 || beginsAWord(line[i-1])) {
				if end, path := spacesEscaped(line[i:]); end > 0 && inTheGoal(path, dir, inside) && endsWithoutUp(line[i+end:]) {
					take(i, i+end, path)

					i += end - 1
				}
			}

			continue
		}

		from := i
		for from > done && line[from-1] == '\\' {
			from--
		}

		this := quote{line[from : i+1], from, i + 1}

		at := len(open) - 1
		for at >= 0 && open[at].sign != this.sign {
			at--
		}

		if at < 0 {
			// Nobody writes quotes this deep; those above are not looked for.
			if len(open) < mostDeep {
				open = append(open, this)
			}

			continue
		}

		before := open[at]
		direct := at == len(open)-1 || (at == len(open)-2 && open[at+1].sign == "'" && this.sign != "'")
		open = open[:at]

		if direct && before.from >= done && (before.from == 0 || beginsAWord(line[before.from-1])) &&
			inTheGoal(line[before.to:this.from], dir, inside) && endsWithoutUp(line[this.to:]) {
			from, to := before.to, this.from

			// Behind A= an open quote says that the value goes on
			// (pastShellWords), and here it does not.
			if before.from > 0 && line[before.from-1] == '=' {
				from, to = before.from, this.to
			}

			take(from, to, line[before.to:this.from])
		}
	}

	if done == 0 {
		return line
	}

	return out.String() + line[done:]
}

// beginsAWord is whether a word, or what stands in quotes in it, may begin
// behind this sign.
func beginsAWord(sign byte) bool { return strings.IndexByte(" \t\r\n;&|(<>=\"'", sign) >= 0 }

// endsWithoutUp is whether the rest of the word goes up nowhere. One longer
// than a path can be is not looked at to its end: a line of quotes and no space
// took a time that grew with the square of its length.
func endsWithoutUp(rest string) bool {
	near := rest[:min(len(rest), longestValue)]

	if end := strings.IndexAny(near, " \t\r\n;&|()<>"); end >= 0 {
		rest = near[:end]
	} else if len(near) < len(rest) {
		return false
	}

	return !strings.Contains(strings.NewReplacer(`"`, "", "'", "", `\`, "").Replace(rest), "..")
}

// spacesEscaped is how long the word is a line begins with when it is written
// with "\ " for its spaces, and what it names. 0 is any other word.
func spacesEscaped(line string) (end int, path string) {
	if line == "" || (line[0] != '/' && line[0] != '.') {
		return 0, ""
	}

	var name strings.Builder

	escaped := false

	for end = 0; end < len(line) && end < longestValue; end++ {
		switch c := line[end]; {
		case c == '\\':
			if end++; end >= len(line) || strings.IndexByte(" ()&'", line[end]) < 0 {
				return 0, ""
			}

			escaped = true

			name.WriteByte(line[end])
		case strings.IndexByte("\"'`$", c) >= 0:
			return 0, ""
		case strings.IndexByte(" \t\r\n;&|()<>", c) >= 0:
			if !escaped {
				return 0, ""
			}

			return end, name.String()
		default:
			name.WriteByte(c)
		}
	}

	if !escaped {
		return 0, ""
	}

	return end, name.String()
}

/*
 * inTheGoal is whether what stands in quotes is one path, in the goal's
 * folder for certain. It may be a line of its own as well ("/goal dir/run.sh;
 * rm -rf /other"): behind the folder's name nothing may stand that ends a
 * command, begins a second path or an option, or is a command that deletes.
 */
func inTheGoal(path, dir string, inside func(string) bool) bool {
	if len(path) > longestValue || !strings.ContainsAny(path, signsInQuotes) || strings.ContainsAny(path, "\"$`\n\r") {
		return false
	}

	windows := len(path) > 2 && path[1] == ':' && path[2] == '\\'

	switch {
	case windows:
		if strings.Contains(path, "..") {
			return false
		}
	case strings.Contains(path, `\`), !filepath.IsAbs(path) && !strings.HasPrefix(path, "../") && !strings.HasPrefix(path, "./"):
		return false
	}

	rest := path
	if behind, in := strings.CutPrefix(path, dir); in && (behind == "" || behind[0] == '/' || behind[0] == '\\') {
		rest = behind
	}

	if strings.ContainsAny(rest, ";&|<>") {
		return false
	}

	words := strings.Fields(rest)

	for i, word := range words {
		if i == 0 && !strings.HasPrefix(rest, " ") {
			continue
		}

		if (len(word) > 1 && strings.IndexByte(`-/\~`, word[0]) >= 0) || strings.HasPrefix(word, "..") || runsOrDeletes(word) {
			return false
		}
	}

	at, ok := whereIs(path, dir)

	return ok && inside(at)
}

// runsOrDeletes is whether a word is a command that deletes, or runs another.
func runsOrDeletes(word string) bool {
	program := ProgramName(word)

	switch program {
	case "find", "git", "env", "eval", "xargs", "cmd", "powershell", "pwsh":
		return true
	}

	return shellNames[program] || destructive([]string{word}, false, 0, newBudget()) != ""
}

// pathAsLetters is such a path as one word, its folders as they were written.
func pathAsLetters(path string) string {
	return strings.Map(func(r rune) rune {
		if r != '\\' && r < firstLetter && strings.ContainsRune(signsInQuotes, r) {
			return goalLetter + r
		}

		return r
	}, path)
}
