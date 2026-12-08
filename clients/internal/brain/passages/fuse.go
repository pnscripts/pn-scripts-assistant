package passages

import "sort"

/*
 * Fusing rankings: words and meaning.
 *
 * Words (Best) find the passage that uses the asker's words; meaning (an
 * embedder's vectors) finds the one that says the same thing in others. The
 * two scores are on scales that cannot be compared, so they are not added:
 * each passage gets, from every ranking it is in, weight / (FuseK + rank),
 * rank counted from 1, and the sums are ranked. That is reciprocal rank
 * fusion (Cormack, Clarke and Büttcher, SIGIR 2009), with their k = 60.
 *
 * Measured on the second Bulgarian set (testdata/bg2, 147 passages of 12
 * documents, 106 questions of which 65 share no word with their answer):
 * see the README there for the numbers that chose the weights.
 */

// FuseK is the k of reciprocal rank fusion: how little the very top of a
// ranking counts for more than the places just under it.
const FuseK = 60

// Ranking is one ordering of candidates (their indexes, best first) and how
// much it counts in a fusion.
type Ranking struct {
	Order  []int
	Weight float64
}

// Fuse is the candidates of every ranking, ordered by their fused score; a
// tie keeps the lower index first, so the same input gives the same order.
func Fuse(rankings ...Ranking) []int {
	score := map[int]float64{}

	for _, r := range rankings {
		for rank, i := range r.Order {
			score[i] += r.Weight / (FuseK + float64(rank+1))
		}
	}

	out := make([]int, 0, len(score))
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

// Interleave takes from each ranking in turn, the first ranking first, each
// candidate once, until all are spent.
func Interleave(rankings ...[]int) []int {
	seen := map[int]bool{}

	var out []int

	for at := 0; ; at++ {
		left := false

		for _, r := range rankings {
			if at >= len(r) {
				continue
			}

			left = true

			if !seen[r[at]] {
				seen[r[at]] = true
				out = append(out, r[at])
			}
		}

		if !left {
			return out
		}
	}
}
