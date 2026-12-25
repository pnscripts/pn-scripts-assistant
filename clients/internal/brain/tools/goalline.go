package tools

import (
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"pn-scripts-assistant/internal/account"
)

/*
 * Where a line deletes, in goal mode.
 *
 * The agreement says a deletion outside the goal's folder is asked about. So
 * a deletion is judged by its paths, from the folder the line is in at that
 * moment (cd), and one whose paths cannot be read from the line is asked
 * about: worked out by another command, filled in by the shell, or handed in
 * from a pipe that does not begin in the goal's folder.
 */

// lineGiven is the line a command hands to a shell, as it was handed.
func lineGiven(argv []string) (line string, kind byte, ok bool) {
	if len(argv) == 0 {
		return "", 0, false
	}

	program := ProgramName(argv[0])

	if line, hidden, ok := scriptOf(argv); ok && !hidden {
		switch program {
		case "cmd":
			return line, batchLine, true
		case "powershell", "pwsh":
			return line, pwshLine, true
		}

		return line, posixLine, true
	}

	line, ok = lineOf(append([]string{program}, argv[1:]...))

	return line, posixLine, ok
}

// place is the folder a line is in: dir, "" when it cannot be read.
type place struct {
	dir, before string
	pushed      []string
}

// mostValues is how many values of one setting are followed, longestValue how
// long one may be.
const mostValues, longestValue = 16, 4096

// mostDeep is how many commands may stand in each other. Nobody writes a line
// like that; what it does cannot be told, so it is asked about.
const mostDeep = 50

// lineAsks is why goal mode asks about a line of a shell that starts in dir.
func lineAsks(line string, kind byte, dir string, depth int, inside func(string) bool, left *budget) string {
	if depth > mostDeep || !left.takes(line) {
		return AskDeleting
	}

	// cmd parts words at more signs than the space.
	if kind == batchLine || kind == programLine {
		for _, read := range cmdSeparated(line) {
			if why := lineAsks(read, kind, dir, depth+1, inside, left); why != "" {
				return why
			}
		}
	}

	w := &lineWalk{kind: kind, dir: dir, depth: depth, inside: inside, left: left, values: map[string][]string{}}

	at, why := w.run(lineWords(line, kind), place{dir: dir})
	if why == "" {
		// What a trap runs is run at the end, and by then every function is
		// known.
		why = w.trapped(at, 0)
	}

	return why
}

// lineWalk is a line being followed: the settings it made, the functions it
// wrote and what it left to be run later.
type lineWalk struct {
	kind   byte
	dir    string
	depth  int
	inside func(string) bool
	left   *budget

	values    map[string][]string
	functions map[string][]function
	traps     []string
	done      map[string]bool

	// known grows with every new value and function, deep is how many calls
	// stand in each other.
	known, deep int
}

// mostBodies is how many bodies a function is held to have: a line may write
// one twice (if a; then f() { ...; }; else f() { ...; }; fi), and which of them
// is called is not worked out.
const mostBodies = 4

// function is the body of one: its commands, or its text in PowerShell.
type function struct {
	commands []*lineCommand
	text     string
}

