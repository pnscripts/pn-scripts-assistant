package tools

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

/*
 * Programs that take words apart once more.
 *
 * A path that is one word in a line need not stay one: find writes it into the
 * line of a shell (find -exec sh -c "rm {}"), xargs and env -S cut what they
 * are given at every space, parallel gives a shell its words as a line, and
 * cmd cuts at , ; and = as well. "/goal dir/x" is then /goal and dir/x, and
 * the first of them is outside the goal (review of 2.0.4, pass 9, C1 and C2).
 */

// splitAgain is a text cut the way xargs and env -S do it: at blanks, with
// quotes and backslashes read and taken off. Of a quote that nothing ends only
// the sign is left out.
func splitAgain(text string) []string {
	var (
		out    []string
		word   strings.Builder
		inWord bool
	)

	end := func() {
		if inWord {
			out = append(out, word.String())
		}

		word.Reset()

		inWord = false
	}

	// Where each kind of quote stands last: looked for once, not from every
	// quote anew.
	last := map[byte]int{'"': strings.LastIndexByte(text, '"'), '\'': strings.LastIndexByte(text, '\'')}

	for i := 0; i < len(text); i++ {
		switch c := text[i]; c {
		case ' ', '\t', '\n', '\r', '\v', '\f':
			end()
		case '\\':
			if i++; i < len(text) {
				word.WriteByte(text[i])
			}

			inWord = true
		case '"', '\'':
			inWord = true

			if i < last[c] {
				to := i + 1 + strings.IndexByte(text[i+1:], c)
				word.WriteString(text[i+1 : to])

				i = to
			}
		default:
			word.WriteByte(c)

			inWord = true
		}
	}

	end()

	return out
}

// envOptions reads what stands behind env: the folder it is told to go to
// (-C, --chdir), and what it runs. Letters may stand together (-iC /x, -iu A),
// and a line it is told to split (-S) is env's own words once more.
func envOptions(args []string) (folder string, given bool, command []string) {
	return envRead(args, func(text string) []string { return splitAgain(asItStood(text)) })
}

// envWhole is what env runs when a path in quotes behind its -S is taken as one
// word (env -S "C:/a b/sudo" rm x). env cuts it at the space, but whoever wrote
// it meant the program it names, so it is read beside what env does.
func envWhole(args []string) []string {
	_, _, command := envRead(args, strings.Fields)

	return command
}

func envRead(args []string, words func(string) []string) (folder string, given bool, command []string) {
	rest := args

	next := func() (value string) {
		if len(rest) > 0 {
			value, rest = rest[0], rest[1:]
		}

		return value
	}

	// A line that stood in quotes was one word with letters for its signs.
	split := func(text string) []string {
		return append(append([]string{"env"}, words(text)...), rest...)
	}

	for len(rest) > 0 {
		word := next()

		if word == "--" {
			return folder, given, rest
		}

		if strings.HasPrefix(word, "--") {
			name, value, written := strings.Cut(word, "=")

			switch name {
			case "--split-string", "--chdir", "--unset", "--argv0":
				if !written {
					value = next()
				}
			}

			switch name {
			case "--split-string":
				return folder, given, split(value)
			case "--chdir":
				folder, given = value, true
			}

			continue
		}

		if !strings.HasPrefix(word, "-") {
			if strings.Contains(word, "=") {
				continue
			}

			return folder, given, append([]string{word}, rest...)
		}

		at := strings.IndexAny(word[1:], "uCSa")
		if at < 0 {
			continue
		}

		value := word[at+2:]
		if value == "" {
			value = next()
		}

		switch word[at+1] {
		case 'S':
			return folder, given, split(value)
		case 'C':
			folder, given = value, true
		}
	}

	return folder, given, nil
}

// handing is how xargs hands on what is written into it.
type handing struct {
	command []string

	// put is what stands for a name in the command (-I), "" when the names
	// come behind it.
	put string

	// cut is where one name ends: blanks, one sign, the end of a line, or
	// nowhere, for names that end in a NUL. unsaid is a sign that is not known,
	// told that the sign was given (-d), which leaves quotes, blanks and empty
	// lines as they are.
	cut    byte
	sign   string
	unsaid bool
	told   bool

	// fromAFile is whether the names are read from a file (-a).
	fromAFile bool
}

// nul is the sign no name can hold.
const nul = "\x00"

const (
	cutAtBlanks = iota
	cutAtSign
	cutAtLines
	cutNowhere
)

