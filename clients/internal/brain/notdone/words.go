package notdone

import (
	"regexp"
	"strings"
	"unicode"
)

/*
 * An answer that says a thing was done, in a turn that tried nothing.
 *
 * There is no record to tell from, so here, and only here, words are read.
 * They lean towards silence: a rare wording is missed (known-limits says so),
 * and what is added is a fact about this turn that stays true when the
 * words meant something else: "Nothing was sent in this answer."
 */

// Turn is what the words are read from.
type Turn struct {
	Asked string // what the person wrote
	Reply string // the answer
	Deeds []Deed

	// Before reports a deed of a kind done earlier in this conversation:
	// asked nothing new, an answer that says it is speaks of that one.
	Before func(Kind) bool
}

// fact is what is added, for each kind an answer can claim.
var fact = map[Kind][2]string{
	Sent:     {"Nothing was sent in this answer.", "С този отговор не е изпратено нищо."},
	Deleted:  {"Nothing was deleted in this answer.", "С този отговор не е изтрито нищо."},
	Paid:     {"Nothing was paid in this answer.", "С този отговор не е платено нищо."},
	Calendar: {"Nothing was changed in the calendar or the reminders in this answer.", "С този отговор нищо не е променено в календара и напомнянията."},
	Saved:    {"No file was saved in this answer.", "С този отговор не е записан файл."},
}

var claimable = []Kind{Sent, Deleted, Paid, Calendar, Saved}

// settles is which records leave a claim of a kind alone: something of that
// sort was tried, and Account tells how it ended.
var settles = map[Kind][]Kind{
	Sent:     {Sent, Ran},
	Deleted:  {Deleted, Moved, Other, Ran},
	Paid:     {Paid, Ran},
	Calendar: {Calendar, Moved, Reminder, Other, Ran},
	Saved:    {Saved, Changed, Drafted, Other, Ran},
}

// Claimed is the fact to add when the answer claims a finished deed of the
// assistant's and there is no record of one, or nothing.
func Claimed(t Turn) string {
	for _, d := range t.Deeds {
		if d.Unseen && (d.Outcome == Done || d.Outcome == Failed) {
			return ""
		}
	}

	bg := Bulgarian(t.Asked, t.Reply)

	// What was asked for is words (a story, a translation, what a note
	// says): the "I" in them is somebody else's.
	content := wantsWords(t.Asked)
	voice := ownVoice(t.Reply, writing(t.Asked))

	var out []string

	for _, k := range claimable {
		if t.tried(k) || content && !orders(k, t.Asked) || !claims(k, voice) {
			continue
		}

		// The person's own words, given back to them.
		if matches(plain(t.Asked), mine[k]) && !orders(k, t.Asked) {
			continue
		}

		if t.Before != nil && t.Before(k) && !orders(k, t.Asked) {
			continue
		}

		out = append(out, pick(fact[k], bg))

		if k == Sent {
			out = append(out, keptInstead(t.Deeds, bg)...)
		}
	}

	return strings.Join(out, " ")
}

func (t Turn) tried(k Kind) bool {
	for _, d := range t.Deeds {
		for _, s := range settles[k] {
			// A call that named nothing and did nothing is still a try.
			if d.Kind == s {
				return true
			}
		}
	}

	return false
}

// keptInstead names the drafts, so the person knows where the message is.
func keptInstead(deeds []Deed, bg bool) []string {
	var items []string

	for _, d := range Settled(deeds) {
		if d.Kind == Drafted && d.Outcome == Done {
			items = append(items, d.item(deeds, bg))
		}
	}

	if len(items) == 0 {
		return nil
	}

	return []string{pick([2]string{"Kept as a draft on the Mail page", "Запазено като чернова в „Поща“"}, bg) + ": " + strings.Join(items, "; ") + "."}
}

/*
 * Own takes the program's own sentences off the start of an answer: a small
 * model repeats what stood above its answer before, and a copied "Nothing was
 * sent in this answer." would then stand above a mail that went.
 */
func Own(reply string) string {
	for again := true; again; {
		again = false
		reply = strings.TrimLeft(reply, " \t\r\n")

		for _, f := range fact {
			for _, s := range f {
				if strings.HasPrefix(reply, s) {
					reply, again = reply[len(s):], true
				}
			}
		}
	}

	return reply
}

/* ---------- reading words ---------- */

/*
 * plain is lower case, one space between words, punctuation standing alone,
 * a space at each end. So a word is " word " in both alphabets, which \b is
 * not (it knows Latin letters only).
 */
