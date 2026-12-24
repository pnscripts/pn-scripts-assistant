package sandbox

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// lookPath finds a program by its name as the system would; a variable so
// the rule for Windows can be asked on any system by its tests.
var lookPath = exec.LookPath

/*
 * BatchRefusal is the rule for batch files on Windows, for a start that
 * does not go through Command (the administrator's, which Windows itself
 * starts): why this program must not be started there with these words,
 * or nil.
 */
func BatchRefusal(name, dir string, args []string) error {
	return batchRefusalFor(name, dir, args, lookPath)
}

// batchRefusalFor asks batchRefusal of every file a name may turn out to
// be when it is started in dir.
func batchRefusalFor(name, dir string, args []string, look func(string) (string, error)) error {
	for _, file := range startedAs(name, dir, look) {
		if err := batchRefusal("windows", file, args); err != nil {
			return err
		}
	}

	return nil
}

/*
 * startedAs is every file a program's name may turn out to be: the name as
 * it was given, what the system finds for it, and, for a name with a folder
 * in it that is not a full path, what is found for it in the folder the
 * program is started in. Go looks there when it starts the program (its
 * Dir), not in the folder this program runs in, so the rule has to look
 * there too: "node_modules\.bin\tool" started in a project is that
 * project's tool.cmd.
 */
