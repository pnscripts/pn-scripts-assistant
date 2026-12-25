package tools

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

/*
 * The few things that are always put to the owner.
 *
 * Freedom decides how much the assistant may do without asking, and on "never
 * stop" the answer is everything — its owner chose that, and it holds for
 * files, commands and mail. It does not hold for five things, because each of
 * them is its owner's in a way a file is not: putting software on the
 * machine, switching on an integration that runs as its own program or talks
 * to somebody else's server, connecting an account, spending money, and
 * writing a permanent member of the organisation who will act in its name
 * from then on. Each changes what the assistant is, rather than what it did
 * this afternoon.
 *
 * So a tool that does one of those says so, per call, and the loop asks
 * whatever the setting — the one place a standing yes is not enough. Refusals
 * still come first: a tool its owner has refused stays refused.
 */
type Consenting interface {
	// Consent is why this call must be put to the owner whatever has been
	// allowed, in a few words, or empty when this call is not one of those.
	Consent(args json.RawMessage) string
}

// ConsentFor is a call's reason to be asked about, or empty.
func ConsentFor(t Tool, args json.RawMessage) string {
	if c, ok := t.(Consenting); ok {
		return orAsk("consent", Unread, func() string { return c.Consent(args) })
	}

	return ""
}

/*
 * What else is always asked, after an audit found it was not: on "never stop"
 * a message went out, a model downloaded and a folder was deleted with nobody
 * asked. Each of these is its owner's the way installing is — something said
 * in their name, something put on or taken off their machine, something that
 * cannot be put back.
 */

func (SendEmail) Consent(json.RawMessage) string { return "sending a message in your name" }

func (InstallPart) Consent(json.RawMessage) string { return "installing software" }

func (InstallModel) Consent(json.RawMessage) string { return "downloading a model onto this machine" }

func (RemovePart) Consent(json.RawMessage) string { return "removing software from this machine" }

// Consent is asked of a command that cannot be taken back (see Destructive),
// and of one that installs a program or removes one (see Installs).
func (RunCommand) Consent(raw json.RawMessage) string {
	var a commandArgs

	json.Unmarshal(raw, &a)

	left := budgetFor(a.Argv)

	if why := destructive(a.Argv, false, 0, left); why != "" {
		return why
	}

	return installs(a.Argv, false, false, 0, left)
}

/*
 * Destructive is why a command cannot be undone, or empty.
 *
 * Not every command that changes something — those ask or not as their owner
 * has said — but the ones whose change is gone for good: deleting, rewriting
 * history, overwriting a disk, stopping programs, doing any of it as root.
 * "Put it back" can restore a file this program wrote; it cannot restore one
 * rm removed.
 */
func Destructive(argv []string) string {
	return destructive(argv, false, 0, budgetFor(argv))
}

