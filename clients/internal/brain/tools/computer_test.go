//go:build !windows

package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * Clicking, typing, scrolling, opening and listing windows, which had no
 * test at all until 1.5.0 switched them off by default.
 *
 * None of these touches a screen. A stand-in xdotool is put first on the
 * path: it writes down the arguments it was run with, one run a line, and
 * answers the few questions list_windows asks. What is held here is the
 * thing a person relies on when they press yes on a card: that the pointer
 * program is run with exactly what the card said, and with nothing that it
 * could read as an option of its own.
 */

// standInPointer puts a pretend xdotool on the path and returns the file
// it writes its runs into.
func standInPointer(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	log := filepath.Join(dir, "runs.log")

	script := `#!/bin/sh
line=""
for a in "$@"; do line="$line[$a]"; done
echo "$line" >> "` + log + `"
case "$1" in
  search) echo "11"; echo "22"; echo "33" ;;
  getactivewindow) echo "22" ;;
  getwindowname)
    case "$2" in
      11) echo "Notes" ;;
      22) echo "Letter to the bank" ;;
      33) echo "" ;;
    esac ;;
  getwindowgeometry) echo "WINDOW=$3"; echo "X=10"; echo "Y=20"; echo "WIDTH=800"; echo "HEIGHT=600"; echo "SCREEN=0" ;;
esac
`

	if err := os.WriteFile(filepath.Join(dir, "xdotool"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	t.Setenv("DISPLAY", ":never-a-real-display")

	return log
}

func runsOf(t *testing.T, log string) []string {
	t.Helper()

	raw, err := os.ReadFile(log)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}

		t.Fatal(err)
	}

	return strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
}

