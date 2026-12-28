package brain

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * What a person corrected, forgot, said no to or let go is not believed again
 * because a document says it, whichever way the line comes in. Every way is
 * tried with every decision: reviews 6, 7 and 8 each found the pair next to
 * the one that had just been mended.
 */

// aWord is a brain with one line in one document of a watched folder and what
// its person decides about it, and the knowledge folder beside it.
type aWord struct {
	t         *testing.T
	b         *Brain
	line      string
	mine      string // what they wrote in its place
	a         string // the document they decided for
	watched   string
	knowledge string
	gone      *atomic.Bool
	fact0     int64
}

func (w *aWord) path(own bool, name string) string {
	if own {
		return filepath.Join(w.knowledge, name)
	}

	return filepath.Join(w.watched, name)
}

func (w *aWord) other(n int) string {
	return fmt.Sprintf("Note %d of this document, about %s.", n, strings.ToLower(strings.TrimSuffix(w.line, ".")))
}

func (w *aWord) fact() int64 {
	w.t.Helper()

	all, err := w.b.DB.AllFacts()
	if err != nil {
		w.t.Fatal(err)
	}

	for _, f := range all {
		if tail(f.Content) == w.line {
			return f.ID
		}
	}

	w.t.Fatal("the line is not believed to begin with")

	return 0
}

// cards counts the cards about the line, and says yes to those answer picks.
func (w *aWord) cards(answer func(store.Lesson) bool) (about int) {
	w.t.Helper()

	all, err := w.b.DB.LessonsByStatus(learning.StatusProposed, 200)
	if err != nil {
		w.t.Fatal(err)
	}

	for _, l := range all {
		if tail(l.Content) == w.line && l.Confidence != store.Unsaid {
			about++
		}

		if answer != nil && answer(l) {
			if _, err := w.b.decideLesson(context.Background(), l.ID, true, true); err != nil {
				w.t.Fatal(err)
			}
		}
	}

	return about
}

func everything(store.Lesson) bool { return true }

// holds is whether the person's word stands: the line is not believed, and
// what they wrote instead is.
func (w *aWord) holds(when string) {
	w.t.Helper()

	if n := believing(w.t, w.b, w.line); n != 0 {
		w.t.Errorf("%s: what they turned down is believed %d times", when, n)
	}

	if w.mine != "" && believing(w.t, w.b, w.mine) != 1 {
		w.t.Errorf("%s: what they wrote in its place is not believed", when)
	}
}

