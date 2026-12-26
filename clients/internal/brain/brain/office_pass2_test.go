package brain

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/tools"
	"pn-scripts-assistant/internal/business/office"
	"pn-scripts-assistant/internal/business/seat"
)

/*
 * The second review, finding 1: leaving while the office folder is away.
 * The lines that waited and the line "left" are written by the loop when
 * the folder answers, also after the program was started again; and from
 * the moment of leaving nothing of the office applies.
 */
func TestLeavingAnOfficeWhoseFolderIsAwayIsSaidLater(t *testing.T) {
	w := newOfficeWorld(t)
	admin := w.start(5)
	pat := w.brain()

	w.join(admin, pat, "Pat", office.Member, false)

	if _, err := admin.SetOfficeRules(office.Rules{Text: []office.RuleText{{ID: "r1", Text: "Be brief."}}, Audit: true}); err != nil {
		t.Fatal(err)
	}

	round(pat)

	id := pat.OfficeStatus().MySeat

	parked := w.folder + ".away"
	if err := os.Rename(w.folder, parked); err != nil {
		t.Fatal(err)
	}

	round(pat)

	if err := pat.SetExtra("pictures", true); err != nil {
		t.Fatal(err)
	}

	if err := pat.LeaveOffice(false); err != nil {
		t.Fatal(err)
	}

	if pat.Office.Has() || strings.Contains(pat.rulesBlock(RulesInPrompt), "Be brief.") {
		t.Fatal("the office's rules outlived leaving it")
	}

	pat.DB.Close()

	again := w.brainAt(pat.Root)

	if again.Office.Has() || strings.Contains(again.rulesBlock(RulesInPrompt), "Be brief.") {
		t.Fatal("after a restart the office is back")
	}

	if err := os.Rename(parked, w.folder); err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	go again.keepOffice(ctx)

	said := func() []string {
		logs, err := admin.OfficeLogs(seat.LogFilter{Seat: id})
		if err != nil || len(logs) != 1 {
			return nil
		}

		var out []string
		for _, l := range logs[0].Lines {
			out = append(out, l.What)
		}

		if !logs[0].Result.Intact {
			out = append(out, "NOT INTACT")
		}

		return out
	}

	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		got := strings.Join(said(), ",")
		if got == "joined,tools,left" {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("the administrator reads %q of the seat that left", got)
		}
	}

	if again.Office.Has() || again.Office.Owes() {
		t.Error("still something of the office here after it was said")
	}
}

// A request's line begins with the program's own sentence about the tool:
// the page gets that sentence and its Bulgarian, to say in its language.
func TestTheFixedSentenceOfARequestHasItsBulgarian(t *testing.T) {
	w := newOfficeWorld(t)
	b := w.brain()

	en, bg := b.OfficeAskLead("mcp__notes__send_message", "A tool of an integration. | Notes to clients: send_message")
	if en != "A tool of an integration." || bg != "Инструмент на интеграция." {
		t.Errorf("an integration's tool: %q, %q", en, bg)
	}

	if en, bg := b.OfficeAskLead("some_skill", "A skill. | text"); en != "A skill." || bg != "Умение." {
		t.Errorf("a skill of the asker's: %q, %q", en, bg)
	}

	// Words somebody typed are nobody's fixed sentence.
	if en, bg := b.OfficeAskLead("mcp__notes__send_message", "Pay everybody. | A tool of an integration."); en != "" || bg != "" {
		t.Errorf("typed words were taken for the program's: %q, %q", en, bg)
	}
}

// A saved file's folder is named without the account in it.
func TestAFolderIsShownFromTheHomeFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	sep := string(os.PathSeparator)

	for folder, want := range map[string]string{
		home + sep + "Documents": "~" + sep + "Documents", home: "~", home + "x" + sep + "Documents": home + "x" + sep + "Documents",
	} {
		if got := ShownFolder(folder); got != want {
			t.Errorf("%s is shown as %s, want %s", folder, got, want)
		}
	}
}

// The request for a file says in Bulgarian what is the program's own in it:
// "Create" and "bytes" stood in English on a Bulgarian page (26.12.2026).
// Held to what the tool itself writes, so the two cannot drift apart.
func TestTheRequestForAFileIsSaidInBulgarian(t *testing.T) {
	b := testBrain(t)
	tool, _ := b.Agent.Registry.Get("write_file")
	there := filepath.Join(t.TempDir(), "a | b (1 bytes).txt")

	for range 2 { // not there yet, then there
		args, _ := json.Marshal(map[string]string{"path": there, "content": "Добър ден"})
		line := b.officeAskLine(tool, args)

		en, bg := b.OfficeAskLead("write_file", line)
		if want := tools.Plain("write_file", "bg") + " | " + tools.SummaryIn(tool, args, "bg"); en != line || bg != want {
			t.Errorf("%q is said as %q, want %q (of %q)", line, bg, want, en)
		}

		if err := os.WriteFile(there, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Anything else keeps its words: only the fixed sentence is translated.
	lead := tools.Plain("write_file", "en")
	if en, bg := b.OfficeAskLead("write_file", lead+" | Create what you like"); en != lead || strings.Contains(bg, "|") {
		t.Errorf("%q, %q", en, bg)
	}
}
