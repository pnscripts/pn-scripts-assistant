package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"pn-scripts-assistant/internal/brain/machinecare"
)

// MachineCaring is what the machine-care tools need from the brain.
type MachineCaring interface {
	CareLook(ctx context.Context) (last machinecare.LastStop, restart machinecare.Readiness, leftovers []machinecare.Leftover, here bool)
}

// CanIRestart answers "can I restart now?" from the machine.
type CanIRestart struct{ Care MachineCaring }

func (CanIRestart) Name() string { return "can_i_restart" }

func (CanIRestart) Description() string {
	return "Say whether this computer can be restarted now: a newer kernel waiting and whether its " +
		"drivers (DKMS) are built for it, software being installed, the assistant's own work still " +
		"running, project folders with work not committed or not pushed, and how the last session ended."
}

func (CanIRestart) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{},"required":[]}`)
}

func (CanIRestart) Risk() Risk { return Safe }

func (CanIRestart) Cues() []string {
	return []string{"restart", "reboot", "рестарт", "рестартирам", "рестартирам ли", "kernel", "ядро"}
}

func (x CanIRestart) Summarize(args json.RawMessage) string { return x.SummarizeIn(args, "en") }

func (CanIRestart) SummarizeIn(_ json.RawMessage, lang string) string {
	return Say(lang, "Check whether a restart is safe now", "Проверка дали рестартът е безопасен сега")
}

func (t CanIRestart) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	if t.Care == nil {
		return "", errors.New("the machine cannot be looked at from here")
	}

	last, r, _, _ := t.Care.CareLook(ctx)

	if !r.Known {
		return "Whether a restart is safe is only looked at on Linux so far.", nil
	}

	var b strings.Builder

	if r.Ready {
		b.WriteString("Yes, a restart is fine now.\n")
	} else {
		b.WriteString("Not yet.\n")
	}

	for _, i := range r.Items {
		mark := "- "
		if i.Blocking {
			mark = "- In the way: "
		}

		b.WriteString(mark + i.Say + "\n")
	}

	if len(r.Items) == 0 {
		b.WriteString("Nothing is waiting or running that a restart would cut off.\n")
	}

	if note := lastStopSentence(last); note != "" {
		b.WriteString("\n" + note + "\n")
	}

	return strings.TrimRight(b.String(), "\n"), nil
}

// lastStopSentence says how the last session ended, when it ended badly.
func lastStopSentence(last machinecare.LastStop) string {
	if !last.Unclean {
		return ""
	}

	return "The last session was not closed: it stopped (a power cut or a crash) after " +
		last.LastSeen.Local().Format("15:04 on 2 January") + ". Anything it was doing was parked and waits under Tasks."
}

// LeftoverProcesses lists what was left running whose job looks over.
type LeftoverProcesses struct{ Care MachineCaring }

func (LeftoverProcesses) Name() string { return "leftover_processes" }

func (LeftoverProcesses) Description() string {
	return "List processes left running whose job looks over (a headless browser, a virtual display, " +
		"a waiting sleep or timeout, a log follower, a small web server) that this assistant started or " +
		"whose starter has gone. The user's own programs are never listed."
}

func (LeftoverProcesses) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{},"required":[]}`)
}

func (LeftoverProcesses) Risk() Risk { return Safe }

func (LeftoverProcesses) Cues() []string {
	return []string{"leftover", "processes", "процеси", "останали"}
}

func (x LeftoverProcesses) Summarize(args json.RawMessage) string { return x.SummarizeIn(args, "en") }

func (LeftoverProcesses) SummarizeIn(_ json.RawMessage, lang string) string {
	return Say(lang, "Look for leftover processes", "Търсене на забравени процеси")
}

func (t LeftoverProcesses) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	if t.Care == nil {
		return "", errors.New("the machine cannot be looked at from here")
	}

	_, _, list, here := t.Care.CareLook(ctx)

	if !here {
		return "Leftover processes are only looked for on Linux so far.", nil
	}

	if len(list) == 0 {
		return "Nothing is left running whose job looks over.", nil
	}

	var b strings.Builder

	fmt.Fprintf(&b, "%d left running (the owner stops one on the Upkeep page, under Left running):\n", len(list))

	for _, l := range list {
		fmt.Fprintf(&b, "- pid %d, %s, running %s, %s: %s\n", l.PID, l.Kind, l.Age, l.Why, l.Command)
	}

	return strings.TrimRight(b.String(), "\n"), nil
}

/*
 * There is no tool that stops one of them. 1.5.0 stopped offering
 * stop_leftover and kept the name callable for one version; 2.0.0 removed
 * it, as announced. A process is stopped by its user, with the Stop button
 * beside it on the page What it runs on (server/machinecare.go), which
 * checks the same thing the tool did: only a process the list still shows
 * with the same command.
 */
