package tools

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What cannot be taken back is always asked; the everyday is not.
func TestDestructiveCommandsAreKnown(t *testing.T) {
	asked := [][]string{
		{"rm", "old.txt"}, {"rm", "-rf", "build"}, {"/bin/rm", "-r", "x"}, {"sudo", "apt", "install", "x"},
		{"git", "reset", "--hard", "HEAD~1"}, {"git", "clean", "-fdx"}, {"git", "push", "--force"},
		{"git", "-C", "repo", "push", "-f"}, {"git", "branch", "-D", "topic"}, {"git", "stash", "clear"},
		{"find", ".", "-name", "*.tmp", "-delete"}, {"chmod", "-R", "777", "."}, {"dd", "if=/dev/zero", "of=x"},
		{"mkfs.ext4", "/dev/sdb1"}, {"pkill", "godot"}, {"systemctl", "stop", "ollama"},
	}

	for _, argv := range asked {
		if Destructive(argv) == "" {
			t.Errorf("%v is not asked about", argv)
		}
	}

	everyday := [][]string{
		{"ls", "-la"}, {"git", "status"}, {"git", "push"}, {"git", "commit", "-m", "x"}, {"npm", "test"},
		{"go", "build", "./..."}, {"chmod", "+x", "run.sh"}, {"find", ".", "-name", "*.go"}, {"mkdir", "-p", "a/b"},
		{"git", "restore", "--staged", "x"},
	}

	for _, argv := range everyday {
		if why := Destructive(argv); why != "" {
			t.Errorf("%v is treated as destructive: %s", argv, why)
		}
	}
}

// On "never stop" these still ask, each saying why.
func TestTheOwnersOwnActionsAlwaysAsk(t *testing.T) {
	for _, c := range []struct {
		tool Tool
		args string
	}{
		{SendEmail{}, `{"to":"x@example.com"}`},
		{InstallPart{}, `{"part":"xvfb"}`},
		{InstallModel{}, `{"model":"qwen2.5-coder:14b"}`},
		{RemovePart{}, `{"part":"xvfb"}`},
		{RunCommand{}, `{"argv":["rm","-rf","build"],"dir":"/p"}`},
	} {
		if ConsentFor(c.tool, json.RawMessage(c.args)) == "" {
			t.Errorf("%s is not always asked", c.tool.Name())
		}
	}

	if ConsentFor(RunCommand{}, json.RawMessage(`{"argv":["npm","test"],"dir":"/p"}`)) != "" {
		t.Error("an everyday command is always asked")
	}
}

/*
 * A shell's own program is judged, on Linux and on Windows.
 *
 * Found by the 1.0 security review: "bash -c 'rm -rf ~'" read as bash, and on
 * Windows every deletion is a cmd or PowerShell command, so nothing there was
 * ever asked about. An encoded PowerShell command cannot be read and is asked
 * about as what it might be.
 */
func TestAShellsOwnProgramIsJudged(t *testing.T) {
	asked := [][]string{
		{"bash", "-c", "rm -rf ~/Documents"},
		{"sh", "-lc", "cd x && rm -rf y"},
		{"bash", "-c", "echo $(shred secret.txt)"},
		{"bash", "-c", "find . | xargs rm"},
		{"/usr/bin/env", "rm", "-rf", "x"},
		{"timeout", "5", "pkill", "x"},
		{`C:\Windows\System32\cmd.exe`, "/c", "del /s /q C:\\Users\\ana\\Documents"},
		{"cmd", "/C", "rd /s /q build"},
		{"powershell", "-NoProfile", "-Command", "Remove-Item -Recurse $HOME\\Documents"},
		{"pwsh", "-c", "Get-ChildItem | ForEach-Object { Remove-Item $_ }"},
		{"powershell.exe", "Stop-Process -Name explorer"},
		{"powershell", "-ExecutionPolicy", "Bypass", "-EncodedCommand", "UgBlAG0AbwB2AGUA"},
		{"taskkill", "/F", "/IM", "x.exe"},
		{"reg", "delete", "HKCU\\Software\\X"},
		{"Format-Volume", "-DriveLetter", "D"},
	}

	for _, argv := range asked {
		if Destructive(argv) == "" {
			t.Errorf("%v is not asked about", argv)
		}
	}

	everyday := [][]string{
		{"bash", "-c", "npm install && npm run build"},
		{"cmd", "/c", "dir && echo done"},
		{"powershell", "-NoProfile", "-Command", "Get-ChildItem | Select-Object Name"},
		{"powershell", "-File", "build.ps1"},
		{"bash", "build.sh"},
		{"env", "GOOS=windows", "go", "build"},
	}

	for _, argv := range everyday {
		if why := Destructive(argv); why != "" {
			t.Errorf("%v is treated as destructive: %s", argv, why)
		}
	}

	if _, hidden, _ := Inline([]string{"pwsh", "-enc", "AAAA"}); !hidden {
		t.Error("an encoded command was read as visible")
	}

	if why := Destructive([]string{"pwsh", "-enc", "AAAA"}); why != HiddenCommand {
		t.Errorf("an encoded command: %q", why)
	}
}