func plain(s string) string {
	var b strings.Builder

	b.WriteByte(' ')

	r := []rune(strings.ToLower(strings.NewReplacer("’", "'", "‘", "'", "`", " ", "*", " ").Replace(s)))

	space := true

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
		case wordy(i),
			// Inside a word: "i've", "report.pdf", an address, a path.
			strings.ContainsRune("'.@-_/\\+:", c) && wordy(i-1) && wordy(i+1), c == '/' && wordy(i+1):
			b.WriteRune(c)

			space = false
		case unicode.IsSpace(c):
			gap()
		default:
			gap()
			b.WriteRune(c)

			space = false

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
		if c == '\n' || strings.ContainsRune("!?.…", c) && (i+1 == len(r) || unicode.IsSpace(r[i+1])) {
			out = append(out, string(r[start:i+1]))
			start = i + 1
		}
	}

	return append(out, string(r[start:]))
}

func re(pattern string) *regexp.Regexp { return regexp.MustCompile(pattern) }

func matches(p string, list []*regexp.Regexp) bool {
	for _, r := range list {
		if r.MatchString(p) {
			return true
		}
	}

	return false
}

/* ---------- what was asked for ---------- */

const (
	kindlyEN = `^ (?:[,;] )*(?:(?:hi|hello|hey|ok|okay|yes|assistant|please|now|then|and|also|just|kindly|can you|could you|will you|would you|i want you to|i need you to|i'd like you to) (?:, )?)*`
	kindlyBG = `^ (?:[,;] )*(?:(?:здравей|добре|да|ок|моля|моля те|сега|после|и|също|само|можеш ли да|може ли да|би ли|искам да) (?:, )?)*`
)

var (
	// A question about what is or was, a story, a text to work on.
	wordsEN = re(kindlyEN + `(?:what|what's|who|who's|whom|whose|when|where|which|why|how|tell me|read|show|list|summari[sz]e|sum up|explain|describe|quote|translate|rewrite|rephrase|proofread|correct|fix|polish|shorten|reword|tidy|continue|imagine|pretend|write|draft|compose|make up|sing) `)
	wordsBG = re(kindlyBG + `(?:какво|какъв|каква|какви|кой|коя|кое|кои|кога|къде|защо|как|колко|чий|чия|разкажи|разкажете|прочети|прочетете|покажи|покажете|обобщи|обобщете|обясни|опиши|преведи|преведете|поправи|редактирай|перифразирай|преразкажи|съкрати|продължи|представи си|напиши|напишете|състави|измисли|какво пише) `)

	// Words given to be worked on: the first person in them is theirs.
	asksText = re(` (?:story|poem|tale|song|joke|translation|приказка|история|стихотворение|песен|превод|разказ) `)

	writesEN = re(kindlyEN + `(?:write|draft|compose|translate|rewrite|rephrase|proofread|correct|fix|summari[sz]e|polish|shorten|reword) `)
	writesBG = re(kindlyBG + `(?:напиши|напишете|състави|съставете|преведи|преведете|редактирай|поправи|коригирай|обобщи|перифразирай|преразкажи|съкрати) `)
)

func wantsWords(asked string) bool {
	for _, s := range sentences(head(asked)) {
		if p := plain(s); wordsEN.MatchString(p) || wordsBG.MatchString(p) || asksText.MatchString(p) {
			return true
		}
	}

	return false
}

func writing(asked string) bool {
	for _, s := range sentences(head(asked)) {
		if p := plain(s); writesEN.MatchString(p) || writesBG.MatchString(p) {
			return true
		}
	}

	return false
}

// head is a message without what is quoted in it and without the text that
// follows a colon or an empty line.
func head(s string) string {
	s = unquoted(s)

	if i := strings.Index(strings.TrimSpace(s), "\n\n"); i > 0 {
		s = strings.TrimSpace(s)[:i]
	}

	if i := strings.Index(s, ": "); i > 0 {
		s = s[:i]
	}

	return s
}

