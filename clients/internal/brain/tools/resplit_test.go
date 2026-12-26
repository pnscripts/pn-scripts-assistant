package tools

import (
	"strings"
	"testing"
)

/*
 * A path that is one word in a line and more than one where it is used
 * (review of 2.0.4, pass 9, C1). In "/goal dir" find writes the name into the
 * line of a shell, and xargs cuts it at its space: /goal is outside.
 */
func TestAGoalFolderWithASpaceThatIsTakenApartIsAskedAbout(t *testing.T) {
	for _, dir := range []string{"/goal dir", "/home/My Project (2)", "/home/Owner's goal"} {
		for _, line := range []string{
			`find "%s" -exec sh -c "rm -rf {}" \;`, `find "%s" -name build -exec bash -c "rm {}" \;`, `find "%s" -exec sh -c 'rm -rf {}' +`, `find "%s" -execdir sh -c "rm {}" \;`,
			`find "%s" -type d -exec ls {} \; -exec sh -c "rm -rf {}" \;`, `find "%s/a" "%s/b" -exec sh -c "cd {} && rm x" \;`, `find "%s"/* -exec sh -c "rm {}" \;`,
			`find "%s" -exec env -S "rm {}" \;`, `find "%s" -exec nice sh -c "rm {}" \;`, `find "%s" -exec sh -c "find {} -delete" \;`,
			`find "%s" -name build | xargs rm -rf "%s/y"`, `echo "%s/x" | xargs rm "%s/y"`, `find "%s" -name build | xargs rm -rf`, `echo "%s/x" | xargs rm`, `ls -d "%s"/* | xargs rm`,
			`find "%s" | sort | xargs -n1 rm`, `find "%s" | nice xargs -r rm`, `find "%s" | busybox xargs rm`, `printf '%s\n' "%s/x" | xargs rm`, `find "%s" | xargs -d ' ' rm`, `find "%s" | xargs --max-lines rm`,
			`find "%s" | xargs -I{} sh -c "rm {}"`, `find "%s" -print0 | xargs -0 -I{} sh -c "rm {}"`, `find "%s" -print0 | xargs -0I% bash -c "rm -rf %"`, `find "%s" | xargs -i sh -c "rm {}"`,
			`grep -rl foo "%s" | xargs rm`, `find "%s" | xargs -L1 -I{} rm {}`, `fd -a build | xargs rm -rf`, `find "%s" | parallel rm`, `eval rm "%s/x"`, `watch rm "%s/x"`, `parallel rm "%s/x"`,
		} {
			line = strings.ReplaceAll(strings.Replace(line, `'%s\n'`, `'%S\n'`, 1), "%s", dir)
			line = strings.Replace(line, `'%S\n'`, `'%s\n'`, 1)

			if strings.Contains(dir, "'") && strings.Contains(line, "'") && strings.Count(line, "'")%2 == 0 {
				continue
			}

			// find /home/My Project (2) -delete is no line a shell runs.
			if strings.Contains(dir, "(") && strings.Contains(line, "find {}") {
				continue
			}

			for _, argv := range [][]string{{"bash", "-c", line}, {"env", "A=1", "sh", "-c", line}} {
				if why := asksIn(dir, argv...); why == "" {
					t.Errorf("in %q, %q: not asked about", dir, argv)
				}
			}
		}

		for _, argv := range [][]string{
			{"find", dir, "-exec", "sh", "-c", "rm -rf {}", ";"}, {"find", dir, "-exec", "true", ";", "-exec", "sh", "-c", "rm {}", ";"}, {"env", "-S", "rm " + dir + "/x"},
		} {
			if why := asksIn(dir, argv...); why == "" {
				t.Errorf("in %q, %q: not asked about", dir, argv)
			}
		}
	}

	// Names that arrive whole, and those that hold no folder's name.
	for _, line := range []string{
		`find "/goal dir" -name build -print0 | xargs -0 rm -rf`, `find "/goal dir" -print0 | xargs -0 rm -rf "/goal dir/y"`, `find "/goal dir" -print0 | xargs --null rm`, `find "/goal dir" | xargs -d '\n' rm`,
		`find "/goal dir" | xargs -I{} rm {}`, `find "/goal dir" -print0 | xargs -0 -I{} rm "{}"`, `find "/goal dir" -exec sh -c "rm '{}'" \;`, `find "/goal dir" -exec sh -c 'rm "{}"' \;`,
		`find "/goal dir" -exec rm -rf {} +`, `find "/goal dir" -exec rm {} \;`, `find . -name x | xargs rm`, `ls | xargs rm`, `find . -exec sh -c "rm {}" \;`, `echo '"/goal dir/x"' | xargs rm`,
		`cd "/goal dir" && find a -type f | sort | xargs rm`, `git ls-files | xargs rm`, `env -S 'rm "/goal dir/x"'`,
	} {
		if why := asksIn("/goal dir", "bash", "-c", line); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}
	}

	// In a folder without a space these stay in it.
	for _, line := range []string{
		`find "/goal" -exec sh -c "rm -rf {}" \;`, `find /goal -name build | xargs rm -rf /goal/y`, `echo "/goal/x" | xargs rm`, `ls -d /goal/* | xargs rm`, `find /goal | xargs -I{} sh -c "rm {}"`,
	} {
		if why := goalAsks("bash", "-c", line); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}
	}
}

