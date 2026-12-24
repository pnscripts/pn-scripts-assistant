package sandbox

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * On Windows a .bat or .cmd file is not started as a program: the system
 * hands it, and every word after it, to cmd.exe as one line, and cmd.exe
 * reads that line by rules of its own. The words Go wrote for an ordinary
 * program are then read again: a quote ends the word, an ampersand starts
 * another command, a percent sign is a variable (advisory sweep, 2.0.2;
 * the fault known as BatBadBut). npx, npm and most agents installed with
 * npm are such files there (npx.cmd).
 *
 * So a batch file is started only with words cmd.exe reads as they are
 * written, and a program whose name ends in a dot or a space, which
 * Windows quietly takes off and which hides what the file is, is not
 * started at all. The rule is plain text in, an answer out, so it is
 * proved here on any system.
 */
func TestABatchFileIsStartedOnlyWithWordsCmdReadsAsWritten(t *testing.T) {
	const npx = `C:\Program Files\nodejs\npx.cmd`

	for _, c := range []struct {
		what     string
		resolved string
		args     []string
		refused  bool
	}{
		{"an ordinary server", npx, []string{"-y", "@modelcontextprotocol/server-everything@2025.9.1", "--port=3000"}, false},
		{"a folder with a space", npx, []string{"-y", "pkg", `C:\Users\Alex\My Documents\notes`}, false},
		{"a name written without its ending", `C:\tools\npx.CMD`, []string{"-y", "pkg"}, false},
		{"Cyrillic words", npx, []string{"пакет", "папка с документи"}, false},

		{"a quote", npx, []string{"-y", `pkg" & calc.exe & "`}, true},
		{"an ampersand", npx, []string{"-y", "pkg&calc.exe"}, true},
		{"an ampersand inside spaces", npx, []string{"-y", "a & calc.exe"}, true},
		{"a percent sign", npx, []string{"-y", "%USERPROFILE%"}, true},
		{"a percent trick for a quote", npx, []string{"%CMDCMDLINE:~-1%&calc.exe"}, true},
		{"a caret", npx, []string{"a^b"}, true},
		{"a pipe", npx, []string{"a|more"}, true},
		{"a redirect out", npx, []string{"a>C:\\Users\\Alex\\x.txt"}, true},
		{"a redirect in", npx, []string{"a<x"}, true},
		{"an exclamation mark", npx, []string{"!PATH!"}, true},
		{"a new line", npx, []string{"a\ncalc.exe"}, true},
		{"a carriage return", npx, []string{"a\rcalc.exe"}, true},
		{"a zero byte", npx, []string{"a\x00b"}, true},
		{"the last word of many", npx, []string{"-y", "pkg", "--", "fine", "not&fine"}, true},

		{"a .bat", `C:\tools\run.bat`, []string{"a&b"}, true},
		{"a .BAT in capitals", `C:\tools\RUN.BAT`, []string{"a&b"}, true},
		{"a .Cmd in mixed case", `C:\tools\run.Cmd`, []string{"100%"}, true},

		// Windows takes these off the name and runs the batch file.
		{"a name ending in a dot", `C:\tools\run.cmd.`, []string{"fine"}, true},
		{"a name ending in a space", `C:\tools\run.bat `, []string{"fine"}, true},
		{"a name ending in dots and spaces", `C:\tools\run.cmd. . `, nil, true},
		{"a program ending in a dot", `C:\tools\tool.exe.`, []string{"fine"}, true},
		{"a folder on the way ending in a dot", `C:\tools.\run.cmd`, []string{"fine"}, false},

		// An ordinary program is given its words by the usual rules, which
		// are right for it: nothing is refused.
		{"an ordinary program with every mark", `C:\Program Files\nodejs\node.exe`,
			[]string{`a"b`, "a&b", "%PATH%", "a^b", "a|b", "!x!", "a\nb"}, false},
		{"a program with no ending", `C:\tools\tool`, []string{"a&b"}, false},
	} {
		err := batchRefusal("windows", c.resolved, c.args)

		if c.refused && err == nil {
			t.Errorf("%s: %q %q would be started", c.what, c.resolved, c.args)
		}

		if !c.refused && err != nil {
			t.Errorf("%s: refused: %v", c.what, err)
		}

		// The refusal names the file, and never repeats the word: it may
		// be a secret, and it is written to a record.
		if err != nil {
			if !strings.Contains(err.Error(), "run.") && !strings.Contains(err.Error(), "npx.cmd") && !strings.Contains(err.Error(), "tool.exe") && !strings.Contains(err.Error(), "RUN.BAT") {
				t.Errorf("%s: the refusal does not name the file: %v", c.what, err)
			}

			for _, a := range c.args {
				if len(a) > 3 && strings.Contains(err.Error(), a) {
					t.Errorf("%s: the refusal repeats the word %q: %v", c.what, a, err)
				}
			}
		}

		// Elsewhere a file called run.cmd is a file like any other.
		for _, goos := range []string{"linux", "darwin"} {
			if err := batchRefusal(goos, c.resolved, c.args); err != nil {
				t.Errorf("%s: refused on %s: %v", c.what, goos, err)
			}
		}
	}
}

