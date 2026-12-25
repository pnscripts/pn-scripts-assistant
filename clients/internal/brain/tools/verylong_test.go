package tools

import (
	"slices"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/rules"
)

// readUpTo is the length a command line is read up to, as the known limits
// say it: 64 KB with everything in it.
const readUpTo = 64 << 10

// everyShell hands a line to each kind of shell, and to a program that hands
// it on.
func everyShell(line string) [][]string {
	return [][]string{
		{"bash", "-c", line}, {"sh", "-lc", line}, {"cmd", "/c", line}, {"powershell", "-Command", line}, {"pwsh", "-NoProfile", line}, {"busybox", "sh", "-c", line},
		{"env", "A=1", "bash", "-c", line}, {"flock", "l", "-c", line}, {"script", "-c", line}, {"timeout", "5", "sh", "-c", line}, {"find", ".", "-exec", "sh", "-c", line, ";"},
	}
}

/*
 * The redirections of a line are found in one pass (review of 2.0.3, pass 6,
 * R1: 28 KB of the first took 13 seconds, 80 KB of the second 28 and in goal
 * mode 42). The third is the same fault in the quotes. Four times the line
 * takes about four times as long; sixteen is the square. Only three times in a
 * row over eight times is slow by itself, and not because the computer is
 * busy.
 */
func TestRedirectionsAndQuotesAreFoundInOnePass(t *testing.T) {
	for name, one := range map[string]string{
		"a quote that may pair either way": `a"<"a b<c `, "the same behind two backslashes": `a \\"<"a b"`, "a quote that closes nothing": `'x'\" `,
	} {
		for question, ask := range map[string]func(argv []string){
			"destructive": func(argv []string) { Destructive(argv) },
			"goal mode":   func(argv []string) { goalAsks(argv...) },
		} {
			took := func(bytes int) time.Duration {
				line := strings.Repeat(one, bytes/len(one))
				began := time.Now()

				ask([]string{"bash", "-c", line})

				return time.Since(began)
			}

			for try := 1; ; try++ {
				short, long := took(8<<10), took(32<<10)
				if long < 8*short {
					break
				}

				if try == 3 {
					t.Errorf("%s, %s: 8 KB take %v, 32 KB take %v", question, name, short, long)

					break
				}
			}
		}
	}
}

/*
 * A command line over the length that is read is asked about by every question
 * and in every shell, before anything looks at it: also one that would only
 * take long, and a plain one. Up to that length an ordinary line is judged by
 * what it does.
 */
func TestAVeryLongCommandLineIsAskedAbout(t *testing.T) {
	line := "echo " + strings.Repeat("some words; ls; ", 2*readUpTo/16)
	lines := append(everyShell(line), []string{"echo", line}, append([]string{"ls"}, strings.Fields(line)...))

	for _, one := range []string{`a"<"a b<c `, `a \\"<"a b"`} {
		lines = append(lines, everyShell(strings.Repeat(one, 16*readUpTo/len(one)))...)
	}

	// Taking a megabyte apart (JSON) is all there is to do, and slow under -race.
	unreadTakes := time.Second
	if raceOn {
		unreadTakes = 10 * time.Second
	}

	for _, argv := range lines {
		began := time.Now()
		destructive, goal, actions, consent, installs := questions(argv)
		took := time.Since(began)

		if destructive != Unread || consent != Unread || installs != Unread || goal != AskDeleting {
			t.Errorf("%.60q: destructive %q, consent %q, installs %q, goal mode %q", argv, destructive, consent, installs, goal)
		}

		for _, action := range []string{rules.Commit, rules.Delete} {
			if !slices.Contains(strings.Split(actions, ","), action) {
				t.Errorf("%.60q: no rule is told about %s", argv, action)
			}
		}

		if took > unreadTakes {
			t.Fatalf("%.60q: it was read, for %v", argv, took)
		}
	}

	line = "echo " + strings.Repeat("some words; ls; ", (readUpTo-200)/16)

	for _, argv := range append(everyShell(line), []string{"echo", line}) {
		if destructive, goal, actions, consent, installs := questions(argv); destructive+goal+strings.ReplaceAll(actions, rules.Files, "")+consent+installs != "" {
			t.Errorf("%.60q: %q, %q, %q, %q, %q", argv, destructive, goal, actions, consent, installs)
		}
	}
}