// What xargs makes of a text, in any goal's folder.
func TestWhatXargsIsHandedIsReadAsXargsReadsIt(t *testing.T) {
	for _, line := range []string{
		`echo "x /other/y" | xargs rm`, `echo "'/other/x'" | xargs rm`, `echo "-rf /other" | xargs rm`, `echo -e "a\n/other/x" | xargs rm`, `echo "a,/other/x" | xargs -d , rm`, `printf '%s/%s' "" other | xargs rm`,
		`echo -e '\x2fother' | xargs rm`, `printf '%.1s' /goal/x | xargs rm -rf`, `echo "x /other" | xargs -I{} sh -c "rm {}"`, `echo "rm /other/x" | xargs -I{} sh -c {}`, `echo "'rm /other/x'" | xargs sh -c`,
		`echo "/other/x" | xargs nice rm`, `echo "rm /other/x" | xargs nice`, `find . -exec sh -c "rm -rf {}/.." \;`,
		`find "$PWD" -execdir rm -rf y \;`, `find /goal -maxdepth 0 -execdir rm y \;`, `find "/goal dir" -execdir sh -c "rm y" \;`, `find sub/.. -execdir nice rm {} y \;`,
	} {
		for _, dir := range []string{"/goal", "/goal dir"} {
			if why := asksIn(dir, "bash", "-c", line); why == "" {
				t.Errorf("in %q, %s: not asked about", dir, line)
			}
		}
	}

	for _, line := range []string{`echo a b | xargs rm`, `echo /goal/x | xargs rm`, `printf '%s\n' a b | xargs rm`, `echo "a b" | xargs -I{} rm {}`, `ls | xargs -n 1 echo`} {
		if why := goalAsks("bash", "-c", line); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}
	}
}

/*
 * cmd parts words at , ; and = as well as at a space (pass 9, C2), and needs
 * no space behind the name of a command of its own.
 */
