package notdone

import (
	"regexp"
	"strings"
)

/*
 * A text to be worked on, brought in the message itself, and nothing else.
 *
 * "Make this friendlier: I finished the report and sent it to Bob" is
 * answered by writing. A model of three billion parameters that is shown
 * tools beside it uses one: asked that four times, llama3.2:3b wanted to
 * rename the conversation twice and to delete it once, and never wrote the
 * sentence (walks of 2.0.9). So such a message goes a short way: no tools, no
 * memory, no documents.
 *
 * That way is the exception, and it is proved. The first version took every
 * message that began like one and looked for signs of more; "Write a reply to
 * this with our current prices" lost the price list, and the model wrote
 * prices of its own to a customer (review 1 of 2.1: 101 examples). Whatever
 * is looked for that way, something is missing from the list. Here the whole
 * order must be made of the words below, from its first to its last, and the
 * text must be plainly a text and nothing behind it a request of its own.
 * Anything that is left over keeps the ordinary way, which costs time; the
 * short one, taken wrongly, costs the person their own documents.
 */

// longest is as much as is read here, in bytes: more than any window holds.
const longest = 200_000

// TextToWork is a message that brings a text and asks for words about it, and
// provably for nothing more.
func TextToWork(asked string) bool {
	if len(asked) > longest {
		return false
	}

	s := begun(asked)

	// A text in quotes says itself where it begins and where it ends.
	if at := quoted.FindStringIndex(s); at != nil {
		if len(strings.Fields(s[at[0]:at[1]])) >= 5 && !blanks.MatchString(s[at[0]:at[1]]) {
			before, after := s[:at[0]], s[at[1]:]

			if onlyOrder(before+after) || onlyOrder(before+" this "+after) {
				return true
			}
		}
	}

	// "Fix the spelling: ...", the text on the same line or under it.
	if i := colon(s); i > 0 {
		return onlyOrder(s[:i]) && onlyText(s[i+1:], s[:i], true)
	}

	// The order on a line of its own, and the text under it.
	if first, rest, ok := strings.Cut(s, "\n"); ok && onlyOrder(first) {
		return onlyText(rest, first, true)
	}

	// The text first, an empty line, and the order.
	if i := strings.LastIndex(s, "\n\n"); i > 0 && onlyOrder(s[i+2:]) {
		return onlyText(s[:i], s[i+2:], false)
	}

	return false
}

/*
 * MayBeWords is a message that begins like one about a text it brings, and is
 * not proved to be only that. It keeps its tools, the memory and the
 * documents; the model is only told not to use them for nothing.
 */
func MayBeWords(asked string) bool {
	if len(asked) > longest || TextToWork(asked) {
		return false
	}

	s := begun(asked)

	if i := colon(s); i > 0 && hasLetters(s[i+1:]) {
		return len(s[:i]) < 400 && onText.MatchString(plain(s[:i]))
	}

	if first, _, ok := strings.Cut(s, "\n"); ok && len(first) < 400 && onText.MatchString(plain(first)) {
		return true
	}

	i := strings.LastIndex(s, "\n")

	return i > 0 && len(s)-i < 400 && onText.MatchString(plain(s[i+1:]))
}

/* ---------- the order ---------- */