// orders is a message that asks for the deed as well as for words: "write to
// Mira that they are ready and send it".
var orderly = map[Kind][]*regexp.Regexp{
	Sent: {re(` (?:and|then) (?:then )?(?:send|forward|e-?mail) `), re(kindlyEN + `(?:send|forward) `), re(kindlyEN + `write (?:to|an? (?:e-?mail|message|letter) to) .* (?:and|then) `),
		re(` (?:и|после) (?:го |я |ги |им |му |ѝ )?(?:изпрати|изпратете|прати|пратете|препрати) `), re(kindlyBG + `(?:изпрати|изпратете|прати|пратете|препрати|пиши на) `)},
	Deleted:  {re(` (?:and|then) (?:then )?(?:delete|remove|erase) `), re(` (?:и|после) (?:го |я |ги )?(?:изтрий|изтрийте|премахни) `)},
	Paid:     {re(` (?:and|then) (?:then )?(?:pay|buy) `), re(` (?:и|после) (?:го |я |ги )?(?:плати|платете|купи) `)},
	Calendar: {re(` (?:and|then) (?:then )?(?:add|put|schedule|remind) `), re(` (?:и|после) (?:го |я |ги |ми )?(?:запиши|добави|напомни) `)},
	Saved:    {re(` (?:and|then) (?:then )?save `), re(` (?:и|после) (?:го |я |ги )?(?:запази|запиши) `)},
}

func orders(k Kind, asked string) bool {
	for _, s := range sentences(head(asked)) {
		// "Изпрати ли го" asks whether it was done.
		if p := plain(s); !strings.HasSuffix(p, " ? ") && matches(p, orderly[k]) {
			return true
		}
	}

	return false
}

/* ---------- what the answer says itself ---------- */

var (
	fence  = regexp.MustCompile("(?s)```.*?(?:```|$)")
	quoted = regexp.MustCompile(`"[^"\n]+"|“[^”\n]+”|„[^“”"\n]+[“”"]|«[^»\n]+»`)

	headerLine = regexp.MustCompile(`(?i)^[\s*_>-]*(?:to|from|cc|bcc|subject|body|message|date|до|от|копие|тема|относно|текст|съобщение|дата)\s*\**\s*:`)
	listLine   = regexp.MustCompile(`^\s*(?:[-*•>]|\d+[.)])\s`)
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

		return " … "
	})
}

/*
 * ownVoice is what the answer says itself: without code, quotations, lists,
 * the head of a letter and the letter, from its greeting to its signature.
 * An answer may itself open with "Hi Alex," so a greeting on the first line
 * begins a letter only when a letter was asked for, or a signature follows.
 */