func TestCmdPartsPathsAtMoreThanASpace(t *testing.T) {
	for _, dir := range []string{`C:\goal dir`, `C:\goaldir`} {
		for _, line := range []string{
			`del "%s\x",C:\other\y`, `del "%s\x";"C:\other d\y"`, `erase "%s\x"=C:\other\y`, `rd "%s\x",C:\other`, `del /q "%s\x",,;C:\other\y`, `rmdir /s /q "%s\x";C:\other`, `DEL "%s\x",C:\other\y`,
			`if exist x del "%s\x",C:\other\y`, `ls & del "%s\x";C:\other\y`, `"del "%s\x",C:\other\y"`, `cmd /c del "%s\x",C:\other\y`, `del,C:\other\y`, `del/q "%s\x" C:\other\y`, `del"C:\other\y"`,
			`cd /d C:\other & del,x`, `cd "C:\other d" & del/f x`,
		} {
			line = strings.ReplaceAll(line, "%s", dir)

			for _, argv := range [][]string{{"cmd", "/c", line}, append([]string{"cmd", "/c"}, strings.Fields(line)...), {"cmd.exe", "/s", "/c", line}, {"env", "A=1", "cmd", "/c", line}} {
				if why := asksIn(dir, argv...); why == "" {
					t.Errorf("in %q, %q: not asked about", dir, argv)
				}
			}
		}

		// Written into cmd, and behind another shell.
		for _, argv := range [][]string{
			{"bash", "-c", `echo 'del "` + dir + `\x",C:\other\y' | cmd`}, {"bash", "-c", `cmd /c 'del "` + dir + `\x",C:\other\y'`}, {"powershell", "-Command", `cmd /c 'del "` + dir + `\x",C:\other\y'`},
		} {
			if why := asksIn(dir, argv...); why == "" {
				t.Errorf("in %q, %q: not asked about", dir, argv)
			}
		}

		for _, argv := range [][]string{
			{"cmd", "/c", `del "` + dir + `\x" "` + dir + `\y"`}, {"cmd", "/c", `del "` + dir + `\a,b=d.txt"`}, {"powershell", "-Command", `Remove-Item "` + dir + `\x","` + dir + `\y"`},
			{"powershell", "-Command", `Remove-Item '` + dir + `\a,b=c.txt'`}, {"bash", "-c", `rm a=b`}, {"bash", "-c", `rm "a,/other/x"`},
		} {
			if why := asksIn(dir, argv...); why != "" {
				t.Errorf("in %q, %q: asked about: %q", dir, argv, why)
			}
		}
	}

	for _, line := range []string{`rd/s/q C:\x`, `del/q C:\x`, `del,x`, `del"C:\a b"`, `ls & erase;x`} {
		if Destructive([]string{"cmd", "/c", line}) == "" {
			t.Errorf("%s: not known as deleting", line)
		}
	}

	for _, line := range []string{`cmd /c '(DEL/q x)'`, `echo 'del,x' | cmd`, `cmd /c "rd/s/q x"`} {
		if Destructive([]string{"bash", "-c", line}) == "" {
			t.Errorf("%s: not known as deleting", line)
		}
	}

	for _, line := range []string{`echo a,b;c=d`, `set A=del`, `echo "x,del y"`, `model/x`} {
		if why := Destructive([]string{"cmd", "/c", line}); why != "" {
			t.Errorf("%s: known as deleting: %q", line, why)
		}
	}
}

