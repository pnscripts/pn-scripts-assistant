package tools

import (
	"slices"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/rules"
)

/*
 * A value in quotes that is empty or has a space in it is one word of the
 * command (review of 2.0.3, pass 5, S2): "xargs -d ' ' rm" was read as xargs
 * with rm for its -d, and 'git -C "my dir" reset --hard' as "git dir".
 */
func TestAQuotedValueHidesNoCommand(t *testing.T) {
	deletes := []string{
		`echo a b | xargs -d ' ' rm`, `echo a b | xargs -d " " rm -rf`, `echo a b | xargs -E '' rm`, `cat l | xargs -d '' git push --force`,
		`git -C "my dir" reset --hard`, `git -C 'my dir' clean -fdx`, `git -c "user.name=A B" push --force`, `env -C "my dir" rm -rf x`, `flock "my lock" rm x`,
		`timeout --signal "" 5 rm x`, `nice -n "" rm x`, `env "A=b c" rm x`, `"/opt/my tools/rm" x`, `>"a b" git -C "my dir" reset --hard`,
		`A="b c" git -C "my dir" reset --hard`, `cd a && xargs -d ' ' rm <l`, `c='git -C "my dir" reset --hard'; $c`, `echo "it's"; git -C "my dir" reset --hard`,
		`git -C "it's my dir" reset --hard`,
	}

	for _, line := range deletes {
		for _, argv := range [][]string{
			{"bash", "-c", line}, {"sh", "-lc", line}, {"env", "A=1", "bash", "-c", line}, {"flock", "l", "-c", line}, {"powershell", "-Command", line},
			{"bash", "-c", `if true; then ` + line + `; fi`},
		} {
			if Destructive(argv) == "" {
				t.Errorf("%q deletes, and is not asked about", argv)
			}

			if !slices.Contains(ActionsOf(RunCommand{}, mustJSON(commandArgs{Argv: argv})), rules.Delete) {
				t.Errorf("%q deletes, and no rule is told", argv)
			}
		}
	}

	// The same handed to a shell once more, whatever holds it together.
	for _, line := range []string{
		`sh -c 'git -C "my dir" reset --hard'`, `sh -c "git -C 'my dir' reset --hard"`, `sh -c "git -C \"my dir\" reset --hard"`,
		`A="$(nice -n " " rm x)" ls`, `echo "$(git -C "my dir" reset --hard)"`, `A="$(env -C "my dir" rm x)" ls`, `A="$(git -C "$HOME/my dir" clean -fdx)"`, `cmd /c "git -C "my $D" reset --hard"`, `cmd /c "env -C "" rm x"`,
		`cmd /c "git -C "my dir" reset --hard"`, `cmd /c "nice -n "" git -C "my dir" reset --hard"`, `CMD="cd b; env -C "my dir" rm x"; $CMD`,
		`A='it'\''s'; env -u ' ' rm x`, `bash -c 'A='my dir'; nice -n ' ' rm x'`,
		`cd a; bash -c "echo a | xargs -d ' ' rm"`, `sudo sh -c "xargs -d ' ' rm"`,
	} {
		if Destructive([]string{"bash", "-c", line}) == "" {
			t.Errorf("%s deletes, and is not asked about", line)
		}
	}

	for _, line := range []string{
		`env -C "my dir" pip install x`, `nice -n "" apt install x`, `flock "my lock" npm install -g x`, `sh -c 'env -C "my dir" pip install x'`,
		`source .venv/bin/activate; pip install "a b"; deactivate; nice -n "" pip install "a b"`,
	} {
		if Installs([]string{"bash", "-c", line}) == "" {
			t.Errorf("%s installs, and is not asked about", line)
		}
	}

	for _, line := range []string{`sudo -p "" git commit -m x`, `env -C "my dir" git push`, `git -C "my dir" commit -m "a b"`} {
		if !slices.Contains(ActionsOf(RunCommand{}, mustJSON(commandArgs{Argv: []string{"bash", "-c", line}})), rules.Commit) {
			t.Errorf("%s: no rule is told", line)
		}
	}

	if why := goalAsks("bash", "-c", `env -C "/other/my dir" rm x`); why != AskDeleting {
		t.Errorf("goal mode: %q", why)
	}
}

