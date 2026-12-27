// Package notdone says that something was NOT done when the answer, or the
// silence of it, lets a person believe that it was.
//
// A small model wrote "Here is the email again, sent directly" after its only
// step had failed: nothing had been sent, and the person read that it had. The
// persona asks for honesty, and a model of three billion parameters forgets
// it; what was done is known to the program, so the program says it.
//
// The rules here read words only to find what was ASKED for and what the
// answer CLAIMS. Whether it happened is never read from words: it is what the
// steps of the turn did. The answer itself is never changed or hidden; one
// sentence of the program's goes above it, and it says no more than is
// known: nothing was sent NOW.
package notdone

import (
	"strings"

	"pn-scripts-assistant/internal/brain/llm"
)

// Kind is a deed that cannot be taken back, or that a person relies on.
type Kind string

const (
	Sent     Kind = "sent"
	Deleted  Kind = "deleted"
	Paid     Kind = "paid"
	Calendar Kind = "calendar" // an entry in the calendar, or a reminder
)

// Kinds is every kind, in the order they are said.
var Kinds = []Kind{Sent, Deleted, Paid, Calendar}

// Step is one call of a tool in the turn, as far as the program knows it.
type Step struct {
	// Does is what the call does when it works.
	Does []Kind

	// Unseen is a call whose effect the program cannot see (a command, a
	// page in a browser, another program, an integration): when it worked,
	// anything may have been done, and nothing is said against the answer.
	Unseen bool

	// Changes is a call that changed something of its own (a to-do, a
	// file). It may be what the person calls "deleted" or "in my
	// calendar", so it is not contradicted there; it sends and pays
	// nothing.
	Changes bool

	// Drafts is a message kept as a draft.
	Drafts bool

	Failed bool
	Why    string // what it answered when it failed
}

// Turn is what the rules are given.
type Turn struct {
	Asked   string // what the person wrote
	Before  string // what they wrote the time before
	Offered string // what the assistant answered then
	Reply   string // the answer now
	Steps   []Step

	Done  map[Kind]bool // done earlier in this conversation
	Ever  map[Kind]bool // done at any time the record still holds
	Waits map[Kind]bool // a card of this conversation waits for a yes
}

// Say is the sentence that goes above the answer, or nothing when the answer
// leaves nobody believing something untrue.
func Say(t Turn) string {
	bg := t.bulgarian()

	var out []string

	for _, k := range Kinds {
		if s := t.about(k, bg); s != "" {
			out = append(out, s)
		}
	}

	return strings.Join(out, "\n")
}

func (t Turn) bulgarian() bool {
	for _, s := range []string{t.Asked, t.Reply} {
		if hasLetters(s) {
			return llm.SaysBulgarian(s)
		}
	}

	return false
}

func (t Turn) about(k Kind, bg bool) string {
	if t.happened(k) {
		return ""
	}

	var (
		asked  = t.askedFor(k)
		words  = writing(t.Asked)
		said   = spoken(t.Reply, words && !asked)
		claims = claimed(k, said, asked, words)
		failed = t.failed(k)
	)

	switch {
	case asked && claims:
		// Said to be done and not done. An answer that reminds of the
		// message sent before is about that one.
		if t.Done[k] && speaksOfBefore(said) {
			return ""
		}
	case asked && k == Sent:
		// Asked for and not done, and the answer says neither: a letter
		// written out below a request to send it reads as sent.
		if !failed && (owns(k, said) || asksBack(k, said) || t.Done[k] && speaksOfBefore(said)) {
			return ""
		}
	case asked:
		if !failed || owns(k, said) {
			return ""
		}
	case claims:
		if t.Done[k] || speaksOfBefore(said) || quotes(k, t.Asked) || t.Ever[k] && asksWhether(t.Asked) {
			return ""
		}
	default:
		return ""
	}

	return sentence(k, claims, t.why(k, bg), bg)
}

// happened reports a deed the steps show, or one they may have done unseen.
func (t Turn) happened(k Kind) bool {
	for _, s := range t.Steps {
		if !s.Failed && s.May(k) {
			return true
		}
	}

	return false
}

func (t Turn) failed(k Kind) bool {
	for _, s := range t.Steps {
		if s.Failed && (has(s.Does, k) || k == Sent && s.Drafts) {
			return true
		}
	}

	return false
}