// run follows commands from a place, and says where the line is after them
// and why goal mode asks, if it does.
func (w *lineWalk) run(commands []*lineCommand, at place) (place, string) {
	var (
		kind, inside, left = w.kind, w.inside, w.left
		outer              []place
		plain              []*lineCommand
		cases              = 0
	)

	// A pipe goes on through { }.
	for _, c := range commands {
		if c.bracket != '{' && c.bracket != '}' {
			plain = append(plain, c)
		}
	}

	before := -1

	for i, c := range commands {
		if c.bracket == '{' || c.bracket == '}' {
			continue
		}

		before++

		switch {
		case c.bracket == '(':
			outer = append(outer, at)

			continue
		case c.bracket == ')':
			// "clean)" of a case closes none.
			if cases == 0 && len(outer) > 0 {
				at, outer = outer[len(outer)-1], outer[:len(outer)-1]
			}

			continue
		}

		if !w.keepFunction(commands, i) {
			return at, AskDeleting
		}

		// The folder is gone through again for each command in it.
		if !left.builds(len(at.dir)) {
			return at, AskDeleting
		}

		for _, inner := range c.inner {
			if why := lineAsks(inner, kind, at.dir, w.depth+1, inside, left); why != "" {
				return at, why
			}
		}

		readings, readable := withValues(c.words, w.values, left)
		if !readable {
			return at, AskDeleting
		}

		from := at

		for n, argv := range readings {
			w.known += setValues(argv, w.values)

			command, _ := pastShellWords(argv, true)
			if len(command) == 0 {
				continue
			}

			program := ProgramName(command[0])

			// "cd.." and "D:" are commands of cmd, and of PowerShell too.
			if kind != posixLine {
				switch word := strings.ToLower(command[0]); {
				case toADrive(word):
					if !onADrive(at.dir) || !strings.EqualFold(at.dir[:2], word) {
						at = place{before: at.dir}
					}

					continue
				case kind != pwshLine && gluedChange.MatchString(word), word == "cd..", word == `cd\`:
					end := strings.IndexAny(word, `./\`)
					program = word[:end]
					command = append([]string{program, command[0][end:]}, command[1:]...)
				}
			}

			if len(w.functions[program]) > 0 {
				after, why := w.call(program, at)
				if why != "" {
					return at, why
				}

				// Where it leads back in is not believed.
				if inside == nil || !inside(after.dir) {
					at = after
				}
			}

			switch {
			case program == "case":
				cases++
			case program == "esac":
				cases = max(0, cases-1)
			case program == "eval", runsItsWords(program) && kind == pwshLine && len(command) > 1:
				if why := lineAsks(strings.Join(pastCommandSwitch(command[1:]), " "), kind, at.dir, w.depth+1, inside, left); why != "" {
					return at, why
				}

				continue
			case program == "trap":
				if line := trapLine(command[1:]); line != "" {
					// Those before it were judged from here already.
					if !slices.Contains(w.traps, line) {
						w.traps = append(w.traps, line)
					}

					if why := w.trapped(at, slices.Index(w.traps, line)); why != "" {
						return at, why
					}
				}

				continue
			case goesElsewhere[program]:
				// Of several values the one that leads out counts.
				if to := from.after(program, command[1:], kind); n == 0 || inside == nil || !inside(to.dir) {
					at = to
				}

				if why := w.trapped(at, 0); why != "" {
					return at, why
				}

				continue
			}

			if of, reads := readsCommands(command); reads {
				for _, doc := range append(slices.Clone(c.docs), w.handed(plain, before)...) {
					if why := lineAsks(doc, of, at.dir, w.depth+1, inside, left); why != "" {
						return at, why
					}
				}
			} else if shellNames[program] {
				for _, doc := range c.docs {
					if why := lineAsks(doc, posixLine, at.dir, w.depth+1, inside, left); why != "" {
						return at, why
					}
				}
			}

			// Named in full, it is the same from every folder.
			where := at.dir
			if namedInFull(pastWrappers(command), inside) {
				where = w.dir
			}

			if why := commandAsks(commandArgs{Argv: withoutBranches(argv, left), Dir: where, inCmd: kind == batchLine || kind == programLine}, false, w.depth+1, inside, left); why != "" {
				return at, why
			}

			if takesItsPathsFromAPipe(command, c, kind) {
				texts, known := fedFromInside(plain, before, at.dir, inside, left)
				if !known && destructive(command, false, 0, left) != "" {
					return at, AskDeleting
				}

				if why := w.handedOn(command, texts, at); why != "" {
					return at, why
				}
			}
		}
	}

	return at, ""
}

// keepFunction remembers the function whose name stands at a place in a line:
// f() { ...; }, function f { ...; }. What it does is judged where it is
// written, and again from each folder it is called in. False is the end of
// the count.
func (w *lineWalk) keepFunction(commands []*lineCommand, at int) bool {
	words := commands[at].words
	if len(words) == 0 || len(words) > 3 {
		return true
	}

	named := words[0] == "function" && len(words) > 1
	name := ProgramName(plainWord(words[0]))

	if named {
		name = ProgramName(plainWord(words[1]))
	}

	if w.kind == pwshLine {
		if named && len(commands[at].inner) > 0 {
			w.keep(name, function{text: commands[at].inner[0]})
		}

		return true
	}

	from, sign := at+1, byte(0)

	if from+1 < len(commands) && commands[from].bracket == '(' && commands[from+1].bracket == ')' {
		named, from = named || len(words) == 1, from+2
	}

	if !named || from >= len(commands) {
		return true
	}

	switch commands[from].bracket {
	case '{':
		sign = '}'
	case '(':
		sign = ')'
	default:
		return true
	}

	end, open := from+1, 1

	for ; end < len(commands); end++ {
		switch commands[end].bracket {
		case commands[from].bracket:
			open++
		case sign:
			open--
		}

		if open == 0 {
			break
		}
	}

	w.keep(name, function{commands: commands[from+1 : end]})

	return w.left.builds(32 * (end - from))
}

// call is what a function does, called from a place, and where the line is
// then. The same call is judged once.
func (w *lineWalk) call(name string, at place) (place, string) {
	if !w.once(name, at) {
		return at, ""
	}

	if w.deep++; w.deep > mostDeep {
		return at, AskDeleting
	}

	defer func() { w.deep-- }()

	from := at

	for _, body := range slices.Clone(w.functions[name]) {
		if body.commands == nil {
			if why := lineAsks(body.text, w.kind, from.dir, w.depth+1, w.inside, w.left); why != "" {
				return at, why
			}

			continue
		}

		after, why := w.run(body.commands, from)
		if why != "" {
			return at, why
		}

		if w.inside == nil || !w.inside(after.dir) {
			at = after
		}
	}

	return at, ""
}

// trapped judges what the traps run, from one of them on, from the folder the
// line is in.
func (w *lineWalk) trapped(at place, first int) string {
	for n := first; n < len(w.traps); n++ {
		line := w.traps[n]

		if !w.left.takes() {
			return AskDeleting
		}

		if !w.once("trap "+line, at) {
			continue
		}

		if w.deep++; w.deep > mostDeep || !w.left.takes(line) {
			return AskDeleting
		}

		_, why := w.run(lineWords(line, w.kind), at)
		w.deep--

		if why != "" {
			return why
		}
	}

	return ""
}

// once is whether something is judged from this folder for the first time,
// with the settings and functions there are.
func (w *lineWalk) once(what string, at place) bool {
	w.left.builds(len(what))

	key := strings.Join([]string{what, at.dir, at.before, strconv.Itoa(w.known)}, "\x00")
	if w.done[key] {
		return false
	}

	if w.done == nil {
		w.done = map[string]bool{}
	}

	w.done[key] = true

	return true
}

// handed is what the commands before a shell in a pipe write into it, as far
// as it stands in the line.
func (w *lineWalk) handed(commands []*lineCommand, last int) []string {
	return writtenInto(commands, last, func(words []string) [][]string {
		readings, _ := withValues(words, w.values, w.left)

		return readings
	})
}

// handedOn is why goal mode asks about what xargs runs once the names written
// into it stand in its command, taken apart as xargs does.
func (w *lineWalk) handedOn(command, texts []string, at place) string {
	if command = pastWrappers(command); len(texts) == 0 || len(command) == 0 || ProgramName(command[0]) != "xargs" {
		return ""
	}

	h := xargsHands(command[1:])

	var names []string
	for _, text := range texts {
		names = append(names, h.names(text)...)
	}

	written := 0
	for _, word := range h.command {
		written += len(word) + 32
	}

	if h.put != "" && !w.left.builds(written*len(names)) {
		return AskDeleting
	}

	for _, argv := range h.runs(names) {
		if why := commandAsks(commandArgs{Argv: argv, Dir: at.dir}, false, w.depth+1, w.inside, w.left); why != "" {
			return why
		}
	}

	return ""
}

// namedInFull is whether a command deletes only what it names with its whole
// path in the goal's folder.
func namedInFull(argv []string, inside func(string) bool) bool {
	if len(argv) == 0 || !slices.Contains([]string{"rm", "unlink", "shred"}, ProgramName(argv[0])) {
		return false
	}

	named := false

	for _, arg := range argv[1:] {
		if strings.HasPrefix(arg, "-") {
			continue
		}

		if named = filepath.IsAbs(arg) && inside != nil && insideTheGoal(arg, "", true, inside); !named {
			return false
		}
	}

	return named
}

// withoutBranches is a git command that works on commits and branches with
// the ones another command works out taken as names: "git push --force origin
// $(git branch --show-current)" deletes no file anywhere.
func withoutBranches(argv []string, left *budget) []string {
	at := slices.IndexFunc(argv, func(word string) bool { return ProgramName(word) == "git" })
	if at < 0 || at+2 >= len(argv) || destructive(argv[:at], false, 0, left) != "" {
		return argv
	}

	switch argv[at+1] {
	case "reset", "branch", "push":
	default:
		return argv
	}

	out := slices.Clone(argv)

	for i := at + 2; i < len(out); i++ {
		if out[i] == workedOut {
			out[i] = "HEAD"
		}
	}

	return out
}

/*
 * withValues is a command's words as the shell would run them: braces spelled
 * out, and the settings the line itself has made filled in, once for each
 * value they were given. What that comes to is counted before it is written
 * out. readable is false for a command that is itself a setting with more
 * values than are followed, and when the count is used up.
 */
func withValues(words []string, values map[string][]string, left *budget) (readings [][]string, readable bool) {
	var names []string

	for _, word := range words {
		for rest := word; ; {
			start := strings.IndexAny(rest, setting+settingQuoted)
			if start < 0 {
				break
			}

			end := start + strings.Index(rest[start:], setEnd)
			if end < start {
				break
			}

			if name := rest[start+1 : end]; len(values[name]) > 0 && len(names) < 4 && !slices.Contains(names, name) {
				names = append(names, name)
			}

			rest = rest[end+1:]
		}
	}

	filled := [][]string{words}

	for _, name := range names {
		if len(values[name]) > mostValues || len(filled)*len(values[name]) > 4*mostValues {
			if strings.HasPrefix(words[0], setting+name) || strings.HasPrefix(words[0], settingQuoted+name) {
				return nil, false
			}

			continue
		}

		if !left.builds(filledLength(filled, name, values[name])) {
			return nil, false
		}

		var next [][]string

		for _, value := range values[name] {
			for _, reading := range filled {
				next = append(next, withValue(reading, name, value))
			}
		}

		filled = next
	}

	for _, reading := range filled {
		var argv []string

		for _, word := range reading {
			for _, one := range spelledOut(word, left) {
				argv = append(argv, plainWord(one))
			}

			if len(argv) > 4*mostWords && len(argv) > 4*len(reading) {
				argv = append(argv, workedOut)

				break
			}
		}

		readings = append(readings, argv)
	}

	return readings, !left.spent()
}

// filledLength is how much is written when a setting is filled in with each
// of its values in each of these readings.
func filledLength(readings [][]string, name string, values []string) int {
	long, words := 0, 0
	for _, value := range values {
		long += len(value)
		words += len(value) / 2
	}

	total := 0

	for _, reading := range readings {
		for _, word := range reading {
			// A word itself takes sixteen bytes, and more to put in.
			total += len(values) * (len(word) + 32)

			if n := strings.Count(word, name+setEnd); n > 0 {
				total += n*long + 16*words
			}
		}
	}

	return total
}

// withValue is the words with one setting filled in. Alone and without
// quotes it is as many words as its value has.
func withValue(words []string, name, value string) []string {
	var out []string

	fill := strings.NewReplacer(setting+name+setEnd, value, settingQuoted+name+setEnd, value)

	for i, word := range words {
		if word == setting+name+setEnd || (i == 0 && word == settingQuoted+name+setEnd) {
			out = append(out, strings.Fields(value)...)
		} else if strings.Count(word, name+setEnd)*len(value) > 16*longestValue {
			out = append(out, workedOut)
		} else {
			out = append(out, fill.Replace(word))
		}
	}

	return out
}

// setValues keeps the settings a command makes: A=1, export A=1. added is how
// many values are new.
func setValues(argv []string, values map[string][]string) (added int) {
	for _, word := range argv {
		switch word {
		case "export", "local", "declare", "readonly", "typeset", "then", "else", "do", "if", "&&":
			continue
		}

		if !setsAVariable.MatchString(word) {
			return added
		}

		name, value, _ := strings.Cut(word, "=")

		// One that has grown long (A="$A$A") is not followed further.
		if len(value) > longestValue {
			values[strings.TrimSuffix(name, "+")] = make([]string, mostValues+1)
			added++

			continue
		}

		if name = strings.TrimSuffix(name, "+"); len(values[name]) <= mostValues && !slices.Contains(values[name], value) {
			values[name] = append(values[name], value)
			added++
		}
	}

	return added
}

// keep adds one body of a function.
func (w *lineWalk) keep(name string, body function) {
	if w.functions == nil {
		w.functions = map[string][]function{}
	}

	if bodies := w.functions[name]; len(bodies) >= mostBodies {
		w.functions[name] = append(slices.Clone(bodies[1:]), body)
	} else {
		w.functions[name] = append(bodies, body)
	}

	w.known++
}

// goesElsewhere are the commands that change the folder the line is in.
var goesElsewhere = map[string]bool{"cd": true, "chdir": true, "pushd": true, "popd": true, "set-location": true, "sl": true, "push-location": true, "pop-location": true}

// after is the place a line is in after such a command.
func (p place) after(program string, args []string, kind byte) place {
	to := place{before: p.dir, pushed: slices.Clone(p.pushed)}

	if program == "popd" || program == "pop-location" {
		if last := len(to.pushed) - 1; last >= 0 {
			to.dir, to.pushed = to.pushed[last], to.pushed[:last]
		}

		return to
	}

	if program == "pushd" || program == "push-location" {
		if len(to.pushed) < mostValues {
			to.pushed = append(to.pushed, p.dir)
		} else {
			to.pushed = nil
		}
	}

	// To cmd all that is written is one name, spaces and all, and without /d it
	// stays on the drive it is on.
	if batch := kind == batchLine || kind == programLine; batch && len(args) > 0 {
		words := slices.DeleteFunc(slices.Clone(args), func(word string) bool { return strings.EqualFold(word, "/d") })
		stays := program != "pushd" && len(words) == len(args)
		args = []string{strings.Join(words, " ")}

		switch {
		case len(words) == 0:
			return p
		case strings.Contains(args[0], "!"), namesOnlyDots(args[0]):
			return to
		case stays && len(args[0]) > 1 && args[0][1] == ':' && (!onADrive(p.dir) || !strings.EqualFold(p.dir[:2], args[0][:2])):
			return to
		}
	}

	for _, arg := range args {
		switch {
		case kind == pwshLine && len(arg) > 2 && strings.HasPrefix(strings.ToLower(arg), "-s"), kind == pwshLine && strings.LastIndexByte(arg, ':') > 1:
			// A place kept by its name, or no folder at all (Env:).
			return to
		case kind == pwshLine && namesOnlyDots(arg):
			return to
		case arg == "-":
			to.dir = p.before

			return to
		case strings.HasPrefix(arg, "-"), (kind == batchLine || kind == programLine) && strings.EqualFold(arg, "/d"):
			continue
		case strings.ContainsAny(arg, "*?["):
			return to
		}

		to.dir, _ = whereIs(arg, p.dir)

		return to
	}

	// Alone it goes home; in cmd it only says where it is.
	if kind == batchLine || kind == programLine {
		return p
	}

	return to
}

// takesItsPathsFromAPipe is whether what a command works on is handed to it:
// by xargs, or by a pipe of PowerShell.
func takesItsPathsFromAPipe(argv []string, c *lineCommand, kind byte) bool {
	if kind == pwshLine {
		switch ProgramName(argv[0]) {
		case "remove-item", "ri", "rm", "del", "erase", "rd", "rmdir", "clear-content", "clc":
			return c.piped
		}

	}

	argv = pastWrappers(argv)

	return len(argv) > 0 && ProgramName(argv[0]) == "xargs"
}

// pastWrappers is a command without what only stands in front of it, up to
// the shell, xargs or program of its own.
func pastWrappers(argv []string) []string {
	for range mostDeep {
		if rest, stripped := pastShellWords(argv, false); stripped {
			argv = rest

			continue
		}

		if len(argv) == 0 || slices.Contains([]string{"xargs", "find", "fd", "fdfind", "forfiles"}, ProgramName(argv[0])) {
			break
		}

		if _, _, line := lineGiven(argv); line {
			break
		}

		inner, was := insideOf(append([]string{ProgramName(argv[0])}, argv[1:]...))
		if !was {
			break
		}

		argv = inner
	}

	return argv
}

// readsNamesFromAFile is whether xargs is told a file to read (-a list, -ra
// list, --arg-file=list). words are its own, or a command it stands in.
func readsNamesFromAFile(words []string) bool {
	if at := slices.IndexFunc(words, func(word string) bool { return ProgramName(word) == "xargs" }); at >= 0 {
		words = words[at+1:]
	}

	return xargsHands(words).fromAFile
}

// optionsOfFilters are the letters that take a value and the words of the
// filters names may go through on their way.
var optionsOfFilters = map[string]string{"grep": "efABCmdD", "egrep": "efABCmdD", "fgrep": "efABCmdD", "rg": "efABCmgtTjEMr", "sort": "ktoST", "uniq": "fsw", "head": "nc", "tail": "ncs"}

// readsAFile is whether such a filter is given a file, which it then reads and
// not what is written into it.
func readsAFile(program string, args []string) bool {
	valued, known := optionsOfFilters[program]
	if !known {
		return false
	}

	// The first word of grep is what it looks for, unless an option said so.
	pattern := strings.Contains(program, "grep") || program == "rg"

	for i := 0; i < len(args); i++ {
		switch word := args[i]; {
		case word == "-":
		case word == "--":
			rest := len(args) - i - 1

			return rest > 1 || rest == 1 && !pattern
		case strings.HasPrefix(word, "--files0"):
			return true
		case strings.HasPrefix(word, "--"):
			pattern = pattern && !strings.HasPrefix(word, "--regexp") && !strings.HasPrefix(word, "--file")
		case strings.HasPrefix(word, "-"):
			if at := strings.IndexAny(word[1:], valued); at >= 0 {
				pattern = pattern && word[at+1] != 'e' && word[at+1] != 'f'

				if at+2 == len(word) {
					i++
				}
			}
		case pattern:
			pattern = false
		default:
			return true
		}
	}

	return false
}

// putsNamesIn is whether xargs writes a name into a longer word of its command:
// {}/x, sh -c "cd {}".
func putsNamesIn(words []string) bool {
	at := slices.IndexFunc(words, func(word string) bool { return ProgramName(word) == "xargs" })
	if at < 0 {
		return false
	}

	h := xargsHands(words[at+1:])

	return h.put != "" && slices.ContainsFunc(h.command, func(word string) bool { return word != h.put && strings.Contains(word, h.put) })
}

// longFor is whether one of the words is this long option, or the beginning
// of it that is enough.
func longFor(args []string, option string, enough int) bool {
	return slices.ContainsFunc(args, func(word string) bool { return len(word) >= enough && strings.HasPrefix(option, word) })
}

/*
 * fedFromInside is whether what a pipe hands to its last command are names
 * from the goal's folder: found or listed there, or written in the line, and
 * on the way only sorted and picked from.
 */
func fedFromInside(commands []*lineCommand, last int, dir string, inside func(string) bool, left *budget) (texts []string, known bool) {
	first := last

	for first > 0 && commands[first].piped && commands[first-1].bracket == 0 {
		first--
	}

	if first == last || commands[first].piped || commands[last].fed || dir == "" {
		return nil, false
	}

	runs := asWritten(commands[last].words)
	if readsNamesFromAFile(runs) {
		return nil, false
	}

	for i := first; i < last; i++ {
		var words []string

		for _, word := range commands[i].words {
			for _, one := range spelledOut(word, left) {
				words = append(words, plainWord(one))
			}
		}

		// What stands behind a condition of cmd may not run at all.
		if len(words) > 0 && strings.EqualFold(words[0], "if") && len(pastCondition(words[1:])) < len(words)-1 {
			return nil, false
		}

		if words = pastWrappers(words); len(words) == 0 || (i > first && commands[i].fed) {
			return nil, false
		}

		program, args := ProgramName(words[0]), words[1:]

		if i > first {
			switch program {
			case "grep", "egrep", "fgrep", "rg", "sort", "uniq", "head", "tail", "where-object", "where", "?", "select-object":
				if strings.Contains(lettersOf(args), "o") || slices.Contains(args, "--only-matching") || readsAFile(program, args) {
					return nil, false
				}

				continue
			}

			return nil, false
		}

		letters := lettersOf(args)

		switch program {
		case "ls", "dir", "get-childitem", "gci":
			// Between two folders ls and dir leave a line empty, which is a name
			// for an xargs that is told to end one at a line.
			if (program == "ls" || program == "dir") && !strings.Contains(letters, "d") && (len(args) > 1 || strings.ContainsAny(strings.Join(args, " "), "*?[") || strings.Contains(letters, "R") || longFor(args, "--recursive", len("--rec"))) {
				texts = append(texts, "\n\n")
			}

			// And with -a the folder above is among the names. Alone it is
			// nothing rm takes.
			if (program == "ls" || program == "dir") && (strings.ContainsAny(letters, "af") || longFor(args, "--all", len("--al"))) && putsNamesIn(runs) {
				texts = append(texts, "..\n")
			}
		case "echo", "printf":
			text, plain := writes(program, args)
			if !plain {
				return nil, false
			}

			texts = append(texts, text)

			// How printf writes it; the names come after it.
			if program == "printf" && len(args) > 1 && !strings.ContainsAny(args[0], "/.") {
				args = args[1:]
			}
		case "find", "fd":
			for _, arg := range args {
				if strings.HasPrefix(arg, "-exec") || strings.HasPrefix(arg, "-ok") || strings.HasPrefix(arg, "-printf") || strings.HasPrefix(arg, "-files") {
					return nil, false
				}
			}

			// What a command it runs writes are no names.
			if program == "fd" && handsNames(program, args, false) != nil {
				return nil, false
			}

			// Then it says every name in full.
			if program == "fd" && (strings.Contains(letters, "a") || slices.Contains(args, "--absolute-path")) {
				texts = append(texts, dir)
			}
		case "grep", "rg":
			if !strings.ContainsAny(letters, "lL") {
				return nil, false
			}
		case "git":
			if !slices.Contains(args, "ls-files") && !slices.Contains(args, "--name-only") {
				return nil, false
			}
		default:
			return nil, false
		}

		for n, arg := range args {
			if strings.HasPrefix(arg, "-") || !looksLikePath(arg) {
				continue
			}

			if !insideTheGoal(arg, dir, spelled(program, args, n), inside) {
				return nil, false
			}

			if program != "echo" && program != "printf" && spelled(program, args, n) {
				texts = append(texts, arg)
			}
		}
	}

	return texts, true
}

// writes is the text echo or printf writes. plain is false for one with signs
// written by their numbers, or cut short: what that comes to is not worked out.
func writes(program string, args []string) (text string, plain bool) {
	if program == "printf" {
		if len(args) == 0 {
			return "", true
		}

		// printf '%s\0' a b ends each name for xargs -0. The words after the
		// first are written as they stand.
		args = append([]string{nulWritten.ReplaceAllString(args[0], nul+"$1")}, args[1:]...)

		how := strings.NewReplacer("%s", "", "%d", "", "%%", "").Replace(args[0])
		text = printfWrites(args)

		return text, !strings.Contains(how, "%") && !signByNumber.MatchString(text)
	}

	for len(args) > 0 && len(args[0]) > 1 && args[0][0] == '-' && strings.Trim(args[0][1:], "neE") == "" {
		args = args[1:]
	}

	text = endsOfLines.Replace(strings.Join(args, " "))

	return text, !signByNumber.MatchString(text)
}

// nulWritten is the sign that ends a name, as printf is told to write it.
var nulWritten = regexp.MustCompile(`\\0(?:00)?([^0-9]|$)`)

// signByNumber is a sign written by its number: \x2f, \057. In a path of Windows
// it is the name of a folder.
var signByNumber = regexp.MustCompile(`(?:^|[^:])\\[0-7xuU]`)

// onADrive is whether a folder is one of Windows, by its name.
func onADrive(dir string) bool {
	return len(dir) > 2 && dir[1] == ':' && (dir[2] == '\\' || dir[2] == '/')
}

// whereIs is the place a path names, seen from dir. ok is false for one the
// shell fills in, one longer than any disk takes, or one that is seen from a
// folder nobody could read.
func whereIs(p, dir string) (string, bool) {
	// "~" is the home folder to the shell, not a folder called "~" here.
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := account.Home()
		if err != nil {
			return "", false
		}

		p = filepath.Join(home, p[1:])
	}

	// Other ways of naming a folder the shell fills in, somebody else's home
	// (~you) among them: not worked out here.
	if strings.ContainsAny(p, "$%") || strings.HasPrefix(p, "~") {
		return "", false
	}

	// The folder a drive is in is not known, and of the goal's own it need not
	// be the one the line is in.
	if driveAlone.MatchString(p) {
		return "", false
	}

	// Both signs part folders on a drive, on whatever system this is read.
	if onADrive(p) {
		p = strings.ReplaceAll(p, `\`, "/")
	}

	if !filepath.IsAbs(p) && !(len(p) > 2 && p[1] == ':') || onADrive(dir) && strings.HasPrefix(p, "/") {
		if dir == "" {
			return "", false
		}

		// On a drive of Windows both signs part folders, and a path that
		// begins with one begins where the drive does.
		if onADrive(dir) {
			p = strings.ReplaceAll(p, `\`, "/")

			switch {
			case strings.HasPrefix(p, "//"):
				return filepath.Clean(p), len(p) <= longestValue
			case strings.HasPrefix(p, "/"):
				dir = dir[:2]
			}

			dir = strings.ReplaceAll(dir, `\`, "/")
		}

		p = filepath.Join(dir, p)
	}

	if p = filepath.Clean(p); len(p) > longestValue {
		return "", false
	}

	// Written as Windows writes it.
	if onADrive(p) {
		p = strings.ReplaceAll(p, "/", `\`)
	}

	return p, true
}

// spelled is whether the shell spells out * and ? in a command's word. What
// find looks for ("-name '.*'") it spells out itself, and leads nowhere else.
func spelled(program string, args []string, at int) bool {
	if program != "find" {
		return true
	}

	for _, arg := range args[:at] {
		if strings.HasPrefix(arg, "-") && arg != "-L" && arg != "-H" && arg != "-P" {
			return false
		}
	}

	return true
}

// insideTheGoal is whether a path a deletion names is in the goal's folder
// for certain. globs says the shell spells out * and ? in it.
func insideTheGoal(p, dir string, globs bool, inside func(string) bool) bool {
	if globs && strings.ContainsAny(p, "*?[") {
		// ".*" is ".." as well; "*" is no name that begins with a dot.
		for _, part := range strings.Split(p, "/") {
			if !strings.HasPrefix(part, ".") || !strings.ContainsAny(part, "*?[") {
				continue
			}

			if up, err := path.Match(strings.ReplaceAll(part, "[!", "[^"), ".."); up || err != nil {
				return false
			}
		}
	}

	at, ok := whereIs(p, dir)

	return ok && inside(at)
}