// Options whose letters stand together hide nothing behind them (pass 9, L1).
func TestLettersWrittenTogetherHideNoCommand(t *testing.T) {
	for _, line := range []string{
		`env -iC / rm x`, `env -iu A rm /other`, `env -iC / sudo rm x`, `env -i0C/ rm x`, `env -vu A -C / rm x`, `env -iS "rm /other/x"`, `env -vS "-C / rm x"`, `env -a name rm /other/x`, `env --argv0 name rm /other/x`,
		`env -ia name rm /other/x`, `env -uA rm /other/x`, `env - rm /other/x`, `ls | xargs --max-lines rm /other/x`, `ls | xargs -ri rm /other/{}`, `ls | xargs -0rn 1 rm /other/x`, `nice -n5 rm /other/x`, `timeout -vk 5 9 rm /other/x`,
		`ionice -tc 3 rm /other/x`, `stdbuf -i0 -oL rm /other/x`, `exec -cla name rm /other/x`, `time -vo log rm /other/x`, `ls | xargs -J % rm % /other/x`,
	} {
		argv := []string{"bash", "-c", line}

		if Destructive(argv) == "" || goalAsks(argv...) == "" {
			t.Errorf("%s: destructive %q, goal mode %q", line, Destructive(argv), goalAsks(argv...))
		}

		if strings.Contains(line, "sudo") && goalAsks(argv...) != AskSystemWide {
			t.Errorf("%s: %q, want %q", line, goalAsks(argv...), AskSystemWide)
		}
	}

	for _, argv := range [][]string{{"env", "-iC", "/", "rm", "x"}, {"env", "-iu", "A", "sudo", "rm", "x"}, {"env", "-iS", "rm '/other/x'"}} {
		if Destructive(argv) == "" || goalAsks(argv...) == "" {
			t.Errorf("%q: destructive %q, goal mode %q", argv, Destructive(argv), goalAsks(argv...))
		}
	}

	for _, line := range []string{`env -iC /goal/a rm x`, `env -iu A rm x`, `env -C a -u B rm x`} {
		if why := goalAsks("bash", "-c", line); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}
	}
}

// parallel gives a shell its words as a line, and what it hands on is not
// worked out: a deletion through it is asked about in a goal.
func TestParallelIsReadLikeXargs(t *testing.T) {
	for _, line := range []string{
		`ls | parallel rm`, `parallel rm ::: /other/x`, `parallel -j4 --bar rm -rf {} ::: a b`, `parallel "rm {}" ::: x`, `parallel --jobs 4 -k rm :::: list`, `parallel ::: "rm /other/x" ls`, `echo "rm /other/x" | parallel`,
		`parallel sh -c ::: "rm /other/x"`, `find . | parallel -0 nice rm`, `nice parallel rm ::: x`,
	} {
		argv := []string{"bash", "-c", line}

		if Destructive(argv) == "" || goalAsks(argv...) == "" {
			t.Errorf("%s: destructive %q, goal mode %q", line, Destructive(argv), goalAsks(argv...))
		}
	}

	if why := goalAsks("bash", "-c", `parallel sudo apt-get ::: update`); why != AskSystemWide {
		t.Errorf("sudo in parallel: %q", why)
	}

	for _, line := range []string{`ls | parallel gzip`, `parallel convert {} {.}.png ::: *.jpg`, `parallel --version`, `parallel -j 4 echo ::: a b`} {
		argv := []string{"bash", "-c", line}

		if why := Destructive(argv) + goalAsks(argv...); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}
	}
}

// PowerShell's Invoke-Expression runs the text it is given.
func TestInvokeExpressionIsRead(t *testing.T) {
	for _, line := range []string{
		`iex "Remove-Item C:\other\x"`, `Invoke-Expression 'del C:\other\x'`, `Invoke-Expression -Command "Remove-Item C:\other\x"`, `ls; iex "cd C:\other; del x"`, `'Remove-Item C:\other\x' | iex`, `iex "iex 'del C:\other\x'"`,
		`if ($a) { iex "Remove-Item C:\other\x" }`, `"cd C:\other; del x" | Invoke-Expression`,
	} {
		for _, argv := range [][]string{{"powershell", "-Command", line}, {"pwsh", "-NoProfile", "-c", line}} {
			if Destructive(argv) == "" || asksIn(`C:\goal dir`, argv...) == "" {
				t.Errorf("%q: destructive %q, goal mode %q", argv, Destructive(argv), asksIn(`C:\goal dir`, argv...))
			}
		}
	}

	for _, argv := range [][]string{{"powershell", "-Command", `iex "Remove-Item 'C:\goal dir\x'"`}, {"powershell", "-Command", `iex "Get-ChildItem"`}, {"iex", "-S", "mix"}, {"bash", "-c", "iex -S mix"}} {
		if why := asksIn(`C:\goal dir`, argv...); why != "" {
			t.Errorf("%q: asked about: %q", argv, why)
		}
	}
}