/*
 * A deletion is one with a setting, a word of the shell or a wrapper in front
 * of it too. Each of these was read by its first word and was nobody's
 * deletion (review of 2.0.3, P2).
 */
func TestADeletionIsKnownHoweverItIsWritten(t *testing.T) {
	for _, argv := range [][]string{
		{"bash", "-c", "A=1 rm -rf y"}, {"bash", "-c", "A='b c' rm -rf y"}, {"bash", "-c", "if true; then rm -rf y; fi"},
		{"bash", "-c", "for f in *; do rm $f; done"}, {"bash", "-c", "eval rm -rf y"}, {"bash", "-c", `eval "rm -rf y"`},
		{"bash", "-c", "exec -a x rm y"}, {"bash", "-c", "command rm y"}, {"bash", "-c", "! rm y"}, {"bash", "-c", "{ rm y; }"},
		{"bash", "-c", "bash -c 'git reset --hard'"}, {"bash", "-c", `A="$(rm -rf y)" ls`},
		{"env", "-u", "A", "rm", "-rf", "y"}, {"env", "-S", "rm -rf y"}, {"nice", "-n", "10", "rm", "y"}, {"ionice", "-c", "3", "rm", "y"},
		{"stdbuf", "-o", "L", "rm", "y"}, {"xargs", "-n", "1", "rm"}, {"xargs", "-0", "rm"}, {"timeout", "-s", "9", "5", "rm", "y"},
		{"time", "-p", "rm", "y"}, {"setsid", "rm", "y"}, {"flock", "l", "rm", "y"}, {"flock", "l", "-c", "rm y"},
		{"find", ".", "-exec", "shred", "{}", ";"}, {"find", ".", "-exec", "rm", "{}", ";"}, {"run0", "ls"},
		{"env", "A=1", "bash", "-c", "rm y"}, {"cmd", "/c", "@del x"}, {"cmd", "/c", "start /b del x"},
		{"powershell", "-Command", "if ($x) { exec start x -Verb RunAs }"}, {"cmd", "/c", "@start x -verb runas"},
	} {
		if Destructive(argv) == "" {
			t.Errorf("%q is not asked about", argv)
		}
	}

	for _, argv := range [][]string{
		{"bash", "-c", "A=1 ls"}, {"bash", "-c", "if test -f x; then echo rm; fi"}, {"bash", "-c", "command -v rm"},
		{"env", "-u", "rm", "ls"}, {"nice", "-n", "10", "make"}, {"xargs", "-n", "1", "echo", "rm"}, {"find", ".", "-exec", "grep", "rm", "{}", ";"},
		{"bash", "-c", "A='rm -rf y' ls"}, {"flock", "l", "ls"}, {"env"}, {"nice"}, {"bash", "-c", "A=1"}, {"cmd", "/c", "start notepad"},
	} {
		if why := Destructive(argv); why != "" {
			t.Errorf("%q is treated as destructive: %s", argv, why)
		}
	}
}

// And in goal mode it is judged by where it deletes, as any deletion is.
func TestAGoalAsksAboutAWrappedDeletionOutsideItsFolder(t *testing.T) {
	inside := func(p string) bool { return p == "/goal" || strings.HasPrefix(p, "/goal/") }

	asks := func(argv ...string) string {
		raw, _ := json.Marshal(commandArgs{Argv: argv, Dir: "/goal"})

		return GoalModeAsks(RunCommand{}, raw, inside)
	}

	for _, argv := range [][]string{
		{"env", "-u", "A", "rm", "-rf", "/other/x"}, {"bash", "-c", "A=1 rm -rf /other/x"}, {"flock", "l", "-c", "rm -rf /other/x"},
		{"bash", "-c", "if true; then rm -rf ~/x; fi"},
		{"env", "busybox", "find", "/other", "-exec", "shred", "{}", ";"}, {"busybox", "find", "/other", "-exec", "rm", "{}", ";"},
		{"busybox", "sh", "-c", "rm -rf /other/x"}, {"env", "-C", "/other", "rm", "-rf", "x"}, {"env", "-u", "A", "--chdir=/other", "rm", "-rf", "x"},
		{"env", "-C", "..", "rm", "x"}, {"env", "-C", "$D", "rm", "x"}, {"bash", "-c", "flock l -c 'rm -rf /other/x'"}, {"bash", "-c", "script -c 'rm -rf /other/x'"},
	} {
		if asks(argv...) != AskDeleting {
			t.Errorf("%q: %q", argv, asks(argv...))
		}
	}

	for _, argv := range [][]string{{"env", "-u", "A", "rm", "-rf", "build"}, {"bash", "-c", "A=1 rm -rf build"}, {"flock", "l", "-c", "rm -rf build"},
		{"env", "-C", "build", "rm", "-rf", "x"}, {"env", "-u", "A", "tar", "-C", "/other", "x"}} {
		if why := asks(argv...); why != "" {
			t.Errorf("%q is asked about: %q", argv, why)
		}
	}
}

