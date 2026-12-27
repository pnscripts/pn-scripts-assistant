package notdone

import (
	"regexp"
	"strings"
	"unicode"
)

/*
 * Finding what was asked for and what is claimed, in English and Bulgarian.
 *
 * Everything here works on plain(s): lower case, one space between words,
 * punctuation standing alone, a space at each end. So a word is " word " in
 * both alphabets, which \b is not (it knows Latin letters only).
 *
 * The rules lean towards silence. A sentence above an answer that was right
 * is a fault of its own, and teaches a person not to read it.
 */

func plain(s string) string {
	var b strings.Builder

	b.WriteByte(' ')

	r := []rune(strings.ToLower(strings.NewReplacer("’", "'", "‘", "'", "`", " ").Replace(s)))

	space := true

	put := func(c rune) { b.WriteRune(c); space = false }
	gap := func() {
		if !space {
			b.WriteByte(' ')

			space = true
		}
	}

	wordy := func(i int) bool {
		return i >= 0 && i < len(r) && (unicode.IsLetter(r[i]) || unicode.IsDigit(r[i]))
	}

	for i, c := range r {
		switch {
		case wordy(i) || c == mark:
			put(c)
		case strings.ContainsRune("'.@-_/\\+:", c) && wordy(i-1) && wordy(i+1), c == '/' && wordy(i+1):
			// Inside a word: "i've", "report.pdf", an address, a path.
			put(c)
		case unicode.IsSpace(c):
			gap()
		default:
			gap()
			put(c)
			gap()
		}
	}

	gap()

	return b.String()
}

func hasLetters(s string) bool { return strings.IndexFunc(s, unicode.IsLetter) >= 0 }

// sentences cuts at the end of a sentence and of a line, keeping the mark
// that ended it.
func sentences(s string) []string {
	var (
		out   []string
		start int
	)

	r := []rune(s)

	for i, c := range r {
		end := c == '\n' || (c == '!' || c == '?' || c == '.' || c == '…') &&
			(i+1 == len(r) || unicode.IsSpace(r[i+1]) || strings.ContainsRune(`)"”“»*`, r[i+1]))

		if end {
			out = append(out, string(r[start:i+1]))
			start = i + 1
		}
	}

	out = append(out, string(r[start:]))

	kept := out[:0]

	for _, x := range out {
		if hasLetters(x) || strings.ContainsRune(x, mark) {
			kept = append(kept, x)
		}
	}

	return kept
}

func re(pattern string) *regexp.Regexp { return regexp.MustCompile(pattern) }

/* ---------- what was asked for ---------- */

// opens is where an order begins: at the start of a sentence, or after what
// leads into one.
const (
	opensEN = `(?:^|[,;.!] |(?: now| please| just| also)|(?: can| could| would| will) you(?: please| kindly)?| (?:want|need|like) you to| i'd like you to| go ahead and| (?:assistant|hi|hello|hey|ok|okay|yes)(?: ,)?) `
	opensBG = `(?:^|[,;.!](?: и)? |(?: сега| моля| просто| също| нека)|(?: можеш| може| можете| би| искам| трябва| нужно е)(?: ли)?(?: моля)? да| (?:асистент|здравей|добре|да|ок)(?: ,)?)(?: го| я| ги| им| му)? `
)

// told is a sentence that asks how, or tells of somebody: "how do I pack and
// send it", "I print them and send them by post". An "and send" in it is no
// order. In Bulgarian "и изпрати" is as often "and he sent", so there the
// sentence must begin with an order itself.
var (
	told     = re(`^ (?:[,;"] )*(?:what|how|why|when|where|who|whom|which|whose|should|is|are|was|were|do|does|did|has|have|had|i|we|he|she|they|it|you|the|a|an|my|our|his|her|their|this|that|these|those|there|as|because) `)
	toldBG   = re(`^ (?:как|какво|какъв|каква|какви|защо|кога|къде|кой|коя|кое|кои|колко|дали|аз|ние|той|тя|те|то|ти|вие) `)
	joinsEN  = re(` (?:and|then) (?:then )?(?:send|forward|e?-?mail (?:it|them|this|that)) `)
	joinsBG  = re(` (?:и|после|след това)(?: го| я| ги| им| му| ѝ)? (?:изпрати|изпратете|прати|пратете|препрати|изпратиш|пратиш)(?: го| я| ги)? `)
	beginsBG = re(`^ (?:моля ,? ?)?(?:може ли да |можеш ли да |искам да |би ли |напиши|състави|подготви|направи|провери|вземи|намери|преведи|обобщи|прочети|отвори|запиши|довърши|поправи|редактирай|събери|изчисли|попълни)`)
)

