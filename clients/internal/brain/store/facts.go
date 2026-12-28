package store

import (
	"database/sql"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"time"
)

// Fact is one thing the brain durably knows.
type Fact struct {
	ID         int64
	Category   string
	Content    string
	Embedding  []float32
	Dimensions int
	CreatedAt  time.Time
	UpdatedAt  time.Time

	// Source is where it came from, copied at promotion so a fact can still
	// say so after the lesson it came from has gone.
	Source string

	// Used is how many times this has been recalled into an answer, and when
	// last. What makes recall able to learn: a fact that keeps proving
	// relevant is more likely to be relevant again.
	Used     int
	LastUsed time.Time
}

// Scored pairs a fact with how well it matched a query.
type Scored struct {
	Fact

	// Score is how well it matches, which is what the floor is judged on.
	Score float64

	// Similarity is the same number kept under its own name, so the two parts
	// of the ranking stay tellable apart by anything showing its working.
	Similarity float64

	// Worth is the small bonus a fact has earned by proving useful before.
	// Never more than five hundredths — see worth.
	Worth float64
}

// AddFact stores a fact and returns its id.
func (d *DB) AddFact(category, content string, embedding []float32) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)

	var blob any
	var dims any

	if len(embedding) > 0 {
		blob = d.sealBlob(EncodeVector(embedding))
		dims = len(embedding)
	}

	res, err := d.sql().Exec(
		`INSERT INTO knowledge_facts (category, content, embedding, dimensions, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		category, d.seal(content), blob, dims, now, now,
	)
	if err != nil {
		return 0, fmt.Errorf("storing fact: %w", err)
	}

	return res.LastInsertId()
}

// CountFacts reports how many facts exist, embedded or not.
func (d *DB) CountFacts() (int, error) {
	var n int
	/*
	 * What it still believes, which is what every count of memory now means.
	 *
	 * This number goes into the system prompt — "you remember N things about
	 * Alex" — so counting things it has retired would have it telling the
	 * model, every turn, that it knows more than it does.
	 */
	err := d.sql().QueryRow(`
		SELECT COUNT(*) FROM knowledge_facts
		WHERE retired_at IS NULL AND superseded_by IS NULL`).Scan(&n)

	return n, err
}

// FactsByCategory reports the spread of what is known, for the interface.
func (d *DB) FactsByCategory() (map[string]int, error) {
	rows, err := d.sql().Query(`
		SELECT COALESCE(category, 'unknown'), COUNT(*)
		FROM knowledge_facts
		WHERE retired_at IS NULL AND superseded_by IS NULL
		GROUP BY 1 ORDER BY 2 DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]int{}

	for rows.Next() {
		var k string
		var n int

		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}

		out[k] = n
	}

	return out, rows.Err()
}

