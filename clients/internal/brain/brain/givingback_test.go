package brain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/office"
)

// agreedText is what a document says, in sentences of its own: the same
// one in a fourth document is taken for a form and not learned from.
func agreedText(about string) string {
	return "Монтажът на " + about + " в жилище струва 180 евро без данък добавена стойност.\n\n" +
		"Профилактиката на " + about + " се прави всяка пролет и струва 45 евро.\n\n" +
		"Всяка оферта за " + about + " важи тридесет дни от датата на издаване.\n"
}

// inAnOffice makes b a member of the world's office, with its own folder
// protected and learned from as in the running program.
func inAnOffice(t *testing.T, w *officeWorld, admin, b *Brain) {
	t.Helper()

	w.join(admin, b, "Maria", office.Member, false)
	b.ollama.BaseURL = "http://127.0.0.1:9" // no model server, whatever runs here
	b.Learner.Curator.Embedder = fixedEmbedder{}

	itsOwnFolder(t, b)
}

// itsOwnFolder says whose folder the program runs in. One brain runs in a
// process: a brain made after b takes its place, so b takes it again.
func itsOwnFolder(t *testing.T, b *Brain) {
	t.Helper()

	protect.OwnFolder(b.Root)
	learning.SetBrainRoot(b.Root)
	t.Cleanup(func() { protect.OwnFolder(""); learning.SetBrainRoot("") })
}

// readAll goes on with rounds of reading until one has nothing to do.
func readAll(b *Brain) {
	for range 30 {
		if !b.readingRound(context.Background()) {
			return
		}
	}
}

// waitingFromSource is the cards of one document.
func waitingFromSource(t *testing.T, b *Brain, source string) []store.Lesson {
	t.Helper()

	all, err := b.DB.LessonsByStatus(learning.StatusProposed, 100)
	if err != nil {
		t.Fatal(err)
	}

	return slices.DeleteFunc(all, func(l store.Lesson) bool { return l.Source != source })
}

func setFor[T any](t *testing.T, what *T, value T) {
	t.Helper()

	was := *what
	*what = value

	t.Cleanup(func() { *what = was })
}

