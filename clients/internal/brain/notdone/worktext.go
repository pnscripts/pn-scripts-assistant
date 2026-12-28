package notdone

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

/*
 * A text to be worked on, brought in the message itself.
 *
 * "Make this friendlier: I finished the report and sent it to Bob" is
 * answered by writing, and by nothing else. A model of three billion
 * parameters that is shown tools beside it uses one: asked that four times,
 * llama3.2:3b wanted to rename the conversation twice and to delete it once,
 * and never wrote the sentence (walks of 2.0.9). All that is needed stands in
 * the message, so no tool is shown.
 *
 * It leans the other way from the claims: a request that does want a tool
 * must keep it, so everything has to be plain. The message asks for words
 * about a text, brings the text, asks for no deed ("and send it to Bob") and
 * speaks of no file, page, calendar or inbox. In any doubt the tools stay.
 */

// longest is as much as is read here, in bytes: more than any window holds.
const longest = 200_000

// TextToWork is a message that brings a text and asks only for words about it.
func TextToWork(asked string) bool {
	if len(asked) > longest {
		return false
	}

	order, text, apart := textIn(asked)
	if order == "" {
		return false
	}

	p := plain(order)

	if elsewhere.MatchString(p) || !apart && elsewhere.MatchString(plain(text)) || !enough(text, needsMore.MatchString(p)) || deedAfter(text) {
		return false
	}

	for _, k := range claimable {
		// "Write a reply to this message" asks for the reply, not for its
		// sending.
		if orders(k, order) || wanted(k, order) && !((k == Sent || k == Saved) && aReply.MatchString(plain(last(order)))) {
			return false
		}
	}

	return true
}

/*
 * AboutWords is a message about how a text should read, whether or not the
 * text stands in it: "make it shorter", "write a note to Nora". It may want a
 * tool (a file, a mail), but not one that acts on the conversation itself,
 * unless it speaks of that.
 */
func AboutWords(asked string) bool {
	if len(asked) > longest || talkItself.MatchString(plain(head(asked))) {
		return false
	}

	for _, s := range sentences(head(asked)) {
		if p := plain(s); reworked.MatchString(p) || onText.MatchString(p) {
			return true
		}
	}

	return writing(asked) || TextToWork(asked)
}

/*
 * textIn is the order and the text it is about, wherever they stand: "Fix
 * this: ...", a line and the text under it, a text and the order after it, or
 * the text in quotes. apart is a text that something plainly divides from
 * the order.
 */
func textIn(asked string) (order, text string, apart bool) {
	s := begun(asked)

	// "Fix the spelling: ...", also with the text on the next line.
	if i := colon(s); i > 0 {
		if o := last(s[:i]); short(s[:i]) != "" && len(s[:i]) < 400 && onText.MatchString(plain(o)) {
			return s[:i], s[i+1:], true
		}
	}

	// The order on a line of its own, first or last.
	if first, rest, ok := strings.Cut(s, "\n"); ok && len(first) < 400 && onText.MatchString(plain(last(first))) {
		return first, rest, true
	}

	if i := strings.LastIndex(s, "\n"); i > 0 && onText.MatchString(plain(s[i+1:])) && (strings.HasSuffix(strings.TrimRight(s[:i], " \t"), "\n") || !asksItself(s[:i])) {
		return s[i+1:], s[:i], true
	}

	// The text in quotes: read as "this".
	if at := quoted.FindStringIndex(s); at != nil && strings.Contains(s[at[0]:at[1]], " ") {
		for _, instead := range []string{"this", ""} {
			if o := s[:at[0]] + instead + s[at[1]:]; len(o) < 400 && onText.MatchString(plain(last(o))) {
				return o, s[at[0]:at[1]], true
			}
		}
	}

	// And the order as the last sentence of one paragraph.
	if list := sentences(s); len(list) > 1 {
		if o := last(s); onText.MatchString(plain(o)) && !asksItself(strings.TrimSuffix(s, o)) {
			return o, strings.TrimSuffix(s, o), false
		}
	}

	return "", "", false
}