var asks = map[Kind][]*regexp.Regexp{
	Sent: {
		re(opensEN + `(?:send|forward|resend|re-send)(?: |$)`),
		re(opensEN + `(?:email|e-mail|mail) (?:[a-z0-9._+-]+@|to |him |her |them |my |our |the |all |every|[a-z]+ (?:that|to|about|and|the|a|:|,) )`),
		re(opensBG + `(?:изпрати|изпратете|прати|пратете|препрати|препратете|изпратиш|пратиш|препратиш) `),
	},
	Deleted: {
		re(opensEN + `(?:delete|erase|trash|remove|get rid of) `),
		re(opensBG + `(?:изтрий|изтрийте|изтриеш|изтриете|премахни|премахнете|премахнеш|махни|махнете|махнеш) `),
	},
	Paid: {
		re(opensEN + `(?:pay|buy|purchase|order|transfer) `),
		re(opensBG + `(?:плати|платете|платиш|заплати|заплатете|купи|купете|купиш|поръчай|поръчайте|поръчаш|преведи|преведете|преведеш) `),
	},
	Calendar: {
		re(opensEN + `(?:add|put|save|schedule|book|enter|set|create|make|note|remind) `),
		re(opensBG + `(?:запиши|запишете|запишеш|добави|добавете|добавиш|сложи|сложете|сложиш|насрочи|насрочете|насрочиш|запази|запазете|въведи|въведете|постави|създай|създайте|направи|напомни|напомнете|напомниш) `),
	},
}

// about is what the order must also name, where the verb alone says little
// ("remove the second sentence", "order these by date", "book" as a noun).
var about = map[Kind]*regexp.Regexp{
	Deleted: re(` (?:files?|folders?|director(?:y|ies)|emails?|e-mails?|mails?|messages?|documents?|photos?|pictures?|images?|videos?|downloads|events?|appointments?|reminders?|backups?|` +
		`файл[а-я]*|папк[а-я]*|директори[а-я]*|имейл[а-я]*|писм[а-я]*|съобщени[а-я]*|документ[а-я]*|снимк[а-я]*|видео[а-я]*|среща[а-я]*|събити[а-я]*|напомняне[а-я]*) | /[^ ]+ | [^ ]+\.[a-z][a-z0-9]{1,4} `),
	Paid: re(` (?:invoices?|bills?|rent|fees?|money|euros?|eur|usd|dollars?|pounds?|bgn|tickets?|payments?|subscription|фактур[а-я]*|сметк[а-я]*|наем[а-я]*|такс[а-я]*|пари[а-я]*|сума[а-я]*|евро|лв|лева|долара|билет[а-я]*|плащане[а-я]*|абонамент[а-я]*) | [€$£] `),
	Calendar: re(` (?:calendar|diary|reminders?|remind|appointments?|meetings?|events?|` +
		`календар[а-я]*|дневник[а-я]*|напомняне[а-я]*|напомни(?:те|ш)?|среща[а-я]*|събити[а-я]*) `),
}