// aReader puts a pdftotext first on the path that writes down each time it
// is asked, and says what the document holds while works is there; otherwise
// it does the rest.
func aReader(t *testing.T, rest string) (opened func() int, works string) {
	t.Helper()

	bin := t.TempDir()
	log := filepath.Join(bin, "opened")
	works = written(t, filepath.Join(bin, "works"), "")

	script := "#!/bin/sh\necho x >> '" + log + "'\n" +
		"if [ -e '" + works + "' ]; then for f; do [ -f \"$f\" ] && exec tail -n +2 \"$f\"; done; fi\n" + rest + "\n"
	if err := os.WriteFile(filepath.Join(bin, "pdftotext"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	return func() int {
		raw, _ := os.ReadFile(log)

		return strings.Count(string(raw), "x")
	}, works
}

// tookBack is a document of the office that is back, with everything it says
// agreed to before it went.
func tookBack(t *testing.T, b *Brain, name string) (path string, facts []int64) {
	t.Helper()

	holds := "%PDF-1.4\n" + agreedText(name)
	path = written(t, filepath.Join(places.Office(b.Root), name+".pdf"), holds)

	said := learning.ReadContents(context.Background(), learning.ContentsWanted([]learning.Document{{Path: path}}), "Alex")
	if len(said) != 3 {
		t.Fatalf("the document says %+v", said)
	}

	for _, o := range said {
		id, err := b.DB.AddFactFrom("document", o.Content, o.Source, []float32{1, 0})
		if err != nil {
			t.Fatal(err)
		}

		facts = append(facts, id)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	b.forgetOfficeGone()

	for _, id := range facts {
		if living(t, b, id) {
			t.Fatal("a line outlived its document")
		}
	}

	written(t, path, holds)

	return path, facts
}

/*
 * A document that is back is opened once a round for all that was agreed
 * from it, also when it does not open: it was opened again for every line
 * (third review, 26.12.2026: 3 lines of a slow PDF held the reading a
 * minute and a half).
 */
func TestADocumentThatIsBackIsOpenedOnceARound(t *testing.T) {
	opened, works := aReader(t, "exit 1")

	w := newOfficeWorld(t)
	b := w.brain()
	inAnOffice(t, w, w.start(3), b)

	_, facts := tookBack(t, b, "котел")

	if err := os.Remove(works); err != nil {
		t.Fatal(err)
	}

	before := opened()
	b.giveBackOffice(context.Background())

	if n := opened() - before; n != 1 {
		t.Errorf("opened %d times in one round for %d lines", n, len(facts))
	}
}

/*
 * Documents that hang hold a round only for as long as the whole step may
 * take, and each is given up after a few tries, until it changes or its
 * person asks to read again. What was agreed is kept, and comes back when
 * the document opens.
 */
func TestDocumentsThatHangHoldTheReadingForALimitedTime(t *testing.T) {
	opened, works := aReader(t, "exec sleep 100")

	setFor(t, &giveBackEach, 300*time.Millisecond)
	setFor(t, &giveBackFor, 500*time.Millisecond)

	w := newOfficeWorld(t)
	b := w.brain()
	inAnOffice(t, w, w.start(3), b)

	var facts []int64

	paths := make([]string, 3)
	for i := range paths {
		var ids []int64

		paths[i], ids = tookBack(t, b, fmt.Sprintf("бойлер %d", i))
		facts = append(facts, ids...)
	}

	if err := os.Remove(works); err != nil {
		t.Fatal(err)
	}

	for round := range 12 {
		began := time.Now()
		b.giveBackOffice(context.Background())

		// The tries of one document are 300 ms each: all three, for each
		// of their lines, would be 2.7 s.
		if took := time.Since(began); took > 1500*time.Millisecond {
			t.Errorf("round %d took %s", round, took)
		}
	}

	settled := opened()
	b.giveBackOffice(context.Background())

	if n := opened(); n != settled {
		t.Errorf("still opened after 12 rounds: %d, then %d", settled, n)
	}

	// One is written again, and all of them open now.
	written(t, works, "")
	written(t, paths[0], "%PDF-1.4\n"+agreedText("бойлер 0")+"\n")
	b.giveBackOffice(context.Background())

	if n := opened(); n != settled+1 {
		t.Errorf("%d opened after one changed", n-settled)
	}

	if !living(t, b, facts[0]) || !living(t, b, facts[2]) || living(t, b, facts[3]) {
		t.Errorf("after one changed: %v %v %v", living(t, b, facts[0]), living(t, b, facts[2]), living(t, b, facts[3]))
	}

	// "Read again" gives the others their tries again.
	if _, err := b.ReadDocumentsAgain(); err != nil {
		t.Fatal(err)
	}

	b.giveBackOffice(context.Background())

	for _, id := range facts {
		if !living(t, b, id) {
			t.Errorf("line %d did not come back with its document", id)
		}
	}
}

/*
 * What was agreed in one office is not believed in another because that one
 * has a document of the same name that says the same: it is asked about as
 * new, and the person's own correction stays with the first. Back in the
 * first office it comes back.
 */
func TestWhatWasAgreedInOneOfficeStaysInIt(t *testing.T) {
	ctx := context.Background()

	first := newOfficeWorld(t)
	admin := first.start(3)
	b := first.brain()
	inAnOffice(t, first, admin, b)

	path := filepath.Join(places.Office(b.Root), "Цени 2027.txt")
	source := "reading:" + learning.Portable(path)

	publish := func(from *Brain) {
		t.Helper()

		if _, err := from.PublishToOffice(library.Document, written(t, filepath.Join(t.TempDir(), "Цени 2027.txt"), agreedText("термопомпа"))); err != nil {
			t.Fatal(err)
		}

		b.OfficeRound(ctx)
		soon(t, 20*time.Second, "the document was not read", func() bool { return b.passageIdx.arrived.Load() == 0 && inTheIndex(t, b, path) })
		readAll(b)
	}

	publish(admin)

	cards := waitingFromSource(t, b, source)
	if len(cards) < 2 {
		t.Fatalf("the document put %d lines on cards", len(cards))
	}

	agreed, err := b.decideLesson(ctx, cards[0].ID, true, true)
	if err != nil {
		t.Fatal(err)
	}

	second, err := b.decideLesson(ctx, cards[1].ID, true, true)
	if err != nil {
		t.Fatal(err)
	}

	mine, err := b.CorrectFact(ctx, second.FactID, "My words about the first office.")
	if err != nil {
		t.Fatal(err)
	}

	if mine, err = b.CorrectFact(ctx, mine, "My words about the first office, better."); err != nil {
		t.Fatal(err)
	}

	if err := b.LeaveOffice(false); err != nil {
		t.Fatal(err)
	}

	// Of the same issuer: a second world would take its key's place.
	other := &officeWorld{t: t, issuer: first.issuer, folder: t.TempDir(), now: first.clock()}
	otherAdmin := other.start(3)
	itsOwnFolder(t, b)
	other.join(otherAdmin, b, "Maria", office.Member, false)
	publish(otherAdmin)

	if living(t, b, agreed.FactID) || living(t, b, mine) {
		t.Errorf("believed in another office: the line %v, the correction %v", living(t, b, agreed.FactID), living(t, b, mine))
	}

	asked := waitingFromSource(t, b, source)

	for _, c := range cards[:2] {
		at := slices.IndexFunc(asked, func(l store.Lesson) bool { return l.Content == c.Content })
		if at < 0 {
			t.Errorf("the other office's line is neither believed nor asked about: %q", c.Content)

			continue
		}

		// A yes to it is worth something, also where the first office's
		// line had been corrected.
		if got, err := b.decideLesson(ctx, asked[at].ID, true, true); err != nil || !living(t, b, got.FactID) {
			t.Errorf("%q was agreed to and is not believed: %v", c.Content, err)
		}
	}

	if err := b.LeaveOffice(false); err != nil {
		t.Fatal(err)
	}

	first.join(admin, b, "Maria", office.Member, false)
	b.OfficeRound(ctx)
	soon(t, 20*time.Second, "the document was not read", func() bool { return b.passageIdx.arrived.Load() == 0 && inTheIndex(t, b, path) })
	readAll(b)

	if !living(t, b, agreed.FactID) || !living(t, b, mine) {
		t.Errorf("back in the first office: the line %v, the correction %v", living(t, b, agreed.FactID), living(t, b, mine))
	}

	facts, err := b.DB.FactsFromSource(source)
	if err != nil {
		t.Fatal(err)
	}

	// The line and the correction, and nothing of the other office's.
	if len(facts) != 2 {
		t.Errorf("believed from the document in the first office: %+v", facts)
	}
}
