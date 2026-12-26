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

	// 2>&1 names no file and parts nothing.
	argv = slices.Clone(argv)
	for i := range argv {
		argv[i] = sameAsAnother.ReplaceAllString(argv[i], " $1")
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

	// Between quotes a name is no command of cmd's own but a file.
	if quotedName.MatchString(all) || strings.Contains(strings.ToLower(all), "deactivate") {
		return false
	}

	// What stands before "||" runs in the shell itself, as before "&". On the two
	// sides of one "|" cmd starts a shell of its own.
	line := strings.Join(argv, " ")
	fed := strings.Contains(line, "|") && ofCmd.MatchString(line)
	parted := strings.ContainsAny(line, "&\n") || strings.Contains(line, "||") || !fed && strings.Contains(line, "|")

	// "call echo" runs a batch file of that name before cmd's own command.
	if parted && calls.MatchString(all) {
		return false
	}

	left := budgetFor(argv)
	r := plainReading{dir: dir, inside: left.folders(inside), left: left, fed: fed, parted: parted}

	if !r.command(argv, false, 0, 0) {
		return false
	}

	// Where the output goes is a file that is written over.
	for _, to := range goesTo.FindAllStringSubmatchIndex(all, -1) {
		name := strings.Trim(all[to[2]:to[3]], `"'`)

		// cmd takes a quote in the middle out: sub\"..\..\x" is one name, and
		// the reading above has only its beginning (reviews 4 and 5 of 2.0.5). A
		// quote that opens there may have a space behind it; one that closes
		// what stands around the whole line ends the name.
		before, behind := all[:to[3]], all[to[3]:]
		opens := strings.HasPrefix(behind, `"`) && strings.Count(before, `"`)%2 == 0

		if opens || goesOnBehind.MatchString(behind) {
			return false
		}

		switch {
		case strings.EqualFold(name, "nul"), name == "/dev/null":
		case name == "":
			return false
		default:
			r.named = append(r.named, name)
		}
	}

	return r.staysWhicheverFails(len(entersAFolder.FindAllString(all, -1)))
}

/*
 * staysWhicheverFails is whether everything the line deletes or writes is in the
 * goal's folder whichever of its changes of folder fail: after "cd sub & cd nope
 * & cd in" the line is in sub\in, and that one may be a link that leads out
 * (review 3 of 2.0.5). written is how often a folder is gone into.
 */
func (r *plainReading) staysWhicheverFails(written int) bool {
	// One folder gone into twice is written once here.
	if written > len(r.entered) || len(r.entered) > mostEntered {
		return false
	}

	folders := []string{r.dir}

	for _, to := range r.entered {
		for _, from := range folders[:len(folders):len(folders)] {
			at, ok := whereIs(to, from)
			if !ok || !r.inside(at) {
				return false
			}

			if !slices.Contains(folders, at) {
				folders = append(folders, at)
			}
		}
	}

	for _, name := range r.named {
		if !r.left.takes(folders...) {
			return false
		}

		for _, from := range folders {
			if at, ok := whereIs(name, from); !ok || !r.inside(at) {
				return false
			}
		}
	}

	return true
}

// mostEntered is how many folders one line may go into and still be followed:
// each doubles the places it may be in.
const mostEntered = 6

