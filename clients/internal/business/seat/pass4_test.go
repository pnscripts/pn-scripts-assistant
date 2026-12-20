package seat

import (
	"os"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/business/office"
)

/*
 * The fourth review of 2.0.0: counting what leaving does not keep.
 */

// slowDeeds is a record whose reading past the first page waits for a
// word: a very large record, read while somebody else asks the Keeper.
type slowDeeds struct {
	fakeDeeds
	from    int64 // reading after this id waits
	reading chan struct{}
	goOn    chan struct{}
	once    sync.Once
}

func (s *slowDeeds) After(id int64, limit int) ([]Deed, error) {
	if id >= s.from {
		s.once.Do(func() { close(s.reading) })
		<-s.goOn
	}

	return s.fakeDeeds.After(id, limit)
}

// Review pass 4, finding 2: leaving with more deeds waiting than are kept
// counts the rest; while it counts, every other call of the Keeper goes
// on (the count is not made with the Keeper's lock held).
func TestCountingWhatLeavingDoesNotKeepHoldsNobody(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	must[Status](t)(admin.SetRules(office.Rules{Audit: true}))
	pat := w.joined(admin, "Pat", office.Member, true)

	deeds := &slowDeeds{from: 1 << 62, reading: make(chan struct{}), goOn: make(chan struct{})}
	pat.SkipDeeds(deeds)
	must[int](t)(pat.FlushAudit(deeds))

	parked := w.folder + ".away"
	if err := os.Rename(w.folder, parked); err != nil {
		t.Fatal(err)
	}

	pat.Refresh()

	for i := 0; i < MostWaiting+10; i++ {
		deeds.list = append(deeds.list, Deed{ID: int64(100 + i), At: w.now.Add(time.Duration(i) * time.Millisecond), Tool: "read_file", Outcome: "done", Summary: "Reads a file."})
	}

	deeds.from = deeds.list[MostWaiting-1].ID

	left := make(chan error, 1)

	go func() { left <- pat.LeaveWith(false, deeds) }()

	select {
	case <-deeds.reading:
	case <-time.After(10 * time.Second):
		t.Fatal("leaving never counted what it does not keep")
	}

	asked := make(chan Status, 1)

	go func() { asked <- pat.Status() }()

	waited := false

	select {
	case <-asked:
	case <-time.After(3 * time.Second):
		waited = true

		t.Error("another call waited for the count")
	}

	close(deeds.goOn)

	if err := <-left; err != nil {
		t.Fatal(err)
	}

	if waited {
		<-asked
	}

	if !pat.Owes() {
		t.Fatal("nothing owed after leaving while away")
	}

	pat.mu.Lock()
	o := pat.owed[len(pat.owed)-1]
	pat.mu.Unlock()

	if n := len(o.Lines); n != MostWaiting+2 || o.Lines[n-1].What != "left" || o.Lines[n-2].What != "not kept" {
		t.Fatalf("%d lines owed, the last %+v", n, o.Lines[max(0, n-2):])
	}

	if s := o.Lines[len(o.Lines)-2].Summary; s[:len("10 lines were not kept")] != "10 lines were not kept" {
		t.Errorf("the line in their place: %q", s)
	}
}

// countingDeeds counts in one asking and says how often it was read.
type countingDeeds struct {
	fakeDeeds
	pages, counts int
}

func (c *countingDeeds) After(id int64, limit int) ([]Deed, error) {
	c.pages++

	return c.fakeDeeds.After(id, limit)
}

func (c *countingDeeds) CountAfter(id int64) (int, error) {
	c.counts++

	n := 0

	for _, d := range c.list {
		if d.ID > id {
			n++
		}
	}

	return n, nil
}

// Finding 2: a record that can count is asked once, not read page by page.
func TestWhatIsNotKeptIsCountedInOneAsking(t *testing.T) {
	c := &countingDeeds{}
	for i := 0; i < MostWaiting+2500; i++ {
		c.list = append(c.list, Deed{ID: int64(10 + i)})
	}

	got, _ := c.After(0, MostWaiting)
	c.pages = 0

	if n := moreThan(c, got); n != 2500 || c.counts != 1 || c.pages != 0 {
		t.Errorf("counted %d in %d askings and %d pages", n, c.counts, c.pages)
	}
}

// What was read before the lock still says what waits when the log moved
// on by less than was read, and not when it moved past all of it.
func TestWhatWaitedIsReadAgainWhenTheLogMovedPastIt(t *testing.T) {
	w := waiting{read: true, from: 10, deeds: []Deed{{ID: 11}, {ID: 12}, {ID: 13}}, more: 4}

	for cursor, want := range map[int64]int{10: 3, 11: 2, 12: 1} {
		if !w.fits(cursor) {
			t.Errorf("cursor %d: does not fit", cursor)
		}

		if got, more := w.since(cursor); len(got) != want || more != 4 || (want > 0 && got[0].ID != cursor+1) {
			t.Errorf("cursor %d: %v, %d", cursor, got, more)
		}
	}

	for _, cursor := range []int64{9, 13, 40} {
		if w.fits(cursor) {
			t.Errorf("cursor %d fits", cursor)
		}
	}

	if (waiting{}).fits(0) || (waiting{read: true, from: 5}).fits(6) {
		t.Error("nothing read, or nothing waited, fits a moved cursor")
	}
}
