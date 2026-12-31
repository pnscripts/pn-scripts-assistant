package brain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * A document that changed is learned from again (queue item
 * ASSISTANT-CHANGED-DOCUMENT-1227): what it no longer says is not believed,
 * what it says now is asked about or, from the knowledge folder, taken in.
 * What its person agreed to or corrected is not taken away without a word.
 */

// aChanging is a document in one of the three places it can be.
type aChanging struct {
	t      *testing.T
	b      *Brain
	source string
	asks   bool // its lines wait for a yes
	save   func(text string)
	member *member
}

func changingDocuments(t *testing.T) map[string]func(*testing.T) *aChanging {
	t.Helper()

	onDisk := func(t *testing.T, folder func(b *Brain) string, asks bool) *aChanging {
		b := newlyInstalled(t)
		b.ollama.BaseURL = "http://127.0.0.1:9"
		path := filepath.Join(folder(b), "Rates.txt")

		return &aChanging{t: t, b: b, asks: asks, source: "reading:" + learning.Portable(path), save: func(text string) {
			if _, err := os.Stat(path); err != nil {
				written(t, path, text)
			} else {
				savedAgain(t, path, text)
			}

			readAll(b)
		}}
	}

	open := map[string]func(*testing.T) *aChanging{
		"the office's": func(t *testing.T) *aChanging {
			x := aMember(t)

			return &aChanging{t: t, b: x.b, source: x.source, asks: true, member: x, save: x.publish}
		},
		"their own": func(t *testing.T) *aChanging {
			return onDisk(t, func(b *Brain) string { return places.Knowledge(b.Root) }, false)
		},
		"elsewhere": func(t *testing.T) *aChanging {
			return onDisk(t, func(b *Brain) string {
				folder := t.TempDir()
				if _, err := places.Watch(b.Root, folder, "Papers", "documents"); err != nil {
					t.Fatal(err)
				}

				return folder
			}, true)
		},
	}

	// Each has sentences of its own: one in several documents of this
	// process is taken for a form's.
	for where, one := range open {
		open[where] = func(t *testing.T) *aChanging {
			d := one(t)
			save, building := d.save, fmt.Sprintf("building %d", onlyOnce.Add(1))
			d.save = func(text string) { save(strings.ReplaceAll(text, "our building", building)) }

			return d
		}
	}

	return open
}

var aBuilding = regexp.MustCompile(`building (?:\d+|an older file|a file of tomorrow)`)

func (d *aChanging) believed() []string {
	d.t.Helper()

	facts, err := d.b.DB.FactsFromSource(d.source)
	if err != nil {
		d.t.Fatal(err)
	}

	var out []string
	for _, f := range facts {
		out = append(out, tail(f.Content))
	}

	slices.Sort(out)

	return out
}

// waiting is the cards about the document: its lines, and what it no longer
// says.
func (d *aChanging) waiting() (says, unsaid []store.Lesson) {
	d.t.Helper()

	all, err := d.b.DB.LessonsByStatus(learning.StatusProposed, 100)
	if err != nil {
		d.t.Fatal(err)
	}

	for _, l := range all {
		switch {
		case l.Source == d.source:
			says = append(says, l)
		case l.Source == store.CorrectedFrom+d.source && l.Confidence == store.Unsaid:
			unsaid = append(unsaid, l)
		}
	}

	return says, unsaid
}

func (d *aChanging) decide(l store.Lesson, yes bool) LessonDecision {
	d.t.Helper()

	out, err := d.b.decideLesson(context.Background(), l.ID, yes, true)
	if err != nil {
		d.t.Fatal(err)
	}

	return out
}

// agreeToAll says yes to every line on a card.
func (d *aChanging) agreeToAll() {
	d.t.Helper()

	says, _ := d.waiting()
	for _, l := range says {
		d.decide(l, true)
	}
}

// want compares what is believed and what waits.
func (d *aChanging) want(when string, believed, says, unsaid []string) {
	d.t.Helper()

	s, u := d.waiting()

	for _, c := range []struct {
		what      string
		got, want []string
	}{{"believed", d.believed(), believed}, {"asked", tails(s), says}, {"asked whether to keep", tails(u), unsaid}} {
		slices.Sort(c.want)

		if !slices.Equal(c.got, c.want) {
			d.t.Errorf("%s: %s\n   is %q\n want %q", when, c.what, c.got, c.want)
		}
	}
}

