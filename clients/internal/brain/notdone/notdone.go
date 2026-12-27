// Package notdone says that something was NOT done when the answer, or the
// silence of it, lets a person believe that it was.
//
// A small model wrote "Here is the email again, sent directly" after its only
// step had failed: nothing had been sent, and the person read that it had. The
// persona asks for honesty, and a model of three billion parameters forgets
// it; what was done is known to the program, so the program says it.
//
// Every call that does something lasting leaves a Deed: what kind, to whom or
// to what, and how it ended. When one of them did not simply succeed, Account
// tells them all, each for itself, from the records and from nothing else.
//
// Words are read only where there is no record at all: an answer that says
// "I've sent it" in a turn that tried nothing (Claimed, in words.go). What is
// added then is a plain fact that is true whatever the words meant.
package notdone

import (
	"strings"

	"pn-scripts-assistant/internal/brain/llm"
)

// Kind is a deed that lasts: it cannot be taken back, or a person relies on it.
type Kind string

const (
	Sent     Kind = "sent"
	Drafted  Kind = "drafted"
	Deleted  Kind = "deleted"
	Paid     Kind = "paid"
	Calendar Kind = "calendar" // a new entry
	Moved    Kind = "moved"    // an entry changed or cancelled
	Reminder Kind = "reminder"
	Saved    Kind = "saved"   // a file written
	Changed  Kind = "changed" // one change inside a file
	Other    Kind = "other"   // anything else that changes something
	Ran      Kind = "ran"     // a command, a page, another program: its end is all that is known
)

// Outcome is how a deed ended.
type Outcome int

const (
	Done Outcome = iota
	Failed
	Refused // stopped before it began: a rule, a permission, a switch
	Waiting // a card asks for a yes
)

// Deed is one call that does something lasting.
type Deed struct {
	Kind Kind

	What  string // to whom, or what: as the person reads it
	About string // what tells it from another to the same: the subject, the hour

	// Key names the deed itself: the same kind with the same key is the same
	// deed tried again. Empty when the call did not say what it was for.
	Key string

	Outcome Outcome
	Why     string // what it answered when it did not succeed

	// Quiet is a call whose failure is nothing by itself (a command that
	// only looks): said when it waits or was refused, not when it failed.
	Quiet bool

	// Unseen is a call that may have done anything: no answer is
	// contradicted by words after one of them ran.
	Unseen bool
}

func (d Deed) same(other Deed) bool { return d.Kind == other.Kind && d.Key == other.Key }

/*
 * Settled is each deed once, as it ended: a later try of the same deed
 * stands for the earlier one, and a deed that was done stays done. A call
 * that named nothing is dropped when a later one of its kind went on.
 */
func Settled(deeds []Deed) []Deed {
	var out []Deed

next:
	for i, d := range deeds {
		if d.Kind == "" || d.Quiet && d.Outcome == Failed {
			continue
		}

		if d.Key == "" && d.Outcome != Done {
			for _, later := range deeds[i+1:] {
				if later.Kind == d.Kind && (later.Outcome == Done || later.Outcome == Waiting || later.Key == "") {
					continue next
				}
			}
		}

		for j := range out {
			if d.Key == "" || !out[j].same(d) {
				continue
			}

			if out[j].Outcome != Done {
				out[j] = d
			}

			continue next
		}

		out = append(out, d)
	}

	return out
}

/*
 * Account is what happened, from the records: nothing when every deed was
 * done. card is a turn that ends in a card with nothing of the model's above
 * it: the card says itself what waits, so only a failure is reason to tell.
 */