// env cuts a path at its space, but the program it names is asked about too.
func TestAPathBehindEnvsSplitIsAlsoReadWhole(t *testing.T) {
	for _, line := range []string{
		`env -S "C:/a b/sudo" rm /other/x`, `x=$(env -S "/opt/my tools/unlink" /other/a)`, `env -S "C:/a b/find" it's -delete`,
		`env -S A="b c" rm /other/x`, `cmd='env -S A="b c" git stash drop 2>>l'; eval "$cmd"`, `nice env --split-string="/opt/my tools/rm" /other/x`,
	} {
		argv := []string{"bash", "-c", line}
		if Destructive(argv) == "" {
			t.Errorf("%s: not recognised as deleting", line)
		}
	}

	for _, line := range []string{`env -S "C:/a b/sudo" rm /other/x`, `x=$(env -S "/opt/my tools/unlink" /other/a)`} {
		if asksIn("/goal", "bash", "-c", line) == "" {
			t.Errorf("%s: goal mode is silent", line)
		}
	}

	if line := `env -S "C:/a b/npm" install -g x`; Installs([]string{"bash", "-c", line}) == "" {
		t.Errorf("%s: not recognised as installing", line)
	}
}

/*
 * -execdir runs its command for the place find begins in too, in the folder
 * above it. Only a test in front of the command, in a line without "not" and
 * "or", says that the place is left out (review of 2.0.4, pass 10, finding 1).
 */
func TestOnlyATestThatHoldsLeavesOutTheStartOfFind(t *testing.T) {
	for _, dir := range []string{"/goal dir", "/goaldir"} {
		for _, rest := range []string{
			`-not -type f -execdir rm -rf other \;`, `! -type f -execdir rm -rf other \;`, `-type f -o -type d -execdir rm -rf other \;`, `-type d -execdir rm y \; -o -type f`,
			`-type f -or -type d -execdir rm y \;`, `-type f , -execdir rm y \;`, `\( -type f -o -name "goal*" \) -execdir rm y \;`, `-not \( -type f \) -execdir rm y \;`,
			`-execdir rm y -mindepth 1 \;`, `-execdir rm y \; -type f`, `-execdir rm y -type f \;`, `-execdir rm y \; -execdir ls -mindepth 1 \;`, `-fprintf -type f -execdir rm y \;`,
			`-mindepth 0 -execdir rm y \;`, `-mindepth 1 -mindepth 0 -execdir rm y \;`, `-name x -false -o -execdir rm y \;`, `-type f,d -execdir rm y \;`, `-execdir rm {} y \;`,
			`-name x $NOT -type f -execdir rm y \;`, `-name x "$NOT" -type f -execdir rm y \;`, `$(cat l) -type f -execdir rm y \;`, `-exec rm a + /other/y \;`, `-exec ls a + /other/y \; -exec rm b + /other/y \;`,
		} {
			for _, argv := range [][]string{{"bash", "-c", `find "` + dir + `" ` + rest}, {"env", "sh", "-c", `cd /; nice find "` + dir + `" ` + rest}} {
				if why := asksIn(dir, argv...); why == "" {
					t.Errorf("in %q, %q: not asked about", dir, argv)
				}
			}
		}

		for _, rest := range []string{
			`-type f -execdir rm -rf other \;`, `-mindepth 1 -execdir rm -rf other \;`, `-name "*.tmp" -type f -execdir rm y \;`, `-mindepth 1 -maxdepth 2 -type d -execdir rm -rf build \;`,
			`-name "*.tmp" -execdir rm {} \;`, `-name "*.tmp" -execdir rm -f {} +`, `-name "*.tmp" -execdir rm -f -- {} \;`, `-name a -o -name b -execdir rm {} \;`,
		} {
			if why := asksIn(dir, "bash", "-c", `find "`+dir+`" `+rest); why != "" {
				t.Errorf("in %q, find %s: asked about: %q", dir, rest, why)
			}
		}
	}
}