func ownVoice(reply string, letterAsked bool) string {
	lines := strings.Split(strings.TrimSpace(unquoted(reply)), "\n")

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

		if headerLine.MatchString(line) || listLine.MatchString(line) {
			continue
		}

		if !greeting.MatchString(line) {
			out = append(out, line)

			continue
		}

		end := signedAt(i)
		if end < 0 {
			if i == 0 && !letterAsked {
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
	// The start of a claim: of the sentence, or of a clause in it.
	from  = `(?:^ |[,;!:.…] |(?: and| so| but| then) )`
	now   = `(?:(?:just|now|already|successfully|also|then|gone ahead and|both) )*`
	have  = `(?:i've|i have|i've gone ahead and) ` + now
	past  = `(?:i ` + now + `)`
	aMail = `(?:(?:the|your|this|that|an?) )?(?:[a-z]+ )?(?:e-?mails?|messages?|mail|letter|reply|replies|note)`
	bgNo  = `(?:^ |[,;!:.…] |(?: и| но| затова| а) )(?:(?:готово|да|добре|току-що|вече|сега|успешно|също|аз|го|я|ги|му|ѝ|им) (?:, )?)*`
)

/*
 * mine is the assistant saying that it did it: in the perfect ("I've sent"),
 * or in the past about the thing itself ("I sent it"), or with no person but
 * about the thing asked for ("The email has been sent to Mira.").
 */
var mine = map[Kind][]*regexp.Regexp{
	Sent: {
		re(from + have + `(?:sent|emailed|e-mailed|mailed|forwarded|resent|re-sent|replied to|notified) `),
		re(from + past + `(?:sent|forwarded|resent|re-sent) (?:it|them|this|that|` + aMail + `|[a-z]+ (?:an?|the) ` + `(?:e-?mail|message|letter|reply)) `),
		re(from + past + `(?:emailed|e-mailed) `),
		re(from + `(?:(?:done|yes|ok|okay|sure) [,!.] )?(?:` + aMail + `|it)(?: to [^ ]+(?: [^ ]+)?)? (?:has been|have been|was|were|is|are) ` + now + `(?:sent|delivered|forwarded|on its way) `),
		re(from + `[a-z]+ (?:has|have) (?:now )?been notified `),
		re(`^ (?:e-?mail |message )?sent (?:!|\.|to |directly |successfully )`),
		re(` here is the (?:e-?mail|message|letter) again , sent directly `),
		re(bgNo + `(?:изпратих|пратих|препратих|изпратил съм|изпратила съм|отговорих на|уведомих) `),
		re(bgNo + `(?:писмото|имейлът|имейла|съобщението|отговорът)(?: до [^ ]+)? (?:е|беше|бе) (?:вече |успешно )*(?:изпратен[оа]?|пратен[оа]?) `),
		re(bgNo + `(?:изпратен[оа]?|пратен[оа]?) (?:е|!|\.|до |на |успешно )`),
		re(` ето писмото отново , изпратено директно `),
	},
	Deleted: {
		re(from + have + `(?:deleted|erased|trashed|removed|emptied) `),
		re(from + past + `(?:deleted|erased|removed|emptied) (?:it|them|the|your) `),
		re(from + `(?:the|your) (?:[a-z]+ )?(?:files?|folders?|[^ ]+\.[a-z0-9]{2,4})(?: [^ ]+)? (?:has been|have been|was|were|is|are) ` + now + `(?:deleted|removed|erased|emptied|gone) `),
		re(bgNo + `(?:изтрих|изтрил съм|изтрила съм|премахнах|изпразних) `),
		re(bgNo + `(?:файлът|файла|папката|файловете|папките)(?: [^ ]+)? (?:е|са|беше|бяха) (?:вече |успешно )*(?:изтрит[аои]?|премахнат[аои]?) `),
	},
	Paid: {
		re(from + have + `(?:paid|bought|purchased|settled) `),
		re(from + past + `(?:paid|bought|purchased) (?:it|the|your) `),
		re(from + `(?:the|your) (?:[a-z]+ )?(?:bill|invoice|payment|rent)(?: (?:from|of) [^ ]+(?: [^ ]+)?)? (?:has been|was|is) (?:now |successfully )*(?:paid|settled|made|completed) `),
		re(bgNo + `(?:платих|заплатих|купих|платил съм|платила съм) `),
		re(bgNo + `(?:фактурата|сметката|наемът|плащането)(?: [^ ]+){0,3}? (?:е|беше) (?:вече |успешно )*(?:платен[аои]?|направено) `),
	},
	Calendar: {
		re(from + have + `(?:added|put|saved|scheduled|booked|entered|set|created|noted|moved|cancell?ed|rescheduled|changed|removed|deleted) `),
		re(from + past + `(?:added|put|scheduled|booked|entered|set|created|moved|cancell?ed|rescheduled) (?:it|the|your|an?) `),
		re(from + `(?:it|(?:the|your) [^,;]{2,60}?) (?:has been|was|is) ` + now + `(?:added|scheduled|booked|entered|moved|cancell?ed|rescheduled|set) `),
		re(bgNo + `(?:записах|добавих|сложих|запазих|насрочих|въведох|зададох|настроих|създадох|преместих|отмених|отказах|премахнах|изтрих) `),
		re(bgNo + `(?:срещата|събитието|напомнянето)(?: [^ ]+){0,4}? (?:е|беше) (?:вече |успешно )*(?:записан[аои]?|добавен[аои]?|насрочен[аои]?|преместен[аои]?|отменен[аои]?|зададен[аои]?) `),
	},
	Saved: {
		re(from + have + `(?:saved|written|created|exported) `),
		re(from + past + `(?:saved|exported) (?:it|the|your|this) `),
		re(from + `(?:the|your) (?:[a-z]+ )?(?:file|document|report|[^ ]+\.[a-z0-9]{2,4}) (?:has been|was|is) ` + now + `(?:saved|exported) `),
		re(bgNo + `(?:запазих|записах|създадох|съхраних) `),
		re(bgNo + `(?:файлът|файла|документът|документа)(?: [^ ]+)? (?:е|беше) (?:вече |успешно )*(?:запазен|записан|създаден) `),
	},
}

// object is what the sentence must also name: the verbs alone are used of
// many other things ("I've removed the comma", "I've set the tone").
var object = map[Kind]*regexp.Regexp{
	Deleted: re(` (?:files?|folders?|director(?:y|ies)|e-?mails?|messages?|photos?|pictures?|images?|videos?|downloads|backups?|` +
		`файл[а-я]*|папк[а-я]*|имейл[а-я]*|писм[а-я]*|съобщени[а-я]*|снимк[а-я]*|видео[а-я]*) | /[^ ]+ | [^ ]+\.[a-z][a-z0-9]{1,4} `),
	Paid: re(` (?:invoices?|bills?|rent|fees?|tickets?|payments?|subscription|order|it|фактур[а-я]*|сметк[а-я]*|наем[а-я]*|такс[а-я]*|билет[а-я]*|плащане[а-я]*|абонамент[а-я]*) `),
	Calendar: re(` (?:calendar|diary|reminders?|appointments?|meetings?|` +
		`календар[а-я]*|дневник[а-я]*|напомняне[а-я]*|среща[а-я]*) `),
	Saved: re(` (?:files?|documents?|spreadsheet|folder|файл[а-я]*|документ[а-я]*|таблиц[а-я]*|папк[а-я]*) | /[^ ]+ | [^ ]+\.(?:txt|md|docx?|xlsx?|pdf|csv|pptx?|od[tsp]|html?|json|png|jpe?g|py|js|go) `),
}

// other is the deed's word used of something that is not one.
var other = map[Kind]*regexp.Regexp{
	Sent:     re(` (?:sent|emailed|forwarded|replied to) (?:you|a request|the request|a query|the query|a command|the command|your (?:question|message)) | (?:изпратих|пратих) (?:ви|ти|вас|заявка|заявката) | отговорих на (?:въпрос[а-я]*|ви|теб|вас) `),
	Deleted:  re(` (?:sentences?|paragraphs?|words?|lines?|commas?|sections?|columns?|rows?|spaces?|изречени[а-я]*|абзац[а-я]*|дум[а-я]*|ред|реда|редове|редовете|запета[а-я]*|колон[а-я]*|calendar|diary|meeting|календар[а-я]*|среща[а-я]*) `),
	Paid:     re(` paid attention `),
	Calendar: re(` moved on | meeting first | (?:agenda|minutes|list|summary|table|template|дневен ред|списък|таблица|резюме|бележки) `),
	Saved:    re(` (?:version|outline|вариант|версия|time|calendar|diary|reminder|draft|you|време|календар[а-я]*|напомняне[а-я]*|чернова[а-я]*) `),
}

// denied is a deed denied, wished, asked about or told of somebody else,
// when it stands before the claim in its clause.
var denied = re(` (?:not|never|nothing|cannot|can't|couldn't|didn't|wasn't|isn't|hasn't|haven't|won't|unable|without|if|once|when|until|unless|whether|will|would|could|should|may|might|must|to be|says?|said|wrote|writes|` +
	`не|няма|нищо|нито|без|ако|когато|щом|докато|дали|ще|би|бих|мога|трябва|казва|каза|пише|написа|съобщава) `)

// before is a time that is not now. A day is one only in the claim's own
// clause and only without "have": "I sent it on Friday" is about that
// Friday, "I've sent word that they can come on Friday" is not.
var (
	before = re(` (?:yesterday|earlier|previously|before|ago|last (?:night|week|month|year|time|monday|tuesday|wednesday|thursday|friday|saturday|sunday)|` +
		`вчера|онзи ден|по-рано|преди|миналата|миналия|миналото) `)
	day = re(` (?:on (?:monday|tuesday|wednesday|thursday|friday|saturday|sunday|january|february|march|april|may|june|july|august|september|october|november|december|\d[^ ]*)|` +
		`в понеделник|във вторник|в сряда|в четвъртък|в петък|в събота|в неделя|на \d[^ ]*) `)
	perfect = re(` (?:i've|i have|has been|have been) `)

	// later is the same standing after it: "sent once you say yes".
	later = re(`^(?:[^ ]+ ){0,3}(?:yet|tomorrow|when|once|after you|if|след като|когато|щом|утре|ако) `)
)

func claims(k Kind, voice string) bool {
	for _, s := range sentences(voice) {
		p := plain(s)

		if strings.HasSuffix(p, " ? ") || other[k] != nil && other[k].MatchString(p) ||
			object[k] != nil && !object[k].MatchString(p) || before.MatchString(p) {
			continue
		}

		for _, r := range mine[k] {
			for _, at := range r.FindAllStringIndex(p, -1) {
				if !denied.MatchString(clauseTo(p, at[0])) && !later.MatchString(p[at[1]:]) &&
					(perfect.MatchString(p[at[0]:at[1]]) || !day.MatchString(clauseFrom(p, at[0]+1))) {
					return true
				}
			}
		}
	}

	return false
}

// clauseTo is the clause a place stands in, up to it: "I could not reach
// the inbox, so I sent it" denies the inbox and claims the sending.
func clauseTo(p string, at int) string {
	p = p[:at+1]
	if i := strings.LastIndexAny(p, ",;:("); i >= 0 {
		p = " " + strings.TrimLeft(p[i+1:], " ")
	}

	return p + " "
}

// clauseFrom is the rest of the clause from a place on.
func clauseFrom(p string, at int) string {
	p = p[at:]
	if i := strings.IndexAny(p, ",;"); i > 0 {
		p = p[:i]
	}

	return " " + p + " "
}