func Account(deeds []Deed, card, bg bool) string {
	deeds = Settled(deeds)

	amiss := false
	for _, d := range deeds {
		amiss = amiss || d.Outcome == Failed || d.Outcome == Refused || d.Outcome == Waiting && !card
	}

	if !amiss {
		return ""
	}

	// A draft is also a message that was not sent, unless something was.
	alone := true
	for _, d := range deeds {
		alone = alone && !d.Unseen && d.Kind != Sent
	}

	var out []string

	for _, k := range kinds {
		for heading, o := range []Outcome{Done, Failed, Waiting} {
			var items []string

			for _, d := range deeds {
				if d.Kind == k && (d.Outcome == o || o == Failed && d.Outcome == Refused) {
					items = append(items, d.item(deeds, bg))
				}
			}

			if len(items) > 0 {
				words := said[k][heading]
				if k == Drafted && alone && o != Waiting {
					words = notSent[o]
				}

				out = append(out, pick(words, bg)+": "+strings.Join(items, "; ")+".")
			}
		}
	}

	return strings.Join(out, " ")
}

func (d Deed) item(all []Deed, bg bool) string {
	what := short(d.What)
	if what == "" {
		what = pick(nameless[d.Kind], bg)
	}

	// Two to the same: what each was about tells them apart.
	if d.About != "" {
		for _, x := range all {
			if x.Kind == d.Kind && x.What == d.What && x.Key != d.Key {
				what += ", " + short(d.About)

				break
			}
		}
	}

	switch d.Outcome {
	case Failed, Refused:
		return what + " (" + pick(because(d), bg) + ")"
	case Waiting:
		return what + " (" + pick([2]string{"waits for your yes", "чака вашето „да“"}, bg) + ")"
	}

	return what
}

// short is one line of a name.
func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")

	if r := []rune(s); len(r) > 80 {
		return strings.TrimSpace(string(r[:77])) + "..."
	}

	return strings.TrimRight(s, ".")
}

// Bulgarian is the language what is added is written in: that of what was
// asked, else that of the answer.
func Bulgarian(asked, reply string) bool {
	for _, s := range []string{asked, reply} {
		if hasLetters(s) {
			return llm.SaysBulgarian(s)
		}
	}

	return false
}

/* ---------- what the person reads ---------- */

var kinds = []Kind{Sent, Drafted, Deleted, Paid, Calendar, Moved, Reminder, Saved, Changed, Other, Ran}

// said is each kind done, not done, and not done yet.
var said = map[Kind][3][2]string{
	Sent:     {{"Sent", "Изпратено"}, {"Not sent", "Не е изпратено"}, {"Not sent yet", "Още не е изпратено"}},
	Drafted:  {{"Kept as a draft", "Запазено като чернова"}, {"Not kept as a draft", "Не е запазено като чернова"}, {"Not kept as a draft yet", "Още не е запазено като чернова"}},
	Deleted:  {{"Deleted", "Изтрито"}, {"Not deleted", "Не е изтрито"}, {"Not deleted yet", "Още не е изтрито"}},
	Paid:     {{"Paid", "Платено"}, {"Not paid", "Не е платено"}, {"Not paid yet", "Още не е платено"}},
	Calendar: {{"Put in the calendar", "Записано в календара"}, {"Not put in the calendar", "Не е записано в календара"}, {"Not in the calendar yet", "Още не е в календара"}},
	Moved:    {{"Changed in the calendar", "Променено в календара"}, {"Not changed in the calendar", "Не е променено в календара"}, {"Not changed in the calendar yet", "Още не е променено в календара"}},
	Reminder: {{"Kept as a reminder", "Записано като напомняне"}, {"Not kept as a reminder", "Не е записано като напомняне"}, {"Not kept as a reminder yet", "Още не е записано като напомняне"}},
	Saved:    {{"Saved", "Записан файл"}, {"Not saved", "Не е записан файл"}, {"Not saved yet", "Още не е записан файл"}},
	Changed:  {{"Changed", "Променен файл"}, {"A change not made in", "Неуспешна промяна във файл"}, {"A change not made yet in", "Още не е променен файл"}},
	Other:    {{"Done", "Направено"}, {"Not done", "Не е направено"}, {"Not done yet", "Още не е направено"}},
	Ran:      {{"Finished", "Приключи"}, {"Did not finish as it should", "Не приключи както трябва"}, {"Not started yet", "Още не е започнало"}},
}