/*
 * Up to that length no kind of line the reviews of 2.0.3 found (passes 3 to 6)
 * takes long, in any question. On the computer this was written on the slowest
 * takes under two seconds; the test allows for a slower one.
 */
func TestNoLineThatIsReadTakesLong(t *testing.T) {
	if raceOn {
		t.Skip("the race detector makes everything some ten times slower")
	}

	lines := linesThatGrow()

	for _, one := range []string{
		// And what takes words apart once more (2.0.4, after review pass 9).
		`find "/goal" -exec sh -c "rm {}" \; `, `find /goal/a -exec ls {} \; -exec `, `find "/goal/a" `, `echo "/goal/a" | xargs rm; `, `echo 'a "b' | xargs -I{} sh -c "ls {}"; `, `xargs -I a `, `env -iS "a `, `env -S 'a" `,
		`del "/goal/a",x;y=z & `, `del"`, `"del a,`, `parallel a ::: b `, `iex "`, `'del x' | iex; `, `-exec `,
		`a"<"a b<c `, `a \\"<"a b"`, `'x'\" `, `"x"\' `, `\" 'a b' `, `>x `, `<<- `, "<<E\n", `{a}>b `, `>"a b" `, `$(`, `echo "$(`, "`", `${`, `A="$(x) `, `A="$( ( `,
		`A="b c"; $A; `, `A="b c" sh -c "$A"; `, `A="b c"; eval "$A"; `, `A="x$A$A"; `, `bash -c `, `bash -c "`, `sh -c "a 'b c'; `, `cmd /c "`, `env -S "`, `script -c '`, `eval `,
		`nice `, `then `, `xargs `, `sort | xargs rm; ls | `, `cd a; rm x; `, `(cd a; `, `rm {a,b}{c,d}{e,f}; `, `rm {a,`, `"a b" `, `"" `, `(`, `;`, `x `, `rm a/../b `, `git -C "my dir" status; `,
		`a <x y >z; `, `A="''#<<`, "<<<\nE\n", `cmd /c {a,b}`, `$'\` + "\n", `<p class="a b">c & d</p> `, `if (a > 'b c') { d("e f") } `,
		// And what 2.0.4 reads more of.
		`echo 'rm x' | bash; `, `echo "echo '`, `echo x | bash | `, `bash <<< '`, `bash <<< x; `, `f() { f; }; `, `f() { cd a; rm x; }; f; `, `f() { `, `function f { f; `, `f() { cd /goal/a; }; cd b; f; A=$A.; `, `trap 'rm x' EXIT; cd a; `, `trap 'cd a' EXIT; `, `trap 'rm x' EXIT;`, `trap '`,
		`if exist x `, `if exist x cd a & del y & `, `start "a b" `, `cmd /c "git -C ""a b"" status" & `, `cat my\ dir; `, `rm "/goal/a b"; `, `rm /goal/a\ b; `, `"/goal/a b`, `bash -c "echo \"a b\""; `, `eval "a b" `, `{ `, `{ x; } | `,
	} {
		lines[one] = strings.Repeat(one, readUpTo/len(one))
	}

	// Quotes with no space between them, behind a word (2.0.4: 64 KB of the first
	// took seven seconds in goal mode while it was being written).
	for _, one := range []string{`'`, `"/goal/a'b"`, `/goal/a\'b`, `=/a\'`, `''A=`, `\'`} {
		lines["ls and "+one] = "ls " + strings.Repeat(one, readUpTo/len(one))
	}

	slowest, which := time.Duration(0), ""

	for name, line := range lines {
		line = line[:min(len(line), readUpTo-100)]

		argv := []string{"bash", "-c", line}
		raw := mustJSON(commandArgs{Argv: argv, Dir: "/goal"})

		spaced := strings.ReplaceAll(line, "/goal", "/goal dir")
		spaced = spaced[:min(len(spaced), readUpTo-100)]

		for question, ask := range map[string]func(){
			"consent": func() { ConsentFor(RunCommand{}, raw) }, "goal mode": func() { goalAsks(argv...) }, "actions": func() { ActionsOf(RunCommand{}, raw) },
			"other programs": func() { AlsoRunsOf(t.Context(), RunCommand{}, raw) }, "confinement": func() { Unconfinable(RunCommand{}, raw) },
			// A folder with a space in its name is judged with more care, and by cmd's rules a line is read twice.
			"goal mode in a folder with a space": func() { asksIn("/goal dir", "bash", "-c", spaced) }, "goal mode in cmd": func() { asksIn("/goal dir", "cmd", "/c", spaced) },
			"consent in PowerShell": func() {
				ConsentFor(RunCommand{}, mustJSON(commandArgs{Argv: []string{"powershell", "-Command", line}, Dir: "/goal"}))
			},
		} {
			best := time.Hour

			for try := 1; try <= 3 && best > 5*time.Second; try++ {
				began := time.Now()
				ask()
				best = min(best, time.Since(began))
			}

			if best > slowest {
				slowest, which = best, question+", "+name
			}

			if best > 5*time.Second {
				t.Errorf("%s, %q: %d KB take %v", question, name, len(line)>>10, best)
			}
		}
	}

	t.Logf("%d kinds, the slowest: %s, %v", len(lines), which, slowest)
}