func destructive(argv []string, text bool, depth int, left *budget) string {
	if len(argv) == 0 {
		return ""
	}

	if depth > mostDeep || !left.command(argv) {
		return Unread
	}

	program := ProgramName(argv[0])
	args := argv[1:]

	// Before what it starts is looked at: "start -verb runas" is about how.
	if why := windowsDestructive(program, args); why != "" {
		return why
	}

	/*
	 * A shell handed its program as a string is judged by that program.
	 *
	 * "bash -c 'rm -rf ~/Documents'" used to read as bash, which deletes
	 * nothing; and on Windows every deletion is a command of cmd or
	 * PowerShell, never a program of its own. Found by the 1.0 security
	 * review. An encoded PowerShell command cannot be read at all, so it is
	 * asked about as what it might be. And what only stands in front of a
	 * command (env, nice, "A=1", "then") is read past: see commandsIn.
	 */
	if commands, hidden, ok := commandsIn(argv, text); ok {
		if hidden {
			return HiddenCommand
		}

		// Once for all of them: a long line may hold thousands.
		text = text || readsALine(argv)

		for _, command := range commands {
			if why := destructive(command, text, depth+1, left); why != "" {
				return why
			}
		}

		return ""
	}

	has := func(flags ...string) bool {
		for _, a := range args {
			for _, f := range flags {
				if a == f {
					return true
				}

				// Bundled short flags: -rf holds -r.
				if len(f) == 2 && f[0] == '-' && f[1] != '-' && strings.HasPrefix(a, "-") &&
					!strings.HasPrefix(a, "--") && strings.ContainsRune(a[1:], rune(f[1])) {
					return true
				}
			}
		}

		return false
	}

	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}

	switch program {
	case "sudo", "pkexec", "su", "doas", "runuser", "run0":
		return "it runs as the administrator"
	case "rm", "unlink", "shred", "srm":
		return "it deletes files for good"
	case "dd", "wipefs", "fdisk", "parted", "sgdisk", "truncate", "blkdiscard":
		return "it overwrites data in place"
	case "kill", "pkill", "killall":
		return "it stops programs"
	case "find":
		if has("-delete") || strings.Contains(strings.Join(args, " "), "-exec rm") {
			return "it deletes files for good"
		}

		commands, _ := findRuns(args)

		for _, command := range commands {
			if why := destructive(command, text, depth+1, left); why != "" {
				return why
			}
		}
	case "fd", "fdfind", "forfiles":
		if h := handsNames(program, args, text); h != nil {
			for _, command := range h.commands {
				if why := destructive(command, text, depth+1, left); why != "" {
					return why
				}
			}
		}
	case "chmod", "chown", "chgrp":
		if has("-R", "--recursive") {
			return "it changes permissions on a whole tree"
		}
	case "systemctl":
		switch sub {
		case "stop", "disable", "mask", "kill", "poweroff", "reboot", "halt":
			return "it stops or disables a service"
		}
	case "shutdown", "reboot", "poweroff", "halt":
		return "it turns the machine off"
	case "git":
		for i, a := range args {
			if strings.HasPrefix(a, "-") {
				continue
			}

			if i > 0 && (args[i-1] == "-C" || args[i-1] == "-c") {
				continue
			}

			sub = a

			break
		}

		// And with the options in front that take the next word: --git-dir x.
		command, behind := gitCommand(args)
		is := func(names ...string) bool { return slices.Contains(names, sub) || slices.Contains(names, command) }

		switch {
		case is("reset") && has("--hard"):
			return "it throws away uncommitted work"
		case is("clean") && has("-f", "--force"):
			return "it deletes untracked files for good"
		case is("push") && has("-f", "--force", "--force-with-lease", "--delete", "-d"):
			return "it rewrites or deletes history somewhere else"
		case is("branch") && has("-D"):
			return "it deletes a branch that may not be merged"
		case sub == "stash" && len(args) > 1 && (args[1] == "drop" || args[1] == "clear"),
			command == "stash" && (behind == "drop" || behind == "clear"):
			return "it throws away stashed work"
		case is("checkout") && has("--", "-f", "--force"), is("restore") && !has("--staged"):
			return "it throws away uncommitted changes"
		case is("filter-branch", "filter-repo"):
			return "it rewrites history"
		}
	}

	if strings.HasPrefix(program, "mkfs") {
		return "it formats a disk"
	}

	return ""
}

// gitValued are the options before a git command that take the next word.
var gitValued = map[string]bool{"-C": true, "-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true,
	"--super-prefix": true, "--config-env": true, "--attr-source": true}

// gitCommand is what git is told to do (stash) and the first word behind it
// that is no option (drop).
func gitCommand(args []string) (command, behind string) {
	for i := 0; i < len(args); i++ {
		switch {
		case strings.HasPrefix(args[i], "-"):
			if command == "" && gitValued[args[i]] {
				i++
			}
		case command == "":
			command = args[i]
		default:
			return command, args[i]
		}
	}

	return command, ""
}

// HiddenCommand is why a command whose program cannot be read is asked about.
const HiddenCommand = "it runs a hidden command that cannot be read, so it may change the whole system"

/*
 * ProgramName is a program's own name, the same on every system: no folder
 * (either slash), no .exe, lower case — "C:\\Windows\\System32\\cmd.exe" is cmd.
 */
func ProgramName(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		path = path[i+1:]
	}

	path = strings.ToLower(path)

	for _, ext := range []string{".exe", ".com", ".bat", ".cmd"} {
		path = strings.TrimSuffix(path, ext)
	}

	return path
}

