package tools

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"strconv"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/exe"
)

/*
 * Using the computer.
 *
 * Reading the screen was already possible and acting on it was not, which is a
 * strange place to stop: the brain could describe the button and not press it.
 *
 * Everything that changes what is on screen waits for its owner — a click can
 * send a message, empty a folder or confirm a purchase, and none of that is
 * distinguishable from any other click by the thing making it. What each of
 * these shows before it runs is therefore the whole of what it will do, in the
 * terms a person can check: which window, which point, which words.
 */

// display makes an X11 tool work when the brain was started without one, which
// is what happens when it is launched from the applications menu.
func display(cmd *exec.Cmd) *exec.Cmd {
	if os.Getenv("DISPLAY") == "" {
		cmd.Env = append(os.Environ(), "DISPLAY=:0")
	}

	return cmd
}

// pointer runs one xdotool command.
func pointer(ctx context.Context, args ...string) (string, error) {
	tool, found := exe.Look("xdotool")
	if !found {
		return "", fmt.Errorf(
			"this needs xdotool, which is not installed. It is one button in " +
				"System, 'Using the computer', or: sudo apt install xdotool")
	}

	out, err := display(exec.CommandContext(ctx, tool, args...)).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}

	return strings.TrimSpace(string(out)), nil
}

/* ---------- looking ---------- */

// ListWindows reports what is open.
type ListWindows struct{}

func (ListWindows) Name() string { return "list_windows" }

func (ListWindows) Description() string {
	return "List the windows that are open, with their titles and which is in " +
		"front. Use before clicking or typing, to know what is actually on " +
		"screen rather than guessing."
}

func (ListWindows) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
}

func (ListWindows) Risk() Risk { return Safe }

func (x ListWindows) Summarize(args json.RawMessage) string { return x.SummarizeIn(args, "en") }

func (ListWindows) SummarizeIn(_ json.RawMessage, lang string) string {
	return Say(lang, "List the open windows", "Списък на отворените прозорци")
}

func (ListWindows) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	ids, err := pointer(ctx, "search", "--onlyvisible", "--name", ".")
	if err != nil {
		return "", err
	}

	active, _ := pointer(ctx, "getactivewindow")

	var b strings.Builder

	seen := 0

	for _, id := range strings.Fields(ids) {
		name, err := pointer(ctx, "getwindowname", id)
		if err != nil || strings.TrimSpace(name) == "" {
			continue
		}

		mark := " "
		if id == active {
			mark = "*"
		}

		geometry, _ := pointer(ctx, "getwindowgeometry", "--shell", id)

		fmt.Fprintf(&b, "%s %s: %s\n", mark, name, oneLine(geometry))

		seen++

		if seen >= 25 {
			break
		}
	}

	if seen == 0 {
		return "No windows are open.", nil
	}

	return "* is the window in front.\n" + strings.TrimRight(b.String(), "\n"), nil
}

// oneLine turns xdotool's shell output into something readable.
func oneLine(shell string) string {
	var parts []string

	for _, line := range strings.Split(shell, "\n") {
		name, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if !found {
			continue
		}

		switch name {
		case "WIDTH", "HEIGHT", "X", "Y":
			parts = append(parts, strings.ToLower(name)+" "+value)
		}
	}

	return strings.Join(parts, ", ")
}

/* ---------- opening ---------- */

// OpenApp starts an application.
type OpenApp struct{}

func (OpenApp) Name() string { return "open_app" }

func (OpenApp) Description() string {
	return "Open an application by name, as if it had been chosen from the " +
		"applications menu. Use the name a person would use: firefox, files, " +
		"terminal, calculator."
}

