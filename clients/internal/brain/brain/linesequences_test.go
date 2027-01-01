package brain

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * When a line of a document is believed, asked about or left alone, as
 * sequences of what happens to documents and what their person answers. The
 * rule is at the top of learning/theirword.go. Reviews 7, 8 and 9 each found
 * the sequence next to the one that had just been mended, so what is believed
 * and what waits is compared after every step, not at the end.
 *
 * One line, whose price differs. Documents A, B and C are in a watched
 * folder, K, L and M in the knowledge folder. The steps:
 *
 *	A=300              saved, saying 300 ("A=-": saying nothing of it)
 *	A gone             deleted
 *	yes A 300, no ...  the card with that line of that document
 *	keep A 300, drop   the card that the document no longer says it
 *	correct 300 290    on the memory page; also "forget 300"
 *	model away, back
 *	marked by 1.6.0    everything so far was read by a version before 1.6.0
 *	opened again       by the next version, with its migrations
 *	N read by 2.0.9    which did not put on record that N, the fourth, says it
 */
type aStep struct{ do, believed, asked string }

type aSequence struct {
	name  string
	steps []aStep
}

var sequences = []aSequence{
	// Review 9, finding 1.
	{"changed and changed back", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"A=410", "", "A 300 gone, A 410"},
		{"yes A 410", "410", "A 300 gone"},
		{"drop A 300", "410", ""},
		{"A=300", "", "A 300, A 410 gone"},
		{"drop A 410", "", "A 300"},
		{"yes A 300", "300", ""},
		{"A=300", "300", ""},
	}},
	{"saved between, changed and changed back, twice", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"A=300", "300", ""},
		{"A=410", "", "A 300 gone, A 410"},
		{"yes A 410", "410", "A 300 gone"},
		{"drop A 300", "410", ""},
		{"A=410", "410", ""},
		{"A=300", "", "A 300, A 410 gone"},
		{"A=300", "", "A 300, A 410 gone"},
		{"drop A 410", "", "A 300"},
		{"yes A 300", "300", ""},
		{"A=300", "300", ""},
		{"A=410", "", "A 300 gone, A 410"},
		{"drop A 300", "", "A 410"},
		{"yes A 410", "410", ""},
		{"A=300", "", "A 300, A 410 gone"},
	}},
	{"changed back, and no to it then", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"A=300", "300", ""},
		{"A=-", "", "A 300 gone"},
		{"drop A 300", "", ""},
		{"A=300", "", "A 300"},
		{"no A 300", "", ""},
		{"A=300", "", ""},
		{"A=-", "", ""},
		{"A=300", "", ""},
	}},
	{"changed back before the answer", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"A=300", "300", ""},
		{"A=410", "", "A 300 gone, A 410"},
		{"A=300", "300", ""},
	}},
	{"let go after two documents said it", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"B=300", "300", "B 300"},
		{"yes B 300", "300", ""},
		{"B=300", "300", ""},
		{"A=-", "300", ""},
		{"B=-", "", "B 300 gone"},
		{"drop B 300", "", ""},
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"B=300", "300", "B 300"},
		{"yes B 300", "300", ""},
		{"B=300", "300", ""},
	}},

	// Review 9, finding 2.
	{"two of their own from before 1.6.0, the first drops it", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"marked by 1.6.0", "300", ""},
		{"opened again", "300", ""},
		{"K=-", "300", ""},
		{"L=300", "300", ""},
		{"L=-", "", ""},
	}},
	{"two of their own from before 1.6.0, the first is deleted", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"marked by 1.6.0", "300", ""},
		{"opened again", "300", ""},
		{"K gone", "300", ""},
		{"L=300", "300", ""},
	}},
	{"two of their own from before 1.6.0 and a new copy", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"marked by 1.6.0", "300", ""},
		{"opened again", "300", ""},
		{"K=-", "300", ""},
		{"L=-", "", ""},
		{"M=300", "300", ""},
	}},
	{"a no from before 1.6.0 is still a no", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"B=300", "300", "B 300"},
		{"no B 300", "300", ""},
		{"marked by 1.6.0", "300", ""},
		{"opened again", "300", ""},
		{"B=300", "300", ""},
		{"A=-", "", "A 300 gone"},
		{"drop A 300", "", ""},
		{"B=300", "", ""},
		{"K=300", "", "K 300"},
	}},
	{"a no since then in the knowledge folder stays", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"marked by 1.6.0", "300", ""},
		{"forget 300", "", ""},
		{"M=300", "", "M 300"},
		{"no M 300", "", ""},
		{"opened again", "", ""},
		{"M=300", "", ""},
	}},

	// Review 9, finding 3.
	{"corrected, and the document says so later", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"correct 300 290", "290", ""},
		{"A=290", "290", ""},
		{"A=290", "290", ""},
		{"A=300", "290", ""},
		{"A=410", "", "A 290 gone, A 410"},
		{"A=290", "290", ""},
		{"A=-", "", "A 290 gone"},
		{"drop A 290", "", ""},
		{"A=290", "", "A 290"},
		{"yes A 290", "290", ""},
		{"A=300", "", "A 290 gone"},
	}},
	{"corrected, and their own document says so later", []aStep{
		{"K=300", "300", ""},
		{"correct 300 290", "290", ""},
		{"K=290", "290", ""},
		{"K=290", "290", ""},
		{"K=300", "290", ""},
		{"K=410", "410", "K 290 gone"},
		{"K=290", "290", ""},
		{"L=290", "290", ""},
		{"K gone", "290", ""},
	}},

	// Review 10, finding 2: the CHANGELOG says for which document nothing is
	// asked when it is put right after a correction, and for which it is.
	{"corrected, and two documents say so later", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"B=300", "300", "B 300"},
		{"yes B 300", "300", ""},
		{"correct 300 290", "290", ""},
		{"A=290", "290", ""},
		{"B=290", "290", "B 290"},
		{"B=290", "290", "B 290"},
		{"yes B 290", "290", ""},
		{"B=290", "290", ""},
	}},
	{"corrected, and two of their own say so later", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"correct 300 290", "290", ""},
		{"K=290", "290", ""},
		{"L=290", "290", ""},
		{"L=290", "290", ""},
	}},

	// Review 10, finding 1: a line that more than three documents say is taken
	// for a form's. The fourth says it all the same when the others drop it.
	{"four of their own, the first three drop it", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"M=300", "300", ""},
		{"N=300", "300", ""},
		{"K=-", "300", ""},
		{"L=-", "300", ""},
		{"M=-", "300", ""},
		{"N=300", "300", ""},
		{"N=-", "", ""},
		{"N=300", "300", ""},
	}},
	{"four of their own, the first three are deleted", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"M=300", "300", ""},
		{"N=300", "300", ""},
		{"K gone", "300", ""},
		{"L gone", "300", ""},
		{"M gone", "300", ""},
		{"N gone", "", ""},
		{"K=300", "300", ""},
	}},
	{"a fourth of their own after the first dropped it", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"M=300", "300", ""},
		{"K=-", "300", ""},
		{"N=300", "300", ""},
		{"L=-", "300", ""},
		{"M=-", "300", ""},
		{"N=300", "300", ""},
	}},
	{"four of their own, and a correction", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"M=300", "300", ""},
		{"N=300", "300", ""},
		{"correct 300 290", "290", ""},
		{"N=300", "290", ""},
		{"K=-", "", "K 290 gone"},
	}},
	{"four of their own, and it is forgotten", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"M=300", "300", ""},
		{"N=300", "300", ""},
		{"forget 300", "", ""},
		{"N=300", "", ""},
		{"K=-", "", ""},
	}},

	// Review 11, findings A1 and A3.
	{"four of their own from 2.0.9, the first three drop it", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"M=300", "300", ""},
		{"N=300", "300", ""},
		{"N read by 2.0.9", "300", ""},
		{"opened again", "300", ""},
		{"K=-", "300", ""},
		{"L=-", "300", ""},
		{"M=-", "300", ""},
		{"N=-", "", ""},
	}},
	{"four of their own from 2.0.9, the first three are deleted", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"M=300", "300", ""},
		{"N=300", "300", ""},
		{"N read by 2.0.9", "300", ""},
		{"opened again", "300", ""},
		{"K gone", "300", ""},
		{"L gone", "300", ""},
		{"M gone", "300", ""},
		{"N gone", "", ""},
	}},
	{"four of their own from 2.0.9, forgotten", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"M=300", "300", ""},
		{"N=300", "300", ""},
		{"N read by 2.0.9", "300", ""},
		{"forget 300", "", ""},
		{"opened again", "", ""},
		{"K=-", "", ""},
	}},
	{"two of the first four are gone, and it is still a form's", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"B=300", "300", "B 300"},
		{"yes B 300", "300", ""},
		{"C=300", "300", "C 300"},
		{"yes C 300", "300", ""},
		{"D=300", "300", ""},
		{"E=300", "300", ""},
		{"A gone", "300", ""},
		{"B gone", "300", ""},
		{"F=300", "300", ""},
	}},

	// Review 9, finding 4: a known limit. C was agreed to, and is asked about
	// a second time when B, which held it, drops the line.
	{"no for one, yes for two", []aStep{
		{"A=300", "", "A 300"},
		{"no A 300", "", ""},
		{"B=300", "", "B 300"},
		{"yes B 300", "300", ""},
		{"C=300", "300", "C 300"},
		{"yes C 300", "300", ""},
		{"B=-", "", "B 300 gone, C 300"},
		{"drop B 300", "", "C 300"},
		{"yes C 300", "300", ""},
		{"A=300", "300", ""},
	}},

	// Review 8.
	{"corrected, and a copy with the old words", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"correct 300 290", "290", ""},
		{"L=300", "290", ""},
		{"M=300", "290", "M 300"},
		{"M=300", "290", "M 300"},
		{"yes M 300", "290, 300", ""},
		{"M=300", "290, 300", ""},
	}},
	{"no for the second, and the first drops it", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"B=300", "300", "B 300"},
		{"no B 300", "300", ""},
		{"B=300", "300", ""},
		{"A=-", "", "A 300 gone"},
		{"B=300", "", "A 300 gone"},
		{"drop A 300", "", ""},
		{"B=300", "", ""},
	}},
	{"a second version is asked about once", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"B=300", "300", "B 300"},
		{"yes B 300", "300", ""},
		{"B=300", "300", ""},
		{"A=300", "300", ""},
		{"B=300", "300", ""},
		{"A gone", "300", ""},
		{"B=300", "300", ""},
	}},
	{"forgotten, and said elsewhere", []aStep{
		{"K=300", "300", ""},
		{"forget 300", "", ""},
		{"K=300", "", ""},
		{"L=300", "", "L 300"},
		{"no L 300", "", ""},
		{"L=300", "", ""},
		{"K=-", "", ""},
		{"K=300", "", ""},
	}},

	// Review 7.
	{"a yes to each new price, the old ones kept", []aStep{
		{"A=300", "", "A 300"},
		{"yes A 300", "300", ""},
		{"A=410", "", "A 300 gone, A 410"},
		{"keep A 300", "300", "A 410"},
		{"yes A 410", "300, 410", ""},
		{"A=520", "300", "A 410 gone, A 520"},
		{"yes A 520", "300, 520", "A 410 gone"},
		{"keep A 410", "300, 410, 520", ""},
		{"A=300", "300, 410", "A 520 gone"},
	}},
	{"two of their own, the first drops it", []aStep{
		{"K=300", "300", ""},
		{"L=300", "300", ""},
		{"K=410", "300, 410", ""},
		{"L=-", "410", ""},
		{"K=300", "300", ""},
	}},
	{"changed while the model is away", []aStep{
		{"K=300", "300", ""},
		{"A=300", "300", "A 300"},
		{"yes A 300", "300", ""},
		{"model away", "300", ""},
		{"K=410", "300", ""},
		{"model back", "300, 410", ""},
		{"K=300", "300", ""},
	}},
	{"corrected, changed and changed back while the model is away", []aStep{
		{"K=300", "300", ""},
		{"correct 300 290", "290", ""},
		{"model away", "290", ""},
		{"K=290", "290", ""},
		{"model back", "290", ""},
		{"K=300", "290", ""},
	}},
}

