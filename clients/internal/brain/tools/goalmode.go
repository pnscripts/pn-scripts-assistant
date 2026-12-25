package tools

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
)

/*
 * Goal mode: one consent, then everything on its own except four things.
 *
 * Owner 2026-10-23/24: "всичко трябва да е автоматично" — a goal is planned,
 * staffed, provisioned (models, user-level tools from trusted sources with
 * checksums), worked in its own folder, checked, fixed and reported without
 * questions. What stays a question every time, whatever else is allowed, is
 * what reaches outside or cannot be taken back:
 *
 *   1. a payment or a paid service;
 *   2. sending or publishing anything in the owner's name;
 *   3. deleting files outside the goal's folder;
 *   4. a change to the whole system (administrator rights, services, disks).
 *
 * The four sentences are also what the setup screen shows, so what was
 * agreed to and what the program enforces are the same words.
 */

// The four questions goal mode still asks.
const (
	AskPaying     = "a payment or a paid service"
	AskSending    = "sending or publishing in your name"
	AskDeleting   = "deleting files outside the goal's folder"
	AskSystemWide = "a change to the whole system"
)

// UnusedForDays is how long something goal mode downloaded may lie unused
// before it is removed again on its own.
const UnusedForDays = 30

/*
 * GoalModeConsent is what is agreed to in setup, word for word what the
 * Settings screen shows.
 *
 * It says plainly what the privacy setting does not cover (owner 2026-10-24):
 * models, tools and integrations are downloaded from the internet even when
 * privacy is "nothing leaves this machine", because a goal cannot be worked
 * on without them — and those downloads carry nothing about the person. A
 * registry is searched with a short word for the kind of tool, never with
 * their words. Everything else still follows privacy.
 */
func GoalModeConsent(bulgarian bool) string {
	if bulgarian {
		return "Работя по целите ви самостоятелно: планирам, избирам специалисти и модели, изтеглям нужните модели, " +
			"инструменти и интеграции от доверени източници с проверка, работя в отделна папка за всяка цел и ви " +
			"давам отчет. За това изтеглям от интернет дори когато поверителността е „нищо не напуска този " +
			"компютър“; при тези изтегляния не изпращам нищо за вас: нито разговори, нито файлове, нито лични " +
			"данни. Всичко останало следва настройката ви за поверителност. Изтегленото от мен, което не е " +
			"ползвано 30 дни, премахвам автоматично. Питам ви само преди плащане или платена услуга, изпращане или " +
			"публикуване от ваше име, изтриване на файлове извън папката на целта и промяна на цялата система."
	}

	return "I work on your goals on my own: I plan, choose specialists and models, download the models, tools " +
		"and integrations I need from trusted sources with checks, work in a separate folder for each goal and " +
		"report to you. For this I download from the internet even when privacy is set to \"nothing leaves " +
		"this machine\"; these downloads send nothing about you: no conversations, files or personal data. " +
		"Everything else follows your privacy setting. What I downloaded and have not used for 30 days I " +
		"remove on my own. I ask you only before a payment or a paid service, sending or publishing in your " +
		"name, deleting files outside the goal's folder, and changing the whole system."
}

// Spending is a tool that can cost money; Spends says how, or "".
type Spending interface {
	Spends(args json.RawMessage) string
}

// SystemWide is a tool whose call may change the whole system.
type SystemWide interface {
	SystemWide(args json.RawMessage) bool
}

/*
 * GoalModeAsks is which of the four a call is, or "" when goal mode does it
 * without asking. inside says whether a path is in the goal's folder.
 */
func GoalModeAsks(t Tool, args json.RawMessage, inside func(path string) bool) string {
	return orAsk("goal mode", AskDeleting, func() string { return goalModeAsks(t, args, inside) })
}

