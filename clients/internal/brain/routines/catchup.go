package routines

import "time"

/*
 * Catching up.
 *
 * A routine remembers the last run it took care of (handled). When the
 * engine looks at now, the run due is the latest one at or before now; it
 * is taken once, if it is later than what was handled and than the moment
 * the routine was made. However many runs were missed while the computer
 * was off, one run catches up, for the latest of them: a morning summary
 * for three missed mornings is one summary, not three.
 *
 * A run taken more than Grace after its time is "caught up", and says why:
 * the computer was switched on after that time (off), the assistant was
 * started after it (closed), or neither, so the computer was asleep or the
 * assistant held the run (asleep). The engine adds its own reasons when it
 * held a run on purpose (a question being answered, the quiet hours).
 */

// Grace is how late a run may start and still be on time: the engine wakes
// within a second or two of a run, and a little more under load.
const Grace = 2 * time.Minute

// Why a run started late.
const (
	LateOff    = "off"    // the computer was switched on after the run's time
	LateClosed = "closed" // the assistant was started after it
	LateAsleep = "asleep" // the computer slept (the engine tells it apart, brain/routines.go)
	LateBusy   = "busy"   // the assistant was busy with other work, another automatic task among it
	LateQuiet  = "quiet"  // it waited for the quiet hours (heavy work)
	LateAsked  = "asked"  // it waited for a question to be answered
)

// LateKeys are every reason a late run can carry.
func LateKeys() []string {
	return []string{LateOff, LateClosed, LateAsleep, LateBusy, LateQuiet, LateAsked}
}

// Due is the run to take at now, if any: the latest run at or before now
// that is later than handled and not before made. ok is false when nothing
// is due.
func Due(s Schedule, made, handled, now time.Time) (time.Time, bool) {
	due := s.Last(now)
	if due.IsZero() || due.Before(made) {
		return time.Time{}, false
	}

	if !handled.IsZero() && !due.After(handled) {
		return time.Time{}, false
	}

	return due, true
}

// Late is why a run due at due and started at now is late, or "" when it
// is on time. booted is when the computer was switched on (zero when it
// cannot be told), started when the assistant was. LateAsleep here means
// only "running all along"; the engine says asleep only when it saw the
// computer sleep, and busy otherwise.
func Late(due, now, booted, started time.Time) string {
	if now.Sub(due) <= Grace {
		return ""
	}

	if !booted.IsZero() && booted.After(due) {
		return LateOff
	}

	if !started.IsZero() && started.After(due) {
		return LateClosed
	}

	return LateAsleep
}