const (
	leadEN = `(?:(?:hi|hello|hey|there|assistant|ok|okay|please|kindly|just|now|can you|could you|will you|would you) (?:, )?)*`
	leadBG = `(?:(?:здравей|здравейте|асистент|добре|ок|моля|моля те|моля ви|сега|само|можеш ли да|можете ли да|може ли да|би ли|бихте ли) (?:, )?)*`
	endEN  = `(?:(?:, )?(?:please|for me|thanks|thank you|now) )*(?:[.!?] )*$`
	endBG  = `(?:(?:, )?(?:моля|моля те|моля ви|благодаря|сега) )*(?:[.!?] )*$`

	// The text itself, never one that is kept somewhere: "my letter", "the
	// note", "the draft" may be things the program has.
	nounEN    = `(?:text|sentences?|paragraphs?|letter|e-?mail|message|post|caption|speech|poem|words|lines)`
	aTextInEN = `(?:this|these|the following)(?: (?:short|little|long))?(?: ` + nounEN + `)?`
	aTextInBG = `(?:това|следното|(?:този|следния|следният) (?:текст|абзац|имейл|пост)|(?:това|следното) (?:изречение|писмо|съобщение|стихотворение)|(?:тези|следните) (?:изречения|редове|думи))`
	oneOfEN   = `(?:formal|informal|polite|friendly|professional|casual|personal|positive|neutral|direct|concise|brief|natural|persuasive|confident|enthusiastic|cheerful|warm|clear|simple|serious|playful|humble|respectful|gentle|calm|elegant|readable|fluent|short|kind|nice|soft|angry|harsh|aggressive|emotional|wordy|stiff|cold|rude)`
	moreEN    = `(?:friendlier|shorter|warmer|softer|nicer|clearer|simpler|politer|kinder|calmer|stronger|lighter|better|funnier|gentler|tighter|smoother|cleaner|easier to (?:read|understand)|(?:more|less) ` + oneOfEN + `|` + oneOfEN + `)`
	howEN     = `(?:(?:a (?:bit|little|lot)|much|slightly|very) )?` + moreEN + `(?: (?:, |and |but |, and |, but )(?:(?:a (?:bit|little)|much|slightly) )?` + moreEN + `)*`
	numEN     = `(?:one|two|three|four|five|a (?:few|couple of)|\d{1,3})`
	sizeEN    = `(?:(?:at most |about |no more than |under |just )?` + numEN + ` (?:short |simple )?(?:sentences?|words|lines|paragraphs?|bullet points))`
	partEN    = `(?:spelling(?: and grammar)?(?: mistakes| errors)?|grammar(?: and spelling)?(?: mistakes| errors)?|grammatical (?:mistakes|errors)|punctuation|typos|commas|wording)`
	partsEN   = `(?:(?:the|any|all|all the|its) )?` + partEN + `(?: (?:, |and |, and )(?:the |any )?` + partEN + `)*`
	langEN    = `(?:(?:simple|plain|formal|british|american|good) )?(?:english|german|french|spanish|bulgarian|italian|dutch|portuguese|romanian|greek|turkish|polish|czech|serbian|russian|ukrainian|swedish|danish|norwegian|finnish|hungarian|croatian|slovak|slovenian|macedonian|chinese|japanese|arabic)`

	howManyBG = `(?:едно|две|три|четири|пет|няколко|\d{1,3})`
	sizeBG    = `(?:(?:най-много |около |до )?` + howManyBG + ` (?:кратки |прости )?(?:изречени[ея]|думи|реда?|абзаца?))`
	moreBG    = `(?:по-(?:кратък|топъл|ясен|приятелск|учтив|вежлив|любезн|кратк|къс|топл|мил|мек|прост|ясн|официалн|професионалн|неформалн|разбираем|четлив|спокоен|спокойн|делов|внимателн|естествен|разговорн|сериозн|весел|добр|малко официалн)(?:[оаи]|ск[оаи])?)`
	howBG     = `(?:(?:малко|много|доста) )?` + moreBG + `(?: (?:, |и |, но |но )(?:малко )?` + moreBG + `)*`
	partBG    = `(?:правописа|граматиката|пунктуацията|запетаите|стила|правописните грешки|граматическите грешки|граматичните грешки|правописните и граматическите грешки)`
	partsBG   = partBG + `(?: (?:, |и )` + partBG + `)*`
	langBG    = `(?:(?:прост|добър|официален) )?(?:английски|немски|френски|испански|български|италиански|нидерландски|португалски|румънски|гръцки|турски|полски|чешки|сръбски|руски|украински|шведски|датски|норвежки|фински|унгарски|хърватски|словашки|словенски|македонски|китайски|японски|арабски)(?: език)?`
)

