package brain

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/notdone"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * A code is a failure only of a command that was meant to change something
 * (review pass 3 of 2.0.9). Of any other it may be the answer: it is kept as
 * it is, and told only under an answer that says something was done.
 */
func TestACodeIsAFailureOnlyOfWhatWasToChangeSomething(t *testing.T) {
	ended := func(code, command string, more ...string) notdone.Deed {
		argv := append(strings.Fields(command), more...)
		raw, _ := json.Marshal(map[string]any{"argv": argv})
		said := "Exited with code " + code + ".\n\nwords"
		d, _ := tools.DeedOf("run_command", tools.RunCommand{}, raw, "en")

		return tools.Ended(d, "run_command", said, tools.RunCommand{}.Evidence(raw, said, nil), nil)
	}

	asking := []notdone.Deed{
		ended("4", "systemctl is-active nginx"), ended("3", "systemctl status nginx"), ended("1", "lsof -i :9999"), ended("1", "fuser 9999/tcp"),
		ended("1", "pidof nginx"), ended("1", "dpkg -s nginx"), ended("1", "dpkg -l nginx"), ended("1", "crontab -l"), ended("1", "git config --get user.name"),
		ended("1", "nc -z localhost 80"), ended("7", "curl -s http://localhost:1"), ended("1", "npm outdated"), ended("1", "Get-Process x"),
		ended("1", "sh -c", "if [ -e c ]; then echo yes; else exit 1; fi"), ended("1", "grep tree a.txt"), ended("1", "diff a b"),
		ended("1", "ffmpeg -i film.mp4"), ended("2", "tar tf a.tar"), ended("1", "some-program-nobody-knows a b"), ended("1", "dpkg -s thunderbird"),
		ended("1", "sh -c", "cp a b; grep -c tree b"),
	}

	for _, d := range asking {
		if got := agent.OutcomeOf(d, false); got != agent.DeedUnknown || d.Code == "" {
			t.Errorf("%s: %s %+v", d.What, got, d)
		}

		for reply, claims := range map[string]bool{
			"No, nginx is not running.": false, "Nothing uses port 9999.": false, "It is not installed.": false, "There are no scheduled jobs.": false,
			"I've installed it.": true, "Готово, обнових го.": true,
		} {
			turn := notdone.Turn{Asked: "Look at nginx", Reply: reply, Deeds: []notdone.Deed{d}}

			if said := notdone.Account(turn.Deeds, false, false); said != "" {
				t.Errorf("%s above %q: %q", d.What, reply, said)
			}

			if said := notdone.Contradicted(turn); (said != "") != claims || claims && !strings.Contains(said, "code "+d.Code) && !strings.Contains(said, "код "+d.Code) {
				t.Errorf("%s under %q: %q", d.What, reply, said)
			}
		}
	}

	for _, command := range []string{"git push", "git -C /home/alex/site commit -m x", "rm old.txt", "cp a b", "mkdir a", "apt install nginx", "npm install", "systemctl restart nginx", "sudo rm a", "sed -i s/a/b/ f", "tar xf a.tar"} {
		d := ended("1", command)
		if agent.OutcomeOf(d, false) != agent.DeedFailed || !strings.Contains(notdone.Account([]notdone.Deed{d}, false, false), "(it ended with error code 1)") {
			t.Errorf("%s: %+v", command, d)
		}
	}

	// Beside anything else, whose code it was is not known (review pass 5).
	for _, line := range []string{"mkdir x && unzip a.zip -d x", "cd x && unzip a.zip", "test -f a.zip && unzip a.zip", "unzip a.zip; exit 1", "unzip a.zip | tee log",
		"for f in *.zip; do unzip $f; done", "mkdir d && robocopy a d", "del old.txt & robocopy a d"} {
		for _, shell := range []string{"sh -c", "bash -c", "cmd /c", "powershell -Command"} {
			if got := agent.OutcomeOf(ended("1", shell, line), false); got == agent.DeedDone {
				t.Errorf("%s %q is kept as done", shell, line)
			}
		}
	}

	// PowerShell starts a program with the sign too (review pass 6).
	if got := agent.OutcomeOf(ended("1", "powershell -Command", "& robocopy a b"), false); got != agent.DeedDone {
		t.Errorf("& robocopy: %s", got)
	}

	if got := agent.OutcomeOf(ended("1", "powershell -Command", "& robocopy a b; exit 1"), false); got == agent.DeedDone {
		t.Error("& robocopy; exit is kept as done")
	}

	for _, one := range []string{"unzip a.zip", "robocopy a b"} {
		for _, shell := range []string{"sh -c", "cmd /c", "powershell -Command", "sudo"} {
			argv := []string{one}
			if shell == "sudo" {
				argv = strings.Fields(one)
			}

			if got := agent.OutcomeOf(ended("1", shell, argv...), false); got != agent.DeedDone {
				t.Errorf("%s %q: %s", shell, one, got)
			}
		}
	}

	// robocopy counts in its codes what it copied.
	for code, want := range map[string]string{"1": agent.DeedDone, "3": agent.DeedDone, "7": agent.DeedDone, "8": agent.DeedFailed, "16": agent.DeedFailed} {
		if got := agent.OutcomeOf(ended(code, "robocopy a b"), false); got != want {
			t.Errorf("robocopy %s: %s, want %s", code, got, want)
		}
	}
}