/*
 * Inline is the program a shell was handed as a string, split into the
 * commands the shell would run: sh/bash/zsh -c, cmd /c, powershell -Command
 * (or no flag at all, which is the same thing to PowerShell). hidden is an
 * encoded PowerShell command, which cannot be read. ok is false when argv is
 * not such a call.
 *
 * The split is deliberately generous — on ; & | newlines, $( ` ( ) { } — so a
 * command hidden in a substitution or a script block is still seen. Quotes are
 * dropped rather than parsed: the question is only which programs appear.
 */
func Inline(argv []string) (commands [][]string, hidden bool, ok bool) {
	script, hidden, ok := scriptOf(argv)
	if hidden || !ok {
		return nil, hidden, ok
	}

	commands = readBothWays(script)

	if ProgramName(argv[0]) == "cmd" {
		fresh := newCommands(commands)

		for _, line := range append(cmdSeparated(script), cmdSeparated(asItStood(script))...) {
			if found := fresh(readBothWays(line)); len(found) > 0 {
				commands = append(append(commands, []string{"deactivate"}), found...)
			}
		}
	}

	// A line that stood in quotes in another ("C:\Program Files\Git\bin\bash.exe"
	// -c "rm -rf x") was one word of it.
	if line := asItStood(script); line != script && holdsALine(script) {
		fresh := newCommands(commands)

		for _, line := range linesInQuotes(line) {
			if found := fresh(readBothWays(line)); len(found) > 0 {
				commands = append(append(commands, []string{"deactivate"}), found...)
			}
		}
	}

	return commands, false, true
}

// linesInQuotes is a line that stood in quotes, as in '...' and as in "...",
// where a \ stood before each quote of its own.
func linesInQuotes(line string) []string {
	if plain := strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(line); strings.Contains(line, `\"`) {
		return []string{plain, line}
	}

	return []string{line}
}

// holdsALine is whether the first word of a line stood in quotes with a space
// in it, so it may be a line itself.
func holdsALine(line string) bool {
	line = strings.TrimLeft(line, " \t\r\n\"'\\@")
	if end := strings.IndexAny(line, " \t\r\n"); end >= 0 {
		line = line[:end]
	}

	return strings.ContainsAny(line, string([]rune{firstLetter + ' ', firstLetter + '\t', firstLetter + '\n'}))
}

// scriptOf is the program a shell was handed as a string, as it was handed.
func scriptOf(argv []string) (script string, hidden bool, ok bool) {
	if len(argv) < 2 {
		return "", false, false
	}

	program := ProgramName(argv[0])
	args := argv[1:]

	// busybox is a shell only when its shell is named: "busybox find -exec"
	// holds a "c" too.
	if program == "busybox" {
		if !shellNames[ProgramName(args[0])] {
			return "", false, false
		}

		program = "sh"
	}

	switch program {
	case "sh", "bash", "dash", "zsh", "fish", "ksh", "ash":
		for i, a := range args {
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a[1:], 'c') && i+1 < len(args) {
				script = args[i+1]
				ok = true

				break
			}
		}
	case "cmd":
		for i, a := range args {
			if l := strings.ToLower(a); l == "/c" || l == "/k" || l == "/r" {
				script = withoutOuterQuotes(strings.Join(quotedForCmd(args[i+1:]), " "))
				ok = true

				break
			}
		}
	case "powershell", "pwsh":
		for i := 0; i < len(args); i++ {
			l := strings.ToLower(args[i])

			switch {
			case l == "-e" || l == "-ec" || strings.HasPrefix(l, "-enc"):
				return "", true, true
			case l == "-c" || strings.HasPrefix(l, "-com"):
				script = strings.Join(args[i+1:], " ")
				ok = true
			case l == "-f" || strings.HasPrefix(l, "-fi"):
				// A script file: run like any program, judged like one.
				return "", false, false
			case strings.HasPrefix(l, "-"):
				// -NoProfile, -ExecutionPolicy Bypass and the like.
				if l == "-executionpolicy" || l == "-ep" || l == "-windowstyle" || l == "-w" ||
					strings.HasPrefix(l, "-config") || l == "-version" || l == "-v" || l == "-wd" || strings.HasPrefix(l, "-wo") && !strings.Contains(l, ":") {
					i++
				}

				continue
			default:
				// No flag: the rest is the command.
				script = strings.Join(args[i:], " ")
				ok = true
			}

			break
		}
	}

	return script, false, ok
}

// aWindowsPath is how a word begins that names one place in full.
var aWindowsPath = regexp.MustCompile(`^(?:[A-Za-z]:[\\/]|\\\\|/)`)

