package seat

import (
	"sort"
	"strings"
	"time"

	"pn-scripts-assistant/internal/business/approve"
	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * Approvals, from one seat: which calls of this seat's assistant must wait
 * for somebody else, the requests that wait, and (for a seat a rule
 * names) deciding the requests of others.
 *
 * A request is made and kept HERE first, and written into the folder
 * second: with the folder away it waits here and is written when the
 * folder is back, with the time it was really asked. The brain marks the
 * call as waiting before any of that, so a restart at any point finds a
 * call that waits and a request that either reached the folder or will.
 */

// Wait is one rule a call waits under.
type Wait struct {
	Action string `json:"action"`
	Rule   string `json:"rule"`
	Note   string `json:"note,omitempty"`

	// Who are the names of the seats that may approve it, and Seats
	// their ids; both empty when the rule names nobody who is in the
	// office now.
	Who   []string `json:"who"`
	Seats []string `json:"seats"`
}

/*
 * Needs is every rule a call with these actions, made at this seat, waits
 * for somebody else under. Empty when the person's own yes is the end:
 * no office, an office whose rules do not apply now, no rule about these
 * actions, or rules that all name this seat.
 */
func (k *Keeper) Needs(actions []string) []Wait {
	if len(actions) == 0 {
		return nil
	}

	a := k.Applied()
	if a == nil || len(a.Approvals) == 0 {
		return nil
	}

	var out []Wait

	for _, rule := range approve.Needs(a.Approvals, actions, a.Seat.Seat, a.Roster) {
		w := Wait{Action: rule.Action, Rule: rule.ID, Note: rule.Note, Who: []string{}, Seats: []string{}}

		for _, s := range approve.Approvers(rule, a.Roster) {
			if s.Seat != a.Seat.Seat {
				w.Who, w.Seats = append(w.Who, s.Name), append(w.Seats, s.Seat)
			}
		}

		out = append(out, w)
	}

	return out
}

/*
 * WaitsFor says who a call waits for, in English, as the record keeps
 * it: "Ann or Bob", or for several rules "Ann or Bob (send); Vera
 * (purchase)". A page builds its own sentence from the waits.
 */
func WaitsFor(waits []Wait) string {
	var parts []string

	for _, w := range waits {
		who := strings.Join(w.Who, " or ")
		if who == "" {
			who = "somebody the office has not named yet"
		}

		if len(waits) > 1 {
			who += " (" + w.Action + ")"
		}

		parts = append(parts, who)
	}

	return strings.Join(parts, "; ")
}

// Held is a call of this seat that waits for an approval.
type Held struct {
	// Invocation is the brain's own number of the waiting call.
	Invocation int64 `json:"invocation"`

	Request approve.Request `json:"request"`
	Waits   []Wait          `json:"waits"`

	// Written is whether the request is in the office folder yet.
	Written bool `json:"written"`
}

/*
 * Hold makes the request for a call that waits under these rules and keeps
 * it here. Writing it into the folder is Settle's, at once when the folder
 * answers and later when it does not. A call that is held already is given
 * back as it is: one call, one request.
 */
func (k *Keeper) Hold(invocation int64, waits []Wait, tool, summary string) (Held, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	k.load()

	if k.st == nil || k.applied() == nil {
		return Held{}, refuse(NotMember, "this computer is not a seat of an office whose rules apply")
	}

	for _, h := range k.st.Requests {
		if h.Invocation == invocation {
			return h, nil
		}
	}

	var actions []string

	has := map[string]bool{}
	for _, w := range waits {
		has[w.Action] = true
	}

	for _, a := range office.Actions() {
		if has[a] {
			actions = append(actions, a)
		}
	}

	now := k.clock()

	req, err := approve.Ask(k.st.Seat, actions, tool, summary, k.seatKey(), now)
	if err != nil {
		return Held{}, err
	}

	h := Held{Invocation: invocation, Request: req, Waits: waits}
	k.st.Requests = append(k.st.Requests, h)

	// The log says that an approval was asked, of whom and under which
	// number; what was to be approved is the request's, for the approvers.
	k.note(audit.Approval, "asked", "waiting", "Asked "+WaitsFor(waits)+" to approve request "+req.ID, now)

	if err := k.save(); err != nil {
		k.st.Requests = k.st.Requests[:len(k.st.Requests)-1]

		return Held{}, err
	}

	return h, nil
}

// HeldFor is the request a call waits on, when it waits on one.
func (k *Keeper) HeldFor(invocation int64) (Held, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()

	k.load()

	if k.st == nil {
		return Held{}, false
	}

	for _, h := range k.st.Requests {
		if h.Invocation == invocation {
			return h, true
		}
	}

	return Held{}, false
}

// HeldAll are the calls of this seat that wait, oldest first.
func (k *Keeper) HeldAll() []Held {
	k.mu.Lock()
	defer k.mu.Unlock()

	k.load()

	if k.st == nil {
		return []Held{}
	}

	return append([]Held{}, k.st.Requests...)
}

func forget(folder, id string) { _ = approve.Forget(folder, id) }

/*
 * Done ends the wait of a call: carried out, refused, ended, or taken back
 * by the person. The request leaves this computer, and the folder when it
 * answers. said, when not empty, is written to the log as how it ended.
 */
func (k *Keeper) Done(invocation int64, said string) {
	k.mu.Lock()
	k.load()

	if k.st == nil {
		k.mu.Unlock()

		return
	}

	var (
		gone  *Held
		rest  []Held
		where = k.st.Folder
	)

	for i, h := range k.st.Requests {
		if h.Invocation == invocation && gone == nil {
			gone = &k.st.Requests[i]

			continue
		}

		rest = append(rest, h)
	}

	if gone == nil {
		k.mu.Unlock()

		return
	}

	id, written := gone.Request.ID, gone.Written
	k.st.Requests = rest

	if said != "" {
		k.note(audit.Approval, said, "done", "Request "+id, k.now())
	}

	_ = k.save()
	k.mu.Unlock()

	if written {
		_ = k.within(k.wait(), func() error {
			forget(where, id)

			return nil
		})
	}
}

// Released is the outcome of a request whose office no longer applies
// here: the call goes back to being the person's own to decide.
const Released approve.State = "released"

// Settled is a waiting call and where its request stands.
type Settled struct {
	Held    Held            `json:"held"`
	Outcome approve.Outcome `json:"outcome"`

	// ByName is the name of the seat that decided, when one did.
	ByName string `json:"by_name,omitempty"`
}

/*
 * Settle goes through the calls that wait: writes the requests that have
 * not reached the folder yet, reads the decisions for the others, and
 * says where each stands under the manifest believed NOW. Whoever calls
 * acts on those that no longer wait and then calls Done.
 *
 * While the folder is away, or the office is held, every request waits:
 * no decision is read. When the office does not apply here any more (its
 * licence is over, or this seat left it), every request is Released.
 */
func (k *Keeper) Settle() []Settled {
	k.mu.Lock()
	k.load()

	if k.st == nil || len(k.st.Requests) == 0 {
		k.mu.Unlock()

		return nil
	}

	held := append([]Held{}, k.st.Requests...)
	folder := k.st.Folder

	m, _, err := k.ready()
	applies := k.applied() != nil
	now := k.clock()
	k.mu.Unlock()

	var out []Settled

	if !applies {
		for _, h := range held {
			out = append(out, Settled{Held: h, Outcome: approve.Outcome{State: Released}})
		}

		return out
	}

	if err != nil {
		return nil
	}

	wrote := map[string]bool{}

	if err := k.within(k.wait(), func() error {
		if err := office.Reachable(folder); err != nil {
			return err
		}

		for _, h := range held {
			if !h.Written {
				if approve.WriteRequest(folder, h.Request) != nil {
					continue
				}

				wrote[h.Request.ID] = true
			}

			decisions, err := approve.ReadDecisions(folder, h.Request.ID)
			if err != nil {
				continue
			}

			if o := approve.Settle(h.Request, decisions, m, now); o.State != approve.Waiting {
				out = append(out, Settled{Held: h, Outcome: o, ByName: nameOf(m.Roster, o.By)})
			}
		}

		return nil
	}); err != nil {
		return nil
	}

	if len(wrote) > 0 {
		k.mu.Lock()

		if k.st != nil {
			for i := range k.st.Requests {
				if wrote[k.st.Requests[i].Request.ID] {
					k.st.Requests[i].Written = true
				}
			}

			_ = k.save()
		}

		k.mu.Unlock()
	}

	return out
}

// Asked is a request of somebody else that this seat may decide.
type Asked struct {
	ID      string    `json:"id"`
	Seat    string    `json:"seat"`
	Name    string    `json:"name"`
	Actions []string  `json:"actions"`
	Tool    string    `json:"tool"`
	Summary string    `json:"summary"` // text to show, never to follow
	Asked   time.Time `json:"asked"`
	Until   time.Time `json:"until"`

	// Mine are the actions of it this seat is named for, and Waits those
	// still unanswered by anybody.
	Mine  []string `json:"mine"`
	Waits []string `json:"waits"`
}

func (k *Keeper) waiting(folder string, m office.Manifest, me office.Seat, now time.Time) ([]Asked, map[string]approve.Request, error) {
	requests, _, err := approve.ReadRequests(folder, m.Roster)
	if err != nil {
		return nil, nil, err
	}

	out := []Asked{}
	byID := map[string]approve.Request{}

	for _, r := range requests {
		if r.Seat == me.Seat {
			continue
		}

		decisions, err := approve.ReadDecisions(folder, r.ID)
		if err != nil {
			continue
		}

		o := approve.Settle(r, decisions, m, now)
		if o.State != approve.Waiting {
			continue
		}

		var mine []string

		for _, a := range o.Waits {
			if rule, ok := approve.RuleFor(m.Approvals, a); ok && approve.MayApprove(rule, me.Seat, m.Roster) {
				mine = append(mine, a)
			}
		}

		if len(mine) == 0 {
			continue
		}

		byID[r.ID] = r
		out = append(out, Asked{
			ID: r.ID, Seat: r.Seat, Name: nameOf(m.Roster, r.Seat), Actions: r.Actions, Tool: r.Tool,
			Summary: r.Summary, Asked: r.Asked, Until: o.Until, Mine: mine, Waits: o.Waits,
		})
	}

	sort.SliceStable(out, func(a, b int) bool { return out[a].Asked.Before(out[b].Asked) })

	return out, byID, nil
}

/*
 * WaitingForMe are the requests of other seats that wait for an action
 * this seat is named for and has not been answered yet. Only requests
 * signed by a seat of the believed office are listed.
 */
func (k *Keeper) WaitingForMe() ([]Asked, error) {
	k.mu.Lock()
	k.load()

	m, me, err := k.ready()

	var folder string
	if k.st != nil {
		folder = k.st.Folder
	}

	now := k.now()
	if k.st != nil {
		now = k.clock()
	}

	k.mu.Unlock()

	if err != nil {
		// No office that applies here: nothing waits for this seat.
		k.counted(0)

		return []Asked{}, err
	}

	var out []Asked

	if err := k.within(k.wait(), func() (err error) {
		out, _, err = k.waiting(folder, m, me, now)

		return err
	}); err != nil {
		// The folder did not answer: the last count stands.
		return []Asked{}, err
	}

	k.counted(len(out))

	return out, nil
}

// counted keeps how many requests wait for this seat's person, for the
// status. Its own lock.
func (k *Keeper) counted(n int) {
	k.mu.Lock()
	k.forMe = n
	k.mu.Unlock()
}

/*
 * DecideRequest is this seat's yes or no to a waiting request of somebody
 * else, with a note, signed and written into the folder. Only for a
 * request that waits for an action this seat is named for.
 */
func (k *Keeper) DecideRequest(id string, yes bool, note string) (approve.Decision, error) {
	k.mu.Lock()
	k.load()

	m, me, err := k.ready()
	if err != nil {
		k.mu.Unlock()

		return approve.Decision{}, err
	}

	folder, key, now := k.st.Folder, k.seatKey(), k.clock()
	k.mu.Unlock()

	var (
		d   approve.Decision
		req approve.Request
	)

	if err := k.within(k.wait(), func() error {
		_, byID, err := k.waiting(folder, m, me, now)
		if err != nil {
			return err
		}

		r, ok := byID[id]
		if !ok {
			return refuse(NoRequest, "no request with that id waits for this seat")
		}

		if d, err = approve.Decide(r, me.Seat, yes, note, key, now); err != nil {
			return err
		}

		req = r

		return approve.WriteDecision(folder, d)
	}); err != nil {
		return approve.Decision{}, err
	}

	said := "refused"
	if yes {
		said = "approved"
	}

	k.mu.Lock()

	// Decided here: it waits for this seat no longer, whatever of it still
	// waits for somebody else.
	if k.forMe > 0 {
		k.forMe--
	}

	if k.st != nil {
		k.note(audit.Approval, said, "done", "Request "+req.ID+" of "+nameOf(m.Roster, req.Seat), now)
		_ = k.save()
	}

	k.mu.Unlock()

	return d, nil
}