// loadEmbedded reads every fact that carries a usable vector.
//
// Rows whose dimensions differ from want are skipped rather than scored,
// because a vector from a different embedding model is not comparable to one
// from this model — the numbers would combine into a similarity that means
// nothing. Skipping is visible in the count; scoring would be silent nonsense.
func (d *DB) loadEmbedded(want int) ([]Fact, error) {
	/*
	 * Only what it still believes.
	 *
	 * A fact that has been replaced, or whose source no longer exists, is kept
	 * — "what did it used to think" is a real question and a bad replacement
	 * should be undoable — but it is not recalled. Left in, the June version of
	 * a document and the March version sat side by side, equally confident,
	 * and the answer depended on which happened to be worded more like the
	 * question.
	 */
	rows, err := d.sql().Query(`
		SELECT id, COALESCE(category, 'unknown'), content, embedding, COALESCE(dimensions, 0),
		       COALESCE(source,''), used_count, COALESCE(last_used,'')
		FROM knowledge_facts
		WHERE embedding IS NOT NULL AND superseded_by IS NULL AND retired_at IS NULL
		ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Fact

	for rows.Next() {
		var (
			f    Fact
			blob []byte
			used string
		)

		if err := rows.Scan(&f.ID, &f.Category, &f.Content, &blob, &f.Dimensions,
			&f.Source, &f.Used, &used); err != nil {
			return nil, err
		}

		f.LastUsed = atTime(used)

		if want > 0 && f.Dimensions != want {
			continue
		}

		v, err := DecodeVector(blob)
		if err != nil {
			continue
		}

		f.Embedding = v
		out = append(out, f)
	}

	return out, rows.Err()
}

// Search returns the facts most similar to the query vector, best first.
//
// This is a full scan and a sort. At the size a personal brain reaches — tens of
// thousands of facts at the very most — that is a few milliseconds and it is
// exact, where an approximate index would trade correctness for a speed nobody
// here would notice. If this ever holds hundreds of thousands of facts the scan
// is the thing to replace, and the signature will not have to change.
func (d *DB) Search(query []float32, limit int, minScore float64) ([]Scored, error) {
	if len(query) == 0 {
		return nil, nil
	}

	facts, err := d.loadEmbedded(len(query))
	if err != nil {
		return nil, err
	}

	scored := make([]Scored, 0, len(facts))

	for _, f := range facts {
		s := Cosine(query, f.Embedding)

		// The floor is about similarity, and stays about similarity. A fact
		// that is not relevant does not become relevant by having been useful
		// before.
		if s < minScore {
			continue
		}

		scored = append(scored, Scored{Fact: f, Score: s, Similarity: s, Worth: worth(f)})
	}

	sort.Slice(scored, func(i, j int) bool {
		return scored[i].Score+scored[i].Worth > scored[j].Score+scored[j].Worth
	})

	if limit > 0 && len(scored) > limit {
		scored = scored[:limit]
	}

	return scored, nil
}

// MapNode and MapLink describe the picture the interface draws.
type MapNode struct {
	ID       int64  `json:"id"`
	Category string `json:"category"`
	Label    string `json:"label"`

	// LabelBG is the label in Bulgarian, for a fact that is one of the
	// program's own sentences; Said is the whole fact it is made from, and From
	// that fact's source.
	LabelBG string `json:"label_bg,omitempty"`
	Said    string `json:"-"`
	From    string `json:"-"`
}

// Labelled is a fact as short as the map names it.
func Labelled(fact string) string { return truncate(fact, 60) }

type MapLink struct {
	Source   int64   `json:"source"`
	Target   int64   `json:"target"`
	Strength float64 `json:"strength"`
}

type MemoryMap struct {
	Nodes      []MapNode      `json:"nodes"`
	Links      []MapLink      `json:"links"`
	Total      int            `json:"total"`
	Categories map[string]int `json:"categories"`
}

// BuildMap turns the stored vectors into nodes and the links between them.
//
// The constants are what make it readable rather than a hairball: three
// neighbours per node, nothing weaker than 0.55 — below which everything is
// faintly like everything — and a ceiling on nodes, because this is redrawn
// every frame on a canvas.
func (d *DB) BuildMap() (MemoryMap, error) {
	const (
		linksPerNode  = 3
		minSimilarity = 0.55
		maxNodes      = 220
	)

	out := MemoryMap{Nodes: []MapNode{}, Links: []MapLink{}}

	total, err := d.CountFacts()
	if err != nil {
		return out, err
	}
	out.Total = total

	if out.Categories, err = d.FactsByCategory(); err != nil {
		return out, err
	}

	facts, err := d.loadEmbedded(0)
	if err != nil {
		return out, err
	}

	if len(facts) > maxNodes {
		facts = facts[:maxNodes]
	}

	for _, f := range facts {
		out.Nodes = append(out.Nodes, MapNode{
			ID:       f.ID,
			Category: f.Category,
			Label:    Labelled(f.Content),
			Said:     f.Content,
			From:     f.Source,
		})
	}

	// Each node keeps its strongest few neighbours. A link found from both ends
	// is one edge, so the pair is recorded once — drawing it twice doubles the
	// work and darkens the line for no reason.
	seen := map[[2]int64]bool{}

	for i := range facts {
		type cand struct {
			id    int64
			score float64
		}

		var best []cand

		for j := range facts {
			if i == j || facts[i].Dimensions != facts[j].Dimensions {
				continue
			}

			s := Cosine(facts[i].Embedding, facts[j].Embedding)

			if s < minSimilarity {
				continue
			}

			best = append(best, cand{facts[j].ID, s})
		}

		sort.Slice(best, func(a, b int) bool { return best[a].score > best[b].score })

		if len(best) > linksPerNode {
			best = best[:linksPerNode]
		}

		for _, c := range best {
			key := [2]int64{min64(facts[i].ID, c.id), max64(facts[i].ID, c.id)}

			if seen[key] {
				continue
			}

			seen[key] = true
			out.Links = append(out.Links, MapLink{
				Source:   key[0],
				Target:   key[1],
				Strength: round3(c.score),
			})
		}
	}

	return out, nil
}

func truncate(s string, n int) string {
	r := []rune(s)

	if len(r) <= n {
		return s
	}

	return string(r[:n]) + "…"
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}

	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}

	return b
}

func round3(f float64) float64 {
	return float64(int64(f*1000+0.5)) / 1000
}

// AllFacts returns every fact's id and text, for re-embedding.
//
// Without the vectors: the caller is about to replace them, and loading a few
// hundred blobs it is going to discard is work for nothing.
func (d *DB) AllFacts() ([]Fact, error) {
	rows, err := d.sql().Query(`
		SELECT id, COALESCE(category, 'unknown'), content
		FROM knowledge_facts
		WHERE retired_at IS NULL AND superseded_by IS NULL
		ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Fact

	for rows.Next() {
		var f Fact

		if err := rows.Scan(&f.ID, &f.Category, &f.Content); err != nil {
			return nil, err
		}

		out = append(out, f)
	}

	return out, rows.Err()
}

/*
 * DeleteFact removes one remembered thing.
 *
 * Rare on purpose. Everything else here adds or corrects, because a memory
 * that quietly loses things is worse than one that holds too much — but a
 * memory that holds 746 listings of files inside a package cache is not
 * holding too much, it is holding somebody else's build directory, and a
 * search has to wade through all of it to reach anything of the owner's.
 */
func (d *DB) DeleteFact(id int64) error {
	_, err := d.sql().Exec(`DELETE FROM knowledge_facts WHERE id = ?`, id)

	return err
}

/*
 * ForgetEverythingLearned empties the knowledge and the record of what has
 * been read, leaving the conversations alone.
 *
 * For starting again from nothing, which is a different request from tidying
 * up: the rules for what is worth reading changed enough that what is stored
 * was produced by rules nobody would choose now, and re-reading under the new
 * ones is only possible from an empty table.
 *
 * Both tables, and that is the whole point. Facts are what it knows; lessons
 * are the record of every file it has been shown, whatever became of them.
 * Emptying the first without the second gives a brain that knows nothing and
 * believes it has already read everything.
 *
 * Conversations are not touched. Somebody asking to learn their documents
 * again has not asked to lose what they have said, and the messages are the
 * one thing here that cannot be derived a second time from anything else.
 */
func (d *DB) ForgetEverythingLearned() (facts, lessons int64, err error) {
	kill := func(table string) (int64, error) {
		res, err := d.sql().Exec(`DELETE FROM ` + table)
		if err != nil {
			return 0, fmt.Errorf("emptying %s: %w", table, err)
		}

		return res.RowsAffected()
	}

	if facts, err = kill("knowledge_facts"); err != nil {
		return 0, 0, err
	}

	if lessons, err = kill("lessons"); err != nil {
		return facts, 0, err
	}

	return facts, lessons, nil
}

/*
 * worth is how much a fact has earned by being useful before.
 *
 * Deliberately small, and only ever a bonus. Capped at five hundredths on a
 * scale where similarity runs to one, so it can break a tie between two facts
 * that both fit and can never lift an irrelevant one over a relevant one —
 * which is the failure a bigger number would cause, and it would be invisible
 * because the answer would still read plausibly.
 *
 * A bonus and not a penalty, too. Docking facts that have never been used
 * would bury everything newly learned under everything old, which is the
 * opposite of getting sharper.
 */
func worth(f Fact) float64 {
	if f.Used <= 0 {
		return 0
	}

	bonus := 0.015 * math.Log(1+float64(f.Used))

	if bonus > 0.05 {
		return 0.05
	}

	return bonus
}

/*
 * Recalled records that these facts were put in front of a model.
 *
 * The only feedback available without asking somebody to rate their own
 * assistant, and it is a real one: a fact that keeps coming up when the
 * subject comes up is a fact about something that keeps coming up.
 */
func (d *DB) Recalled(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}

	now := time.Now().UTC().Format(time.RFC3339)

	tx, err := d.sql().Begin()
	if err != nil {
		return err
	}

	defer tx.Rollback()

	for _, id := range ids {
		if _, err := tx.Exec(
			`UPDATE knowledge_facts SET used_count = used_count + 1, last_used = ? WHERE id = ?`,
			now, id); err != nil {
			return err
		}
	}

	return tx.Commit()
}

