//go:build windows

package sandbox

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

/*
 * The batch rule on a real Windows, with a real batch file and cmd.exe
 * (CI job "The Windows window opens"). The rule itself is tried as a
 * function on every system (batch_test.go); this is the proof that the
 * program started here is the one cmd.exe runs, that ordinary words reach
 * it as written, and that a word cmd.exe would act on starts nothing.
 */
func TestARealBatchFileOnWindowsGetsOnlyWordsCmdReadsAsWritten(t *testing.T) {
	dir := t.TempDir()

	// Says every word it was given, one line, and leaves a file behind so
	// that "it ran" can be told from "it was refused".
	batch := filepath.Join(dir, "say.cmd")
	body := "@echo off\r\necho ran> \"%~dp0ran.txt\"\r\necho %*\r\n"

	if err := os.WriteFile(batch, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	cmd, err := Command(ctx, Spec{Dir: dir, Inherit: true}, batch, "plain", "two words", `C:\some folder\file.txt`, "a=b", "50", "x-y_z.q")
	if err != nil {
		t.Fatalf("a batch file with ordinary words was refused: %v", err)
	}

	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the batch file did not run: %v (%s)", err, out)
	}

	said := strings.TrimSpace(string(out))

	for _, want := range []string{"plain", `"two words"`, `"C:\some folder\file.txt"`, "a=b", "50", "x-y_z.q"} {
		if !strings.Contains(said, want) {
			t.Errorf("the batch file was given %q, which does not hold %s", said, want)
		}
	}

	if _, err := os.Stat(filepath.Join(dir, "ran.txt")); err != nil {
		t.Fatalf("the batch file left no mark that it ran: %v", err)
	}

	// And now the words cmd.exe acts on: nothing is started, and nothing
	// they name is made.
	for name, word := range map[string]string{
		"a quote and an ampersand": `x" & echo got> "` + filepath.Join(dir, "got.txt") + `" & "`,
		"a percent sign":           "%PATH%",
		"an exclamation mark":      "!PATH!",
		"a redirect":               "a > " + filepath.Join(dir, "got.txt"),
		"a pipe":                   "a | more",
		"a caret":                  "a^b",
		"a new line":               "a\r\necho got",
	} {
		if err := os.Remove(filepath.Join(dir, "ran.txt")); err != nil {
			t.Fatal(err)
		}

		if _, err := Command(ctx, Spec{Dir: dir, Inherit: true}, batch, "first", word); err == nil {
			t.Errorf("%s: the batch file would be started", name)
		}

		for _, made := range []string{"ran.txt", "got.txt"} {
			if _, err := os.Stat(filepath.Join(dir, made)); err == nil {
				t.Errorf("%s: %s was made", name, made)
			}
		}

		// Back for the next round.
		if err := os.WriteFile(filepath.Join(dir, "ran.txt"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// By its short name too, as "npx" is npx.cmd by the time it is started.
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if _, err := Command(ctx, Spec{Dir: dir, Inherit: true}, "say", `x" & echo got & "`); err == nil {
		t.Error("the batch file found by its short name would be started with a word cmd.exe acts on")
	}

	if _, err := Command(ctx, Spec{Dir: dir, Inherit: true}, batch+".", "plain"); err == nil {
		t.Error("a name that ends in a dot would be started")
	}

	/*
	 * And by a name with a folder in it, counted from the folder it is
	 * started in, which is not the folder this test runs in: found there
	 * without its ending, as "node_modules\.bin\tool" is.
	 */
	sub := filepath.Join(dir, "sub")

	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(sub, "tool.cmd"), []byte("@echo off\r\necho tool %*\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{`sub\tool`, `.\sub\tool`, "sub/tool"} {
		if _, err := Command(ctx, Spec{Dir: dir, Inherit: true}, name, `x" & echo got & "`); err == nil {
			t.Errorf("%s, found in the folder it is started in, would be started with a word cmd.exe acts on", name)
		}
	}

	cmd, err = Command(ctx, Spec{Dir: dir, Inherit: true}, `sub\tool`, "plain")
	if err != nil {
		t.Fatalf("a batch file in the start folder with an ordinary word was refused: %v", err)
	}

	if out, err := cmd.Output(); err != nil || !strings.Contains(string(out), "tool plain") {
		t.Errorf("the batch file in the start folder said %q (%v)", out, err)
	}
}

/*
 * A batch file starts from a folder with a space, an exclamation mark or one
 * percent sign in its name, with a word that has a space in it (2.0.3).
 * Windows' own way of starting one took the first and the last quote off the
 * line, so npx.cmd in "C:\Program Files\nodejs" was "C:\Program" as soon as
 * a word was in quotes. The second file finds its own folder the way the
 * ones npm writes do.
 */
func TestABatchFileStartsFromAnyFolderItMayBeIn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	for _, body := range []string{
		"@echo off\r\nif exist \"%~dp0mark.txt\" (echo found %*) else (echo lost)\r\n",
		"@ECHO off\r\nGOTO start\r\n:find_dp0\r\nSET dp0=%~dp0\r\nEXIT /b\r\n:start\r\nSETLOCAL\r\nCALL :find_dp0\r\n" +
			"IF EXIST \"%dp0%\\mark.txt\" (ECHO found %*) ELSE (ECHO lost)\r\n",
	} {
		for _, folder := range []string{"plain", "Program Files", "John Smith (x86)", "100%", "100% sure", "wow!", "wow !PATH! x"} {
			dir := filepath.Join(t.TempDir(), folder)

			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}

			for name, text := range map[string]string{"mark.txt": "", "tool.cmd": body} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
					t.Fatal(err)
				}
			}

			cmd, err := Command(ctx, Spec{Dir: dir, Inherit: true}, filepath.Join(dir, "tool.cmd"), "-y", "two words", `C:\a b\`, "", "last")
			if err != nil {
				t.Errorf("%s: refused: %v", folder, err)

				continue
			}

			out, err := cmd.CombinedOutput()
			if want := `found -y "two words" "C:\a b\\" "" last`; err != nil || strings.TrimSpace(string(out)) != want {
				t.Errorf("%s: said %q (%v), want %q", folder, out, err, want)
			}
		}
	}

	// And the real thing, where Node put it on this computer.
	npm, err := exec.LookPath("npm.cmd")
	if err != nil {
		t.Skip("no npm here")
	}

	cmd, err := Command(ctx, Spec{Dir: t.TempDir(), Inherit: true}, npm, "--version", "two words")
	if err != nil {
		t.Fatal(err)
	}

	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), ".") || strings.Contains(string(out), "not recognized") {
		t.Errorf("%s said %q (%v)", npm, out, err)
	}
}
