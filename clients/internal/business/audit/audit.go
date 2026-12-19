/*
 * Package audit is the audit log of an office: for each seat, one file in
 * the office folder (audit/<seat>.jsonl) with a line for everything that
 * seat's assistant did. What was done, never what was said or answered: a
 * line carries the same short, redacted sentence the person's own "What I
 * did" list shows, and nothing more.
 *
 * The log is in a folder its own author can write to, and so can others.
 * Two things make it worth reading all the same:
 *
 *   - Every line is signed by the seat's key. Nobody else can write a line
 *     that passes as that seat's, and nobody can change one.
 *   - Every line carries the SHA-256 of the line before it and its own
 *     number. A line taken out of the middle, put in another place or
 *     written over by its own author leaves the next line pointing at
 *     something that is no longer there.
 *
 * Verify says "intact" or "broken at line N" with a fixed reason.
 *
 * What it cannot say, and does not claim: a seat that cuts whole lines off
 * the END of its own log, or never writes one, leaves a shorter log that
 * is intact as far as it goes. The log proves what is in it; it is not a
 * proof that nothing else happened.
 *
 * A crash while a line is being written leaves a torn line at the end of
 * the file: bytes with no line break after them. That must not end the
 * log, so it is decided here once: Append sets the torn piece aside (into
 * audit/<seat>.torn, where it can be looked at) and writes the next line
 * after the last whole one; Verify reports a torn end as torn, not as
 * broken.
 */
package audit

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"pn-scripts-assistant/internal/business/office"
)

// Kind is what a line is about.
type Kind string

const (
	Tool     Kind = "tool"     // a tool was used
	Decision Kind = "decision" // the person said yes or no on a card
	Setting  Kind = "setting"  // a setting was changed
	Library  Kind = "library"  // something was published to or removed from the shared library
	Approval Kind = "approval" // an approval was asked for or given
	Office   Kind = "office"   // the office itself: joined, left, held, a rule changed
)

// Kinds are every kind, in the order a page lists them.
func Kinds() []Kind { return []Kind{Tool, Decision, Setting, Library, Approval, Office} }

// Line is one line of a seat's log. The order of the fields is the order
// they are signed and written in.
type Line struct {
	N       int64     `json:"n"` // 1 for the first line
	At      time.Time `json:"at"`
	Seat    string    `json:"seat"`
	Kind    Kind      `json:"kind"`
	What    string    `json:"what"`    // the tool's name, or a fixed word
	Outcome string    `json:"outcome"` // a fixed word: done, refused, failed, ...
	Summary string    `json:"summary"` // the short redacted sentence
	Prev    string    `json:"prev"`    // SHA-256 of the line before, in hex; empty in the first
	Sig     string    `json:"sig"`
}

// Event is what happened, as the caller says it.
type Event struct {
	Kind    Kind
	What    string
	Outcome string
	Summary string
}

// Limits of a line. A line is always far shorter than the piece of the
// file Append reads to find the last one.
const (
	MaxWord    = 100 // runes in What and in Outcome
	MaxSummary = 500 // runes in Summary
	MaxFile    = 64 << 20

	tailRead = 256 << 10
	cutMark  = " [cut]"
)

// The fixed reasons a log is broken.
const (
	Changed      = "audit.changed"   // a line is not as it was written, or not where it was
	Missing      = "audit.missing"   // one or more lines before this one are gone
	BadSignature = "audit.signature" // not signed by this seat's key: changed, or written by somebody else
	WrongSeat    = "audit.seat"      // a line of another seat in this seat's log
	TooBig       = "audit.too_big"   // the log is larger than this program reads
	BadEvent     = "audit.event"     // not something that can be written down
)

// ReasonKeys are every reason this package gives, in a fixed order.
func ReasonKeys() []string {
	return []string{Changed, Missing, BadSignature, WrongSeat, TooBig, BadEvent}
}

func (l Line) signedBytes() ([]byte, error) {
	l.Sig = ""

	return json.Marshal(l)
}

func hashOf(line []byte) string {
	sum := sha256.Sum256(line)

	return hex.EncodeToString(sum[:])
}

