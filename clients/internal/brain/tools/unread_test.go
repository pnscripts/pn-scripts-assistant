package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/rules"
)

// questions asks all five recognisers about a command.
func questions(argv []string) (destructive, goal, actions, consent, installs string) {
	raw, _ := json.Marshal(commandArgs{Argv: argv, Dir: "/goal"})

	return Destructive(argv), goalAsks(argv...), strings.Join(ActionsOf(RunCommand{}, raw), ","), ConsentFor(RunCommand{}, raw), Installs(argv)
}

/*
 * Empty quotes before a bracket ended the program in goal mode (review of
 * 2.0.3, pass 4, P1): the last sign of an empty word was looked at. The
 * recognisers are called here with nothing under them that would catch it.
 */
func TestEmptyQuotesBeforeABracketAreRead(t *testing.T) {
	for _, line := range []string{
		`[[ $x =~ ""(foo|bar) ]] && echo yes`, `echo ""(`, `rm x; echo ''(a)`, `python3 -c print(""())`, `grep -E ""(a|b) f`, `""(`, `''(`, `$A""(`, `echo "$("")"(`,
	} {
		for _, sh := range [][]string{{"bash", "-c"}, {"cmd", "/c"}, {"powershell", "-Command"}} {
			for _, kind := range []byte{posixLine, batchLine, pwshLine} {
				lineWords(line, kind)
			}

			questions(append(sh[:2:2], line))
		}
	}

	if why := goalAsks("bash", "-c", `rm x; echo ""(a)`); why != "" {
		t.Errorf("a deletion in the goal's folder is asked about: %q", why)
	}

	if why := goalAsks("bash", "-c", `echo ""(a); rm /other/x`); why != AskDeleting {
		t.Errorf("a deletion outside the goal's folder: %q", why)
	}
}

// Whatever is in a line, reading it ends in an answer. The lines are the same
// every time, and so is their number.
func TestNoLineBreaksTheRecognisers(t *testing.T) {
	random := rand.New(rand.NewSource(41))

	pieces := strings.Split("\"|'|\"\"|''|(|)|((|{|}|{a,b}|{a,|,|$|$(|${|${A|$A|$'|`|\\|\\\n|\n|;|&|&&|&>|||>|>>|>&|2>|<|<<|<<<|<<E|<<-'E'|\nE\n|<(|>(|#|!|@|*|?|[|]|[!|..|.*|~|/|-|--|=|A=|A=\"|A+=|%|^|:| |  |\t|\r|"+
		"\x00|\x01|\x02|\x03|\x04|\x05|\x06|\xff|\xc3|ш|a|1|x y|rm|rm -rf|/other/x|cd|cd ..|cd -|pushd|popd|eval|bash -c|sh -c '|bash <<E|cmd /c|powershell -c|xargs|xargs -a|xargs rm|find . -exec|-exec|{} ;|env|env -C|env -S|"+
		"nice|timeout 5|flock l -c|script -c|busybox|sudo|git|git push|git -C|case x in|esac|if|then|do|done|export|export A=|command|command -v|exec|start|start-process|-verb runas|pip install|python3 -m|curl u|source .venv/bin/activate|Remove-Item|Get-ChildItem", "|")
	pieces = append(pieces, "|", "||", "|&")

	shells := [][]string{{"bash", "-c"}, {"sh", "-lc"}, {"cmd", "/c"}, {"powershell", "-Command"}, {"env", "bash", "-c"}, {"timeout", "5", "sh", "-c"}, {"busybox", "sh", "-c"}, {"flock", "l", "-c"}}

	for n := range 5000 {
		var line strings.Builder

		for range 1 + random.Intn(14) {
			line.WriteString(pieces[random.Intn(len(pieces))])

			if random.Intn(3) == 0 {
				line.WriteByte(' ')
			}
		}

		argv := append(append([]string{}, shells[n%len(shells)]...), line.String())
		if n%5 == 0 {
			argv = strings.Split(line.String(), " ")
		}

		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("%q: %v", argv, r)
				}
			}()

			// Past the doors, which would answer for a panic.
			whole := newBudget()
			commandAsks(commandArgs{Argv: argv, Dir: "/goal"}, false, 0, func(p string) bool { return strings.HasPrefix(p, "/goal") }, whole)
			destructive(argv, false, 0, newBudget())
			installs(argv, false, false, 0, newBudget())
			commandActions(mustJSON(commandArgs{Argv: argv}))
			questions(argv)

			// And what else reads a command before it is run.
			AlsoRunsOf(t.Context(), RunCommand{}, mustJSON(commandArgs{Argv: argv, Dir: "/goal"}))
			Unconfinable(RunCommand{}, mustJSON(commandArgs{Argv: argv, Dir: "/goal"}))
		}()
	}
}

func mustJSON(v any) json.RawMessage {
	raw, _ := json.Marshal(v)

	return raw
}

// recordedWarnings is what the program's record holds from here on.
func recordedWarnings(t *testing.T) func() string {
	t.Helper()

	var out bytes.Buffer

	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	return out.String
}

// breaking is a tool whose own answer breaks.
type breaking struct{ RunCommand }

