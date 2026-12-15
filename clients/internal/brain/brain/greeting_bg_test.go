package brain

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

/*
 * The plain greeting in the owner's language (interface 2.0 audit,
 * 15.12.2026). With no model answering the greeting is the program's own
 * sentences, and on a Bulgarian install the conversation opened with "This
 * drive is filling up." Every sentence it composes has its Bulgarian.
 */

var latinWord = regexp.MustCompile(`\b[A-Za-z]{3,}\b`)

func bulgarianOnly(t *testing.T, what, said string) {
	t.Helper()

	if said == "" {
		t.Errorf("%s: said nothing", what)

		return
	}

	// The owner's name is theirs, in whatever letters it was written.
	if words := latinWord.FindAllString(strings.ReplaceAll(said, "Alex", ""), -1); len(words) > 0 {
		t.Errorf("%s is in English on a Bulgarian install: %q", what, said)
	}
}

func TestThePlainGreetingIsInBulgarianOnABulgarianInstall(t *testing.T) {
	b := quietBrain(t)
	b.Cfg.Language = "bg"

	for i := 0; i < 8; i++ {
		bulgarianOnly(t, "the time of day", b.timeOfDay(b.inBulgarian()))
	}

	bulgarianOnly(t, "what it knows", b.knowledgeLine(b.inBulgarian()))

	b.NoteCutShort(1)
	bulgarianOnly(t, "one question cut short", b.cutShortLine(b.inBulgarian()))
	b.NoteCutShort(3)
	bulgarianOnly(t, "questions cut short", b.cutShortLine(b.inBulgarian()))

	for _, level := range []string{"warn", "critical"} {
		bulgarianOnly(t, "the drive at "+level, storageWords(level, true))
	}

	for _, ago := range []time.Duration{5 * time.Minute, 90 * time.Minute, 5 * time.Hour, 30 * time.Hour, 72 * time.Hour} {
		last := &LastTalk{Topic: "фактурите за декември", When: time.Now().Add(-ago)}
		bulgarianOnly(t, "carrying on", b.topicLine(last, true, b.inBulgarian()))
		bulgarianOnly(t, "a new conversation", b.topicLine(last, false, b.inBulgarian()))
	}

	for _, n := range [][2]int{{1, 0}, {4, 0}, {1, 1}, {3, 2}} {
		bulgarianOnly(t, "what is waiting", waitingWords(n[0], n[1], true))
	}

	// And English stays English.
	b.Cfg.Language = "en"

	if got := b.knowledgeLine(b.inBulgarian()); !strings.Contains(got, "I do not know anything") {
		t.Errorf("the English line changed: %q", got)
	}

	if got := storageWords("warn", false); got != "This drive is filling up." {
		t.Errorf("the English warning changed: %q", got)
	}
}