// oneLine is s as plain text on one line of at most max runes.
func oneLine(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
			return ' '
		}

		return r
	}, strings.ToValidUTF8(s, "?"))

	s = strings.TrimSpace(s)

	if utf8.RuneCountInString(s) > max {
		r := []rune(s)
		s = string(r[:max-len(cutMark)]) + cutMark
	}

	return s
}

// One program writes one seat's log; this keeps two of its own goroutines
// from writing the same number twice.
var appending sync.Mutex

func tornFile(seat string) (string, error) {
	if !office.ValidID(seat) {
		return "", fmt.Errorf("audit: %q is not a seat", seat)
	}

	return office.AuditDir + "/" + seat + ".torn", nil
}

/*
 * Append writes the next line of seat's log: numbered one after the last
 * whole line, carrying that line's hash, signed with key, in one write.
 *
 * A torn end is set aside first (see the package comment). When the office
 * folder is away the error is the folder's, nothing is written and nothing
 * is lost: the caller keeps the event and writes it when the folder is
 * back.
 */
func Append(folder, seat string, key ed25519.PrivateKey, e Event, now time.Time) (Line, error) {
	var none Line

	known := false
	for _, k := range Kinds() {
		known = known || k == e.Kind
	}

	what, outcome := oneLine(e.What, MaxWord), oneLine(e.Outcome, MaxWord)

	if !known || what == "" || len(key) != ed25519.PrivateKeySize {
		return none, fmt.Errorf("audit: not an event to write down (%s)", BadEvent)
	}

	rel, err := office.AuditFile(seat)
	if err != nil {
		return none, err
	}

	appending.Lock()
	defer appending.Unlock()

	n, prev, err := end(folder, seat, rel)
	if err != nil {
		return none, err
	}

	l := Line{
		N: n + 1, At: office.Stamp(now), Seat: seat, Kind: e.Kind,
		What: what, Outcome: outcome, Summary: oneLine(e.Summary, MaxSummary), Prev: prev,
	}

	raw, err := l.signedBytes()
	if err != nil {
		return none, err
	}

	if l.Sig, err = office.Sign(key, office.PurposeAudit, raw); err != nil {
		return none, err
	}

	written, err := json.Marshal(l)
	if err != nil {
		return none, err
	}

	// The line and its line break in ONE write: a crash leaves all of it,
	// or a piece with no line break, which is how a torn line is known.
	if err := office.AppendFile(folder, rel, append(written, '\n')); err != nil {
		return none, err
	}

	return l, nil
}

/*
 * end is the number and the hash of the last whole line of a log, after
 * setting a torn end aside. 0 and "" for a log that is not there yet.
 */
func end(folder, seat, rel string) (n int64, prev string, err error) {
	tail, size, err := office.ReadTail(folder, rel, tailRead)
	if errors.Is(err, fs.ErrNotExist) {
		// No log yet. (When it is the folder that is away, the write that
		// follows fails: AppendFile makes no office folder.)
		return 0, "", nil
	}

	if err != nil {
		return 0, "", err
	}

	if size == 0 {
		return 0, "", nil
	}

	if tail[len(tail)-1] != '\n' {
		cut := bytes.LastIndexByte(tail, '\n') + 1
		torn := tail[cut:]

		// A torn piece longer than a line can be is not a torn line: it
		// is something else in the file's place, and is left for Verify.
		if cut == 0 && int64(len(tail)) < size {
			return 0, "", fmt.Errorf("audit: the log of %s does not end in a line (%s)", seat, Changed)
		}

		aside, err := tornFile(seat)
		if err != nil {
			return 0, "", err
		}

		if err := office.AppendFile(folder, aside, append(append([]byte{}, torn...), '\n')); err != nil {
			return 0, "", err
		}

		if err := office.TruncateFile(folder, rel, size-int64(len(torn))); err != nil {
			return 0, "", err
		}

		tail, size = tail[:cut], size-int64(len(torn))

		if size == 0 {
			return 0, "", nil
		}
	}

	body := tail[:len(tail)-1]
	start := bytes.LastIndexByte(body, '\n') + 1
	last := body[start:]

	var l Line

	if (start > 0 || int64(len(tail)) == size) && office.Strict(last, &l) == nil && l.N >= 1 {
		return l.N, hashOf(last), nil
	}

	/*
	 * The last line is not a line (somebody wrote into the log). The next
	 * line still goes after it, numbered by where it is: the log is broken
	 * at the damage, which Verify says, and what is written from now on is
	 * still signed and chained.
	 */
	whole, err := office.ReadFile(folder, rel, MaxFile)
	if err != nil {
		return 0, "", err
	}

	lines := bytes.Split(bytes.TrimSuffix(whole, []byte("\n")), []byte("\n"))

	return int64(len(lines)), hashOf(lines[len(lines)-1]), nil
}

