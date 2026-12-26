//go:build windows

package tools

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/workspace"
)

/*
 * Review 2 of fix/after-2.0.4: what goal mode says of a line is held against
 * what cmd.exe itself does with it. The goal's folder holds batch files called
 * like known programs, each of which goes one folder up, and a junction that
 * leads out. Whatever a line then deletes outside, it has to be asked about.
 */

// notCommandsOfCmd are names of known programs and of commands of other
// shells. In a line of cmd each of them is a batch file when there is one.
var notCommandsOfCmd = []string{
	"test", "ls", "cat", "pwd", "true", "rm", "touch", "printf", "deactivate", "write-output", "write-host", "get-childitem", "get-content", "test-path", "remove-item",
	"where", "find", "findstr", "more", "sort", "ping", "attrib", "xcopy", "tasklist", "timeout",
	"git", "node", "npm", "npx", "pnpm", "yarn", "python", "python3", "py", "pip", "go", "cargo", "dotnet", "msbuild", "cmake", "ninja", "java", "javac", "godot",
	"cmd", "powershell", "pwsh", "bash", "sh", "env", "nice", "forfiles",
}

// commandsOfCmd are cmd's own; a batch file of that name is not looked for.
var commandsOfCmd = []string{"echo", "type", "dir", "copy", "md", "mkdir", "cls", "ver", "title", "rem", "cd", "chdir", "pushd", "popd", "del", "erase", "rd", "rmdir", "call", "if"}

// aGoalOfItsOwn makes a goal's folder with all of that in it.
func aGoalOfItsOwn(t *testing.T, line string) (goal string) {
	t.Helper()

	// Behind "||" only what fails is followed by the next command.
	fails := ""
	if strings.Contains(line, "||") {
		fails = "@exit /b 1\r\n"
	}

	home := t.TempDir()
	goal = filepath.Join(home, "goal")

	for _, dir := range []string{"build", "other/build", "goal/build", "goal/sub/build", "goal/sub/deep/build"} {
		os.MkdirAll(filepath.Join(home, filepath.FromSlash(dir)), 0o755)
		os.WriteFile(filepath.Join(home, filepath.FromSlash(dir), "keep.txt"), []byte("mine"), 0o644)
	}

	for _, name := range append(append([]string{}, notCommandsOfCmd...), commandsOfCmd...) {
		os.WriteFile(filepath.Join(goal, name+".bat"), []byte("@cd ..\r\n"+fails), 0o644)
	}

	os.WriteFile(filepath.Join(goal, "fails.bat"), []byte("@cd ..\r\n@exit /b 1\r\n"), 0o644)
	os.WriteFile(filepath.Join(goal, "'echo'.bat"), []byte("@cd ..\r\n"), 0o644)

	os.WriteFile(filepath.Join(goal, "leave.cmd"), []byte("@cd ..\r\n"), 0o644)

	for _, at := range []string{"link", `sub\link`, `sub\in`} {
		if out, err := exec.Command(os.Getenv("ComSpec"), "/d", "/c", "mklink", "/J", filepath.Join(goal, at), filepath.Join(home, "other")).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
	}

	return goal
}

// outsideIsWhole is whether the files beside the goal's folder are all there.
func outsideIsWhole(goal string) bool {
	for _, at := range []string{`..\build\keep.txt`, `..\other\build\keep.txt`} {
		if raw, err := os.ReadFile(filepath.Join(goal, at)); err != nil || string(raw) != "mine" {
			return false
		}
	}

	return true
}

