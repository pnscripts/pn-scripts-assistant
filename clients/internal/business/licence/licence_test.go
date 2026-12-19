package licence

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	_ "pn-scripts-assistant/internal/account"
)

const testKid = "test-1"

// testKey makes a signing key for one test and trusts it until the test ends.
func testKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(TrustInATest(testKid, pub))

	return priv
}

func good() Licence {
	return Licence{
		V: 1, ID: "B-2027-0001", Kid: testKid, Company: "Example Office Ltd", Seats: 5,
		From: "2027-01-01", Until: "2027-12-31", Edition: Edition, Issued: "2026-12-20",
	}
}

// signed is a key over any payload at all, for the payloads Issue would
// never be asked to write.
func signed(t *testing.T, key ed25519.PrivateKey, payload []byte) string {
	t.Helper()

	text := Prefix + "." + base64.RawURLEncoding.EncodeToString(payload)

	return text + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(text)))
}

func issued(t *testing.T, key ed25519.PrivateKey, edit func(*Licence)) string {
	t.Helper()

	l := good()
	if edit != nil {
		edit(&l)
	}

	text, err := Issue(l, key)
	if err != nil {
		t.Fatal(err)
	}

	return text
}

func TestAKeyThatWasIssuedIsReadBackAsItWasWritten(t *testing.T) {
	key := testKey(t)

	got, err := Read(issued(t, key, nil))
	if err != nil {
		t.Fatal(err)
	}

	if got != good() {
		t.Errorf("read %+v, issued %+v", got, good())
	}

	if got.Starts() != time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) || got.Ends() != time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC) {
		t.Errorf("starts %v, ends %v", got.Starts(), got.Ends())
	}
}

func TestAKeyPastedWithLineWrapsAndSpacesIsTheSameKey(t *testing.T) {
	key := testKey(t)
	text := issued(t, key, nil)

	var wrapped strings.Builder

	wrapped.WriteString("\xef\xbb\xbf  \t")

	for i, c := range text {
		wrapped.WriteRune(c)

		switch {
		case i%40 == 39:
			wrapped.WriteString("\r\n> ")
		case i%7 == 6:
			wrapped.WriteString(" ")
		}
	}

	wrapped.WriteString("\n\n")

	// The quote mark a mail program adds is not whitespace, and is not
	// forgiven: only whitespace is.
	if _, err := Read(wrapped.String()); Why(err) != BadShape {
		t.Errorf("a key with quote marks in it: %v", err)
	}

	got, err := Read(strings.ReplaceAll(wrapped.String(), ">", ""))
	if err != nil {
		t.Fatalf("a wrapped key was refused: %v", err)
	}

	if got != good() {
		t.Errorf("read %+v", got)
	}
}