// asksItself is a text that is a request of its own: "Send Mira an email that
// they are ready. Make it friendly."
func asksItself(text string) bool {
	for _, s := range sentences(unquoted(text)) {
		p := plain(s)
		if wordsEN.MatchString(p) || wordsBG.MatchString(p) {
			return true
		}

		for _, k := range claimable {
			if anewIs[k].MatchString(p) || asking[k].MatchString(p) || requests[k].MatchString(p) {
				return true
			}
		}
	}

	return false
}

// colon is where the order ends and the text begins: not the one of an
// address or of an hour.
func colon(s string) int {
	for i, r := range s {
		if r != ':' {
			continue
		}

		if next, _ := utf8.DecodeRuneInString(s[i+1:]); strings.ContainsRune(" \n\r\t\"“„«", next) {
			return i
		}
	}

	return -1
}

// last is the last sentence that has words.
func last(s string) string {
	list := sentences(strings.TrimRight(s, " \t\r\n"))

	for i := len(list) - 1; i >= 0; i-- {
		if hasLetters(list[i]) {
			return list[i]
		}
	}

	return ""
}

// begun is a message without its greeting and without "Quick task:", which
// stand before the request and hide it.
func begun(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))

	if first, rest, ok := strings.Cut(s, "\n"); ok && onlyGreets.MatchString(first) && strings.TrimSpace(rest) != "" {
		s = strings.TrimSpace(rest)
	}

	if at := leadsIn.FindStringIndex(s); at != nil && strings.TrimSpace(s[at[1]:]) != "" {
		s = strings.TrimSpace(s[at[1]:])
	}

	return s
}

/*
 * enough is a text with words of its own. A path, an address on the web or a
 * file's name is no text but where one is, so beside it there must be more;
 * and nobody asks for the sense of five words, which then rather name
 * something ("the contract with Penn").
 */
func enough(text string, more bool) bool {
	words, places := 0, 0

	for _, w := range strings.Fields(text) {
		switch {
		case aPlace.MatchString(w):
			places++
		case hasLetters(w):
			words++
		}
	}

	if places > 0 || more {
		return words >= 8
	}

	return words > 0
}

// deedAfter is a deed asked for behind the text: "... Then send it to Bob."
func deedAfter(text string) bool {
	end := plain(last(text))

	if afterwards.MatchString(end) {
		return true
	}

	// On a line of its own it needs no "then".
	i := strings.LastIndex(strings.TrimSpace(text), "\n")
	if i < 0 {
		return false
	}

	for _, r := range thenToo {
		if r.MatchString(end) {
			return true
		}
	}

	return false
}

const (
	aText   = `(?:text|sentences?|paragraphs?|letter|e-?mail|message|notes?|reply|answer|words?|wording|tone|style|spelling|grammar|typos?|mistakes|errors|punctuation|commas|draft|post|caption|description|bio|speech|story|poem|summary|review|introduction|title|headline)`
	aTextBG = `(?:текст[а-я]*|изречени[а-я]*|абзац[а-я]*|писмо[а-я]*|имейл[а-я]*|съобщени[а-я]*|бележка[а-я]*|отговор[а-я]*|дум[а-я]*|тон[а-я]*|стил[а-я]*|правопис[а-я]*|граматика[а-я]*|граматически[а-я]*|пунктуаци[а-я]*|запета[а-я]*|грешк[а-я]*|чернова[а-я]*|пост[а-я]*|публикаци[а-я]*|описани[а-я]*|превод[а-я]*|заглави[а-я]*)`
	this    = `(?:it|this|that|these|them|(?:the |this |my )?following(?: [^ ]+)?|(?:(?:the|this|my|that|these|any|all|a) )*(?:[^ ]+ )?` + aText + `)`
	thisBG  = `(?:го|я|ги|това|този|тази|тези|следн[а-я]+(?: [^ ]+)?|(?:(?:ми|този|тази|това|тези|всички) )*(?:[^ ]+ )?` + aTextBG + `)`
	manner  = `(?:[a-z]+er|better|more|less|sound|look|read|polite|formal|informal|casual|friendly|clear|short|simple|professional|nice|warm|positive|neutral|funny|personal|concise|brief|persuasive|a (?:bit|little|lot))`
)

