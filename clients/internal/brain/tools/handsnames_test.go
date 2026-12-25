package tools

import (
	"strings"
	"testing"
)

/*
 * fd -x and forfiles /c run a command for what they find, as find -exec does.
 * Until 2.0.5 neither was read: fd -x rm was nobody's deletion.
 */
func TestWhatFdAndForfilesRunIsRead(t *testing.T) {
	for _, line := range []string{
		`fd -x rm`, `fd -X rm -rf`, `fd -e o -x rm {}`, `fd --exec rm {} \;`, `fd --exec-batch=rm`, `fdfind foo /x --exec rm`, `fd -HIx rm`, `fd -tf -xrm`, `nice fd . -x sh -c 'rm {}'`, `fd -x ls \; -x rm`, `fd -j 4 -x nice rm {}`,
		`forfiles /c "cmd /c del @file"`, `forfiles /p C:\x /s /m *.log /d -30 /c "cmd /c del @path"`, `forfiles -c "cmd /c rd /s /q @file"`, `FORFILES /C "cmd /c 0x64el @file"`, `forfiles /c "powershell Remove-Item @file"`,
	} {
		shells := [][]string{{"bash", "-c", line}}
		if strings.Contains(strings.ToLower(line), "forfiles") {
			shells = [][]string{{"cmd", "/c", line}, {"powershell", "-Command", line}, {"cmd", "/c", "echo a & " + line}}
		}

		for _, argv := range shells {
			if Destructive(argv) == "" {
				t.Errorf("%q: not known as deleting", argv)
			}
		}
	}

	for _, argv := range [][]string{{"fd", "-x", "rm", "{}"}, {"forfiles", "/c", "cmd /c del @file"}} {
		if Destructive(argv) == "" {
			t.Errorf("%q: not known as deleting", argv)
		}
	}

	for _, line := range []string{`fd rm`, `fd -e rm`, `fd -t x rm`, `fd -E x rm`, `fd foo -x echo`, `fd -x wc -l {}`, `fd --exclude=-x rm`, `fd -exec rm`} {
		if why := Destructive([]string{"bash", "-c", line}); why != "" {
			t.Errorf("%s: known as deleting: %q", line, why)
		}
	}

	for _, line := range []string{`forfiles`, `forfiles /m del`, `forfiles /p C:\x /c "cmd /c echo @file"`} {
		if why := Destructive([]string{"cmd", "/c", line}); why != "" {
			t.Errorf("%s: known as deleting: %q", line, why)
		}
	}

	for line, want := range map[string]bool{
		`fd package.json -x npm install -g x`: true, `find . -name package.json -exec npm install -g x \;`: true, `find . -exec ls {} + -exec pip install x \;`: true, `fd pip -x echo install`: false, `find . -name install`: false,
	} {
		if why := Installs([]string{"bash", "-c", line}); (why != "") != want {
			t.Errorf("%s: known as an install: %q, want %v", line, why, want)
		}
	}
}

func TestAGoalPlacesWhatFdDeletes(t *testing.T) {
	for _, dir := range []string{"/goal dir", "/goaldir"} {
		for line, want := range map[string]bool{
			`fd -e o -x rm`: false, `fd -e o -x rm {}`: false, `fd '\.o$' -X rm -rf`: false, `fd build "@" -x rm -rf {}`: false, `fd . "@/a" "@/b" --exec rm {} \;`: false, `fd -a build -x rm -rf {}`: false,
			`fd . sub -x rm {.}.o`: false, `fd -C sub . -x rm y`: false, `fd . /other -x echo {}`: false,
			`fd . /other -x rm`: true, `fd . /other -x rm y`: true, `fd . /other -x rm {}`: true, `fd . "@" /other -X rm`: true, `fd . .. -x rm {}`: true, `fd -x rm {}/../..`: true, `fd -x rm {//}/..`: true, `fd . --search-path /other -x rm`: true,
			`fd --search-path=/other -x rm`: true, `fd -C /other . -x rm y`: true, `fd -HC/other . -x rm y`: true, `fd --base-directory /other -x rm {/}`: true, `fd . -x rm /other/y`: true, `fd . -x sh -c 'cd /other && rm y'`: true,
			`fd . $X -x rm`: true, `cd /other && fd -x rm`: true, `fd -x ls \; -x rm /other/x`: true, `fd . / -x cat {} | xargs rm`: true, `fd list -x cat {} | xargs rm`: true, `fd -xcat | xargs rm`: true, `fd . -x sudo ls`: true,
		} {
			if why := asksIn(dir, "bash", "-c", strings.ReplaceAll(line, "@", dir)); (why != "") != want {
				t.Errorf("in %q, %s: asked %q, want a question: %v", dir, line, why, want)
			}
		}
	}

	// A name written into the line of a shell is cut at its space there.
	if why := asksIn("/goal dir", "bash", "-c", `fd . "/goal dir" -x sh -c "rm {}"`); why == "" {
		t.Error("a path that is taken apart is not asked about")
	}
}

