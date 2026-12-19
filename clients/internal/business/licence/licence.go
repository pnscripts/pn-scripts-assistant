/*
 * Package licence is the Business licence key: how a key is read, who signed
 * it, and what it means on a given day.
 *
 * A Business licence is sold by invoice and works without any server. The
 * key is a short text that PN Scripts signs with a private key that never
 * leaves PN Scripts; this program carries only the public half (trusted,
 * below) and checks the signature by itself. Nothing is sent anywhere and
 * nothing is asked: an office in a cellar with no internet reads its key
 * exactly as one in the middle of a city does.
 *
 * The text is
 *
 *	PNSB1.<payload>.<signature>
 *
 * with both parts in base64url without padding. The payload is a small JSON
 * object (Licence); the signature is Ed25519 over the ASCII bytes
 * "PNSB1.<payload>", the encoded text itself. Signing the text as written
 * means there is no question of which JSON spelling was signed: a key is
 * right to the byte or it is not right.
 *
 * This file reads no clock and touches no file. Read is a pure function of
 * the text and the table of trusted keys; Decide is a pure function of a
 * licence and a time. The caller keeps the latest time it has seen and
 * hands the time through Clock first, so a clock turned back does not turn
 * a licence back on.
 *
 * What the gate is and is not. The program is open to read, so somebody who
 * builds it with the check taken out has the Business functions without a
 * key; no check in a program anybody can build stops that, and this one
 * does not pretend to. What it does stop is a key edited by hand, a key
 * made by somebody else, a key for five seats used for fifty, and a clock
 * turned back. Each of those ends in a refusal with a fixed reason.
 */
package licence

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
)

// How a key is written.
const (
	// Prefix begins every key: the product and the version of the form.
	Prefix = "PNSB1"

	// Edition is the one edition a key of this form unlocks.
	Edition = "business"

	// MaxPayload is the most a payload may be, decoded. A real one is
	// under 300 bytes; the limit is there so a pasted novel is refused
	// before anything is parsed.
	MaxPayload = 4096

	// MaxText is the most a pasted key may be, with its line wraps and
	// spaces. Twice what the largest payload encodes to.
	MaxText = 16384

	// day is how every date in a key is written.
	day = "2006-01-02"
)

// How long each part of a licence's life is.
const (
	// StartSlack is how long before the first day a key already works:
	// an office on the far side of the date line is not told "not yet"
	// on the morning its licence begins.
	StartSlack = 24 * time.Hour

	// EndingDays is how many days before the end the program starts to
	// say that the end is near.
	EndingDays = 30

	// GraceDays is how many days past the end everything keeps working:
	// a renewal is an invoice and a bank transfer, and neither is quick.
	GraceDays = 14

	// ClockSlack is how far the clock may read earlier than a time this
	// program has already seen before it is taken as turned back (the
	// same as for a Pro licence).
	ClockSlack = 2 * time.Hour
)

/*
 * trusted are the public keys a licence may be signed with, by key id.
 * The private halves are kept by PN Scripts, outside this repository.
 *
 * A key id is named in every licence, so a new signing key can be added
 * here without the old licences ending, and an old one can be taken out.
 * TestTheTrustedKeysAreTheOnesExpected holds this table to the letter.
 */
var trusted = map[string]string{
	"pn-2026-1": "OiXjJPEfW_wgB8Hb8Lzs3NI9DcYT1B7WdmBdzCSis0c",
}

var trustedMu sync.RWMutex

// Kids are the ids of the trusted signing keys, in order.
func Kids() []string {
	trustedMu.RLock()
	defer trustedMu.RUnlock()

	out := make([]string, 0, len(trusted))
	for kid := range trusted {
		out = append(out, kid)
	}

	sort.Strings(out)

	return out
}

func trustedKey(kid string) (ed25519.PublicKey, bool) {
	trustedMu.RLock()
	text, ok := trusted[kid]
	trustedMu.RUnlock()

	if !ok {
		return nil, false
	}

	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, false
	}

	return ed25519.PublicKey(raw), true
}

