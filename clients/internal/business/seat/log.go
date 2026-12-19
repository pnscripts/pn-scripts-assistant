package seat

import (
	"io"
	"sort"
	"time"

	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/licence"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * The audit log, from one seat: what this seat writes into its own log,
 * and reading the logs.
 *
 * Two sources. The brain's own record of what the assistant did (its
 * deeds), followed by a cursor: the deeds after the cursor are the ones
 * not written yet, so the cursor is their queue and nothing is copied.
 * And the office's own events (joined, a rule changed, something
 * published, an approval asked or given), which wait in the state until
 * written. Both are written in the order they happened, with the time
 * they happened, whenever the folder answers.
 *
 * A crash between a line reaching the folder and the state being written
 * can write that line a second time at the next start; no line is lost.
 */

type waitingLine struct {
	At      time.Time  `json:"at"`
	Kind    audit.Kind `json:"kind"`
	What    string     `json:"what"`
	Outcome string     `json:"outcome"`
	Summary string     `json:"summary"`
}

// MostWaiting is how many of the office's own events wait here at most.
// With the folder away for so long that more gather, the newest are not
// kept, and the log says so in one line when it is written again.
const MostWaiting = 5000

// note keeps an office event to be written. Called with mu held and a
// state. Kept only while the office applies here and keeps a log.
func (k *Keeper) note(kind audit.Kind, what, outcome, summary string, at time.Time) {
	a := k.applied()
	if a == nil || !a.Rules.Audit {
		return
	}

	switch n := len(k.st.Lines); {
	case n < MostWaiting:
		k.st.Lines = append(k.st.Lines, waitingLine{At: office.Stamp(at), Kind: kind, What: what, Outcome: outcome, Summary: summary})
	case n == MostWaiting:
		k.st.Lines = append(k.st.Lines, waitingLine{
			At: office.Stamp(at), Kind: audit.Office, What: "not kept", Outcome: "failed",
			Summary: "More events waited for the office folder than this computer keeps; those after this line were not written down",
		})
	}
}

/*
 * Note keeps an event of the office to be written into this seat's log:
 * a setting changed, a card decided. Nothing is kept when the office does
 * not apply here or keeps no log.
 */
func (k *Keeper) Note(kind audit.Kind, what, outcome, summary string) {
	k.mu.Lock()
	defer k.mu.Unlock()

	k.load()

	if k.st == nil {
		return
	}

	k.note(kind, what, outcome, summary, k.now())
	_ = k.save()
}

// Deed is one line of the brain's record of what the assistant did.
type Deed struct {
	ID      int64
	At      time.Time
	Tool    string
	Outcome string
	Summary string // the program's own sentence about the tool, in English: nothing of the call
}

// Deeds is the brain's record, read forward.
type Deeds interface {
	// After are up to limit deeds with an id above id, oldest first.
	After(id int64, limit int) ([]Deed, error)

	// Latest is the id of the newest deed, 0 when there is none.
	Latest() (int64, error)
}

/*
 * SkipDeeds moves the cursor to the newest deed: called when this computer
 * starts or joins an office, so what the assistant did before is never
 * written into the office's log.
 */
func (k *Keeper) SkipDeeds(src Deeds) {
	if src == nil {
		return
	}

	latest, err := src.Latest()
	if err != nil {
		return
	}

	k.mu.Lock()
	defer k.mu.Unlock()

	k.load()

	if k.st != nil && latest > k.st.Deeds {
		k.st.Deeds = latest
		_ = k.save()
	}
}

// mostAtOnce is how many lines one round writes: a long time away is
// caught up over a few rounds, not in one burst.
const mostAtOnce = 200

/*
 * FlushAudit writes what waits into this seat's log: the office's own
 * events and the deeds after the cursor, in the order they happened. It
 * reports how many lines were written.
 *
 * When the office keeps no log, or does not apply here (its licence is
 * over), nothing is written and nothing waits: the events are dropped
 * and the cursor moves to the newest deed, so a log switched on later
 * begins then. While the folder is away or the office is held, everything
 * waits.
 */