func TestEveryKeyThatIsNotOursIsRefusedWithItsReason(t *testing.T) {
	key := testKey(t)
	_, other, _ := ed25519.GenerateKey(rand.Reader)

	text := issued(t, key, nil)
	parts := strings.Split(text, ".")

	// The same licence with fifty seats, under the old signature.
	more := good()
	more.Seats = 50
	morePayload, _ := json.Marshal(more)
	changed := parts[0] + "." + base64.RawURLEncoding.EncodeToString(morePayload) + "." + parts[2]

	byAnother, _ := Issue(good(), other)

	raw := func(json string) string { return signed(t, key, []byte(json)) }

	long := good()
	long.Company = strings.Repeat("A", MaxPayload)
	longPayload, _ := json.Marshal(long)

	cases := []struct {
		name string
		text string
		why  string
	}{
		{"nothing", "", BadShape},
		{"words", "this is not a key", BadShape},
		{"two parts", parts[0] + "." + parts[1], BadShape},
		{"four parts", text + ".more", BadShape},
		{"an empty signature", parts[0] + "." + parts[1] + ".", BadShape},
		{"another prefix", "PNSB2." + parts[1] + "." + parts[2], BadShape},
		{"a lower case prefix", "pnsb1." + parts[1] + "." + parts[2], BadShape},
		{"a payload that is not base64", parts[0] + ".###." + parts[2], BadShape},
		{"a payload with padding", parts[0] + "." + parts[1] + "==." + parts[2], BadShape},
		{"a signature that is not base64", parts[0] + "." + parts[1] + ".!!!!", BadShape},
		{"a short signature", parts[0] + "." + parts[1] + "." + parts[2][:40], BadShape},
		{"a payload that is not JSON", signed(t, key, []byte("seats=5")), BadShape},
		{"a changed payload", changed, BadSignature},
		{"a changed signature", parts[0] + "." + parts[1] + "." + flipped(parts[2]), BadSignature},
		{"signed by another key", byAnother, BadSignature},
		{"a key id nobody knows", issued(t, key, func(l *Licence) { l.Kid = "pn-1999-1" }), UnknownKey},
		{"no key id", issued(t, key, func(l *Licence) { l.Kid = "" }), UnknownKey},
		{"another edition", issued(t, key, func(l *Licence) { l.Edition = "pro" }), WrongEdition},
		{"no seats", issued(t, key, func(l *Licence) { l.Seats = 0 }), BadShape},
		{"seats below nothing", issued(t, key, func(l *Licence) { l.Seats = -3 }), BadShape},
		{"the last day before the first", issued(t, key, func(l *Licence) { l.From, l.Until = "2027-12-31", "2027-01-01" }), BadShape},
		{"a date that is not one", issued(t, key, func(l *Licence) { l.Until = "31.12.2027" }), BadShape},
		{"a day that does not exist", issued(t, key, func(l *Licence) { l.Until = "2027-02-30" }), BadShape},
		{"no day of issue", issued(t, key, func(l *Licence) { l.Issued = "" }), BadShape},
		{"another version", issued(t, key, func(l *Licence) { l.V = 2 }), BadShape},
		{"no company", issued(t, key, func(l *Licence) { l.Company = " " }), BadShape},
		{"no number", issued(t, key, func(l *Licence) { l.ID = "" }), BadShape},
		{"an unknown field", raw(`{"v":1,"id":"B-1","kid":"test-1","company":"X","seats":5,"from":"2027-01-01","until":"2027-12-31","edition":"business","issued":"2026-12-20","test":false,"seats_extra":500}`), BadShape},
		{"seats as text", raw(`{"v":1,"id":"B-1","kid":"test-1","company":"X","seats":"5","from":"2027-01-01","until":"2027-12-31","edition":"business","issued":"2026-12-20","test":false}`), BadShape},
		{"two payloads", raw(`{"v":1,"id":"B-1","kid":"test-1","company":"X","seats":5,"from":"2027-01-01","until":"2027-12-31","edition":"business","issued":"2026-12-20","test":false}{"seats":500}`), BadShape},
		{"a payload over the limit", signed(t, key, longPayload), BadShape},
		{"a text over the limit", text + strings.Repeat(" ", MaxText), BadShape},
	}

	for _, c := range cases {
		l, err := Read(c.text)
		if err == nil {
			t.Errorf("%s: read as %+v", c.name, l)

			continue
		}

		if Why(err) != c.why {
			t.Errorf("%s: refused as %q (%v), want %q", c.name, Why(err), err, c.why)
		}

		if l != (Licence{}) {
			t.Errorf("%s: a refused key still gave %+v", c.name, l)
		}
	}

	// Issue itself does not write a payload over the limit.
	if _, err := Issue(long, key); err == nil {
		t.Error("a payload over the limit was issued")
	}
}

// flipped is a signature with one bit of its first byte changed: chosen,
// not random, so the test fails every time or never.
func flipped(sig string) string {
	raw, _ := base64.RawURLEncoding.DecodeString(sig)
	raw[0] ^= 0x01

	return base64.RawURLEncoding.EncodeToString(raw)
}

func TestEveryReasonIsAFixedKey(t *testing.T) {
	seen := map[string]bool{}

	for _, k := range FindingKeys() {
		if k == "" || seen[k] || strings.ContainsAny(k, " .-") {
			t.Errorf("finding key %q", k)
		}

		seen[k] = true
	}

	if Why(nil) != "" {
		t.Error("no error has a reason")
	}
}

func TestDecideToTheDay(t *testing.T) {
	l := good() // 2027-01-01 to 2027-12-31

	at := func(s string) time.Time {
		v, err := time.Parse("2006-01-02 15:04:05", s)
		if err != nil {
			t.Fatal(err)
		}

		return v
	}

	cases := []struct {
		now   string
		state State
		works bool
		days  int
		why   string
	}{
		{"2026-06-01 12:00:00", NotYet, false, 0, NotYetKey},
		{"2026-12-30 23:59:59", NotYet, false, 0, NotYetKey},
		// The day before the first day already works: the slack.
		{"2026-12-31 00:00:00", Active, true, 0, ""},
		{"2027-01-01 00:00:00", Active, true, 0, ""},
		{"2027-06-15 09:00:00", Active, true, 0, ""},
		{"2027-12-01 23:59:59", Active, true, 0, ""},
		// Thirty days before the last day is over.
		{"2027-12-02 00:00:00", Ending, true, 30, ""},
		{"2027-12-02 00:00:01", Ending, true, 30, ""},
		{"2027-12-03 00:00:00", Ending, true, 29, ""},
		{"2027-12-31 00:00:00", Ending, true, 1, ""},
		{"2027-12-31 23:59:59", Ending, true, 1, ""},
		// The last day is over.
		{"2028-01-01 00:00:00", Grace, true, 14, ""},
		{"2028-01-01 00:00:01", Grace, true, 14, ""},
		{"2028-01-02 00:00:00", Grace, true, 13, ""},
		{"2028-01-14 23:59:59", Grace, true, 1, ""},
		// Fourteen days of grace are over.
		{"2028-01-15 00:00:00", Ended, false, 0, EndedKey},
		{"2029-03-01 00:00:00", Ended, false, 0, EndedKey},
	}

	for _, c := range cases {
		got := Decide(l, at(c.now))
		want := Status{State: c.state, Works: c.works, DaysLeft: c.days, Why: c.why}

		if got != want {
			t.Errorf("at %s: %+v, want %+v", c.now, got, want)
		}
	}

	// The same moment is the same answer wherever the clock says it is.
	sofia := time.FixedZone("EET", 2*3600)
	if got := Decide(l, time.Date(2028, 1, 15, 1, 0, 0, 0, sofia)); got.State != Grace {
		t.Errorf("01:00 in a zone two hours ahead is 23:00 the day before: %+v", got)
	}

	// A licence for one day.
	one := good()
	one.From, one.Until = "2027-03-10", "2027-03-10"

	if got := Decide(one, at("2027-03-10 12:00:00")); got.State != Ending || got.DaysLeft != 1 {
		t.Errorf("a one day licence on its day: %+v", got)
	}

	// A licence nobody read has no dates and unlocks nothing.
	if got := Decide(Licence{}, at("2027-03-10 12:00:00")); got.Works || got.State != Ended {
		t.Errorf("an empty licence: %+v", got)
	}
}

