//go:build !windows

package orchestrator

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

/*
 * A coding agent is started with words, never with a line a shell reads
 * (advisory sweep, 2.0.2: values of the environment with a shell's own
 * marks in them when Claude Code or another agent is started).
 *
 * The real start, for each of the three agents: a stand-in program in the
 * agent's place writes down the environment and the words it was given.
 * The task, the model's name, the folder and four values of the
 * environment all carry what a shell would act on: $( ), back quotes, a
 * semicolon, a pipe, an ampersand, a redirect, a new line, both quotes,
 * and Windows' percent and caret. Every value arrives letter for letter
 * and none of the files those marks would have made is there.
 */
func TestAnAgentIsStartedWithWordsNotWithAShellsLine(t *testing.T) {
	made := t.TempDir()

	mark := func(n string) string { return filepath.Join(made, "made-"+n) }

	hostile := func(tag string) string {
		return "v-" + tag + " $(touch " + mark(tag+"1") + ") `touch " + mark(tag+"2") + "` ; touch " + mark(tag+"3") +
			" | touch " + mark(tag+"4") + " & touch " + mark(tag+"5") + " > " + mark(tag+"6") +
			" \"double\" 'single' %PATH% ^ ${HOME} \\ !! \ntouch " + mark(tag+"7") + "\n"
	}

	for _, name := range []string{"LANG", "LC_ALL", "USER", "LOGNAME"} {
		t.Setenv(name, hostile(name))
	}

	t.Setenv("GOPATH", hostile("GOPATH"))

	for id, start := range map[string]func(path string, job Job) Outcome{
		"claude-code":  func(p string, j Job) Outcome { return ClaudeCodeExecutor{Path: p}.Run(context.Background(), j) },
		"codex":        func(p string, j Job) Outcome { return CodexExecutor{Path: p}.Run(context.Background(), j) },
		"cursor-agent": func(p string, j Job) Outcome { return CursorExecutor{Path: p}.Run(context.Background(), j) },
	} {
		for _, access := range []string{AccessRead, AccessFolder, AccessFull} {
			bin := t.TempDir()
			seen := t.TempDir()

			// A folder whose own name carries the marks too.
			work := filepath.Join(t.TempDir(), "work $(touch "+filepath.Base(mark("dir1"))+") ;&`x`")
			if err := os.MkdirAll(work, 0o755); err != nil {
				t.Fatal(err)
			}

			standIn := filepath.Join(bin, id)
			script := "#!/bin/sh\n" +
				"for a in \"$@\"; do printf '%s\\0' \"$a\"; done > '" + filepath.Join(seen, "words") + "'\n" +
				"env -0 > '" + filepath.Join(seen, "environment") + "'\n" +
				"pwd > '" + filepath.Join(seen, "folder") + "'\n" +
				"cat > '" + filepath.Join(seen, "input") + "'\n"

			if err := os.WriteFile(standIn, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}

			job := Job{Dir: work, Prompt: hostile("task"), Model: hostile("model"), Access: access, Timeout: 20 * time.Second}

			start(standIn, job)

			words, err := os.ReadFile(filepath.Join(seen, "words"))
			if err != nil {
				t.Fatalf("%s, %s: the stand-in was not started: %v", id, access, err)
			}

			given := strings.Split(strings.TrimSuffix(string(words), "\x00"), "\x00")

			input, _ := os.ReadFile(filepath.Join(seen, "input"))

			if id == "cursor-agent" {
				if n := len(given); n < 2 || given[n-1] != job.Prompt || given[n-2] != "--" {
					t.Errorf("%s, %s: the task did not arrive as one word, as written: %q", id, access, given)
				}
			} else if string(input) != job.Prompt || contains(given, job.Prompt) {
				t.Errorf("%s, %s: the task did not arrive on standard input alone, as written: %q, words %q", id, access, input, given)
			}

			if !contains(given, job.Model) {
				t.Errorf("%s, %s: the model's name did not arrive as one word, as written: %q", id, access, given)
			}

			environment, _ := os.ReadFile(filepath.Join(seen, "environment"))

			for _, name := range []string{"LANG", "LC_ALL", "USER", "LOGNAME", "GOPATH"} {
				if !bytes.Contains(environment, []byte(name+"="+hostile(name)+"\x00")) {
					t.Errorf("%s, %s: %s did not arrive as written", id, access, name)
				}
			}

			if folder, _ := os.ReadFile(filepath.Join(seen, "folder")); strings.TrimSpace(string(folder)) != work {
				real, _ := filepath.EvalSymlinks(work)

				if strings.TrimSpace(string(folder)) != real {
					t.Errorf("%s, %s: started in %q, not in %q", id, access, folder, work)
				}
			}

			for _, dir := range []string{made, work, seen, bin} {
				entries, _ := os.ReadDir(dir)

				for _, e := range entries {
					if strings.HasPrefix(e.Name(), "made-") {
						t.Errorf("%s, %s: a mark in a value was acted on: %s was made in %s", id, access, e.Name(), dir)
					}
				}
			}
		}
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}

	return false
}
