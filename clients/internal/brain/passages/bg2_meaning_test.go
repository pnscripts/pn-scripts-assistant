package passages

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

/*
 * The meaning check on the second Bulgarian set, by hand, like the first:
 *
 *	PN_BG_CHECK_OLLAMA=<address of Ollama> PN_BG_CHECK_MODEL=bge-m3 \
 *	PN_BG_CHECK_CACHE=<a file outside the repo> \
 *	  go test ./internal/brain/passages/ -run Bg2Meaning -v -timeout 30m
 *
 * All 147 passages of the 12 documents are searched together for every
 * question, as the stored index searches every learned document. Each way of
 * ranking is reported for all questions, for those asked with the document's
 * words and for the reworded ones: first, in the first three, and the mean
 * reciprocal rank. The cache keeps each vector under its model and text, so
 * weighing the fusion again costs nothing.
 */
func TestTheBg2MeaningCheck(t *testing.T) {
	address := os.Getenv("PN_BG_CHECK_OLLAMA")
	model := os.Getenv("PN_BG_CHECK_MODEL")

	if address == "" || model == "" {
		t.Skip("set PN_BG_CHECK_OLLAMA and PN_BG_CHECK_MODEL to run the meaning check")
	}

	all, questions := bg2Set(t)

	cache := vectorCache{path: os.Getenv("PN_BG_CHECK_CACHE"), model: model, have: map[string][]float64{}}
	cache.load(t)

	texts := make([]string, len(all))
	for i, p := range all {
		texts[i] = p.Text
	}

	started := time.Now()
	vectors := cache.vectors(t, address, texts)
	t.Logf("%s: %d passages in %s", model, len(all), time.Since(started).Round(time.Millisecond))

	asked := make([]string, len(questions))
	for i, q := range questions {
		asked[i] = q.Q
	}

	started = time.Now()
	queries := cache.vectors(t, address, asked)
	t.Logf("%s: %d questions in %s", model, len(questions), time.Since(started).Round(time.Millisecond))

	// Questions none of the documents answers: how close the best passage
	// still comes, beside how close the right one comes, is what a floor
	// for offering passages unasked can be set from.
	offTopic := []string{
		"Каква е столицата на Франция?",
		"Как се прави баница със сирене?",
		"Кой спечели световното първенство по футбол?",
		"Колко е висок връх Мусала?",
		"Какво време ще е утре?",
		"Препоръчай ми хубав филм за вечерта.",
		"Как да науча детето да кара колело?",
		"Колко калории има една ябълка?",
		"Кога цъфтят черешите?",
		"Защо небето е синьо?",
		"Как се казва най-дългата река в Европа?",
		"Как да подредя гардероба си?",
	}

	off := cache.vectors(t, address, offTopic)

	cache.save(t)

	bestCos := func(q []float64) float64 {
		top := -2.0
		for _, v := range vectors {
			top = max(top, cosine(q, v))
		}

		return top
	}

	var right, wrong, none []float64

	for qi, q := range questions {
		want, _ := answering(all, q)
		top := bestCos(queries[qi])

		if cosine(queries[qi], vectors[want]) >= top {
			right = append(right, top)
		} else {
			wrong = append(wrong, top)
		}
	}

	for _, q := range off {
		none = append(none, bestCos(q))
	}

	t.Logf("best cosine when it is the answer: %s", spread(right))
	t.Logf("best cosine when it is not:        %s", spread(wrong))
	t.Logf("best cosine, no answer in the set: %s", spread(none))

	plain := make([]Passage, len(all))
	for i, p := range all {
		plain[i] = p.Passage
		plain[i].N = i + 1
	}

	type way struct {
		name  string
		order func(qi int) []int
	}

	byWords := func(qi int) []int {
		var out []int
		for _, h := range Best(plain, questions[qi].Q, len(plain)) {
			out = append(out, h.N-1)
		}

		return out
	}

	byMeaning := func(qi int) []int {
		out := make([]int, len(all))
		for i := range out {
			out[i] = i
		}

		sort.SliceStable(out, func(a, b int) bool {
			return cosine(queries[qi], vectors[out[a]]) > cosine(queries[qi], vectors[out[b]])
		})

		return out
	}

	fused := func(words, meaning float64) func(int) []int {
		return func(qi int) []int {
			return Fuse(Ranking{Order: byWords(qi), Weight: words}, Ranking{Order: byMeaning(qi), Weight: meaning})
		}
	}

	// relative scores: each side scaled to [0, 1] for the question (the
	// best of words 1, a passage sharing no word 0; meaning from its lowest
	// to its highest cosine), then mixed.
	relative := func(meaningShare float64) func(int) []int {
		return func(qi int) []int {
			words := map[int]float64{}
			top := 0.0

			for _, h := range Best(plain, questions[qi].Q, len(plain)) {
				words[h.N-1] = h.Score
				top = max(top, h.Score)
			}

			cos := make([]float64, len(all))
			lo, hi := 2.0, -2.0

			for i := range all {
				cos[i] = cosine(queries[qi], vectors[i])
				lo, hi = min(lo, cos[i]), max(hi, cos[i])
			}

			score := make([]float64, len(all))
			order := make([]int, len(all))

			for i := range all {
				order[i] = i

				if hi > lo {
					score[i] = meaningShare * (cos[i] - lo) / (hi - lo)
				}

				if top > 0 {
					score[i] += (1 - meaningShare) * words[i] / top
				}
			}

			sort.SliceStable(order, func(a, b int) bool { return score[order[a]] > score[order[b]] })

			return order
		}
	}

	// words first only when they are sure: the best passage by words shares
	// at least two different terms with the question; otherwise meaning.
	wordsWhenSure := func(qi int) []int {
		w := byWords(qi)
		if len(w) > 0 && len(shared(questions[qi].Q, all[w[0]].Text)) >= 2 {
			return Fuse(Ranking{Order: w, Weight: 1}, Ranking{Order: byMeaning(qi), Weight: 1})
		}

		return byMeaning(qi)
	}

	// RRF over the meaning ranking and only the top few of words.
	topWords := func(n int) func(int) []int {
		return func(qi int) []int {
			w := byWords(qi)
			if len(w) > n {
				w = w[:n]
			}

			return Fuse(Ranking{Order: w, Weight: 1}, Ranking{Order: byMeaning(qi), Weight: 1})
		}
	}

	// meaning and words in turn, meaning first, each passage once.
	inTurn := func(qi int) []int {
		return Interleave(byMeaning(qi), byWords(qi))
	}

	inTurnSure := func(qi int) []int {
		w := byWords(qi)
		if len(w) > 0 && len(shared(questions[qi].Q, all[w[0]].Text)) >= 2 {
			return Interleave(w, byMeaning(qi))
		}

		return Interleave(byMeaning(qi), w)
	}

	ways := []way{
		{"in turn: meaning, words, meaning", inTurn},
		{"in turn, words first when sure", inTurnSure},
		{"relative 0.5", relative(0.5)},
		{"relative 0.6", relative(0.6)},
		{"relative 0.7", relative(0.7)},
		{"relative 0.8", relative(0.8)},
		{"relative 0.85", relative(0.85)},
		{"relative 0.9", relative(0.9)},
		{"relative 0.95", relative(0.95)},
		{"words when sure, else meaning", wordsWhenSure},
		{"RRF meaning + words top 3", topWords(3)},
		{"RRF meaning + words top 1", topWords(1)},
		{"words (BM25)", byWords},
		{"meaning (" + model + ")", byMeaning},
		{"fused RRF 1:1", fused(1, 1)},
		{"fused RRF words 2 : meaning 1", fused(2, 1)},
		{"fused RRF words 1 : meaning 2", fused(1, 2)},
		{"fused RRF words 1 : meaning 3", fused(1, 3)},
	}

	for _, w := range ways {
		var groups [3]tallies // all, worded, reworded

		for qi, q := range questions {
			want, _ := answering(all, q)
			rank := rankOf(w.order(qi), want)

			groups[0].add(rank)
			if q.Reworded {
				groups[2].add(rank)
			} else {
				groups[1].add(rank)
			}
		}

		t.Logf("%-34s all %s | worded %s | reworded %s", w.name, groups[0], groups[1], groups[2])
	}
}