func TestWhenALineIsBelievedAskedOrLeftAlone(t *testing.T) {
	for _, s := range sequences {
		t.Run(s.name, func(t *testing.T) {
			q := newSequence(t)

			for i, step := range s.steps {
				q.do(step.do)

				believed, asked := q.state()
				if believed != step.believed || asked != step.asked {
					t.Fatalf("step %d, %s:\n believed %q, want %q\n asked    %q, want %q", i+1, step.do, believed, step.believed, asked, step.asked)
				}
			}
		})
	}
}

type sequence struct {
	t       *testing.T
	b       *Brain
	kind    int64
	saves   int
	watched string
	gone    atomic.Bool
}

func newSequence(t *testing.T) *sequence {
	t.Helper()

	q := &sequence{t: t, b: withNoGuides(t), kind: onlyOnce.Add(1), watched: t.TempDir()}
	q.b.ollama.BaseURL = "http://127.0.0.1:9"
	q.b.Learner.Curator.Embedder = away{is: &q.gone}

	if _, err := places.Watch(q.b.Root, q.watched, "Papers", "documents"); err != nil {
		t.Fatal(err)
	}

	return q
}

func (q *sequence) line(price string) string {
	return fmt.Sprintf("The price of a pump of kind %d is %s euro for the whole of this year.", q.kind, price)
}