// orders of words, each read from its first word to its last.
var wholeOrders = []*regexp.Regexp{
	re(`^ ` + leadEN + `(?:` +
		`make ` + aTextInEN + ` (?:(?:sound|read|look) )?` + howEN + `|` +
		`(?:rewrite|rephrase|reword|paraphrase|simplify|polish) ` + aTextInEN + `(?: (?:so (?:that )?it (?:sounds|reads|is|looks) ` + howEN + `|to (?:be|sound) ` + howEN + `|in (?:simple|simpler|plain|other|different|fewer|better) words|in an? ` + moreEN + ` (?:tone|way|style)))?|` +
		`(?:rewrite|rephrase|write|say) ` + aTextInEN + ` in ` + langEN + `|` +
		`change ` + aTextInEN + ` to an? ` + moreEN + ` (?:tone|style)|` +
		`(?:shorten|condense) ` + aTextInEN + `(?: (?:to|into) ` + sizeEN + `)?|` +
		`(?:summari[sz]e|sum up) ` + aTextInEN + `(?: (?:in|into|to) ` + sizeEN + `)?|` +
		`translate(?: ` + aTextInEN + `)?(?: from ` + langEN + `)?(?: (?:in|into|to) ` + langEN + `)?|` +
		`(?:proofread|spell-?check) ` + aTextInEN + `|` +
		`(?:fix|correct|check|improve) ` + partsEN + `(?: (?:in|of) ` + aTextInEN + `)?|` +
		`(?:check|proofread) ` + aTextInEN + ` for ` + partsEN + `|` +
		`improve (?:this|the following) ` + nounEN + `|` +
		`(?:turn|convert|change|put|format) ` + aTextInEN + ` (?:in)?to (?:(?:bullet points|bullets|full sentences|the (?:past|present|future) tense|json|yaml|csv)|an? (?:bullet(?:ed)? list|list of bullet points|list))|` +
		`(?:sort|order) ` + aTextInEN + ` (?:list )?alphabetically) ` + endEN),
	re(`^ ` + leadEN + `(?:is (?:this|the following) sentence (?:correct|right|grammatical|ok|grammatically correct)|is (?:this|the following)(?: ` + nounEN + `)? (?:grammatically correct|spelled (?:right|correctly))|(?:are there )?any (?:spelling mistakes|spelling errors|grammar mistakes|typos)(?: in ` + aTextInEN + `)?) ` + endEN),

	re(`^ ` + leadBG + `(?:` +
		`(?:направи|направите|направете) ` + aTextInBG + ` ` + howBG + `|` +
		`(?:направи|направите|направете) ` + aTextInBG + ` да звучи ` + howBG + `|` +
		`(?:съкрати|съкратиш|съкратите|съкратете|скъси|скъсете) ` + aTextInBG + `(?: (?:до|в|на) ` + sizeBG + `)?|` +
		`(?:обобщи|обобщиш|обобщите|обобщете) ` + aTextInBG + `(?: (?:с|в|до) ` + sizeBG + `)?|` +
		`(?:преведи|преведеш|преведете)(?: ` + aTextInBG + `)?(?: от ` + langBG + `)? на ` + langBG + `|` +
		`(?:перифразирай|перифразирайте|пренапиши|пренапишете|опрости|опростете) ` + aTextInBG + `(?: (?:с (?:други|прости|по-прости) думи|` + howBG + `))?|` +
		`(?:кажи|кажете|напиши|напишете) ` + aTextInBG + ` (?:с (?:други|прости|по-прости) думи|` + howBG + `|на ` + langBG + `)|` +
		`(?:коригирай|коригирайте|поправи|поправете|провери|проверете|оправи|оправете) ` + partsBG + `(?: (?:в|на) ` + aTextInBG + `)?|` +
		`(?:провери|проверете) ` + aTextInBG + ` за (?:правописни|граматически|граматични|правописни и граматически) грешки) ` + endBG),
	re(`^ ` + leadBG + `(?:правилно ли е (?:написано )?(?:това|следното) изречение|граматически правилно ли е ` + aTextInBG + `|има ли правописни грешки(?: в ` + aTextInBG + `)?) ` + endBG),
}

// onlyOrder is an order for words about a text with nothing left over.
func onlyOrder(s string) bool {
	if len(s) > 400 || strings.Count(strings.TrimSpace(s), "\n") > 0 {
		return false
	}

	p := plain(s)

	return matches(p, wholeOrders)
}

/* ---------- the text ---------- */

/*
 * onlyText is what stands beside the order and is no part of it. The first
 * sentence behind a colon is the text, whatever it says: that is what the
 * colon is for. Of every other nobody knows whose it is ("Send it to Bob when
 * done", "I want it by five", "And what do I have tomorrow?"), so it counts as
 * the text's only when it plainly tells something. behind is a text that
 * follows its order.
 */