/*
 * Starting something as the administrator is a change to the whole system in
 * goal mode, however it is written (review of 2.0.3, pass 2, Q1: read past
 * "Start-Process", the "-Verb RunAs" behind it was lost).
 */
func TestAGoalAsksAboutAnAdministratorStartOnWindows(t *testing.T) {
	for _, argv := range [][]string{
		{"powershell", "-Command", "Start-Process cmd -Verb RunAs"}, {"powershell", "-Command", "Start-Process -FilePath powershell -Verb RunAs"},
		{"cmd", "/c", `powershell -Command "Start-Process cmd -Verb RunAs"`}, {"powershell", "start -FilePath x -Verb RunAs"},
		{"powershell", "-Command", "if ($x) { Start-Process x -Verb RunAs }"}, {"Start-Process", "x", "-Verb", "RunAs"},
		{"env", "A=1", "powershell", "-Command", "saps x -Verb RunAs"}, {"cmd", "/c", "taskkill /im x"}, {"cmd", "/c", "start /b taskkill /im x"},
	} {
		raw, _ := json.Marshal(commandArgs{Argv: argv, Dir: "/goal"})

		if why := GoalModeAsks(RunCommand{}, raw, func(string) bool { return true }); why != AskSystemWide {
			t.Errorf("%q: goal mode asks because %q, want %q", argv, why, AskSystemWide)
		}
	}
}

/*
 * A command put into a setting and run from it is still that command (review
 * of 2.0.3, pass 2, Q2): the line is read with the quoted value as one word
 * and without.
 */
func TestADeletionKeptInASettingIsKnown(t *testing.T) {
	inside := func(p string) bool { return p == "/goal" || strings.HasPrefix(p, "/goal/") }

	for _, line := range []string{
		`cmd='cd /x && rm -rf /x/y'; eval "$cmd"`, `CMD="cd /x; rm -rf /x/y"; bash -c "$CMD"`, `echo " A='"; rm -rf /x/y; echo "'"`,
		`cmd='rm -rf /x/y'; eval "$cmd"`, `cmd="rm -rf /x/y"; $cmd`, `cmd='rm -rf /x/y'; if true; then ${cmd}; fi`, `cmd='rm -rf /x/y'; sh -c "$cmd"`,
		`A="b c" rm -rf /x/y`,
	} {
		argv := []string{"bash", "-c", line}
		raw, _ := json.Marshal(commandArgs{Argv: argv, Dir: "/goal"})

		if Destructive(argv) == "" {
			t.Errorf("%s: not asked about", line)
		}

		if GoalModeAsks(RunCommand{}, raw, inside) != AskDeleting {
			t.Errorf("%s: not asked about in goal mode", line)
		}
	}

	for _, line := range []string{`cmd='cd b && pip install x'; eval "$cmd"`, `cmd="pip install x"; $cmd`, `A="b c" pip install x; source .venv/bin/activate`} {
		if why := Installs([]string{"bash", "-c", line}); why == "" {
			t.Errorf("%s: not asked about as an install", line)
		}
	}

	// A text that is only said deletes nothing.
	for _, line := range []string{`A='rm -rf y' ls`, `MSG="please rm it"; echo "$MSG"`, `git commit -m "rm old files"`} {
		if why := Destructive([]string{"bash", "-c", line}); why != "" {
			t.Errorf("%s: asked about because %q", line, why)
		}
	}
}