/*
 * quotedForCmd is the words after "cmd /c" as Windows hands them over: a word
 * with a space goes in quotes, so C:\Program Files\Git\cmd\git.exe is one
 * program there and not two words. Only a path is written so. Another word
 * may be a piece of a line, and cmd reads that one through its quotes.
 */
func quotedForCmd(words []string) []string {
	if len(words) < 2 {
		return words
	}

	var out []string

	for _, word := range words {
		if strings.ContainsAny(word, " \t") && aWindowsPath.MatchString(word) && !strings.ContainsAny(word, "\"&|<>^%\n") &&
			!strings.Contains(word, " /") && !strings.Contains(word, " -") {
			word = `"` + word + `"`
		}

		out = append(out, word)
	}

	return out
}

// withoutOuterQuotes is a line of cmd as it runs it: of a line that is in
// quotes itself and begins with a quoted program (""C:\a b\git.exe" reset")
// the first quote and the last are taken off.
func withoutOuterQuotes(line string) string {
	last := strings.LastIndexByte(line, '"')
	if last < 3 || !strings.HasPrefix(line, `""`) || strings.IndexByte("\" \t;&|", line[2]) >= 0 {
		return line
	}

	return line[1:last] + line[last+1:]
}

// splitCommands is a line as the commands in it, quotes dropped.
func splitCommands(script string) [][]string {
	split := strings.NewReplacer(";", "\n", "&", "\n", "|", "\n", "$(", "\n", "`", "\n",
		"(", "\n", ")", "\n", "{", "\n", "}", "\n", "\r", "\n")

	var commands [][]string

	for _, line := range strings.Split(split.Replace(script), "\n") {
		var words []string

		for _, word := range strings.Fields(line) {
			if word = strings.Trim(word, `'"`); word != "" {
				words = append(words, word)
			}
		}

		if len(words) > 0 {
			commands = append(commands, words)
		}
	}

	return commands
}

// quotedSetting is A="b c" in front of a command, with nothing in the value
// that runs by itself ($( and back quotes).
var quotedSetting = regexp.MustCompile("(^|[\\s;&|({])(" + nameBegins + nameGoesOn + ")=(?:\"((?:[^\"$`]|\\$[^(\"`])*)\"|'([^']*)')")

// workedOutSetting is the same with what works the value out as part of it:
// A="$(pwd)/x", up to three brackets deep, or back quotes.
var workedOutSetting = regexp.MustCompile("(^|[\\s;&|({])(" + nameBegins + nameGoesOn + ")=(?:" +
	"\"((?:[^\"$`]|\\$[^(\"`]|`[^`]*`|\\$\\((?:[^()]|\\((?:[^()]|\\([^()]*\\))*\\))*\\))*)\"|'([^']*)')")

/*
 * readBothWays is the commands of a line that may have quoted settings in
 * it. The line is read with each such value as one word (A="b c" rm y is rm),
 * and as it stands, because a value may hold commands that are run later and
 * the quotes may not be what they look like (review of 2.0.3, pass 2, Q2). A
 * value the line then runs ($cmd, eval "$cmd", sh -c "$cmd") is read as a
 * line of its own. Each of these is read once more without its redirections,
 * which may stand in front of a command (pass 3, R1), and with what stands
 * in quotes as one word (pass 5, S2). A reading only ever adds commands: what
 * one of them sees, no other hides.
 */