/*
 * TrustInATest makes a key a test made a trusted one until undo is called,
 * so a test (of this package or of one that reads licences through it) can
 * issue its own licences and never needs the real private key.
 *
 * In the program itself it panics: there is no way to add a trusted key to
 * a running program, by a setting, a file or a call.
 */
func TrustInATest(kid string, key ed25519.PublicKey) (undo func()) {
	return trustWhen(testing.Testing(), kid, key)
}

func trustWhen(inATest bool, kid string, key ed25519.PublicKey) (undo func()) {
	if !inATest {
		panic("licence: a trusted key can only be added in a test")
	}

	trustedMu.Lock()
	defer trustedMu.Unlock()

	before, had := trusted[kid]
	trusted[kid] = base64.RawURLEncoding.EncodeToString(key)

	return func() {
		trustedMu.Lock()
		defer trustedMu.Unlock()

		if had {
			trusted[kid] = before
		} else {
			delete(trusted, kid)
		}
	}
}

// Licence is what a key says.
type Licence struct {
	V       int    `json:"v"`
	ID      string `json:"id"`      // the licence's number, as on the invoice
	Kid     string `json:"kid"`     // which key signed it
	Company string `json:"company"` // who it was issued to
	Seats   int    `json:"seats"`   // how many seats an office may have
	From    string `json:"from"`    // first day, YYYY-MM-DD
	Until   string `json:"until"`   // last day, YYYY-MM-DD
	Edition string `json:"edition"`
	Issued  string `json:"issued"`
	Test    bool   `json:"test"` // a licence of ours for trying things out
}

// Starts is the first moment of the first day.
func (l Licence) Starts() time.Time {
	t, _ := time.Parse(day, l.From)

	return t
}

// Ends is the moment the last day is over.
func (l Licence) Ends() time.Time {
	t, err := time.Parse(day, l.Until)
	if err != nil {
		return time.Time{}
	}

	return t.AddDate(0, 0, 1)
}

// The fixed reasons, for the pages to say in every language.
const (
	BadShape     = "bad_shape"     // not a key at all: cut short, mistyped, of another form
	BadSignature = "bad_signature" // not signed by the key it names, or changed after signing
	UnknownKey   = "unknown_key"   // signed with a key this version does not know
	WrongEdition = "wrong_edition" // a real key for something else
	TestTooLong  = "test_too_long" // a licence of ours for trying things out, for longer than such a one runs
	NotYetKey    = "not_yet"       // its first day has not come
	EndedKey     = "ended"         // its last day and the days of grace are over
)

// ReasonKeys are every reason Why gives, in a fixed order.
func ReasonKeys() []string {
	return []string{BadShape, BadSignature, UnknownKey, WrongEdition, NotYetKey, EndedKey, TestTooLong}
}

// FindingKeys are every reason this package gives, in a fixed order.
func FindingKeys() []string {
	return []string{BadShape, BadSignature, UnknownKey, WrongEdition, NotYetKey, EndedKey, TestTooLong}
}

// Refusal is why a key was not read. Key is one of the fixed reasons; What
// is a sentence for a log, never for a page.
type Refusal struct {
	Key  string
	What string
}

func (r *Refusal) Error() string { return "licence: " + r.What }

// MaxTestDays is the most days there may be from the first day of a test
// licence to its last.
const MaxTestDays = 62

// Why is the fixed reason in an error from Read; empty for nil, BadShape
// for an error that is not a Refusal.
func Why(err error) string {
	if err == nil {
		return ""
	}

	var r *Refusal
	if errors.As(err, &r) {
		return r.Key
	}

	return BadShape
}

func refuse(key, format string, args ...any) error {
	return &Refusal{Key: key, What: fmt.Sprintf(format, args...)}
}

/*
 * Clean is a key as pasted, made one line: every space, tab and line break
 * is taken out, wherever it is. A key comes by mail, and mail wraps long
 * lines, quotes them and adds a space at the end; none of that is part of
 * the key, and base64url has no whitespace of its own.
 */
