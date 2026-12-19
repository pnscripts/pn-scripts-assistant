/*
 * Package pro is PN Scripts Assistant Pro: which licence this program sells,
 * what a licence unlocks, and whether the licence on this computer is good
 * right now. ADR 0010 says why it is built this way.
 *
 * The core stays free and MIT. Pro is sold by Freemius (the seller of record:
 * it takes the payment, the VAT and the refunds) and a buyer gets a licence
 * key by mail. The key is activated on this computer through Freemius's
 * public licence API, checked about once a day, and kept working for
 * GraceOffline after the last good check when the internet is away, so a
 * paid feature never stops on a train.
 *
 * Nothing secret is in this program. Activating, checking and deactivating a
 * key take the key and this computer's id and no Authorization header; the
 * product's secret key stays in the Freemius dashboard (and on a server of
 * ours, should one ever verify webhooks). Only the ids below are written
 * here, and they are public: they are in every checkout link.
 *
 * This file reads no clock and touches no file: Decide is given the state and
 * the time and says what they mean. The Keeper (keeper.go) holds the state on
 * disk and the Client (freemius.go) speaks to the API.
 *
 * What the gate is and is not. The core is open source, so a person who
 * builds it with the check taken out has Pro without paying; no gate in an
 * MIT program can stop that, and none pretends to. What this does stop is
 * the honest mistake and the easy shortcut: a licence state copied from
 * another computer, a file edited by hand, a clock turned back, a server that
 * is not Freemius answering for the wrong product or plan. Each of those
 * ends in "needs a check" or "free", never in Pro.
 */
package pro

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// The Freemius store, product, plan and pricing this program sells. Public:
// every one of them is in the checkout link a buyer opens.
const (
	StoreID   = 23893
	ProductID = 48856
	PlanID    = 86291
	PricingID = 135428
)

// Where Freemius is. Tests give the Client another API address; the
// checkout and the account pages are only ever opened in the person's own
// browser, never fetched by this program.
const (
	API      = "https://api.freemius.com/v1"
	Checkout = "https://checkout.freemius.com"
	Account  = "https://users.freemius.com"
)

// How often a key is checked, and how long Pro keeps working without one.
const (
	// CheckEvery is how often a good key is checked again.
	CheckEvery = 24 * time.Hour

	// RetryAfter is how long after a check that did not get through the
	// next one is tried.
	RetryAfter = time.Hour

	// GraceOffline is how long Pro keeps working after the last good check
	// when no check gets through: two weeks away from the internet.
	GraceOffline = 14 * 24 * time.Hour

	// GraceExpired is how long past a subscription's end Pro keeps working
	// before a check must confirm the renewal: a renewal is charged on the
	// day, and its new end date is only learned by the next check.
	GraceExpired = 3 * 24 * time.Hour

	// ClockSlack is how far the computer's clock may read earlier than a
	// time this program has already seen before it is taken as turned back.
	ClockSlack = 2 * time.Hour
)

// Feature is something Pro unlocks.
type Feature string

const (
	// Templates are the ready automatic tasks for running a small business
	// (routines.ProTemplates): the free ones stay free.
	Templates Feature = "templates"

	// Phone is what Pro adds to the phone companion: what is written,
	// said and photographed away from home is kept on the phone and
	// reaches the computer when the phone is back (1.7). The companion
	// itself is free.
	Phone Feature = "phone"

	// Accountant is the pack for the accountant: a period's invoices and
	// its VAT written out as files to hand over (1.7). The register and
	// the VAT summary themselves are free.
	Accountant Feature = "accountant"
)

// Features are every feature Pro unlocks today, in the order the page lists
// them.
func Features() []Feature { return []Feature{Templates, Accountant, Phone} }

// Plans are the Freemius plans that unlock Pro, with what each unlocks.
var plans = map[int64][]Feature{
	PlanID: Features(),
}

// Unlocks is what a plan unlocks; nothing for a plan this program does not sell.
func Unlocks(plan int64) []Feature { return plans[plan] }

