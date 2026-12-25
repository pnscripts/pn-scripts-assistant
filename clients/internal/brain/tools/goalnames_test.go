package tools

import (
	"math/rand"
	"strings"
	"testing"
)

// asksIn is what goal mode asks about a command run in a goal's folder.
func asksIn(dir string, argv ...string) string {
	return GoalModeAsks(RunCommand{}, mustJSON(commandArgs{Argv: argv, Dir: dir}), func(p string) bool {
		p = strings.ReplaceAll(p, `\`, "/")
		in := strings.ReplaceAll(dir, `\`, "/")

		return p == in || strings.HasPrefix(p, in+"/")
	})
}

var foldersWithSpaces = []string{"/goal dir", "/home/My Project (2)", "/home/R&D notes; old", "/home/Petar's goal"}

/*
 * A deletion inside a goal's folder is not asked about, whatever the folder is
 * called. Until 2.0.4 one that named the folder in full was, when there was a
 * space in the name.
 */
func TestADeletionInAGoalFolderWithASpaceIsNotAskedAbout(t *testing.T) {
	for _, dir := range append(foldersWithSpaces, "/goal") {
		for _, line := range []string{
			`rm "%s/x"`, `rm -rf "%s/build"`, `find "%s" -delete`, `find "%s" -name "*.o" -delete`, `find "%s/a b" -type f -exec rm {} +`, `rm -rf "%s/a b/c (1).txt" "%s/y"`,
			`cd "%s" && rm -rf "%s/x"`, `rm "%s/x"; ls`, `ls && rm "%s/x"`, `nice rm "%s/x"`, `A="b c" rm "%s/x"`, `if true; then rm "%s/x"; fi`,
			`timeout 5 rm -rf "%s/x" 2>/dev/null`, `rm "%s/Song - One.mp3"`, `git -C "%s" clean -fdx && rm "%s/x"`, "bash <<'EOF'\nrm \"%s/x\"\nEOF",
			`bash -c "rm \"%s/x\""`,
		} {
			if strings.Contains(line, `\"`) && strings.ContainsAny(dir, ";&'") {
				continue
			}

			line = strings.ReplaceAll(line, "%s", dir)

			for _, argv := range [][]string{{"bash", "-c", line}, {"sh", "-lc", line}, {"env", "A=1", "bash", "-c", line}, {"timeout", "9", "sh", "-c", line}} {
				if why := asksIn(dir, argv...); why != "" {
					t.Errorf("in %q, %q: asked about: %q", dir, argv, why)
				}
			}
		}
	}

	for _, line := range []string{`rm '/goal dir/x'`, `find '/goal dir' -delete`, `rm -rf /goal\ dir/x`, `find /goal\ dir -delete`, `sh -c 'rm "/goal dir/x"'`, `rm -rf "../goal dir/x"`} {
		if why := asksIn("/goal dir", "bash", "-c", line); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}
	}

	for _, argv := range [][]string{
		{"cmd", "/c", `del "C:\goal dir\x"`}, {"powershell", "-Command", `Remove-Item "C:\goal dir\x"`},
		{"powershell", "-Command", `Remove-Item -Recurse 'C:\goal dir\build'`}, {"rm", "/goal dir/x"}, {"find", "/goal dir", "-delete"},
	} {
		dir := "/goal dir"
		if strings.Contains(strings.Join(argv, " "), `C:\`) {
			dir = `C:\goal dir`
		}

		if why := asksIn(dir, argv...); why != "" {
			t.Errorf("%q: asked about: %q", argv, why)
		}
	}
}

// What leads out of such a folder, or may, is asked about as before.
func TestADeletionOutOfAGoalFolderWithASpaceIsAskedAbout(t *testing.T) {
	for _, dir := range foldersWithSpaces {
		for _, line := range []string{
			// Up, another folder, one that only begins the same.
			`rm "%s/../x"`, `rm "%s/a/../../x"`, `rm "%s/"../x`, `rm "%s"/../x`, `rm "%s/a"/"../../x"`, `rm "%s 2/x"`, `rm "%s2/x"`, `find "%s/.." -delete`, `find "%s"/.. -delete`,
			`rm "/other dir/x"`, `rm "%s/x" "/other dir/y"`, `rm "%s/x" /other/y`, `find "%s" /other -delete`, `rm "/other/%s/x"`, `rm /other"%s/x"`,
			// Without its quotes it is another path.
			`rm %s/x`, `echo "rm "%s/x""; rm /other/x`,
			// Filled in, worked out, spelled out.
			`rm "%s/$X"`, `rm "%s/$(cat l)"`, "rm \"%s/`cat l`\"", `rm "%s/"$X`, `rm "$D/%s/x"`, `rm "%s/".*/x`, `rm "%s"/{a,../b}`,
			// From another folder, with a path of its own.
			`cd /other && rm x "%s/x"`, `cd "%s" && rm ../x`, `cat l | xargs rm "%s/x"`,
			// What stands in quotes is a line, and no path.
			`sh -c "%s/run.sh; rm -rf /other/x"`, `bash -c "%s/run.sh && rm -rf /other/x"`, `eval "%s/run.sh; rm -rf /other/x"`, `f() { eval "%s/run.sh | rm -rf /other/x"; }; f`,
		} {
			line = strings.ReplaceAll(line, "%s", dir)

			for _, argv := range [][]string{{"bash", "-c", line}, {"env", "A=1", "sh", "-c", line}} {
				if why := asksIn(dir, argv...); why == "" {
					t.Errorf("in %q, %q: not asked about", dir, argv)
				}
			}
		}

		for _, line := range []string{`sudo rm "%s/x"`, `sudo find "%s" -delete`} {
			if why := asksIn(dir, "bash", "-c", strings.ReplaceAll(line, "%s", dir)); why != AskSystemWide {
				t.Errorf("in %q, %s: %q, want %q", dir, line, why, AskSystemWide)
			}
		}
	}

	// A setting that names the folder hides nothing behind it.
	for _, line := range []string{
		`A="$B c" A="%s/my dir" exec -a ' ' kill 1`, `A="%s/my dir" start x -verb runas`, `nice -n ' ' env A="%s/x" rm /other/y`, `A="%s/x" timeout -s '' 5 rm ../y`,
		`cmd='A="%s/my dir" kill 1; echo 'say "x y"''; eval "$cmd"`,
	} {
		for _, argv := range [][]string{{"bash", "-c", line}, {"cmd", "/c", line}, {"powershell", "-Command", line}} {
			for _, dir := range []string{"/goal", "/goal dir"} {
				if why := asksIn(dir, append(argv[:2:2], strings.ReplaceAll(line, "%s", dir))...); why == "" {
					t.Errorf("in %q, %q: not asked about", dir, argv)
				}
			}
		}
	}

	for _, argv := range [][]string{
		{"cmd", "/c", `del "C:\goal dir\..\x"`}, {"cmd", "/c", `del "C:\other dir\x"`}, {"cmd", "/c", `del C:\goal dir\x`}, {"cmd", "/c", `del "C:\goal dir\%X%"`},
		{"cmd", "/c", `del C:\goal\ dir\x`}, {"powershell", "-Command", `Remove-Item "C:\goal dir\$X"`}, {"powershell", "-Command", `Remove-Item "C:\goal dir\x","C:\other"`},
	} {
		if why := asksIn(`C:\goal dir`, argv...); why == "" {
			t.Errorf("%q: not asked about", argv)
		}
	}
}

/*
 * Each guard of the one place that asks less (goalnames.go), by itself: what
 * stands in quotes is written as one path only when it is one, in the goal, for
 * certain. The whole words of the line are judged beside it, so most of these
 * are asked about even where a guard fails; the line must stay as it is all the
 * same (review of 2.0.4, pass 9, C4).
 */
func TestWhatMayBeMoreThanAPathInTheGoalIsLeftAsItIs(t *testing.T) {
	inside := func(p string) bool { return p == "/goal dir" || strings.HasPrefix(p, "/goal dir/") }

	for guard, lines := range map[string][]string{
		"the rest of the word goes up":        {`rm "/goal dir/x"[/]..`, `rm "/goal dir"/../x`, `rm "/goal dir"/'..'/x`, `rm "/goal dir"/\.\./x`, `rm /goal\ dir/x"/../.."`},
		"an option or a second path behind":   {`rm "/goal dir/x /other/y"`, `rm "/goal dir/x -rf y"`, `rm "/goal dir/x ~/y"`, `rm "/goal dir/x \y"`, `rm "/goal dir/x ../y"`},
		"a command that runs or deletes":      {`sh -c "/goal dir/run rm x"`, `sh -c "/goal dir/run git x"`, `sh -c "/goal dir/run xargs x"`, `sh -c "/goal dir/run bash x"`, `sh -c "/goal dir/run del x"`},
		"a sign that ends a command":          {`sh -c "/goal dir/run;x"`, `sh -c "/goal dir/run&x"`, `sh -c "/goal dir/run|x"`, `sh -c "/goal dir/run<x"`, `sh -c "/goal dir/run>x"`},
		"something the shell fills in":        {`rm "/goal dir/$X"`, "rm \"/goal dir/`x`\"", "rm \"/goal dir/x\ny\""},
		"a word that began before the quotes": {`rm /other"/goal dir/x"`, `rm x"/goal dir/y"`, `rm $X"/goal dir/y"`, `rm /other/goal\ dir/x`},
		"another folder":                      {`rm "/goal dir2/x"`, `rm "/other dir/x"`, `rm "goal dir/x"`, `rm "/goal dir/../x"`},
	} {
		for _, line := range lines {
			if whole := pathsWhole(line, "/goal dir", true, inside); whole != line {
				t.Errorf("%s: %q was written as %q", guard, line, whole)
			}
		}
	}

	for _, line := range []string{`rm "/goal dir/x"`, `rm '/goal dir/x y'`, `rm /goal\ dir/x`, `A="/goal dir/x"`, `(rm "/goal dir"/x)`} {
		if whole := pathsWhole(line, "/goal dir", true, inside); whole == line {
			t.Errorf("%q was left as it is", line)
		}
	}

	// Where only the first reading would have asked.
	for _, one := range []struct{ dir, line string }{{"/goal dir", `rm "/goal dir/x"[/]..`}, {"/goal -delete dir", `find "/goal -delete dir"/../x`}} {
		if why := asksIn(one.dir, "bash", "-c", one.line); why == "" {
			t.Errorf("in %q, %s: not asked about", one.dir, one.line)
		}
	}
}

/*
 * The same line, once in a folder with a space and once in one without: what
 * is asked about in the second is asked about in the first. A fixed seed, so
 * it is the same lines every time.
 */
func TestAGoalFolderWithASpaceIsJudgedLikeAnyOther(t *testing.T) {
	random := rand.New(rand.NewSource(1224))
	pick := func(of ...string) string { return of[random.Intn(len(of))] }

	path := func() string {
		return pick(`"%s/x"`, `"%s"`, `'%s/x'`, `"%s/a b"`, `"%s/x"/y`, `"%s/.."`, `"%s"/..`, `"%s/"../x`, `"%s/a/../b"`, `"%s2/x"`, `"%s/$X"`, `"%s/"*`, `x`, `../x`, `/other`, `"/other dir/x"`,
			`$X`, `"%s/x" /other/y`, `"%s/x;y"`, `"%s/x" "%s/y"`, `"'%s/x'"`, `"%s/link/../../x"`)
	}

	command := func() string {
		return pick("rm ", "rm -rf ", "nice rm ", "find ", "A=1 rm ", `A="b c" rm `, "git -C ", "ls ", "echo ", "cd ", "timeout 5 rm ", "unlink ", "sh -c 'rm ") + path()
	}

	lines, asked := 20_000, 0
	if raceOn {
		lines = 2_000
	}

	for range lines {
		line := command()
		if strings.HasPrefix(line, "find ") {
			line += pick(" -delete", " -exec rm {} +", " -name x")
		}

		if strings.HasPrefix(line, "git ") {
			line += pick(" clean -fdx", " reset --hard", " status")
		}

		if strings.HasPrefix(line, "sh -c '") {
			line += "'"
		}

		if random.Intn(3) == 0 {
			line = command() + pick("; ", " && ", " | ", "\n", " || ") + line
		}

		argv := []string{pick("bash", "sh"), "-c", line}
		if random.Intn(4) == 0 {
			argv = append([]string{"env", "A=1"}, argv...)
		}

		in := func(dir string) string {
			var words []string
			for _, word := range argv {
				words = append(words, strings.ReplaceAll(word, "%s", dir))
			}

			return asksIn(dir, words...)
		}

		plain, spaced := in("/goal"), in("/goal dir")
		if plain != "" {
			asked++

			if spaced == "" {
				t.Errorf("%q: asked about in /goal and not in /goal dir", argv)
			}
		}
	}

	if asked < lines/4 || asked > lines*19/20 {
		t.Errorf("%d of the lines were asked about: they say little", asked)
	}
}
