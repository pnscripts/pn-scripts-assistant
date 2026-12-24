//go:build windows

package orchestrator

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

/*
 * An agent installed with npm is a batch file on Windows (claude.cmd,
 * codex.cmd), started only with words cmd.exe reads as written. The task was
 * one of those words, so a task with a quote, an ampersand or a second line
 * was refused (2.0.2). It goes in on standard input since 2.0.3: any task
 * reaches such an agent, letter for letter, on a real Windows.
 */
func TestAnyTaskReachesAnAgentThatIsABatchFile(t *testing.T) {
	task := "Fix \"a & b\" in 100% of <files> | keep ^this^ and !that!\r\nsecond line & echo got> got.txt\r\n--not-an-option"

	for id, start := range map[string]func(path string, job Job) Outcome{
		"claude": func(p string, j Job) Outcome { return ClaudeCodeExecutor{Path: p}.Run(context.Background(), j) },
		"codex":  func(p string, j Job) Outcome { return CodexExecutor{Path: p}.Run(context.Background(), j) },
	} {
		for _, access := range []string{AccessRead, AccessFolder, AccessFull} {
			bin, work := t.TempDir(), t.TempDir()

			// Keeps what it was given: its words, and its input line by line.
			batch := filepath.Join(bin, id+".cmd")
			body := "@echo off\r\necho %*> \"%~dp0words.txt\"\r\nfindstr \"^\" > \"%~dp0input.txt\"\r\n"

			if err := os.WriteFile(batch, []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}

			o := start(batch, Job{Dir: work, Prompt: task, Model: "a-model", Access: access, Timeout: time.Minute})

			got, err := os.ReadFile(filepath.Join(bin, "input.txt"))
			if err != nil {
				t.Errorf("%s, %s: the agent was not started: %s %s", id, access, o.Failure, o.Detail)

				continue
			}

			if strings.TrimRight(string(got), "\r\n") != task {
				t.Errorf("%s, %s: the task arrived as %q", id, access, got)
			}

			if words, _ := os.ReadFile(filepath.Join(bin, "words.txt")); !strings.Contains(string(words), "a-model") || strings.Contains(string(words), "Fix") {
				t.Errorf("%s, %s: started with %q", id, access, words)
			}

			for _, dir := range []string{bin, work} {
				if _, err := os.Stat(filepath.Join(dir, "got.txt")); err == nil {
					t.Errorf("%s, %s: a mark in the task was acted on", id, access)
				}
			}
		}
	}
}
