package brain

import (
	"context"
	"strings"
	"testing"
)

/*
 * The greeting speaks the language the page is in (review 15.12.2026): the
 * window asks for it in its own language, and with no language set the
 * desktop's decides, as setup's does. Until then only BRAIN_LANGUAGE
 * counted, so a Bulgarian page on an install with no language set opened
 * with "I do not know anything about your work yet."
 */
func TestTheGreetingFollowsTheLanguageItIsAskedIn(t *testing.T) {
	b := quietBrain(t)

	b.Cfg.Language = "en"
	if got := b.GreetInWordsIn(context.Background(), "bg").Text; !strings.Contains(got, "Още не знам нищо") {
		t.Errorf("asked in Bulgarian on an English install: %q", got)
	}

	// Every sentence of it, the introduction of a brain never introduced too.
	bulgarianOnly(t, "the whole greeting", b.GreetInWordsIn(context.Background(), "bg").Text)
	bulgarianOnly(t, "a new ability", firstExampleBG([]string{"how_fast_can_you_answer"}))

	b.Cfg.Language = "bg"
	if got := b.GreetInWordsIn(context.Background(), "en").Text; !strings.Contains(got, "I do not know anything") {
		t.Errorf("asked in English on a Bulgarian install: %q", got)
	}

	// Nothing asked and nothing set: the desktop's language.
	b.Cfg.Language = ""
	t.Setenv("LANGUAGE", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "bg_BG.UTF-8")

	if got := b.GreetInWordsIn(context.Background(), "").Text; !strings.Contains(got, "Още не знам нищо") {
		t.Errorf("no language set on a Bulgarian desktop: %q", got)
	}

	// A language set wins over the desktop's.
	b.Cfg.Language = "en"
	if got := b.GreetInWords(context.Background()).Text; !strings.Contains(got, "I do not know anything") {
		t.Errorf("English set on a Bulgarian desktop: %q", got)
	}
}

// One thing is one thing (review 15.12.2026: „Знам 1 неща“, "1 things").
func TestWhatItKnowsIsCountedInGoodGrammar(t *testing.T) {
	for _, c := range []struct {
		n    int
		bg   bool
		want string
	}{
		{1, true, "Знам едно нещо за работата ви."},
		{2, true, "Знам 2 неща за работата ви."},
		{1, false, "I know one thing about your work."},
		{1042, false, "I know 1042 things about your work."},
	} {
		if got := knowledgeWords(c.n, c.bg); !strings.HasPrefix(got, c.want) {
			t.Errorf("%d (bg %v): %q", c.n, c.bg, got)
		}
	}
}