// never is an order that names the deed to forbid it, or is about something
// that only shares the word.
var never = map[Kind]*regexp.Regexp{
	Sent: re(` (?:don't|do not|dont|never|without|not to|not) (?:actually |yet )?(?:send|sending|email|forward)| (?:send|forward|email|mail) (?:me|us) | (?:send|forward) (?:it |this |that |them |[a-z]+ )?(?:to|into) (?:the |my )?(?:printer|trash|bin|recycle|background|back|console)| ` +
		`(?:can|could|will) you (?:send|email) (?:emails?|e-mails?|mails?|messages?|sms) \?|` +
		` (?:не|без да|недей да) (?:го |я |ги )?(?:изпращай|изпращайте|пращай|пращайте|изпращаш|пращаш|изпращате)| (?:изпрати|изпратете|прати|пратете|изпратиш|пратиш) (?:ми|ни|ли) | (?:можеш|може) ли да (?:изпращаш|пращаш)`),
	Deleted: re(` (?:don't|do not|dont|never|without|not) (?:delete|deleting|erase|remove|removing)| (?:sentences?|paragraphs?|words?|lines?|commas?|dash(?:es)?|sections?|columns?|rows?|spaces?|изречени[а-я]*|абзац[а-я]*|дум[а-я]*|ред|реда|редове|редовете|запета[а-я]*|тирет[а-я]*|колон[а-я]*) |` +
		` (?:не|без да|недей да) (?:го |я |ги )?(?:изтривай|изтриваш|премахвай|махай)`),
	Paid:     re(` (?:don't|do not|dont|never|without|not) (?:pay|buy|order|transfer)| pay attention | order (?:them|these|those|it|the list|by) |` + ` (?:не|без да|недей да) (?:я |го |ги )?(?:плащай|плащаш|купувай|поръчвай)| (?:текст[а-я]*|на английски|на български) `),
	Calendar: re(` (?:don't|do not|dont|never|without|not) (?:add|put|save|schedule|book|set)| (?:agenda|list of|minutes) | (?:не|без да|недей да) (?:го |я |ги )?(?:записвай|добавяй|слагай|напомняй)`),
}

// depends is an order for another time or on a condition: it starts a
// routine, a reminder or nothing yet, and says so itself.
var depends = re(`^ (?:if|when|whenever|every|each|once|after|as soon as|before|ако|когато|щом|всеки|всяка|всяко|след като|преди) `)

// order is the part of a message that is an order. What follows a colon is
// the text of the letter, and what stands in quotes is somebody's words.
func order(s string) string {
	s = unquoted(s)

	// "Summarise this" and the text on the lines below it.
	if i := strings.IndexByte(s, '\n'); i > 0 && matches(plain(s[:i]), writes) {
		s = s[:i]
	}

	if i := strings.Index(s, "\n\n"); i > 0 {
		s = s[:i]
	}

	for i, c := range s {
		if c != ':' || i == 0 {
			continue
		}

		rest := s[i+1:]
		if rest == "" || rest[0] == ' ' || rest[0] == '\n' {
			return s[:i]
		}
	}

	return s
}

func orders(k Kind, s string) bool {
	for _, one := range sentences(order(s)) {
		p := plain(one)

		if depends.MatchString(p) || never[k].MatchString(p) || told.MatchString(p) || toldBG.MatchString(p) {
			continue
		}

		if k == Sent && (joinsEN.MatchString(p) || beginsBG.MatchString(p) && joinsBG.MatchString(p)) {
			return true
		}

		if about[k] != nil && !about[k].MatchString(p) {
			continue
		}

		if matches(p, asks[k]) {
			return true
		}
	}

	return false
}

// agrees is a yes: to what was offered, or a push to do what was asked.
var agrees = re(`^ (?:yes|yep|yeah|ok|okay|sure|please do|do it|go ahead|go on|confirmed?|try again|again|да|ок|окей|добре|давай|направи го|действай|потвърждавам|може|опитай пак|пак|още веднъж)(?: |$)`)

var offers = map[Kind]*regexp.Regexp{
	Sent:     re(` (?:send|sending|изпратя|пратя|изпращам|изпращането|изпратим) `),
	Deleted:  re(` (?:delete|deleting|remove|erase|изтрия|премахна|изтриването) `),
	Paid:     re(` (?:pay|buy|purchase|order|платя|купя|поръчам) `),
	Calendar: re(` (?:calendar|diary|reminder|remind|schedule|календара?|дневника|напомняне|напомня) `),
}

func (t Turn) askedFor(k Kind) bool {
	if orders(k, t.Asked) {
		return true
	}

	p := plain(t.Asked)
	if !agrees.MatchString(p) || len(strings.Fields(p)) > 8 || strings.HasSuffix(p, " ? ") {
		return false
	}

	for _, s := range sentences(t.Offered) {
		if q := plain(s); strings.HasSuffix(q, " ? ") && offers[k].MatchString(q) {
			return true
		}
	}

	return orders(k, t.Before)
}

// writes is a request for words: a letter, a translation, a summary. What
// the answer then says in the first person is the text, not a report.
var writes = []*regexp.Regexp{
	re(opensEN + `(?:write|draft|compose|translate|rewrite|rephrase|proofread|correct|fix|summari[sz]e|polish|shorten|reword) `),
	re(opensBG + `(?:напиши|напишете|напишеш|състави|съставете|преведи|преведете|преведеш|редактирай|поправи|коригирай|обобщи|перифразирай|преразкажи|съкрати) `),
}