func (q *sequence) path(doc string) string {
	folder := q.watched
	if doc >= "K" {
		folder = places.Knowledge(q.b.Root)
	}

	return filepath.Join(folder, "List "+doc+".txt")
}

func (q *sequence) check(err error) {
	q.t.Helper()

	if err != nil {
		q.t.Fatal(err)
	}
}

func (q *sequence) do(step string) {
	q.t.Helper()

	if doc, price, ok := strings.Cut(step, "="); ok {
		q.save(doc, price)

		return
	}

	switch word := strings.Fields(step); step {
	case "model away", "model back":
		q.gone.Store(word[1] == "away")
		readAll(q.b)
	case "marked by 1.6.0":
		q.markedBy160()
	case "opened again":
		q.openedAgain()
	case "N read by 2.0.9":
		q.raw(`DELETE FROM lessons WHERE status = 'rejected' AND source LIKE '%List N.txt'`,
			`UPDATE lessons SET about_fact = 0`)
	default:
		switch word[0] {
		case "yes", "no", "keep", "drop":
			q.answer(word[0] == "yes" || word[0] == "keep", word[1], word[2], word[0] == "keep" || word[0] == "drop")
		case "correct":
			f := q.fact(word[1])
			_, err := q.b.CorrectFact(context.Background(), f.ID, strings.Replace(f.Content, word[1]+" euro", word[2]+" euro", 1))
			q.check(err)
		case "forget":
			q.check(q.b.ForgetFact(q.fact(word[1]).ID))
		default:
			if len(word) != 2 || word[1] != "gone" {
				q.t.Fatalf("no such step: %q", step)
			}

			q.check(os.Remove(q.path(word[0])))
			q.b.forgetWhatIsGone()
			readAll(q.b)
		}
	}
}

