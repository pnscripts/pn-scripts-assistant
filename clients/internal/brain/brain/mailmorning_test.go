package brain

import (
	"strings"
	"testing"
)

func TestTheMorningSummaryIsInTheOwnersLanguage(t *testing.T) {
	en := morningWords("en", 3, 1, 2, 12, 2, 18)
	if !strings.Contains(en, "18 messages; 3 need a reply; 2 from people; 1 look suspicious") || !strings.Contains(en, "2 drafted replies") {
		t.Errorf("%s", en)
	}

	bg := morningWords("bg", 0, 0, 0, 0, 0, 0)
	if bg != "Пощата от последното денонощие: нищо ново." {
		t.Errorf("%s", bg)
	}

	if !strings.Contains(morningWords("bg", 1, 0, 0, 0, 1, 1), "„Поща“") {
		t.Error("the Bulgarian summary does not say where the drafts are")
	}
}

// Not before eight, not without a mailbox, and never twice in a day.