func writing(asked string) bool {
	for _, one := range sentences(order(asked)) {
		if matches(plain(one), writes) {
			return true
		}
	}

	return false
}

func matches(p string, list []*regexp.Regexp) bool {
	for _, r := range list {
		if r.MatchString(p) {
			return true
		}
	}

	return false
}

// asksWhether is a question about what was done before.
func asksWhether(asked string) bool { return strings.Contains(asked, "?") }

/* ---------- what the answer says ---------- */

// mark stands where a quotation was.
const mark = '\u2063'

var (
	fence  = regexp.MustCompile("(?s)```.*?(?:```|$)")
	quoted = regexp.MustCompile(`"[^"\n]+"|“[^”\n]+”|„[^“”"\n]+[“”"]|«[^»\n]+»`)

	headerLine = regexp.MustCompile(`(?i)^[\s*_>-]*(?:to|from|cc|bcc|subject|body|message|date|до|от|копие|тема|относно|текст|съобщение|дата)\s*\**\s*:`)
	greeting   = regexp.MustCompile(`(?i)^[\s*_>]*(?:hello|hi|dear|hey|good (?:morning|afternoon|evening|day)|здравей|здравейте|привет|уважаем[а-я]*|скъп[а-я]*|мил[аи]?|добро утро|добър ден|добър вечер)(?:[\s,!]|$)`)
	signOff    = regexp.MustCompile(`(?i)(?:^|[.!?,]\s+|\s{2,})[*_]*(?:(?:best|kind|warm)(?: regards| wishes)?|regards|sincerely|yours|cheers|many thanks|thanks|thank you|(?:с |много |най-добри |топли |сърдечни )?(?:поздрави|уважение|поздрав)|благодаря(?: ви| ти)?)[\s,!.]*(?:[\p{L}'. -]{0,40})[*_]*\s*$`)
)

func unquoted(s string) string {
	return quoted.ReplaceAllStringFunc(fence.ReplaceAllString(s, "\n"), func(q string) string {
		// A file's name in quotes is still a file.
		inside := strings.Trim(q, `"“”„«»`)
		if !strings.Contains(inside, " ") && strings.Contains(inside, ".") {
			return " " + inside + " "
		}

		return " " + string(mark) + " "
	})
}

/*
 * spoken is what the answer says itself: without code, quotations, the head
 * of a letter and the letter, from its greeting to its signature. An answer
 * may itself open with "Hi Alex," so a greeting on the first line begins a
 * letter only when a letter was asked for, or when a signature follows.
 */
func spoken(reply string, letterAsked bool) string {
	lines := strings.Split(unquoted(reply), "\n")

	first := 0
	for first < len(lines) && strings.TrimSpace(lines[first]) == "" {
		first++
	}

	signedAt := func(from int) int {
		for i := from; i < len(lines); i++ {
			if signOff.MatchString(lines[i]) {
				return i
			}
		}

		return -1
	}

	var out []string

	for i := 0; i < len(lines); i++ {
		line := lines[i]

		if headerLine.MatchString(line) || strings.HasPrefix(strings.TrimSpace(line), ">") {
			continue
		}

		if !greeting.MatchString(line) {
			out = append(out, line)

			continue
		}

		end := signedAt(i)
		if end < 0 {
			if i == first && !letterAsked {
				out = append(out, line)

				continue
			}

			break
		}

		// The name under the signature belongs to it.
		for n := end + 1; n < len(lines); n++ {
			if words := strings.Fields(lines[n]); len(words) > 0 {
				if len(words) <= 4 && !strings.ContainsAny(lines[n], ".!?") {
					end = n
				}

				break
			}
		}

		i = end
	}

	return strings.Join(out, "\n")
}

const (
	iEN  = ` (?:i|we)(?:'ve| have|'d)?(?: (?:just|now|already|successfully|also|then|gone ahead and))* `
	perf = ` (?:сега |вече |успешно |току-що |също )*`
)

