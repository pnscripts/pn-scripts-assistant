package learning

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

/*
 * A line that appears in many documents is a template, not a fact.
 *
 * This is the rule that the owner's queue was asking for. Grouped by folder, the
 * 9,199 things waiting for him were dominated by files that repeat: a manual
 * whose every page carries the same banner, a mail template kept in thirty
 * languages, a vendored library whose schema files share a licence header, a
 * folder of invoices carrying the same VAT note at the foot of each one. Every
 * copy arrived as a separate thing to remember, and each was perfectly true.
 *
 * Judged on the line itself rather than on the sentence built around it. The
 * stored form is "<name>, a PDF document at <path>, says: <line>", which is
 * different for every file — so nothing downstream that compares whole
 * observations, by text or by meaning, can see that the interesting half is
 * identical. It has to be caught here, where the line is still a line.
 *
 * In memory and for the life of the process, which is the right span: a pass
 * over a drive is one process, and a document already read is not opened again
 * on the next one.
 *
 * What a template is not is a line that nobody says. A document that is not
 * asked about such a line says it all the same, and when the others drop it
 * that one is who still does (tenth review, 31.12.2026: a price in four lists
 * of the knowledge folder was forgotten without a word when the first three
 * changed). So its line is put on record as said and no more
 * (decided.common), and a document counts only while it says the line.
 */
type seenLines struct {
	mu sync.Mutex

	// How many distinct documents each line has turned up in.
	in map[string]int

	// Which documents say a line, the newest last, so a sentence repeated
	// within one file, or a file read again because it changed, counts once
	// for it. All of them: with only the first four kept, a line that
	// hundreds say was no form's any more when two old ones were archived
	// (eleventh review, 01.01.2027).
	from map[string][]string

	// The lines each document is counted for: no more than worthKeeping.
	of map[string][]string
}

var repeated = &seenLines{in: map[string]int{}, from: map[string][]string{}}

/*
 * boilerplate records that a line was found in a document and reports whether
 * it has been found in too many.
 *
 * The counting happens whether or not the line is kept, so the third document
 * to carry it is the last one that does.
 */
func (s *seenLines) boilerplate(line, document string) bool {
	key := fingerprint(line)

	if key == "" {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !slices.Contains(s.of[document], key) {
		s.from[key] = append(s.from[key], document)
		s.in[key]++

		if s.of == nil {
			s.of = map[string][]string{}
		}

		s.of[document] = append(s.of[document], key)
	}

	return s.in[key] > SeenInThisManyDocuments
}

// readAgain stops counting a document for the lines it no longer says: text
// is what it says now, all that was read of it and not only the lines worth
// keeping, which a new sentence on top moves.
func (s *seenLines) readAgain(document, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.of[document]) == 0 {
		return
	}

	says := map[string]bool{}
	for line := range strings.SplitSeq(text, "\n") {
		says[fingerprint(line)] = true
	}

	for _, key := range slices.Clone(s.of[document]) {
		if !says[key] {
			s.drop(key, document)
		}
	}
}

/*
 * deleted stops counting the documents that were deleted for the lines of one
 * that is there. Only those of its own folder are looked for: that folder
 * answers, and another may be on a drive in a drawer or a share that hangs.
 * And only until as many are found as make it a form's: the newest first, so
 * that a folder of thousands is not looked through for each of its documents.
 */
func (s *seenLines) deleted(document string, lines []string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, line := range lines {
		key := fingerprint(line)

		// Not a template's yet: it does not matter who says it.
		if s.in[key] < SeenInThisManyDocuments {
			continue
		}

		there := 0

		for at := len(s.from[key]) - 1; at >= 0 && there < SeenInThisManyDocuments; at-- {
			other := s.from[key][at]

			if other == document {
				continue
			}

			if filepath.Dir(other) == filepath.Dir(document) {
				if _, err := os.Stat(other); os.IsNotExist(err) {
					s.drop(key, other)

					continue
				}
			}

			there++
		}
	}
}

// drop takes one document from the count of one line. s.mu is held.
func (s *seenLines) drop(key, document string) {
	is := func(one string) func(string) bool { return func(other string) bool { return other == one } }

	s.from[key] = slices.DeleteFunc(s.from[key], is(document))
	s.in[key] = len(s.from[key])

	if s.of[document] = slices.DeleteFunc(s.of[document], is(key)); len(s.of[document]) == 0 {
		delete(s.of, document)
	}

	if s.in[key] == 0 {
		delete(s.from, key)
		delete(s.in, key)
	}
}

// Forget empties the record. For tests, and for a fresh pass that should judge
// repetition on its own evidence rather than on a previous run's.
func (s *seenLines) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.in = map[string]int{}
	s.from = map[string][]string{}
	s.of = nil
}

/*
 * fingerprint is the line with case and spacing taken out of it.
 *
 * Those two only, because a template rendered twice differs in neither in any
 * way that matters.
 *
 * Digits were stripped as well, at first, on the reasoning that an invoice
 * number and a page number are exactly the parts that vary while the sentence
 * around them stays the same. A test of twelve different notes threw eleven of
 * them away: they differed by a number, which is what made them different, and
 * without digits they were one line repeated. A number in a sentence is
 * usually the content — an amount, a date, a week — and a rule that cannot
 * tell "week 3" from "week 7" cannot tell a set of weekly reports from a form.
 *
 * The case it was defending turned out to be covered anyway: "Page 3 of 12" is
 * four words and never gets this far. See LeastWordsInAStatement.
 */
func fingerprint(line string) string {
	return strings.Join(strings.Fields(strings.ToLower(line)), " ")
}