// Cycle is how a buyer pays. Pro is a subscription: a month or a year. A
// licence without an end is not sold (owner, 13.12.2026), so there is no
// cycle for one and no checkout link; one that somebody holds is still
// honoured, because the check reads the licence, not how it was paid for
// (State.Expires nil, Status.Lifetime).
type Cycle string

const (
	Monthly Cycle = "monthly"
	Annual  Cycle = "annual"
)

// Cycles are every way to pay, in the order the page offers them.
func Cycles() []Cycle { return []Cycle{Annual, Monthly} }

// CheckoutLink is the Freemius checkout page for Pro, paid as cycle; empty
// for a cycle there is not. Opened in the person's own browser: the
// payment happens on Freemius's page and nothing of it passes through here.
func CheckoutLink(c Cycle) string {
	known := false

	for _, x := range Cycles() {
		known = known || x == c
	}

	if !known {
		return ""
	}

	q := url.Values{}
	q.Set("billing_cycle", string(c))
	q.Set("pricing_id", fmt.Sprint(PricingID))

	return fmt.Sprintf("%s/product/%d/plan/%d/?%s", Checkout, ProductID, PlanID, q.Encode())
}

// AccountLink is where a buyer manages their licence: invoices, renewals,
// cancelling, refunds, and the computers a key is active on.
func AccountLink() string { return Account + "/" }

// State is what is kept about the licence on this computer.
type State struct {
	// What Freemius knows this computer by, and the key it activated.
	UID        string `json:"uid"`
	LicenseKey string `json:"license_key"`
	InstallID  int64  `json:"install_id"`

	// What the key is, as the last good answer said.
	ProductID int64      `json:"product_id"`
	PlanID    int64      `json:"plan_id"`
	PricingID int64      `json:"pricing_id,omitempty"`
	LicenseID int64      `json:"license_id,omitempty"`
	PlanName  string     `json:"plan_name,omitempty"`
	Expires   *time.Time `json:"expires,omitempty"` // nil for a lifetime licence
	Test      bool       `json:"test,omitempty"`    // a sandbox licence of ours

	// When it was activated, last confirmed, last tried, and the latest
	// time this program has read off the clock (to see it turned back).
	Activated time.Time `json:"activated"`
	Checked   time.Time `json:"checked"`
	Tried     time.Time `json:"tried,omitempty"`
	Seen      time.Time `json:"seen"`

	// Failed is why the last check did not get through, when it did not;
	// Refused is why Freemius said no, which ends Pro until a new key.
	Failed  string `json:"failed,omitempty"`
	Refused string `json:"refused,omitempty"`
}

// Status is what the licence means now.
type Status struct {
	// Pro is whether Pro is unlocked now.
	Pro bool `json:"pro"`

	// State is one of the states below.
	State string `json:"state"`

	// Why is a key for the page when Pro is off or needs a check.
	Why string `json:"why,omitempty"`

	Plan       string     `json:"plan,omitempty"`
	Lifetime   bool       `json:"lifetime,omitempty"`
	Expires    *time.Time `json:"expires,omitempty"`
	Checked    time.Time  `json:"checked,omitempty"`
	GraceUntil time.Time  `json:"grace_until,omitempty"`
	KeyEnd     string     `json:"key_end,omitempty"`
	Test       bool       `json:"test,omitempty"`

	// Features are what is unlocked now; empty when Pro is off.
	Features []Feature `json:"features"`
}

// The states a licence can be in.
const (
	Free      = "free"      // no key on this computer
	Active    = "active"    // a good key, checked within a day or so
	Offline   = "offline"   // a good key, the last check did not get through; Pro works until GraceUntil
	NeedCheck = "check"     // a key that must be checked before Pro works again
	Ended     = "ended"     // Freemius said no: cancelled, refunded, expired, removed
	Elsewhere = "elsewhere" // a licence state from another computer
)

