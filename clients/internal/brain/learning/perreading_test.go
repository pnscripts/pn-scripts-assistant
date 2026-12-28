package learning

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"pn-scripts-assistant/internal/brain/store"
)

// readingTest is a brain with a knowledge folder, whose readings go into
// memory without a person, and the Worker that reads into it.
type readingTest struct {
	t      *testing.T
	w      *Worker
	db     *store.DB
	root   string
	source string
}

func newReadingTest(t *testing.T) *readingTest {
	t.Helper()

	root := t.TempDir()
	SetBrainRoot(root)
	t.Cleanup(func() { SetBrainRoot("") })

	if err := os.MkdirAll(filepath.Join(root, "knowledge"), 0o700); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(root, "knowledge", "office.md")
	if err := os.WriteFile(path, []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}

	w := testWorker(t, apart{}, nil)

	return &readingTest{t: t, w: w, db: w.DB, root: root, source: ReadingSource(path)}
}

// read is one reading of the document: every line it says, in one pass.
func (r *readingTest) read(lines ...string) IngestReport {
	r.t.Helper()

	var obs Observations
	for _, l := range lines {
		obs = append(obs, Observation{Content: l, Source: r.source})
	}

	rep, err := r.w.Ingest(context.Background(), obs, nil)
	if err != nil {
		r.t.Fatal(err)
	}

	return rep
}

// believed is what memory holds from the document, sorted.
func (r *readingTest) believed() []string {
	r.t.Helper()

	facts, err := r.db.FactsFromSource(r.source)
	if err != nil {
		r.t.Fatal(err)
	}

	out := []string{}
	for _, f := range facts {
		out = append(out, f.Content)
	}

	sort.Strings(out)

	return out
}

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}

	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}

	return true
}

/*
 * A document read once keeps everything it said (review of interface 2.0
 * step 3, 06.12.2026). Each line of one reading used to retire the lines of
 * the same reading promoted before it, so a document of four lines was
 * remembered as its last line.
 */
func TestEveryFactOfOneReadingIsKept(t *testing.T) {
	r := newReadingTest(t)

	lines := []string{"Office hours are 9 to 6.", "The office is in Plovdiv.", "Invoices go out on the 1st."}

	if rep := r.read(lines...); rep.Promoted != 3 {
		t.Fatalf("one reading of three lines: %+v", rep)
	}

	want := append([]string(nil), lines...)
	sort.Strings(want)

	if got := r.believed(); !same(got, want) {
		t.Fatalf("believed after one reading:\n got %q\nwant %q", got, want)
	}
}

/*
 * The same, for a document outside the knowledge folder: its lines wait for
 * a person, who says yes to each in turn, and every yes is kept.
 */
func TestEveryApprovedLineOfOneReadingIsKept(t *testing.T) {
	w := testWorker(t, apart{}, nil)
	source := "reading:/docs/contract.pdf"

	lines := []string{"contract.pdf says the rent is 900.", "contract.pdf says it ends in May.", "contract.pdf says the deposit is 1800."}

	var obs Observations
	for _, l := range lines {
		obs = append(obs, Observation{Content: l, Source: source})
	}

	if rep, err := w.Ingest(context.Background(), obs, nil); err != nil || rep.Waiting != 3 {
		t.Fatalf("%+v %v", rep, err)
	}

	waiting, _ := w.DB.LessonsByStatus(StatusProposed, 10)
	for _, l := range waiting {
		if id, err := w.Curator.Promote(context.Background(), l); err != nil || id == 0 {
			t.Fatalf("yes to %q: %d %v", l.Content, id, err)
		}
	}

	facts, _ := w.DB.FactsFromSource(source)
	if len(facts) != 3 {
		t.Fatalf("three yeses to one reading left %d believed: %+v", len(facts), facts)
	}
}

// ids is which fact holds each line now believed from the document.
func (r *readingTest) ids() map[string]int64 {
	r.t.Helper()

	facts, err := r.db.FactsFromSource(r.source)
	if err != nil {
		r.t.Fatal(err)
	}

	out := map[string]int64{}
	for _, f := range facts {
		out[f.Content] = f.ID
	}

	return out
}