/*
 * The reading writes some signs as letters of nobody's language (asLetters)
 * and gives them back before a path is judged. In a command that brings such
 * letters itself, a path outside the goal was judged as one inside (review of
 * 2.0.3, pass 7, L1). It is asked about like one that is too long.
 */
func TestACommandWithTheLettersWeBorrowIsAskedAbout(t *testing.T) {
	dot, space := string(firstLetter+'.'), string(firstLetter+' ')

	for _, line := range []string{
		"rm '/oth/" + dot + dot + "/goal/x'", `rm "/oth/` + dot + dot + `/goal/x"`, "rm /oth/" + dot + dot + "/goal/x", "env -C '/oth/" + dot + dot + "/goal' rm x",
		"rm '/goal" + space + "dir/x'", "echo " + space, "echo " + string(firstLetter), "echo " + string(lastLetter), "ls 'a b" + string(lastLetter) + "'",
	} {
		for _, argv := range append(everyShell(line), strings.Fields(line)) {
			destructive, goal, actions, consent, installs := questions(argv)

			if destructive != Unread || consent != Unread || installs != Unread || goal != AskDeleting {
				t.Errorf("%q: destructive %q, consent %q, installs %q, goal mode %q", argv, destructive, consent, installs, goal)
			}

			for _, action := range []string{rules.Commit, rules.Delete} {
				if !slices.Contains(strings.Split(actions, ","), action) {
					t.Errorf("%q: no rule is told about %s", argv, action)
				}
			}
		}
	}

	// The letters asked about are the letters used, all of them.
	for letter := rune(firstLetter); letter <= lastLetter; letter++ {
		if Destructive([]string{"echo", string(letter)}) != Unread {
			t.Errorf("%U is read", letter)
		}
	}

	for _, sign := range signsInQuotes {
		for _, letter := range asLetters("a" + string(sign) + "b") {
			if letter > 0x7f && Destructive([]string{"echo", string(letter)}) != Unread {
				t.Errorf("%q is written as %U, which is read in a command", sign, letter)
			}
		}
	}

	// Everybody's letters are read, those beside ours too.
	for _, name := range []string{
		"папка/файл.txt", "Моите документи/снимка 1.png", "ελληνικά", "日本語/文書", "العربية", "עברית", "हिन्दी", "한국어", "naïve café", "🎮🎉", "👩‍👩‍👧/🇧🇬", "\ue000", "\uf8ff", "\U000f0001",
		string(rune(firstLetter - 3)), string(rune(lastLetter + 1)), "\U0010fffd",
	} {
		for _, line := range []string{`rm -rf "%s"`, `rm '/goal/%s'`, `cd "%s" && rm x`, `git -C "%s" clean -fdx`, `env -C "%s" rm x`, `echo "%s"; rm x`} {
			line = strings.ReplaceAll(line, "%s", name)

			for _, argv := range [][]string{{"bash", "-c", line}, {"env", "A=1", "sh", "-c", line}} {
				if why := goalAsks(argv...); why != "" {
					t.Errorf("%q: asked about: %q", argv, why)
				}
			}
		}

		if why := Destructive([]string{"bash", "-c", `echo "` + name + ` b"`}); why != "" {
			t.Errorf("%q: asked about: %q", name, why)
		}
	}
}