func tail(line string) string {
	if _, said, ok := strings.Cut(line, ", says: "); ok {
		line = said
	}

	return aBuilding.ReplaceAllString(line, "our building")
}

func tails(lessons []store.Lesson) []string {
	var out []string
	for _, l := range lessons {
		out = append(out, tail(l.Content))
	}

	slices.Sort(out)

	return out
}

const (
	lift300 = "The yearly service of the lift in our building costs 300 euro without tax."
	lift410 = "The yearly service of the lift in our building costs 410 euro without tax."
	lift520 = "The yearly service of the lift in our building costs 520 euro without tax."
	cleaned = "The stairs of our building are cleaned on every second Friday of the month."
)

func text(lines ...string) string { return strings.Join(lines, "\n\n") + "\n" }

func TestAChangedDocumentIsLearnedFromAgain(t *testing.T) {
	for where, open := range changingDocuments(t) {
		// ifAsks is what holds only where its lines wait for a yes.
		ifAsks := func(d *aChanging, lines ...string) []string {
			if d.asks {
				return lines
			}

			return nil
		}

		t.Run(where+", a new price", func(t *testing.T) {
			d := open(t)
			d.save(text(lift300, cleaned))
			d.agreeToAll()
			d.want("read", []string{lift300, cleaned}, nil, nil)

			d.save(text(lift410, cleaned))

			if !d.asks {
				d.want("changed", []string{lift410, cleaned}, nil, nil)

				return
			}

			d.want("changed", []string{cleaned}, []string{lift410}, []string{lift300})

			says, unsaid := d.waiting()
			if len(says) != 1 || len(unsaid) != 1 {
				return
			}

			if got := d.decide(says[0], true); got.Status != learning.StatusPromoted {
				t.Errorf("the new price: %+v", got)
			}

			d.decide(unsaid[0], false)
			d.want("answered", []string{lift410, cleaned}, nil, nil)

			// The old price again: agreed to once and let go since, so it is
			// asked about (theirword_test.go).
			d.save(text(lift300, cleaned))
			d.want("changed back", []string{cleaned}, []string{lift300}, []string{lift410})
		})

		t.Run(where+", a card nobody answered", func(t *testing.T) {
			d := open(t)
			if !d.asks {
				t.Skip("nothing of it waits on a card")
			}

			d.save(text(lift300))
			old, _ := d.waiting()
			d.save(text(lift410))
			d.want("changed", nil, []string{lift410}, nil)

			if len(old) == 1 {
				if out, err := d.b.decideLesson(context.Background(), old[0].ID, true, true); err != nil || out.NotKept != learning.NotKeptNoLongerSaid {
					t.Errorf("a yes to the old card: %+v %v", out, err)
				}
			}

			d.want("after it", nil, []string{lift410}, nil)
		})

		t.Run(where+", a line its person corrected", func(t *testing.T) {
			const mine = "The lift costs us 290 euro, by our own contract."

			d := open(t)
			d.save(text(lift300, cleaned))
			d.agreeToAll()

			facts, err := d.b.DB.FactsFromSource(d.source)
			if err != nil {
				t.Fatal(err)
			}

			for _, f := range facts {
				if tail(f.Content) == lift300 {
					if _, err := d.b.CorrectFact(context.Background(), f.ID, mine); err != nil {
						t.Fatal(err)
					}
				}
			}

			// Another line changed: the correction stands.
			d.save(text(lift300, cleaned, lift520))
			d.want("beside it", append([]string{mine, cleaned}, map[bool][]string{false: {lift520}}[d.asks]...), ifAsks(d, lift520), nil)

			// Its line changed: asked, and kept for good.
			d.save(text(lift410, cleaned))

			_, unsaid := d.waiting()
			if got := tails(unsaid); !slices.Contains(got, mine) || slices.Contains(d.believed(), mine) {
				t.Fatalf("asked whether to keep %q, believed %q", got, d.believed())
			}

			for _, l := range unsaid {
				d.decide(l, tail(l.Content) == mine)
			}

			d.save(text(lift520, cleaned))

			if _, unsaid := d.waiting(); !slices.Contains(d.believed(), mine) || slices.Contains(tails(unsaid), mine) {
				t.Errorf("kept, and the document changed again: believed %q, asked %q", d.believed(), tails(unsaid))
			}
		})

		t.Run(where+", changed back before the answer", func(t *testing.T) {
			d := open(t)
			d.save(text(lift300, cleaned))
			d.agreeToAll()
			d.save(text(lift410, cleaned))
			d.save(text(lift300, cleaned))
			d.want("back", []string{lift300, cleaned}, nil, nil)
		})

		// Only the first sentences are learned: new ones above it do not make
		// the document say a line no longer.
		t.Run(where+", more put in front", func(t *testing.T) {
			d := open(t)
			d.save(text(lift300, cleaned))
			says, _ := d.waiting()

			if d.asks {
				d.decide(says[0], true) // the lift; the other card waits on
			}

			var above []string
			for _, in := range []string{"garden", "cellar", "roof", "garage", "laundry", "attic"} {
				above = append(above, fmt.Sprintf("The %s of our building is looked after by the caretaker every week.", in))
			}

			d.save(text(append(slices.Clone(above), strings.Repeat("Page. ", 9000), lift300, cleaned)...))

			got := d.believed()
			if !slices.Contains(got, lift300) || slices.Contains(got, cleaned) == d.asks {
				t.Errorf("believed %q", got)
			}

			says, unsaid := d.waiting()
			if len(unsaid) != 0 {
				t.Errorf("asked whether to keep %q", tails(unsaid))
			}

			for _, l := range says {
				if tail(l.Content) == cleaned {
					if got := d.decide(l, true); got.Status != learning.StatusPromoted {
						t.Errorf("a yes to a card the document still says: %+v", got)
					}
				}
			}

			if !slices.Contains(d.believed(), cleaned) {
				t.Errorf("believed %q", d.believed())
			}

			// And when it is gone from there, it is.
			d.save(text(above...))

			if got := d.believed(); slices.Contains(got, lift300) || slices.Contains(got, cleaned) {
				t.Errorf("gone, and believed %q", got)
			}

			if _, unsaid := d.waiting(); len(unsaid) != len(ifAsks(d, lift300, cleaned)) {
				t.Errorf("gone, and asked whether to keep %q", tails(unsaid))
			}
		})

		t.Run(where+", only saved", func(t *testing.T) {
			d := open(t)
			d.save(text(lift300, cleaned))
			d.agreeToAll()

			for range 5 {
				d.save(text(lift300, cleaned))
			}

			d.want("saved five times", []string{lift300, cleaned}, nil, nil)
		})

		t.Run(where+", emptied", func(t *testing.T) {
			d := open(t)
			d.save(text(lift300))
			d.agreeToAll()
			d.save("\n")

			if slices.Contains(d.believed(), lift300) {
				t.Errorf("believed %q", d.believed())
			}

			if _, unsaid := d.waiting(); len(unsaid) != len(ifAsks(d, lift300)) {
				t.Errorf("asked whether to keep %q", tails(unsaid))
			}
		})
	}
}

