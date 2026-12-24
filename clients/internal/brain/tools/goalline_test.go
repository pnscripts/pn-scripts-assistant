package tools

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

// goalAsks is what goal mode asks about a command run in the goal's folder.
func goalAsks(argv ...string) string {
	raw, _ := json.Marshal(commandArgs{Argv: argv, Dir: "/goal"})

	return GoalModeAsks(RunCommand{}, raw, func(p string) bool { return p == "/goal" || strings.HasPrefix(p, "/goal/") })
}

/*
 * In a goal a deletion outside its folder is asked about, and so is one whose
 * target cannot be read from the line: that is the question the agreement
 * promises. Until 2.0.3 the line was cut at $( ), a back quote and a brace,
 * and rm was judged without its paths.
 */
func TestAGoalAsksAboutADeletionItCannotPlace(t *testing.T) {
	for _, line := range []string{
		// Worked out by another command.
		"rm -rf $(cat list)", "rm -rf $(pwd)/x /other/y", "rm -rf `cat l`", `rm -rf "$(cat list)"`, "rm -rf build $(cat list)", "rm -rf <(ls)",
		"timeout 5 rm -rf $(cat list)", "A=1 rm $(cat l)", "if true; then rm $(cat l); fi", "git clean -fd $(cat l)", "rm A=$(pwd) /other/y",
		"echo $(rm -rf {/other/a,b})", "x=$(rm $(cat l))", `bash -c 'rm -rf $(cat list)'`, `eval "rm -rf \$(cat list)"`, "ls > >(rm $(cat l))",
		// Braces, spelled out.
		"rm -rf {/other/a,/other/b}", "rm -rf {build,/other/b}", "rm -rf ../{a,b}", "rm -rf {.,..}/x", "rm -rf {a,{b,../../c}}", "rm -rf /{goal,other}/x",
		"rm -rf " + strings.Repeat("{a,b}", 12),
		// What the shell fills in otherwise.
		"rm -rf $D", "rm -rf ~you/x", "rm -rf ~+/../x", "rm -rf $'\\x2fother'", "rm -rf .*/x", "rm -rf .?/x", "find .* -delete", "find -L .*/x -exec rm {} +", "chmod -R 700 .*",
		// The rest of the command on the next line.
		"rm -rf \\\n/other/x",
		"cat <<EOF\n$(rm {/other/a,b})\nEOF", "find . -exec sh -c 'rm -rf /other/x' \\;", "rm -rf ${D:-$(cat l)}", "rm @(../a|b)",
		"cd /other && rm -rf /goal/x y", "git checkout -- $(cat l)", "git -C $(cat l) reset --hard", "rm -rf git reset $(cat l)",
		// A command kept in a setting.
		`c="rm -rf"; $c /other/x`, `c='rm -rf'; ${c} build /other/x`, `c="rm -rf"; eval "$c /other/x"`, `c="rm -rf"; sh -c "$c /other/x"`, `c=rm; c="rm -rf"; $c /other/x`,
		`if a; then c="rm -rf"; else c=ls; fi; $c /other/x`, `cmd="rm -rf \"$D\""; eval "$cmd"`, `export c="rm -rf"; $c /other/x`, `D=/other; cd $D && rm -rf x`,
		// From another folder.
		"cd /other && rm -rf x", "cd /other; rm -rf x", "cd ..; rm -rf x", "cd && rm -rf x", "cd ~ && rm -rf x", "cd $D && rm -rf x", `cd "$(mktemp -d)" && rm -rf x`,
		"pushd /other && rm -rf x", "if cd /other; then rm -rf x; fi", "cd build && cd ../.. && rm -rf x", "(cd /other && rm -rf x)", "cd /other && (rm -rf x)", "cd /other && nice bash -c 'rm x'",
		"cd /other\nrm -rf x", "(cd build); cd /other; rm x", "cd /other && cd build && cd - && rm x",
		"env -C/other rm x", "env -iC/other rm x",
		// Handed in from elsewhere.
		"cat list | xargs rm -rf", "xargs rm -rf < list", "xargs -a list rm", "find /other -name x | xargs rm", "find .. | sort | xargs -0 rm", `xargs rm <<< "/other/x"`,
		"find . | sed s/a/b/ | xargs rm", "echo /other/x | xargs rm", "cat l | nice xargs -n1 rm",
		// Fed to a shell.
		"bash <<EOF\nrm -rf {/other/a,b}\nEOF", `bash <<< 'rm -rf $(cat l)'`,
	} {
		if why := goalAsks("bash", "-c", line); why != AskDeleting {
			t.Errorf("%s: %q, want %q", line, why, AskDeleting)
		}
	}

	for _, argv := range [][]string{
		{"cmd", "/c", `cd /d C:\other && del x`}, {"cmd", "/c", `cd .. & rd /s /q x`}, {"cmd", "/c", `del %TEMP%\x`},
		{"powershell", "-Command", `cd C:\other; Remove-Item x`}, {"powershell", "-Command", `Remove-Item (Get-Content list)`}, {"powershell", "-Command", `Remove-Item a,/other/b`},
		{"powershell", "-Command", `Get-ChildItem /other | Remove-Item`}, {"powershell", "-Command", `if ($x) { Set-Location /other; Remove-Item x }`},
		{"nice", "bash", "-c", "rm -rf $(cat l)"}, {"flock", "l", "-c", "cd /other && rm x"}, {"env", "-C/other", "rm", "x"},
	} {
		if why := goalAsks(argv...); why != AskDeleting {
			t.Errorf("%q: %q, want %q", argv, why, AskDeleting)
		}
	}
}

