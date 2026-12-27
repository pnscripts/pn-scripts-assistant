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
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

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
	Unknown // it began, and nothing says how it ended
)

/*
 * Deed is one call that does something lasting. It is known by the call
 * itself: two mails to one person under one subject are two deeds when their
 * texts differ, and a later call stands for an earlier one only when it is
 * plainly the same (see same). Where that cannot be told, both are named.
 */
type Deed struct {
	Kind Kind

	What  string // to whom, or what: as the person reads it
	About string // what tells it from another to the same: the subject, the hour
	Text  string // the words of it: a mail's text, what an edit changes

	To  string // What, written one way: the bare address, the clean path
	ID  string // the number of a kept thing it acts on: a draft's
	Key string // all of the call; empty when it did not say what it was for

	At time.Time

	Outcome Outcome
	Why     string // what it answered when it did not succeed

	// Quiet is a call whose failure is nothing by itself (a command that
	// only looks): said when it waits or was refused, not when it failed.
	Quiet bool

	// May is what else the call may have done, by what it was given: a
	// command that deletes, a page where "Send" was pressed.
	May []Kind

	// Changes is a command that was meant to change something, known by its
	// words. Only of such a one does a bad end say by itself that something
	// was not done; any other may be asking, and its code is its answer.
	Changes bool

	// Code is the code a command ended with, when that says neither that it
	// was done nor that it was not. The outcome is then Unknown.
	Code string

	// Opaque is a call that may have done more than can be seen from here:
	// a script, a click. A claim after one is told that, and no more.
	Opaque bool

	// Unseen is a call that may have done anything: no answer is
	// contradicted by words after one of them ran.
	Unseen bool

	times int // done that often, by the very same call
}

func (d Deed) may(k Kind) bool { return d.Kind == k || slices.Contains(d.May, k) }

// same is a call plainly made again: all of it, or the same words to the
// same with the subject given only once.
func (d Deed) same(e Deed) bool {
	if d.Kind != e.Kind || d.Key == "" || d.ID != "" && e.ID != "" && d.ID != e.ID {
		return false
	}

	return d.Key == e.Key || d.To != "" && d.To == e.To && d.Text != "" && alike(d.Text, e.Text) && (d.About == "" || e.About == "" || d.About == e.About)
}

// alike is the same words, however they are spaced and with or without the
// full stop at the end.
func alike(a, b string) bool {
	return slices.Equal(strings.Fields(strings.TrimRight(a, ". \n")), strings.Fields(strings.TrimRight(b, ". \n")))
}

// Same reports a call made again; see same.
func Same(a, b Deed) bool { return a.Kind != "" && a.same(b) }

// perhaps is a call that may be an earlier one put right, or another deed.
func (d Deed) perhaps(e Deed) bool {
	if d.Kind != e.Kind || d.To == "" || d.To != e.To {
		return false
	}

	mail := d.Kind == Sent || d.Kind == Drafted

	return !mail || d.About == e.About || d.About == "" || e.About == "" || alike(d.Text, e.Text)
}

/*
 * settled is each deed once, as it ended. A deed that was done stays done; a
 * call that named nothing is dropped when a later one of its kind went on.
 * earlier are the tries that something like them followed: corrected, or
 * another deed altogether, which only the person knows.
 */
func settled(deeds []Deed) (all, earlier []Deed) {
next:
	for i, d := range deeds {
		// What only looked did nothing to tell of.
		if d.Kind == "" || d.Code != "" || d.Quiet && (d.Outcome == Failed || d.Outcome == Done && !d.Opaque && len(d.May) == 0) {
			continue
		}

		if d.Key == "" && (d.Outcome == Failed || d.Outcome == Refused || d.Outcome == Waiting) {
			for _, later := range deeds[i+1:] {
				if later.Kind == d.Kind && (later.Outcome == Done || later.Outcome == Waiting || later.Key == "") {
					continue next
				}
			}
		}

		d.times = 1

		for j := range all {
			if !all[j].same(d) {
				continue
			}

			switch was := all[j]; {
			case was.Outcome == d.Outcome && (d.Outcome == Done || d.Outcome == Unknown):
				all[j].times++
			case was.Outcome == Unknown && d.Outcome == Done:
				earlier = append(earlier, was)
				all = append(slices.Delete(all, j, j+1), d)
			case was.Outcome != Done && was.Outcome != Unknown:
				// Put last: it is as late as its last try.
				all = append(slices.Delete(all, j, j+1), d)
			}

			continue next
		}

		all = append(all, d)
	}

	for i := 0; i < len(all); i++ {
		if all[i].Outcome != Failed && all[i].Outcome != Refused {
			continue
		}

		for _, later := range all[i+1:] {
			if later.Outcome != Failed && later.Outcome != Refused && all[i].perhaps(later) {
				earlier = append(earlier, all[i])
				all = slices.Delete(all, i, i+1)
				i--

				break
			}
		}
	}

	return all, earlier
}