// On Windows a command written into cmd's or PowerShell's argument is never
// held by the kernel, so it is unconfinable like sh -c.
func TestWindowsShellsAreUnconfinable(t *testing.T) {
	for _, argv := range [][]string{
		{"cmd.exe", "/c", "copy a b"}, {"powershell", "-Command", "Set-Content x y"}, {"pwsh", "Set-Content x y"},
	} {
		raw, _ := json.Marshal(commandArgs{Argv: argv})

		if Unconfinable(RunCommand{}, raw) == "" {
			t.Errorf("%v is treated as confinable", argv)
		}
	}
}

/*
 * A redirection stands anywhere in a command, also before its first word: it
 * hides nothing behind it (review of 2.0.3, pass 3, R1).
 */
func TestARedirectionHidesNoCommand(t *testing.T) {
	inside := func(p string) bool { return p == "/goal" || strings.HasPrefix(p, "/goal/") }

	asks := func(argv ...string) string {
		raw, _ := json.Marshal(commandArgs{Argv: argv, Dir: "/goal"})

		return GoalModeAsks(RunCommand{}, raw, inside)
	}

	for _, line := range []string{
		"timeout 30 2>/dev/null rm -rf /other/x", "timeout 30 2> /dev/null rm -rf /other/x", ">l rm /other/x", "> l rm /other/x", ">>l rm /other/x",
		"nice 2>l rm /other/x", "nice 2>>l rm /other/x", "nice <l rm /other/x", "nice < l rm /other/x", "nice <a <b 0<c rm /other/x", "timeout 5 2>&1 rm /other/x", "timeout 5 >&2 rm /other/x",
		"timeout 5 2>&- rm /other/x", "timeout 5 &>l rm /other/x", "timeout 5 &> l rm /other/x", "timeout 5 &>>l rm /other/x", "timeout 5 >|l rm /other/x",
		"timeout 5 {fd}>l rm /other/x", ">l 2>&1 rm /other/x", "env A=1 >l nice 2>m rm /other/x", ">l A=1 rm /other/x",
		`>"a b" rm /other/x`, `2>'a b' nice rm /other/x`, `>a\ b rm /other/x`, `2>"$LOG" rm /other/x`, `>"$(date).log" rm /other/x`, `>$(date).log rm /other/x`, ">`date`.log rm /other/x",
		`<<<"a b" xargs rm /other/x`, "<<EOF xargs rm /other/x\na\nEOF", "timeout 5 < <(ls) rm /other/x", "true; >l rm /other/x", "(>l rm /other/x)",
		`bash -c "true; 2>l rm /other/x"`, `bash 2>l -c "rm /other/x"`, `A="b c" >l rm /other/x`, `>l A="b c" rm /other/x`,
		`cmd=">l rm /other/x"; eval "$cmd"`, "echo 'a >' ; rm /other/x; echo 'b'", "bash <<EOF\n>l rm /other/x\nEOF", "cat <<EOF >l\na\nEOF\n>l rm /other/x",
	} {
		if Destructive([]string{"bash", "-c", line}) == "" {
			t.Errorf("%s: not asked about", line)
		}

		if asks("bash", "-c", line) != AskDeleting {
			t.Errorf("%s: not asked about in goal mode", line)
		}
	}

	for _, argv := range [][]string{
		{"cmd", "/c", `2>nul del C:\x`}, {"cmd", "/c", `dir &>l del C:\x`}, {"cmd", "/c", `cd x && 2>nul rd /s /q y`}, {"cmd", "/c", `@>nul 2>&1 del x`},
		{"powershell", "-Command", `ls; 2>$null Remove-Item x`}, {"powershell", "-Command", `*>$null Remove-Item x`},
		{"bash", "-c", "git >l push --force"}, {"bash", "-c", "git 2>&1 reset --hard"}, {"sh", "-c", "true &>l rm x"},
	} {
		if Destructive(argv) == "" {
			t.Errorf("%q: not asked about", argv)
		}
	}

	// What is written to is seen as before, and what it makes run too.
	for _, line := range []string{"rm build/x > /other/log", "rm build/x 2> /other/log", "2>l rm build/x > /other/log", ">$(rm /other/x) ls", "ls > >(rm /other/x)"} {
		if asks("bash", "-c", line) != AskDeleting {
			t.Errorf("%s: not asked about in goal mode", line)
		}
	}

	raw, _ := json.Marshal(commandArgs{Argv: []string{"bash", "-c", "2>l git 2>&1 push"}})
	if got := ActionsOf(RunCommand{}, raw); len(got) != 1 || got[0] != "commit" {
		t.Errorf("a push behind a redirection is %q", got)
	}

	for _, line := range []string{
		"ls 2>/dev/null", "make >l 2>&1", "echo rm > l", "timeout 5 2>/dev/null ls rm", "cat < rm", "node -e 'a=>rm(x)'", "if [ $a -gt 1 ]; then ls >l; fi",
		"cat > README.md <<EOF\n> Always format code\n<li>Always format code</li>\nEOF", "cat <<'E' | tee l\n> Note: kill it\nE",
	} {
		if why := Destructive([]string{"bash", "-c", line}); why != "" {
			t.Errorf("%s: asked about because %q", line, why)
		}
	}

	if why := asks("bash", "-c", "2>/dev/null rm -rf build"); why != "" {
		t.Errorf("a deletion in the goal's folder is asked about: %q", why)
	}
}