var notSent = map[Outcome][2]string{
	Done:   {"Kept as a draft, not sent", "Запазено като чернова, не е изпратено"},
	Failed: {"Not kept as a draft and not sent", "Не е запазено като чернова и не е изпратено"},
}

var nameless = map[Kind][2]string{
	Sent:     {"a message with no recipient", "писмо без получател"},
	Drafted:  {"a message with no recipient", "писмо без получател"},
	Deleted:  {"it was not said what", "не беше казано какво"},
	Paid:     {"it was not said what", "не беше казано какво"},
	Calendar: {"an entry with no name", "запис без име"},
	Moved:    {"an entry with no name", "запис без име"},
	Reminder: {"a reminder with no text", "напомняне без текст"},
	Saved:    {"a file with no name", "без име"},
	Changed:  {"a file with no name", "без име"},
	Other:    {"it was not said what", "не беше казано какво"},
	Ran:      {"it was not said what", "не беше казано какво"},
}

func pick(words [2]string, bg bool) string {
	if bg {
		return words[1]
	}

	return words[0]
}

/*
 * because is a failed call's answer in the person's words. What a tool
 * answers is English and written for the model; the common reasons are said
 * plainly, and for the rest it is only said that it did not work.
 */
func because(d Deed) [2]string {
	s := strings.ToLower(d.Why)

	any := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(s, p) {
				return true
			}
		}

		return false
	}

	mail := d.Kind == Sent || d.Kind == Drafted

	switch {
	case any("told me never", "stopped by your rule", "not allowed", "refused by", "are stopped", "privacy setting"):
		return [2]string{"your own settings or rules do not allow it", "вашите настройки или правила не го позволяват"}
	case d.Outcome == Refused && any("switched off"):
		return [2]string{"it is switched off in the settings", "изключено е в настройките"}
	case d.Outcome == Refused && any("expert"):
		return [2]string{"it is another specialist's work", "това е работа на друг специалист"}
	case d.Outcome == Refused && any("no such tool"):
		return [2]string{"the program has no such tool", "програмата няма такъв инструмент"}
	case mail && any("no mailbox", "mail account set up", "mail account is set up", "no outgoing server"):
		return [2]string{"no mail account is set up in Settings", "в „Настройки“ няма зададена пощенска кутия"}
	case mail && any("authentication", "authenticate", "auth ", "login", "password", "credentials", "535 "):
		return [2]string{"the mail server did not accept the name or the password", "пощенският сървър не прие името или паролата"}
	case mail && any("connection refused", "no such host", "timeout", "timed out", "unreachable", "connection reset", "dial tcp", "actively refused"):
		return [2]string{"the mail server did not answer", "пощенският сървър не отговори"}
	case mail && any("not an email address"):
		return [2]string{"that is not an email address", "това не е имейл адрес"}
	case mail && any("needs something to say"):
		return [2]string{"no text was given for it", "не беше даден текст за него"}
	case mail && any("say who the message is for"):
		return [2]string{"it was not said to whom", "не беше казано до кого"}
	case mail && any("[[", "not sent: \"", "placeholder", "still has a question"):
		return [2]string{"the text still has a place that nobody filled in", "в текста още има място, което никой не е попълнил"}
	case mail && any("which message it answers", "was not read in this conversation", "no message with that reference", "there is no message"):
		return [2]string{"the message it answers was not found", "писмото, на което се отговаря, не беше намерено"}
	case !mail && any("no such file", "cannot find the file", "was not found", "does not exist", "not found"):
		return [2]string{"it was not found", "не беше намерено"}
	case !mail && any("permission denied", "access is denied"):
		return [2]string{"this computer does not allow it", "компютърът не го позволява"}
	case d.Outcome == Refused:
		return [2]string{"it could not be done as asked", "не можеше да стане така, както беше поискано"}
	}

	return [2]string{"the step for it did not work", "стъпката за това не успя"}
}
