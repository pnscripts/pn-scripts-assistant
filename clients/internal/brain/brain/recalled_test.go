package brain

import (
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/store"
)

// What a contract says was cut to the number of its clause: the document's
// whole place took the room, and "1." counted as the end of a sentence.
func TestWhatAContractSaysIsNotCutToItsClauseNumber(t *testing.T) {
	at := "/home/alex/Documents/Клиенти/2026/Договори/Договор за счетоводни услуги.txt"
	party := "1. „Елмаз Текстил“ ООД, със седалище в град Пловдив, представлявано от управителя Радостина Велева, наричано по-долу „Възложител“, и"

	fact := store.Fact{ID: 1, Source: "document:" + at,
		Content: "Договор за счетоводни услуги.txt, a text document at " + at + ", says: " + party}

	facts := []store.Scored{{Fact: fact}}

	for name, prompt := range map[string]string{
		"numbered": cite.Preamble(facts, []int{1}, RecalledFactLimit, trimForPrompt),
		"plain":    formatRecallLimited(facts, RecalledFactLimit),
	} {
		if !strings.Contains(prompt, `"Договор за счетоводни услуги.txt" says: `+party+"\n") {
			t.Errorf("%s:\n%s", name, prompt)
		}

		if strings.Contains(prompt, "/home/alex") {
			t.Errorf("%s carries the whole place:\n%s", name, prompt)
		}
	}

	if got := trimForPrompt("The parties are named here and their seats are given: 1. Emerald Textiles Ltd, of the town", 70); strings.HasSuffix(got, "1.") {
		t.Errorf("cut at a clause number: %q", got)
	}
}