// The whole turn: a question answered by a code is not told as a failure.
func TestAnAnswerFromACodeStandsAlone(t *testing.T) {
	b := deafMail(t)
	b.Agent.MayI = allowEverything

	script := filepath.Join(t.TempDir(), "is-active")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho inactive\nexit 4\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	asks := calls("run_command", map[string]any{"argv": []string{script}})

	reply, _ := turn(t, b, 0, "Is nginx running?", asks, says("No, nginx is not running."))
	if reply.Reply != "No, nginx is not running." || reply.Steps[0].BadEnd {
		t.Errorf("%q %+v", reply.Reply, reply.Steps)
	}

	deeds, _ := b.DB.Deeds(store.DeedFilter{Conversation: reply.ConversationID, Limit: 5})
	if len(deeds) != 1 || deeds[0].Outcome != agent.DeedUnknown || !strings.HasPrefix(deeds[0].Result, "Exited with code 4") {
		t.Errorf("%+v", deeds)
	}

	// The log under Memory says the same as "What I did".
	logged, err := b.ActionsLog("", 0, 5)
	if err != nil || len(logged) != 1 || logged[0].Outcome != agent.DeedUnknown || logged[0].Result != "Exited with code 4." {
		t.Errorf("%+v %v", logged, err)
	}

	reply, _ = turn(t, b, 0, "Install nginx", asks, says("I've installed it."))
	if !strings.Contains(reply.Reply, "` ended with code 4.") || !strings.HasSuffix(reply.Reply, "\n\nI've installed it.") {
		t.Errorf("%q", reply.Reply)
	}

	// After a yes: it ran, it is not said to have failed, nor to be done.
	b.Agent.MayI = askAboutDrafts

	reply, _ = turn(t, b, 0, "Is nginx running?", asks)
	if len(reply.PendingApprovals) != 1 {
		t.Fatalf("%q", reply.Reply)
	}

	done, err := b.Decide(context.Background(), reply.PendingApprovals[0].ID, true)
	if err != nil || done.Status != store.InvocationDone {
		t.Errorf("%+v %v", done, err)
	}

	deeds, _ = b.DB.Deeds(store.DeedFilter{Conversation: reply.ConversationID, Limit: 5})
	if len(deeds) == 0 || deeds[0].Outcome != agent.DeedUnknown {
		t.Errorf("%+v", deeds)
	}
}

// Said aloud or in words, a yes whose action failed is not "did".
func TestAYesInWordsSaysThatItFailed(t *testing.T) {
	b := deafMail(t)
	b.Agent.MayI = askAboutDrafts

	reply, _ := turn(t, b, 0, "Delete old.txt", calls("run_command", map[string]any{"argv": []string{"rm", filepath.Join(t.TempDir(), "old.txt")}}))
	if len(reply.PendingApprovals) != 1 {
		t.Fatalf("%q", reply.Reply)
	}

	said, err := b.DecideAction(context.Background(), reply.PendingApprovals[0].ID, true)
	if err != nil || !strings.HasPrefix(said, "did not work: ") {
		t.Errorf("%q %v", said, err)
	}
}