func (OpenApp) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"name": {"type": "string", "description": "The application to open"}
		},
		"required": ["name"]
	}`)
}

// Mutating: starting a program is a change to what the machine is doing, and
// which program it turns out to be is not always what was meant.
func (OpenApp) Risk() Risk { return Mutating }

func (x OpenApp) Summarize(raw json.RawMessage) string { return x.SummarizeIn(raw, "en") }

func (OpenApp) SummarizeIn(raw json.RawMessage, lang string) string {
	var a struct {
		Name string `json:"name"`
	}

	_ = json.Unmarshal(raw, &a)

	return Say(lang, "Open ", "Отваряне на ") + a.Name
}

func (OpenApp) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct {
		Name string `json:"name"`
	}

	if err := argsOf(raw, &a); err != nil {
		return "", err
	}

	name := strings.TrimSpace(a.Name)
	if name == "" {
		return "", fmt.Errorf("say which application")
	}

	// A place is a file, not an application's name: ProgramUse says it is
	// elsewhere, and a file is run as a command, where it is ruled on as one.
	if givenByPlace(name) {
		return "", fmt.Errorf("%q is a file, not the name of an application; to run a file, use run_command", name)
	}

	/*
	 * By desktop entry first, then as a command.
	 *
	 * gtk-launch starts it the way the menu does, which gets the right
	 * environment and the right icon. A bare command works for the things that
	 * have no entry, and is tried second because "files" is a menu entry and
	 * not a program.
	 *
	 * A name that found a menu entry is that entry and nothing else: it is
	 * what ProgramUse said and what the person's choices were weighed on.
	 * When gtk-launch is not there or fails, the first word is not run as a
	 * command instead ("text editor" is not a program called "text").
	 */
	if entry, ok := findDesktopEntry(name); ok {
		tool, found := lookProgram("gtk-launch")
		if !found {
			return "", fmt.Errorf("%s is a menu entry (%s), and gtk-launch, which starts menu entries, is not installed", name, entry)
		}

		// After "--": an entry is never read as one of gtk-launch's options.
		if err := startApp(tool, "--", entry); err != nil {
			return "", fmt.Errorf("could not open %s: %w", name, err)
		}

		return "Opened " + name, nil
	}

	program, found := lookProgram(strings.Fields(strings.ToLower(name))[0])
	if !found {
		return "", fmt.Errorf("there is no application called %q on this machine", name)
	}

	if err := startApp(program); err != nil {
		return "", fmt.Errorf("could not open %s: %w", name, err)
	}

	return "Opened " + name, nil
}

// startApp starts a program in the background with the display set and
// does not wait for it; tests replace it.
var startApp = func(path string, args ...string) error {
	cmd := display(exec.Command(path, args...))

	if err := cmd.Start(); err != nil {
		return err
	}

	go cmd.Wait()

	return nil
}

// givenByPlace is whether a name's first word is a place (a slash or a
// backslash in it) rather than a name.
func givenByPlace(name string) bool {
	f := strings.Fields(name)

	return len(f) > 0 && strings.ContainsAny(f[0], `/\`)
}

// desktopEntryFor finds an application's menu entry by rough name: by the
// file's name first ("files", "demo notes" for demo-notes.desktop), then by
// the name the menu shows ("Demo Notes").
func desktopEntryFor(name string) (string, bool) {
	home, err := account.Home()
	if err != nil {
		return "", false
	}

	wanted := strings.ToLower(strings.TrimSpace(name))
	if wanted == "" {
		return "", false
	}

	hyphened := strings.Join(strings.Fields(wanted), "-")

	dirs := []string{
		home + "/.local/share/applications",
		"/usr/share/applications",
		"/var/lib/snapd/desktop/applications",
	}

	var all []string

	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}

		for _, e := range entries {
			file := e.Name()

			if !strings.HasSuffix(file, ".desktop") {
				continue
			}

			stem := strings.ToLower(strings.TrimSuffix(file, ".desktop"))

			if stem == wanted || strings.Contains(stem, wanted) || strings.Contains(stem, hyphened) {
				return file, true
			}

			all = append(all, dir+"/"+file)
		}
	}

	for _, path := range all {
		if strings.EqualFold(menuName(path), wanted) {
			return filepath.Base(path), true
		}
	}

	return "", false
}

// menuName is a menu entry's untranslated Name, or empty.
func menuName(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}

	defer f.Close()

	in := bufio.NewScanner(io.LimitReader(f, 64<<10))
	group := ""

	for in.Scan() {
		line := strings.TrimSpace(in.Text())

		if strings.HasPrefix(line, "[") {
			group = line
			continue
		}

		if group == "[Desktop Entry]" {
			if v, ok := strings.CutPrefix(line, "Name="); ok {
				return strings.TrimSpace(v)
			}
		}
	}

	return ""
}

/* ---------- acting ---------- */

// Click presses the mouse somewhere.
type Click struct{}

func (Click) Name() string { return "click" }

func (Click) Description() string {
	return "Move the mouse to a point on screen and click. Look at the screen " +
		"first to find where the thing is."
}

func (Click) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"x": {"type": "integer", "description": "Across, in pixels from the left"},
			"y": {"type": "integer", "description": "Down, in pixels from the top"},
			"button": {"type": "string", "enum": ["left", "right", "middle"], "description": "Which button, default left"},
			"double": {"type": "boolean", "description": "Click twice"},
			"what": {"type": "string", "description": "What is being clicked, in words, so the owner can check"}
		},
		"required": ["x", "y", "what"]
	}`)
}