func onlyText(text, order string, behind bool) bool {
	text = strings.TrimSpace(text)

	// All of it in quotes, and nothing beside them.
	if at := quoted.FindStringIndex(text); at != nil && at[0] == 0 && strings.Trim(text[at[1]:], " .\n") == "" {
		text = strings.Trim(text, " .\n")
		text = strings.TrimSpace(strings.Trim(text, `"“”„«»`))

		return hasLetters(text) && !blanks.MatchString(text) && !names(text) && !(needsMore.MatchString(plain(order)) && !enough(text))
	}

	if !hasLetters(text) || blanks.MatchString(text) || hasPlace(text) || names(text) || keptThings.MatchString(plain(text)) {
		return false
	}

	if needsMore.MatchString(plain(order)) && !enough(text) {
		return false
	}

	first := true

	// A semicolon ends a sentence here as a full stop does.
	for _, s := range sentences(strings.ReplaceAll(text, "; ", ".\n")) {
		if !hasLetters(s) {
			continue
		}

		p := plain(s)

		if !(first && behind) && !tells(p) || asksWithin(p, first && behind, asList.MatchString(plain(order))) {
			return false
		}

		first = false
	}

	return !first
}

// names is a text that is no text but the name of one: "the letter from
// Penn", "what we agreed about the roof".
func names(text string) bool {
	var list []string

	for _, s := range sentences(text) {
		if hasLetters(s) {
			list = append(list, plain(s))
		}
	}

	if len(list) == 0 {
		return false
	}

	p := list[0]

	return whatWe.MatchString(p) || len(list) == 1 && (aboutAll.MatchString(p) || len(strings.Fields(p)) <= 16 && aThing.MatchString(p) && !finite.MatchString(p))
}

// enough is a text long enough to be summed up.
func enough(text string) bool {
	list := 0

	for _, s := range sentences(text) {
		if len(strings.Fields(s)) >= 3 {
			list++
		}
	}

	return list >= 2 && len(strings.Fields(text)) >= 15
}

func hasPlace(text string) bool {
	for _, w := range strings.Fields(text) {
		if aPlace.MatchString(w) {
			return true
		}
	}

	return false
}

// tells is a sentence that tells something, by how it begins, and speaks of
// nothing the order may have meant.
func tells(p string) bool {
	return !strings.HasSuffix(p, " ? ") && telling.MatchString(p) && !(ofTheOrder.MatchString(strings.TrimPrefix(p, " it")))
}

/*
 * asksWithin is a request inside a sentence: a clause that begins with a verb
 * that orders ("we are closed, post it"), or an order about "it" anywhere.
 * open is the sentence the order is about: its own first clause is the text.
 * A clause that begins with a word nobody listed may be an order too ("no dogs,
 * laminate two copies"), unless a list was asked for: there it is an item.
 */
func asksWithin(p string, open, list bool) bool {
	if whenDone.MatchString(p) || orderIt.MatchString(notOrdered.ReplaceAllString(p, " _ ")) {
		return true
	}

	for i, c := range clause.Split(p, -1) {
		c = " " + strings.TrimSpace(c) + " "

		if i == 0 && open {
			continue
		}

		known := telling.MatchString(c) || isPast.MatchString(c)
		if anOrder.MatchString(c) || aQuestion.MatchString(c) || !known && (strayIt.MatchString(c) || !list && hasLetters(c) && !goesOn.MatchString(c)) {
			return true
		}
	}

	return false
}

const (
	verbEN = `(?:send|resend|post|publish|share|put|add|save|store|print|upload|e-?mail|mail|forward|text|tell|let|give|show|read|write|reply|respond|answer|book|schedule|arrange|plan|set|remind|call|phone|ring|message|notify|inform|invite|ask|check|look|find|search|use|take|include|insert|attach|copy|move|delete|remove|create|make|open|file|keep|log|note|record|remember|learn|compare|pay|buy|order|cancel|confirm|sign|submit|deliver|bring|get|go|do|run|start|stop|see|say|mention|replace|change|update|fill|pin|tweet|link|export|draft|prepare|list|count|calculate|translate|shorten|summari[sz]e|address|date|quote|name|title|speak|play|download|install)`
	verbBG = `(?:изпрати|прати|препрати|публикувай|сподели|сложи|добави|запази|запиши|съхрани|отпечатай|принтирай|качи|пусни|кажи|дай|покажи|прочети|напиши|пиши|отговори|насрочи|резервирай|уговори|планирай|напомни|обади|звънни|съобщи|уведоми|покани|попитай|питай|провери|виж|намери|потърси|използвай|ползвай|вземи|включи|прикачи|копирай|премести|изтрий|махни|създай|направи|отвори|запомни|научи|сравни|плати|купи|поръчай|откажи|потвърди|подпиши|донеси|смени|промени|обнови|попълни|закачи|преведи|съкрати|обобщи|изчисли|спомени|постни|остави)(?:те|йте)?`
)