func sorted(lines ...string) []string {
	out := append([]string(nil), lines...)
	sort.Strings(out)

	return out
}

/*
 * Read again, a document changes in memory only where it changed: the lines
 * it still says keep their facts (and with them how often they were used),
 * a changed line replaces its old wording, a line no longer there goes.
 */
func TestAReadingAgainChangesOnlyWhatChanged(t *testing.T) {
	r := newReadingTest(t)

	r.read("Office hours are 9 to 6.", "The office is in Plovdiv.", "Invoices go out on the 1st.")
	first := r.ids()

	// The same document again: nothing new, nothing gone.
	if rep := r.read("Office hours are 9 to 6.", "The office is in Plovdiv.", "Invoices go out on the 1st."); rep.Promoted != 0 || rep.Duplicates != 3 {
		t.Fatalf("an unchanged reading: %+v", rep)
	}

	if got := r.ids(); len(got) != 3 || got["The office is in Plovdiv."] != first["The office is in Plovdiv."] {
		t.Fatalf("an unchanged reading changed memory: %v, was %v", got, first)
	}

	// One line changed.
	r.read("Office hours are 9 to 5.", "The office is in Plovdiv.", "Invoices go out on the 1st.")

	if got := r.believed(); !same(got, sorted("Office hours are 9 to 5.", "The office is in Plovdiv.", "Invoices go out on the 1st.")) {
		t.Fatalf("after one line changed: %q", got)
	}

	now := r.ids()
	if now["The office is in Plovdiv."] != first["The office is in Plovdiv."] || now["Invoices go out on the 1st."] != first["Invoices go out on the 1st."] {
		t.Errorf("the lines that did not change were made again: %v, was %v", now, first)
	}

	if believed, _ := r.db.Believed(first["Office hours are 9 to 6."]); believed {
		t.Error("the changed line's old wording is still believed")
	}

	// A line taken out, read with no new line at all.
	r.read("Office hours are 9 to 5.", "The office is in Plovdiv.")

	if got := r.believed(); !same(got, sorted("Office hours are 9 to 5.", "The office is in Plovdiv.")) {
		t.Fatalf("after a line was taken out: %q", got)
	}
}

/*
 * A correction keeps its person's wording while the document still says what
 * it corrected, whatever else of the document is read or changes; it goes
 * when the document stops saying that.
 */
func TestACorrectionStandsWhileTheDocumentStillSaysWhatItCorrected(t *testing.T) {
	r := newReadingTest(t)
	ctx := context.Background()

	r.read("Office hours are 9 to 6.", "Pay Ivan Ltd by the 15th.", "The office is in Plovdiv.")

	wrong := r.ids()["Pay Ivan Ltd by the 15th."]
	vec, _ := apart{}.Embed(ctx, "Pay Ivan Ltd by the 10th.")

	corrected, ok, err := r.db.CorrectFact(wrong, "Pay Ivan Ltd by the 10th.", store.CorrectedFrom+r.source, vec)
	if err != nil || !ok {
		t.Fatal(err)
	}

	// Read again with a new line and another changed: the correction stands
	// and the corrected words do not come back.
	r.read("Office hours are 9 to 5.", "Pay Ivan Ltd by the 15th.", "The office is in Plovdiv.", "Parking is behind the building.")

	if believed, _ := r.db.Believed(corrected); !believed {
		t.Fatal("a reading that still says the corrected line replaced the correction")
	}

	if got := r.believed(); !same(got, sorted("Office hours are 9 to 5.", "The office is in Plovdiv.", "Parking is behind the building.", "Pay Ivan Ltd by the 10th.")) {
		t.Fatalf("believed with the correction: %q", got)
	}

	// The document now says something else there: that replaces the
	// correction.
	r.read("Office hours are 9 to 5.", "Pay Ivan Ltd by the 20th.", "The office is in Plovdiv.", "Parking is behind the building.")

	if believed, _ := r.db.Believed(corrected); believed {
		t.Error("the correction stayed after the document stopped saying what it corrected")
	}

	if got := r.ids(); got["Pay Ivan Ltd by the 20th."] == 0 {
		t.Errorf("the new wording was not kept: %v", got)
	}
}