/*
 * And the rule is on the one way every program whose words somebody else
 * chose is started: a command the model asked for, a server from a list,
 * Claude Code and the coding agents, a program used for the person all go
 * through Command. Asked here as Windows would be.
 */
func TestTheBatchRuleIsOnTheWayEveryCommandIsStarted(t *testing.T) {
	was := startedOn
	startedOn = "windows"

	t.Cleanup(func() { startedOn = was })

	dir := t.TempDir()

	if _, err := Command(context.Background(), Spec{Dir: dir}, filepath.Join(dir, "npx.cmd"), "-y", `pkg" & calc.exe & "`); err == nil ||
		!strings.Contains(err.Error(), "batch file") {
		t.Errorf("a batch file would be started with a word cmd.exe acts on: %v", err)
	}

	if _, err := Command(context.Background(), Spec{Dir: dir, Env: []string{"A=b"}}, filepath.Join(dir, "run.bat."), "fine"); err == nil {
		t.Error("a program whose name ends in a dot would be started")
	}

	if _, err := Command(context.Background(), Spec{Dir: dir}, filepath.Join(dir, "npx.cmd"), "-y", "pkg@1.0.0"); err != nil {
		t.Errorf("a batch file with ordinary words was refused: %v", err)
	}

	if _, err := Command(context.Background(), Spec{Dir: dir}, filepath.Join(dir, "node.exe"), `a"b&c`); err != nil {
		t.Errorf("an ordinary program was refused: %v", err)
	}
}

/*
 * A name with a folder in it that is not a full path is looked for in the
 * folder the program is started in, not in the one this program runs in:
 * "node_modules\.bin\tool" started in a project is that project's
 * tool.cmd (review of 2.0.2, pass 1). The rule looked from its own folder,
 * found nothing, saw a name with no ending and let the words through.
 */
