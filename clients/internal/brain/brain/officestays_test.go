package brain

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * What is known from an office's documents stays in that office, and nothing
 * of it is believed once the office is left (fourth review, 27.12.2026).
 */

// member is a brain in an office with one document in its library.
type member struct {
	t                *testing.T
	world            *officeWorld
	admin, b         *Brain
	path, source, id string
}

func aMember(t *testing.T) *member {
	t.Helper()

	w := newOfficeWorld(t)
	x := &member{t: t, world: w, admin: w.start(3), b: w.brain()}
	inAnOffice(t, w, x.admin, x.b)

	x.path = filepath.Join(places.Office(x.b.Root), "Цени 2027.txt")
	x.source = "reading:" + learning.Portable(x.path)

	return x
}

func (x *member) comesOver() {
	x.t.Helper()

	x.b.OfficeRound(context.Background())
	soon(x.t, 20*time.Second, "the document was not read", func() bool {
		return x.b.passageIdx.arrived.Load() == 0 && inTheIndex(x.t, x.b, x.path)
	})
	readAll(x.b)
}

func (x *member) publish(text string) {
	x.t.Helper()

	x.world.at(x.world.clock().Add(time.Minute))

	e, err := x.admin.PublishToOffice(library.Document, written(x.t, filepath.Join(x.t.TempDir(), "Цени 2027.txt"), text))
	if err != nil {
		x.t.Fatal(err)
	}

	x.id = e.ID
	x.comesOver()
}

func (x *member) takeOut() {
	x.t.Helper()

	x.world.at(x.world.clock().Add(time.Minute))

	if err := x.admin.RemoveFromOfficeLibrary(x.id); err != nil {
		x.t.Fatal(err)
	}

	x.b.OfficeRound(context.Background())
	readAll(x.b)
}

func (x *member) leave() {
	x.t.Helper()

	if !x.b.Office.Has() {
		return
	}

	if err := x.b.LeaveOffice(false); err != nil {
		x.t.Fatal(err)
	}
}

// moveOn leaves the office for another one, of the same licence issuer.
func (x *member) moveOn() {
	x.t.Helper()

	x.leave()

	x.world = &officeWorld{t: x.t, issuer: x.world.issuer, folder: x.t.TempDir(), now: x.world.clock()}
	x.admin = x.world.start(3)
	itsOwnFolder(x.t, x.b)
	x.b.Office.Now = x.world.clock
	x.world.join(x.admin, x.b, "Maria", office.Member, false)
}

func (x *member) cards() []store.Lesson {
	x.t.Helper()

	return waitingFromSource(x.t, x.b, x.source)
}

func (x *member) card(line string) (store.Lesson, bool) {
	x.t.Helper()

	all := x.cards()

	at := slices.IndexFunc(all, func(l store.Lesson) bool { return store.SameWording(l.Content, line) })
	if at < 0 {
		return store.Lesson{}, false
	}

	return all[at], true
}

func (x *member) decide(l store.Lesson, yes bool) LessonDecision {
	x.t.Helper()

	d, err := x.b.decideLesson(context.Background(), l.ID, yes, true)
	if err != nil {
		x.t.Fatal(err)
	}

	return d
}

func (x *member) believes(line string) bool {
	x.t.Helper()

	facts, err := x.b.DB.FactsFromSource(x.source)
	if err != nil {
		x.t.Fatal(err)
	}

	return slices.ContainsFunc(facts, func(f store.Fact) bool { return store.SameWording(f.Content, line) })
}

// anotherText says nothing of what agreedText says.
func anotherText(about string) string {
	return "Гаранцията на всяка " + about + " е двадесет и четири месеца от деня на продажбата.\n\n" +
		"Сервизът за " + about + " работи от понеделник до петък между девет и осемнадесет часа.\n\n" +
		"Доставката на " + about + " до адрес в града е безплатна за всички наши клиенти.\n"
}

/*
 * Whatever a person did with a line in one office, a document of the same
 * name that says the same in another office is asked about as new, a yes
 * there counts, and back in the first office it is as it was.
 */