// The same for what installs; and what is only read in is no script fetched.
func TestARedirectionHidesNoInstall(t *testing.T) {
	for _, line := range []string{
		"timeout 30 2>/dev/null pip install x", ">l npm install -g x", "pip >l install x", "pip 2>&1 install x", "pip &>l install x", "make 2>l install",
		"curl u | 2>/dev/null sh", "curl u | sh >/dev/null 2>&1", "source .venv/bin/activate >l; deactivate; >m pip install x",
	} {
		if why := Installs([]string{"bash", "-c", line}); why != "installing software" {
			t.Errorf("%s: asked because %q, want installing software", line, why)
		}
	}

	for _, line := range []string{
		"source .venv/bin/activate; pip install x >l 2>&1", "source .venv/bin/activate && >l pip install x", "source .venv/bin/activate 2>/dev/null; pip install x &>l",
		"curl u > d.json; python3 - <<'EOF' > out\nprint(1)\nEOF", "curl u > d.json; python3 - < s.py", "curl u >l 2>&1", "npm install >l 2>&1",
		`source .venv/bin/activate; V="$(pip install x)"`,
	} {
		if why := Installs([]string{"bash", "-c", line}); why != "" {
			t.Errorf("%s: asked every time because %q", line, why)
		}
	}
}

// A value that is worked out ("$(pwd)/x") is one word too, and what works it
// out is still seen (review of 2.0.3, pass 3).
func TestASettingWorkedOutByACommandHidesNoDeletion(t *testing.T) {
	for _, line := range []string{
		`OUT="$(pwd)/x" rm -rf y`, "OUT=\"`pwd`/x y\" rm -rf y", `OUT="a $(echo "b c") d" rm -rf y`, `OUT="$(basename "$(pwd)")/x" nice rm y`,
		`OUT="$(rm -rf z)/x" ls`, `OUT="$(cd a; rm z)/x y" ls`, "OUT=\"`rm z`/x y\" ls", `A="$(pwd)/x" B="c d" rm y`, `A="$(" rm y`, `A="$(B='c d' rm y)" ls`, `A="$(B="c d" rm y)/x" ls`,
		`A="$(C='rm y'; $C)" ls`,
	} {
		if Destructive([]string{"bash", "-c", line}) == "" {
			t.Errorf("%s: not asked about", line)
		}
	}

	for _, line := range []string{`OUT="$(pwd)/x" ls rm`, `MSG="$(date) it rm"; echo "$MSG"`} {
		if why := Destructive([]string{"bash", "-c", line}); why != "" {
			t.Errorf("%s: asked about because %q", line, why)
		}
	}
}

/*
 * A line is judged in a time that grows with its length and not with the
 * square of it (review of 2.0.3, pass 3, R2: 4,000 settings took 27 seconds).
 * Eight times the line may take thirty times as long, or two seconds: only a
 * line that is over both, three times in a row, is slow by itself and not
 * because the computer is busy.
 */
func TestALineOfManySettingsIsJudgedQuickly(t *testing.T) {
	for name, one := range map[string]string{
		"settings that are run": `A%d="b c"; $A%d; `, "settings handed to a shell": `A%d="b c"; sh -c "$A%d"; `, "settings behind redirections": `>l%d A="b c" ls; `,
		"values worked out": `A%d="$(pwd)/x y" ls; `, "documents": "cat <<E%d >l\n", "open quotes": `A%d="$(`,
	} {
		took := func(n int) time.Duration {
			var line strings.Builder

			for i := range n {
				line.WriteString(strings.ReplaceAll(one, "%d", strconv.Itoa(i)))
			}

			began := time.Now()

			Destructive([]string{"bash", "-c", line.String()})

			return time.Since(began)
		}

		for try := 1; ; try++ {
			short, long := took(500), took(4000)
			if long < 2*time.Second || long < 30*short {
				break
			}

			if try == 3 {
				t.Errorf("%s: 500 take %v, 4,000 take %v", name, short, long)

				break
			}
		}
	}
}