func TestABatchFileIsFoundInTheFolderItIsStartedIn(t *testing.T) {
	const project = `C:\work\project`

	// As Windows would find it: only in the project, with its ending.
	look := func(name string) (string, error) {
		if name == project+`\node_modules\.bin\tool` {
			return name + ".cmd", nil
		}

		return "", errors.New("not found")
	}

	for _, name := range []string{`node_modules\.bin\tool`, `node_modules/.bin/tool`, `.\node_modules\.bin\tool`} {
		in := project

		if strings.HasPrefix(name, "node_modules/") || strings.HasPrefix(name, `.\`) {
			// The same file, written the other ways a name with a folder
			// in it is written.
			look = func(asked string) (string, error) {
				if asked == project+`\`+name {
					return asked + ".cmd", nil
				}

				return "", errors.New("not found")
			}
		}

		if err := batchRefusalFor(name, in, []string{"-y", `pkg" & calc.exe & "`}, look); err == nil || !strings.Contains(err.Error(), "batch file") {
			t.Errorf("%s started in %s would get a word cmd.exe acts on: %v", name, in, err)
		}

		if err := batchRefusalFor(name, in, []string{"-y", "pkg@1.0.0"}, look); err != nil {
			t.Errorf("%s with ordinary words was refused: %v", name, err)
		}
	}

	// A full path, and a bare name found on PATH, are asked about as before.
	onPath := func(name string) (string, error) {
		if name == "npx" {
			return `C:\Program Files\nodejs\npx.cmd`, nil
		}

		return "", errors.New("not found")
	}

	if err := batchRefusalFor("npx", project, []string{"a&b"}, onPath); err == nil {
		t.Error("npx found on PATH would get a word cmd.exe acts on")
	}

	if err := batchRefusalFor(`C:\tools\run.bat`, project, []string{"100%"}, onPath); err == nil {
		t.Error("a batch file named in full would get a word cmd.exe acts on")
	}

	if err := batchRefusalFor(`C:\tools\node.exe`, project, []string{`a"b&c`}, onPath); err != nil {
		t.Errorf("an ordinary program was refused: %v", err)
	}

	// What counts as a full path on Windows, which is never looked for in
	// the folder the program is started in.
	for name, full := range map[string]bool{
		`C:\x\y.cmd`: true, `c:/x/y.cmd`: true, `\\server\share\y.cmd`: true, `//server/share/y.cmd`: true,
		`x\y.cmd`: false, `.\y.cmd`: false, `\x\y.cmd`: false, `C:y.cmd`: false, `y.cmd`: false,
	} {
		if fullOnWindows(name) != full {
			t.Errorf("%s: full path %v, want %v", name, !full, full)
		}
	}
}

/*
 * The batch file's own name is one of the words cmd.exe reads (review of
 * 2.0.2, pass 1): "C:\t\a&calc&\..\..\npm\npx.cmd" is npx.cmd to the
 * system and "a", then calc, to cmd.exe.
 */
func TestABatchFileWhoseOwnPathCmdWouldActOnIsNotStarted(t *testing.T) {
	none := func(string) (string, error) { return "", errors.New("not found") }

	for _, name := range []string{
		`C:\t\a&calc&\..\..\npm\npx.cmd`,
		`C:\t\%PATH%\run.bat`,
		`C:\t\100%\50%\run.bat`,
		`C:\R&D\npm\npx.cmd`,
		"C:\\t\\a\nb\\run.cmd",
		`C:\t\a^b\run.cmd`,
		`C:\t\"x"\run.cmd`,
	} {
		if err := batchRefusalFor(name, "", []string{"plain"}, none); err == nil {
			t.Errorf("%s would be started", name)
		}
	}

	// A path with spaces and brackets is an ordinary one, and so are an
	// exclamation mark and one percent sign alone (2.0.3, proved on a real
	// Windows in batch_windows_test.go: until then both were refused).
	for _, name := range []string{
		`C:\Program Files (x86)\nodejs\npx.cmd`,
		`C:\t\100%\run.bat`,
		`C:\wow! such !tools!\run.cmd`,
	} {
		if err := batchRefusalFor(name, "", []string{"plain"}, none); err != nil {
			t.Errorf("%s was refused: %v", name, err)
		}

		if err := batchRefusalFor(name, "", []string{"50%"}, none); err == nil {
			t.Errorf("%s would be started with a percent sign in a word", name)
		}
	}

	// And the marks mean nothing in the path of a program that is not a
	// batch file: cmd.exe never reads its line.
	if err := batchRefusalFor(`C:\Tom & Jerry\node.exe`, "", []string{"plain"}, none); err != nil {
		t.Errorf("an ordinary program in a folder with an ampersand was refused: %v", err)
	}
}

// The line cmd.exe is given: the file always in quotes, and one pair more
// round the whole of it, which /s takes off.
func TestTheLineABatchFileIsStartedWith(t *testing.T) {
	quote := func(a string) string {
		if a == "" || strings.Contains(a, " ") {
			return `"` + a + `"`
		}

		return a
	}

	got := batchLine(`C:\Windows\System32\cmd.exe`, `C:\Program Files\nodejs\npx.cmd`, []string{"-y", "two words", ""}, quote)

	if want := `"C:\Windows\System32\cmd.exe" /d /v:off /s /c ""C:\Program Files\nodejs\npx.cmd" -y "two words" """`; got != want {
		t.Errorf("the line is\n%s, want\n%s", got, want)
	}
}

// Which file a start really is: found by its name with its ending, or in the
// folder it is started in; an ordinary program is none.
func TestWhichBatchFileAStartIs(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "sub", "tool")

	look := func(name string) (string, error) {
		if name == tool {
			return name + ".cmd", nil
		}

		return "", errors.New("not found")
	}

	for _, c := range []struct{ resolved, name, want string }{
		{`C:\n\npx.CMD`, "npx", `C:\n\npx.CMD`},
		{`C:\n\run.bat`, `C:\n\run.bat`, `C:\n\run.bat`},
		{`C:\n\node.exe`, "node", ""},
		{"sub/tool", "sub/tool", tool + ".cmd"},
		{"sub/other", "sub/other", ""},
	} {
		if got := batchToStart(c.resolved, c.name, dir, look); got != c.want {
			t.Errorf("%s (%s) is %q, want %q", c.name, c.resolved, got, c.want)
		}
	}
}