func TestAGoalPlacesWhatForfilesDeletes(t *testing.T) {
	for _, dir := range []string{`C:\goal dir`, `C:\goaldir`} {
		for line, want := range map[string]bool{
			`forfiles /c "cmd /c del @file"`: false, `forfiles /p "HERE" /s /m *.log /c "cmd /c del /q @path"`: false, `forfiles /s /c "cmd /c del @relpath"`: false, `forfiles /p "HERE\logs" /d -30 /c "cmd /c if @isdir==FALSE del @file"`: false,
			`forfiles /p C:\other /c "cmd /c echo @path"`: false,
			`forfiles /p C:\other /c "cmd /c del @file"`:  true, `forfiles /p C:\other /s /c "cmd /c del @path"`: true, `forfiles /c "cmd /c del C:\other\x"`: true, `cd /d C:\other & forfiles /c "cmd /c del @file"`: true,
			`forfiles /p %X% /c "cmd /c del @file"`: true, `forfiles /c "cmd /c cd /d C:\other & del x"`: true, `forfiles /c "cmd /c del 0x22C:\other\x0x22"`: true,
		} {
			if why := asksIn(dir, "cmd", "/c", strings.ReplaceAll(line, "HERE", dir)); (why != "") != want {
				t.Errorf("in %q, %s: asked %q, want a question: %v", dir, line, why, want)
			}
		}
	}
}

/*
 * In cmd /q and /s behind del and rd are switches. Anywhere else a word that
 * begins with / is a place: until 2.0.5 goal mode took them for one there too.
 */
func TestTheSwitchesOfDelAndRdAreNoPathsInCmd(t *testing.T) {
	for _, dir := range []string{`C:\goal dir`, `C:\goaldir`} {
		for line, want := range map[string]bool{
			`rd /s /q build`: false, `del /q *.obj`: false, `del /f /s /q "HERE\out"`: false, `erase /Q/F x`: false, `del/q x`: false, `rd/s/q build`: false, `rmdir /S /Q "HERE\build"`: false, `del /a:h x`: false, `del /ah-r /p x`: false,
			`if exist build rd /s /q build`: false, `cd sub && del /q x`: false, `call del /q x`: false, `@del /q x & @rd /s /q y`: false, `cmd /c rd /s /q build`: false,
			`rd /s /q C:\other`: true, `del /q ..\x`: true, `del /other/x`: true, `del /qx`: true, `rd /q/../../x`: true, `rd /f x`: true, `del /q,C:\other\x`: true, `cd .. & rd /s /q x`: true, `del /q %X%`: true, `del \other\x`: true, `cd \other & del x`: true, `del \\server\x`: true, `del sub\..\x`: false, `del sub\..\..\x`: true,
			`bash -c "rmdir /s"`: true, `rmdir.exe /s`: true, `C:\bin\rmdir /s`: true, `rm /q`: true, `powershell -Command rd /s x`: true, `del /`: true,
		} {
			line = strings.ReplaceAll(line, "HERE", dir)

			for _, argv := range [][]string{{"cmd", "/c", line}, {"cmd.exe", "/d", "/s", "/c", line}, {"env", "A=1", "cmd", "/c", line}} {
				if why := asksIn(dir, argv...); (why != "") != want {
					t.Errorf("in %q, %q: asked %q, want a question: %v", dir, argv, why, want)
				}
			}
		}
	}
}

