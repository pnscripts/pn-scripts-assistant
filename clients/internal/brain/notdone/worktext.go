package notdone

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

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

	// What needs a text of some length to be asked for.
	needsMore = re(` (?:summari[sz]e|summary|sum up|explain|what (?:does|do|is|are)|who|обобщи|обобщете|обобщение|обясни|преразкажи|какво) `)

	talkItself = re(` (?:conversations?|chat|thread|title|name|heading|rename|forget|име|името|чат|чата|разговор[а-я]*|заглавие[а-я]*|преименувай|забрави) `)

	onlyGreets = regexp.MustCompile(`(?i)^\s*(?:hi|hello|hey|good (?:morning|afternoon|evening|day)|здравей|здравейте|здрасти|привет|добро утро|добър ден|добър вечер)(?:[ ,]+(?:there|assistant|again|отново|асистент|асистенте))?\s*[,.!]*\s*$`)
	leadsIn    = regexp.MustCompile(`(?i)^(?:(?:one|a|an|another|next|new|quick|small|little|last|една|още|нова|следваща|бърза|малка|последна) ){0,3}(?:task|request|favou?r|job|thing|question|задача|молба|услуга|работа|въпрос)\s*:\s+`)

	aPlace = regexp.MustCompile(`(?i)^["'“„(<]*(?:~?/[^ ]|\.{1,2}/|[a-z]:\\|https?://|www\.|[^ @]+\.(?:txt|md|docx?|xlsx?|pdf|csv|pptx?|od[tsp]|html?|json|png|jpe?g|rtf|eml|py|js|go|com|net|org|io|bg|eu)["'”“)>,.;:!?]*$)`)
)