// Careful ways to hand names to xargs whole (pass 10, finding 2).
func TestNamesHandedToXargsWithCareStayQuiet(t *testing.T) {
	for _, dir := range []string{"/goal dir", "/goaldir"} {
		for _, line := range []string{
			`find . -name '*.o' | xargs -d $'\n' rm`, `git ls-files -o | xargs -d $'\n' rm`, `ls -t *.bak | tail -n +6 | xargs -d $'\n' -r rm --`, `ls | xargs --delimiter=$'\n' rm`, `ls | xargs -d$'\n' rm`,
			`printf '%s\0' a b | xargs -0 rm`, `printf "%s\0" 1.txt 2.txt | xargs -0 rm`, `printf '%s\0' "@/x" "@/y z" | xargs -0 rm`, `printf 'a\0b\0' | xargs -0 rm -f`, `printf '%s\000' a | xargs --null rm`,
			`find "@" -name x | xargs -d $'\n' rm`, `ls | xargs -d '\n' rm`,
			`ls | xargs -d $'\n' -I{} rm {}/y`, `ls * | xargs -d $'\n' -I{} rm {}`, `ls * | xargs -d $'\n' rm`, `ls * | xargs -I{} rm {}/y`, `ls -d */ | xargs -d $'\n' -I{} rm {}/y`,
		} {
			line = strings.ReplaceAll(line, "@", dir)
			if why := asksIn(dir, "bash", "-c", line); why != "" {
				t.Errorf("in %q, %s: asked about: %q", dir, line, why)
			}
		}

		for _, line := range []string{
			`printf '%s\0' a /other/x | xargs -0 rm`, `printf 'a\0/other/x' | xargs -0 rm`, `printf 'a\0../y\0' | xargs -0 rm`, `printf '\057other/x' | xargs -0 rm`, `printf '\057other/x' | xargs -0 rm`,
			`printf '%s\0' a | xargs rm`, `printf '%s\n' a /other/x | xargs -d $'\n' rm`, `echo -e 'a\n/other/x' | xargs -d $'\n' rm`, `echo 'a;/other/x' | xargs -d $'\x3b' rm`, `echo 'ax/other/x' | xargs -d $'\170' rm`,
			`printf '\x2fother' | xargs -0 rm`, `printf '%s\0' a "$X" | xargs -0 rm`, `printf '%c' /goal/x | xargs rm -rf`, `printf '%c\n' "@/x" | xargs -d $'\n' rm -rf`, `printf 'a\0/other/x' | xargs -0 -n1 rm`, `echo "ab/other/x" | xargs -d "$S" rm`, `echo -e 'a\0/other/x' | xargs -0 rm`, `cd $'\n' && rm x`,
			// An empty line is an empty name there: "/y" is what is left.
			`ls * | xargs -d $'\n' -I{} rm {}/y`, `ls -R | xargs -d '\n' -I{} rm "{}"/y`, `ls a b | xargs -d $'\n' -INAME bash -c "ls NAME && rm \"NAME\"/y" NAME`, `printf 'a\n\nb\n' | xargs -d $'\n' -I{} rm {}/y`,
		} {
			line = strings.ReplaceAll(line, "@", dir)
			if why := asksIn(dir, "bash", "-c", line); why == "" {
				t.Errorf("in %q, %s: not asked about", dir, line)
			}
		}
	}

	// A shell behind xargs runs what it is handed, wherever that is.
	for _, line := range []string{`echo "rm x" | xargs -I{} sh -c {}`, `echo "rm x" | xargs sh -c`, `echo "rm x" | nice xargs -I% bash -c %`} {
		if Destructive([]string{"bash", "-c", line}) == "" {
			t.Errorf("%s: not known as deleting", line)
		}
	}
}