// What it was when it was read decides, not the clock: a newer file with an
// older date is read, one dated in the future is read once.
func TestAChangeIsSeenByTheFileAndNotByTheClock(t *testing.T) {
	d := changingDocuments(t)["their own"](t)
	path := filepath.Join(places.Knowledge(d.b.Root), "Rates.txt")

	d.save(text(lift300))

	for what, at := range map[string]time.Time{"an older file": time.Now().AddDate(-1, 0, 0), "a file of tomorrow": time.Now().AddDate(0, 0, 1)} {
		line := map[string]string{"an older file": lift410, "a file of tomorrow": lift520}[what]
		written(t, path, strings.ReplaceAll(text(line), "our building", "building "+what))

		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}

		readAll(d.b)
		d.want(what, []string{line}, nil, nil)

		if d.b.readingRound(context.Background()) {
			t.Errorf("%s is read again and again", what)
		}
	}
}

// A brain of an earlier version does not know how a file was when it was
// read: then the time says it.
func TestADocumentChangedBeforeTheUpdateIsReadToo(t *testing.T) {
	d := changingDocuments(t)["their own"](t)
	d.save(text(lift300))

	if err := d.b.DB.SetReadMark(d.source, store.Mark{}); err != nil {
		t.Fatal(err)
	}

	d.save(text(lift410))
	d.want("after the update", []string{lift410}, nil, nil)
}

