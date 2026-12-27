package passages

import (
	"strings"
	"testing"
	"unicode/utf8"
)

const notice = "IV. СРОК И ПРЕДИЗВЕСТИЕ\n\nСрокът е две години. Договорът се прекратява с писмено предизвестие от 60 дни.\n\n" +
	"V. ДРУГИ\n\n1. „Липа“ ООД, гр. Русе, ул. Дунав 5, плаща наема. 2. Наемателят пази имота."

// A question about the term and the notice shares the most words with their
// heading, and the heading answers nothing (contracts measured 27.12.2026).
func TestAHeadingSpeaksThroughTheSentencesUnderIt(t *testing.T) {
	for ask, want := range map[string]string{
		"Какво е предизвестието?": "Договорът се прекратява с писмено предизвестие от 60 дни.",
		"Какво има в други?":      "1. „Липа“ ООД, гр. Русе, ул. Дунав 5, плаща наема.",
	} {
		if got := Focus(notice, ask); got != want {
			t.Errorf("%s focused on %q", ask, got)
		}
	}

	// With nothing under it, the heading is what there is.
	if got := Focus("Текст.\n\nVI. ПРЕДИЗВЕСТИЕ", "предизвестие"); got != "VI. ПРЕДИЗВЕСТИЕ" {
		t.Errorf("%q", got)
	}
}

// The number of a clause and a shortened word do not end a sentence.
func TestAClauseKeepsItsNumber(t *testing.T) {
	for line, want := range map[string]string{
		"1. „Липа“ ООД плаща. 2. Наемателят пази.": "1. „Липа“ ООД плаща.|2. Наемателят пази.",
		"Срокът е до 5 май 2028 г. включително.":   "Срокът е до 5 май 2028 г. включително.",
		"Съгласно чл. 5, ал. 2. от закона. Край.":  "Съгласно чл. 5, ал. 2. от закона.|Край.",
		"See art. 5. of the lease. It ends.":       "See art. 5. of the lease.|It ends.",
		"Paid in 2028. Then no more is due.":       "Paid in 2028.|Then no more is due.",
	} {
		if got := strings.Join(Sentences(line), "|"); got != want {
			t.Errorf("%q\n is cut %q", line, got)
		}
	}
}

// Around is the whole passage when it fits, and else whole sentences about
// the one that matches, with the answer beside it.
func TestAroundShowsWhatStandsBesideTheMatch(t *testing.T) {
	filler := strings.Repeat("Страните пазят в тайна сведенията една за друга. ", 12)
	text := filler + "\n\nЦената се плаща на две части. Първата е 40 на сто при подписване. Остатъкът е след монтажа.\n\n" + filler

	got := Around(text, "Каква част от цената се плаща?", 200)
	if !strings.Contains(got, "Цената се плаща на две части. Първата е 40 на сто при подписване.") {
		t.Errorf("%q", got)
	}

	if n := utf8.RuneCountInString(got); n > 200 || n < 120 {
		t.Errorf("%d characters", n)
	}

	if strings.Contains(got, "\n") || !strings.HasSuffix(got, ".") {
		t.Errorf("not whole sentences on one line: %q", got)
	}

	if got := Around("Кратко.\n\nИ ясно.", "друго", 200); got != "Кратко. И ясно." {
		t.Errorf("%q", got)
	}

	// Nothing shares a word: how it begins. One sentence too long: cut.
	if got := Around(text, "трамвай", 60); got != "Страните пазят в тайна сведенията една за друга." {
		t.Errorf("%q", got)
	}

	if got := Around(strings.Repeat("дума ", 100), "дума", 20); utf8.RuneCountInString(got) != 21 || !strings.HasSuffix(got, "…") {
		t.Errorf("%q", got)
	}

	if got := Around("", "дума", 20); got != "" {
		t.Errorf("%q", got)
	}
}