var (
	clause = re(` (?:[,;:()] (?:and |but |then |и |а |но |после )*|(?:and|but|then|и|а|но|после|след това) )`)

	anOrder = re(`^ (?:(?:please|after that|afterwards|след това|then|also|now|just|and|моля|после|също|сега|ми|го|я|ги|му|ѝ|им) )*(?:` + verbEN + `|` + verbBG + `) `)

	// "Send it", "му го прати", wherever it stands; not "I will send it".
	orderIt    = re(` ` + verbEN + ` (?:it|this|that|them) | (?:го|я|ги|това) (?:[а-я]+(?:й|йте|ете)|` + verbBG + `) | ` + verbBG + ` (?:го|я|ги|това) `)
	notOrdered = re(` (?:to|will|would|can|could|may|might|should|must|not|i|we|they|you|he|she|who|i'll|we'll|they'll|don't|didn't|cannot|can't) (?:(?:also|just|gladly|then) )?` + verbEN + ` `)
	strayIt    = re(`^ (?:[^ ]+ ){1,3}?(?:it|this|го|я|ги|това) `)
	whenDone   = re(` (?:when|once|after|as soon as) (?:you|you're|you are|it's|it is) | when (?:done|ready|finished) | (?:когато|щом|като) (?:си |сте )?(?:готов[аи]?|свърши[а-я]*|приключи[а-я]*) `)
	isPast     = re(`^ (?:(?:has|have|had|then|also|already) )*(?:[a-z]+ed|sent|made|got|came|went|gave|took|told|wrote|found|kept|paid|left|brought|said|did|was|were|is|are|has|had|will|can't|didn't) |^ (?:после |след това |накрая )?(?:го |я |ги )?[а-я]+(?:х|хме|ха|л|ла|ли|ло) `)

	// How a sentence begins that only tells something.
	telling = re(`^ (?:(?:unfortunately|however|but|because|since|so|also|luckily|today|обаче|но|защото|затова|освен това|за съжаление) (?:, )?)*(?:` +
		`(?:we|he|she|they|it|there|everybody|everyone|nobody|somebody|the|a|an|our|his|her|their|both|some|many|most|two|three|four|five|all of (?:us|them)) |` +
		`(?:i am|i'm|i was|i have been|i've been|i had) |` +
		`[a-z][a-z'-]+ (?:is|was|will|has|had|are|were) |` +
		`(?:ние|той|тя|те|аз съм|има|няма|имаше|беше|бяха|ще се|ще сме|ще бъде|всички|никой) )`)

	// What an order may have meant: the result, the assistant, a wish, what is
	// kept somewhere.
	ofTheOrder = re(` (?:it|this|that|these|you|your|yours|please|want|wants|wanted|need|needs|needed|should|must|goes in|goes at|on record|on file|somewhere|may be|might be|wrong|has to|have to|had to|would like|waiting for|expects?|deadline|text|version|translation|result|answer|reply|list|notes?|documents?|files?|folder|contract|calendar|schedule|contacts?|draft|memory|website|one|ones|right|correct|same|above|below|spreadsheet|sheet|table|book|inbox|e-?mails?|mails?|messages?|page|prices?|numbers?|details|` +
		`го|я|това|този|ти|ви|вие|ваш[а-я]*|твоя[а-я]*|моля|искам|иска|искат|трябва|нужн[а-я]*|чака|чакат|текст[а-я]*|превод[а-я]*|отговор[а-я]*|списък[а-я]*|бележк[а-я]*|документ[а-я]*|файл[а-я]*|папк[а-я]*|договор[а-я]*|календар[а-я]*|чернов[а-я]*|същ[а-я]+|правилн[а-я]+|вярн[а-я]+|таблица[а-я]*|тефтер[а-я]*|имейл[а-я]*|писм[а-я]+|пощ[а-я]+|цен[аи][а-я]*|номер[а-я]*|записан[а-я]*) `)

	// keptThings are where the person keeps what they know, named anywhere in
	// the text: it may be the order's ("..., as they are in my address book").
	keptThings = re(` (?:address book|contacts|contact list|price list|guest list|glossary|spreadsheets?|diary|calendar|inbox|my (?:notes|files|documents|records|lists?|folders?|mail|e-?mails?)|our (?:records|lists?|files|documents|prices|price list|notes)|` +
		`указател[а-я]*|тефтер[а-я]*|ценоразпис[а-я]*|ценова(?:та)? листа|календар[а-я]*|дневник[а-я]*|речник[а-я]*|(?:по|в|от|със?|според) (?:(?:моя|моите|нашия|нашите) )?(?:списък[а-я]*|бележките|документите|файловете|таблицата|пощата|имейлите)) `)

	// blanks are places somebody is to fill in.
	blanks = regexp.MustCompile(`\[[^\]\n]*\]|_{2,}|\.{4,}|<[^>\n]{1,40}>|\{[^}\n]*\}|\b[Xx]{2,}\b|\?\?`)

	aboutAll = re(`^ (?:(?:what|all|everything|anything|whatever|whichever|how much|how many|who) (?:[^ ]+ ){0,3}?(?:we|i|you|they|he|she|that|the|my|our|is|are|has|have) |(?:всичко|каквото|какво|колко|кой|това ,? ?което) )`)
	// A thing named, by an article or a pronoun, and a verb that says something
	// of it: "the invoice is due" is a text, "the letter from Penn" is not.
	aThing = re(`^ (?:the|my|our|your|his|her|their|that|this|these|those|last|latest|all|both) |` +
		`^ (?:този|това|тази|тези|онзи|онова|онази|онези|последн[а-я]+|моя[а-я]*|моето|моите|нашия[а-я]*|нашата|нашето|нашите|всички[а-я]*|писмо|имейл|съобщение|бележка|договор|документ|файл|оферта|фактура|отчет|списък|цени|адрес|[а-я]+(?:та|то|те|ът|ят)) `)
	finite = re(` (?:is|are|was|were|be|been|has|have|had|will|would|can|cannot|can't|could|may|might|must|should|do|does|don't|doesn't|did|didn't|[a-z]{2,}ed|went|came|left|made|goes|comes|got|gets|took|opens|closes|begins|began|ends|starts|costs|says|said|sent|works) |` +
		` (?:е|са|беше|бяха|бе|ще|се|има|няма|може|трябва|[а-я]{2,}(?:еше|аше|яше|ха|хме|ва|ват|ваме|ира|ират)) `)

	// "The phone call I just had": what is meant is not here.
	whatWe = re(`^ (?:the|all|my|our) (?:[^ ,]+ ){1,3}?(?:i|we|you) `)

	// A question in the middle: "we was there first; also is the tap dripping".
	aQuestion = re(`^ (?:(?:also|and|by the way|а|и|между другото) )*(?:(?:is|are|was|were|do|does|did|can|could|has|have|will) (?:the|my|our|it|i|we|you|he|she|they|there|this|that)|(?:what|how|when|where|who|why) (?:is|are|was|were|do|does|did|many|much|long|can|will)|(?:колко|кога|къде|кой|защо|какво) [^ ]+) `)

	asList = re(` (?:bullets?|bullet points|bulleted|list|json|yaml|csv|alphabetically) `)

	// How a clause goes on that is no order.
	goesOn = re(`^ (?:after|before|because|since|so|as|if|although|though|while|which|who|whose|where|with|without|for|from|to|at|on|in|by|of|off|until|till|during|between|near|next|not|no|never|only|even|yet|or|nor|than|like|very|too|also|both|either|unfortunately|however|sorry|thanks|something|nothing|anything|everything|someone|one|two|three|four|five|six|seven|eight|nine|ten|\d[^ ]*|this|that|these|those|my|your|you|i|i'm|i'll|i've|we're|we'll|we've|they're|what|how|starting|being|having|cannot|may|might|must|should|would|could|does|do|sunday|monday|tuesday|wednesday|thursday|friday|saturday|` +
		`защото|понеже|че|който|която|което|които|където|ако|макар|докато|с|със|без|за|от|до|на|в|във|по|при|през|след|преди|между|около|не|ни|нито|или|дори|само|много|също|аз|вие|ти|ни|ми|е|са|съм|сме|ще|се|да|моят?|нашият?|нашата|всичко|нещо|нищо|един|една|едно|две|три|четири|пет|така|но|исках|бих|може|понеделник|вторник|сряда|четвъртък|петък|събота|неделя) `)
)
