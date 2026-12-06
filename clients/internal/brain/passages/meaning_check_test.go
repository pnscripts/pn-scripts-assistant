package passages

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

/*
 * The Bulgarian retrieval check, by meaning, for choosing the model that will
 * embed passages in a stored index.
 *
 * Run by hand against an Ollama on this machine, never in a normal test run
 * (it embeds every passage, seconds each on a processor):
 *
 *	PN_BG_CHECK_OLLAMA=<address of Ollama> PN_BG_CHECK_MODEL=nomic-embed-text \
 *	  go test ./internal/brain/passages/ -run Meaning -v -timeout 30m
 *
 * It says, for the same thirty questions and passages as the words check, how
 * many find their passage first and in the first three by meaning alone, by
 * words alone, and by both fused with reciprocal rank fusion (Cormack, Clarke
 * and Büttcher, SIGIR 2009, k = 60).
 */
func TestTheBulgarianMeaningCheck(t *testing.T) {
	address := os.Getenv("PN_BG_CHECK_OLLAMA")
	model := os.Getenv("PN_BG_CHECK_MODEL")

	if address == "" || model == "" {
		t.Skip("set PN_BG_CHECK_OLLAMA and PN_BG_CHECK_MODEL to run the meaning check")
	}

	all, questions := bgCheck(t)

	texts := make([]string, len(all))
	for i, p := range all {
		texts[i] = p.Text
	}

	started := time.Now()

	vectors := embed(t, address, model, texts)

	t.Logf("%s: %d passages embedded in %s", model, len(all), time.Since(started).Round(time.Second))

	plain := make([]Passage, len(all))

	for i, p := range all {
		plain[i] = p.Passage
		plain[i].N = i + 1
	}

	right := func(i int, q question) bool {
		return all[i].doc == q.Doc && strings.Contains(all[i].Text, q.Has)
	}

	var meaning, words, fused [2]int

	tally := func(into *[2]int, order []int, q question) {
		for rank, i := range order {
			if rank >= 3 {
				break
			}

			if right(i, q) {
				if rank == 0 {
					into[0]++
				}

				into[1]++

				break
			}
		}
	}

	for _, q := range questions {
		asked := embed(t, address, model, []string{q.Q})[0]

		byMeaning := make([]int, len(all))
		for i := range byMeaning {
			byMeaning[i] = i
		}

		sort.SliceStable(byMeaning, func(a, b int) bool {
			return cosine(asked, vectors[byMeaning[a]]) > cosine(asked, vectors[byMeaning[b]])
		})

		var byWords []int
		for _, h := range Best(plain, q.Q, len(plain)) {
			byWords = append(byWords, h.N-1)
		}

		tally(&meaning, byMeaning, q)
		tally(&words, byWords, q)
		tally(&fused, rrf(byMeaning, byWords), q)
	}

	n := len(questions)

	t.Logf("by meaning: %d of %d first, %d in three", meaning[0], n, meaning[1])
	t.Logf("by words:   %d of %d first, %d in three", words[0], n, words[1])
	t.Logf("fused:      %d of %d first, %d in three", fused[0], n, fused[1])
}

// rrf fuses rankings: each item scores the sum of 1/(60 + rank) over the
// rankings it is in, rank counted from 1.
func rrf(rankings ...[]int) []int {
	score := map[int]float64{}

	for _, r := range rankings {
		for rank, i := range r {
			score[i] += 1 / (60 + float64(rank+1))
		}
	}

	var out []int
	for i := range score {
		out = append(out, i)
	}

	sort.Slice(out, func(a, b int) bool {
		if score[out[a]] != score[out[b]] {
			return score[out[a]] > score[out[b]]
		}

		return out[a] < out[b]
	})

	return out
}

func embed(t *testing.T, address, model string, texts []string) [][]float64 {
	t.Helper()

	body, _ := json.Marshal(map[string]any{"model": model, "input": texts})

	client := http.Client{Timeout: 20 * time.Minute}

	resp, err := client.Post(strings.TrimRight(address, "/")+"/api/embed", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	var got struct {
		Embeddings [][]float64 `json:"embeddings"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil || len(got.Embeddings) != len(texts) {
		t.Fatalf("%s answered %d embeddings for %d texts: %v", model, len(got.Embeddings), len(texts), err)
	}

	return got.Embeddings
}

func cosine(a, b []float64) float64 {
	var dot, na, nb float64

	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}

	return dot / (math.Sqrt(na)*math.Sqrt(nb) + 1e-12)
}
