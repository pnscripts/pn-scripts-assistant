package passages

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

/*
 * The second Bulgarian set (testdata/bg2): many documents of many kinds and
 * questions of two sorts, those written with the document's own words and
 * those REWORDED, which share no word with the passage that answers them once
 * both are brought to their terms (Terms: small words dropped, stems). The
 * first sort is what words find; the second is what only meaning can, and it
 * is the honest test of whether an embedder earns its place beside the words.
 *
 * This test holds the set to what its README says it is, so a question that
 * claims to be reworded and is not, or one whose answer moved to another
 * passage when a document was edited, is caught here and not in a number.
 */

type bg2Question struct {
	Q        string `json:"q"`
	Doc      string `json:"doc"`
	Has      string `json:"has"`
	Reworded bool   `json:"reworded"`
}

func bg2Set(t *testing.T) ([]located, []bg2Question) {
	t.Helper()

	dir := filepath.Join("testdata", "bg2")

	docs, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}

	sort.Strings(docs)

	var all []located

	for _, path := range docs {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		for _, p := range Split(string(body)) {
			all = append(all, located{Passage: p, doc: filepath.Base(path)})
		}
	}

	files, err := filepath.Glob(filepath.Join(dir, "queries*.json"))
	if err != nil {
		t.Fatal(err)
	}

	sort.Strings(files)

	var qs []bg2Question

	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}

		var part []bg2Question
		if err := json.Unmarshal(raw, &part); err != nil {
			t.Fatalf("%s: %v", f, err)
		}

		qs = append(qs, part...)
	}

	return all, qs
}

// answering is the index of the one passage of q's document that holds q.Has,
// or -1 with the reason when there is none or more than one.
func answering(all []located, q bg2Question) (int, string) {
	found := -1

	for i, p := range all {
		if p.doc != q.Doc || !strings.Contains(p.Text, q.Has) {
			continue
		}

		if found >= 0 {
			return -1, "more than one passage holds it"
		}

		found = i
	}

	if found < 0 {
		return -1, "no passage of the document holds it"
	}

	return found, ""
}

func shared(a, b string) []string {
	in := map[string]bool{}

	for _, t := range Terms(b) {
		in[t] = true
	}

	seen := map[string]bool{}

	var out []string

	for _, t := range Terms(a) {
		if in[t] && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}

	return out
}

// Every question points at exactly one passage, a reworded one shares no
// term with it and a worded one shares at least one, and no question is
// asked twice.
func TestBg2EveryQuestionIsWhatItSays(t *testing.T) {
	all, qs := bg2Set(t)

	asked := map[string]bool{}

	for _, q := range qs {
		if asked[q.Q] {
			t.Errorf("asked twice: %q", q.Q)
		}

		asked[q.Q] = true

		i, why := answering(all, q)
		if i < 0 {
			t.Errorf("%s %q: %q: %s", q.Doc, q.Q, q.Has, why)

			continue
		}

		common := shared(q.Q, all[i].Text)

		if q.Reworded && len(common) > 0 {
			t.Errorf("%s %q is marked reworded but shares %v with its passage", q.Doc, q.Q, common)
		}

		if !q.Reworded && len(common) == 0 {
			t.Errorf("%s %q shares no word with its passage: mark it reworded", q.Doc, q.Q)
		}
	}
}

// The set is as large as its README says: at least 12 documents, 120
// passages and 80 questions, at least half of them reworded.
func TestBg2IsLargeEnough(t *testing.T) {
	all, qs := bg2Set(t)

	docs := map[string]int{}
	for _, p := range all {
		docs[p.doc]++
	}

	reworded := 0

	for _, q := range qs {
		if q.Reworded {
			reworded++
		}

		if _, ok := docs[q.Doc]; !ok {
			t.Errorf("%q asks about %s, which is not in the set", q.Q, q.Doc)
		}
	}

	t.Logf("bg2: %d documents, %d passages, %d questions, %d reworded", len(docs), len(all), len(qs), reworded)

	if len(docs) < 12 || len(all) < 120 || len(qs) < 80 || reworded*2 < len(qs) {
		t.Errorf("bg2 has %d documents, %d passages, %d questions (%d reworded); wants 12, 120, 80, half",
			len(docs), len(all), len(qs), reworded)
	}

	for doc, n := range docs {
		if n < 8 {
			t.Errorf("%s has only %d passages", doc, n)
		}
	}
}
