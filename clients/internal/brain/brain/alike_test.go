package brain

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/business/library"
)

/*
 * With a model for meaning as the real ones are: two sentences that differ in
 * a number are 0.99 the same to it (nomic-embed-text and bge-m3, measured by
 * the seventh review, 28.12.2026). A stand-in to which no two texts are alike
 * let a person's yes be thrown away unseen.
 */
type alike struct{ asMeant }

func (e alike) Embed(ctx context.Context, text string) ([]float32, error) {
	if _, said, ok := strings.Cut(text, " says: "); ok {
		text = said
	}

	digits := func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '#'
		}

		return r
	}

	base, err := e.fixedEmbedder.Embed(ctx, strings.Map(digits, text))
	if err != nil {
		return nil, err
	}

	own, err := e.fixedEmbedder.Embed(ctx, text)
	for i := range base {
		base[i] += own[i] / 10
	}

	return base, err
}

func TestTheStandInIsAsAlikeAsTheModels(t *testing.T) {
	a, _ := alike{}.Embed(context.Background(), lift300)
	b, _ := alike{}.Embed(context.Background(), lift410)

	if near := store.Cosine(a, b); near < 0.98 || near > 0.999 {
		t.Errorf("300 and 410 are %.4f alike", near)
	}
}

// Every card of a price that changes twice is answered yes, one by one in
// both orders and all at once: each price that was agreed to is remembered.
func TestAYesToANewPriceIsKept(t *testing.T) {
	for where, open := range changingDocuments(t) {
		if where == "their own" {
			continue // taken in with no question
		}

		for _, how := range []string{"the new line first", "the old line first", "approve all"} {
			t.Run(where+", "+how, func(t *testing.T) {
				d := open(t)
				d.b.Learner.Curator.Embedder = alike{}

				answer := func() {
					t.Helper()

					if how == "approve all" {
						if _, ok := d.b.handleLessonInstruction(context.Background(), "Okay, remember them."); !ok {
							t.Fatal("not taken for an instruction")
						}

						d.b.Jobs.Wait()

						return
					}

					says, unsaid := d.waiting()

					cards := append(says, unsaid...)
					if how == "the old line first" {
						cards = append(unsaid, says...)
					}

					for _, l := range cards {
						if got := d.decide(l, true); got.Status != learning.StatusPromoted || got.FactID == 0 {
							t.Errorf("a yes to %q: %+v", tail(l.Content), got)
						}
					}
				}

				d.save(text(lift300))
				answer()
				d.want("300", []string{lift300}, nil, nil)

				d.save(text(lift410))
				answer()
				d.want("410", []string{lift300, lift410}, nil, nil)

				d.save(text(lift520))
				answer()
				d.want("520", []string{lift300, lift410, lift520}, nil, nil)
			})
		}
	}
}

// Two price lists of two years, each agreed to.
func TestTwoListsWithTwoPricesAreTwoMemories(t *testing.T) {
	d := changingDocuments(t)["elsewhere"](t)
	d.b.Learner.Curator.Embedder = alike{}
	d.save(text(lift300))
	d.agreeToAll()

	folder := filepath.Dir(learning.Resolve(strings.TrimPrefix(d.source, "reading:")))
	path := filepath.Join(folder, "Rates 2027.txt")

	// In the words of the first: its building is its own.
	raw, err := os.ReadFile(filepath.Join(folder, "Rates.txt"))
	if err != nil {
		t.Fatal(err)
	}

	written(t, path, strings.ReplaceAll(string(raw), "300", "410"))
	readAll(d.b)

	for _, l := range waitingFromSource(t, d.b, "reading:"+learning.Portable(path)) {
		if got := d.decide(l, true); got.Status != learning.StatusPromoted {
			t.Errorf("%+v", got)
		}
	}

	if facts, _ := d.b.DB.FactsFromSource("reading:" + learning.Portable(path)); len(facts) != 1 {
		t.Errorf("%+v", facts)
	}
}

