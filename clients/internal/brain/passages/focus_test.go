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

// "How long is the guarantee?" and "is guaranteed for 36 months" share the
// word, and the clause was left out of what the model was shown (qwen3:8b,
// 27.12.2026, the one answer of 28 it got wrong).
func TestAWordAndItsLongerFormAreOneHere(t *testing.T) {
	text := "The risk passes to the Customer with the record.\n\nThe furniture is guaranteed for 36 months from the day it is accepted."

	if got := Focus(text, "How long is the guarantee?"); !strings.Contains(got, "36 months") {
		t.Errorf("%q", got)
	}

	// Short words are not, or "car" would be "card".
	if got := Focus("A card is lost. The car is red.", "car"); got != "The car is red." {
		t.Errorf("%q", got)
	}
}

// A line of a form says something by itself, though it does not end like a
// sentence (second review of 2.0.8).
func TestALineOfAFormIsNotAHeading(t *testing.T) {
	text := "Monthly rent: 480 EUR\n\nThe tenant keeps the flat clean and pays for the water."

	if got := Focus(text, "What is the monthly rent?"); got != "Monthly rent: 480 EUR" {
		t.Errorf("%q", got)
	}

	if got := Focus("Наемодател: Иван Петров\n\nНаемът се плаща до пето число.", "Кой е наемодателят?"); got != "Наемодател: Иван Петров" {
		t.Errorf("%q", got)
	}

	if got := Focus("Room 12: 480 EUR\n\nThe key is given at the desk.", "How much is room 12?"); got != "Room 12: 480 EUR" {
		t.Errorf("%q", got)
	}

	for _, line := range []string{"Room 12: EUR 480", "Room 12: from 480 EUR", "Room 12: € 480", "Стая 12: лв. 480", "Стая 12: от 480 лв."} {
		if got := Focus(line+"\n\nThe key is given at the desk.", "How much is room 12, колко е стая 12?"); got != line {
			t.Errorf("%s: %q", line, got)
		}
	}

	// The name of a part still speaks through what is under it.
	for _, name := range []string{"Article 4: Warranty", "Annex B: Warranty", "Раздел IV: Гаранция",
		"Article 4: Warranty under Article 7", "Article 4: Warranty under ISO 9001", "Чл. 5: Гаранция по чл. 12"} {
		if got := Focus(name+"\n\nIt lasts 36 months.", "How long is the warranty, каква е гаранцията?"); got != "It lasts 36 months." {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A clause can be longer than what is shown, and end with its sum.
func TestALongSentenceIsShownWhereItAnswers(t *testing.T) {
	long := "The Contractor, " + strings.Repeat("having read and understood every annex, ", 18) +
		"for each day of delay pays a penalty of 150 EUR."

	got := Around(long+" It is signed twice.", "What is the penalty for a day of delay?", 600)
	if !strings.Contains(got, "penalty of 150 EUR") || utf8.RuneCountInString(got) > 602 || !strings.HasPrefix(got, "…") {
		t.Errorf("%d: %q", utf8.RuneCountInString(got), got)
	}

	// And from its beginning when nothing of the question is in it.
	if got := Around(long, "Кой?", 600); !strings.HasPrefix(got, "The Contractor") || utf8.RuneCountInString(got) > 602 {
		t.Errorf("%q", got)
	}
}