func goalModeAsks(t Tool, args json.RawMessage, inside func(path string) bool) string {
	if s, ok := t.(Spending); ok {
		if why := s.Spends(args); why != "" {
			return AskPaying + " (" + why + ")"
		}
	}

	if s, ok := t.(SystemWide); ok && s.SystemWide(args) {
		return AskSystemWide
	}

	switch t.Name() {
	case "run_as_admin":
		return AskSystemWide
	case "remove_a_part":
		// Software on the machine is not the goal's to take away.
		return AskDeleting
	}

	// A command is read below. Its consent says what it deletes and installs,
	// never that it sends, and would read it twice more.
	_, command := t.(RunCommand)

	if !command {
		if why := ConsentFor(t, args); strings.Contains(why, "in your name") || strings.Contains(why, "publish") {
			return AskSending
		}
	}

	if command {
		var a commandArgs

		_ = json.Unmarshal(args, &a)

		left := budgetFor(a.Argv)
		left.plain = plainLine(a.Argv, a.Dir, inside)

		if why := commandAsks(a, false, 0, left.folders(inside), left); why != "" || !left.spent() {
			return why
		}

		return AskDeleting
	}

	return ""
}

func commandAsks(a commandArgs, text bool, depth int, inside func(string) bool, left *budget) string {
	if depth > mostDeep || !left.command(a.Argv) {
		return AskDeleting
	}

	/*
	 * A shell's own program, command by command: "bash -c 'rm -rf
	 * ~/Documents'" is judged as rm with that path, not as bash with one
	 * argument that happens to sit inside the goal's folder. What only
	 * stands in front of a command (env, "A=1") is read past the same way.
	 */
	program, args := "", []string(nil)
	if len(a.Argv) > 0 {
		program, args = ProgramName(a.Argv[0]), a.Argv[1:]
	}

	// How Windows starts something is asked before what it starts, as in
	// destructive: "Start-Process x -Verb RunAs" is the administrator's.
	why := windowsDestructive(program, args)

	roughly := a.Argv
	if !text {
		roughly = goalPathsWhole(a.Argv, a.Dir, inside)
	}

	// What stands in a line of cmd is cmd's, until another program takes over.
	_, sameShell := pastShellWords(a.Argv, false)
	inCmd := program == "cmd" || a.inCmd && sameShell

	if commands, hidden, ok := commandsIn(roughly, text); ok && why == "" {
		if hidden {
			return AskSystemWide
		}

		dir := a.Dir

		switch program {
		case "env":
			dir = envFolder(args, dir)
		case "powershell", "pwsh":
			dir = powershellIn(args, dir)
		default:
			if sameShell {
				dir = startedIn(a.Argv, dir)
			}
		}

		inText := text || readsALine(a.Argv)

		for _, command := range commands {
			if why := commandAsks(commandArgs{Argv: command, Dir: dir, inCmd: inCmd}, inText, depth+1, inside, left); why != "" {
				return why
			}
		}

		// Names read from a file are not in the command.
		if program == "xargs" && !text && len(commands) == 1 && len(commands[0]) <= len(args) &&
			readsNamesFromAFile(args[:len(args)-len(commands[0])]) && destructive(commands[0], false, 0, left) != "" {
			return AskDeleting
		}

		// Which programs appear is known; where they delete needs the line
		// with its words whole.
		if line, kind, was := lineGiven(a.Argv); was && !text {
			why := lineAsks(line, kind, dir, depth+1, inside, left)

			// To cmd itself \" ends what is in quotes, to the programs it
			// starts it is a quote in them.
			if why == "" && kind == batchLine && strings.Contains(line, `\"`) {
				why = lineAsks(line, programLine, dir, depth+1, inside, left)
			}

			// What parallel hands on is not worked out.
			if why == "" && program == "parallel" && destructive(a.Argv, false, 0, left) != "" {
				return AskDeleting
			}

			return why
		}

		return ""
	}

	// fd and forfiles delete only through what they run.
	if h := handsNames(program, args, text); h != nil {
		return h.asks(a.Dir, text, depth, inside, left)
	}

	// What find runs is a command of its own ("-exec sh -c '...'").
	if program == "find" && !text {
		commands, inFolder, from := findCommands(args)

		for c, command := range commands {
			for _, start := range from {
				if !inFolder[c] || !left.builds(32*len(args)) {
					break
				}

				if folder, runs := besideTheStart(args, command, start, a.Dir); runs {
					if why := commandAsks(commandArgs{Argv: command, Dir: folder}, false, depth+1, inside, left); why != "" {
						return why
					}
				}
			}

			// As it stands, and with each place find begins in written for {}:
			// in the line of a shell its name is read once more.
			for n, place := range append([]string{""}, from...) {
				runs := command

				if n > 0 {
					if !slices.ContainsFunc(command, func(word string) bool { return strings.Contains(word, "{}") }) {
						break
					}

					if !left.builds(len(command) * (32 + len(place))) {
						return AskDeleting
					}

					runs = putIn(command, "{}", place)
				}

				if why := commandAsks(commandArgs{Argv: runs, Dir: a.Dir}, false, depth+1, inside, left); why != "" {
					return why
				}
			}
		}
	}

	if why == "" {
		why = destructive(a.Argv, false, 0, left)
	}

	if why == "" {
		return ""
	}

	switch {
	case strings.Contains(why, "administrator"), strings.Contains(why, "service"), strings.Contains(why, "machine off"),
		strings.Contains(why, "formats"), strings.Contains(why, "overwrites data"), strings.Contains(why, "stops programs"),
		strings.Contains(why, "whole system"):
		return AskSystemWide
	}

	// Deleting, discarding or rewriting: only inside the goal's folder.
	if inside == nil {
		return AskDeleting
	}

	dir := a.Dir
	if dir == "" || len(dir) > longestValue || !inside(dir) {
		return AskDeleting
	}

	if program == "git" && !gitStaysIn(args, dir, inside) {
		return AskDeleting
	}

	for i, arg := range args {
		if strings.HasPrefix(arg, "-") || !looksLikePath(arg) || a.inCmd && left.plain && switchOfCmd(a.Argv[0], arg) {
			continue
		}

		// Both signs part folders in cmd, whatever the goal's folder is called.
		if arg = withItsSigns(arg); a.inCmd {
			arg = strings.ReplaceAll(arg, `\`, "/")

			// Filled in late (cmd /v:on), or with its last dots taken away.
			if strings.Contains(arg, "!") || namesOnlyDots(arg) {
				return AskDeleting
			}
		}

		if !insideTheGoal(arg, dir, spelled(program, args, i), inside) {
			return AskDeleting
		}
	}

	return ""
}

// gitStaysIn is whether the folders git is told to work on inside its own
// options are in the goal's folder: --work-tree=/x, --git-dir=/x, -c
// core.worktree=/x. One that is a word of its own is judged as every path.
func gitStaysIn(args []string, dir string, inside func(string) bool) bool {
	for _, arg := range args {
		name, folder, given := strings.Cut(arg, "=")

		switch strings.ToLower(name) {
		case "--work-tree", "--git-dir", "core.worktree":
			if given && !insideTheGoal(withItsSigns(strings.Trim(folder, `"'`)), dir, false, inside) {
				return false
			}
		}
	}

	return true
}