// rankOf is where want is in order, from 1, or 0 when it is not there.
func rankOf(order []int, want int) int {
	for i, c := range order {
		if c == want {
			return i + 1
		}
	}

	return 0
}

type tallies struct {
	n, first, three, five int
	reciprocal            float64
}

func (t *tallies) add(rank int) {
	t.n++

	if rank == 1 {
		t.first++
	}

	if rank >= 1 && rank <= 3 {
		t.three++
	}

	if rank >= 1 && rank <= 5 {
		t.five++
	}

	if rank > 0 {
		t.reciprocal += 1 / float64(rank)
	}
}

func (t tallies) String() string {
	if t.n == 0 {
		return "none"
	}

	return fmt.Sprintf("%3d/%3d first, %3d in 3, %3d in 5, MRR %.3f", t.first, t.n, t.three, t.five, t.reciprocal/float64(t.n))
}

// vectorCache keeps vectors of one model by the hash of their text.
type vectorCache struct {
	path, model string
	have        map[string][]float64
}

func (c *vectorCache) key(text string) string {
	sum := sha256.Sum256([]byte(c.model + "\x00" + text))

	return hex.EncodeToString(sum[:])
}

func (c *vectorCache) load(t *testing.T) {
	if c.path == "" {
		return
	}

	raw, err := os.ReadFile(c.path)
	if err != nil {
		return
	}

	if err := json.Unmarshal(raw, &c.have); err != nil {
		t.Fatalf("%s: %v", c.path, err)
	}
}

func (c *vectorCache) save(t *testing.T) {
	if c.path == "" || strings.Contains(c.path, "testdata") {
		return
	}

	raw, _ := json.Marshal(c.have)
	if err := os.WriteFile(c.path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (c *vectorCache) vectors(t *testing.T, address string, texts []string) [][]float64 {
	var missing []string

	for _, s := range texts {
		if _, ok := c.have[c.key(s)]; !ok {
			missing = append(missing, s)
		}
	}

	// A few at a time: one long call is one long wait for any question.
	for start := 0; start < len(missing); start += 16 {
		end := min(start+16, len(missing))

		got := embed(t, address, c.model, missing[start:end])
		for i, v := range got {
			c.have[c.key(missing[start+i])] = v
		}
	}

	out := make([][]float64, len(texts))
	for i, s := range texts {
		out[i] = c.have[c.key(s)]
	}

	return out
}

// spread is the least, the quartiles and the most of xs.
func spread(xs []float64) string {
	if len(xs) == 0 {
		return "none"
	}

	s := append([]float64(nil), xs...)
	sort.Float64s(s)

	at := func(f float64) float64 { return s[int(f*float64(len(s)-1))] }

	return fmt.Sprintf("n %d, least %.3f, quarter %.3f, half %.3f, three quarters %.3f, most %.3f",
		len(s), s[0], at(0.25), at(0.5), at(0.75), s[len(s)-1])
}
