package sandbox

import (
	"fmt"
	"runtime"
	"strings"
)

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

	ending := ""
	if at := strings.LastIndex(name, "."); at >= 0 {
		ending = strings.ToLower(name[at:])
	}

	if ending != ".bat" && ending != ".cmd" {
		return nil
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
