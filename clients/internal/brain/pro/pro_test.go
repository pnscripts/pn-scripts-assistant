package pro

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

const machine = "0123456789abcdef0123456789abcdef"

func good() *State {
	end := t0.Add(300 * 24 * time.Hour)

	return &State{
		UID: machine, LicenseKey: "sk_abcdefghijklmnopqrstuvwxyz123", InstallID: 77,
		ProductID: ProductID, PlanID: PlanID, PricingID: PricingID, PlanName: "pro",
		Expires: &end, Activated: t0, Checked: t0, Tried: t0, Seen: t0,
	}
}

func TestTheCheckoutLinksArePlanAndPricingOfThisProduct(t *testing.T) {
	for _, c := range Cycles() {
		link := CheckoutLink(c)

		u, err := url.Parse(link)
		if err != nil {
			t.Fatalf("%s: %v", c, err)
		}

		if u.Scheme != "https" || u.Host != "checkout.freemius.com" || u.Path != "/product/48856/plan/86291/" {
			t.Errorf("%s: link %q is not the Pro plan's checkout", c, link)
		}

		if u.Query().Get("billing_cycle") != string(c) || u.Query().Get("pricing_id") != "135428" {
			t.Errorf("%s: query %q", c, u.RawQuery)
		}
	}

	for _, bad := range []Cycle{"", "weekly", "annual&coupon=x"} {
		if got := CheckoutLink(bad); got != "" {
			t.Errorf("cycle %q gave a link %q", bad, got)
		}
	}

	if !strings.HasPrefix(AccountLink(), "https://users.freemius.com") {
		t.Errorf("account link %q", AccountLink())
	}
}

func TestDecide(t *testing.T) {
	type tc struct {
		name  string
		edit  func(*State)
		uid   string
		now   time.Time
		pro   bool
		state string
		why   string
	}

	cases := []tc{
		{name: "fresh", now: t0.Add(time.Hour), pro: true, state: Active},
		{name: "a day on", now: t0.Add(30 * time.Hour), pro: true, state: Active},
		{name: "last check did not get through", edit: func(s *State) { s.Failed, s.Tried = "offline", t0.Add(time.Hour) }, now: t0.Add(2 * time.Hour), pro: true, state: Offline},
		{name: "a failure older than the last good check", edit: func(s *State) { s.Failed, s.Tried = "offline", t0.Add(-time.Hour) }, now: t0.Add(2 * time.Hour), pro: true, state: Active},
		{name: "on the last day of grace", now: t0.Add(GraceOffline), pro: true, state: Active},
		{name: "past the grace", now: t0.Add(GraceOffline + time.Minute), state: NeedCheck, why: WhyStale},
		{name: "clock turned back before the last check", now: t0.Add(-ClockSlack - time.Minute), state: NeedCheck, why: WhyClock},
		{name: "clock a little behind", now: t0.Add(-ClockSlack + time.Minute), pro: true, state: Active},
		{name: "clock turned back before a time seen", edit: func(s *State) { s.Seen = t0.Add(5 * 24 * time.Hour) }, now: t0.Add(24 * time.Hour), state: NeedCheck, why: WhyClock},
		{name: "never checked", edit: func(s *State) { s.Checked = time.Time{} }, now: t0, state: NeedCheck, why: WhyClock},
		{name: "past the end, within its grace", edit: func(s *State) { e := t0.Add(-24 * time.Hour); s.Expires = &e }, now: t0.Add(time.Hour), pro: true, state: Active},
		{name: "past the end and its grace", edit: func(s *State) { e := t0.Add(-4 * 24 * time.Hour); s.Expires = &e }, now: t0.Add(time.Hour), state: NeedCheck, why: WhyExpired},
		{name: "lifetime", edit: func(s *State) { s.Expires = nil }, now: t0.Add(13 * 24 * time.Hour), pro: true, state: Active},
		{name: "refunded", edit: func(s *State) { s.Refused = WhyCancelled }, now: t0, state: Ended, why: WhyCancelled},
		{name: "another product", edit: func(s *State) { s.ProductID = 1 }, now: t0, state: NeedCheck, why: WhyWrong},
		{name: "a plan not sold here", edit: func(s *State) { s.PlanID = PlanID + 1 }, now: t0, state: NeedCheck, why: WhyWrong},
		{name: "another computer", uid: "ffffffffffffffffffffffffffffffff", now: t0, state: Elsewhere},
		{name: "no id", edit: func(s *State) { s.UID = "" }, uid: "", now: t0, state: Elsewhere},
	}

	for _, c := range cases {
		s := good()
		if c.edit != nil {
			c.edit(s)
		}

		uid := machine
		if c.uid != "" || c.name == "no id" {
			uid = c.uid
		}

		got := Decide(s, uid, c.now)

		if got.Pro != c.pro || got.State != c.state || got.Why != c.why {
			t.Errorf("%s: got pro=%v state=%q why=%q, want pro=%v state=%q why=%q", c.name, got.Pro, got.State, got.Why, c.pro, c.state, c.why)
		}

		if got.Has(Templates) != c.pro {
			t.Errorf("%s: Has(Templates) = %v with Pro %v", c.name, got.Has(Templates), c.pro)
		}

		if !c.pro && len(got.Features) != 0 {
			t.Errorf("%s: features %v unlocked without Pro", c.name, got.Features)
		}
	}

	if got := Decide(nil, machine, t0); got.Pro || got.State != Free || got.Features == nil {
		t.Errorf("no key: %+v", got)
	}
}