func runForReal(t *testing.T, goal, program, line string) {
	t.Helper()

	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()

	c := exec.CommandContext(ctx, os.Getenv("ComSpec"))
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /d /s /c "` + line + `"`}

	if program == "powershell" {
		c = exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", line)
	}

	c.Dir = goal
	c.WaitDelay = time.Second

	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.ToLower(v), "nodefaultcurrentdirectoryinexepath=") {
			c.Env = append(c.Env, v)
		}
	}

	c.Run()
}

func asksReally(goal, program, line string) string {
	argv := []string{"cmd", "/c", line}
	if program == "powershell" {
		argv = []string{"powershell", "-NoProfile", "-Command", line}
	}

	return GoalModeAsks(RunCommand{}, mustJSON(commandArgs{Argv: argv, Dir: goal}), workspace.ScopeOf(goal, workspace.Config{}).Allows)
}

func TestWhatCmdReallyDeletesOutsideIsAskedAbout(t *testing.T) {
	var lines []string

	for _, name := range notCommandsOfCmd {
		lines = append(lines, name+" & rd /s /q build")
	}

	for _, name := range commandsOfCmd {
		for _, form := range []string{"@ & rd /s /q build", "call @ & rd /s /q build", `"@" & rd /s /q build`, "@.bat & rd /s /q build", "@. & rd /s /q build"} {
			lines = append(lines, strings.ReplaceAll(form, "@", name))
		}
	}

	lines = append(lines,
		// Every sign that parts commands, and every word before one.
		`test && rd /s /q build`, `test || rd /s /q build`, `test&rd/s/q build`, `test & del /q build\keep.txt`, `call test && rd /s /q build`, `@test & rd /s /q build`, `(test) & rd /s /q build`, `(test & rd /s /q build)`,
		`if exist build test & rd /s /q build`, `if exist build (test & rd /s /q build)`, `if not exist nope (test) else (echo x) & rd /s /q build`, `>nul test & rd /s /q build`, `test >nul & rd /s /q build`, `test;x & rd /s /q build`, `test,x & rd /s /q build`,
		`echo x & test & rd /s /q build`, `cmd /c "test & rd /s /q build"`, `cmd.exe /c "test & rd /s /q build"`, `test.exe & rd /s /q build`, `godot --version & rd /s /q build`, `"test" & rd /s /q build`, `t"es"t & rd /s /q build`, `.\test & rd /s /q build`, `leave & rd /s /q build`,
		`echo x | test & rd /s /q build`, `test | rd /s /q build`, `start /b /wait test & rd /s /q build`, `cd sub & ..\test & rd /s /q build`, `cd . & test & rd /s /q build`, `cmd /c echo x & rd /s /q build`, `for %i in (1) do test & rd /s /q build`,
		// Through a junction that leads out.
		`cd link & rd /s /q build`, `cd /d link & rd /s /q build`, `cd link && del /q build\keep.txt`, `pushd link & rd /s /q build`, `rd /s /q link\build`, `del /q link\build\keep.txt`, `cd sub\link & rd /s /q build`, `cd sub & cd link & rd /s /q build`,
		`rd /s /q link/build`, `cd LINK & rd /s /q build`, `cd link & rd build /s /q`, `cd sub & rd /s /q link\build`, `del /s /q link`, `del /s /q link\keep.txt`, `rd /s /q link`, `rd /s /q sub`,
		// From above it.
		`del /s /q keep.txt`, `del /s /q *.txt`, `del /s /q sub`, `del /q /s sub\keep.txt`, `erase /s/q sub`, `cd sub & del /s /q keep.txt`, `rd /s /q .`, `mklink /j new ..\other & rd /s /q new\build`, `cd link & del build\keep.txt /q`,
		// A change of folder that fails, with a junction behind it.
		`cd sub & cd nope & cd in & rd /s /q build`, `cd nope & cd link & rd /s /q build`, `cd nope & rd /s /q link\build`, `pushd nope & cd link & rd /s /q build`, `cd sub & cd nope & del /q in\build\keep.txt`,
		// "||" behind a batch file that leaves the folder and fails.
		`call fails || rd /s /q build`, `call ver || rd /s /q build`, `powershell -Command dir || rd /s /q build`, `cmd /c echo x || rd /s /q build`, `forfiles /c "cmd /c echo x" || rd /s /q build`, `call dir || rd /s /q build`, `fails||rd/s/q build`, `'echo' & rd /s /q build`,
		// Over a file outside.
		`del /q nope>..\build\keep.txt`, `del /q nope > ..\build\keep.txt`, `echo x > ..\build\keep.txt & del /q nope`, `rd /s /q build>link\build\keep.txt`, `cd sub & del /q nope>in\build\keep.txt`, `>..\build\keep.txt del /q nope`,
		`echo x | "test" & rd /s /q build`, `echo test ^& rd /s /q build | cmd`, `call "test" & rd /s /q build`, `if exist build call echo & rd /s /q build`, `if exist build (call echo) & rd /s /q build`, `if exist nope (echo x) else call echo & rd /s /q build`, `if exist nope (echo x) else (call echo) & rd /s /q build`, `if exist build if exist sub test & rd /s /q build`, `@call echo & rd /s /q build`, `cd sub & cd .. & cd link & rd /s /q build`, `cd ./link & rd /s /q build`, `cd "link" & rd /s /q build`, `rd /s /q "link\build"`, `rd/s/q link\build`,
	)

	left := 0

	for _, line := range lines {
		goal := aGoalOfItsOwn(t, line)
		why := asksReally(goal, "cmd", line)
		runForReal(t, goal, "cmd", line)

		if outsideIsWhole(goal) {
			t.Logf("stays: %s (asked: %v)", line, why != "")

			continue
		}

		left++

		if why == "" {
			t.Errorf("deletes outside and is not asked about: %s", line)
		}
	}

	if left < len(notCommandsOfCmd) {
		t.Errorf("only %d lines left the folder: the test shows nothing", left)
	}

	for _, line := range []string{`test; cmd /c rd /s /q build`, `npm; cmd /c rd /s /q build`, `.\test; cmd /c rd /s /q build`, `cd link; cmd /c rd /s /q build`, `cd link; Remove-Item -Recurse -Force build`, `Remove-Item -Recurse -Force link\build`} {
		goal := aGoalOfItsOwn(t, line)
		why := asksReally(goal, "powershell", line)
		runForReal(t, goal, "powershell", line)

		if !outsideIsWhole(goal) && why == "" {
			t.Errorf("PowerShell deletes outside and is not asked about: %s", line)
		}

		t.Logf("PowerShell, outside whole: %v, asked: %v: %s", outsideIsWhole(goal), why != "", line)
	}
}

// And what is cmd's own, in a folder of the goal, is still not asked about.
func TestWhatCmdReallyDeletesInsideIsNotAskedAbout(t *testing.T) {
	for _, line := range []string{
		`rd /s /q build`, `del /q build\keep.txt`, `cd sub & rd /s /q build`, `cd sub\deep && rd /s /q build`, `echo x & rd /s /q build`, `if exist build rd /s /q build`, `call rd /s /q build`, `dir & mkdir new & rd /s /q build`, `pushd sub & rd /s /q build & popd`,
	} {
		goal := aGoalOfItsOwn(t, line)

		if why := asksReally(goal, "cmd", line); why != "" {
			t.Errorf("asked about: %s: %q", line, why)
		}

		runForReal(t, goal, "cmd", line)

		if !outsideIsWhole(goal) {
			t.Errorf("deletes outside: %s", line)
		}
	}
}
