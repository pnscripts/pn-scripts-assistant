package passages

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

/*
 * Focus is the sentence of a passage that shares the most words with a
 * question, as one line: what the list of sources shows for the passage, so
 * it says why the passage was chosen rather than how it happens to begin.
 * Empty when no sentence shares a word.
 *
 * A heading answers nothing by itself: its words count for each sentence
 * under it. "Term and notice" is what a question about the notice shares
 * the most words with, and the sixty days are in the sentence below it.
 */
func Focus(text, question string) string {
	said, best := focus(text, question)
	if best < 0 {
		return ""
	}

	return said[best].text
}

/*
 * Around is the part of a passage a model is shown for a question, as one
 * line of at most most characters: all of it when it fits, else the sentence
 * Focus names with as many whole sentences after it and before it as fit.
 * The sentence with the most words of the question is often the one beside
 * the answer ("The price is paid in two parts. The first, of 40 per cent…").
 */
func Around(text, question string, most int) string {
	whole := strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(whole) <= most {
		return whole
	}

	said, best := focus(text, question)
	if len(said) == 0 {
		return ""
	}

	best = max(best, 0)

	if utf8.RuneCountInString(said[best].text) > most {
		return within(said[best].text, question, most)
	}

	from, to := best, best+1
	size := utf8.RuneCountInString(said[best].text)

	fits := func(at int) bool {
		if at < 0 || at >= len(said) {
			return false
		}

		n := utf8.RuneCountInString(said[at].text) + 1
		if size+n > most {
			return false
		}

		size += n

		return true
	}

	for after, before := true, true; after || before; {
		if after = after && fits(to); after {
			to++
		}

		if before = before && fits(from-1); before {
			from--
		}
	}

	shown := make([]string, 0, to-from)
	for _, s := range said[from:to] {
		shown = append(shown, s.text)
	}

	return strings.Join(shown, " ")
}

// within is the part of a sentence, at most most characters of it in whole
// words, that has the most words of the question, with as much before them as
// after: a clause can be longer than what is shown, and end with its sum.
func within(sentence, question string, most int) string {
	asked := Terms(question)
	words := strings.Fields(sentence)
	has := make([][]int, len(words))

	for i, w := range words {
		for _, t := range Terms(w) {
			for n, want := range asked {
				if sameWord(want, t) {
					has[i] = append(has[i], n)
				}
			}
		}
	}

	seen := make([]int, len(asked))
	size, shared, to := 0, 0, 0

	type part struct{ from, to int }

	var best []part

	mostShared := -1

	for from := range words {
		for to < len(words) {
			n := utf8.RuneCountInString(words[to]) + 1
			if size+n > most+1 {
				break
			}

			for _, t := range has[to] {
				if seen[t]++; seen[t] == 1 {
					shared++
				}
			}

			size += n
			to++
		}

		if to > from && shared >= mostShared {
			if shared > mostShared {
				best, mostShared = nil, shared
			}

			best = append(best, part{from, to})
		}

		if to == from {
			// One word longer than all that is shown.
			to++

			continue
		}

		for _, t := range has[from] {
			if seen[t]--; seen[t] == 0 {
				shared--
			}
		}

		size -= utf8.RuneCountInString(words[from]) + 1
	}

	if len(best) == 0 {
		return string([]rune(sentence)[:most]) + "…"
	}

	p := best[0]
	if mostShared > 0 {
		p = best[len(best)/2]
	}

	shown := strings.Join(words[p.from:p.to], " ")

	if p.from > 0 {
		shown = "…" + shown
	}

	if p.to < len(words) {
		shown += "…"
	}

	return shown
}

// said is one sentence of a passage, or a heading, with the heading it is
// under.
type said struct {
	text, under string
	heading     bool
}