// Result is what Verify found.
type Result struct {
	// Intact is whether every whole line is as its seat wrote it and none
	// is missing from before the last.
	Intact bool `json:"intact"`

	// Lines is how many lines are believed: all of them when intact, those
	// before the break when not.
	Lines int `json:"lines"`

	// BrokenAt is the first line (counted from 1, by its place in the
	// file) that does not fit, and Why the fixed reason.
	BrokenAt int    `json:"broken_at,omitempty"`
	Why      string `json:"why,omitempty"`

	// Torn is whether the file ends in a piece of a line: a crash while
	// writing. Not a break.
	Torn bool `json:"torn,omitempty"`
}

/*
 * Verify goes through a seat's log as it is in the file and gives back the
 * lines that are believed and where, if anywhere, the log is broken. The
 * key is the one the believed manifest gives the seat.
 *
 * For each line, in this order: it is one line exactly as this program
 * writes them (Changed); it is this seat's (WrongSeat); its number is its
 * place (Missing when lines before it are gone, Changed when it is out of
 * its place); it carries the hash of the line before it (Changed: that
 * line was written over); it is signed by the seat's key (BadSignature).
 */
func Verify(raw []byte, seat office.Seat) ([]Line, Result) {
	var (
		res   Result
		lines []Line
	)

	if len(raw) == 0 {
		res.Intact = true

		return nil, res
	}

	pieces := bytes.Split(raw, []byte("\n"))

	// What follows the last line break: nothing, or a torn line.
	if last := pieces[len(pieces)-1]; len(last) > 0 {
		res.Torn = true
	}

	pieces = pieces[:len(pieces)-1]

	numbers := make([]int64, len(pieces))
	parsed := make([]Line, len(pieces))
	canonical := make([]bool, len(pieces))

	for i, p := range pieces {
		var l Line

		if office.Strict(p, &l) != nil {
			continue
		}

		if again, err := json.Marshal(l); err == nil && bytes.Equal(again, p) {
			canonical[i], parsed[i], numbers[i] = true, l, l.N
		}
	}

	broken := func(i int, why string) ([]Line, Result) {
		res.BrokenAt, res.Why, res.Lines = i+1, why, len(lines)

		return lines, res
	}

	prev := ""

	for i, p := range pieces {
		l, want := parsed[i], int64(i+1)

		switch {
		case !canonical[i]:
			return broken(i, Changed)
		case l.Seat != seat.Seat:
			return broken(i, WrongSeat)
		case l.N > want:
			// Is the line that belongs here further down? Then lines
			// were moved, not removed.
			for _, later := range numbers[i+1:] {
				if later == want {
					return broken(i, Changed)
				}
			}

			return broken(i, Missing)
		case l.N < want || l.Prev != prev:
			return broken(i, Changed)
		}

		signed, err := l.signedBytes()
		if err != nil || !office.Fits(seat.Key, office.PurposeAudit, signed, l.Sig) {
			return broken(i, BadSignature)
		}

		lines = append(lines, l)
		prev = hashOf(p)
	}

	res.Intact, res.Lines = true, len(lines)

	return lines, res
}

/*
 * Read reads and verifies the log of one seat from the office folder. A
 * seat that has written nothing yet has an intact, empty log. A log larger
 * than MaxFile is not read: broken at line 1, TooBig.
 */