func TestAPersonsWordStandsAgainstEveryDocument(t *testing.T) {
	const name, copied = "List 2026.txt", "List 2027.txt"

	decisions := map[string]func(*aWord){
		"corrected": func(w *aWord) {
			w.mine = strings.Replace(w.line, "300", "290", 1)
			if _, err := w.b.CorrectFact(context.Background(), w.fact(), w.mine); err != nil {
				w.t.Fatal(err)
			}
		},
		"forgotten": func(w *aWord) {
			if err := w.b.ForgetFact(w.fact()); err != nil {
				w.t.Fatal(err)
			}
		},
		// Said no to on its card. (It was believed before, so that the ways are
		// the same: that yes is taken out of the record.)
		"declined": func(w *aWord) {
			raw, err := sql.Open("sqlite", w.b.DBPath+"?_pragma=busy_timeout(5000)")
			if err != nil {
				w.t.Fatal(err)
			}
			defer raw.Close()

			for _, q := range []string{`DELETE FROM knowledge_facts WHERE id = ?`, `UPDATE lessons SET status = 'proposed' WHERE status = 'promoted' AND ? > 0 AND source LIKE 'reading:%List 2026.txt'`} {
				if _, err := raw.Exec(q, w.fact0); err != nil {
					w.t.Fatal(err)
				}
			}

			all, _ := w.b.DB.LessonsByStatus(learning.StatusProposed, 200)
			for _, l := range all {
				if _, err := w.b.decideLesson(context.Background(), l.ID, false, true); err != nil {
					w.t.Fatal(err)
				}
			}
		},
		"let go": func(w *aWord) {
			savedAgain(w.t, w.a, text(w.other(1)))
			readAll(w.b)

			all, _ := w.b.DB.LessonsByStatus(learning.StatusProposed, 200)
			for _, l := range all {
				if l.Confidence == store.Unsaid && tail(l.Content) == w.line {
					if _, err := w.b.decideLesson(context.Background(), l.ID, false, true); err != nil {
						w.t.Fatal(err)
					}

					return
				}
			}

			w.t.Fatal("nobody asked whether to keep it")
		},
	}

	ways := map[string]func(w *aWord) (asks string){
		"a new document of their own": func(w *aWord) string {
			written(w.t, w.path(true, copied), text(w.line))

			return w.path(true, copied)
		},
		"a new document elsewhere": func(w *aWord) string {
			written(w.t, w.path(false, copied), text(w.line))

			return w.path(false, copied)
		},
		"the same document saved again": func(w *aWord) string {
			savedAgain(w.t, w.a, text(w.line, w.other(2)))

			return ""
		},
		"the same document, changed and changed back": func(w *aWord) string {
			savedAgain(w.t, w.a, text(w.other(3)))
			readAll(w.b)
			w.cards(func(l store.Lesson) bool { return tail(l.Content) != w.line })
			savedAgain(w.t, w.a, text(w.line))

			return ""
		},
		"read once the model is back": func(w *aWord) string {
			w.gone.Store(true)
			written(w.t, w.path(true, copied), text(w.line, w.other(4)))
			savedAgain(w.t, w.a, text(w.line, w.other(5)))
			readAll(w.b)
			w.holds("with no model")
			w.gone.Store(false)

			return w.path(true, copied)
		},
	}

	for decision, decide := range decisions {
		for way, comes := range ways {
			t.Run(decision+", then "+way, func(t *testing.T) {
				w := &aWord{t: t, gone: new(atomic.Bool), watched: t.TempDir()}
				w.b = withNoGuides(t)
				w.b.ollama.BaseURL = "http://127.0.0.1:9"
				w.b.Learner.Curator.Embedder = away{is: w.gone}
				w.knowledge = places.Knowledge(w.b.Root)
				w.line = onlyHereLine("The price of a pump of kind %d is 300 euro for the whole of this year.")
				w.a = w.path(false, name)

				if _, err := places.Watch(w.b.Root, w.watched, "Papers", "documents"); err != nil {
					t.Fatal(err)
				}

				written(t, w.a, text(w.line))
				readAll(w.b)
				w.cards(everything)
				w.fact0 = w.fact()
				decide(w)
				w.holds("decided")

				path := comes(w)
				readAll(w.b)
				w.holds("after it")

				// Another document asks, once; the one they decided for does not.
				want := 0
				if path != "" {
					want = 1
				}

				if decision == "let go" && path == "" {
					want = 1 // it dropped the line itself and says it again
				}

				if decision == "let go" && way == "read once the model is back" {
					want = 2 // both: it says it again, and a new one does
				}

				for save := range 3 {
					if about := w.cards(nil); about != want {
						t.Errorf("after %d more saves %d cards ask about it, want %d", save, about, want)
					}

					if path == "" {
						path = w.a
					}

					savedAgain(t, path, text(w.line, w.other(10+save)))
					readAll(w.b)
					w.holds("saved again")
				}
			})
		}
	}
}

/*
 * The same when the memory was held for two documents: what they decide about
 * it counts for both, and neither takes it over.
 */
