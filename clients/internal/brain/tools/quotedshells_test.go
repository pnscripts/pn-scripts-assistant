package tools

import (
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/rules"
)

// deletes is whether every question about a command says that it deletes.
func deletes(t *testing.T, argv ...string) {
	t.Helper()

	destructive, goal, actions, consent, _ := questions(argv)

	if destructive == "" || destructive == Unread {
		t.Errorf("%q: not known as a command that cannot be undone: %q", argv, destructive)
	}

	if consent != destructive || !strings.Contains(actions, rules.Delete) {
		t.Errorf("%q: consent %q, actions %q", argv, consent, actions)
	}

	_ = goal
}

/*
 * On Windows a program is often named by a path with a space in it, as a word
 * of its own behind cmd /c, or in quotes in front of a line in quotes. Older
 * than 2.0.3 (review pass 5).
 */
func TestAProgramNamedByAPathWithASpaceIsKnown(t *testing.T) {
	for _, argv := range [][]string{
		{"cmd", "/c", `C:\Program Files\Git\cmd\git.exe`, "reset", "--hard"}, {"cmd.exe", "/d", "/c", `C:\Program Files\Git\cmd\git.exe`, "clean", "-fdx"},
		{"cmd", "/c", `C:\Program Files (x86)\Tools\rm.exe`, "-rf", "x"}, {"cmd", "/c", `C:\Program Files\Git\bin\bash.exe`, "-c", "rm -rf x"},
		{"cmd", "/c", "call", `C:\Program Files\Git\cmd\git.exe`, "-C", `C:\my dir`, "reset", "--hard"}, {"cmd", "/c", `\\server\my share\git.exe`, "clean", "-fd"},
	} {
		deletes(t, argv...)
	}

	for _, line := range []string{
		`"C:\Program Files\Git\bin\bash.exe" -c "rm -rf x"`, `"C:\Program Files\Git\bin\sh.exe" -lc "cd y && rm -rf x"`, `"/opt/my tools/bash" -c "rm -rf x"`, `'/opt/my tools/bash' -c 'git reset --hard'`,
		`"C:\Program Files\PowerShell\7\pwsh.exe" -Command "Remove-Item x"`, `"/opt/my tools/bash" -c "ls; if true; then rm x; fi"`, `nice "/opt/my tools/sh" -c "rm $X"`,
	} {
		for _, argv := range everyShell(line) {
			if argv[0] == "powershell" || argv[0] == "pwsh" {
				argv[len(argv)-1] = "& " + line
			}

			deletes(t, argv...)
		}
	}

	// What deletes nothing is nobody's question.
	for _, argv := range [][]string{
		{"cmd", "/c", `C:\Program Files\Git\cmd\git.exe`, "status"}, {"cmd", "/c", `C:\Program Files\rm tools\show.exe`, "x"}, {"cmd", "/c", "echo", "/my dir/rm x"},
		{"bash", "-c", `"/opt/my tools/bash" -c "ls -la x"`}, {"cmd", "/c", `"C:\Program Files\Git\bin\bash.exe" -c "git status && ls"`},
	} {
		if destructive, goal, _, consent, _ := questions(argv); destructive+goal+consent != "" {
			t.Errorf("%q: asked about: %q, %q, %q", argv, destructive, goal, consent)
		}
	}
}

// A folder with a space, handed to cmd as a word of its own, is one folder in
// goal mode too.
func TestAPathWithASpaceIsOneWordOfCmd(t *testing.T) {
	for _, argv := range [][]string{{"cmd", "/c", "del", `C:\goal dir\x`}, {"cmd", "/c", "cd", "/d", `C:\goal dir`, "&&", "del", "x"}} {
		if why := asksIn(`C:\goal dir`, argv...); why != "" {
			t.Errorf("%q: asked about: %q", argv, why)
		}
	}

	for _, argv := range [][]string{
		{"cmd", "/c", "del", `C:\other dir\x`}, {"cmd", "/c", "del", `C:\goal dir\..\x`}, {"cmd", "/c", "cd", "/d", `C:\goal dir 2`, "&&", "del", "x"}, {"cmd", "/c", "del", `C:\goal dir\x`, `C:\other`},
		{"cmd", "/c", `C:\Program Files\Git\cmd\git.exe`, "-C", `C:\other`, "reset", "--hard"},
	} {
		if why := asksIn(`C:\goal dir`, argv...); why != AskDeleting {
			t.Errorf("%q: %q, want %q", argv, why, AskDeleting)
		}
	}
}
