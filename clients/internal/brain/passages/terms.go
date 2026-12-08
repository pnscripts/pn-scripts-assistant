package passages

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

/*
 * Terms are the words of a text as they are matched: lower case, without the
 * small words every sentence has, and each brought to its stem.
 *
 * Numbers and codes are kept whole ("450", "e10", "2026"), because in a
 * contract or a manual they are what people look for most: the sum, the
 * error code, the article. A word of one letter is dropped unless it is a
 * digit.
 */
func Terms(text string) []string {
	return termsWith(text, Stem)
}

func termsWith(text string, stem func(string) string) []string {
	var out []string

	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if small[word] {
			continue
		}

		if utf8.RuneCountInString(word) == 1 && !unicode.IsDigit([]rune(word)[0]) {
			continue
		}

		out = append(out, stem(word))
	}

	return out
}

// small are the words that say nothing about what a passage is about: in a
// question they are the asking ("какво", "колко", "how"), in a passage the
// joints between the words that matter. Our own short list; a longer one
// starts dropping words people search for ("срок", "цена").
var small = func() map[string]bool {
	m := map[string]bool{}

	for _, w := range strings.Fields(`
		а аз ако али без би бе беше бил била били било бъде бъдат в вас във
		вие все всеки всяка всички всичко вече всъщност да до докато е за
		защо и или им има ги го и й как каква какво какъв какви като
		кога когато кой коя кое кои който която което които колко към ли
		ме ми мога може можем му на над нас не ни но някой нещо ние о
		от още по под при през преди с са сам само се си след сме със
		също съм сте т та така там те тези ти то това този той тук тя
		у че ще я

		a an and are as at be by can could do does for from had has have
		how i if in is it its me my of on or our should so that the their
		them there these they this to was we were what when where which
		who why will with would you your`) {
		m[w] = true
	}

	return m
}()

// Stem brings the forms of a word together: Bulgarian by Savoy's light
// stemmer, English (any Latin word) by Harman's S stemmer. A word mixing
// letters and digits, or in any other script, is kept as written.
func Stem(word string) string {
	r := []rune(word)

	if len(r) == 0 {
		return word
	}

	switch {
	case allIn(r, unicode.Cyrillic):
		return string(stemBulgarian(r))

	case allIn(r, unicode.Latin):
		return stemEnglish(word)
	}

	return word
}

func allIn(r []rune, script *unicode.RangeTable) bool {
	for _, c := range r {
		if !unicode.Is(script, c) {
			return false
		}
	}

	return true
}

/*
 * stemBulgarian is the light stemmer of Jacques Savoy, "Searching Strategies
 * for the Bulgarian Language" (Information Retrieval 10, 2007), in the order
 * Apache Lucene's BulgarianStemmer applies its rules: the definite article,
 * then the plural, then a final vowel, then two vowel changes.
 *
 * Four changes, each for words contracts, invoices and manuals are full of,
 * each held by TestBulgarianFormsShareAStem:
 *
 *   - The article "-ия" is not taken off. It is far more often the ending of
 *     a word than an article, and taking it off parts "компания" from
 *     "компанията" and "компании", and "предизвестие" from "предизвестия".
 *     Left on, the final vowel rule takes the "я".
 *   - The article "-та" is taken off only after "а" or "я", where it is the
 *     feminine article ("цената", "сметката"). After anything else the "а"
 *     is the short article of a word ending in "т" ("договора" is fine, but
 *     "документа", "депозита", "ремонта", "отчета" lost their "т", and
 *     "депозита" became "депог").
 *   - The plural "-та" is not taken off, for the same words.
 *   - The vowel change "е" to "я" before a final "и" is not made. It joins
 *     a few adjectives ("големи" and "голям") and parts a great many nouns:
 *     "наематели", "потребители", "отчети" became "наематял", "потребитял",
 *     "отчят".
 *
 * Words it still parts: those adjectives, a masculine word ending in "ат"
 * with its short article ("резултата"), and short plurals ("цени").
 */
func stemBulgarian(r []rune) []rune {
	n := len(r)

	if n < 4 {
		return r
	}

	if n > 5 && endsWith(r, n, "ища") {
		return r[:n-3]
	}

	n = withoutArticle(r, n)
	n = withoutPlural(r, n)

	if n > 3 {
		if r[n-1] == 'я' {
			n--
		}

		if r[n-1] == 'а' || r[n-1] == 'о' || r[n-1] == 'е' {
			n--
		}
	}

	if n > 4 && endsWith(r, n, "ен") {
		r[n-2] = 'н'
		n--
	}

	if n > 5 && r[n-2] == 'ъ' {
		r[n-2] = r[n-1]
		n--
	}

	return r[:n]
}

func withoutArticle(r []rune, n int) int {
	if n > 6 && endsWith(r, n, "ият") {
		return n - 3
	}

	if n > 5 {
		for _, a := range []string{"ът", "то", "те"} {
			if endsWith(r, n, a) {
				return n - 2
			}
		}

		if endsWith(r, n, "та") && (r[n-3] == 'а' || r[n-3] == 'я') {
			return n - 2
		}
	}

	if n > 4 && endsWith(r, n, "ят") {
		return n - 2
	}

	return n
}

func withoutPlural(r []rune, n int) int {
	if n > 6 {
		switch {
		case endsWith(r, n, "овци"):
			return n - 3

		case endsWith(r, n, "ове"):
			return n - 3

		case endsWith(r, n, "еве"):
			r[n-3] = 'й'

			return n - 2
		}
	}

	if n > 5 {
		switch {
		case endsWith(r, n, "ища"):
			return n - 3

		case endsWith(r, n, "ци"):
			r[n-2] = 'к'

			return n - 1

		case endsWith(r, n, "зи"):
			r[n-2] = 'г'

			return n - 1

		}
	}

	if n > 4 {
		switch {
		case endsWith(r, n, "си"):
			r[n-2] = 'х'

			return n - 1

		case endsWith(r, n, "и"):
			return n - 1
		}
	}

	return n
}

func endsWith(r []rune, n int, suffix string) bool {
	s := []rune(suffix)

	if n < len(s) {
		return false
	}

	for i := range s {
		if r[n-len(s)+i] != s[i] {
			return false
		}
	}

	return true
}

/*
 * stemEnglish is Harman's S stemmer ("How effective is suffixing?", JASIS 42,
 * 1991): plurals meet their singular and nothing else changes, which is as far
 * as stemming English can go without making unrelated words meet.
 */
func stemEnglish(w string) string {
	if len(w) <= 3 {
		return w
	}

	switch {
	case strings.HasSuffix(w, "ies") && !strings.HasSuffix(w, "eies") && !strings.HasSuffix(w, "aies"):
		return w[:len(w)-3] + "y"

	case strings.HasSuffix(w, "es") && !strings.HasSuffix(w, "aes") && !strings.HasSuffix(w, "ees") && !strings.HasSuffix(w, "oes"):
		return w[:len(w)-1]

	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "us") && !strings.HasSuffix(w, "ss"):
		return w[:len(w)-1]
	}

	return w
}