func TestAPersonsWordIsForEveryDocumentThatSaidIt(t *testing.T) {
	for _, own := range []bool{true, false} {
		for _, decision := range []string{"corrected", "forgotten", "no for the second", "no for the second, the first deleted", "no for a third"} {
			t.Run(fmt.Sprintf("own %v, %s", own, decision), func(t *testing.T) {
				w := &aWord{t: t, gone: new(atomic.Bool), watched: t.TempDir()}
				w.b = withNoGuides(t)
				w.b.ollama.BaseURL = "http://127.0.0.1:9"
				w.b.Learner.Curator.Embedder = alike{}
				w.knowledge = places.Knowledge(w.b.Root)
				w.line = onlyHereLine("The price of a boiler of kind %d is 300 euro for the whole of this year.")

				if _, err := places.Watch(w.b.Root, w.watched, "Papers", "documents"); err != nil {
					t.Fatal(err)
				}

				first, second := w.path(own, "List A.txt"), w.path(own, "List B.txt")

				for i, path := range []string{first, second} {
					written(t, path, text(w.line, w.other(i)))
					readAll(w.b)
					w.cards(everything)
				}

				no := func(path string) {
					id, err := w.b.DB.AddLesson(0, w.line, learning.StatusProposed, "high", "reading:"+learning.Portable(path))
					if err != nil {
						t.Fatal(err)
					}

					if _, err := w.b.decideLesson(context.Background(), id, false, true); err != nil {
						t.Fatal(err)
					}
				}

				switch decision {
				case "corrected":
					w.mine = strings.Replace(w.line, "300", "290", 1)
					if _, err := w.b.CorrectFact(context.Background(), w.fact(), w.mine); err != nil {
						t.Fatal(err)
					}
				case "forgotten":
					if err := w.b.ForgetFact(w.fact()); err != nil {
						t.Fatal(err)
					}
				case "no for a third":
					no(w.path(own, "List C.txt"))
				default:
					no(second)
				}

				// The second is saved again, and the first stops saying it.
				savedAgain(t, second, text(w.line, w.other(5)))
				readAll(w.b)

				if about := w.cards(nil); about != 0 {
					t.Errorf("%d cards about what was decided", about)
				}

				if strings.HasPrefix(decision, "no") {
					if believing(t, w.b, w.line) != 1 {
						t.Error("a no for one document took it from the other")
					}
				} else {
					w.holds("the second is saved again")
				}

				if strings.HasSuffix(decision, "deleted") {
					if err := os.Remove(first); err != nil {
						t.Fatal(err)
					}

					w.b.forgetWhatIsGone()
				} else if w.mine == "" {
					savedAgain(t, first, text(w.other(6)))
				}

				readAll(w.b)
				w.holds("the first says it no more")
			})
		}
	}
}

// An office is joined again: a price turned down meanwhile for a document of
// their own does not come back unasked with the office's.
func TestAPersonsWordStandsWhenTheOfficeIsBack(t *testing.T) {
	x := aMember(t)
	x.b.Learner.Curator.Embedder = alike{}

	line := onlyHereLine("The price of a heater of kind %d is 300 euro for the whole of this year.")
	x.publish(text(line))

	for _, c := range x.cards() {
		x.decide(c, true)
	}

	x.leave()

	own := written(t, filepath.Join(places.Knowledge(x.b.Root), "Own.txt"), text(line))
	readAll(x.b)

	facts, err := x.b.DB.FactsFromSource("reading:" + learning.Portable(own))
	if err != nil || len(facts) != 1 {
		t.Fatal(facts, err)
	}

	if _, err := x.b.CorrectFact(context.Background(), facts[0].ID, strings.Replace(line, "300", "290", 1)); err != nil {
		t.Fatal(err)
	}

	x.returns()

	if n := believing(t, x.b, line); n != 0 {
		t.Errorf("believed %d times", n)
	}

	if cards := x.cards(); len(cards) != 1 || tail(cards[0].Content) != line {
		t.Errorf("it is not asked about: %+v", cards)
	}
}

// Agreed to once, a line is not asked about at every save of a second
// version, or of a copy, and a yes is never answered "already known" twice.
func TestASecondVersionAsksOnce(t *testing.T) {
	b := withNoGuides(t)
	b.ollama.BaseURL = "http://127.0.0.1:9"
	b.Learner.Curator.Embedder = alike{}

	folder := t.TempDir()
	if _, err := places.Watch(b.Root, folder, "Offers", "documents"); err != nil {
		t.Fatal(err)
	}

	var lines []string
	for _, what := range []string{"delivery", "fitting", "service"} {
		lines = append(lines, onlyHereLine("The "+what+" of a pump of kind %d takes three days from the order."))
	}

	answered := func() int {
		all, err := b.DB.LessonsByStatus(learning.StatusProposed, 200)
		if err != nil {
			t.Fatal(err)
		}

		for _, l := range all {
			if _, err := b.decideLesson(context.Background(), l.ID, true, true); err != nil {
				t.Fatal(err)
			}
		}

		return len(all)
	}

	written(t, filepath.Join(folder, "Offer v1.txt"), text(lines...))
	readAll(b)

	second := written(t, filepath.Join(folder, "Offer v2.txt"), text(lines...))
	readAll(b)

	if n := answered(); n != 6 {
		t.Fatalf("%d cards for two documents of three lines", n)
	}

	for save := range 5 {
		savedAgain(t, second, text(append(lines, strings.Repeat("Note. ", save+1))...))
		readAll(b)

		if n := answered(); n != 0 {
			t.Errorf("save %d asks %d times again", save+1, n)
		}
	}
}