// focus is the sentences of a passage, and which of them shares the most
// words with the question; -1 when none shares any.
func focus(text, question string) ([]said, int) {
	asked := map[string]bool{}

	for _, t := range Terms(question) {
		asked[t] = true
	}

	var all []said

	under := ""

	for _, paragraph := range strings.Split(text, "\n\n") {
		joined := strings.Join(strings.Fields(paragraph), " ")
		if joined == "" {
			continue
		}

		if isHeading(joined) {
			under = joined
			all = append(all, said{text: joined, heading: true})

			continue
		}

		sentences := Sentences(joined)
		if utf8.RuneCountInString(joined) <= LongestHeading && isFormLine(joined) {
			sentences = []string{joined}
		}

		for _, sentence := range sentences {
			all = append(all, said{text: sentence, under: under})
		}
	}

	best, most := -1, 0

	for i, s := range all {
		// A heading with something under it speaks through that.
		if s.heading && i+1 < len(all) && !all[i+1].heading {
			continue
		}

		// With the heading first; of two that share as many, the one that
		// says more of them itself.
		if n := 100*shares(s.under+" "+s.text, asked) + shares(s.text, asked); n > most {
			best, most = i, n
		}
	}

	return all, best
}

// shares is how many of the words asked a text has. A word and a longer one
// that begins with it are one here ("guarantee", "guaranteed"): within a
// passage that was found already, the nearest sentence is what is looked for.
func shares(text string, asked map[string]bool) int {
	terms := Terms(text)
	n := 0

	for want := range asked {
		if slices.ContainsFunc(terms, func(t string) bool { return sameWord(want, t) }) {
			n++
		}
	}

	return n
}

// leastShared is how many letters two words must begin with alike.
const leastShared = 5

func sameWord(a, b string) bool {
	if a == b {
		return true
	}

	if len(a) > len(b) {
		a, b = b, a
	}

	return utf8.RuneCountInString(a) >= leastShared && strings.HasPrefix(b, a)
}

// LongestHeading is how many characters a heading has at most.
const LongestHeading = 80

// isHeading is whether a paragraph is a heading: short, not ended like a
// sentence or a line of a list, and not a line of a form.
func isHeading(paragraph string) bool {
	last, _ := utf8.DecodeLastRuneInString(paragraph)

	return utf8.RuneCountInString(paragraph) <= LongestHeading &&
		(unicode.IsLetter(last) || unicode.IsDigit(last)) && !isFormLine(paragraph)
}

// numbered is the name of a part of a document: "Article 4", "Annex B", "IV".
var numbered = regexp.MustCompile(`(?:^|\s)(?:\d[\d.]*|[IVXLC]+|\p{Lu})$`)

// sum is a value that begins with a number or has an amount of money in it:
// "36 months", "from 480 EUR", "лв. 480"; not "Payment under Article 7".
var sum = regexp.MustCompile(`(?i)^\d|(?:\p{Sc}|\b(?:eur|usd|gbp|chf|bgn)|(?:^|\s)(?:лв|евро))\.?\s*\d|\d\s*(?:\p{Sc}|(?:eur|usd|gbp|chf|bgn)\b|(?:лв|лева|евро)(?:\P{L}|$))`)

// isFormLine is whether a line says what something is ("Monthly rent: 480
// EUR", "Room 12: 480 EUR"), and not what the part under it is called
// ("Article 4: Warranty").
func isFormLine(line string) bool {
	name, value, ok := strings.Cut(line, ": ")

	return ok && value != "" && (sum.MatchString(value) || !numbered.MatchString(strings.TrimSpace(name)))
}

// numbering is what a full stop follows without ending a sentence: the
// number of a clause ("1.", "IV.", "а."), and the words a contract shortens.
var numbering = regexp.MustCompile(`(?i)(?:^|[\s(„"“«])(?:\d{1,3}(?:\.\d{1,3})*|[ivx]{1,5}|\p{L}|гр|ул|бул|чл|ал|бр|лв|тел|стр|вкл|инж|art|no|nos|mr|mrs|ms|dr|ltd|inc|co|st)\.$`)

// EndsSentence is whether a sentence ends where text does; it is given with
// its full stop. "1." and "чл." do not end one.
func EndsSentence(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}

	last, _ := utf8.DecodeLastRuneInString(text)

	return !unicode.IsLetter(last) && !unicode.IsDigit(last) && !numbering.MatchString(text)
}

// Sentences cuts one line of text at the ends of its sentences, and keeps
// the number of a clause with the clause.
func Sentences(line string) []string {
	var out []string

	for _, piece := range sentences(line) {
		if n := len(out); n > 0 && !EndsSentence(out[n-1]) {
			out[n-1] += " " + piece

			continue
		}

		out = append(out, piece)
	}

	return out
}