func (k *Keeper) FlushAudit(src Deeds) (int, error) {
	k.mu.Lock()
	k.load()

	if k.st == nil {
		k.mu.Unlock()

		return 0, nil
	}

	a := k.applied()

	if a == nil || !a.Rules.Audit {
		// Somebody waiting to be accepted has nothing to write and keeps
		// nothing; an office that ended stops its log.
		dropped := len(k.st.Lines) > 0
		k.st.Lines = nil
		k.mu.Unlock()

		k.SkipDeeds(src)

		if dropped {
			k.mu.Lock()
			_ = k.save()
			k.mu.Unlock()
		}

		k.sayEnded()

		return 0, nil
	}

	// It applies (again): an end that was said is over.
	if k.st.EndSaid {
		k.st.EndSaid = false
		_ = k.save()
	}

	if k.held != "" || k.away {
		k.mu.Unlock()

		return 0, nil
	}

	folder, seat, key, cursor := k.st.Folder, k.st.Seat, k.seatKey(), k.st.Deeds
	known := audit.Mark{N: k.st.LogN, Hash: k.st.LogHash}
	events := append([]waitingLine{}, k.st.Lines...)
	k.mu.Unlock()

	var deeds []Deed

	if src != nil {
		var err error
		if deeds, err = src.After(cursor, mostAtOnce); err != nil {
			return 0, err
		}
	}

	if len(events)+len(deeds) == 0 {
		return 0, nil
	}

	/*
	 * One list, in the order things happened: the events as they wait and
	 * the deeds by their number, each list kept in its own order and the
	 * two put together by time (a deed before an event of the same
	 * second, since the event is usually about it). So what gets written
	 * is always the first so-many of each, and the cursor and the queue
	 * can say exactly what is left.
	 */
	type item struct {
		at    time.Time
		event *waitingLine
		deed  *Deed
	}

	if len(events) > mostAtOnce {
		events = events[:mostAtOnce]
	}

	var all []item

	for e, d := 0, 0; e < len(events) || d < len(deeds); {
		if d < len(deeds) && (e == len(events) || !events[e].At.Before(deeds[d].At)) {
			all = append(all, item{at: deeds[d].At, deed: &deeds[d]})
			d++

			continue
		}

		all = append(all, item{at: events[e].At, event: &events[e]})
		e++
	}

	// What the step did, handed over when it came back in time. A line
	// that failed ends the step; what was written before it still counts.
	type written struct {
		lines, events int
		deed          int64
		mark          audit.Mark
		failed        error
	}

	got, err := stepIn(k, k.longWait(), func() (written, error) {
		w := written{deed: cursor, mark: known}

		if err := office.Reachable(folder); err != nil {
			return w, err
		}

		for _, it := range all {
			e := audit.Event{}

			if it.deed != nil {
				e = audit.Event{Kind: audit.Tool, What: it.deed.Tool, Outcome: it.deed.Outcome, Summary: it.deed.Summary}
			} else {
				e = audit.Event{Kind: it.event.Kind, What: it.event.What, Outcome: it.event.Outcome, Summary: it.event.Summary}
			}

			_, mark, err := audit.AppendAfter(folder, seat, key, e, it.at, w.mark)
			if err != nil {
				w.failed = err

				return w, nil
			}

			w.mark = mark
			w.lines++

			if it.deed != nil {
				w.deed = it.deed.ID
			} else {
				w.events++
			}
		}

		return w, nil
	}, nil)

	/*
	 * Not when the step did not come back in time: what it wrote is not
	 * known then and nothing of it is read, so nothing is taken off the
	 * queue. A line twice is better than a line lost, and the lines it
	 * did write are the seat's own when the log is next added to
	 * (audit.AppendAfter).
	 */
	if err != nil {
		return 0, err
	}

	k.mu.Lock()

	if k.st != nil && k.st.Seat == seat {
		// The events written are the first ones of the queue.
		if got.events > len(k.st.Lines) {
			got.events = len(k.st.Lines)
		}

		k.st.Lines = append([]waitingLine{}, k.st.Lines[got.events:]...)

		if got.deed > k.st.Deeds {
			k.st.Deeds = got.deed
		}

		k.st.LogN, k.st.LogHash = got.mark.N, got.mark.Hash

		_ = k.save()
	}

	k.mu.Unlock()

	return got.lines, got.failed
}