// save writes the document with a sentence of its own that differs each time.
func (q *sequence) save(doc, price string) {
	q.saves++

	lines := []string{fmt.Sprintf("Note %d in list %s of kind %d, about nothing that costs money.", q.saves, doc, q.kind)}
	if price != "-" {
		lines = append([]string{q.line(price)}, lines...)
	}

	if _, err := os.Stat(q.path(doc)); err != nil {
		written(q.t, q.path(doc), text(lines...))
	} else {
		savedAgain(q.t, q.path(doc), text(lines...))
	}

	readAll(q.b)
}

func (q *sequence) fact(price string) store.Fact {
	q.t.Helper()

	all, err := q.b.DB.AllFacts()
	q.check(err)

	for _, f := range all {
		if tail(f.Content) == q.line(price) {
			return f
		}
	}

	q.t.Fatalf("%s is not believed", price)

	return store.Fact{}
}

// aCard is a waiting card as the table writes it: "A 300", "A 300 gone".
func (q *sequence) aCard(l store.Lesson) (string, bool) {
	price := aPrice.FindStringSubmatch(tail(l.Content))
	if price == nil || tail(l.Content) != q.line(price[1]) {
		return "", false
	}

	name := strings.TrimSuffix(filepath.Base(l.Source), ".txt")
	card := strings.TrimPrefix(name, "List ") + " " + price[1]

	if l.Confidence == store.Unsaid {
		card += " gone"
	}

	return card, true
}