// A ^ keeps a comma only from cmd itself: del still parts its words there. And
// cmd needs no space before a path that begins with . or \ (pass 10, 4 and 5).
func TestCmdReadsPathsBehindACaretAndWithoutASpace(t *testing.T) {
	for _, dir := range []string{`C:\goal dir`, `C:\goaldir`} {
		for _, line := range []string{
			`del "%s\x"^,C:\other`, `del "%s\x"^;C:\other\y`, `rd "%s\x"^=C:\other`, `del x^,C:\other\y`, `rd..`, `del../x`, `cd sub & del../../x`, `dir & (rd..)`, `@del../x`,
		} {
			if why := asksIn(dir, "cmd", "/c", strings.ReplaceAll(line, "%s", dir)); why == "" {
				t.Errorf("in %q, %s: not asked about", dir, line)
			}
		}
	}

	for _, line := range []string{`rd\other`, `del..\x`, `dir & rd..\x`} {
		if Destructive([]string{"cmd", "/c", line}) == "" {
			t.Errorf("%s: not known as deleting", line)
		}
	}

	if read := cmdSeparated(`cd rd\a & del x & copy del..\b c`); len(read) > 0 {
		t.Errorf("names that begin like a command are taken apart: %q", read)
	}

	for _, argv := range [][]string{
		{"cmd", "/c", `type del.txt`}, {"cmd", "/c", `copy rd\a b`}, {"cmd", "/c", `cd rd\a`}, {"cmd", "/c", `del.log`}, {"bash", "-c", `cat rd/x del..x`}, {"powershell", "-Command", `rd\tool.exe`},
	} {
		if why := Destructive(argv); why != "" {
			t.Errorf("%q: known as deleting: %q", argv, why)
		}
	}
}

// Review pass 11, finding 3: an empty name between two others is a name too,
// and dir leaves an empty line between two folders as ls does.
func TestAnEmptyNameHandedToXargsIsAskedAbout(t *testing.T) {
	for _, dir := range []string{"/goal dir", "/goaldir"} {
		for line, want := range map[string]bool{
			`printf '%s\0' "" a | xargs -0 -I{} rm -rf {}/other`: true,
			`printf 'a\0\0b\0' | xargs -0 -I{} rm -rf {}/other`:  true,
			`dir a b | xargs -d $'\n' -I{} rm -rf {}/other`:      true,
			`dir -R | xargs -d $'\n' -I{} rm -rf {}/other`:       true,
			`printf '%s\0' a b | xargs -0 -I{} rm -rf {}/other`:  false,
			`dir | xargs -d $'\n' -I{} rm -rf {}/other`:          false,
			`dir -d a b | xargs -d $'\n' -I{} rm -rf {}/other`:   false,
		} {
			if why := asksIn(dir, "bash", "-c", line); (why != "") != want {
				t.Errorf("in %q, %s: asked %q, want a question: %v", dir, line, why, want)
			}
		}
	}
}

// Finding 7: a test of find filled in by the shell may be "or".
func TestATestOfFindFilledInByTheShellIsAskedAbout(t *testing.T) {
	for _, dir := range []string{"/goal dir", "/goaldir"} {
		for rest, want := range map[string]bool{
			`-type f -$X -type d -execdir rm -rf other \;`:     true,
			`-type f "-$X" -type d -execdir rm -rf other \;`:   true,
			`-mindepth 1 -${X} -true -execdir rm -rf other \;`: true,
			`-type f -name "*.tmp" -execdir rm -rf other \;`:   false,
			`-mindepth 1 -true -execdir rm -rf other \;`:       false,
		} {
			if why := asksIn(dir, "bash", "-c", `find "`+dir+`" `+rest); (why != "") != want {
				t.Errorf("in %q, find %s: asked %q, want a question: %v", dir, rest, why, want)
			}
		}
	}
}
