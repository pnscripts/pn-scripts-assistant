package seat

import (
	"crypto/ed25519"
	"path/filepath"
	"time"

	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/licence"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * What a seat still owes its office's log after it is no longer a seat of
 * it, or while its state is not whole.
 *
 * Leaving takes effect at once: the state's file and the seat's place in
 * the store are cleared, and no rule of the office applies any more. But
 * the office folder may be away at that moment (a laptop at home), and
 * then the line "left" and the lines of what was done while the folder
 * was away would never be written: the administrator would see a seat
 * that went quiet. So what is still to be said is kept in the store's
 * marker row, beside (never inside) whatever office this brain is a seat
 * of by then: the seat and its key, the folder and where it really was,
 * the last line the seat wrote, and the lines, "left" last. It is written
 * at later rounds when that folder answers, and cleared when it was.
 *
 * Only what the log would have held: nothing is kept when the office kept
 * no log or did not apply when its person left. Kept for OwedFor at most:
 * a folder that never answers again (a laptop that left the company) is
 * not asked for ever.
 *
 * The same row says, for a seat whose state is not whole (marker.go) and
 * whose licence is over by this computer's clock, the one line "ended":
 * the state that would have said it is gone, the marker's data says it.
 */

// OwedFor is how long what a seat owes a log is kept for a folder that
// does not answer.
const OwedFor = 30 * 24 * time.Hour

// owed is what one seat still has to write into one office's log.
type owed struct {
	Seat    string        `json:"seat"`
	SeatKey string        `json:"seat_key"`
	Folder  string        `json:"folder"`
	Real    string        `json:"real,omitempty"`
	Known   audit.Mark    `json:"known"`
	Since   time.Time     `json:"since"`
	Lines   []waitingLine `json:"lines"`
}

func (o owed) key() ed25519.PrivateKey {
	key, _ := office.PrivateFromText(o.SeatKey)

	return key
}

func (o owed) valid() bool {
	return office.ValidID(o.Seat) && len(o.key()) > 0 && filepath.IsAbs(o.Folder) && len(o.Lines) > 0
}

/*
 * together is the events that wait and the deeds not written yet as one
 * list, in the order things happened: each list in its own order, the two
 * put together by time (a deed before an event of the same second, since
 * the event is usually about it).
 */
func together(events []waitingLine, deeds []Deed) []waitingLine {
	all := make([]waitingLine, 0, len(events)+len(deeds))

	for e, d := 0, 0; e < len(events) || d < len(deeds); {
		if d < len(deeds) && (e == len(events) || !events[e].At.Before(deeds[d].At)) {
			all = append(all, waitingLine{At: deeds[d].At, Kind: audit.Tool, What: deeds[d].Tool, Outcome: deeds[d].Outcome, Summary: deeds[d].Summary})
			d++

			continue
		}

		all = append(all, events[e])
		e++
	}

	return all
}

// Owes is whether something is still to be written into the log of an
// office this computer left, or of one whose state is not whole. Cheap:
// the background round asks it.
func (k *Keeper) Owes() bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	k.load()

	return len(k.owed) > 0 || k.endToSay(k.now())
}

// endToSay is whether a seat whose state is not whole sees its licence
// over and has not said so. Called with mu held.
func (k *Keeper) endToSay(now time.Time) bool {
	f := k.fall

	return k.st == nil && f != nil && !f.endSaid && f.manifest.Rules.Audit && licence.Decide(f.lic, f.clock(now)).State == licence.Ended
}

/*
 * SayOwed writes what this computer still owes a log, where the folder
 * answers, and reports how many lines were written. What was written is
 * taken off; what was not waits for the next round.
 */
func (k *Keeper) SayOwed() int {
	k.mu.Lock()
	k.load()

	now := k.now()

	if f := k.fall; k.st == nil && f != nil && k.doc != nil {
		switch state := licence.Decide(f.lic, f.clock(now)); {
		case k.endToSay(now):
			// A seat whose state is not whole and whose licence is over by
			// this computer's clock: its last line, from the marker's data.
			at := f.clock(now)

			k.owed = append(k.owed, owed{
				Seat: f.seat, SeatKey: office.PrivateText(f.key), Folder: f.folder, Real: f.real, Since: now,
				Lines: []waitingLine{{
					At: office.Stamp(at), Kind: audit.Office, What: "ended", Outcome: "done",
					Summary: "The office ended on this seat: its licence is over by this computer's clock (" + at.Format("2006-01-02") + ")",
				}},
			})

			f.endSaid, k.doc.EndSaid = true, true
			_ = k.putMarker()
		case state.Works && f.endSaid:
			// It applies again: an end that was said is over.
			f.endSaid, k.doc.EndSaid = false, false
			_ = k.putMarker()
		}
	}

	list := append([]owed{}, k.owed...)
	k.mu.Unlock()

	total := 0

	for _, o := range list {
		// Too old to wait for: the folder never answered.
		if now.Sub(o.Since) > OwedFor {
			k.paid(o, len(o.Lines), o.Known)

			continue
		}

		lines := o.Lines
		if len(lines) > mostAtOnce {
			lines = lines[:mostAtOnce]
		}

		type written struct {
			n    int
			mark audit.Mark
		}

		key := o.key()

		got, err := stepIn(k, k.wait(), func() (written, error) {
			w := written{mark: o.Known}

			if err := reachAt(o.Folder, o.Real); err != nil {
				return w, err
			}

			for _, l := range lines {
				_, mark, err := audit.AppendAfter(o.Folder, o.Seat, key, audit.Event{Kind: l.Kind, What: l.What, Outcome: l.Outcome, Summary: l.Summary}, l.At, w.mark)
				if err != nil {
					return w, nil
				}

				w.mark = mark
				w.n++
			}

			return w, nil
		}, nil)

		// Not when the step did not come back in time: what it wrote is
		// not known, so nothing is taken off (a line twice is better than
		// a line lost).
		if err != nil || got.n == 0 {
			continue
		}

		k.paid(o, got.n, got.mark)

		total += got.n
	}

	return total
}

// paid takes the first n lines off what is owed for o. Its own lock.
func (k *Keeper) paid(o owed, n int, mark audit.Mark) {
	k.mu.Lock()
	defer k.mu.Unlock()

	for i := range k.owed {
		at := &k.owed[i]

		if at.Seat != o.Seat || at.Folder != o.Folder || !at.Since.Equal(o.Since) || len(at.Lines) != len(o.Lines) {
			continue
		}

		at.Lines, at.Known = append([]waitingLine{}, at.Lines[n:]...), mark

		if len(at.Lines) == 0 {
			k.owed = append(k.owed[:i:i], k.owed[i+1:]...)
		}

		break
	}

	_ = k.putMarker()
}