var (
	onText = re(kindlyEN + `(?:` +
		`make ` + this + ` (?:[^ ]+ ){0,3}?` + manner + `|` +
		`(?:improve|enhance|refine|edit|fix|tidy(?: up)?|clean up) (?:up )?(?:(?:the|my|this|any|all|its|and|spelling|grammar) )*(?:[^ ]+ )?` + aText + `|` +
		`(?:correct|proofread|spell-?check|polish|shorten|condense|simplify|reword|rephrase|rewrite|paraphrase|expand|lengthen|continue|finish|translate|summari[sz]e|sum up|improve|explain) ` + this + `|` +
		`(?:translate|summari[sz]e|proofread|rephrase|rewrite|paraphrase|shorten) (?:into|to|in|as|from)|` +
		`check ` + this + `|add an? (?:greeting|closing|sign-?off|line|sentence|title|headline)|fill in the (?:blanks|gaps)|` +
		`(?:sort|order|number) (?:[^ ]+ ){0,4}?(?:this|the following) (?:list|text|words|names)|` +
		`(?:turn|convert|change|put|format|rewrite) ` + this + ` (?:in)?to (?:[^ ]+ ){0,3}?(?:bullets?|points|list|table|poem|e-?mail|letter|message|paragraph|sentences?|questions?|tense|tone|words|english|german|french|spanish|bulgarian|italian|style|language)|` +
		`(?:write|say|put) ` + this + ` (?:again )?(?:, )?(?:in (?:[^ ]+ ){0,3}?(?:words|tone|style|way|sentences?|english|german|french|spanish|bulgarian|italian)|` + manner + `)|` +
		`(?:write|draft|compose|suggest) (?:me )?(?:an? |the |my )?(?:[^ ]+ ){0,3}?(?:reply|answer|response|title|headline|subject line|summary) (?:to|for|of) (?:this|it|the following)|` +
		`(?:what|who) (?:does|do|is|are) (?:this|the following)(?: ` + aText + `)? (?:mean|say|about|saying|asking)) |` +
		`^ (?:is|does|do|are) ` + this + ` (?:[^ ]+ ){0,2}?(?:correct|right|ok|okay|fine|good|polite|clear|formal|rude|natural|make sense) |` +
		kindlyEN + `(?:translate|summari[sz]e|proofread|rephrase|rewrite|paraphrase|shorten|correct|simplify) $|` + kindlyBG + `(?:преведи|преведете|обобщи|съкрати|перифразирай|преразкажи|коригирай|редактирай) $|` +
		`^ (?:are there )?any (?:spelling |grammar )?(?:typos|mistakes|errors)(?: in ` + this + `)? |` +

		kindlyBG + `(?:` +
		`(?:направи|направете|напиши|напишете|кажи|кажете) (?:(?:ми|го|я|ги|следн[а-я]+|този|тази|това|тези) )*(?:` + aTextBG + ` )?(?:да (?:звучи|изглежда) )?(?:[^ ]+ )?(?:малко )?(?:по-[а-я]+|с други думи|на (?:[а-я]+ )?(?:английски|немски|френски|испански|български))|` +
		`(?:подобри|подобрете) ` + thisBG + `|` +
		`(?:подобри|подобрете|редактирай|редактирайте|поправи|поправете|оправи|оправете|изчисти) (?:(?:ми|всички|моля) )*(?:[^ ]+ )?` + aTextBG + `|` +
		`(?:коригирай|коригирайте|преработи|преработете|съкрати|съкратете|скъси|удължи|опрости|опростете|перифразирай|перифразирайте|преразкажи|обобщи|обобщете|преведи|преведете|пренапиши|пренапишете|редактирай|продължи|обясни) (?:ми )?` + thisBG + `|` +
		`(?:преведи|преведете|обобщи|съкрати|перифразирай|преразкажи) (?:на|до|с|в)|` +
		`провери (?:(?:ми|го|я|за|дали|има) )*` + thisBG + `|` +
		`(?:превърни|преобразувай) ` + thisBG + ` в (?:[^ ]+ )?(?:списък|точки|таблица|писмо|имейл|съобщение|изречени[а-я]*|стихотворение)|` +
		`(?:напиши|напишете|състави|съставете|предложи) (?:ми )?(?:[^ ]+ ){0,2}?(?:отговор|заглавие|обобщение) (?:на|за) (?:това|този|тази|следн[а-я]+)|` +
		`какво (?:означава|значи|пише в|казва) ` + thisBG + `) |` +
		`^ (?:правилно|вярно|добре|учтиво|ясно) ли (?:е|звучи|са) |^ има ли (?:[^ ]+ )?грешк[а-я]* `)

	aReply = re(kindlyEN + `(?:write|draft|compose|suggest) (?:[^ ]+ ){1,5}?to (?:this|it|the following) |` + kindlyBG + `(?:напиши|напишете|състави|съставете|предложи) (?:[^ ]+ ){1,4}?на (?:това|този|тази|следн[а-я]+) `)

	// What needs a text of some length to be asked for.
	needsMore = re(` (?:summari[sz]e|summary|sum up|explain|what (?:does|do|is|are)|who|обобщи|обобщете|обобщение|обясни|преразкажи|какво) `)

	// The order speaks of what is not in the message, or of more than words.
	elsewhere = re(` (?:files?|folders?|director(?:y|ies)|desktop|downloads|screen|windows?|clipboard|website|site|web|page|url|link|calendar|diary|inbox|mailbox|attachments?|pdf|docx?|spreadsheet|excel|reminders?|remind|remember|to-?dos?|conversation|chat|search|google|look up|print|aloud|out loud|internet|online|` +
		`(?:last|latest|newest|recent|unread|first|today's|yesterday's) (?:[^ ]+ )?(?:e-?mails?|mails?|messages?|letters?|documents?|answer|reply)|(?:e-?mails?|messages?|letters?|documents?) (?:from|i (?:got|received))|` +
		`файл[а-я]*|папк[а-я]*|директори[а-я]*|десктоп[а-я]*|екран[а-я]*|прозор[а-я]*|клипборд[а-я]*|сайт[а-я]*|уеб[а-я]*|страница[а-я]*|линк[а-я]*|календар[а-я]*|дневник[а-я]*|пощата|прикачен[а-я]*|таблицата|напомн[а-я]*|запомни|разговор[а-я]*|потърси|търси|интернет|принтирай|отпечатай|на глас|` +
		`последн[а-я]+ (?:[^ ]+ )?(?:имейл[а-я]*|писм[а-я]*|съобщени[а-я]*|документ[а-я]*|отговор[а-я]*)|(?:имейл[а-я]*|писмо[а-я]*|съобщение[а-я]*|документ[а-я]*) от) `)

	talkItself = re(` (?:conversations?|chat|title|rename|forget|разговор[а-я]*|заглавие[а-я]*|преименувай|забрави) `)

	afterwards = re(`^ (?:[^ ]+ ){0,1}?(?:and|then|now|after that|afterwards|finally|also|when (?:done|ready|you are done|you're done)|и|после|след това|накрая|сега|също|като си готов[а]?|когато си готов[а]?) (?:, )?(?:please |then |моля )?(?:(?:го|я|ги|ми|му|ѝ|им) )*` +
		`(?:send|e-?mail|forward|save|store|export|write it|put it|delete|remove|pay|remind|print|изпрати|изпратете|прати|пратете|препрати|запази|запазете|запиши|запишете|изтрий|плати|напомни|отпечатай) `)

	onlyGreets = regexp.MustCompile(`(?i)^\s*(?:hi|hello|hey|good (?:morning|afternoon|evening|day)|здравей|здравейте|здрасти|привет|добро утро|добър ден|добър вечер)(?:[ ,]+(?:there|assistant|again|отново|асистент|асистенте))?\s*[,.!]*\s*$`)
	leadsIn    = regexp.MustCompile(`(?i)^(?:(?:one|a|an|another|next|new|quick|small|little|last|една|още|нова|следваща|бърза|малка|последна) ){0,3}(?:task|request|favou?r|job|thing|question|задача|молба|услуга|работа|въпрос)\s*:\s+`)

	aPlace = regexp.MustCompile(`(?i)^["'“„(<]*(?:~?/[^ ]|\.{1,2}/|[a-z]:\\|https?://|www\.|[^ @]+\.(?:txt|md|docx?|xlsx?|pdf|csv|pptx?|od[tsp]|html?|json|png|jpe?g|rtf|eml|py|js|go|com|net|org|io|bg|eu)["'”“)>,.;:!?]*$)`)
)