/*
 * What two documents say is remembered once, and as long as one of them says
 * it: when the first changes, when it is deleted, with their person's yes to
 * both, and when it was said in a conversation too.
 */
func TestALineStaysWhileAnotherSaysIt(t *testing.T) {
	for _, c := range []struct {
		name    string
		watched bool // outside the knowledge folder: each line waits for a yes
		said    bool // said in a conversation, not in a second document
		old     bool // turned away before it was written down by which memory
		deleted bool
		both    bool // the second one stops saying it as well
		stays   bool
	}{
		{name: "their own, changed", stays: true},
		{name: "their own, deleted", deleted: true, stays: true},
		{name: "their own, changed, from an earlier version", old: true, stays: true},
		{name: "their own, both changed", both: true},
		{name: "agreed to in both, changed", watched: true, stays: true},
		{name: "agreed to in both, deleted", watched: true, deleted: true, stays: true},
		{name: "said in a conversation, changed", said: true, stays: true},
		{name: "said in a conversation, deleted", said: true, deleted: true, stays: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := withNoGuides(t)
			b.ollama.BaseURL = "http://127.0.0.1:9"
			b.Learner.Curator.Embedder = alike{}

			folder := places.Knowledge(b.Root)
			if c.watched {
				folder = t.TempDir()
				if _, err := places.Watch(b.Root, folder, "Papers", "documents"); err != nil {
					t.Fatal(err)
				}
			}

			warranty := onlyHereLine("The warranty of a pump of kind %d is thirty months from the day of sale.")
			first, second := filepath.Join(folder, "List 2026.txt"), filepath.Join(folder, "List 2027.txt")

			agree := func() {
				all, err := b.DB.LessonsByStatus(learning.StatusProposed, 100)
				if err != nil {
					t.Fatal(err)
				}

				for _, l := range all {
					if _, err := b.decideLesson(context.Background(), l.ID, true, true); err != nil {
						t.Fatal(err)
					}
				}
			}

			written(t, first, text(warranty))
			readAll(b)
			agree()

			if c.said {
				if _, err := b.DB.AddLesson(0, warranty, learning.StatusProposed, "high", ""); err != nil {
					t.Fatal(err)
				}
			} else {
				written(t, second, text(warranty, onlyHereLine("The delivery of a pump of kind %d takes three days to any town.")))
				readAll(b)
			}

			agree()

			if c.old {
				lines, err := b.DB.LinesTurnedAway("reading:" + learning.Portable(second))
				if err != nil || len(lines) == 0 {
					t.Fatal(lines, err)
				}

				for _, l := range lines {
					if err := b.DB.TurnAway(l.ID, 0); err != nil {
						t.Fatal(err)
					}
				}
			}

			if n := believing(t, b, warranty); n != 1 {
				t.Fatalf("remembered %d times", n)
			}

			other := text(onlyHereLine("The price list of pumps of kind %d is no longer in force this year."))

			if c.both {
				savedAgain(t, second, other)
				readAll(b)
			}

			if c.deleted {
				if err := os.Remove(first); err != nil {
					t.Fatal(err)
				}
			} else {
				savedAgain(t, first, other)
			}

			b.forgetWhatIsGone()
			readAll(b)

			if n := believing(t, b, warranty); n != map[bool]int{true: 1}[c.stays] {
				t.Errorf("remembered %d times", n)
			}

			all, _ := b.DB.LessonsByStatus(learning.StatusProposed, 100)
			if slices.ContainsFunc(all, func(l store.Lesson) bool { return l.Confidence == store.Unsaid }) {
				t.Errorf("asked whether to keep what is still said: %+v", all)
			}

			// It is the other's now, and goes with it.
			if c.stays && !c.said {
				if err := os.Remove(second); err != nil {
					t.Fatal(err)
				}

				b.forgetWhatIsGone()

				if n := believing(t, b, warranty); n != 0 {
					t.Error("believed with neither of them there")
				}
			}
		})
	}
}

