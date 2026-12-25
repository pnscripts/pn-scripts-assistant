package tools

import (
	"regexp"
	"slices"
	"strings"
)

/*
 * When a switch of cmd is believed to be no path.
 *
 * Until 2.0.5 goal mode took the /s and /q of rd and del for paths, and so
 * asked about nearly every such line, also about one that had left the goal's
 * folder in a way nobody saw: cd.., D:, a batch file, a value filled in late
 * (review 1 of fix/after-2.0.4). The switches are therefore passed over only in
 * a line in which everything is known: each command is one that is known to
 * leave the folder alone, and one that changes it goes further into the goal.
 * Any other is asked about, as before.
 */

// plainLine is whether a command holds nothing that is not known. inside says
// whether a path is in the goal's folder.
func plainLine(argv []string, dir string, inside func(string) bool) bool {
	if inside == nil || dir == "" || !inside(dir) {
		return false
	}

	all := strings.Join(argv, "\n")

	// What a shell fills in, works out or takes together, and cmd's own ^.
	if strings.ContainsAny(all, "!%$`^~<{}[+") || !oneSignIsKnown(all) {
		return false
	}

	// A folder that is not there is not gone into, and ".." then leads out.
	if changesTheFolder.MatchString(all) && strings.Contains(all, "..") {
		return false
	}

	// Started in another folder, by any of the names there are for it.
	if startsElsewhere.MatchString(all) || startsApart.MatchString(all) && slashD.MatchString(all) {
		return false
	}

	// PowerShell works words out in brackets.
	if ofPowerShell.MatchString(all) && strings.ContainsAny(all, "(@") {
		return false
	}

	// Several commands written into a shell one by one are not one line here.
	if len(writesOut.FindAllString(all, 2)) > 1 || writesOut.MatchString(all) && strings.Contains(all, "|") && lineByNumber.MatchString(all) {
		return false
	}

	return plainCommand(argv, false, 0, dir, inside, budgetFor(argv))
}

var (
	changesTheFolder = regexp.MustCompile(`(?i)\b(?:cd|chdir|pushd|popd|sl|set-location|push-location|pop-location)\b`)
	startsElsewhere  = regexp.MustCompile(`(?i:(?:^|[\s"'])-{1,2}(?:wo|wd|working|chdir|current-dir|cd\b))|(?:^|[\s"'])-[A-Za-z]*[CD](?:[^A-Za-z]|$)`)
	startsApart      = regexp.MustCompile(`(?i)\b(?:start|saps|start-process)\b`)
	slashD           = regexp.MustCompile(`(?i)/d`)
	ofPowerShell     = regexp.MustCompile(`(?i)\b(?:powershell|pwsh)\b`)
	writesOut        = regexp.MustCompile(`(?i)\b(?:echo|printf|print|write-output)\b`)

	// lineByNumber is the end of a line as printf and echo -e are given it.
	lineByNumber = regexp.MustCompile(`\\[nrxu0-7]`)

	// atSigns are the places @ stands in a line of cmd: before a command, and
	// in the names forfiles fills in.
	atSigns = regexp.MustCompile(`(?i)(?:^|[\s"'&|(])@[a-z]+(?:/|\s|$)|@(?:path|relpath|file|fname|ext|isdir|fsize|fdate|ftime)\b`)

	// goesFurther is a folder below this one, with no name that is only dots
	// or ends in one, which Windows takes off.
	goesFurther = regexp.MustCompile(`^(?:[A-Za-z]:)?[\\/]?(?:[\w-][\w .()-]*)?(?:[\\/][\w-][\w .()-]*)*[\\/]?$`)
	endsInDots  = regexp.MustCompile(`[. ](?:[\\/]|$)`)

	deletesHere = regexp.MustCompile(`(?i)^(?:del|erase|rd|rmdir)(?:/[a-z:-]+)*$`)
)

// oneSignIsKnown is whether every @ stands where it is no value of PowerShell.
func oneSignIsKnown(all string) bool {
	return strings.Count(all, "@") == strings.Count(strings.Join(atSigns.FindAllString(all, -1), ""), "@")
}

/*
 * staysHere are the programs that leave the folder of their line as it is, and
 * make no link in it: commands of cmd and PowerShell, and tools of the trade.
 * Any other name may be a batch file, which runs in the shell itself.
 */
var staysHere = map[string]bool{
	"echo": true, "type": true, "dir": true, "copy": true, "md": true, "mkdir": true, "cls": true, "ver": true, "title": true, "rem": true,
	"ls": true, "cat": true, "pwd": true, "true": true, "test": true, "rm": true, "touch": true, "printf": true,
	"write-output": true, "write-host": true, "get-childitem": true, "get-content": true, "test-path": true, "remove-item": true,
	"where": true, "find": true, "findstr": true, "more": true, "sort": true, "ping": true, "attrib": true, "xcopy": true, "tasklist": true, "timeout": true,
	"git": true, "node": true, "npm": true, "npx": true, "pnpm": true, "yarn": true, "python": true, "python3": true, "py": true, "pip": true, "go": true, "cargo": true,
	"dotnet": true, "msbuild": true, "cmake": true, "ninja": true, "java": true, "javac": true, "godot": true,

	// What the reading itself writes between two readings.
	"deactivate": true,
}