// Mutating, and the clearest case for it: a click can send a message, empty a
// folder or confirm a purchase, and nothing about the click itself says which.
func (Click) Risk() Risk { return Mutating }

func (x Click) Summarize(raw json.RawMessage) string { return x.SummarizeIn(raw, "en") }

func (Click) SummarizeIn(raw json.RawMessage, lang string) string {
	var a clickArgs

	_ = json.Unmarshal(raw, &a)

	kind := Say(lang, "Click", "Щракване")
	if a.Double {
		kind = Say(lang, "Double-click", "Двойно щракване")
	}

	if a.Button != "" && a.Button != "left" {
		switch {
		case lang == "bg" && a.Button == "right":
			kind = "Щракване с десния бутон"
		case lang == "bg" && a.Button == "middle":
			kind = "Щракване със средния бутон"
		case lang == "bg":
			kind = "Щракване с бутон " + a.Button
		default:
			kind = strings.Title(a.Button) + Say(lang, "-click", "") //nolint:staticcheck
		}
	}

	return fmt.Sprintf(Say(lang, "%s %s, at %d across and %d down", "%s върху %s, на %d по хоризонтала и %d по вертикала"),
		kind, a.What, a.X, a.Y)
}

type clickArgs struct {
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Button string `json:"button"`
	Double bool   `json:"double"`
	What   string `json:"what"`
}

func (Click) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a clickArgs

	if err := argsOf(raw, &a); err != nil {
		return "", err
	}

	button := "1"

	switch a.Button {
	case "right":
		button = "3"
	case "middle":
		button = "2"
	}

	// A point left of or above the screen is not a place on it, and the
	// pointer program read "-5" as an option of its own (1.5.0).
	if a.X < 0 || a.Y < 0 {
		return "", fmt.Errorf("%d, %d is not a point on the screen: both numbers count from the top left corner and are never below zero", a.X, a.Y)
	}

	if _, err := pointer(ctx, "mousemove", "--", strconv.Itoa(a.X), strconv.Itoa(a.Y)); err != nil {
		return "", err
	}

	args := []string{"click", button}
	if a.Double {
		args = []string{"click", "--repeat", "2", "--delay", "80", button}
	}

	if _, err := pointer(ctx, args...); err != nil {
		return "", err
	}

	return fmt.Sprintf("Clicked %s at %d, %d", a.What, a.X, a.Y), nil
}

// TypeText types into whatever has the keyboard.
type TypeText struct{}

func (TypeText) Name() string { return "type_text" }

func (TypeText) Description() string {
	return "Type text into whatever window is in front. Click where it should " +
		"go first. Use the key field for Return, Tab, Escape and the like."
}