// xargsHands reads xargs' own options.
func xargsHands(args []string) handing {
	h, rest, loose := handing{}, args, false

	next := func() (value string) {
		if len(rest) > 0 {
			value, rest = rest[0], rest[1:]
		}

		return value
	}

	delimiter := func(sign string) {
		h.cut, h.sign, h.unsaid, h.told = cutAtSign, sign, false, true

		switch sign {
		case `\n`, "\n":
			h.cut = cutAtLines
		case `\0`, `\x00`, `\000`, nul:
			h.cut = cutNowhere
		default:
			h.unsaid = len(sign) != 1
		}
	}

	for len(rest) > 0 && strings.HasPrefix(rest[0], "-") && rest[0] != "-" {
		word := next()

		if word == "--" {
			break
		}

		if strings.HasPrefix(word, "--") {
			name, value, written := strings.Cut(word, "=")
			if len(name) > len("--a") && strings.HasPrefix("--arg-file", name) {
				name, h.fromAFile = "--arg-file", true
			}

			switch name {
			case "--max-args", "--max-procs", "--delimiter", "--arg-file", "--max-chars", "--process-slot-var":
				if !written {
					value = next()
				}
			}

			switch name {
			case "--null":
				h.cut = cutNowhere
			case "--delimiter":
				delimiter(value)
			case "--replace":
				if h.put = value; value == "" {
					h.put = "{}"
				}
			case "--max-args", "--max-lines":
				loose = true
			}

			continue
		}

	letters:
		for at := 1; at < len(word); at++ {
			value := word[at+1:]

			switch word[at] {
			case '0':
				h.cut = cutNowhere

				continue
			case 'i':
				if h.put = value; value == "" {
					h.put = "{}"
				}
			case 'l':
				loose = true
			case 'e':
			case 'a', 'd', 'E', 'I', 'J', 'L', 'n', 'P', 'R', 's', 'S':
				if value == "" {
					value = next()
				}

				switch word[at] {
				case 'a':
					h.fromAFile = true
				case 'd':
					delimiter(value)
				case 'I', 'J':
					h.put = value
				case 'L', 'n':
					loose = true
				}
			default:
				continue
			}

			break letters
		}
	}

	// A name for each line, unless it is told to take them apart otherwise.
	if h.put != "" && !loose && h.cut == cutAtBlanks {
		h.cut = cutAtLines
	}

	h.command = rest

	return h
}

// names are the names xargs makes of a text.
func (h handing) names(text string) []string {
	if strings.Contains(text, nul) {
		// xargs that is not told so stops at one, or leaves it out.
		if h.cut != cutNowhere {
			return []string{workedOut}
		}

		// An empty one is a name too; behind the last sign there is none.
		return strings.Split(strings.TrimSuffix(text, nul), nul)
	}

	switch h.cut {
	case cutNowhere:
		return []string{text}
	case cutAtLines:
		if h.told {
			return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
		}

		var out []string

		for _, line := range strings.Split(text, "\n") {
			// With -I quotes are still read, and blanks before a name left out.
			if line = strings.TrimLeft(line, " \t"); h.put != "" && strings.ContainsAny(line, "\"'\\") {
				line = strings.Join(splitAgain(line), " ")
			}

			if line != "" {
				out = append(out, line)
			}
		}

		return out
	case cutAtSign:
		if h.unsaid {
			return []string{workedOut}
		}

		return strings.Split(text, h.sign)
	}

	return splitAgain(text)
}

// runs is the command xargs runs for these names.
func (h handing) runs(names []string) [][]string {
	if h.put == "" {
		return [][]string{append(append([]string{}, h.command...), names...)}
	}

	var out [][]string

	for _, name := range names {
		out = append(out, putIn(h.command, h.put, name))
	}

	return out
}

// putIn is a command with a name in every place that stands for one.
func putIn(command []string, place, name string) []string {
	out := make([]string, len(command))
	for i, word := range command {
		out[i] = strings.ReplaceAll(word, place, name)
	}

	return out
}

// findRuns are the commands find runs, every one of them, and the places it
// begins in.
func findRuns(args []string) (commands [][]string, from []string) {
	commands, _, from = findCommands(args)

	return commands, from
}

// findCommands says of each of them too whether it is run in the folder of
// what is found (-execdir).
func findCommands(args []string) (commands [][]string, inFolder []bool, from []string) {
	begun := false

	for i := 0; i < len(args); i++ {
		switch word := args[i]; {
		case word == "-exec" || word == "-execdir" || word == "-ok" || word == "-okdir":
			begun = true
			end := i + 1

			for end < len(args) && args[end] != ";" && args[end] != "+" {
				end++
			}

			if end > i+1 {
				commands = append(commands, args[i+1:end])
				inFolder = append(inFolder, strings.HasSuffix(word, "dir"))
			}

			i = end
		case begun, word == "-H", word == "-L", word == "-P", strings.HasPrefix(word, "-O"):
		case word == "-D":
			i++
		case strings.HasPrefix(word, "-") || word == "(" || word == "!":
			begun = true
		default:
			from = append(from, word)
		}
	}

	if len(from) == 0 {
		from = []string{"."}
	}

	return commands, inFolder, from
}