func TestWhatAPersonDecidedInOneOfficeIsNotDecidedInAnother(t *testing.T) {
	const mine = "My own words for the first office."

	for _, c := range []struct {
		name     string
		republic bool // the first office replaces the document before
	}{
		{"agree", false}, {"correct", false}, {"forget", false}, {"decline", false},
		{"agree", true}, {"correct", true}, {"forget", true}, {"decline", true},
	} {
		name := c.name
		if c.republic {
			name += ", then the document says something else"
		}

		t.Run(name, func(t *testing.T) {
			x := aMember(t)
			about := "машина " + strings.ReplaceAll(name, ",", "")
			x.publish(agreedText(about))

			first := x.cards()[0]
			line := first.Content
			d := x.decide(first, c.name != "decline")

			switch c.name {
			case "correct":
				if _, err := x.b.CorrectFact(context.Background(), d.FactID, mine); err != nil {
					t.Fatal(err)
				}
			case "forget":
				if err := x.b.ForgetFact(d.FactID); err != nil {
					t.Fatal(err)
				}
			}

			if c.republic {
				x.takeOut()
				x.publish(anotherText(about))
			}

			was, world, admin := *x, x.world, x.admin

			x.moveOn()
			x.publish(agreedText(about))

			if x.believes(line) || x.believes(mine) {
				t.Error("believed in another office with nobody asked")
			}

			card, asked := x.card(line)
			if !asked {
				t.Fatal("not asked about in another office")
			}

			if got := x.decide(card, true); got.FactID == 0 || !living(t, x.b, got.FactID) {
				t.Errorf("the yes in another office kept nothing: %+v", got)
			}

			// Back in the first office.
			x.leave()

			*x = was
			world.at(world.clock().Add(time.Hour))
			x.b.Office.Now = world.clock
			world.join(admin, x.b, "Maria", office.Member, false)

			if c.republic {
				x.takeOut()
				x.publish(agreedText(about))
			} else {
				x.comesOver()
			}

			_, asked = x.card(line)

			switch c.name {
			case "agree":
				if !x.believes(line) || asked {
					t.Errorf("back: believed %v, asked %v", x.believes(line), asked)
				}
			case "correct":
				// After a version without the line too: nobody answered
				// whether to keep it, and the document says the line again
				// (TestAChangedDocumentIsLearnedFromAgain).
				if x.believes(line) || !x.believes(mine) || asked {
					t.Errorf("back: the line %v, the correction %v, asked %v", x.believes(line), x.believes(mine), asked)
				}
			default:
				if x.believes(line) || asked {
					t.Errorf("back: believed %v, asked %v", x.believes(line), asked)
				}
			}
		})
	}
}

// The office is left while a document that is back is being opened.
func TestLeavingWhileADocumentOpensLeavesNothingBelieved(t *testing.T) {
	opened, works := aReader(t, "exit 1")

	w := newOfficeWorld(t)
	b := w.brain()
	inAnOffice(t, w, w.start(3), b)
	_, facts := tookBack(t, b, "горелка")

	// Reads the document, and says what it read only when it may.
	may := filepath.Join(filepath.Dir(works), "may")
	log := filepath.Join(filepath.Dir(works), "opened")

	script := "#!/bin/sh\nfor f; do [ -f \"$f\" ] && { exec 3<\"$f\"; echo x >> '" + log + "'\n" +
		"n=0; while [ ! -e '" + may + "' ] && [ $n -lt 200 ]; do sleep 0.05; n=$((n+1)); done; tail -n +2 <&3; exit 0; }; done\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(works), "pdftotext"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	before := opened()
	done := make(chan struct{})

	go func() {
		defer close(done)
		b.giveBackOffice(context.Background())
	}()

	soon(t, 10*time.Second, "the document was not opened", func() bool { return opened() > before })

	if err := b.LeaveOffice(false); err != nil {
		t.Fatal(err)
	}

	written(t, may, "")
	<-done

	for _, id := range facts {
		if living(t, b, id) {
			t.Errorf("line %d is believed after the office was left", id)
		}
	}
}

// leavesWhileEmbedding leaves the office while a yes is being stored.
type leavesWhileEmbedding struct {
	fixedEmbedder
	leave func()
}

func (e leavesWhileEmbedding) Embed(ctx context.Context, text string) ([]float32, error) {
	e.leave()

	return e.fixedEmbedder.Embed(ctx, text)
}