func TestAClickRunsThePointerWithWhatTheCardSaid(t *testing.T) {
	cases := []struct {
		name string
		args string
		want []string
		said string
	}{
		{"left", `{"x":120,"y":340,"what":"the Save button"}`,
			[]string{"[mousemove][--][120][340]", "[click][1]"}, "Clicked the Save button at 120, 340"},
		{"right", `{"x":5,"y":6,"button":"right","what":"the file"}`,
			[]string{"[mousemove][--][5][6]", "[click][3]"}, "Clicked the file at 5, 6"},
		{"middle", `{"x":5,"y":6,"button":"middle","what":"the tab"}`,
			[]string{"[mousemove][--][5][6]", "[click][2]"}, "Clicked the tab at 5, 6"},
		{"double", `{"x":1,"y":2,"double":true,"what":"the folder"}`,
			[]string{"[mousemove][--][1][2]", "[click][--repeat][2][--delay][80][1]"}, "Clicked the folder at 1, 2"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			log := standInPointer(t)

			said, err := Click{}.Execute(context.Background(), json.RawMessage(c.args))
			if err != nil {
				t.Fatal(err)
			}

			if said != c.said {
				t.Errorf("said %q, want %q", said, c.said)
			}

			if got := runsOf(t, log); strings.Join(got, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("the pointer was run as\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}

// A point left of or above the screen is not a place on it, and xdotool
// read "-5" as an option of its own and failed with its usage text.
func TestAClickOffTheScreenIsRefusedBeforeThePointerMoves(t *testing.T) {
	for _, args := range []string{
		`{"x":-5,"y":10,"what":"nothing"}`,
		`{"x":10,"y":-1,"what":"nothing"}`,
	} {
		log := standInPointer(t)

		_, err := Click{}.Execute(context.Background(), json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), "on the screen") {
			t.Errorf("%s: got %v, want a refusal that says the point is not on the screen", args, err)
		}

		if got := runsOf(t, log); len(got) != 0 {
			t.Errorf("%s: the pointer was run anyway: %v", args, got)
		}
	}
}

func TestAClickWithNoArgumentsMovesNothing(t *testing.T) {
	log := standInPointer(t)

	if _, err := (Click{}).Execute(context.Background(), nil); err == nil {
		t.Error("a click with no arguments was carried out")
	}

	if got := runsOf(t, log); len(got) != 0 {
		t.Errorf("the pointer was run: %v", got)
	}
}

/*
 * What is typed is what the card showed, whatever it begins with.
 *
 * "-hello", "--file /etc/hostname" and "--window 5" were read by xdotool as
 * its own options: the first two failed with a usage text, and a card that
 * said "Type into the window in front: --delay" was a card for something
 * else. Everything after "--" is text.
 */
func TestTypingHandsTheTextOverAsTextWhateverItBeginsWith(t *testing.T) {
	for _, text := range []string{"Dear Ms Petrova,", "-hello", "--file /etc/hostname", "--window 5", "--", "a\nb"} {
		t.Run(text, func(t *testing.T) {
			log := standInPointer(t)

			args, _ := json.Marshal(map[string]string{"text": text})

			said, err := TypeText{}.Execute(context.Background(), args)
			if err != nil {
				t.Fatal(err)
			}

			if !strings.HasPrefix(said, "Typed ") {
				t.Errorf("said %q", said)
			}

			raw, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}

			want := "[type][--clearmodifiers][--delay][12][--][" + text + "]\n"
			if string(raw) != want {
				t.Errorf("the pointer was run as %q, want %q", raw, want)
			}
		})
	}
}

func TestPressingAKeyHandsItOverAsAKey(t *testing.T) {
	for _, key := range []string{"Return", "ctrl+s", "--delay"} {
		log := standInPointer(t)

		args, _ := json.Marshal(map[string]string{"key": key})

		said, err := TypeText{}.Execute(context.Background(), args)
		if err != nil {
			t.Fatal(err)
		}

		if said != "Pressed "+key {
			t.Errorf("said %q", said)
		}

		want := "[key][--clearmodifiers][--][" + key + "]"
		if got := runsOf(t, log); len(got) != 1 || got[0] != want {
			t.Errorf("the pointer was run as %v, want %s", got, want)
		}
	}
}

func TestTypingNothingIsRefused(t *testing.T) {
	log := standInPointer(t)

	if _, err := (TypeText{}).Execute(context.Background(), json.RawMessage(`{}`)); err == nil {
		t.Error("typing nothing was carried out")
	}

	if got := runsOf(t, log); len(got) != 0 {
		t.Errorf("the pointer was run: %v", got)
	}
}

/*
 * Scrolling goes the way the card said, the number of notches asked.
 *
 * The card could say "Scroll left" and "Scroll sideways" and the wheel went
 * down for both: anything that was not "up" was down.
 */
func TestScrollingGoesTheWayItSaid(t *testing.T) {
	cases := []struct {
		args    string
		button  string
		notches int
	}{
		{`{"direction":"down"}`, "5", 3},
		{`{"direction":"up","amount":2}`, "4", 2},
		{`{"direction":"UP","amount":1}`, "4", 1},
		{`{"direction":"left","amount":1}`, "6", 1},
		{`{"direction":"right","amount":1}`, "7", 1},
		{`{"direction":"down","amount":0}`, "5", 3},
		{`{"direction":"down","amount":31}`, "5", 3},
		{`{"direction":"down","amount":-4}`, "5", 3},
	}

	for _, c := range cases {
		log := standInPointer(t)

		if _, err := (Scroll{}).Execute(context.Background(), json.RawMessage(c.args)); err != nil {
			t.Fatalf("%s: %v", c.args, err)
		}

		got := runsOf(t, log)
		if len(got) != c.notches {
			t.Errorf("%s: %d notches, want %d", c.args, len(got), c.notches)
		}

		for _, run := range got {
			if run != "[click]["+c.button+"]" {
				t.Errorf("%s: the pointer was run as %s, want button %s", c.args, run, c.button)
			}
		}
	}

	for _, args := range []string{`{"direction":"sideways"}`, `{"direction":""}`, `{}`} {
		log := standInPointer(t)

		if _, err := (Scroll{}).Execute(context.Background(), json.RawMessage(args)); err == nil {
			t.Errorf("%s was scrolled somewhere", args)
		}

		if got := runsOf(t, log); len(got) != 0 {
			t.Errorf("%s: the wheel turned anyway: %v", args, got)
		}
	}
}

func TestListingWindowsNamesThemAndMarksTheOneInFront(t *testing.T) {
	standInPointer(t)

	said, err := ListWindows{}.Execute(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}

	want := "* is the window in front.\n" +
		"  Notes: x 10, y 20, width 800, height 600\n" +
		"* Letter to the bank: x 10, y 20, width 800, height 600"
	if said != want {
		t.Errorf("said\n%s\nwant\n%s", said, want)
	}
}

func TestWithoutThePointerProgramEachSaysWhatIsMissing(t *testing.T) {
	// A path with nothing on it, and no other place exe.Look tries.
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	t.Setenv("HOME", empty)

	if _, found := lookProgram("xdotool"); found {
		t.Skip("xdotool is found outside the path on this machine")
	}

	for name, run := range map[string]func() (string, error){
		"click": func() (string, error) {
			return Click{}.Execute(context.Background(), json.RawMessage(`{"x":1,"y":1,"what":"x"}`))
		},
		"type_text": func() (string, error) {
			return TypeText{}.Execute(context.Background(), json.RawMessage(`{"text":"x"}`))
		},
		"scroll": func() (string, error) {
			return Scroll{}.Execute(context.Background(), json.RawMessage(`{"direction":"up"}`))
		},
		"list_windows": func() (string, error) { return ListWindows{}.Execute(context.Background(), nil) },
	} {
		_, err := run()
		if err == nil || !strings.Contains(err.Error(), "xdotool") {
			t.Errorf("%s: got %v, want an error that names xdotool", name, err)
		}
	}
}

func TestOpeningAnApplication(t *testing.T) {
	// Never the real menu, never a real program.
	keptFind, keptLook, keptStart := findDesktopEntry, lookProgram, startApp

	t.Cleanup(func() { findDesktopEntry, lookProgram, startApp = keptFind, keptLook, keptStart })

	var started [][]string

	startApp = func(path string, args ...string) error {
		started = append(started, append([]string{path}, args...))

		return nil
	}

	findDesktopEntry = func(name string) (string, bool) {
		if name == "files" {
			return "org.gnome.Nautilus.desktop", true
		}

		return "", false
	}

	lookProgram = func(names ...string) (string, bool) {
		switch names[0] {
		case "gtk-launch":
			return "/usr/bin/gtk-launch", true
		case "calculator":
			return "/usr/bin/calculator", true
		}

		return "", false
	}

	open := func(name string) (string, error) {
		args, _ := json.Marshal(map[string]string{"name": name})

		return OpenApp{}.Execute(context.Background(), args)
	}

	// A menu entry is started the way the menu starts it, and its name
	// cannot be read as an option.
	if said, err := open("files"); err != nil || said != "Opened files" {
		t.Fatalf("files: %q, %v", said, err)
	}

	// A program on the path, by its first word only: nothing typed after
	// the name is handed to it.
	if said, err := open("Calculator --and --something else"); err != nil || !strings.HasPrefix(said, "Opened ") {
		t.Fatalf("calculator: %q, %v", said, err)
	}

	want := [][]string{
		{"/usr/bin/gtk-launch", "--", "org.gnome.Nautilus.desktop"},
		{"/usr/bin/calculator"},
	}

	if len(started) != len(want) {
		t.Fatalf("started %v, want %v", started, want)
	}

	for i := range want {
		if strings.Join(started[i], " ") != strings.Join(want[i], " ") {
			t.Errorf("started %v, want %v", started[i], want[i])
		}
	}

	started = nil

	// Refused before anything starts: no name, a file, something not here.
	for name, part := range map[string]string{
		"":                    "which application",
		"   ":                 "which application",
		"/tmp/run.sh":         "is a file",
		"./tool --flag":       "is a file",
		`C:\tools\x.exe`:      "is a file",
		"nosuchapplication":   "no application called",
		"nosuchapp with args": "no application called",
	} {
		_, err := open(name)
		if err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("%q: got %v, want an error with %q", name, err, part)
		}
	}

	if len(started) != 0 {
		t.Errorf("something was started for a refused name: %v", started)
	}
}

func TestAMenuEntryIsFoundByFileNameAndByItsNameInTheMenu(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	apps := filepath.Join(home, ".local", "share", "applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}

	write := func(file, body string) {
		t.Helper()

		if err := os.WriteFile(filepath.Join(apps, file), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("zz-pn-test-ledger-tool.desktop", "[Desktop Entry]\nName=Household Ledger Zz\nExec=ledger\n")
	write("zz-pn-test-other.desktop", "[Desktop Action New]\nName=Not This One Zz\n[Desktop Entry]\nName=Paint Box Zz\n")
	write("zz-pn-test-notes.txt", "Name=Household Ledger Zz\n")

	for asked, want := range map[string]string{
		"zz-pn-test-ledger-tool": "zz-pn-test-ledger-tool.desktop",
		"zz pn test ledger":      "zz-pn-test-ledger-tool.desktop",
		"Household Ledger Zz":    "zz-pn-test-ledger-tool.desktop",
		"paint box zz":           "zz-pn-test-other.desktop",
	} {
		got, ok := desktopEntryFor(asked)
		if !ok || got != want {
			t.Errorf("%q: got %q (%v), want %q", asked, got, ok, want)
		}
	}

	for _, asked := range []string{"", "   ", "Not This One Zz", "zz-pn-test-notes"} {
		if got, ok := desktopEntryFor(asked); ok {
			t.Errorf("%q found %q, which is not an application", asked, got)
		}
	}
}

func TestTheComputerCardsSayWhatWillHappen(t *testing.T) {
	cases := []struct {
		tool   CardSaying
		args   string
		en, bg string
	}{
		{Click{}, `{"x":120,"y":340,"what":"Save"}`,
			"Click Save, at 120 across and 340 down", "Щракване върху Save, на 120 по хоризонтала и 340 по вертикала"},
		{Click{}, `{"x":1,"y":2,"double":true,"what":"Save"}`,
			"Double-click Save, at 1 across and 2 down", "Двойно щракване върху Save, на 1 по хоризонтала и 2 по вертикала"},
		{Click{}, `{"x":1,"y":2,"button":"right","what":"Save"}`,
			"Right-click Save, at 1 across and 2 down", "Щракване с десния бутон върху Save, на 1 по хоризонтала и 2 по вертикала"},
		{TypeText{}, `{"text":"--delay 5"}`,
			"Type into the window in front:\n\n--delay 5", "Въвеждане в прозореца отпред:\n\n--delay 5"},
		{TypeText{}, `{"key":"ctrl+s"}`, "Press ctrl+s", "Натискане на ctrl+s"},
		{Scroll{}, `{"direction":"left"}`, "Scroll left", "Превъртане наляво"},
		{OpenApp{}, `{"name":"files"}`, "Open files", "Отваряне на files"},
		{ListWindows{}, `{}`, "List the open windows", "Списък на отворените прозорци"},
	}

	for _, c := range cases {
		if got := c.tool.SummarizeIn(json.RawMessage(c.args), "en"); got != c.en {
			t.Errorf("%s: %q, want %q", c.args, got, c.en)
		}

		if got := c.tool.SummarizeIn(json.RawMessage(c.args), "bg"); got != c.bg {
			t.Errorf("%s: %q, want %q", c.args, got, c.bg)
		}
	}
}

// What changes something on the screen asks first; looking does not.
func TestWhatActsOnTheScreenAsksFirst(t *testing.T) {
	for _, tool := range []Tool{Click{}, TypeText{}, OpenApp{}} {
		if tool.Risk() != Mutating {
			t.Errorf("%s runs without asking", tool.Name())
		}
	}

	for _, tool := range []Tool{ListWindows{}, Scroll{}} {
		if tool.Risk() != Safe {
			t.Errorf("%s asks, and it only looks", tool.Name())
		}
	}

	// And every one of them is in the group that is off until switched on.
	for _, tool := range []Tool{Click{}, TypeText{}, OpenApp{}, ListWindows{}, Scroll{}, LookAtScreen{}} {
		if ExtraOf(tool.Name()) != "computer" {
			t.Errorf("%s is not in the computer group", tool.Name())
		}
	}
}