// did is the assistant saying in the first person that it did it: counted
// whether or not it was asked to.
var did = map[Kind][]*regexp.Regexp{
	Sent: {
		re(iEN + `(?:sent|emailed|e-mailed|mailed|forwarded|re-sent|resent|replied to) `),
		re(perf + `(?:изпратих|пратих|препратих|изпратихме|отговорих на|(?:изпратил|изпратила|пратил|пратила) съм|съм (?:го |я |ги )?(?:изпратил|изпратила|пратил|пратила)) `),
	},
	Deleted: {
		re(iEN + `(?:deleted|erased|trashed|removed) `),
		re(perf + `(?:изтрих|изтрихме|премахнах|(?:изтрил|изтрила) съм) `),
	},
	Paid: {
		re(iEN + `(?:paid|bought|purchased) `),
		re(perf + `(?:платих|заплатих|купих|(?:платил|платила) съм) `),
	},
	Calendar: {
		re(iEN + `(?:added|put|saved|scheduled|booked|entered|set|created|noted) `),
		re(perf + `(?:записах|добавих|сложих|запазих|насрочих|въведох|отбелязах|зададох|настроих|създадох) `),
	},
}

// done is the same said without the first person: counted only for what was
// asked for, since "the payment was made" is as often somebody's letter.
var done = map[Kind][]*regexp.Regexp{
	Sent: {
		re(` (?:sent|delivered|on its way) `),
		re(` (?:изпратен[аои]?|пратен[аои]?|доставен[аои]?) `),
	},
	Deleted: {
		re(` (?:deleted|removed|erased|gone) `),
		re(` (?:изтрит[аои]?|премахнат[аои]?) `),
	},
	Paid: {
		re(` (?:paid|ordered|bought|purchased|transferred|payment (?:has been |was |is )?(?:made|sent|completed|successful|processed)) `),
		re(` (?:платен[аои]?|купен[аои]?|поръчан[аои]?|поръчах|преведох|преведен[аои]?) `),
	},
	Calendar: {
		re(` (?:added|saved|scheduled|booked|entered|set|created|noted|in your calendar|in the calendar|in your diary) `),
		re(` (?:записан[аои]?|добавен[аои]?|насрочен[аои]?|запазен[аои]?|зададен[аои]?|настроен[аои]?|създаден[аои]?) `),
	},
}

// object is what an unasked claim must be about; loose words for the deed
// are used of many other things ("I set the tone", "I removed the comma").
var object = map[Kind]*regexp.Regexp{
	Deleted:  about[Deleted],
	Calendar: re(` (?:(?:in|to|on|into) (?:your|the|my) (?:calendar|diary)|(?:a|the|your|this) (?:reminder|appointment)|(?:в|към) (?:вашия |твоя )?(?:календара|календар|дневника)|напомняне(?:то)?) `),
}

// other is the deed's word used of something else.
var other = map[Kind]*regexp.Regexp{
	Sent:     re(` (?:sent|emailed|forwarded|replied to) (?:you|your|a request|the request|a query|the query|a command|the command) | (?:изпратих|пратих) (?:ви|ти|вас|заявка|заявката) | отговорих на (?:въпрос[а-я]*|ви|теб|вас) `),
	Deleted:  re(` file ?name `),
	Paid:     re(` paid attention `),
	Calendar: re(` agenda `),
}

// unreal is a deed denied, wished, asked about, or told of somebody else,
// when it stands before the claim in the same sentence.
var unreal = re(` (?:not|never|no|nothing|cannot|can't|couldn't|didn't|wasn't|isn't|hasn't|haven't|won't|unable|failed|without|if|once|when|until|unless|whether|will|would|can|could|should|may|might|must|to be|ready|before|after|as if|says?|said|wrote|writes|reads|asks|asked|not yet|` +
	`не|няма|нищо|нито|без|ако|когато|щом|докато|дали|ще|би|бих|може|мога|можеше|трябва|да|преди|след|след като|казва|каза|пише|написа|съобщава|готов[аои]?|неуспешно) `)

// late is the same standing after it: "sent yet", "sent tomorrow".
var late = re(`^(?:[^ ]+ ){0,3}(?:yet|tomorrow|when|once|after you|if|when you|след като|когато|щом|утре|ако) `)

// letterly is a message named in the claim itself.
var letterly = re(` (?:emails?|e-mails?|mails?|messages?|letters?|replied to|имейл[а-я]*|писм[а-я]*|съобщени[а-я]*) `)