/*
 * Account is what happened, from the records: nothing when every deed was
 * done. card is a turn that ends in a card with nothing of the model's above
 * it: the card says itself what waits, so only a failure is reason to tell.
 */
func Account(deeds []Deed, card, bg bool) string {
	all, earlier := settled(deeds)

	amiss := len(earlier) > 0

	for _, d := range all {
		switch d.Outcome {
		case Failed, Refused:
			amiss = true
		case Waiting:
			amiss = amiss || !card
		case Unknown:
			amiss = amiss || d.Kind != Ran
		case Done:
			// The same mail twice is not what anybody asked for.
			amiss = amiss || d.times > 1 && (d.Kind == Sent || d.Kind == Paid)
		}
	}

	if !amiss {
		return ""
	}

	return told(all, earlier, bg)
}

// Everything is the account whatever the outcomes: for a turn that ends with
// no answer of the model's to say it.
func Everything(deeds []Deed, bg bool) string {
	all, earlier := settled(deeds)

	return strings.TrimSpace(told(all, earlier, bg) + " " + ended(deeds, bg))
}

// ended names the commands that ended with a code, and says no more of it.
func ended(deeds []Deed, bg bool) string {
	var out []string

	for _, d := range deeds {
		if d.Code != "" {
			out = append(out, pick([2]string{"Ended with code ", "Приключи с код "}, bg)+d.Code+": "+short(d.What)+".")
		}
	}

	return strings.Join(out[:min(len(out), 3)], " ")
}

/*
 * Contradicted is a command that ended badly and was not known to change
 * anything, under an answer that says something was done: a code is then no
 * longer only an answer. Not when something else of the turn was done, which
 * the answer may speak of.
 */
func Contradicted(t Turn) string {
	var bad []Deed

	for _, d := range t.Deeds {
		switch {
		case d.Code != "" || d.Kind == Ran && d.Quiet && d.Outcome == Failed:
			bad = append(bad, d)
		case d.Outcome == Done && (d.Kind != Ran || d.Changes):
			return ""
		}
	}

	if len(bad) == 0 || wantsWords(t.Asked) || !didIt(ownVoice(t.Reply, writing(t.Asked), true), looksUp(t.Asked)) {
		return ""
	}

	bg := Bulgarian(t.Asked, t.Reply)

	var failed []string

	for _, d := range bad {
		if d.Code == "" {
			failed = append(failed, d.item(bad, bg))
		}
	}

	out := ended(bad, bg)
	if len(failed) > 0 {
		out += " " + pick(said[Ran][1], bg) + ": " + strings.Join(failed[:min(len(failed), 3)], "; ") + "."
	}

	return strings.TrimSpace(out)
}

func told(all, earlier []Deed, bg bool) string {
	// A draft is also a message that was not sent, unless something was.
	alone := true
	for _, d := range all {
		alone = alone && !d.Unseen && !d.Opaque && !d.may(Sent)
	}

	every := append(slices.Clone(all), earlier...)

	var out []string

	for _, k := range kinds {
		for _, o := range []Outcome{Done, Unknown, Failed, Waiting} {
			var items []string

			for _, d := range all {
				if d.Kind == k && (d.Outcome == o || o == Failed && d.Outcome == Refused) {
					items = append(items, d.item(every, bg))
				}
			}

			if len(items) == 0 {
				continue
			}

			words := heading(k, o)
			if k == Drafted && alone && (o == Done || o == Failed) {
				words = notSent[o]
			}

			out = append(out, pick(words, bg)+": "+strings.Join(items, "; ")+".")
		}
	}

	var failed, unsure []string

	for _, d := range earlier {
		if d.Outcome == Unknown {
			d.Why = ""
			unsure = append(unsure, d.named(every, bg))
		} else {
			failed = append(failed, d.item(every, bg))
		}
	}

	if len(failed) > 0 {
		out = append(out, pick([2]string{"An earlier try did not work", "По-ранен опит не успя"}, bg)+": "+strings.Join(failed, "; ")+". "+
			pick([2]string{"If that was meant as a separate one, it was not done.", "Ако е било отделно нещо, то не е направено."}, bg))
	}

	if len(unsure) > 0 {
		out = append(out, pick([2]string{"An earlier try was never confirmed and may have gone through as well", "По-ранен опит не беше потвърден и може също да е успял"}, bg)+
			": "+strings.Join(unsure, "; ")+".")
	}

	return strings.Join(out, " ")
}