func has(list []Kind, k Kind) bool {
	for _, x := range list {
		if x == k {
			return true
		}
	}

	return false
}

/* ---------- what the person reads ---------- */

var nothing = map[Kind][2]string{
	Sent:     {"Nothing was sent just now", "Сега не беше изпратено нищо"},
	Deleted:  {"Nothing was deleted just now", "Сега не беше изтрито нищо"},
	Paid:     {"Nothing was paid just now", "Сега не беше платено нищо"},
	Calendar: {"Nothing was put in the calendar or kept as a reminder just now", "Сега не беше записано нищо в календара или като напомняне"},
}

func sentence(k Kind, claims bool, why string, bg bool) string {
	s := pick(nothing[k], bg)

	if claims {
		s += pick([2]string{", whatever the answer below says", ", каквото и да пише в отговора по-долу"}, bg)
	}

	return s + ": " + why
}

func pick(words [2]string, bg bool) string {
	if bg {
		return words[1]
	}

	return words[0]
}

// notBegun is the reason when no step for it ran at all.
var notBegun = map[Kind][2]string{
	Sent:     {"the sending was never started. Ask once more.", "изпращането изобщо не започна. Помолете още веднъж."},
	Deleted:  {"the deleting was never started. Ask once more.", "изтриването изобщо не започна. Помолете още веднъж."},
	Paid:     {"no payment was started.", "никакво плащане не е започвало."},
	Calendar: {"it was never started. Ask once more.", "записването изобщо не започна. Помолете още веднъж."},
}

func (t Turn) why(k Kind, bg bool) string {
	if t.Waits[k] {
		return pick([2]string{"it waits for your yes on the card.", "чака вашето „да“ на картата."}, bg)
	}

	drafted, last := false, ""

	for _, s := range t.Steps {
		switch {
		case !s.Failed && s.Drafts:
			drafted = true
		case s.Failed && (has(s.Does, k) || k == Sent && s.Drafts):
			last = s.Why
		}
	}

	kept := pick([2]string{"the message is kept as a draft on the Mail page and waits for you.",
		"писмото е запазено като чернова в „Поща“ и чака вас."}, bg)

	switch {
	case last != "" && drafted && k == Sent:
		return pick(because(last), bg) + " " + upper(kept)
	case last != "":
		return pick(because(last), bg)
	case drafted && k == Sent:
		return kept
	}

	return pick(notBegun[k], bg)
}

/*
 * because is a failed step's answer in the person's words. What a tool
 * answers is English and written for the model; the common reasons are said
 * plainly, and the rest is left where it is, in the step under the answer.
 */
func because(said string) [2]string {
	s := strings.ToLower(said)

	any := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(s, p) {
				return true
			}
		}

		return false
	}

	switch {
	case any("told me never", "stopped by your rule", "refused by", "not allowed", "switched off", "\" is off", "are stopped"):
		return [2]string{"your own settings or rules do not allow it.", "вашите настройки или правила не го позволяват."}
	case any("no mailbox", "mail account set up", "mail account is set up"):
		return [2]string{"no mail account is set up in Settings.", "в „Настройки“ няма зададена пощенска кутия."}
	case any("authentication", "authenticate", "auth ", "login", "password", "credentials", " 535", "535 "):
		return [2]string{"the mail server did not accept the name or the password.", "пощенският сървър не прие името или паролата."}
	case any("connection refused", "no such host", "timeout", "timed out", "unreachable", "connection reset", "dial tcp", "actively refused"):
		return [2]string{"the server could not be reached.", "сървърът не отговори."}
	case any("[[", "not sent: \"", "placeholder", "still has a question"):
		return [2]string{"the text still has a place that nobody filled in.", "в текста още има място, което никой не е попълнил."}
	case any("which message it answers", "was not read in this conversation", "no message with that reference", "there is no message"):
		return [2]string{"the message it answers was not found.", "писмото, на което се отговаря, не беше намерено."}
	}

	return [2]string{"the step for it did not work. What it said is in the steps under the answer.",
		"стъпката за това не успя. Какво отговори тя, пише в стъпките под отговора."}
}

func upper(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}

	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// May reports whether this step, had it worked, is one that did k or could
// have done it unseen.
func (s Step) May(k Kind) bool {
	return s.Unseen || s.Changes && (k == Deleted || k == Calendar) || has(s.Does, k)
}