func readBothWays(script string) [][]string {
	var settings [][]string
	var texts []string

	// Both: a setting may stand inside what works out another
	// (A="$(B='c d' rm y)").
	for _, setting := range []*regexp.Regexp{quotedSetting, workedOutSetting} {
		if found := setting.FindAllStringSubmatch(script, -1); len(found) > 0 {
			settings = append(settings, found...)
			texts = append(texts, setting.ReplaceAllString(script, "${1}${2}=x"))
		}
	}

	texts = append(texts, script)
	written := []string{script}

	commands := splitCommands(texts[0])
	seen := map[string]bool{}

	for _, c := range commands {
		seen[strings.Join(c, "\x00")] = true
	}

	// again adds another reading of the line, whole, when it finds a command
	// none before it did. Each reading begins outside any project's
	// environment, and enters one where the line does (installs).
	again := func(found [][]string) {
		finds := false

		for _, c := range found {
			key := strings.Join(c, "\x00")
			finds = finds || !seen[key]
			seen[key] = true
		}

		if finds {
			commands = append(append(commands, []string{"deactivate"}), found...)
		}
	}

	for _, text := range texts[1:] {
		again(splitCommands(text))
	}

	if run := settingsRun(script); len(run) > 0 {
		for _, m := range settings {
			if run[m[2]] {
				texts = append(texts, m[3]+m[4])
				written = append(written, m[3]+m[4])
				again(splitCommands(m[3] + m[4]))
			}
		}
	}

	for _, text := range texts {
		for _, without := range withoutRedirections(text) {
			again(splitCommands(without))
		}
	}

	// Only what is new of these: a script full of quotes would be judged
	// several times over.
	fresh := newCommands(commands)

	for _, text := range written {
		wholes := quotesWhole(text)
		if other := otherwiseQuoted(text); other != text {
			wholes = append(append(wholes, other), quotesWhole(other)...)
		}

		for _, whole := range wholes {
			for _, one := range append([]string{whole}, withoutRedirections(whole)...) {
				if found := fresh(splitCommands(one)); len(found) > 0 {
					commands = append(append(commands, []string{"deactivate"}), found...)
				}
			}
		}
	}

	// What is written into a shell is a line of it.
	for _, line := range writtenIntoShells(script) {
		commands = append(commands, []string{"deactivate"}, line)
	}

	return commands
}

// aSign is one that is no space, or $NAME's $ with the next, in "...".
const aSign = "(?:[^\\s\"$`]|\\$[^\\s(\"`])"

// inQuotes are the ways a text's quotes may pair: every kind from left to
// right, as a shell reads them, and each kind alone, for a line that stands in
// quotes itself or a sign that is no quote (it's, in cmd). Then those
// inside others, as in "$( )" and behind cmd /c, told by the space before or
// behind the outer one; and empty ones wherever they stand.
var inQuotes = []func(text string, whole func(quoted string) string) string{
	asAShellPairs,
	regexp.MustCompile(`"[^"]*"`).ReplaceAllStringFunc,
	regexp.MustCompile(`'[^']*'`).ReplaceAllStringFunc,
	regexp.MustCompile(`\\+"[^"\\]*\\+"`).ReplaceAllStringFunc,
	regexp.MustCompile("\"[ \\t]*\"|'[ \\t]*'|\"" + aSign + "(?:(?:[^\"$`]|\\$[^(\"`])*" + aSign + ")?\"|'[^\\s'](?:[^']*[^\\s'])?'").ReplaceAllStringFunc,
	regexp.MustCompile(`"[ \t]*"|'[ \t]*'`).ReplaceAllStringFunc,
}

/*
 * asAShellPairs gives whole each "..." (\" does not end one) and '...' of a
 * text. A quote that nothing ends is a sign like any other. Where each "
 * would end is written down in one pass from the end of the text: looked for
 * anew from every quote, 'x'\" again and again took a time that grew with the
 * square of the length (found after review pass 6 of 2.0.3).
 */
func asAShellPairs(text string, whole func(quoted string) string) string {
	n := len(text)
	ends := make([]int32, n+2)

	for i := n - 1; i >= 0; i-- {
		switch text[i] {
		case '"':
			ends[i] = int32(i)
		case '\\':
			ends[i] = ends[i+2]
		default:
			ends[i] = ends[i+1]
		}
	}

	var out strings.Builder

	last, from := strings.LastIndexByte(text, '\''), 0

	for i := 0; i < n; i++ {
		end := 0

		switch {
		case text[i] == '"':
			end = int(ends[i+1])
		case text[i] == '\'' && i < last:
			end = i + 1 + strings.IndexByte(text[i+1:], '\'')
		}

		if end > 0 {
			out.WriteString(text[from:i])
			out.WriteString(whole(text[i : end+1]))

			from, i = end+1, end
		}
	}

	out.WriteString(text[from:])

	return out.String()
}

// signsInQuotes are those that would end a word or a command.
const signsInQuotes = "\t\n\f\r ;&|(){}<>$`'\"\\"

// folderInQuotes is the "\" of a Windows path in quotes, which ends a
// folder's name.
var folderInQuotes = regexp.MustCompile("\\\\+([^\\s;&|(){}<>$`'\"\\\\])")

