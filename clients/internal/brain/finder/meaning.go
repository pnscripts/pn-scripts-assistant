package finder

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * Meaning is what a brain holds, read as words rather than as bytes: each
 * remembered thing, lesson and message by its normalised text, with how
 * many times it is there.
 *
 * Owner, 14.12.2026: "не само байт по байт ами и като смисъл". Two brains
 * whose files differ in every byte (sealed with a fresh nonce each time,
 * written in another order, vacuumed) may mean exactly the same; two
 * whose files differ in one row may not. A move, a recovery or a replay
 * is checked by comparing the Meaning before and after: the same things
 * remembered, none twice, nothing said by one and contradicted by the
 * other.
 *
 * Normalised by rules first (case, spacing, punctuation, the letter ё);
 * whatever the rules cannot settle is for a model to judge, and the soak
 * logs each verdict. Here, only the rules.
 */
type Meaning struct {
	Facts    map[string]int `json:"facts"`
	Lessons  map[string]int `json:"lessons"`
	Messages map[string]int `json:"messages"`
}

// ReadMeaning reads a brain's Meaning. It needs the brain's key: sealed
// text that will not open fails the read rather than counting as words.
func ReadMeaning(db *store.DB) (Meaning, error) {
	m := Meaning{Facts: map[string]int{}, Lessons: map[string]int{}, Messages: map[string]int{}}

	facts, err := db.AllFacts()
	if err != nil {
		return Meaning{}, fmt.Errorf("remembered things: %w", err)
	}

	for _, f := range facts {
		m.Facts[Normal(f.Content)]++
	}

	if err := readTexts(db, `SELECT content FROM lessons WHERE status <> 'rejected'`, m.Lessons, ""); err != nil {
		return Meaning{}, fmt.Errorf("lessons: %w", err)
	}

	if err := readTexts(db, `SELECT role, content FROM messages`, m.Messages, "role"); err != nil {
		return Meaning{}, fmt.Errorf("messages: %w", err)
	}

	return m, nil
}

func readTexts(db *store.DB, query string, into map[string]int, withRole string) error {
	rows, err := db.SQL().Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var role, text string

		if withRole != "" {
			err = rows.Scan(&role, &text)
		} else {
			err = rows.Scan(&text)
		}

		if err != nil {
			return err
		}

		key := Normal(text)
		if role != "" {
			key = role + ": " + key
		}

		into[key]++
	}

	return rows.Err()
}

/*
 * Normal is a text with what does not change its meaning taken out: case,
 * runs of spaces and line ends, punctuation between words and a full stop,
 * comma or colon at the end of one, and ё
 * written as е (Bulgarian writes either in loans). Digits, letters and the
 * order of words stay: "the meeting is at 10" and "the meeting is at 11"
 * are two things.
 */
func Normal(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "ё", "е")

	words := strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || (unicode.IsPunct(r) && r != '%' && r != '@' && r != '/' && r != '.' && r != ',' && r != ':' && r != '-')
	})

	for i, w := range words {
		words[i] = strings.TrimRight(w, ".,:")
	}

	out := words[:0]

	for _, w := range words {
		if w != "" {
			out = append(out, w)
		}
	}

	return strings.Join(out, " ")
}

// Print is a short fingerprint of a Meaning: equal for two brains that
// mean the same, whatever their bytes.
func (m Meaning) Print() string {
	h := sha256.New()

	for _, part := range []struct {
		name string
		set  map[string]int
	}{{"facts", m.Facts}, {"lessons", m.Lessons}, {"messages", m.Messages}} {
		fmt.Fprintf(h, "[%s]\n", part.name)

		for _, k := range sortedKeys(part.set) {
			fmt.Fprintf(h, "%d\t%s\n", part.set[k], k)
		}
	}

	return hex.EncodeToString(h.Sum(nil))[:32]
}

// Difference is how two Meanings differ, part by part.
type Difference struct {
	// Lost is in the first and not in the second; Gained the other way.
	Lost   []string `json:"lost,omitempty"`
	Gained []string `json:"gained,omitempty"`

	// Twice is in the second more often than in the first: a replay or a
	// merge that wrote something again.
	Twice []string `json:"twice,omitempty"`

	// Contradicted pairs a remembered thing of the first with one of the
	// second that says something else of the same subject.
	Contradicted [][2]string `json:"contradicted,omitempty"`
}

// Same reports whether nothing differs.
func (d Difference) Same() bool {
	return len(d.Lost) == 0 && len(d.Gained) == 0 && len(d.Twice) == 0 && len(d.Contradicted) == 0
}

/*
 * Compare says how after differs from before, by meaning. Each line is
 * prefixed with its part ("fact: ", "lesson: ", "message: ").
 */
func Compare(before, after Meaning) Difference {
	var d Difference

	for _, part := range []struct {
		name string
		a, b map[string]int
	}{{"fact", before.Facts, after.Facts}, {"lesson", before.Lessons, after.Lessons}, {"message", before.Messages, after.Messages}} {
		for _, k := range sortedKeys(part.a) {
			switch n := part.b[k]; {
			case n == 0:
				d.Lost = append(d.Lost, part.name+": "+k)
			case n > part.a[k]:
				d.Twice = append(d.Twice, part.name+": "+k)
			}
		}

		for _, k := range sortedKeys(part.b) {
			if part.a[k] == 0 {
				if part.b[k] > 1 {
					d.Twice = append(d.Twice, part.name+": "+k)
				}

				d.Gained = append(d.Gained, part.name+": "+k)
			}
		}
	}

	d.Contradicted = contradictions(before.Facts, after.Facts)

	return d
}

/*
 * contradictions pairs facts of the two that name the same subject in the
 * same words and then say something else of it: "the dentist is on
 * tuesday" and "the dentist is on thursday". By rule: the words before the
 * first "is", "are", "was", "е", "са" or "беше" are the subject. Only between a
 * fact one side has and the other does not; the same fact on both sides
 * is not a contradiction of itself.
 */
func contradictions(a, b map[string]int) [][2]string {
	subjects := map[string][]string{}

	for k := range a {
		if b[k] == 0 {
			if s := subjectOf(k); s != "" {
				subjects[s] = append(subjects[s], k)
			}
		}
	}

	var out [][2]string

	for _, k := range sortedKeys(b) {
		if a[k] > 0 {
			continue
		}

		s := subjectOf(k)
		if s == "" {
			continue
		}

		olds := subjects[s]
		sort.Strings(olds)

		for _, old := range olds {
			out = append(out, [2]string{old, k})
		}
	}

	return out
}

func subjectOf(fact string) string {
	words := strings.Fields(fact)

	for i, w := range words {
		if i == 0 {
			continue
		}

		switch w {
		case "is", "are", "е", "са", "was", "беше":
			return strings.Join(words[:i], " ")
		}
	}

	return ""
}

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}

	sort.Strings(out)

	return out
}

/*
 * MeaningOf reads what the brain in dir means, without changing a byte of
 * it. key is the brain's key (nil for a brain that is not sealed).
 */
func MeaningOf(dir string, key *vault.Key) (Meaning, error) {
	db, err := store.OpenToLook(filepath.Join(dir, Database), key)
	if err != nil {
		return Meaning{}, err
	}
	defer db.Close()

	return ReadMeaning(db)
}