// The same of two documents an office shares: one changes, or is taken out of
// the library. And nothing of either stays when the office is left.
func TestAnOfficesLineStaysWhileItsOtherDocumentSaysIt(t *testing.T) {
	for _, how := range []string{"changed", "taken out"} {
		t.Run(how, func(t *testing.T) {
			x := aMember(t)
			x.b.Learner.Curator.Embedder = alike{}

			warranty := onlyHereLine("The warranty of a boiler of kind %d is thirty months from the day of sale.")
			second := filepath.Join(places.Office(x.b.Root), "List 2027.txt")

			agree := func() {
				all, err := x.b.DB.LessonsByStatus(learning.StatusProposed, 100)
				if err != nil {
					t.Fatal(err)
				}

				for _, l := range all {
					x.decide(l, true)
				}
			}

			x.publish(text(warranty))
			agree()

			if _, err := x.admin.PublishToOffice(library.Document, written(t, filepath.Join(t.TempDir(), "List 2027.txt"), text(warranty))); err != nil {
				t.Fatal(err)
			}

			x.b.OfficeRound(context.Background())
			soon(t, 20*time.Second, "the second document was not read", func() bool {
				return x.b.passageIdx.arrived.Load() == 0 && inTheIndex(t, x.b, second)
			})
			readAll(x.b)
			agree()

			if n := believing(t, x.b, warranty); n != 1 {
				t.Fatalf("remembered %d times", n)
			}

			if how == "changed" {
				x.publish(text(onlyHereLine("The price list of boilers of kind %d is no longer in force this year.")))
			} else {
				x.takeOut()
			}

			if n := believing(t, x.b, warranty); n != 1 {
				t.Errorf("remembered %d times", n)
			}

			all, _ := x.b.DB.LessonsByStatus(learning.StatusProposed, 100)
			if slices.ContainsFunc(all, func(l store.Lesson) bool { return l.Confidence == store.Unsaid }) {
				t.Errorf("asked whether to keep what is still said: %+v", all)
			}

			x.leave()

			if n := believing(t, x.b, warranty); n != 0 {
				t.Error("believed with no office")
			}
		})
	}
}

// withNoGuides is newlyInstalled without the program's own guides, which are
// read along at every step and say nothing here.
func withNoGuides(t *testing.T) *Brain {
	t.Helper()

	b := quietBrain(t)
	itsOwnFolder(t, b)

	return b
}

// onlyHereLine is a line with a number no other document of this process has.
func onlyHereLine(format string) string { return fmt.Sprintf(format, onlyOnce.Add(1)) }

func believing(t *testing.T, b *Brain, line string) int {
	t.Helper()

	all, err := b.DB.AllFacts()
	if err != nil {
		t.Fatal(err)
	}

	n := 0

	for _, f := range all {
		if tail(f.Content) == line {
			n++
		}
	}

	return n
}

// away is a model for the memory that can stop answering.
type away struct {
	alike
	is *atomic.Bool

	// asked runs before each text, with it.
	asked func(string)
}

func (e away) Embed(ctx context.Context, text string) ([]float32, error) {
	if e.asked != nil {
		e.asked(text)
	}

	if e.is.Load() {
		return nil, errors.New("connection refused")
	}

	return e.alike.Embed(ctx, text)
}

// A document that changed while the memory's model did not answer: what was
// believed stays until there is something in its place, and it is learned
// from once the model is back. Rounds without it leave nothing behind.
func TestAChangeReadWithNoModelIsLearnedWhenItIsBack(t *testing.T) {
	d := changingDocuments(t)["their own"](t)

	var gone atomic.Bool

	d.b.Learner.Curator.Embedder = away{is: &gone}

	d.save(text(lift300, cleaned))
	gone.Store(true)
	d.save(text(lift410, cleaned))
	d.want("with no model", []string{lift300, cleaned}, nil, nil)

	lines := func() int {
		all, err := d.b.DB.LinesTurnedAway(d.source)
		if err != nil {
			t.Fatal(err)
		}

		validated, _ := d.b.DB.LessonsByStatus(learning.StatusValidated, 1000)

		return len(all) + len(validated)
	}

	before := lines()

	for range 5 {
		readAll(d.b)
	}

	if after := lines(); after != before {
		t.Errorf("five rounds with no model put %d lines more on record", after-before)
	}

	gone.Store(false)
	readAll(d.b)
	d.want("the model is back", []string{lift410, cleaned}, nil, nil)

	if d.b.readingRound(context.Background()) {
		t.Error("it is read again and again")
	}
}