/*
 * A correction made between two yeses to one reading is still standing after
 * the second: the lines of one reading never replace each other or their
 * corrections.
 */
func TestACorrectionBetweenTwoYesesOfOneReadingStands(t *testing.T) {
	w := testWorker(t, apart{}, nil)
	ctx := context.Background()
	source := "reading:/docs/contract.pdf"

	w.Ingest(ctx, Observations{
		{Content: "contract.pdf says the rent is 900.", Source: source},
		{Content: "contract.pdf says it ends in May.", Source: source},
	}, nil)

	waiting, _ := w.DB.LessonsByStatus(StatusProposed, 10)
	if len(waiting) != 2 {
		t.Fatalf("waiting: %+v", waiting)
	}

	rent, err := w.Curator.Promote(ctx, waiting[0])
	if err != nil || rent == 0 {
		t.Fatal(rent, err)
	}

	vec, _ := apart{}.Embed(ctx, "The rent is 950.")

	corrected, ok, err := w.DB.CorrectFact(rent, "The rent is 950.", store.CorrectedFrom+source, vec)
	if err != nil || !ok {
		t.Fatal(err)
	}

	if id, err := w.Curator.Promote(ctx, waiting[1]); err != nil || id == 0 {
		t.Fatal(id, err)
	}

	if believed, _ := w.DB.Believed(corrected); !believed {
		t.Error("the second yes to the same reading replaced the person's correction")
	}
}

/*
 * What its person forgot from a document is not brought back by reading the
 * document again, and the rest of it is kept.
 */
func TestAReadingDoesNotBringBackWhatItsPersonForgot(t *testing.T) {
	r := newReadingTest(t)

	r.read("Office hours are 9 to 6.", "The office is in Plovdiv.", "Invoices go out on the 1st.")

	if done, err := r.db.ForgetBelieved(r.ids()["The office is in Plovdiv."]); err != nil || !done {
		t.Fatal(done, err)
	}

	r.read("Office hours are 9 to 6.", "The office is in Plovdiv.", "Invoices go out on the 1st.", "Parking is behind the building.")

	if got := r.believed(); !same(got, sorted("Office hours are 9 to 6.", "Invoices go out on the 1st.", "Parking is behind the building.")) {
		t.Fatalf("after reading a document again with a forgotten line: %q", got)
	}
}

/*
 * A yes to a line of an older reading, given after the document was read
 * again, keeps it only if the newer reading still says it, and never retires
 * what the newer reading said.
 */
func TestAYesToAnOlderReadingKeepsOnlyWhatTheDocumentStillSays(t *testing.T) {
	w := testWorker(t, apart{}, nil)
	ctx := context.Background()
	source := "reading:/docs/contract.pdf"

	w.Ingest(ctx, Observations{
		{Content: "contract.pdf says the rent is 900.", Source: source},
		{Content: "contract.pdf says it ends in May.", Source: source},
	}, nil)

	older, _ := w.DB.LessonsByStatus(StatusProposed, 10)

	w.Ingest(ctx, Observations{
		{Content: "contract.pdf says the rent is 900.", Source: source},
		{Content: "contract.pdf says it ends in June.", Source: source},
	}, nil)

	all, _ := w.DB.LessonsByStatus(StatusProposed, 10)

	// The rent is on its first card still, so only June waits anew, and May,
	// which the document no longer says, waits no more.
	if len(all) != 2 || all[0].Content != "contract.pdf says the rent is 900." || all[1].Content != "contract.pdf says it ends in June." {
		t.Fatalf("cards after reading again: %+v", all)
	}

	if id, err := w.Curator.Promote(ctx, all[1]); err != nil || id == 0 {
		t.Fatal(id, err)
	}

	// A yes that was on its way when the card went, all the same: "ends in
	// May" is no longer said; "rent is 900" still is.
	if id, err := w.Curator.Promote(ctx, older[1]); err != nil || id != 0 {
		t.Errorf("a yes to May of the older reading made fact %d (%v)", id, err)
	}

	if id, err := w.Curator.Promote(ctx, older[0]); err != nil || id == 0 {
		t.Errorf("a yes to the rent, still said, kept nothing (%v)", err)
	}

	facts, _ := w.DB.FactsFromSource(source)

	var got []string
	for _, f := range facts {
		got = append(got, f.Content)
	}

	sort.Strings(got)

	if !same(got, sorted("contract.pdf says the rent is 900.", "contract.pdf says it ends in June.")) {
		t.Fatalf("believed: %q", got)
	}
}