// Handed over by another shell, or word by word.
func TestOnlyCmdHasSwitchesBehindDelAndRd(t *testing.T) {
	for _, argv := range [][]string{{"bash", "-c", "rmdir /s"}, {"rmdir", "/s"}, {"bash", "-c", "rm -rf /q"}, {"powershell", "-Command", "rd /s"}, {"cmd", "/c", "echo rmdir /s | bash"}, {"env", "rmdir", "/q"}, {"bash", "-c", `cmd /c 'del /q ..\x'`}} {
		if goalAsks(argv...) == "" {
			t.Errorf("%q: not asked about", argv)
		}
	}

	// Handed over word by word, and written into cmd.
	for _, argv := range [][]string{{"cmd", "/c", "rd", "/s", "/q", "build"}, {"bash", "-c", `cmd /c "rd /s /q build"`}, {"bash", "-c", `echo 'del /q x' | cmd`}} {
		if why := goalAsks(argv...); why != "" {
			t.Errorf("%q: asked about: %q", argv, why)
		}
	}
}

// What the reviews of 2.0.4 found that no version saw.
func TestNamesFromElsewhereAreAskedAbout(t *testing.T) {
	for _, dir := range []string{"/goal dir", "/goaldir"} {
		for line, want := range map[string]bool{
			`ls --recursive | xargs -d '\n' -I{} rm -rf {}/other`: true, `ls --recurs | xargs -d '\n' -I{} rm -rf {}/other`: true, `dir --recursive | xargs -d '\n' -I{} rm -rf {}/other`: true,
			`ls -a | xargs -I{} rm -rf {}/other`: true, `ls --all | xargs -I{} sh -c "cd {} && rm -rf other"`: true,
			`ls | xargs -ra /other/list rm`: true, `ls | xargs -0a list rm`: true, `ls | xargs --arg=list rm`: true, `ls | xargs --arg list rm`: true, `xargs -ra list rm`: true,
			`ls | sort /other/list | xargs rm`: true, `ls | tail -n 5 /other/list | xargs rm`: true, `ls | grep x /other/list | xargs rm`: true, `ls | grep -e x list | xargs rm`: true, `ls | sort --files0-from=list | xargs rm`: true,

			`ls --reverse | xargs -d '\n' -I{} rm -rf {}/x`: false, `ls -a | xargs rm`: false, `ls -A | xargs -I{} rm -rf {}/x`: false, `ls | xargs -rn 1 rm`: false, `ls | sort -t . -k 2 | xargs rm`: false, `ls | sort -rn - | xargs rm`: false,
			`ls | head -n 5 | xargs rm`: false, `ls | tail -5 | xargs rm`: false, `ls | grep -v x | xargs rm`: false, `ls | grep -A 2 -e x | xargs rm`: false, `ls | grep -E "a|b" | uniq | xargs rm`: false,
		} {
			if why := asksIn(dir, "bash", "-c", line); (why != "") != want {
				t.Errorf("in %q, %s: asked %q, want a question: %v", dir, line, why, want)
			}
		}
	}

	for _, line := range []string{`>nul rd\y`, `2>nul rd..\y`, `> nul del..\y`, `,rd\y`, `call rd..\y`, `if exist x del..\y`, `if not exist x rd\y`, `if a==b rd\y`, `if 1 == 1 rd\y`, `if /i not a==b rd\y`, `if exist x (dir) else rd\y`, `for %i in (a) do rd\y`, `start /b rd\y`, `start "" rd\y`} {
		if Destructive([]string{"cmd", "/c", line}) == "" {
			t.Errorf("%s: not known as deleting", line)
		}
	}

	for _, line := range []string{`type rd\y >nul`, `if exist rd\y dir`, `call x rd\y`, `copy >nul rd\a b`, `start notepad rd\y`} {
		if why := Destructive([]string{"cmd", "/c", line}); why != "" {
			t.Errorf("%s: known as deleting: %q", line, why)
		}
	}
}