// A new document at such a moment, and one of another place whose lines only
// wait for a yes.
func TestANewDocumentReadWithNoModelIsNotLost(t *testing.T) {
	d := changingDocuments(t)["their own"](t)

	var gone atomic.Bool

	gone.Store(true)

	d.b.Learner.Curator.Embedder = away{is: &gone}
	d.save(text(lift300))
	d.want("with no model", nil, nil, nil)
	gone.Store(false)
	readAll(d.b)
	d.want("the model is back", []string{lift300}, nil, nil)
}

// The power goes while a changed document is being learned: a copy of the
// files as they were at that moment is opened as the next start would.
func TestAReadingCutByAPowerCutIsDoneAgain(t *testing.T) {
	d := changingDocuments(t)["their own"](t)

	var (
		never atomic.Bool
		cut   bool
	)

	copied := filepath.Join(t.TempDir(), "brain.sqlite")

	d.b.Learner.Curator.Embedder = away{is: &never, asked: func(text string) {
		if cut || !strings.Contains(text, "410") {
			return
		}

		cut = true

		for _, end := range []string{"", "-wal"} {
			raw, err := os.ReadFile(d.b.DBPath + end)
			if err != nil {
				t.Error(err)
			}

			if err := os.WriteFile(copied+end, raw, 0o600); err != nil {
				t.Error(err)
			}
		}
	}}

	d.save(text(lift300, cleaned))
	d.save(text(lift410, cleaned))

	if !cut {
		t.Fatal("the moment never came")
	}

	db, err := store.Open(copied)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	seen, err := db.SourcesSeenAt("")
	if err != nil {
		t.Fatal(err)
	}

	if _, done := seen[d.source]; done {
		t.Error("after the cut the document counts as read")
	}
}

// A line at which the model stops answering, and answers again after the next
// question: it is let be after a few times, and holds up nothing behind it.
func TestOneLineDoesNotHoldUpAFolder(t *testing.T) {
	b := withNoGuides(t)
	b.ollama.BaseURL = "http://127.0.0.1:9"

	model := &falling{at: "poisoned"}
	b.Learner.Curator.Embedder = model

	folder := places.Knowledge(b.Root)
	good := onlyHereLine("The warranty of a lamp of kind %d is thirty months from the day of sale.")
	beside := onlyHereLine("The delivery of a lamp of kind %d takes three days to any town.")

	written(t, filepath.Join(folder, "a.txt"), text(good))
	written(t, filepath.Join(folder, "z.txt"), text(onlyHereLine("A poisoned line about the lamps of kind %d that no model can take in."), beside))
	savedAgain(t, filepath.Join(folder, "z.txt"), text(onlyHereLine("A poisoned line about the lamps of kind %d that no model can take in."), beside)) // the newest

	for range 40 {
		b.readingRound(context.Background())
	}

	if believing(t, b, good) != 1 || believing(t, b, beside) != 1 || model.fell > 2*learning.MostMisses {
		t.Errorf("believed %d and %d, the model fell %d times", believing(t, b, good), believing(t, b, beside), model.fell)
	}
}

type falling struct {
	alike
	at   string
	hurt bool
	fell int
}

func (e *falling) Embed(ctx context.Context, text string) ([]float32, error) {
	if strings.Contains(text, e.at) {
		e.hurt = true
		e.fell++

		return nil, errors.New("EOF")
	}

	if e.hurt {
		e.hurt = false

		return nil, errors.New("EOF")
	}

	return e.alike.Embed(ctx, text)
}