func (TypeText) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"text": {"type": "string", "description": "The words to type"},
			"key": {"type": "string", "description": "A single key instead: Return, Tab, Escape, ctrl+s"}
		}
	}`)
}

// Mutating: typing into an unknown window is how a sentence becomes a sent
// message, and Return is the difference between a draft and a decision.
func (TypeText) Risk() Risk { return Mutating }

func (x TypeText) Summarize(raw json.RawMessage) string { return x.SummarizeIn(raw, "en") }

func (TypeText) SummarizeIn(raw json.RawMessage, lang string) string {
	var a typeArgs

	_ = json.Unmarshal(raw, &a)

	if a.Key != "" {
		return Say(lang, "Press ", "Натискане на ") + a.Key
	}

	// The whole text, because that is what is being agreed to.
	return Say(lang, "Type into the window in front:\n\n", "Въвеждане в прозореца отпред:\n\n") + a.Text
}

type typeArgs struct {
	Text string `json:"text"`
	Key  string `json:"key"`
}

func (TypeText) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a typeArgs

	if err := argsOf(raw, &a); err != nil {
		return "", err
	}

	if a.Key != "" {
		// Everything after "--" is the key: one that begins with a dash
		// is not an option of the pointer program's.
		if _, err := pointer(ctx, "key", "--clearmodifiers", "--", a.Key); err != nil {
			return "", err
		}

		return "Pressed " + a.Key, nil
	}

	if a.Text == "" {
		return "", fmt.Errorf("give something to type, or a key to press")
	}

	// A small delay per character, because applications drop keystrokes sent
	// faster than a person could produce them.
	/*
	 * Everything after "--" is text. Without it a text that began with a
	 * dash was read as the pointer program's own option: "-hello" failed
	 * with a usage message, and what was typed could differ from what the
	 * card showed (found by the first tests of this file, 1.5.0).
	 */
	if _, err := pointer(ctx, "type", "--clearmodifiers", "--delay", "12", "--", a.Text); err != nil {
		return "", err
	}

	return fmt.Sprintf("Typed %d characters", len(a.Text)), nil
}

// Scroll moves a view without changing anything in it.
type Scroll struct{}

func (Scroll) Name() string { return "scroll" }

func (Scroll) Description() string {
	return "Scroll the window under the mouse up or down, to see more of it."
}

func (Scroll) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"direction": {"type": "string", "enum": ["up", "down", "left", "right"]},
			"amount": {"type": "integer", "description": "How many notches, default 3"}
		},
		"required": ["direction"]
	}`)
}

/*
 * Safe, unlike clicking.
 *
 * Scrolling shows more of something and changes nothing in it. Requiring
 * approval for it would mean asking permission to look further down a page,
 * which teaches its owner to approve without reading — and that habit is what
 * makes the approvals that matter worthless.
 */
func (Scroll) Risk() Risk { return Safe }

func (x Scroll) Summarize(raw json.RawMessage) string { return x.SummarizeIn(raw, "en") }

func (Scroll) SummarizeIn(raw json.RawMessage, lang string) string {
	var a struct {
		Direction string `json:"direction"`
	}

	_ = json.Unmarshal(raw, &a)

	return Say(lang, "Scroll ", "Превъртане ") + scrollDirectionIn(a.Direction, lang)
}

// scrollDirectionIn is a scroll direction as a card says it.
func scrollDirectionIn(direction, lang string) string {
	switch direction {
	case "up":
		return Say(lang, "up", "нагоре")
	case "down":
		return Say(lang, "down", "надолу")
	case "left":
		return Say(lang, "left", "наляво")
	case "right":
		return Say(lang, "right", "надясно")
	}

	return direction
}

func (Scroll) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct {
		Direction string `json:"direction"`
		Amount    int    `json:"amount"`
	}

	if err := argsOf(raw, &a); err != nil {
		return "", err
	}

	/*
	 * The way the card said, or not at all. Anything that was not "up"
	 * used to go down: a card reading "Scroll left" turned the wheel down
	 * (found by the first tests of this file, 1.5.0).
	 */
	button := ""

	switch strings.ToLower(strings.TrimSpace(a.Direction)) {
	case "up":
		button = "4"
	case "down":
		button = "5"
	case "left":
		button = "6"
	case "right":
		button = "7"
	default:
		return "", fmt.Errorf("say which way to scroll: up, down, left or right")
	}

	amount := a.Amount
	if amount <= 0 || amount > 30 {
		amount = 3
	}

	for i := 0; i < amount; i++ {
		if _, err := pointer(ctx, "click", button); err != nil {
			return "", err
		}

		time.Sleep(40 * time.Millisecond)
	}

	return fmt.Sprintf("Scrolled %s", a.Direction), nil
}