// The office is left while a card asks whether to keep a line: nothing of it
// stays, and it is asked again in the same office. What was kept comes back.
func TestAskingWhetherToKeepLeavesWithTheOffice(t *testing.T) {
	for _, answered := range []bool{false, true} {
		d := changingDocuments(t)["the office's"](t)
		d.save(text(lift300, cleaned))
		d.agreeToAll()
		d.save(text(lift410, cleaned))

		_, unsaid := d.waiting()
		if len(unsaid) != 1 {
			t.Fatalf("%q", tails(unsaid))
		}

		if answered {
			d.decide(unsaid[0], true)
		}

		d.member.leave()
		d.want("left", nil, nil, nil)

		d.member.returns()

		if answered {
			d.want("back, kept", []string{lift300, cleaned}, []string{lift410}, nil)
		} else {
			d.want("back, asked again", []string{cleaned}, []string{lift410}, []string{lift300})
		}

		d.member.moveOn()
		d.member.publish(anotherText("асансьор"))

		if got := d.believed(); slices.Contains(got, lift300) || slices.Contains(got, cleaned) {
			t.Errorf("in another office: %q", got)
		}
	}
}

// Taken out of the library and published again with another price: asked too.
func TestADocumentThatComesBackChangedAsks(t *testing.T) {
	d := changingDocuments(t)["the office's"](t)
	d.save(text(lift300, cleaned))
	d.agreeToAll()
	d.member.takeOut()
	d.want("taken out", nil, nil, nil)
	d.save(text(lift410, cleaned))
	d.want("back", []string{cleaned}, []string{lift410}, []string{lift300})
}

// The office's line and their own copy's are each remembered, whichever was
// read first, so either stays without the other.
func TestTheOfficesLineOutlivesTheirOwnCopy(t *testing.T) {
	for _, ownFirst := range []bool{true, false} {
		x := aMember(t)
		x.b.Learner.Curator.Embedder = asMeant{}
		text := onlyHere("помпа")
		own := filepath.Join(places.Knowledge(x.b.Root), "Мои цени.txt")

		if ownFirst {
			written(t, own, text)
			readAll(x.b)
		}

		x.publish(text)

		for _, c := range x.cards() {
			if got := x.decide(c, true); got.Status != learning.StatusPromoted {
				t.Errorf("own first %v: %+v", ownFirst, got)
			}
		}

		if !ownFirst {
			written(t, own, text)
			readAll(x.b)
		}

		if err := os.Remove(own); err != nil {
			t.Fatal(err)
		}

		x.b.forgetGoneUnder([]string{x.b.Root})

		office, err := x.b.DB.FactsFromSource(x.source)
		if err != nil || len(office) != 3 {
			t.Errorf("own first %v: with their own copy gone the office's document is known by %d lines (%v)", ownFirst, len(office), err)
		}

		if mine, _ := x.b.DB.FactsFromSource("reading:" + learning.Portable(own)); len(mine) != 0 {
			t.Errorf("own first %v: believed from a copy that is gone: %+v", ownFirst, mine)
		}
	}
}

// Corrected, and the office takes its document back and publishes it put
// right: the correction is what it says, once, and nothing is asked.
func TestPutRightWhileItWasAwayAsksNothing(t *testing.T) {
	for _, away := range []bool{true, false} {
		d := changingDocuments(t)["the office's"](t)
		d.save(text(lift300, cleaned))
		d.agreeToAll()

		facts, err := d.b.DB.FactsFromSource(d.source)
		if err != nil {
			t.Fatal(err)
		}

		for _, f := range facts {
			if tail(f.Content) == lift300 {
				if _, err := d.b.CorrectFact(context.Background(), f.ID, strings.Replace(f.Content, "300", "410", 1)); err != nil {
					t.Fatal(err)
				}
			}
		}

		if away {
			d.member.takeOut()
			d.want("taken out", nil, nil, nil)
		}

		d.save(text(lift410, cleaned))
		d.want("put right", []string{lift410, cleaned}, nil, nil)
		d.save(text(lift410, cleaned, "Page."))
		d.want("saved again", []string{lift410, cleaned}, nil, nil)
	}
}