func Clean(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == 0x200B || r == 0xFEFF {
			return -1
		}

		return r
	}, text)
}

/*
 * Read is the licence a key holds, or why it is not one.
 *
 * In this order, and the order matters: the form; the key id (read from
 * the payload before it is believed, because it says which key to check
 * with); the signature; and only then what the payload says. So nothing a
 * forged key says is ever acted on, and "wrong edition" is only ever said
 * of a key PN Scripts really signed.
 */
func Read(text string) (Licence, error) {
	var none Licence

	if len(text) > MaxText {
		return none, refuse(BadShape, "the text is %d bytes, a key is far shorter", len(text))
	}

	key := Clean(text)

	parts := strings.Split(key, ".")
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		return none, refuse(BadShape, "a key is three parts with a full stop between them")
	}

	if parts[0] != Prefix {
		return none, refuse(BadShape, "a key begins with %s", Prefix)
	}

	if base64.RawURLEncoding.DecodedLen(len(parts[1])) > MaxPayload {
		return none, refuse(BadShape, "the payload is larger than %d bytes", MaxPayload)
	}

	payload, err := base64.RawURLEncoding.Strict().DecodeString(parts[1])
	if err != nil {
		return none, refuse(BadShape, "the payload is not base64url")
	}

	sig, err := base64.RawURLEncoding.Strict().DecodeString(parts[2])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return none, refuse(BadShape, "the signature is not one")
	}

	// Which key signed it. Read loosely: this is the one thing taken from
	// a payload before its signature is checked.
	var named struct {
		Kid string `json:"kid"`
	}

	if err := json.Unmarshal(payload, &named); err != nil {
		return none, refuse(BadShape, "the payload is not JSON")
	}

	pub, ok := trustedKey(named.Kid)
	if !ok {
		return none, refuse(UnknownKey, "signed with a key this version does not know")
	}

	if !ed25519.Verify(pub, []byte(parts[0]+"."+parts[1]), sig) {
		return none, refuse(BadSignature, "the signature does not fit")
	}

	// From here on the payload is ours: what is wrong with it is our
	// mistake at issuing, and is still refused.
	var l Licence

	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&l); err != nil {
		return none, refuse(BadShape, "the payload has a field this version does not know, or one of the wrong kind")
	}

	if _, err := dec.Token(); err != io.EOF {
		return none, refuse(BadShape, "the payload has something after its end")
	}

	if l.V != 1 {
		return none, refuse(BadShape, "version %d of the payload is not read by this program", l.V)
	}

	if l.Edition != Edition {
		return none, refuse(WrongEdition, "the key is for another edition")
	}

	if l.Seats < 1 {
		return none, refuse(BadShape, "a licence is for at least one seat")
	}

	if strings.TrimSpace(l.ID) == "" || strings.TrimSpace(l.Company) == "" {
		return none, refuse(BadShape, "a licence names its number and its company")
	}

	from, err1 := time.Parse(day, l.From)
	until, err2 := time.Parse(day, l.Until)
	_, err3 := time.Parse(day, l.Issued)

	if err1 != nil || err2 != nil || err3 != nil {
		return none, refuse(BadShape, "a date in the key is not a date")
	}

	if until.Before(from) {
		return none, refuse(BadShape, "the last day is before the first")
	}

	/*
	 * A test licence is ours, for trying the program out, and signed with
	 * the same key as a company's. It is believed only for a short while:
	 * one that runs for longer than MaxTestDays from its first day to its
	 * last is refused, so a key made for a trial is never a year's
	 * licence for an office.
	 */
	if l.Test && until.Sub(from) > MaxTestDays*24*time.Hour {
		return none, refuse(TestTooLong, "a test licence runs for at most %d days", MaxTestDays)
	}

	return l, nil
}

/*
 * Issue writes the key for a licence, signed with key. It is here for the
 * tests of every package that needs a licence; the real keys are issued by
 * a program outside this repository, which holds the one private key that
 * trusted names.
 */