func (breaking) Consent(json.RawMessage) string   { panic("secret words of the command") }
func (breaking) Spends(json.RawMessage) string    { panic("secret words of the command") }
func (breaking) Outward(json.RawMessage) []string { panic("secret words of the command") }

/*
 * A recogniser that breaks lets nothing through and ends nothing: the call is
 * asked about, and held under every rule its user has. The record says where
 * it broke, and nothing of the command.
 */
func TestARecogniserThatBreaksIsAQuestion(t *testing.T) {
	said := recordedWarnings(t)

	if why := ConsentFor(breaking{}, nil); why != Unread {
		t.Errorf("consent: %q, want %q", why, Unread)
	}

	if why := GoalModeAsks(breaking{}, nil, nil); why != AskDeleting {
		t.Errorf("goal mode: %q, want %q", why, AskDeleting)
	}

	// The command itself, in the middle of being judged.
	raw := mustJSON(commandArgs{Argv: []string{"rm", "secret"}, Dir: "/goal"})
	if why := GoalModeAsks(RunCommand{}, raw, func(string) bool { panic("secret") }); why != AskDeleting {
		t.Errorf("goal mode, a command: %q, want %q", why, AskDeleting)
	}

	if got := ActionsOf(breaking{}, nil); len(got) != len(rules.Actions()) {
		t.Errorf("actions: %q, want all of them", got)
	}

	if out := said(); strings.Count(out, "could not be judged") != 4 || strings.Contains(out, "secret") {
		t.Errorf("the record: %s", out)
	}
}

// severalValues is the reviewer's line: a command read once for every value
// of its settings, with the same line in it again, levels deep.
func severalValues(with string, levels int) string {
	line := "echo x"

	for range levels {
		line = "a=0;a=1;a=2;a=3;b=0;b=1;b=2;b=3;c=0;c=1;c=2;c=3;" + with + ` "echo $a$b$c;` +
			strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`").Replace(line) + `"`
	}

	return line
}

/*
 * One count holds for everything a call is read through for, however deep it
 * goes (review of 2.0.3, pass 4, P2: 280 bytes held goal mode for 20 seconds,
 * 373 for more than a minute). What is not read to the end is asked about.
 */
func TestALineThatMultipliesIsAskedAboutAndNotReadForEver(t *testing.T) {
	for _, with := range []string{"eval", "bash -c"} {
		// The reviewer's lines have 3 and 4 levels; 6 is ten times as long.
		for _, levels := range []int{3, 4, 6, 8} {
			line := severalValues(with, levels)

			if why := goalAsks("bash", "-c", line); why != AskDeleting {
				t.Fatalf("%s, %d levels, %d bytes: %q, want %q", with, levels, len(line), why, AskDeleting)
			}

			t.Logf("%s, %d levels: %d bytes", with, levels, len(line))
		}

		// The other questions about it end as well.
		questions([]string{"bash", "-c", severalValues(with, 4)})
	}

	// And what is used up at the very last command is no answer.
	left := &budget{left: 2}
	if why := destructive([]string{"bash", "-c", "ls; ls; ls; ls"}, false, 0, left); why != Unread || !left.spent() {
		t.Errorf("a count used up: %q", why)
	}
}

// And nobody's ordinary script comes near that count.
func TestAnOrdinaryLongScriptIsReadToTheEnd(t *testing.T) {
	var script strings.Builder

	script.WriteString("#!/bin/bash\nset -euo pipefail\nROOT=\"$(pwd)\"\nOUT=\"build out\"\n")

	for i := range 100 {
		fmt.Fprintf(&script, `
# step %[1]d
NAME="part %[1]d"; FLAGS="-O2 -g"
if [ -d "src/%[1]d" ] && ! [ -f "$OUT/%[1]d.o" ]; then
  mkdir -p "$OUT" 2>/dev/null
  for f in src/%[1]d/*.c; do gcc $FLAGS -c "$f" -o "$OUT/$(basename "$f" .c).o" >>build.log 2>&1 || exit 1; done
  (cd src/%[1]d && make -j"$(nproc)" | tee -a ../log)
  rm -f tmp%[1]d.{o,a} *.bak
fi
cat <<EOF >notes%[1]d.txt
$NAME is done on $(date +%%F)
EOF
bash -c 'echo "step %[1]d" && rm -rf cache'
`, i)
	}

	argv := []string{"bash", "-c", script.String()}

	if why := goalAsks(argv...); why != "" {
		t.Errorf("a script of %d lines is asked about: %q", strings.Count(script.String(), "\n"), why)
	}

	if why := Installs(argv); why != "" {
		t.Errorf("installs: %q", why)
	}

	for name, read := range map[string]func(*budget){
		"goal mode": func(b *budget) {
			commandAsks(commandArgs{Argv: argv, Dir: "/goal"}, false, 0, func(string) bool { return true }, b)
		},
		"installs": func(b *budget) { installs(argv, false, false, 0, b) },
	} {
		b := newBudget()
		read(b)

		used := mostRead - b.left
		t.Logf("%s: %d lines, %d bytes, %d of %d", name, strings.Count(script.String(), "\n"), script.Len(), used, mostRead)

		if used > mostRead/2 {
			t.Errorf("%s: too near the end of the count", name)
		}
	}
}