var (
	changesTheFolder = regexp.MustCompile(`(?i)\b(?:cd|chdir|pushd|popd|sl|set-location|push-location|pop-location)\b`)
	startsElsewhere  = regexp.MustCompile(`(?i:(?:^|[\s"'])-{1,2}(?:wo|wd|working|chdir|current-dir|cd\b))|(?:^|[\s"'])-[A-Za-z]*[CD](?:[^A-Za-z]|$)`)
	startsApart      = regexp.MustCompile(`(?i)\b(?:start|saps|start-process)\b`)
	slashD           = regexp.MustCompile(`(?i)/d`)
	ofPowerShell     = regexp.MustCompile(`(?i)\b(?:powershell|pwsh)\b`)
	ofCmd            = regexp.MustCompile(`(?i)\bcmd\b`)
	calls            = regexp.MustCompile(`(?i)\bcall\b`)
	entersAFolder    = regexp.MustCompile(`(?i)\b(?:cd|chdir|pushd|sl|set-location|push-location)\b`)
	sameAsAnother    = regexp.MustCompile(`\d?>&\d([^\w]|$)`)
	goesTo           = regexp.MustCompile(`>+[ \t]*("[^"]*"|[^\s"&|()<>;,]*)`)
	goesOnBehind     = regexp.MustCompile(`^["']*[^\s"'&|()<>;,]`)
	quotedName       = regexp.MustCompile(`(?i)["'](?:echo|type|dir|copy|md|mkdir|cls|ver|title|rem|cd|chdir|pushd|popd|del|erase|rd|rmdir|call|if|else|start)["']|[a-z]"+[a-z]`)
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
 * staysInCmd are the commands of cmd's own that leave the folder of their line
 * as it is and make no link in it. In a line of cmd nothing else is believed:
 * a batch file runs in the shell itself, cmd looks for one in the folder of the
 * line before anywhere else, and one called test, npm or godot there is quite
 * ordinary (review 2 of fix/after-2.0.4). What a call to git does is known;
 * whether "git" is git is not.
 */
var staysInCmd = wordSet("echo type dir copy md mkdir cls ver title rem")

// staysInPowerShell are its own commands and the short names it has for them.
// A script of its own (.ps1) runs in the shell itself too.
var staysInPowerShell = wordSet("echo type dir copy md mkdir cls ls cat pwd rm " +
	"write-output write-host get-childitem get-content test-path remove-item")

// staysHere are those of every other shell, where a program runs apart from the
// line and can not change its folder.
var staysHere = wordSet("echo type dir copy md mkdir cls ver title rem ls cat pwd true test rm touch printf " +
	"where find findstr more sort ping attrib xcopy tasklist timeout " +
	"git node npm npx pnpm yarn python python3 py pip go cargo dotnet msbuild cmake ninja java javac godot")

func wordSet(names string) map[string]bool {
	set := map[string]bool{
		// What the reading itself writes between two readings. A line in which
		// somebody wrote it is not plain (plainLine).
		"deactivate": true,
	}

	for _, name := range strings.Fields(names) {
		set[name] = true
	}

	return set
}

// standsBefore are the words that run what is behind them in the folder they are
// in; true is for a program, which in cmd may be a batch file as any other.
var standsBefore = map[string]bool{
	"cmd": true, "powershell": true, "pwsh": true, "bash": true, "sh": true, "env": true, "nice": true, "then": true,
	"call": false, "if": false, "else": false, "start": false,
}

// plainReading is what plainCommand knows of the whole line.
type plainReading struct {
	dir    string
	inside func(string) bool
	left   *budget

	// parted is whether anything can come behind a command, and fed whether a
	// text is handed to cmd, which then reads all there is as its own.
	parted, fed bool

	// entered are the folders the line goes into, in their order, and named what
	// it deletes or writes.
	entered, named []string
}

// command is whether nothing in a command is unknown. kind is the shell whose
// line it stands in, 0 for a command that is started as it is.
func (r *plainReading) command(argv []string, text bool, depth int, kind byte) bool {
	if depth > mostDeep || !r.left.command(argv) {
		return false
	}

	if len(argv) == 0 {
		return true
	}

	inCmd := kind == batchLine || r.fed && kind != 0

	first := strings.ToLower(asItStood(strings.TrimLeft(argv[0], "@")))
	name := strings.TrimSuffix(first, ".exe")

	// A line that stood in quotes in another.
	if text && holdsALine(argv[0]) {
		for _, command := range readBothWays(asItStood(strings.Join(argv, " "))) {
			if !r.command(command, text, depth+1, kind) {
				return false
			}
		}

		return true
	}

	// The one program of a line of cmd may be a batch file: nothing is behind it.
	program, before := standsBefore[name]
	if inCmd && r.parted && (program || name == "forfiles") {
		return false
	}

	// As it is judged itself (commandAsks): a path in quotes is one word.
	whole := argv
	if !text {
		whole = goalPathsWhole(argv, r.dir, r.inside)
	}

	if commands, hidden, ok := commandsIn(whole, text); ok {
		// The empty title in start "" cmd is an x once its quotes are gone.
		// Were it a program, it would run on its own.
		if name == "start" && len(commands) == 1 && len(commands[0]) > 1 && commands[0][0] == "x" {
			commands[0] = commands[0][1:]
		}

		if hidden || !before && !(name == "" || strings.HasPrefix(argv[0], "@")) && (inCmd || !setsAVariable.MatchString(argv[0])) {
			return false
		}

		inner := kind

		switch name {
		case "cmd":
			inner = batchLine
		case "powershell", "pwsh":
			inner = pwshLine
		case "bash", "sh":
			inner = posixLine

			// As somebody's own shell it begins in their home folder.
			if len(argv) < 3 || argv[1] != "-c" {
				return false
			}
		case "env":
			if !setsAVariable.MatchString(argv[1]) {
				return false
			}
		}

		for _, command := range commands {
			if !r.command(command, text || readsALine(argv), depth+1, inner) {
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

		to := strings.Trim(withItsSigns(strings.Join(args, " ")), `"'`)
		if to == "" || !goesFurther.MatchString(to) || endsInDots.MatchString(to) {
			return false
		}

		if !slices.Contains(r.entered, to) {
			r.entered = append(r.entered, to)
		}

		return true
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
			return !r.command(command, text, depth+1, kind)
		})
	}

	switch {
	case deletesHere.MatchString(first):
		first, _, _ = strings.Cut(first, "/")

		for _, arg := range args {
			if arg = strings.Trim(withItsSigns(arg), `"'`); arg != "" && !switchOfCmd(first, arg) && !slices.Contains(r.named, arg) {
				r.named = append(r.named, arg)
			}
		}

		return true
	case inCmd:
		// Written whole: "echo.exe" and "echo." may be a file.
		return staysInCmd[first]
	case kind == pwshLine:
		return staysInPowerShell[first]
	}

	return staysHere[name]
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