/*
 * asLetters is what stood in quotes with a letter of nobody's language for
 * each of those signs, so it stays one word however often it is read again,
 * and withItsSigns such a word as it was, for where its path leads: one with
 * "_" for the space of "/goal dir" led out of the goal (review of 2.0.3, pass
 * 6, L1). A back quote is given back as a $: what either stands for is not in
 * the word, so a deletion there is asked about, with a space in the name as
 * without one.
 */
func asLetters(quoted string) string {
	return strings.Map(func(r rune) rune {
		if r < firstLetter && strings.ContainsRune(signsInQuotes, r) {
			return firstLetter + r
		}

		return r
	}, folderInQuotes.ReplaceAllString(quoted, "/${1}"))
}

func withItsSigns(word string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case !borrowed(r):
			return r
		case r == firstLetter+'$' || r == firstLetter+'`':
			return '$'
		}

		return (r - firstLetter) % (unicode.MaxASCII + 1)
	}, word)
}

// asItStood is such a word with every sign given back, for one that is a line
// to be read by itself. A path in the goal's folder stays one word (pathsWhole).
func asItStood(line string) string {
	return strings.Map(func(r rune) rune {
		if r >= firstLetter && r < goalLetter {
			return r - firstLetter
		}

		return r
	}, line)
}

// The letters borrowed, one for each ASCII sign, and once more, from goalLetter
// on, for a path in the goal's folder. They may stand in the name of a setting,
// as "_" may.
const (
	firstLetter = '\U00100000'
	goalLetter  = firstLetter + unicode.MaxASCII + 1
	lastLetter  = goalLetter + unicode.MaxASCII
	allLetters  = string(firstLetter) + "-" + string(lastLetter)
	nameBegins  = `[A-Za-z_` + allLetters + `]`
	nameGoesOn  = `[A-Za-z0-9_` + allLetters + `]*`
)

// borrowed is whether a letter is one of them. A command that brings one
// itself is not read (budgetFor).
func borrowed(r rune) bool { return r >= firstLetter && r <= lastLetter }

// withoutItsQuotes is what stood in quotes without those around it.
func withoutItsQuotes(quoted string) string {
	sign := len(quoted) - len(strings.TrimLeft(quoted, `\`)) + 1

	return quoted[sign : len(quoted)-sign]
}

/*
 * quotesWhole is a text with what stands in quotes as one word, when that is
 * empty or has a space in it: "xargs -d ' ' rm" has rm for its command, not
 * for the value of -d, in 'git -C "my dir" reset' git resets, and
 * "C:\Program Files\Git\bin\git.exe" is git, in a folder.
 */
func quotesWhole(text string) []string {
	if !strings.ContainsAny(text, "\"'") {
		return nil
	}

	var out []string

	for _, pairs := range inQuotes {
		whole := pairs(text, func(quoted string) string {
			inner := strings.Trim(quoted, "\\\"'")

			switch {
			case strings.TrimSpace(inner) == "":
				return "x"
			case !strings.ContainsAny(inner, " \t\n"):
				return quoted
			}

			// A line with quotes of its own ("bash -c \"rm 'a b'\"") keeps
			// them all, to be read by itself.
			if strings.Contains(inner, `\"`) {
				inner = withoutItsQuotes(quoted)
			}

			return asLetters(inner)
		})

		if whole != text && !slices.Contains(out, whole) {
			out = append(out, whole)
		}
	}

	return out
}

var (
	// doubled is ""a b"" inside a line of cmd in quotes.
	doubled = regexp.MustCompile(`""([^"\s][^"]*)""`)

	// aTitle is what cmd's start calls the window, when the first word behind
	// it is in quotes.
	aTitle = regexp.MustCompile(`(?i)(\bstart[ \t]+)"[^"]*"`)

	otherSigns = strings.NewReplacer(`\ `, string(rune(firstLetter+' ')), "` ", string(rune(firstLetter+' ')), "`\"", `\"`)
)

// otherwiseQuoted is a text with what does the same as quotes written as bash
// writes it: my\ dir, and the quotes in quotes of cmd ("") and PowerShell. The
// title start gives a window is left out.
func otherwiseQuoted(text string) string {
	if strings.Contains(text, `""`) {
		text = doubled.ReplaceAllString(text, `\"${1}\"`)
	}

	return otherSigns.Replace(aTitle.ReplaceAllString(text, "${1}"))
}