/*
 * Supersede records that one fact has replaced another.
 *
 * The old one is kept and stops being recalled. Deleting it would make "what
 * did it think last month" unanswerable and a mistaken replacement permanent,
 * and neither is a trade worth making for a row.
 */
func (d *DB) Supersede(oldID, newID int64, why string) error {
	_, err := d.sql().Exec(`
		UPDATE knowledge_facts
		SET superseded_by = ?, retired_at = ?, why_retired = ?, updated_at = ?
		WHERE id = ? AND superseded_by IS NULL AND retired_at IS NULL`,
		newID, time.Now().UTC().Format(time.RFC3339), why,
		time.Now().UTC().Format(time.RFC3339), oldID)

	return err
}

// Retire stops a fact being recalled without anything replacing it: its source
// is gone, or somebody said it was wrong.
//
// Only a fact still believed: one already retired keeps why it was (a
// person's correction or forgetting is what a reading must not undo).
func (d *DB) Retire(id int64, why string) error { return d.RetireAll(map[int64]string{id: why}) }

// RetireAll is Retire of many facts, each with why, in a few writes.
func (d *DB) RetireAll(why map[int64]string) error {
	now := time.Now().UTC().Format(time.RFC3339)

	return inBites(d, slices.Sorted(maps.Keys(why)), func(tx *sql.Tx, id int64) error {
		_, err := tx.Exec(
			`UPDATE knowledge_facts SET retired_at = ?, why_retired = ?, updated_at = ?
			 WHERE id = ? AND retired_at IS NULL AND superseded_by IS NULL`,
			now, why[id], now, id)

		return err
	})
}