var aPrice = regexp.MustCompile(` is (\d+) euro `)

func (q *sequence) cards() map[string][]store.Lesson {
	q.t.Helper()

	all, err := q.b.DB.LessonsByStatus(learning.StatusProposed, 200)
	q.check(err)

	out := map[string][]store.Lesson{}

	for _, l := range all {
		if card, ok := q.aCard(l); ok {
			out[card] = append(out[card], l)
		}
	}

	return out
}

func (q *sequence) answer(yes bool, doc, price string, gone bool) {
	q.t.Helper()

	card := doc + " " + price
	if gone {
		card += " gone"
	}

	waits := q.cards()[card]
	if len(waits) != 1 {
		q.t.Fatalf("%d cards %q", len(waits), card)
	}

	_, err := q.b.decideLesson(context.Background(), waits[0].ID, yes, true)
	q.check(err)
}

// state is the prices believed, each as often as it is, and the cards.
func (q *sequence) state() (believed, asked string) {
	q.t.Helper()

	facts, err := q.b.DB.AllFacts()
	q.check(err)

	var prices, cards []string

	for _, f := range facts {
		if price := aPrice.FindStringSubmatch(tail(f.Content)); price != nil && tail(f.Content) == q.line(price[1]) {
			prices = append(prices, price[1])
		}
	}

	for card, of := range q.cards() {
		for range of {
			cards = append(cards, card)
		}
	}

	slices.Sort(prices)
	slices.Sort(cards)

	return strings.Join(prices, ", "), strings.Join(cards, ", ")
}

func (q *sequence) raw(statements ...string) {
	q.t.Helper()

	raw, err := sql.Open("sqlite", q.b.DBPath+"?_pragma=busy_timeout(5000)")
	q.check(err)

	defer raw.Close()

	for _, s := range statements {
		_, err := raw.Exec(s)
		q.check(err)
	}
}

/*
 * markedBy160 leaves the records as a brain from before 1.6.0 has them after
 * its update: no version until then said which memory held a line or that a no
 * was a person's, and migration 44 numbered every line of a document and
 * marked every rejected one as declined. (The real migration, on a brain of
 * 43 of them: store/readings_upgrade_test.go.)
 */
func (q *sequence) markedBy160() {
	q.raw(
		`UPDATE lessons SET about_fact = 0, declined = 0`,
		`UPDATE lessons SET reading = COALESCE(reading, id) WHERE source LIKE 'reading:%'`,
		`UPDATE knowledge_facts SET reading = NULL`,
		`UPDATE lessons SET declined = 1 WHERE status = 'rejected' AND source LIKE 'reading:%'`,
	)
}

// openedAgain runs the migrations that came after 2.0.10's first, 53.
func (q *sequence) openedAgain() {
	q.raw(`DELETE FROM schema_version WHERE version > 53`)

	db, err := store.Open(q.b.DBPath)
	q.check(err)
	q.check(db.Close())
	readAll(q.b)
}
