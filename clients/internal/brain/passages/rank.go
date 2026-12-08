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
	return corpusWith(all, stem).Best(question, most)
}

/*
 * Corpus is passages with their words already counted, for asking many
 * questions of the same passages: a stored index of every learned document
 * is asked every question, and counting the words of thousands of passages
 * again for each would cost more than the answer.
 */
type Corpus struct {
	all []Passage

	// postings are, for each term, the passages holding it and how often:
	// a search reads only the lists of the words it asks, and memory grows
	// with the words of the text, not with a table per passage.
	postings map[string][]posting
	lengths  []int32
	average  float64
	stem     func(string) string
}

type posting struct {
	at    int32
	times int32
}

// NewCorpus counts the words of every passage once.
func NewCorpus(all []Passage) *Corpus {
	return corpusWith(all, Stem)
}

func corpusWith(all []Passage, stem func(string) string) *Corpus {
	c := &Corpus{
		all:      all,
		postings: map[string][]posting{},
		lengths:  make([]int32, len(all)),
		stem:     stem,
	}

	total := 0

	for i, p := range all {
		terms := termsWith(p.Text, stem)
		counts := map[string]int32{}

		for _, t := range terms {
			counts[t]++
		}

		for t, n := range counts {
			c.postings[t] = append(c.postings[t], posting{at: int32(i), times: n})
		}

		c.lengths[i] = int32(len(terms))
		total += len(terms)
	}

	if len(all) > 0 {
		c.average = float64(total) / float64(len(all))
	}

	return c
}

// Len is how many passages the corpus holds.
func (c *Corpus) Len() int { return len(c.all) }

/*
 * Best is the passages that answer a question best, most first, at most most
 * of them; see the function Best.
 */
func (c *Corpus) Best(question string, most int) []Hit {
	var hits []Hit

	for _, i := range c.BestIndexes(question, most) {
		hits = append(hits, Hit{Passage: c.all[i.At], Score: i.Score})
	}

	return hits
}

// Scored is a passage of a corpus by its place in it, and its score.
type Scored struct {
	At    int
	Score float64
}

// BestIndexes is Best by place in the corpus.
func (c *Corpus) BestIndexes(question string, most int) []Scored {
	asked := map[string]bool{}

	for _, t := range termsWith(question, c.stem) {
		asked[t] = true
	}

	if len(asked) == 0 || len(c.all) == 0 || most <= 0 || c.average == 0 {
		return nil
	}

	n := float64(len(c.all))
	score := map[int32]float64{}

	for t := range asked {
		list := c.postings[t]
		if len(list) == 0 {
			continue
		}

		df := float64(len(list))
		idf := math.Log(1 + (n-df+0.5)/(df+0.5))

		for _, p := range list {
			tf := float64(p.times)
			score[p.at] += idf * tf * (k1 + 1) / (tf + k1*(1-b+b*float64(c.lengths[p.at])/c.average))
		}
	}

	hits := make([]Scored, 0, len(score))

	for at, s := range score {
		if s > 0 {
			hits = append(hits, Scored{At: int(at), Score: s})
		}
	}

	// Best first; a tie keeps the order of the passages, as it always did.
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}

		return hits[i].At < hits[j].At
	})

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
