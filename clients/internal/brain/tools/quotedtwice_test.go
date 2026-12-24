package tools

import "testing"

// A name with a space in it hides no command, however it is written and
// however many shells stand around it (review passes 5 and 6 of 2.0.3).
func TestANameWithASpaceHidesNoCommandInAnyShell(t *testing.T) {
	for _, line := range []string{
		`git -C my\ dir reset --hard`, `env -C my\ dir rm x`, `git -C my\ dir\ 2 -c "a.b=c d" clean -fdx`, "git -C my` dir reset --hard",
		`bash -c "bash -c \"git -C 'my dir' reset --hard\""`, `bash -c 'bash -c "git -C \"my dir\" reset --hard"'`, `bash -c "bash -c \"bash -c \\\"git -C 'my dir' reset --hard\\\"\""`,
		`bash -c "eval \"git -C 'my dir' reset --hard\""`, `eval "git -C 'my dir' reset --hard"`, `sh -c "nice bash -c \"env -C 'my dir' rm x\""`, `bash -c "git -C my\\ dir reset --hard"`,
		`cmd /c "git -C ""my dir"" reset --hard"`, "cmd /c \"git -C `\"my dir`\" reset --hard\"", `cmd /c "echo ""a b"" & git -C ""my dir"" clean -fd"`,
		`start "title" cmd /c del x`, `start "my title" git clean -fd`, `start "" /wait cmd /c rd /s /q x`, `bash -c "cd /tmp; git -C \"/goal dir/$X/a b\" reset --hard"`,
	} {
		for _, argv := range everyShell(line) {
			deletes(t, argv...)
		}
	}

	for _, line := range []string{
		`git -C my\ dir status`, `bash -c "bash -c \"git -C 'my dir' log\""`, `eval "echo 'a b'"`, `cmd /c "echo ""a rm b"""`, `start "my title" notepad x`, `cat my\ rm\ notes.txt`, `echo "say \"rm it\""`,
		`echo it\ is git clean -n`,
	} {
		for _, argv := range everyShell(line) {
			if destructive, goal, _, consent, _ := questions(argv); destructive+goal+consent != "" {
				t.Errorf("%q: asked about: %q, %q, %q", argv, destructive, goal, consent)
			}
		}
	}
}

func TestAGoalPlacesADeletionTwoShellsDeep(t *testing.T) {
	for _, line := range []string{
		`cd /tmp; git -C "/goal/$X/a b" reset --hard`, `bash -c "cd /tmp; git -C \"/goal/$X/a b\" reset --hard"`, `git -C ..\ x/../../y reset --hard`, `rm my\ dir/../../x`, `bash -c "bash -c \"git -C '/other dir' reset --hard\""`,
	} {
		for _, argv := range [][]string{{"bash", "-c", line}, {"cmd", "/c", line}, {"env", "A=1", "sh", "-c", line}} {
			if why := goalAsks(argv...); why != AskDeleting {
				t.Errorf("%q: %q, want %q", argv, why, AskDeleting)
			}
		}
	}

	for _, line := range []string{`git -C my\ dir reset --hard`, `bash -c "bash -c \"git -C 'my dir' reset --hard\""`, `rm -rf my\ dir/x`} {
		if why := goalAsks("bash", "-c", line); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}
	}
}