// And what stays in the goal's folder is done without a question, or goal
// mode would stop at every step.
func TestAGoalDeletesInItsOwnFolderWithoutAsking(t *testing.T) {
	for _, line := range []string{
		"rm -rf build", "rm -rf ./build dist/", "rm *.tmp", "rm -f build/*.o src/**/*.pyc", "rm -rf ./{dist,build}", "rm -rf {dist,build}/*", "rm -rf /goal/{a,b}", "rm x{1..9}.log",
		"rm -rf .cache .??* .[!.]*", "rm -rf node_modules && npm install", "rm -rf build; mkdir build && cd build && cmake .. && make -j$(nproc)", `rm "a b.txt" 'c d'`,
		"cd build && rm -rf *", "cd /goal/build && rm -rf x", "cd build && make && cd .. && rm -rf build", "cd build && cd - && rm -rf build", "(cd /usr/share && ls); rm -rf build",
		"for d in a b; do (cd $d && make); done; rm -rf build", "pushd build && make; popd; rm -rf build", "rm -rf build && echo $(date) > log", `echo "$(date) done"; rm x`,
		`V="$(node -v)"; rm -rf build; echo "$V {a,b}"`, "rm -rf build # and {/other/a,/other/b}", `echo "{/other/a,/other/b}"; rm x`, `c="rm -rf"; $c build`, "D=build; cd $D && rm -rf x",
		"find . -name '*.tmp' -delete", "find . -name '.*' -type f -delete", `find build -type d -exec rm -rf {} +`, `find . -name "*.pyc" | xargs rm -f`, "find . -name x -print0 | sort -z | xargs -0 rm",
		"git ls-files -o --exclude-standard | xargs rm", "ls build | grep old | xargs rm", "git checkout -- src", "git clean -fdx && npm ci", "git reset --hard HEAD~1", "git restore src/{a,b}.go",
		"rm -rf build 2>/dev/null || true", "[ -d build ] && rm -rf build", "rm -rf \\\n  build \\\n  dist", "cat > clean.sh <<EOF\nrm -rf build\nEOF\nrm x", "env -Cbuild rm x", "chmod -R u+rwX build",
		`git commit -m "$(cat msg)" && rm msg`, "test -f x && { rm x; }", "case $1 in clean) rm -rf build;; esac", "mkdir -p {a,b} && rm -rf tmp", "ls /other/{a,b}; rm x", "cd /other && ls", "ls | xargs echo", "nice find . -name x | timeout 5 xargs rm", "cd /tmp && rm -rf /goal/build", "cd /tmp && nice rm -rf /goal/build",
		"cat <<'EOF'\n$(rm {/other/a,b})\nEOF", "rm -rf !(keep)", "git push --force origin $(git branch --show-current)", "git reset --hard $(git merge-base a b)", `find . -name "*.log" -exec sh -c 'gzip x' \\;`,
	} {
		if why := goalAsks("bash", "-c", line); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}
	}

	for _, argv := range [][]string{
		{"rm", "-rf", "build"}, {"rm", "x.tmp"}, {"cmd", "/c", "rd build & mkdir build"}, {"cmd", "/c", `cd build && del *.obj`}, {"cmd", "/c", `if exist build (rd build)`},
		{"powershell", "-Command", "Remove-Item -Recurse build; New-Item build"}, {"powershell", "-Command", "if (Test-Path build) { Remove-Item -Recurse build }"},
		{"powershell", "-Command", "Get-ChildItem build | Remove-Item"},
	} {
		if why := goalAsks(argv...); why != "" {
			t.Errorf("%q: asked about: %q", argv, why)
		}
	}
}