// What only talks of deleting stays as it was.
func TestAQuotedTextIsNoCommand(t *testing.T) {
	for _, line := range []string{
		`git -C "my dir" status`, `git commit -m "remove the rm call"`, `echo "a b" ""`, `grep -d '' "rm x" f`, `xargs -d ' ' ls`, `printf '%s\n' "git reset --hard"`,
		`source .venv/bin/activate; pip install "a b"`, `. .venv/bin/activate && nice -n "" pip install 'a b' "c d"`,
		`env "A=rm x" ls`, `git -C "my dir" log --grep "clean -f"`,
	} {
		argv := []string{"bash", "-c", line}

		if why := ConsentFor(RunCommand{}, mustJSON(commandArgs{Argv: argv})); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}

		if why := goalAsks(argv...); why != "" {
			t.Errorf("%s: asked about in a goal: %q", line, why)
		}
	}

	if why := goalAsks("bash", "-c", `cat l | xargs -d ' ' ls; rm "a b" "c d"; git -C "my dir" reset --hard`); why != "" {
		t.Errorf("deletions in the goal's folder: asked about: %q", why)
	}

	// An option in front of git's own command hides it no longer.
	for _, line := range []string{"git --no-pager clean -fdx", "git --no-pager -C a reset --hard", "git -p push --force"} {
		if Destructive(strings.Fields(line)) == "" {
			t.Errorf("%s is not asked about", line)
		}
	}
}

/*
 * On Windows a program is often named by its whole path in quotes, with a
 * space in it (review of 2.0.3, pass 6): PowerShell runs it behind "&", cmd as
 * it stands.
 */
func TestAProgramNamedByAQuotedWindowsPathIsRead(t *testing.T) {
	const git = `"C:\Program Files\Git\bin\git.exe"`

	pwsh, cmd := []string{"powershell", "-Command"}, []string{"cmd", "/c"}

	for _, c := range []struct {
		shell []string
		line  string
	}{
		{pwsh, "& " + git + " reset --hard"}, {pwsh, "& 'C:\\Program Files\\Git\\bin\\git.exe' reset --hard"}, {pwsh, "cd a; & " + git + ` -C "my dir" clean -fdx`},
		{[]string{"pwsh", "-NoProfile", "-c"}, "& " + git + " push --force"}, {pwsh, git + " reset --hard"},
		{cmd, git + " reset --hard"}, {cmd, "cd a && " + git + " clean -fdx"}, {cmd, `"` + git + ` reset --hard"`}, {cmd, "@" + git + " reset --hard"},
		{[]string{"cmd.exe", "/s", "/c"}, `"` + git + ` -C "C:\my dir" clean -fdx"`},
		{cmd, `"C:\Моите програми\Git\git.exe" reset --hard`}, {cmd, `"C:\Program Files (x86)\GnuWin32\bin\rm.exe" -rf x`},
	} {
		argv := append(slices.Clone(c.shell), c.line)

		if Destructive(argv) == "" {
			t.Errorf("%q deletes, and is not asked about", argv)
		}

		if !slices.Contains(ActionsOf(RunCommand{}, mustJSON(commandArgs{Argv: argv})), rules.Delete) {
			t.Errorf("%q deletes, and no rule is told", argv)
		}
	}

	for _, shell := range [][]string{pwsh, cmd} {
		if argv := append(shell[:2:2], `& "C:\Program Files\Python 3\python.exe" -m pip install x`); Installs(argv) == "" {
			t.Errorf("%q installs, and is not asked about", argv)
		}

		// The project's own, and what deletes nothing.
		if argv := append(shell[:2:2], `& "C:\My Project\.venv\Scripts\pip.exe" install x`); Installs(argv) != "" {
			t.Errorf("%q: the project's own pip is asked about", argv)
		}

		if argv := append(shell[:2:2], "& "+git+` status "C:\my files\rm.txt"`); Destructive(argv) != "" {
			t.Errorf("%q: asked about", argv)
		}

		if argv := append(shell[:2:2], "& "+git+" commit -m x"); !slices.Contains(ActionsOf(RunCommand{}, mustJSON(commandArgs{Argv: argv})), rules.Commit) {
			t.Errorf("%q: no rule is told", argv)
		}

		if argv := append(shell[:2:2], "& "+git+" -C /other reset --hard"); goalAsks(argv...) != AskDeleting {
			t.Errorf("%q: goal mode does not ask", argv)
		}

		if argv := append(shell[:2:2], "& "+git+" reset --hard"); goalAsks(argv...) != "" {
			t.Errorf("%q: goal mode asks: %q", argv, goalAsks(argv...))
		}
	}
}
