package passages

import (
	"math"
	"sort"
	"strings"
)

// BM25's two numbers, as Lucene sets them: how soon a word repeated in a
// passage stops counting for more (k1), and how much a long passage is held
// back for being long (b).
const (
	k1 = 1.2
	b  = 0.75
)

/*
 * Best is the passages that answer a question best, most first, at most most
 * of them. A passage that shares no word with the question is never offered,
 * so an empty answer means the words are not in the document.
 */
func Best(all []Passage, question string, most int) []Hit {
	return rank(all, question, most, Stem)
}

func rank(all []Passage, question string, most int, stem func(string) string) []Hit {
	asked := map[string]bool{}

	for _, t := range termsWith(question, stem) {
		asked[t] = true
	}

	if len(asked) == 0 || len(all) == 0 || most <= 0 {
		return nil
	}

	counts := make([]map[string]int, len(all))
	lengths := make([]int, len(all))
	holding := map[string]int{}
	total := 0

	for i, p := range all {
		terms := termsWith(p.Text, stem)
		counts[i] = map[string]int{}

		for _, t := range terms {
			if asked[t] {
				counts[i][t]++
			}
		}

		for t := range counts[i] {
			holding[t]++
		}

		lengths[i] = len(terms)
		total += len(terms)
	}

	average := float64(total) / float64(len(all))
	if average == 0 {
		return nil
	}

	n := float64(len(all))

	var hits []Hit

	for i, p := range all {
		var score float64

		for t, f := range counts[i] {
			df := float64(holding[t])
			idf := math.Log(1 + (n-df+0.5)/(df+0.5))
			tf := float64(f)

			score += idf * tf * (k1 + 1) / (tf + k1*(1-b+b*float64(lengths[i])/average))
		}

		if score > 0 {
			hits = append(hits, Hit{Passage: p, Score: score})
		}
	}

	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })

	if len(hits) > most {
		hits = hits[:most]
	}

	return hits
}

/*
 * Focus is the sentence of a passage that shares the most words with a
 * question, as one line: what the list of sources shows for the passage, so
 * it says why the passage was chosen rather than how it happens to begin.
 * Empty when no sentence shares a word.
 */
func Focus(text, question string) string {
	asked := map[string]bool{}

	for _, t := range Terms(question) {
		asked[t] = true
	}

	best, most := "", 0

	for _, paragraph := range strings.Split(text, "\n\n") {
		joined := strings.Join(strings.Fields(paragraph), " ")

		for _, sentence := range sentences(joined) {
			shared := map[string]bool{}

			for _, t := range Terms(sentence) {
				if asked[t] {
					shared[t] = true
				}
			}

			if len(shared) > most {
				best, most = sentence, len(shared)
			}
		}
	}

	return best
}

// sentences cuts one line of text at the ends of its sentences.
func sentences(line string) []string {
	var out []string

	last := 0

	for _, at := range sentenceEnd.FindAllStringIndex(line, -1) {
		out = append(out, strings.TrimSpace(line[last:at[1]]))
		last = at[1]
	}

	if rest := strings.TrimSpace(line[last:]); rest != "" {
		out = append(out, rest)
	}

	return out
}
