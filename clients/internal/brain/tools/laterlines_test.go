package tools

import "testing"

/*
 * A deletion behind cmd's "if exist", in a trap, or written into a shell is a
 * deletion (review passes 3 to 5 of 2.0.3).
 */
func TestACommandThatRunsLaterOrElsewhereIsKnown(t *testing.T) {
	for _, line := range []string{
		`if exist x del y`, `if not exist x rd /s /q y`, `if exist "my dir" del y`, `if /i "%A%"=="b c" del y`, `if a==b del y`, `if %N% equ 1 del y`, `if defined A git clean -fd`, `if errorlevel 1 del y`,
		`if exist x (echo a) else (if exist y del z)`, `if exist x if exist y del z`,
		`trap 'rm -rf x' EXIT`, `trap "git reset --hard" INT TERM`, `trap 'cd y; rm x' EXIT; ls`, `trap -- 'rm x' EXIT`, `trap "sh -c 'rm x'" EXIT`, `trap rm\ x EXIT`,
		`echo 'rm -rf x' | bash`, `echo "rm -rf x" | sh`, `echo git reset --hard | bash -s`, `printf 'rm %s\n' x | sh`, `printf '%s\n' 'ls' 'git clean -fd' | nice bash`, `bash <<< 'rm -rf x'`, `echo 'rm x' | tee log | bash -x`,
		`echo 'rm x' | source /dev/stdin`, `echo del x | cmd`, `echo "echo 'rm x' | sh" | bash`, `cat <<< 'rm x' | bash`, "cat <<EOF | bash\nrm -rf x\nEOF", `echo -e 'ls\nrm x' | bash -`, `busybox sh <<< "rm x"`,
	} {
		for _, argv := range [][]string{{"bash", "-c", line}, {"cmd", "/c", line}, {"env", "A=1", "bash", "-c", line}, {"flock", "l", "-c", line}} {
			deletes(t, argv...)
		}
	}

	for _, line := range []string{
		`if exist x type y`, `if not exist build mkdir build`, `if a==b echo c`, `trap - EXIT`, `trap '' INT`, `trap 'echo done' EXIT`, `trap`, `trap -p`, `echo 'ls -la' | bash`, `echo 'rm x' | grep rm`, `echo 'rm x'; ls | bash`,
		`echo "rm x" | bash script.sh`, `cat script.sh | bash`, `echo 'rm x' | tee notes.txt`, `echo 'rm x' > notes.txt; bash <<< 'ls'`, `printf 'git %s\n' status log | sh`, `if [ "$A" == b ]; then ls; fi`,
	} {
		for _, argv := range [][]string{{"bash", "-c", line}, {"env", "A=1", "bash", "-c", line}} {
			if destructive, goal, _, consent, _ := questions(argv); destructive+goal+consent != "" {
				t.Errorf("%q: asked about: %q, %q, %q", argv, destructive, goal, consent)
			}
		}
	}

	if _, _, actions, consent, _ := questions([]string{"bash", "-c", `echo 'pipx install y && git commit -m z' | bash`}); consent != "installing software" || actions != "commit" {
		t.Errorf("an install written into a shell: consent %q, actions %q", consent, actions)
	}
}

// In a goal each of these is judged from the folder it runs in.
func TestAGoalPlacesWhatRunsLaterOrElsewhere(t *testing.T) {
	for _, line := range []string{
		// A function, from where it is called.
		`f() { rm -rf x; }; cd /other; f`, `f() { rm -rf x; }; cd /other && f`, "f() {\n  rm -rf x\n}\ncd /other\nf", `function f { cd /other; rm x; }; f`, `function f { rm x; }; cd /other; f`, `function f() { rm x; }; cd ..; if a; then f; fi`,
		`f() ( rm x ); cd /other; f`, `f() { g; }; g() { rm x; }; cd /other; f`, `f() { cd /other; }; f; rm x`, `f() { cd /other; }; g() { f; rm x; }; g`, `f() { rm "$D"; }; D=/other/x; f`, `f() { rm x; }; (cd /other; f)`,
		`f() { if a; then { rm x; }; fi; }; cd /other; f`, `f() { f; rm x; }; cd /other; f`,
		// A trap, from every folder the line comes to.
		`trap 'rm -rf x' EXIT; cd /other`, `cd build; trap 'rm x' EXIT; cd ..; cd ..`, `trap 'rm -rf /other/x' EXIT`, `trap 'cd /other; rm x' EXIT`, `trap clean EXIT; clean() { rm x; }; cd /other`, `trap 'rm -rf "$T"' EXIT`,
		`T=/other/x; trap 'rm -rf "$T"' EXIT`,
		// Written into a shell.
		`echo 'cd /other && rm x' | bash`, "cat <<EOF | bash\nrm -rf /other/x\nEOF", "cat <<'EOF' | nice bash -s\ncd /other\nrm x\nEOF", `cd /other; echo 'rm x' | sh`, `printf 'rm %s\n' x /other/y | sh`, `cat <<< 'rm /other/x' | bash`,
		`c='rm /other/x'; echo "$c" | bash`, `echo 'rm /other/x' | tee log | sudo -u me bash`, "source /dev/stdin <<EOF\nrm /other/x\nEOF", `echo 'bash <<< "rm /other/x"' | bash`,
		`cd /other; if exist x del y`,
		// A folder with a space that the shell fills in, where only the rough
		// reading sees the command.
		`start "title" rm "$D/my dir/x"`, `cmd /c "git -C ""$D/my dir"" clean -fd"`, `start "title" git --git-dir="/goal/$X y" stash drop`,
	} {
		for _, argv := range [][]string{{"bash", "-c", line}, {"env", "A=1", "sh", "-c", line}} {
			if why := goalAsks(argv...); why == "" {
				t.Errorf("%q: not asked about", argv)
			}
		}
	}

	for _, argv := range [][]string{
		{"cmd", "/c", `if exist x del C:\other\y`}, {"cmd", "/c", `cd /d C:\other & if exist x del y`}, {"cmd", "/c", `if exist x cd C:\other & del y`}, {"powershell", "-Command", `if exist a ls "/goal/b" | del "/goal/x"`}, {"powershell", "-Command", `function f { Remove-Item x }; cd C:\other; f`},
	} {
		if why := goalAsks(argv...); why != AskDeleting {
			t.Errorf("%q: %q, want %q", argv, why, AskDeleting)
		}
	}

	for _, line := range []string{
		`f() { rm -rf x; }; cd build; f`, `function f { rm x; }; f`, `f() { rm x; }; f; f; ls`, `f() { cd build; }; f; rm x`, `f() { f; }; f`, `trap 'rm -rf build' EXIT; cd sub`,
		`echo 'rm -rf build' | bash`, "cat <<EOF | bash\nrm -rf /goal/x\nEOF", `cd sub && echo 'rm x' | bash`, `if exist x del y`, `{ ls; echo a; } | sort`, `ls | { xargs rm; }`, `find . -name x | { sort; } | wc`,
		`cleanup() { rm -f x.tmp; }; trap cleanup EXIT; make`,
	} {
		if why := goalAsks("bash", "-c", line); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}
	}
}