func TestAYesWhileLeavingKeepsNothing(t *testing.T) {
	for _, on := range []bool{false, true} {
		x := aMember(t)
		x.publish(agreedText(fmt.Sprintf("колектор %v", on)))
		card := x.cards()[0]

		x.b.Learner.Curator.Embedder = leavesWhileEmbedding{leave: func() {
			x.b.Learner.Curator.Embedder = fixedEmbedder{}

			// To no office, or already in the next one.
			if on {
				x.moveOn()
			} else {
				x.leave()
			}
		}}

		got := x.decide(card, true)
		if got.FactID != 0 || got.NotKept == "" {
			t.Errorf("into another office %v: the yes is said to be kept: %+v", on, got)
		}

		if n, err := x.b.DB.LivingSources(); err != nil || slices.ContainsFunc(n, func(s string) bool { return strings.Contains(s, "Цени 2027") }) {
			t.Errorf("into another office %v: still believed: %v %v", on, n, err)
		}
	}
}

// What was forgotten in the office is not brought back after leaving it.
func TestAForgottenLineIsNotBroughtBackAfterLeaving(t *testing.T) {
	x := aMember(t)
	x.publish(agreedText("вентилатор"))

	d := x.decide(x.cards()[0], true)
	if err := x.b.ForgetFact(d.FactID); err != nil {
		t.Fatal(err)
	}

	x.leave()

	if err := x.b.BringBackFact(d.FactID); err == nil {
		t.Error("said to be brought back")
	}

	if living(t, x.b, d.FactID) {
		t.Error("believed without its office")
	}
}

/*
 * A brain that is in that state already: a line of an office's document is
 * believed, the office was left, its folder is gone. A round takes it back,
 * also while the reading is paused, and so does a start.
 */
func TestALineLeftBelievedAfterLeavingIsTakenBack(t *testing.T) {
	for _, start := range []bool{false, true} {
		x := aMember(t)
		x.publish(agreedText(fmt.Sprintf("помпа %v", start)))
		x.leave()

		id, err := x.b.DB.AddFactFrom("document", "A line that stayed.", x.source, []float32{1, 0})
		if err != nil {
			t.Fatal(err)
		}

		if err := x.b.PauseDocuments(true); err != nil {
			t.Fatal(err)
		}

		if start {
			x.b.tidyOfficeLeftovers()
		} else {
			x.b.readingRound(context.Background())
		}

		if living(t, x.b, id) {
			t.Errorf("start %v: still believed", start)
		}
	}
}

// What waited on a card is asked again when its document is back: the
// office was left and joined again, or the document was taken out and
// published again.
func TestCardsComeBackWithTheirDocument(t *testing.T) {
	for _, rejoin := range []bool{true, false} {
		x := aMember(t)
		text := agreedText(fmt.Sprintf("филтър %v", rejoin))
		x.publish(text)

		before := len(x.cards())
		if before < 2 {
			t.Fatalf("%d cards", before)
		}

		if rejoin {
			x.leave()
		} else {
			x.takeOut()
		}

		if n := len(x.cards()); n != 0 {
			t.Errorf("rejoin %v: %d cards of a document that is not here", rejoin, n)
		}

		if rejoin {
			x.world.join(x.admin, x.b, "Maria", office.Member, false)
			x.comesOver()
		} else {
			x.publish(text)
		}

		if n := len(x.cards()); n != before {
			t.Errorf("rejoin %v: %d cards before, %d after", rejoin, before, n)
		}
	}
}

// Documents that say at once that they do not open do not keep the one
// behind them waiting for ever.
func TestDocumentsThatDoNotOpenKeepNoOtherWaiting(t *testing.T) {
	_, works := aReader(t, "exit 1")

	w := newOfficeWorld(t)
	b := w.brain()
	inAnOffice(t, w, w.start(3), b)

	for i := range 6 {
		tookBack(t, b, fmt.Sprintf("а%d", i))
	}

	_, good := tookBack(t, b, "последен")

	script := "#!/bin/sh\nfor f; do case \"$f\" in *последен*) exec tail -n +2 \"$f\";; esac; done\nsleep 0.2; exit 1\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(works), "pdftotext"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	// The real proportions: a try under a tenth of its time is a quick one.
	setFor(t, &giveBackEach, 5*time.Second)
	setFor(t, &giveBackFor, time.Second)

	for range 6 {
		b.giveBackOffice(context.Background())
	}

	if !living(t, b, good[0]) {
		t.Error("the document that opens never had its turn")
	}
}