func Issue(l Licence, key ed25519.PrivateKey) (string, error) {
	if len(key) != ed25519.PrivateKeySize {
		return "", errors.New("licence: not a signing key")
	}

	payload, err := json.Marshal(l)
	if err != nil {
		return "", err
	}

	if len(payload) > MaxPayload {
		return "", fmt.Errorf("licence: the payload is %d bytes, more than %d", len(payload), MaxPayload)
	}

	signed := Prefix + "." + base64.RawURLEncoding.EncodeToString(payload)

	return signed + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(signed))), nil
}

// State is where in its life a licence is.
type State string

const (
	NotYet State = "not_yet" // before the first day
	Active State = "active"  // working, the end is far
	Ending State = "ending"  // working, the end is within EndingDays
	Grace  State = "grace"   // past the last day, still working for GraceDays
	Ended  State = "ended"   // over
)

// States are every state a licence can be in, in the order they come.
func States() []State { return []State{NotYet, Active, Ending, Grace, Ended} }

// Status is what a licence means at one moment.
type Status struct {
	State State `json:"state"`

	// Works is whether the Business functions work now: in Active, Ending
	// and Grace.
	Works bool `json:"works"`

	// DaysLeft is, in Ending, the days until the last day is over (1 on
	// the last day); in Grace, the days of grace still to come (1 on the
	// last of them); otherwise 0.
	DaysLeft int `json:"days_left,omitempty"`

	// Why is the fixed reason when it does not work: NotYetKey or EndedKey.
	Why string `json:"why,omitempty"`
}

/*
 * Decide is what l means at now. Days are counted in UTC: a licence's last
 * day is over at the same moment everywhere, and the day of slack at the
 * start and the two weeks of grace at the end are far wider than any time
 * zone.
 *
 * Hand it a time that has been through Clock.
 */
func Decide(l Licence, now time.Time) Status {
	start, end := l.Starts(), l.Ends()

	// A licence that was not read by Read has no dates: it is over.
	if start.IsZero() || end.IsZero() {
		return Status{State: Ended, Why: EndedKey}
	}

	graceEnd := end.AddDate(0, 0, GraceDays)

	switch {
	case now.Before(start.Add(-StartSlack)):
		return Status{State: NotYet, Why: NotYetKey}
	case !now.Before(graceEnd):
		return Status{State: Ended, Why: EndedKey}
	case !now.Before(end):
		return Status{State: Grace, Works: true, DaysLeft: daysUntil(now, graceEnd)}
	case !now.Before(end.AddDate(0, 0, -EndingDays)):
		return Status{State: Ending, Works: true, DaysLeft: daysUntil(now, end)}
	}

	return Status{State: Active, Works: true}
}

// daysUntil is how many days, begun ones counted whole, lie between now
// and then.
func daysUntil(now, then time.Time) int {
	left := then.Sub(now)
	days := int(left / (24 * time.Hour))

	if left%(24*time.Hour) > 0 {
		days++
	}

	return days
}

/*
 * Clock is the time to decide by, and the latest time to keep.
 *
 * seen is the latest time this program has read off the clock before (kept
 * sealed with the office's local state). A clock more than ClockSlack
 * behind it has been turned back, and the time decided by is then the
 * latest one seen: turning the clock back does not bring an ended licence
 * back, and does no other harm either. The slack is for a clock corrected
 * by a few minutes and for the hour that changes twice a year on a
 * computer that keeps local time.
 */
func Clock(now, seen time.Time) (use, keep time.Time) {
	if seen.IsZero() || now.After(seen) {
		return now, now
	}

	if seen.Sub(now) > ClockSlack {
		return seen, seen
	}

	return now, seen
}

/*
 * End is the last characters of a key, the part safe to show: enough to
 * tell two keys apart, never enough to use one. The pages show the
 * company, the seats, the last day and the licence's number; the whole key
 * is never shown again after it was entered.
 */
func End(text string) string {
	key := Clean(text)
	if len(key) < 24 {
		return ""
	}

	return key[len(key)-4:]
}