func Read(folder string, seat office.Seat) ([]Line, Result, error) {
	rel, err := office.AuditFile(seat.Seat)
	if err != nil {
		return nil, Result{}, err
	}

	raw, err := office.ReadFile(folder, rel, MaxFile)
	if errors.Is(err, fs.ErrNotExist) {
		// A folder that is away is not an empty log.
		if gone := office.Reachable(folder); gone != nil {
			return nil, Result{}, gone
		}

		return nil, Result{Intact: true}, nil
	}

	if office.Why(err) == office.FileTooBig {
		return nil, Result{BrokenAt: 1, Why: TooBig}, nil
	}

	if err != nil {
		return nil, Result{}, err
	}

	lines, res := Verify(raw, seat)

	return lines, res, nil
}

// Filter chooses lines. An empty field chooses everything.
type Filter struct {
	Seat  string    // lines of this seat
	Kind  Kind      // lines of this kind
	From  time.Time // at or after
	Until time.Time // before
}

// Days is the filter for whole days, the first and the last both counted,
// as YYYY-MM-DD in the place loc: the person's own days, not UTC's. An
// empty day leaves that side open.
func Days(first, last string, loc *time.Location) (from, until time.Time, err error) {
	if loc == nil {
		loc = time.UTC
	}

	if first != "" {
		if from, err = time.ParseInLocation("2006-01-02", first, loc); err != nil {
			return from, until, fmt.Errorf("audit: %q is not a day", first)
		}
	}

	if last != "" {
		if until, err = time.ParseInLocation("2006-01-02", last, loc); err != nil {
			return from, until, fmt.Errorf("audit: %q is not a day", last)
		}

		until = until.AddDate(0, 0, 1)
	}

	if first != "" && last != "" && !from.Before(until) {
		return from, until, errors.New("audit: the last day is before the first")
	}

	return from, until, nil
}

// Select is the lines f chooses, in the order given.
func Select(lines []Line, f Filter) []Line {
	out := []Line{}

	for _, l := range lines {
		switch {
		case f.Seat != "" && l.Seat != f.Seat:
		case f.Kind != "" && l.Kind != f.Kind:
		case !f.From.IsZero() && l.At.Before(f.From):
		case !f.Until.IsZero() && !l.At.Before(f.Until):
		default:
			out = append(out, l)
		}
	}

	return out
}

/*
 * Cell is a value made safe for a spreadsheet. A cell that begins with =,
 * +, - or @ (or a tab or a carriage return, which some programs skip
 * before looking) is read by a spreadsheet as a formula, and a formula can
 * fetch from the web or start a program. The summary of a line is text an
 * assistant wrote about a mail or a page somebody else wrote: exactly
 * where such a cell would come from. An apostrophe in front makes it text.
 */
func Cell(value string) string {
	if value == "" {
		return value
	}

	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	}

	return value
}

var headers = map[string][]string{
	"en": {"No.", "Time (UTC)", "Seat", "Name", "Kind", "What", "Outcome", "Summary"},
	"bg": {"№", "Време (UTC)", "Работно място", "Име", "Вид", "Действие", "Резултат", "Описание"},
}

// Languages are the languages a header can be written in.
func Languages() []string { return []string{"en", "bg"} }

/*
 * WriteCSV writes lines as a table for a spreadsheet, with a header in
 * lang ("bg", anything else is English). names gives each seat's name by
 * its id, and may be nil. Every cell goes through Cell.
 *
 * The file begins with the mark by which spreadsheet programs know UTF-8,
 * without which Cyrillic opens as noise in the most used of them.
 */
func WriteCSV(w io.Writer, lines []Line, lang string, names map[string]string) error {
	header, ok := headers[lang]
	if !ok {
		header = headers["en"]
	}

	if _, err := w.Write([]byte("\xef\xbb\xbf")); err != nil {
		return err
	}

	out := csv.NewWriter(w)
	out.UseCRLF = true

	if err := out.Write(header); err != nil {
		return err
	}

	for _, l := range lines {
		row := []string{
			fmt.Sprint(l.N), l.At.UTC().Format("2006-01-02 15:04:05"), l.Seat, names[l.Seat],
			string(l.Kind), l.What, l.Outcome, l.Summary,
		}

		for i := range row {
			row[i] = Cell(row[i])
		}

		if err := out.Write(row); err != nil {
			return err
		}
	}

	out.Flush()

	return out.Error()
}