// Restore brings a retired fact back, for a replacement that turned out to be
// the wrong reading.
func (d *DB) Restore(id int64) error {
	_, err := d.sql().Exec(`
		UPDATE knowledge_facts
		SET retired_at = NULL, why_retired = NULL, superseded_by = NULL, updated_at = ?
		WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339), id)

	return err
}

// The plus signs keep SQLite from the index of what is believed, which is
// nearly every fact: asked once for each document of a large office, that was
// a minute and a half for fifty thousand facts.
const factsFromSource = `
	SELECT id, COALESCE(category,'unknown'), content, COALESCE(source,''), used_count
	FROM knowledge_facts
	WHERE source IN (?, ?) AND +superseded_by IS NULL AND +retired_at IS NULL`

// FactsFromSource is everything still believed that came from one place, so a
// place that has changed can have its old readings retired: its person's
// corrections of them too (CorrectedFrom), which were about that reading.
func (d *DB) FactsFromSource(source string) ([]Fact, error) {
	rows, err := d.sql().Query(factsFromSource, source, CorrectedFrom+source)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	out := []Fact{}

	for rows.Next() {
		var f Fact

		if err := rows.Scan(&f.ID, &f.Category, &f.Content, &f.Source, &f.Used); err != nil {
			return nil, err
		}

		out = append(out, f)
	}

	return out, rows.Err()
}

// LivingSources is every place still believed in, so the ones that have gone
// can be found without loading every fact.
func (d *DB) LivingSources() ([]string, error) {
	rows, err := d.sql().Query(`
		SELECT DISTINCT source FROM knowledge_facts
		WHERE source <> '' AND source IS NOT NULL
		  AND superseded_by IS NULL AND retired_at IS NULL`)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	out := []string{}

	for rows.Next() {
		var source string

		if err := rows.Scan(&source); err != nil {
			return nil, err
		}

		out = append(out, source)
	}

	return out, rows.Err()
}

/*
 * AddFactFrom stores a fact that knows where it came from.
 *
 * Promotion is the usual route and sets the source itself; this is for the
 * cases that do not go through a lesson. A fact with no source can never be
 * retired when its place is gone, so anything that has one should say so.
 */
func (d *DB) AddFactFrom(category, content, source string, embedding []float32) (int64, error) {
	id, err := d.AddFact(category, content, embedding)
	if err != nil {
		return 0, err
	}

	if source == "" {
		return id, nil
	}

	_, err = d.sql().Exec(`UPDATE knowledge_facts SET source = ? WHERE id = ?`, source, id)

	return id, err
}

// Believed reports whether a fact is still one the brain acts on: not
// replaced, not retired.
func (d *DB) Believed(id int64) (bool, error) {
	var n int

	err := d.sql().QueryRow(`
		SELECT COUNT(*) FROM knowledge_facts
		WHERE id = ? AND retired_at IS NULL AND superseded_by IS NULL`, id).Scan(&n)

	return n == 1, err
}

// CountRetired is how much it has stopped believing, for the interface.
func (d *DB) CountRetired() (superseded, retired int, err error) {
	err = d.sql().QueryRow(`
		SELECT
			COUNT(*) FILTER (WHERE superseded_by IS NOT NULL),
			COUNT(*) FILTER (WHERE retired_at IS NOT NULL AND superseded_by IS NULL)
		FROM knowledge_facts`).Scan(&superseded, &retired)

	return superseded, retired, err
}