func startedAs(name, dir string, look func(string) (string, error)) []string {
	out := []string{name}

	if found, err := look(name); err == nil {
		out = append(out, found)
	}

	if dir == "" || !strings.ContainsAny(name, `\/`) || fullOnWindows(name) {
		return out
	}

	for _, joined := range []string{dir + `\` + name, filepath.Join(dir, name)} {
		out = append(out, joined)

		if found, err := look(joined); err == nil {
			out = append(out, found)
		}
	}

	return out
}

// fullOnWindows is whether a name is a full path there: a drive and a
// slash, or a share.
func fullOnWindows(name string) bool {
	if len(name) >= 3 && name[1] == ':' && (name[2] == '\\' || name[2] == '/') {
		return true
	}

	return strings.HasPrefix(name, `\\`) || strings.HasPrefix(name, "//")
}

/*
 * batchToStart is the batch file a start really is, by its full path or as
 * it was given, or "" when it is no batch file: what the system found for the
 * name, or, for a name with a folder in it, what is in the folder it is
 * started in (see startedAs).
 */
func batchToStart(resolved, name, dir string, look func(string) (string, error)) string {
	if isBatch(resolved) {
		return resolved
	}

	if dir == "" || !strings.ContainsAny(name, `\/`) || fullOnWindows(name) {
		return ""
	}

	if found, err := look(filepath.Join(dir, name)); err == nil && isBatch(found) {
		return found
	}

	return ""
}

func isBatch(file string) bool {
	low := strings.ToLower(file)

	return strings.HasSuffix(low, ".cmd") || strings.HasSuffix(low, ".bat")
}

/*
 * batchLine is the line cmd.exe is started with to run a batch file with
 * these words, each already one cmd.exe reads as written (batchRefusal).
 *
 * Windows itself would start "cmd.exe /c" and the line as it stands. With
 * the file in a folder with a space and one more word in quotes, cmd.exe
 * then takes the first and the last quote away and looks for "C:\Program":
 * npx.cmd where Node is installed by default did not start at all when a
 * word had a space in it. /s and a pair of quotes round the whole of it is
 * the one form it reads by a plain rule: that pair is taken off, and the
 * rest is the command. /d leaves out what the account runs before every
 * command line, and /v:off keeps an exclamation mark a character.
 */
func batchLine(cmdExe, file string, args []string, escape func(string) string) string {
	var b strings.Builder

	b.WriteString(`"` + cmdExe + `" /d /v:off /s /c ""` + file + `"`)

	for _, a := range args {
		b.WriteString(" " + escape(a))
	}

	b.WriteString(`"`)

	return b.String()
}

// startedOn is the system programs are started on: a variable so the rule
// for Windows can be asked on any system by its tests.
var startedOn = runtime.GOOS

/*
 * batchRefusal is why a program cannot be started on Windows with these
 * words, or nil.
 *
 * A .bat or .cmd file is run by cmd.exe, which is handed the whole line and
 * reads it by its own rules. Go writes the line by the rules ordinary
 * programs read it by (a quote inside a word becomes \"), and says so in
 * os/exec: for cmd.exe "and thus, all batch files" the caller has to do
 * the quoting. Nothing here did. With npx.cmd as the program, a word such
 * as  pkg" & calc.exe & "  from a list of servers somebody imported, or
 * from a model, ran calc.exe.
 *
 * Refused rather than quoted. cmd.exe has no way of writing every word
 * safely: a percent sign is read inside quotes too, and what a caret or an
 * exclamation mark means depends on switches the batch file itself may
 * set. A word with none of the marks below is read as it is written, in
 * quotes when it has a space, which is what Go already writes.
 *
 * resolved is the file that would really be started, with its ending
 * (exec.Cmd.Path): "npx" is npx.cmd by the time it is here.
 */
func batchRefusal(goos, resolved string, args []string) error {
	if goos != "windows" {
		return nil
	}

	name := resolved
	if at := strings.LastIndexAny(name, `\/`); at >= 0 {
		name = name[at+1:]
	}

	// Windows takes dots and spaces off the end of a name, so "run.cmd."
	// is run.cmd, and a rule that reads the ending would be reading
	// something else.
	if strings.TrimRight(name, ". ") != name {
		return fmt.Errorf("%q is not started: its name ends in a dot or a space, which Windows takes off", name)
	}

	if !isBatch(name) {
		return nil
	}

	// Its own path is the first word cmd.exe reads.
	if at := pathMark(resolved); at >= 0 {
		return fmt.Errorf("%s is a batch file, which Windows runs through cmd.exe, and the path it is in has %s in it, "+
			"which cmd.exe would act on; it was not started", strings.Map(plainOnly, name), markName(resolved[at]))
	}

	for i, word := range args {
		if at := strings.IndexAny(word, batchMarks); at >= 0 {
			return fmt.Errorf("%s is a batch file, which Windows runs through cmd.exe, and word %d given to it has %s in it, "+
				"which cmd.exe would act on instead of passing on; it was not started",
				name, i+1, markName(word[at]))
		}
	}

	return nil
}

/*
 * pathMark is where a batch file's own path has something cmd.exe would act
 * on, or -1.
 *
 * Fewer marks than for a word, by what a real Windows does (2.0.3). The path
 * is in quotes and delayed expansion is off (batchLine), so an exclamation
 * mark is a character. So is one percent sign alone: it takes two to name a
 * variable, and no word given to the file may hold another. An ampersand
 * and a caret are characters there too, and are still refused: the batch
 * files npm writes say "SET dp0=%~dp0" with no quotes, so in a folder called
 * "R&D" they start "D\" as a program.
 */
func pathMark(path string) int {
	if at := strings.IndexAny(path, strings.NewReplacer("!", "", "%", "").Replace(batchMarks)); at >= 0 {
		return at
	}

	if strings.Count(path, "%") > 1 {
		return strings.Index(path, "%")
	}

	return -1
}

// batchMarks are the characters cmd.exe acts on in a line, inside quotes or
// out of them, and the ones that end the line.
const batchMarks = "\"%!&|<>^\r\n\x00"

func markName(c byte) string {
	switch c {
	case '"':
		return "a quote"
	case '%':
		return "a percent sign"
	case '!':
		return "an exclamation mark"
	case '&':
		return "an ampersand"
	case '|':
		return "a pipe"
	case '<', '>':
		return "a redirect"
	case '^':
		return "a caret"
	case 0:
		return "a zero byte"
	}

	return "a new line"
}

// plainOnly takes the marks out of a name that is said back in a refusal.
func plainOnly(r rune) rune {
	if strings.ContainsRune(batchMarks, r) {
		return '_'
	}

	return r
}
