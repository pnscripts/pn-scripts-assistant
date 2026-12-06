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
	all     []Passage
	counts  []map[string]int
	lengths []int
	holding map[string]int
	average float64
	stem    func(string) string
}

// NewCorpus counts the words of every passage once.
func NewCorpus(all []Passage) *Corpus {
	return corpusWith(all, Stem)
}

func corpusWith(all []Passage, stem func(string) string) *Corpus {
	c := &Corpus{
		all:     all,
		counts:  make([]map[string]int, len(all)),
		lengths: make([]int, len(all)),
		holding: map[string]int{},
		stem:    stem,
	}

	total := 0

	for i, p := range all {
		terms := termsWith(p.Text, stem)
		c.counts[i] = map[string]int{}

		for _, t := range terms {
			c.counts[i][t]++
		}

		for t := range c.counts[i] {
			c.holding[t]++
		}

		c.lengths[i] = len(terms)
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
 * of them; see the function Best. Hit.N is the passage's own number, and
 * Order (BestIndexes) gives where each is in the corpus.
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

	var hits []Scored

	for i := range c.all {
		var score float64

		for t := range asked {
			f, ok := c.counts[i][t]
			if !ok {
				continue
			}

			df := float64(c.holding[t])
			idf := math.Log(1 + (n-df+0.5)/(df+0.5))
			tf := float64(f)

			score += idf * tf * (k1 + 1) / (tf + k1*(1-b+b*float64(c.lengths[i])/c.average))
		}

		if score > 0 {
			hits = append(hits, Scored{At: i, Score: score})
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