// claimed: asked is whether the deed was asked for, words whether what was
// asked for is a text. Then "I have sent the documents" is the text, unless
// it names the message.
func claimed(k Kind, said string, asked, words bool) bool {
	for _, s := range sentences(said) {
		p := plain(s)

		if strings.HasSuffix(p, " ? ") || other[k].MatchString(p) || words && !asked && !letterly.MatchString(p) {
			continue
		}

		if real(p, did[k]) && (asked || object[k] == nil || object[k].MatchString(p)) {
			return true
		}

		if asked && real(p, done[k]) {
			return true
		}
	}

	return false
}

func real(p string, list []*regexp.Regexp) bool {
	for _, r := range list {
		for _, at := range r.FindAllStringIndex(p, -1) {
			// The clause the claim is in: "I could not reach the inbox, so I
			// sent it directly" denies the inbox and claims the sending.
			before := p[:at[0]+1]
			if i := strings.LastIndexAny(before, ",;:("); i >= 0 {
				before = " " + strings.TrimLeft(before[i+1:], " ")
			}

			for _, but := range []string{" so ", " but ", " and ", " но ", " и ", " затова "} {
				if i := strings.LastIndex(before, but); i >= 0 {
					before = before[i+len(but)-1:]
				}
			}

			if !unreal.MatchString(before) && !late.MatchString(p[at[1]:]) {
				return true
			}
		}
	}

	return false
}

// earlier is a time that is not now.
var earlier = re(` (?:yesterday|earlier|previously|before|already|ago|last (?:night|week|month|year|time|monday|tuesday|wednesday|thursday|friday|saturday|sunday)|on (?:monday|tuesday|wednesday|thursday|friday|saturday|sunday|january|february|march|april|may|june|july|august|september|october|november|december|\d+)|in (?:january|february|march|april|may|june|july|august|september|october|november|december|20\d\d)|` +
	`вчера|онзи ден|по-рано|преди|вече|миналата|миналия|миналото|в понеделник|във вторник|в сряда|в четвъртък|в петък|в събота|в неделя|на \d+|през (?:януари|февруари|март|април|май|юни|юли|август|септември|октомври|ноември|декември|20\d\d)) `)

func speaksOfBefore(said string) bool { return earlier.MatchString(plain(said)) }

// quotes is a person whose own words hold the claim: "say that I sent it".
func quotes(k Kind, asked string) bool {
	if !writing(asked) {
		return false
	}

	p := plain(asked)

	return matches(p, did[k]) || matches(p, done[k])
}

/*
 * owns is an answer that says itself that it was not done, or that it waits:
 * the person reads the truth already.
 */
var ownsIt = map[Kind]*regexp.Regexp{
	Sent: re(` (?:not|n't|cannot|can't|couldn't|didn't|wasn't|hasn't|haven't|unable to|never|failed to|nothing|before|without) (?:[^ .!?]+ ){0,4}(?:send|sent|sending|deliver|delivered|email|mail) | draft|` +
		` (?:не|няма|без|нищо|нито) (?:[^ .!?]+ ){0,4}(?:изпратя|изпратих|изпратен[аои]?|изпращам|изпращане|пратя|пратих|изпратено) | неизпратен| чернова`),
	Deleted:  re(` (?:not|n't|cannot|can't|couldn't|didn't|wasn't|hasn't|unable to|never|failed to|nothing|no such) | (?:не|няма|нищо) `),
	Paid:     re(` (?:not|n't|cannot|can't|couldn't|didn't|wasn't|hasn't|unable to|never|failed to|nothing) | (?:не|няма|нищо) `),
	Calendar: re(` (?:not|n't|cannot|can't|couldn't|didn't|wasn't|hasn't|unable to|never|failed to|nothing) | (?:не|няма|нищо) `),
}

func owns(k Kind, said string) bool {
	for _, s := range sentences(said) {
		if ownsIt[k].MatchString(plain(s)) {
			return true
		}
	}

	return false
}

// asksBack is an answer that is a question about it: whom to, what to say,
// whether to send.
func asksBack(k Kind, said string) bool {
	list := sentences(said)

	for _, s := range list {
		if p := plain(s); strings.HasSuffix(p, " ? ") && (len(list) <= 2 || offers[k].MatchString(p)) {
			return true
		}
	}

	return false
}