/*
 * newCommands gives the commands of another reading that none before it had,
 * with those that enter and leave a project's environment kept in their
 * places: an install in one is no install (installs), so the same command
 * outside of one is another.
 */
func newCommands(before [][]string) func([][]string) [][]string {
	seen := map[string]bool{}

	pick := func(commands [][]string) (found [][]string) {
		own, finds := "", false

		for _, c := range commands {
			switch {
			case entersAnEnvironment(c):
				own = "own\x00"
			case ProgramName(command0(c)) == "deactivate":
				own = ""
			default:
				key := strings.Join(c, "\x00")
				if seen[key] || seen[own+key] {
					continue
				}

				seen[own+key], finds = true, true
			}

			found = append(found, c)
		}

		if !finds {
			return nil
		}

		return found
	}

	pick(before)

	return pick
}

var (
	// runsFirst is $NAME where a command begins.
	runsFirst = regexp.MustCompile(`(?:^|[;&|(){\n]|\b(?:then|do|else|exec|time)\s)\s*["']?\$\{?([A-Za-z_][A-Za-z0-9_]*)`)

	// handsOn is a word that runs what stands behind it, or the end of a
	// command; namesASetting is $NAME anywhere.
	handsOn       = regexp.MustCompile(`\b(?:eval|sh|bash|dash|zsh|ksh|ash|fish)\s|[;|&\n]`)
	namesASetting = regexp.MustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)`)
)

// settingsRun is the names of the settings a line runs as a command: $cmd,
// eval "$cmd", sh -c "$cmd". The line is gone through once for all of them
// (review of 2.0.3, pass 3, R2).
func settingsRun(script string) map[string]bool {
	run := map[string]bool{}

	for _, m := range runsFirst.FindAllStringSubmatch(script, -1) {
		run[m[1]] = true
	}

	marks, next, handed := handsOn.FindAllStringIndex(script, -1), 0, false

	for _, use := range namesASetting.FindAllStringSubmatchIndex(script, -1) {
		for next < len(marks) && marks[next][1] <= use[0] {
			handed = marks[next][1]-marks[next][0] > 1
			next++
		}

		if handed {
			run[script[use[2]:use[3]]] = true
		}
	}

	return run
}

// readsALine is whether what a command runs came out of a line of text, its
// quotes dropped.
func readsALine(argv []string) bool {
	if _, _, ok := scriptOf(argv); ok {
		return true
	}

	_, ok := lineOf(argv)

	return ok
}

/*
 * windowsDestructive is the same question for cmd and PowerShell, whose
 * deleting, formatting and stopping are commands rather than programs.
 * PowerShell's aliases (del, rd, ri, erase, rm, rmdir) all mean Remove-Item.
 */
func windowsDestructive(program string, args []string) string {
	sub := ""
	if len(args) > 0 {
		sub = strings.ToLower(args[0])
	}

	switch program {
	case "del", "erase", "rd", "rmdir", "remove-item", "ri", "clear-content", "clc":
		return "it deletes files for good"
	case "format", "format-volume", "clear-disk", "diskpart", "initialize-disk", "remove-partition":
		return "it formats a disk"
	case "taskkill", "tskill", "stop-process", "spps":
		return "it stops programs"
	case "stop-service", "spsv", "set-service", "remove-service":
		return "it stops or disables a service"
	case "sc":
		switch sub {
		case "stop", "delete", "config":
			return "it stops or disables a service"
		}
	case "net":
		switch sub {
		case "stop", "user", "localgroup":
			return "it stops a service or changes accounts, a change to the whole system"
		}
	case "stop-computer", "restart-computer":
		return "it turns the machine off"
	case "runas":
		return "it runs as the administrator"
	case "start-process", "saps", "start":
		for _, a := range args {
			if strings.EqualFold(a, "runas") {
				return "it runs as the administrator"
			}
		}
	case "reg":
		switch sub {
		case "delete", "add", "import", "restore":
			return "it changes the whole system's registry"
		}
	case "remove-itemproperty", "set-itemproperty", "bcdedit", "set-executionpolicy", "takeown", "icacls", "cacls":
		return "it changes the whole system's settings or permissions"
	}

	return ""
}