// Reasons, as Status.Why and State.Refused.
const (
	WhyStale     = "stale"     // no good check for longer than GraceOffline
	WhyClock     = "clock"     // the clock reads earlier than a time already seen
	WhyExpired   = "expired"   // past the end of the subscription
	WhyDamaged   = "damaged"   // the file could not be read, or was not sealed
	WhyWrong     = "wrong"     // the file names another product or plan
	WhyCancelled = "cancelled" // cancelled or refunded
	WhyKey       = "key"       // no such key
	WhyRemoved   = "removed"   // not active on this computer any more
	WhyProduct   = "product"   // the answer was for another product or plan
)

// Decide is what a kept state means at now on the computer whose id is uid.
// A nil state is a computer with no key.
func Decide(s *State, uid string, now time.Time) Status {
	if s == nil {
		return Status{State: Free, Features: []Feature{}}
	}

	st := Status{
		State: NeedCheck, Plan: s.PlanName, Expires: s.Expires, Lifetime: s.Expires == nil,
		Checked: s.Checked, KeyEnd: KeyEnd(s.LicenseKey), Test: s.Test, Features: []Feature{},
	}

	switch {
	case s.ProductID != ProductID || len(Unlocks(s.PlanID)) == 0:
		st.Why = WhyWrong

		return st
	case s.UID == "" || s.UID != uid:
		st.State = Elsewhere

		return st
	case s.Refused != "":
		st.State, st.Why = Ended, s.Refused

		return st
	case s.Checked.IsZero() || s.Checked.After(now.Add(ClockSlack)) || s.Seen.After(now.Add(ClockSlack)):
		st.Why = WhyClock

		return st
	case now.Sub(s.Checked) > GraceOffline:
		st.Why = WhyStale

		return st
	case s.Expires != nil && now.After(s.Expires.Add(GraceExpired)):
		st.Why = WhyExpired

		return st
	}

	st.Pro = true
	st.State = Active
	st.Features = Unlocks(s.PlanID)
	st.GraceUntil = s.Checked.Add(GraceOffline)

	if s.Failed != "" && s.Tried.After(s.Checked) {
		st.State = Offline
	}

	return st
}

// Due is whether a check should be made now: a day after the last good one,
// an hour after one that did not get through, and at once when the state
// needs one. A refused key is not checked again; a new key is entered.
func Due(s *State, uid string, now time.Time) bool {
	if s == nil || s.Refused != "" || s.UID != uid {
		return false
	}

	if !s.Tried.IsZero() && s.Tried.After(s.Checked) && now.Sub(s.Tried) < RetryAfter && !s.Tried.After(now.Add(ClockSlack)) {
		return false
	}

	st := Decide(s, uid, now)

	return st.State == NeedCheck || st.State == Offline || now.Sub(s.Checked) >= CheckEvery
}

// KeyEnd is the end of a key, the part safe to show: enough to tell two
// keys apart, never enough to use one.
func KeyEnd(key string) string {
	r := []rune(key)
	if len(r) < 12 {
		return ""
	}

	return string(r[len(r)-4:])
}

// CleanKey is a key as typed, or why it cannot be one. Freemius keys are
// printable ASCII without spaces (sk_ and 29 more characters today); the
// rule here is wider on purpose, so a key of a format Freemius adopts later
// still reaches Freemius, which is the one that decides.
func CleanKey(typed string) (string, error) {
	key := strings.TrimSpace(typed)

	if key == "" {
		return "", fmt.Errorf("type the licence key from the mail")
	}

	if len(key) < 12 || len(key) > 128 {
		return "", fmt.Errorf("that is not a licence key")
	}

	for _, c := range key {
		if c <= ' ' || c > '~' {
			return "", fmt.Errorf("that is not a licence key")
		}
	}

	return key, nil
}

// Has is whether a status unlocks f.
func (s Status) Has(f Feature) bool {
	if !s.Pro {
		return false
	}

	for _, x := range s.Features {
		if x == f {
			return true
		}
	}

	return false
}