// Goal mode judges a long or a deep line in a time that grows with its length
// (the limits are those of TestALineOfManySettingsIsJudgedQuickly).
func TestAGoalJudgesALongLineQuickly(t *testing.T) {
	for name, one := range map[string]string{
		"settings": `A%d="b c"; $A%d; `, "one setting again and again": `A="b %d"; $A; `, "substitutions in each other": `echo $(`, "quotes in each other": `echo "$(`,
		"braces": `rm {a,b}{c,d}{e,f}; `, "braces in each other": `rm {a,`, "pipes": `find . | `, "pipes to a deletion": `sort | xargs rm; ls | `, "folders": `cd a%d; rm x; `,
		"documents": "cat <<E%d\n", "shells": `bash -c `, "brackets": `(cd a; `, "a setting that doubles": `A="x$A$A"; `,
	} {
		took := func(n int) time.Duration {
			var line strings.Builder

			for i := range n {
				line.WriteString(strings.ReplaceAll(one, "%d", strconv.Itoa(i)))
			}

			began := time.Now()

			goalAsks("bash", "-c", line.String())

			return time.Since(began)
		}

		for try := 1; ; try++ {
			short, long := took(250), took(2000)
			if long < 2*time.Second || long < 30*short {
				break
			}

			if try == 3 {
				t.Errorf("%s: 250 take %v, 2,000 take %v", name, short, long)

				break
			}
		}
	}
}

// Names read from a file are not in the command either, without any shell.
func TestAGoalAsksAboutNamesReadFromAFile(t *testing.T) {
	for _, line := range []string{"xargs -a list rm", "xargs -alist rm -rf", "xargs -0 --arg-file=list rm", "nice xargs -n 1 -a list rm", "xargs --arg-file list rm"} {
		if why := goalAsks(strings.Fields(line)...); why != AskDeleting {
			t.Errorf("%s: %q, want %q", line, why, AskDeleting)
		}
	}

	for _, line := range []string{"xargs -a list ls", "xargs rm -a", "xargs rm build"} {
		if why := goalAsks(strings.Fields(line)...); why != "" {
			t.Errorf("%s: asked about: %q", line, why)
		}
	}
}

// A goal's own folder may have a space in its name (review of 2.0.3, pass 6,
// L1). What leads out of it is asked about as before.
func TestAGoalInAFolderWithASpaceInItsName(t *testing.T) {
	in := func(dir string, argv ...string) string {
		return GoalModeAsks(RunCommand{}, mustJSON(commandArgs{Argv: argv, Dir: dir}), func(p string) bool { return p == dir || strings.HasPrefix(p, dir+"/") })
	}

	for _, dir := range []string{"/goal dir", "/home/My Project (2)", "/goal"} {
		for _, line := range []string{
			`git -C "%s" clean -fdx`, `git -C "%s" reset --hard`, `git -C '%s' reset --hard`, `git -C "%s/sub" checkout -- .`, `env -C "%s" rm -rf x`, `env --chdir="%s" rm -rf x`,
			`cd "%s" && rm -rf build`, `sh -c 'git -C "%s" reset --hard'`,
		} {
			line = strings.ReplaceAll(line, "%s", dir)

			for _, argv := range [][]string{{"bash", "-c", line}, {"env", "A=1", "sh", "-c", line}} {
				if why := in(dir, argv...); why != "" {
					t.Errorf("in %q, %q: asked about: %q", dir, argv, why)
				}
			}
		}

		for _, line := range []string{
			`git -C "/other dir" reset --hard`, `git -C '%s/../other dir' clean -fdx`, `env -C "/other dir" rm -rf x`, `env --chdir="/other dir" rm x`, `rm -rf "/other dir/x"`,
			`git -C "%s 2" reset --hard`, `sh -c 'git -C "/other dir" reset --hard'`, `git -C "$D/my dir" reset --hard`,
		} {
			line = strings.ReplaceAll(line, "%s", dir)

			if why := in(dir, "bash", "-c", line); why != AskDeleting {
				t.Errorf("in %q, %s: %q, want %q", dir, line, why, AskDeleting)
			}
		}
	}
}