/*
 * sayEnded writes, once, the last line of a seat that sees its office's
 * licence over: "the office ended on this seat", with the day by this
 * computer's own clock.
 *
 * The end of a licence is judged by each computer's own clock, and a
 * clock turned forward ends the office on that one seat alone: its rules
 * stop there, and nothing in the program can tell that from a true end.
 * What can be done is to say so where the administrator reads it: a seat
 * that ended before the others shows in its log, with the day its clock
 * said. Written when the folder answers; tried again at every round
 * until it is.
 */
func (k *Keeper) sayEnded() {
	k.mu.Lock()

	if k.st == nil || k.st.EndSaid || k.manifest == nil || k.away {
		k.mu.Unlock()

		return
	}

	_, in := k.mine(*k.manifest)
	now := k.clock()

	if !in || !k.manifest.Rules.Audit || licence.Decide(k.lic, now).State != licence.Ended {
		k.mu.Unlock()

		return
	}

	folder, seat, key := k.st.Folder, k.st.Seat, k.seatKey()
	known := audit.Mark{N: k.st.LogN, Hash: k.st.LogHash}
	k.mu.Unlock()

	mark, err := stepIn(k, k.wait(), func() (audit.Mark, error) {
		if err := office.Reachable(folder); err != nil {
			return known, err
		}

		_, mark, err := audit.AppendAfter(folder, seat, key, audit.Event{
			Kind: audit.Office, What: "ended", Outcome: "done",
			Summary: "The office ended on this seat: its licence is over by this computer's clock (" + now.Format("2006-01-02") + ")",
		}, now, known)

		return mark, err
	}, nil)
	if err != nil {
		return
	}

	k.mu.Lock()

	if k.st != nil && k.st.Seat == seat {
		k.st.EndSaid, k.st.LogN, k.st.LogHash = true, mark.N, mark.Hash
		_ = k.save()
	}

	k.mu.Unlock()
}

// SeatLog is one seat's log as it was read and verified.
type SeatLog struct {
	Seat string `json:"seat"`
	Name string `json:"name"`

	// Former is a seat this admin removed: verified with the key it had.
	Former bool `json:"former,omitempty"`

	// Result is whether the log is intact, or where it is broken and why.
	Result audit.Result `json:"result"`

	// Error is the fixed reason when the log could not be read at all.
	Error string `json:"error,omitempty"`

	// Last is when the newest believed line of the whole log was written:
	// a seat that has gone quiet shows here.
	Last time.Time `json:"last,omitempty"`

	// Lines are the believed lines the filter chose.
	Lines []audit.Line `json:"lines"`
}

// LogFilter chooses what of the logs is read.
type LogFilter struct {
	Seat  string // one seat; empty for every seat this computer may read
	First string // first day, YYYY-MM-DD in Place; empty for no limit
	Last  string // last day, the same
	Place *time.Location
}

/*
 * Logs reads and verifies the audit logs. The computer that holds the
 * office's key reads every seat's, the seats it removed among them; every
 * other seat reads its own. A seat's log is read whole and verified whole
 * before the filter chooses lines, so "intact" is about the log and not
 * about the days asked for.
 */