// heading is the words above the deeds of a kind that ended one way.
func heading(k Kind, o Outcome) [2]string {
	switch o {
	case Done:
		return said[k][0]
	case Waiting:
		return said[k][2]
	case Unknown:
		if words, own := unsure[k]; own {
			return words
		}

		return [2]string{"Not known whether it was done", "Не се знае дали е направено"}
	}

	return said[k][1]
}

func (d Deed) item(all []Deed, bg bool) string {
	what := d.named(all, bg)

	switch d.Outcome {
	case Failed, Refused:
		return what + " (" + pick(because(d), bg) + ")"
	case Waiting:
		return what + " (" + pick([2]string{"waits for your yes", "чака вашето „да“"}, bg) + ")"
	case Unknown:
		if d.Kind != Ran {
			return what + " (" + pick([2]string{"there was no confirmation; check before you do it again", "нямаше потвърждение; проверете, преди да го направите отново"}, bg) + ")"
		}
	case Done:
		if d.times > 1 {
			return what + fmt.Sprintf(pick([2]string{" (%d times)", " (%d пъти)"}, bg), d.times)
		}
	}

	return what
}

// named is what a deed was for, with what tells it from the others to the
// same: what it was about, else its words, else when it was.
func (d Deed) named(all []Deed, bg bool) string {
	what := short(d.What)
	if what == "" {
		return pick(nameless[d.Kind], bg)
	}

	about, text, hour := false, false, false

	for _, x := range all {
		if x.Kind != d.Kind || x.What != d.What && (d.To == "" || x.To != d.To) || x.Key == d.Key && x.ID == d.ID && x.Outcome == d.Outcome {
			continue
		}

		switch {
		case x.About != d.About && d.About != "":
			about = true
		case x.Text != d.Text && d.Text != "":
			text = true
		case !d.At.IsZero():
			hour = true
		}
	}

	if about {
		what += ", " + short(d.About)
	}

	if text {
		quote := [2]string{"“" + shorter(d.Text, 40) + "”", "„" + shorter(d.Text, 40) + "“"}
		what += ", " + pick(quote, bg)
	}

	if hour {
		what += pick([2]string{", at ", ", в "}, bg) + d.At.Format("15:04:05")
	}

	return what
}

// short is one line of a name.
func short(s string) string { return shorter(s, 80) }

func shorter(s string, most int) string {
	s = strings.Join(strings.Fields(s), " ")

	if r := []rune(s); len(r) > most {
		return strings.TrimSpace(string(r[:most-3])) + "..."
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

// unsure is a deed that began and whose end nothing tells.
var unsure = map[Kind][2]string{
	Sent: {"Not known whether it was sent", "Не се знае дали е изпратено"},
	Paid: {"Not known whether it was paid", "Не се знае дали е платено"},
	Ran:  {"Done, and what came of it cannot be seen from here", "Направено, а какво е станало от него, не се вижда оттук"},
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

var exitCode = regexp.MustCompile(`^Exited with code (-?\d+)|(?:^|: )exit status (\d+)`)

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

	if code := exitCode.FindStringSubmatch(d.Why); d.Kind == Ran && code != nil {
		n := code[1] + code[2]

		return [2]string{"it ended with error code " + n, "завърши с код за грешка " + n}
	}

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
	case d.Kind == Ran && any("still running after", "deadline exceeded", "timed out"):
		return [2]string{"it took too long and was stopped", "отне твърде дълго и беше спряно"}
	case d.Kind == Ran && any("reported an error"):
		return [2]string{"it answered with an error", "отговори с грешка"}
	case d.Outcome == Refused:
		return [2]string{"it could not be done as asked", "не можеше да стане така, както беше поискано"}
	}

	return [2]string{"the step for it did not work", "стъпката за това не успя"}
}