/*
 * Read again, a document outside the knowledge folder asks its person only
 * about what changed: a line they already said yes to from this same file
 * goes in again without asking.
 */
func TestAReadingAgainAsksOnlyAboutWhatChanged(t *testing.T) {
	w := testWorker(t, apart{}, nil)
	ctx := context.Background()
	source := "reading:/docs/contract.pdf"

	w.Ingest(ctx, Observations{
		{Content: "contract.pdf says the rent is 900.", Source: source},
		{Content: "contract.pdf says it ends in May.", Source: source},
	}, nil)

	waiting, _ := w.DB.LessonsByStatus(StatusProposed, 10)
	for _, l := range waiting {
		w.Curator.Promote(ctx, l)
	}

	rep, err := w.Ingest(ctx, Observations{
		{Content: "contract.pdf says the rent is 900.", Source: source},
		{Content: "contract.pdf says it ends in May.", Source: source},
		{Content: "contract.pdf says the deposit is 1800.", Source: source},
	}, nil)
	if err != nil || rep.Waiting != 1 || rep.Duplicates != 2 {
		t.Fatalf("read again: %+v %v", rep, err)
	}

	// And a line never said yes to from this file still waits.
	other, _ := w.Ingest(ctx, Observations{{Content: "contract.pdf says the rent is 900.", Source: "reading:/docs/other.pdf"}}, nil)
	if other.Waiting != 1 {
		t.Fatalf("another file's line went in without its person: %+v", other)
	}
}

// stopsAfter ends the reading's context after so many embeddings, as a
// question or a shutdown does.
type stopsAfter struct {
	apart
	n      int
	cancel context.CancelFunc
}

func (s *stopsAfter) Embed(ctx context.Context, text string) ([]float32, error) {
	s.n--
	if s.n == 0 {
		s.cancel()
	}

	return s.apart.Embed(ctx, text)
}

/*
 * A reading stopped in the middle of a document leaves that document to be
 * read whole on the next pass: on record in part, it would count as read
 * and its other lines would never be taken in.
 */
