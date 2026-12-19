package seat

import (
	"io"
	"sort"
	"time"

	"pn-scripts-assistant/internal/business/audit"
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

		return 0, nil
	}

	if k.held != "" || k.away {
		k.mu.Unlock()

		return 0, nil
	}

	folder, seat, key, cursor := k.st.Folder, k.st.Seat, k.seatKey(), k.st.Deeds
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

	wroteEvents, wroteDeed, wrote := 0, cursor, 0

	err := k.within(k.longWait(), func() error {
		if err := office.Reachable(folder); err != nil {
			return err
		}

		for _, it := range all {
			e := audit.Event{}

			if it.deed != nil {
				e = audit.Event{Kind: audit.Tool, What: it.deed.Tool, Outcome: it.deed.Outcome, Summary: it.deed.Summary}
			} else {
				e = audit.Event{Kind: it.event.Kind, What: it.event.What, Outcome: it.event.Outcome, Summary: it.event.Summary}
			}

			if _, err := audit.Append(folder, seat, key, e, it.at); err != nil {
				return err
			}

			wrote++

			if it.deed != nil {
				wroteDeed = it.deed.ID
			} else {
				wroteEvents++
			}
		}

		return nil
	})

	// What was written is taken off the queue even when a later line
	// failed. Not when the step did not come back in time: what it wrote
	// is not known then, and a line twice is better than a line lost.
	if err == nil || Why(err) != FolderAway || wrote > 0 {
		k.mu.Lock()

		if k.st != nil && k.st.Seat == seat {
			// The events written are the first ones of the queue.
			if wroteEvents > len(k.st.Lines) {
				wroteEvents = len(k.st.Lines)
			}

			k.st.Lines = append([]waitingLine{}, k.st.Lines[wroteEvents:]...)

			if wroteDeed > k.st.Deeds {
				k.st.Deeds = wroteDeed
			}

			_ = k.save()
		}

		k.mu.Unlock()
	}

	return wrote, err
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

	out := []SeatLog{}

	err = k.within(k.longWait(), func() error {
		if err := office.Reachable(folder); err != nil {
			return err
		}

		for _, s := range seats {
			log := SeatLog{Seat: s.seat.Seat, Name: s.seat.Name, Former: s.former, Lines: []audit.Line{}}

			lines, res, err := audit.Read(folder, s.seat)
			if err != nil {
				log.Error = Why(err)
			} else {
				log.Result = res
				log.Lines = audit.Select(lines, audit.Filter{From: from, Until: until})
			}

			out = append(out, log)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return out, nil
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
