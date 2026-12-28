package learning

import (
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/store"
)

// An answer the program marked as not from the document is not learned from.
func TestAMarkedGuessIsNotLearnedFrom(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w := &Worker{DB: db}

	conv, err := db.NewConversation("t")
	if err != nil {
		t.Fatal(err)
	}

	for _, m := range [][2]string{
		{llm.RoleUser, "What does fitting cost in the document Prices?"},
		{llm.RoleAssistant, "Not read yet: “Prices.txt”. " + NotFromThere + ": a guess.\n\nFitting costs 10 000 leva."},
		{llm.RoleAssistant, NotFromThereBG + ": предположение.\n\n20 000 лева."},
		{llm.RoleAssistant, JobMayGuess + ", a price would be a guess.\n\nFinished: 30 000 leva."},
		{llm.RoleAssistant, JobMayGuessBG + ", цената би била предположение.\n\n40 000 лева."},
		{llm.RoleAssistant, "Another answer."},
	} {
		if _, err := db.AddMessage(conv, m[0], "", "", m[1]); err != nil {
			t.Fatal(err)
		}
	}

	got, err := w.transcript(conv)
	if err != nil || strings.Contains(got, "000") || !strings.Contains(got, "Another answer.") || !strings.Contains(got, "What does fitting") {
		t.Errorf("%q %v", got, err)
	}
}