// A document that was being read into the index when the office was left.
func TestNothingOfTheOfficeStaysInTheIndexAfterLeaving(t *testing.T) {
	x := aMember(t)
	x.publish(agreedText("термостат"))
	x.leave()

	if _, err := x.b.DB.IndexDocumentWhy(0, x.path, 5, time.Now(), nil, store.ReasonNoText); err != nil {
		t.Fatal(err)
	}

	if err := x.b.PauseDocuments(true); err != nil {
		t.Fatal(err)
	}

	x.b.readingRound(context.Background())

	if inTheIndex(t, x.b, x.path) {
		t.Error("still in the index")
	}
}

// An office left before the brain wrote down whose library it had: what was
// agreed there is not the next office's either.
func TestAnOfficeLeftBeforeItsNumberWasKeptIsNotTheNextOne(t *testing.T) {
	x := aMember(t)
	x.publish(agreedText("бобина"))
	line := x.cards()[0]
	d := x.decide(line, true)

	if _, err := x.b.CorrectFact(context.Background(), d.FactID, "Corrected in the first office."); err != nil {
		t.Fatal(err)
	}

	x.leave()

	// As such a brain is: nothing says which office it was.
	raw, err := sql.Open("sqlite", x.b.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()

	if _, err := raw.Exec(`DELETE FROM brain_identity WHERE name = 'library_office'`); err != nil {
		t.Fatal(err)
	}

	x.b.tidyOfficeLeftovers()
	x.moveOn()
	x.publish(agreedText("бобина"))

	card, asked := x.card(line.Content)
	if !asked {
		t.Fatal("not asked about in the next office")
	}

	if got := x.decide(card, true); got.FactID == 0 {
		t.Errorf("the yes kept nothing: %+v", got)
	}
}

// The office is left while its documents are coming over: the copy that is
// under way does not leave them here.
func TestLeavingWhileDocumentsComeOverLeavesNone(t *testing.T) {
	x := aMember(t)

	x.world.at(x.world.clock().Add(time.Minute))

	if _, err := x.admin.PublishToOffice(library.Document, written(t, filepath.Join(t.TempDir(), "Цени 2027.txt"), agreedText("реле"))); err != nil {
		t.Fatal(err)
	}

	left := make(chan error, 1)
	mkdir := x.b.Office.Mkdir

	var once sync.Once

	x.b.Office.Mkdir = func(dir string) error {
		once.Do(func() {
			go func() { left <- x.b.LeaveOffice(false) }()

			for until := time.Now().Add(5 * time.Second); x.b.Office.Has() && time.Now().Before(until); {
				time.Sleep(5 * time.Millisecond)
			}
		})

		return mkdir(dir)
	}

	x.b.OfficeRound(context.Background())

	if err := <-left; err != nil {
		t.Fatal(err)
	}

	x.b.OfficeRound(context.Background())

	if x.b.Office.Has() {
		t.Fatal("still in the office")
	}

	if _, err := os.Lstat(OfficeMirror(x.b.Root)); !os.IsNotExist(err) {
		t.Errorf("the library of the office that was left is still here (%v)", err)
	}
}

// The next office's library waits for a bite of learning that may still hold
// what the office before said, and comes over at the round after it.
func TestTheNextOfficeWaitsForTheBiteUnderWay(t *testing.T) {
	x := aMember(t)
	x.publish(agreedText("щуцер"))
	x.moveOn()

	x.b.readingMu.Lock()
	x.world.at(x.world.clock().Add(time.Minute))

	if _, err := x.admin.PublishToOffice(library.Document, written(t, filepath.Join(t.TempDir(), "Цени 2027.txt"), anotherText("щуцер"))); err != nil {
		x.b.readingMu.Unlock()
		t.Fatal(err)
	}

	// As if the first round of the new office came while it is at work.
	if err := x.b.DB.SwitchLibraryOffice("the one before", learning.Portable(OfficeMirror(x.b.Root))+"/"); err != nil {
		t.Fatal(err)
	}

	x.b.OfficeRound(context.Background())

	_, err := os.Lstat(x.path)
	x.b.readingMu.Unlock()

	if !os.IsNotExist(err) {
		t.Error("the next office's document came over in the middle of a bite")
	}

	x.comesOver()

	if len(x.cards()) == 0 {
		t.Error("the next office's document was not read after it")
	}
}
