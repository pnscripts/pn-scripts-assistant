package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/store"
)

// What the pictures of 2.0.7 showed (27.12.2026), held where the pages read
// it from.

/*
 * An approved action stood in "What I did" twice, once as waiting for
 * approval. Asked, it waits; said yes to, it is one line and nothing waits,
 * on both pages and in their counts.
 */
func TestAnApprovedActionDoesNotGoOnWaiting(t *testing.T) {
	s := plain(t, config.ReachHere)
	s.Handler()

	db := s.brain.DB
	target := filepath.Join(t.TempDir(), "letter.txt")
	args, _ := json.Marshal(map[string]string{"path": target, "content": "Dear tenant"})

	id, err := db.RecordInvocation(0, "write_file", string(args), "Write "+target, "mutating")
	if err != nil {
		t.Fatal(err)
	}

	// As the turn that asks writes it down.
	if _, err := db.AddDeed(store.Deed{Tool: "write_file", Summary: "Write " + target, Outcome: agent.DeedWaiting, Changes: true, InvocationID: id}); err != nil {
		t.Fatal(err)
	}

	stands := func(when, want string) {
		t.Helper()

		if got := actionsOf(t, s, ""); len(got) != 1 || got[0].Outcome != want {
			t.Errorf("%s, the Memory screen: %+v", when, got)
		}

		w := askWith(s, "GET", "/api/deeds", here, "", windowKey)

		var page struct {
			Deeds  []store.Deed   `json:"deeds"`
			Counts map[string]int `json:"counts"`
		}

		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}

		if len(page.Deeds) != 1 || page.Deeds[0].Outcome != want || page.Counts["all"] != 1 || page.Counts[want] != 1 {
			t.Errorf("%s, What I did: %+v %v", when, page.Deeds, page.Counts)
		}
	}

	stands("asked", agent.DeedWaiting)

	if w := askWith(s, "POST", "/api/approvals/"+itoa(id)+"/approve", here, "", windowKey); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}

	if raw, _ := os.ReadFile(target); string(raw) != "Dear tenant" {
		t.Fatalf("it was not written: %q", raw)
	}

	stands("approved", agent.DeedDone)
}

// The program's own sentences about files reach every page with their
// Bulgarian form: the memory and its search, the facts that wait for a yes,
// the map, the sources of an answer and the memory written out.
func TestWhatItReadIsServedInBulgarianToo(t *testing.T) {
	s := plain(t, config.ReachHere)
	s.Handler()

	const (
		en = "rent.txt, a text document at /a/rent.txt, says: The rent is 900 euro."
		bg = "rent.txt, текстов документ в /a/rent.txt, пише: The rent is 900 euro."
	)

	db := s.brain.DB

	fact, err := db.AddFactFrom("document", en, "reading:/a/rent.txt", []float32{1, 0})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := db.AddLesson(0, en, learning.StatusProposed, "high", "reading:/a/rent.txt"); err != nil {
		t.Fatal(err)
	}

	conv, _ := db.NewConversation("Rent")
	message, _ := db.AddMessage(conv, "assistant", "ollama", "llama3.2:3b", "It is 900 euro [1].")

	// Kept with the answer by a version that had no Bulgarian excerpt.
	if err := db.SetSources(message, []cite.Source{{N: 1, Kind: cite.Document, Title: "rent.txt", Excerpt: en, FactID: fact, Cited: true}}); err != nil {
		t.Fatal(err)
	}

	for path, field := range map[string]string{
		"/api/memory/facts":                "content_bg",
		"/api/memory/facts?q=текстов":      "content_bg",
		"/api/lessons":                     "content_bg",
		"/api/conversations/latest":        "excerpt_bg",
		"/api/conversations/" + itoa(conv): "excerpt_bg",
	} {
		w := askWith(s, "GET", path, here, "", windowKey)

		want, _ := json.Marshal(bg)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"`+field+`":`+string(want)) {
			t.Errorf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}

	m := askWith(s, "GET", "/api/memory-map", here, "", windowKey)
	if !strings.Contains(m.Body.String(), `"label_bg":"rent.txt, текстов документ`) {
		t.Errorf("the map: %d %s", m.Code, m.Body.String())
	}

	rows, err := s.brain.MemoryFacts()
	if err != nil {
		t.Fatal(err)
	}

	for lang, want := range map[string]string{"bg": bg, "en": en} {
		if out := brain.MemoryMarkdown(rows, lang, rows[0].CreatedAt); !strings.Contains(out, "- "+want+"\n") {
			t.Errorf("written out in %s:\n%s", lang, out)
		}
	}
}