func TestAClockTurnedBackIsTakenAsTheLatestTimeSeen(t *testing.T) {
	seen := time.Date(2028, 1, 20, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name      string
		now, seen time.Time
		use, keep time.Time
	}{
		{"the first time ever", seen, time.Time{}, seen, seen},
		{"a minute on", seen.Add(time.Minute), seen, seen.Add(time.Minute), seen.Add(time.Minute)},
		{"the same moment", seen, seen, seen, seen},
		{"an hour back, the change of the hour", seen.Add(-time.Hour), seen, seen.Add(-time.Hour), seen},
		{"exactly the slack back", seen.Add(-ClockSlack), seen, seen.Add(-ClockSlack), seen},
		{"a second more than the slack back", seen.Add(-ClockSlack - time.Second), seen, seen, seen},
		{"a year back", seen.AddDate(-1, 0, 0), seen, seen, seen},
	}

	for _, c := range cases {
		use, keep := Clock(c.now, c.seen)
		if !use.Equal(c.use) || !keep.Equal(c.keep) {
			t.Errorf("%s: use %v keep %v, want use %v keep %v", c.name, use, keep, c.use, c.keep)
		}
	}

	// What it is for: an ended licence stays ended with the clock set to
	// the middle of its year.
	l := good()
	use, _ := Clock(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), seen)

	if got := Decide(l, use); got.State != Ended {
		t.Errorf("with the clock turned back the licence is %+v", got)
	}
}

func TestATrustedKeyCanOnlyBeAddedInATest(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)

	defer func() {
		if recover() == nil {
			t.Error("a key was trusted outside a test")
		}

		if _, ok := trustedKey("sneaked"); ok {
			t.Error("the key is in the table")
		}
	}()

	trustWhen(false, "sneaked", pub)
}

func TestTrustingAKeyInATestIsUndone(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	before := Kids()

	undo := TrustInATest("for-a-moment", pub)

	l := good()
	l.Kid = "for-a-moment"
	text, _ := Issue(l, priv)

	if _, err := Read(text); err != nil {
		t.Fatalf("with the key trusted: %v", err)
	}

	undo()

	if _, err := Read(text); Why(err) != UnknownKey {
		t.Errorf("after the undo: %v", err)
	}

	if strings.Join(Kids(), ",") != strings.Join(before, ",") {
		t.Errorf("the table is %v, was %v", Kids(), before)
	}
}

func TestOnlyTheEndOfAKeyIsShown(t *testing.T) {
	key := testKey(t)
	text := issued(t, key, nil)

	end := End("  " + text + "\n")
	if len(end) != 4 || !strings.HasSuffix(text, end) {
		t.Errorf("end %q of %q", end, text)
	}

	if End("short") != "" {
		t.Error("something too short to be a key has an end")
	}
}

/*
 * The review's finding 16: a test licence is signed with the same key as
 * a company's. It is believed only when it is short.
 */
func TestATestLicenceIsBelievedOnlyWhenItIsShort(t *testing.T) {
	key := testKey(t)

	for until, want := range map[string]string{
		"2027-01-01": "", "2027-03-01": "", "2027-03-04": "", "2027-03-05": TestTooLong, "2027-12-31": TestTooLong,
	} {
		text := issued(t, key, func(l *Licence) { l.Test, l.Until = true, until })

		l, err := Read(text)
		if Why(err) != want {
			t.Errorf("a test licence from 2027-01-01 until %s: %v, want %q", until, err, want)
		}

		if want == "" && !l.Test {
			t.Errorf("until %s: not read as a test licence", until)
		}
	}

	// A company's licence runs as long as it says.
	if _, err := Read(issued(t, key, func(l *Licence) { l.Until = "2029-12-31" })); err != nil {
		t.Errorf("a licence for three years: %v", err)
	}

	found := false
	for _, k := range ReasonKeys() {
		found = found || k == TestTooLong
	}

	if !found {
		t.Error("the reason is not among the fixed ones a page says")
	}
}
