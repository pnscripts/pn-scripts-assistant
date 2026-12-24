package tools

import (
	"encoding/json"
	"reflect"
	"testing"

	"pn-scripts-assistant/internal/brain/rules"
)

type mutatingFake struct{ fake }

func (mutatingFake) Risk() Risk { return Mutating }

func TestCallsAreReadForWhatTheyDoOutward(t *testing.T) {
	cases := []struct {
		name string
		tool Tool
		args string
		want []string
	}{
		{"an email", SendEmail{}, `{"to":"a@b.c","subject":"s","body":"b"}`, []string{rules.Send}},
		{"a draft", SendDraft{}, `{"id":3}`, []string{rules.Send}},
		{"a file", WriteFile{}, `{"path":"/tmp/x.txt","content":"x"}`, []string{rules.Files}},
		{"a commit", RunCommand{}, `{"argv":["git","commit","-m","x"]}`, []string{rules.Commit}},
		{"a push in a shell", RunCommand{}, `{"argv":["bash","-c","git push origin main"]}`, []string{rules.Commit}},
		{"a deletion, which changes files too", RunCommand{}, `{"argv":["rm","-rf","/tmp/old"]}`, []string{rules.Files, rules.Delete}},
		{"a listing", RunCommand{}, `{"argv":["ls","-l"]}`, nil},
		{"a browser that pays", DriveBrowser{}, `{"action":"click","expression":"Pay now"}`, []string{rules.Purchase}},
		{"a browser that posts", DriveBrowser{}, `{"action":"click","expression":"Публикувай"}`, []string{rules.Post}},
		{"an MCP tool that sends", mutatingFake{fake{name: "mcp__chat__send_message"}}, `{}`, []string{rules.Send}},
		{"an MCP tool that commits", mutatingFake{fake{name: "github.git_commit"}}, `{}`, []string{rules.Commit}},
		{"an MCP tool that writes", mutatingFake{fake{name: "fs_write_file"}}, `{}`, []string{rules.Files}},
		{"a tool that only reads", fake{name: "send_report_preview"}, `{}`, nil},
	}

	for _, c := range cases {
		if got := ActionsOf(c.tool, json.RawMessage(c.args)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

/*
 * A rule about committing or pushing holds however the command is written
 * (review of 2.0.3, pass 2): "A=1 git push" was read by its first word, so a
 * person's "never push" and an office's approval did not reach it.
 */
func TestAPushIsAPushHoweverItIsWritten(t *testing.T) {
	has := func(argv []string, want string) bool {
		raw, _ := json.Marshal(commandArgs{Argv: argv})

		for _, a := range ActionsOf(RunCommand{}, raw) {
			if a == want {
				return true
			}
		}

		return false
	}

	for _, argv := range [][]string{
		{"git", "push"}, {"bash", "-c", "A=1 git push"}, {"bash", "-c", `GIT_SSH_COMMAND="ssh -i k" git push`}, {"env", "A=1", "git", "push"},
		{"timeout", "60", "git", "push"}, {"bash", "-c", "if true; then git push; fi"}, {"git.exe", "push"}, {"sudo", "git", "push"},
		{"sudo", "-u", "you", "git", "push"}, {"su", "-c", "git push"}, {"bash", "-c", "A=1 git commit -m x"}, {"cmd", "/c", "call git push"}, {"find", ".", "-exec", "git", "push", ";"},
		{"bash", "-c", `c="git push"; $c`},
	} {
		if !has(argv, rules.Commit) {
			t.Errorf("%q is not seen as a commit or a push", argv)
		}
	}

	for _, argv := range [][]string{{"git", "status"}, {"bash", "-c", "A=1 git log"}, {"echo", "git", "push"}, {"bash", "-c", "A='git push' ls"}} {
		if has(argv, rules.Commit) {
			t.Errorf("%q is taken for a commit or a push", argv)
		}
	}

	if !has([]string{"bash", "-c", "A=1 rm x"}, rules.Delete) {
		t.Error("a deletion with a setting in front is not seen as one")
	}
}