func (k *Keeper) Logs(f LogFilter) ([]SeatLog, error) {
	k.mu.Lock()
	k.load()

	if k.broken != "" {
		k.mu.Unlock()

		return nil, refuse(k.broken, "the office's file in the assistant's folder cannot be used")
	}

	if k.st == nil || k.manifest == nil {
		k.mu.Unlock()

		return nil, refuse(NoOffice, "this computer is in no office")
	}

	folder, me, all := k.st.Folder, k.st.Seat, k.st.AdminKey != ""
	roster := append([]office.Seat{}, k.manifest.Roster...)
	former := append([]office.Seat{}, k.st.Former...)

	// What was seen of each log before: its own, a seat remembers to the
	// line (it wrote them); the others', the computer that reads them all.
	seen := map[string]audit.Mark{}

	for id, mark := range k.st.SeenLogs {
		seen[id] = mark
	}

	if k.st.LogN > 0 {
		seen[me] = audit.Mark{N: k.st.LogN, Hash: k.st.LogHash}
	}

	k.mu.Unlock()

	from, until, err := audit.Days(f.First, f.Last, f.Place)
	if err != nil {
		return nil, refuse(Failed, "%s", err.Error())
	}

	type one struct {
		seat   office.Seat
		former bool
	}

	var seats []one

	for _, s := range roster {
		if (all || s.Seat == me) && (f.Seat == "" || f.Seat == s.Seat) {
			seats = append(seats, one{seat: s})
		}
	}

	if all {
		seen := map[string]bool{}

		for _, s := range roster {
			seen[s.Seat] = true
		}

		for _, s := range former {
			if !seen[s.Seat] && (f.Seat == "" || f.Seat == s.Seat) {
				seen[s.Seat] = true
				seats = append(seats, one{seat: s, former: true})
			}
		}
	}

	type read struct {
		logs  []SeatLog
		marks map[string]audit.Mark
	}

	got, err := stepIn(k, k.longWait(), func() (read, error) {
		res := read{logs: []SeatLog{}, marks: map[string]audit.Mark{}}

		if err := office.Reachable(folder); err != nil {
			return res, err
		}

		for _, s := range seats {
			log := SeatLog{Seat: s.seat.Seat, Name: s.seat.Name, Former: s.former, Lines: []audit.Line{}}

			lines, found, err := audit.Read(folder, s.seat)
			if err != nil {
				log.Error = Why(err)
			} else {
				// Shorter than it was the last time it was read here:
				// lines were cut off its end.
				var mark audit.Mark

				log.Result, mark = audit.Against(lines, found, seen[s.seat.Seat])
				log.Lines = audit.Select(lines, audit.Filter{From: from, Until: until})

				if mark.N > 0 {
					res.marks[s.seat.Seat] = mark
				}

				if len(lines) > 0 {
					log.Last = lines[len(lines)-1].At
				}
			}

			res.logs = append(res.logs, log)
		}

		return res, nil
	}, nil)
	if err != nil {
		return nil, err
	}

	// Remembered for the next reading, with the state.
	k.mu.Lock()

	if k.st != nil && k.st.Folder == folder {
		moved := false

		for id, mark := range got.marks {
			if id == me && k.st.LogN > 0 {
				continue
			}

			if k.st.SeenLogs[id] != mark {
				if k.st.SeenLogs == nil {
					k.st.SeenLogs = map[string]audit.Mark{}
				}

				k.st.SeenLogs[id], moved = mark, true
			}
		}

		if moved {
			_ = k.save()
		}
	}

	k.mu.Unlock()

	return got.logs, nil
}

// LogsCSV writes the lines Logs chooses as one table, oldest first, with
// the header in lang ("bg", anything else English).
func (k *Keeper) LogsCSV(w io.Writer, f LogFilter, lang string) error {
	logs, err := k.Logs(f)
	if err != nil {
		return err
	}

	var lines []audit.Line

	names := map[string]string{}

	for _, l := range logs {
		names[l.Seat] = l.Name
		lines = append(lines, l.Lines...)
	}

	sort.SliceStable(lines, func(a, b int) bool {
		if !lines[a].At.Equal(lines[b].At) {
			return lines[a].At.Before(lines[b].At)
		}

		if lines[a].Seat != lines[b].Seat {
			return lines[a].Seat < lines[b].Seat
		}

		return lines[a].N < lines[b].N
	})

	return audit.WriteCSV(w, lines, lang, names)
}