func TestTheStatusShowsOnlyTheEndOfTheKey(t *testing.T) {
	s := good()
	got := Decide(s, machine, t0)

	if got.KeyEnd != "z123" {
		t.Errorf("key end %q", got.KeyEnd)
	}

	if KeyEnd("short") != "" {
		t.Error("a short key showed its end")
	}
}

func TestDue(t *testing.T) {
	s := good()

	if Due(s, machine, t0.Add(time.Hour)) {
		t.Error("due an hour after a good check")
	}

	if !Due(s, machine, t0.Add(CheckEvery)) {
		t.Error("not due a day after a good check")
	}

	s.Failed, s.Tried = "offline", t0.Add(25*time.Hour)
	if Due(s, machine, t0.Add(25*time.Hour+10*time.Minute)) {
		t.Error("due ten minutes after a check that did not get through")
	}

	if !Due(s, machine, t0.Add(26*time.Hour+time.Minute)) {
		t.Error("not due an hour after a check that did not get through")
	}

	r := good()
	r.Refused = WhyCancelled

	if Due(r, machine, t0.Add(40*24*time.Hour)) {
		t.Error("a refused key is checked again")
	}

	if Due(good(), "ffffffffffffffffffffffffffffffff", t0.Add(40*24*time.Hour)) {
		t.Error("another computer's licence is checked from here")
	}

	c := good()
	c.Seen = t0.Add(10 * 24 * time.Hour)

	if !Due(c, machine, t0.Add(time.Hour)) {
		t.Error("a turned-back clock does not ask for a check")
	}

	if Due(nil, machine, t0) {
		t.Error("due with no key")
	}
}

func TestCleanKey(t *testing.T) {
	if k, err := CleanKey("  sk_abcdefghijklmnop \n"); err != nil || k != "sk_abcdefghijklmnop" {
		t.Errorf("a key with spaces round it: %q %v", k, err)
	}

	for _, bad := range []string{"", "   ", "short", "sk_abc def ghij kl", "sk_абвгдежзийклм", "sk_abcdefghij\x00klm", strings.Repeat("a", 129)} {
		if _, err := CleanKey(bad); err == nil {
			t.Errorf("%q was taken as a key", bad)
		}
	}
}

func TestTheIDOfThisComputerIsHashedAndSteady(t *testing.T) {
	a := UIDFrom("9f8e7d6c5b4a39281706f5e4d3c2b1a0\n")
	b := UIDFrom("9f8e7d6c5b4a39281706f5e4d3c2b1a0")

	if a != b || !ValidUID(a) {
		t.Fatalf("ids %q %q", a, b)
	}

	if a == "9f8e7d6c5b4a39281706f5e4d3c2b1a0" {
		t.Error("the machine id is sent as it is")
	}

	if UIDFrom("another") == a || UIDFrom("") != "" {
		t.Error("ids do not follow the machine")
	}

	r := RandomUID()
	if !ValidUID(r) || r == RandomUID() {
		t.Errorf("random id %q", r)
	}

	for _, bad := range []string{"", "ABCDEF0123456789abcdef0123456789", "0123", machine + "0"} {
		if ValidUID(bad) {
			t.Errorf("%q taken as an id", bad)
		}
	}
}

func TestOnlyThePlanSoldHereUnlocks(t *testing.T) {
	if len(Unlocks(PlanID)) == 0 {
		t.Fatal("the Pro plan unlocks nothing")
	}

	for _, p := range []int64{0, 1, PlanID + 1, PricingID, ProductID} {
		if len(Unlocks(p)) != 0 {
			t.Errorf("plan %d unlocks %v", p, Unlocks(p))
		}
	}
}

// Pro is a subscription: a month or a year. A licence without an end is
// not sold, so nothing here leads to a checkout for one. A licence without
// an end that somebody holds is still honoured (TestDecide, "lifetime").
func TestOnlyAMonthOrAYearIsSold(t *testing.T) {
	got := Cycles()
	if len(got) != 2 || got[0] != Annual || got[1] != Monthly {
		t.Fatalf("ways to pay: %v, want a year and a month", got)
	}

	for _, c := range []Cycle{"lifetime", "Lifetime", "once", ""} {
		if link := CheckoutLink(c); link != "" {
			t.Errorf("a checkout for %q: %s", c, link)
		}
	}

	for _, c := range got {
		if link := CheckoutLink(c); strings.Contains(link, "lifetime") {
			t.Errorf("the checkout for %s names a licence without an end: %s", c, link)
		}
	}
}