/*
 * besideTheStart is where -execdir runs a command for the place find begins in
 * itself: in the folder above it. find /goal -execdir rm y deletes /y. ok is
 * false when that place is not among what is found, and for a command that
 * deletes only what it is handed.
 */
func besideTheStart(args, command []string, start, dir string) (folder string, ok bool) {
	if startLeftOut(args) {
		return "", false
	}

	if start == "." || strings.HasSuffix(start, "/.") {
		return "", false
	}

	only := pastWrappers(command)
	if len(only) == 0 {
		return "", false
	}

	if _, _, line := lineGiven(only); !line {
		handed := false

		for _, word := range only[1:] {
			if handed = word == "{}"; !handed && !strings.HasPrefix(word, "-") {
				break
			}
		}

		if handed {
			return "", false
		}
	}

	at, known := whereIs(start, dir)
	if !known {
		return "", true
	}

	return filepath.Dir(at), true
}

/*
 * startLeftOut is whether find is told in so many words not to take the place
 * it begins in: -mindepth 1, or -type f, which a folder is not. That holds
 * only for what stands behind it, so only what is said before the first action
 * counts, and nothing does in a line where "not" and "or" can turn it round.
 */
func startLeftOut(args []string) bool {
	for _, word := range args {
		switch strings.TrimPrefix(word, `\`) {
		case "!", "-not", "-o", "-or", ",", "(", ")":
			return false
		}

		// A test filled in by the shell may be one of those.
		if strings.HasPrefix(word, "-") && strings.Contains(word, workedOut) {
			return false
		}
	}

	left := false

	for i := 0; i+1 < len(args); i++ {
		switch word := args[i]; {
		case findActs.MatchString(word):
			return left
		case word == "-mindepth":
			depth, err := strconv.Atoi(args[i+1])
			if err != nil || depth < 1 {
				return false
			}

			left = true
		case word == "-type" && args[i+1] == "f":
			left = true
		}
	}

	return left
}

// findActs is what find does with what it finds, beside looking at it.
var findActs = regexp.MustCompile(`^-(?:exec|execdir|ok|okdir|delete|prune|quit|ls|fls|f?print.*)$`)

/*
 * parallelLine is what GNU parallel gives a shell: its words as one line, or,
 * when it is told no command, each of the values behind ":::" as one. Those
 * values are read as commands beside it ("parallel sh -c ::: 'rm x'").
 */
func parallelLine(rest []string) (line string, ok bool) {
	rest = pastOptions(rest, "aCdEIJjLNnPSs", "--arg-file", "--arg-file-sep", "--arg-sep", "--basefile", "--bf", "--block", "--block-size",
		"--block-timeout", "--colsep", "--compress-program", "--ctagstring", "--decompress-program", "--delay", "--delimiter", "--env",
		"--filter", "--halt", "--halt-on-error", "--header", "--id", "--joblog", "--jobs", "--limit", "--load", "--max-args", "--max-chars",
		"--max-procs", "--max-replace-args", "--memfree", "--memsuspend", "--nice", "--parens", "--process-slot-var", "--profile",
		"--recend", "--recstart", "--results", "--retries", "--return", "--rpl", "--semaphore-name", "--semaphorename",
		"--semaphore-timeout", "--semaphoretimeout", "--seqreplace", "--sqlandworker", "--sqlmaster", "--sqlworker", "--ssh", "--sshdelay",
		"--sshlogin", "--sshloginfile", "--slf", "--st", "--tagstring", "--template", "--tempdir", "--tmpdir", "--tmpl", "--timeout",
		"--transferfile", "--tf", "--trc", "--trim", "--wd", "--workdir")

	var out strings.Builder

	between := ""

	for _, word := range rest {
		if strings.HasPrefix(word, ":::") {
			between = "\n"

			continue
		}

		if out.Len() > 0 {
			out.WriteString(between)
		}

		out.WriteString(word)

		if between == "" {
			between = " "
		}
	}

	return out.String(), out.Len() > 0
}

// deletesInCmd are the commands of cmd's own that delete or change the folder;
// only a line with one of them is read once more.
var deletesInCmd = regexp.MustCompile(`(?i)\b(?:del|erase|rd|rmdir|cd|chdir|pushd)\b`)

// joinedInCmd is such a command with its switch or its path written on to it:
// del/q x, rd"C:\x", and where a command begins del..\x, rd\x, cd..
var joinedInCmd = regexp.MustCompile(`(?i)^(?:del|erase|rd|rmdir|cd|chdir|pushd)$`)

/*
 * cmdSeparated is a line of cmd with the signs that part words there, beside
 * the space, written as spaces: del a,b;c=d deletes four files. A line that
 * stands in quotes itself is read without them too. It is read beside the line
 * as it stands: a program cmd starts is handed these signs.
 */
func cmdSeparated(line string) []string {
	if !strings.ContainsAny(line, ",;=/\"\\.") || !deletesInCmd.MatchString(line) {
		return nil
	}

	texts := []string{line}
	if last := strings.LastIndexByte(line, '"'); last > 0 && line[0] == '"' {
		texts = append(texts, line[1:last]+line[last+1:])
	}

	var out []string

	for n, text := range texts {
		if read := separated(text); read != text || n > 0 {
			out = append(out, read)
		}
	}

	return out
}

func separated(line string) string {
	var out strings.Builder

	// word is where the word begins that is being read, begins whether a command
	// may stand there, and front what stands before it in its command.
	quoted, word, begins := false, 0, true
	front, from := []string(nil), 0

	for i := 0; i < len(line); i++ {
		c := line[i]

		joined := c == '/' || c == '"' || begins && (c == '\\' || c == '.' && i+1 < len(line) && strings.IndexByte(`./\`, line[i+1]) >= 0)

		if joined && !quoted && i-word <= len("rmdir") && joinedInCmd.MatchString(line[word:i]) {
			out.WriteByte(' ')
		}

		switch {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '^' && i+1 < len(line) && strings.IndexByte(",;=", line[i+1]) < 0:
			out.WriteByte(c)

			i++
			c = line[i]
		case c == '^' && i+1 < len(line):
			// ^ keeps the sign from cmd's first reading only: del still parts
			// its words there.
			i++
			c = ' '
		case c == '=' && comparesInIf(front, from < i && line[from] != '='):
			// if a==b is one question to cmd, not two words.
		case c == ',' || c == ';' || c == '=':
			c = ' '
		}

		out.WriteByte(c)

		if strings.IndexByte(" \t\r\n&|()@\"", c) < 0 {
			continue
		}

		switch {
		case strings.IndexByte("\r\n&|(@", c) >= 0:
			begins, front, from = true, nil, i+1
		case c == ')':
			begins, front, from = false, []string{")"}, i+1
		case c == '"':
			begins = begins && strings.TrimLeft(line[word:i+1], " \t") == ""
		case !quoted && from < i:
			if len(front) <= mostInFront {
				front = append(front, line[from:i])
			}

			begins, from = onlyInFront(front), i+1
		case !quoted:
			from = i + 1
		}

		word = i + 1
	}

	return out.String()
}

// comparesInIf is whether a = stands where if compares two words: behind the
// first of them, joined to it or not.
func comparesInIf(front []string, joined bool) bool {
	at := slices.IndexFunc(front, func(word string) bool { return strings.EqualFold(word, "if") })
	if at < 0 {
		return false
	}

	words := 0

	for _, word := range front[at+1:] {
		if !strings.EqualFold(word, "/i") && !strings.EqualFold(word, "not") {
			words++
		}
	}

	return words == 0 && joined || words == 1 && !joined
}

// mostInFront is how many words before a command of cmd are looked at.
const mostInFront = 16

// redirects is a word of cmd that leads somewhere: >nul, 2>x, or > with where
// it leads in the next.
var redirects = regexp.MustCompile(`^[0-9]?(?:>>?|<)`)

/*
 * onlyInFront is whether behind these words of cmd a command begins: call, if
 * exist x, else, do, start /b, >nul.
 */
func onlyInFront(words []string) bool {
	if len(words) > mostInFront {
		return false
	}

	const command = "\x00"

	var rest []string

	for i := 0; i < len(words); i++ {
		switch sign := redirects.FindString(words[i]); {
		case sign == "":
			rest = append(rest, words[i])
		case sign == words[i]:
			i++

			if i == len(words) {
				return false
			}
		}
	}

	if len(rest) > 0 && rest[0] == ")" {
		if rest = rest[1:]; len(rest) == 0 || !strings.EqualFold(rest[0], "do") && !strings.EqualFold(rest[0], "else") {
			return false
		}
	}

	// The title of the window.
	if len(rest) > 1 && strings.EqualFold(rest[0], "start") && strings.HasPrefix(rest[1], `"`) {
		rest = append([]string{rest[0]}, rest[2:]...)
	}

	rest, _ = pastShellWords(append(rest, command), false)

	return len(rest) == 1 && rest[0] == command
}