// standsBefore are the words and programs that run what is behind them in the
// folder they are in.
var standsBefore = map[string]bool{
	"cmd": true, "powershell": true, "pwsh": true, "bash": true, "sh": true, "env": true, "nice": true,
	"call": true, "if": true, "else": true, "start": true, "then": true,
}

func plainCommand(argv []string, text bool, depth int, dir string, inside func(string) bool, left *budget) bool {
	if depth > mostDeep || !left.command(argv) {
		return false
	}

	if len(argv) == 0 {
		return true
	}

	name := strings.TrimSuffix(strings.ToLower(asItStood(strings.TrimLeft(argv[0], "@"))), ".exe")

	// A line that stood in quotes in another.
	if text && holdsALine(argv[0]) {
		for _, command := range readBothWays(asItStood(strings.Join(argv, " "))) {
			if !plainCommand(command, text, depth+1, dir, inside, left) {
				return false
			}
		}

		return true
	}

	if commands, hidden, ok := commandsIn(argv, text); ok {
		// The empty title in start "" cmd is an x once its quotes are gone.
		// Were it a program, it would run on its own.
		if name == "start" && len(commands) == 1 && len(commands[0]) > 1 && commands[0][0] == "x" {
			commands[0] = commands[0][1:]
		}

		if hidden || !standsBefore[name] && !(name == "" || strings.HasPrefix(argv[0], "@")) && !setsAVariable.MatchString(argv[0]) {
			return false
		}

		// As somebody's own shell it begins in their home folder.
		if name == "bash" || name == "sh" {
			if len(argv) < 3 || argv[1] != "-c" {
				return false
			}
		}

		if name == "env" && !setsAVariable.MatchString(argv[1]) {
			return false
		}

		for _, command := range commands {
			if !plainCommand(command, text || readsALine(argv), depth+1, dir, inside, left) {
				return false
			}
		}

		return true
	}

	var args []string
	for _, arg := range argv[1:] {
		args = append(args, asItStood(arg))
	}

	if before, glued := strings.CutSuffix(name, "/d"); glued && (before == "cd" || before == "chdir") {
		name = before
	}

	switch name {
	case "cd", "chdir", "pushd":
		if len(args) > 0 && strings.EqualFold(args[0], "/d") {
			args = args[1:]
		}

		to := strings.Trim(strings.Join(args, " "), `"'`)
		if to == "" || !goesFurther.MatchString(to) || endsInDots.MatchString(to) {
			return false
		}

		at, ok := whereIs(to, dir)

		return ok && inside(at)
	case "popd":
		return len(args) == 0
	case "cmd":
		// With no line of its own it reads what is written into it.
		return len(args) == 0
	case "forfiles":
		h := handsNames(name, args, text)
		if h == nil {
			return true
		}

		return !slices.ContainsFunc(h.commands, func(command []string) bool {
			return !plainCommand(command, text, depth+1, dir, inside, left)
		})
	}

	return staysHere[name] || deletesHere.MatchString(name)
}

// driveAlone is a drive with no folder: D:, or D:x, which is seen from the
// folder that drive is in.
var driveAlone = regexp.MustCompile(`^[A-Za-z]:(?:[^\\/]|$)`)

// onlyDots is a name of dots and spaces that is neither "." nor "..": what
// Windows makes of it is not worth guessing.
var onlyDots = regexp.MustCompile(`(?:^|/)(?:\.{3,}|[. ]* [. ]*)(?:/|$)`)

func namesOnlyDots(p string) bool {
	return onlyDots.MatchString(strings.NewReplacer(`\`, "/", `"`, "").Replace(p))
}

// gluedChange is a change of the folder with no space behind its name, as cmd
// reads it: cd.., cd\x, cd/d.
var gluedChange = regexp.MustCompile(`^(?:cd|chdir|pushd)[./\\]`)

// toADrive is whether a command only goes to a drive.
func toADrive(word string) bool { return len(word) == 2 && word[1] == ':' }

// startedIn is the folder start and Start-Process start something in: dir,
// another they are told, or "" when that cannot be read.
func startedIn(argv []string, dir string) string {
	at := slices.IndexFunc(argv, func(word string) bool {
		switch ProgramName(word) {
		case "start", "saps", "start-process":
			return true
		}

		return false
	})
	if at < 0 {
		return dir
	}

	for i := at + 1; i < len(argv); i++ {
		word := strings.ToLower(asItStood(argv[i]))
		value := ""

		switch {
		case strings.HasPrefix(word, "/d"):
			value = strings.Trim(asItStood(argv[i])[2:], `"`)
		case strings.HasPrefix(word, "-wo"):
			_, value, _ = strings.Cut(asItStood(argv[i]), ":")
		default:
			continue
		}

		if value == "" && i+1 < len(argv) {
			value = strings.Trim(asItStood(argv[i+1]), `"'`)
		}

		to, _ := whereIs(value, dir)

		return to
	}

	return dir
}

// powershellIn is the folder a line of PowerShell begins in: dir, or "" when it
// is told another one. That one is not followed.
func powershellIn(args []string, dir string) string {
	for _, word := range args {
		if name := strings.ToLower(word); name == "-wd" || strings.HasPrefix(name, "-wo") {
			return ""
		}
	}

	return dir
}