// envFolder is the folder env starts its command in (-C, --chdir), or dir. One
// the shell fills in is none: a deletion there is asked about.
func envFolder(args []string, dir string) string {
	to, given, _ := envOptions(args)
	to = withItsSigns(to)

	switch {
	case !given:
		return dir
	case strings.ContainsAny(to, "$~%"):
		return ""
	case filepath.IsAbs(to):
		return filepath.Clean(to)
	}

	if dir = filepath.Join(dir, to); len(dir) > longestValue {
		return ""
	}

	return dir
}

// looksLikePath leaves out git words and the like ("reset", "HEAD").
func looksLikePath(arg string) bool {
	if strings.ContainsAny(arg, "/\\.~*") {
		return true
	}

	switch arg {
	case "reset", "clean", "push", "branch", "stash", "drop", "clear", "checkout", "restore", "HEAD", "origin":
		return false
	}

	return true
}

// SystemWide: a recipe that installs with administrator rights.
func (t InstallRequirement) SystemWide(args json.RawMessage) bool {
	var a installArgs

	if json.Unmarshal(args, &a) != nil || t.Provisioning == nil {
		return true
	}

	r, ok := t.Provisioning.Recipes().Get(a.Recipe)

	return !ok || r.NeedsRoot
}

// SystemWide: one of the machine's own packages rather than this program's.
func (t InstallPart) SystemWide(args json.RawMessage) bool {
	var a struct {
		Name string `json:"name"`
	}

	if json.Unmarshal(args, &a) != nil || t.Parts == nil {
		return true
	}

	for _, p := range t.Parts() {
		if strings.EqualFold(p.Name, a.Name) {
			return !p.Removable
		}
	}

	return true
}