func TestAReadingStoppedMidDocumentIsReadAgain(t *testing.T) {
	r := newReadingTest(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	r.w.Curator.Embedder = &stopsAfter{n: 1, cancel: cancel}

	obs := Observations{
		{Content: "Office hours are 9 to 6.", Source: r.source},
		{Content: "The office is in Plovdiv.", Source: r.source},
	}

	// Not taken whole, so not counted as taken.
	if rep, _ := r.w.Ingest(ctx, obs, nil); rep.Seen != 0 || rep.Promoted != 1 {
		t.Fatalf("stopped after the first line: %+v", rep)
	}

	seen, _ := r.db.SourcesSeenAt("")
	if _, read := seen[r.source]; read {
		t.Fatal("a document read in part counts as read")
	}

	r.w.Curator.Embedder = apart{}
	r.read("Office hours are 9 to 6.", "The office is in Plovdiv.")

	if got := r.believed(); !same(got, sorted("Office hours are 9 to 6.", "The office is in Plovdiv.")) {
		t.Fatalf("read whole the next time: %q", got)
	}

	if seen, _ := r.db.SourcesSeenAt(""); seen[r.source].IsZero() {
		t.Error("read whole, it is still waiting to be read again")
	}
}

/*
 * A document outside the knowledge folder that lost lines its person said
 * yes to, read again (after the upgrade, see store's upgrade test), gets them
 * back without asking again: the same file says the same words.
 */
func TestLinesSaidYesToAndLostComeBackWithoutAsking(t *testing.T) {
	w := testWorker(t, apart{}, nil)
	ctx := context.Background()
	source := "reading:/docs/contract.pdf"
	lines := Observations{
		{Content: "contract.pdf says the rent is 900.", Source: source},
		{Content: "contract.pdf says it ends in May.", Source: source},
	}

	w.Ingest(ctx, lines, nil)

	waiting, _ := w.DB.LessonsByStatus(StatusProposed, 10)

	var ids []int64
	for _, l := range waiting {
		id, _ := w.Curator.Promote(ctx, l)
		ids = append(ids, id)
	}

	// What the earlier version did to the first yes.
	if err := w.DB.Supersede(ids[0], ids[1], store.ReadAgainWhy+"/docs/contract.pdf"); err != nil {
		t.Fatal(err)
	}

	rep, err := w.Ingest(ctx, lines, nil)
	if err != nil || rep.Waiting != 0 || rep.Promoted != 1 {
		t.Fatalf("read again: %+v %v", rep, err)
	}

	if facts, _ := w.DB.FactsFromSource(source); len(facts) != 2 {
		t.Fatalf("believed after reading again: %+v", facts)
	}
}

/*
 * A line still waiting on a card from an earlier reading is not put on a
 * second card when the document is read again; the yes to the first card
 * keeps it, and leaves what the newer reading says standing.
 */
func TestALineWaitingFromAnEarlierReadingIsNotAskedTwice(t *testing.T) {
	w := testWorker(t, apart{}, nil)
	ctx := context.Background()
	source := "reading:/docs/contract.pdf"

	w.Ingest(ctx, Observations{
		{Content: "contract.pdf says the rent is 900.", Source: source},
		{Content: "contract.pdf says it ends in May.", Source: source},
	}, nil)

	first, _ := w.DB.LessonsByStatus(StatusProposed, 10)

	// Only the rent is said yes to before the document changes.
	if id, _ := w.Curator.Promote(ctx, first[0]); id == 0 {
		t.Fatal("the rent was not kept")
	}

	rep, _ := w.Ingest(ctx, Observations{
		{Content: "contract.pdf says the rent is 900.", Source: source},
		{Content: "contract.pdf says it ends in May.", Source: source},
		{Content: "contract.pdf says the deposit is 1800.", Source: source},
	}, nil)

	if rep.Waiting != 1 || rep.Rejected != 1 || rep.Duplicates != 1 {
		t.Fatalf("read again with one line on a card already: %+v", rep)
	}

	// The earlier card, then the new one.
	if id, err := w.Curator.Promote(ctx, first[1]); err != nil || id == 0 {
		t.Fatalf("yes to the earlier card: %d %v", id, err)
	}

	waiting, _ := w.DB.LessonsByStatus(StatusProposed, 10)
	if len(waiting) != 1 {
		t.Fatalf("cards left: %+v", waiting)
	}

	if id, err := w.Curator.Promote(ctx, waiting[0]); err != nil || id == 0 {
		t.Fatalf("yes to the new card: %d %v", id, err)
	}

	facts, _ := w.DB.FactsFromSource(source)
	if len(facts) != 3 {
		t.Fatalf("believed: %+v", facts)
	}
}

/*
 * Cards of one reading said yes to in any order all stay, and a no to one of
 * them is not asked again when the document is read again.
 */
func TestYesesInAnyOrderStayAndANoIsNotAskedAgain(t *testing.T) {
	w := testWorker(t, apart{}, nil)
	ctx := context.Background()
	source := "reading:/docs/contract.pdf"
	lines := Observations{
		{Content: "contract.pdf says the rent is 900.", Source: source},
		{Content: "contract.pdf says it ends in May.", Source: source},
		{Content: "contract.pdf says the deposit is 1800.", Source: source},
		{Content: "contract.pdf says pets are allowed.", Source: source},
	}

	w.Ingest(ctx, lines, nil)

	cards, _ := w.DB.LessonsByStatus(StatusProposed, 10)

	for _, i := range []int{3, 0, 2} {
		if id, err := w.Curator.Promote(ctx, cards[i]); err != nil || id == 0 {
			t.Fatalf("yes to %q: %d %v", cards[i].Content, id, err)
		}
	}

	if err := w.DB.DeclineLesson(cards[1].ID); err != nil {
		t.Fatal(err)
	}

	if facts, _ := w.DB.FactsFromSource(source); len(facts) != 3 {
		t.Fatalf("three yeses out of order: %+v", facts)
	}

	rep, _ := w.Ingest(ctx, lines, nil)
	if rep.Waiting != 0 || rep.Rejected != 1 || rep.Duplicates != 3 {
		t.Fatalf("read again after three yeses and a no: %+v", rep)
	}
}

// approvesMidway says yes to a card the moment the reading begins to embed,
// as a person can while a newer reading of the document is being taken in.
type approvesMidway struct {
	apart
	yes func()
}

func (a *approvesMidway) Embed(ctx context.Context, text string) ([]float32, error) {
	if a.yes != nil {
		yes := a.yes
		a.yes = nil
		yes()
	}

	return a.apart.Embed(ctx, text)
}

/*
 * A yes to a card of an earlier reading, given while a newer reading of the
 * document is being taken in, keeps the line when the newer reading still
 * says it: the newer reading is on record whole before anything of it is
 * promoted, so the yes never sees half of it (review pass 1, finding 2).
 */
func TestAYesDuringANewerReadingIsKept(t *testing.T) {
	w := testWorker(t, apart{}, nil)
	ctx := context.Background()
	source := "reading:/docs/contract.pdf"
	lines := Observations{
		{Content: "contract.pdf says the rent is 900.", Source: source},
		{Content: "contract.pdf says it ends in May.", Source: source},
	}

	w.Ingest(ctx, lines, nil)

	cards, _ := w.DB.LessonsByStatus(StatusProposed, 10)
	rent, _ := w.Curator.Promote(ctx, cards[0])
	if rent == 0 {
		t.Fatal("the rent was not kept")
	}

	// A version in between did not say it, so the newer reading has it to
	// take in again (what is believed already asks no model).
	if err := w.DB.Retire(rent, store.ReadAgainWhy+"contract.pdf"); err != nil {
		t.Fatal(err)
	}

	var kept int64

	w.Curator.Embedder = &approvesMidway{yes: func() {
		kept, _ = Curator{DB: w.DB, Embedder: apart{}}.Promote(ctx, cards[1])
	}}

	if _, err := w.Ingest(ctx, lines, nil); err != nil {
		t.Fatal(err)
	}

	if kept == 0 {
		t.Fatal("the yes during the newer reading kept nothing")
	}

	if facts, _ := w.DB.FactsFromSource(source); len(facts) != 2 {
		t.Fatalf("believed: %+v", facts)
	}

	if waiting, _ := w.DB.LessonsByStatus(StatusProposed, 10); len(waiting) != 0 {
		t.Fatalf("still on cards: %+v", waiting)
	}
}

/*
 * A web page's lines are worded by a model and differ every time, so a yes
 * to a line of an older reading of a page is kept, not judged as no longer
 * said (review pass 1, finding 4).
 */
func TestAYesToAnOlderReadingOfAPageIsKept(t *testing.T) {
	w := testWorker(t, apart{}, nil)
	ctx := context.Background()
	page := "https://example.com/prices"

	older, _ := w.DB.AddLessonOfReading(0, "The page says the plan costs 10 a month.", StatusProposed, "high", page, 0)
	newer, _ := w.DB.AddLessonOfReading(0, "Per the page, the plan is 10 monthly.", StatusProposed, "high", page, 0)

	for _, id := range []int64{newer, older} {
		l, _ := w.DB.Lesson(id)

		if got, err := w.Curator.PromoteFor(ctx, *l); err != nil || got.ID == 0 {
			t.Fatalf("yes to %q: %+v %v", l.Content, got, err)
		}
	}
}
