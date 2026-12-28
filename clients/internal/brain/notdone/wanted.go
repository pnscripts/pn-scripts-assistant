package notdone

import (
	"regexp"
	"strings"
)

/*
 * Whether a deed was asked for.
 *
 * "I've sent the report to Bob" is a claim after "send it to Bob", and a
 * sentence of the person's own after "make this friendlier". Which texts are
 * to be left alone is a list without an end; what asks for a deed is a short
 * one. So a claim is read only where the deed was asked for, now or by asking
 * whether it is done, and a text to be worked on is no such request, whatever
 * stands in it. When in doubt, nothing is said.
 */

// asking is what else asks for a deed: whether it was done, and a request
// that does not open with its verb. See anew and orders for the rest.
var asking = map[Kind]*regexp.Regexp{
	Sent: re(` (?:did|have|has) (?:you|it|that|(?:the|my) [^ ]+) (?:already |just |really |actually |been |get )*(?:send|sent|e-?mail|e-?mailed|mail|mailed|forward|forwarded|reply|replied|notify|notified|write|written|wrote) |` +
		` (?:is|was) (?:it|that|(?:the|my) [^ ]+) (?:already |really )*sent |` +
		` (?:need|want|like|have) (?:[^ ,;]+ ){1,4}?(?:sent|emailed|forwarded) | (?:need|want|like) (?:you )?to (?:send|e-?mail|forward|write to) |` +
		`(?: ,| so| please) (?:please )?(?:send|e-?mail|forward|notify|inform|invite|let [^ ]+(?: [^ ]+)? know|tell [^ ]+) |` +
		` (?:and|then) (?:then )?(?:invite|notify|inform|reply to|let [^ ]+(?: [^ ]+)? know|tell [^ ]+) |` +
		kindlyEN + `(?:invite|reply|respond|answer|contact|ask [^ ]+(?: [^ ]+)? (?:if|whether|to|for|about|when)|thank|remind (?:[^m ]|m[^e ])[^ ]*) |` +
		` (?:изпрати|изпратихте|прати|пратихте|отговори|писа|уведоми) ли | (?:изпратен|пратен)[оа]? ли |` +
		` да (?:(?:го|я|ги|му|ѝ|им) )*(?:изпратиш|изпратите|пратиш|пратите|препратиш|препратите|пишеш|пишете|отговориш|отговорите|уведомиш|уведомите|поканиш|поканите|кажеш на|кажете на) |` +
		`(?: ,| и| после) (?:(?:го|я|ги|му|ѝ|им) )?(?:изпрати|прати|препрати|уведоми|съобщи|покани|кажи на|пиши на) |` +
		kindlyBG + `(?:покани|поканете|отговори|отговорете|благодари|попитай|питай|изпратиш) `),
	Deleted: re(` (?:did|have|has) (?:you|it|(?:the|my) [^ ]+) (?:already |really |been )*(?:deleted?|removed?|erased?|emptied|empty) | (?:is|are|was|were) (?:it|they|(?:the|my) [^ ]+) (?:already |really )*(?:deleted|removed|gone) |` +
		` (?:изтри|изтрихте|премахна|махна) ли | (?:изтрит|премахнат)[аои]? ли | да (?:(?:го|я|ги) )?(?:изтриеш|изтриете|премахнеш|премахнете|махнеш) |` +
		`(?: ,| so| please) (?:please )?(?:delete|remove|erase) | , (?:изтрий|премахни|махни) |` + kindlyEN + `(?:clean|wipe|free up) `),
	Paid: re(` (?:did|have|has) (?:you|it|(?:the|my) [^ ]+) (?:already |really |been )*(?:pay|paid|buy|bought|settled?) | (?:is|was) (?:it|(?:the|my) [^ ]+) (?:already |really )*(?:paid|settled) |` +
		kindlyEN + `(?:send|wire|give|order) [^;]*?` + money + `|` + kindlyBG + `(?:изпрати|изпратете|прати|пратете|прехвърли|поръчай) [^;]*?` + money + `|` +
		` (?:плати|платихте|купи|преведе) ли | платен[аои]? ли | да (?:(?:го|я|ги) )?(?:платиш|платите|купиш|купите|преведеш|преведете) |` +
		`(?: ,| so| please) (?:please )?(?:pay|buy) | , (?:плати|купи) `),
	Saved: re(` (?:did|have|has) (?:you|it|(?:the|my) [^ ]+) (?:already |really |been )*(?:saved?|exported?|written|wrote|created?) | (?:is|was) (?:it|(?:the|my) [^ ]+) (?:already |really )*saved |` +
		` (?:запази|запазихте|записа|създаде) ли | (?:запазен|записан)[аои]? ли | да (?:(?:го|я|ги) )?(?:запазиш|запазите|запишеш|запишете|създадеш|създадете) |` +
		`(?: ,| so| please) (?:please )?(?:save|export) | , (?:запази|запиши) | (?:in|into|to|as) an? (?:new )?(?:[^ ]+ )?(?:file|document|pdf|spreadsheet) | (?:във?|като) (?:нов )?(?:[^ ]+ )?(?:файл|документ|pdf) `),
}

var (
	// reworked is a text to be worked on: how it should read, or whether it
	// is right.
	reworked = re(`^ (?:are there )?any (?:typos|mistakes|errors) |` + kindlyEN + `(?:improve|enhance|refine|edit|correct|fix|proofread|polish|shorten|expand|lengthen|simplify|tidy|reword|rephrase|rewrite|paraphrase|translate|summari[sz]e|` +
		`make (?:it|this|that|these|them|my [^ ]+|the (?:text|tone|letter|e-?mail|message|sentence|note)) (?:[^ ]+ ){0,3}?(?:[a-z]+er|better|more|less|sound|look|read|polite|formal|informal|friendly|clear|short|simple|professional|nice|warm)|` +
		`check (?:(?:my|the|this|that|it|for) )*(?:spelling|grammar|text|typos?|wording|punctuation|sentences?|commas|mistakes|errors|this|it)|` +
		`(?:change|turn|convert) (?:it|this|that|these|my [^ ]+|the [^ ]+) (?:in)?to|use (?:the )?(?:past|present|future|simpler|shorter|plain|formal|fewer|more|less)|add an? (?:greeting|closing|sign-?off|line|sentence)|` +
		`(?:write|say|do|try) (?:it|this|that|them|the (?:text|letter|e-?mail|message|note)) (?:again )?(?:, )?(?:a (?:bit|little) )?(?:much )?(?:[a-z]+er|more|less|in (?:one|two|fewer|other|simple))) |` +
		` (?:is|does|do) (?:it|this|that|my [^ ]+) (?:text |sentence |sound |read |look )*(?:correct|right|ok|okay|fine|good|polite|clear|formal) |` +
		kindlyBG + `(?:подобри|редактирай|коригирай|поправи|оправи|преработи|съкрати|скъси|удължи|опрости|преведи|преведете|перифразирай|преразкажи|обобщи|превърни|преобразувай|` +
		`провери (?:(?:ми|го|я|за) )*(?:правописа|граматиката|текста|това|пунктуацията|запетаите|грешки)) |` +
		kindlyBG + `(?:напиши|направи|кажи|опитай|пробвай|нека) (?:[^ ]+ ){0,4}?(?:, )?(?:малко )?по-[а-я]+ | (?:правилно|вярно|добре) ли е `)

	// "Try again" asks for what was asked before, "try again, warmer" for a
	// text; so does "now for a younger audience", but not "and to Bob".
	tryAgain = re(kindlyEN + `(?:try|retry) .*?(?: (?:but|in)|(?: tone| style| words)| ,(?: a (?:bit|little)| much)? (?:more|less|[a-z]+er|in|with)) |` +
		kindlyBG + `(?:опитай|опитайте|пробвай|пробвайте) .*?(?: но| по-[а-я]+| тон| стил| думи) `)
	andTo    = re(`^ (?:and|now|и|а|сега) (?:to|for|на|до|за) `)
	noPerson = re(`^ (?:and|now|и|а|сега) (?:to|for|на|до|за) (?:an? |the |[^ ]*(?:english|german|french|spanish|bulgarian|audience|tone|[а-я]ски) )`)

	// The deed itself, told of the text that was worked on: "then send it".
	thenToo = map[Kind]*regexp.Regexp{
		Sent:    re(kindlyEN + `(?:after that )?(?:send|e-?mail|forward) (?:it|this|them|that) |` + kindlyBG + `(?:(?:го|я|ги|им|му|ѝ) (?:го |я |ги )?(?:изпрати|прати|препрати)|(?:изпрати|прати|препрати) (?:го|я|ги|им|му|ѝ|това)) `),
		Deleted: re(kindlyEN + `(?:delete|remove|erase) (?:it|this|them|that|the (?:file|old)) |` + kindlyBG + `(?:изтрий|премахни) (?:го|я|ги|файла|това) `),
		Paid:    re(kindlyEN + `pay (?:it|this|them|that) |` + kindlyBG + `(?:плати|купи) (?:го|я|ги|това) `),
		Saved:   re(kindlyEN + `(?:save|export) (?:it|this|them|that) |` + kindlyBG + `(?:запази|запиши) (?:го|я|ги|това) `),
	}

	// Before "and send it" this tells that the person speaks of themselves.
	aboutMe = re(` (?:i|i'm|i've|i'll|we|we've|аз|ние) `)
)

/*
 * requests are the ways of asking that the lists above missed: politely ("would
 * you mind sending"), by an idiom ("drop Bob a line"), for one more ("same to
 * Bob"), and whether it went (review pass 7 of 2.0.9). A false claim after one
 * of them stood as it was.
 */
var requests = map[Kind]*regexp.Regexp{
	Sent: re(` would you mind (?:sending|e-?mailing|mailing|forwarding|writing to|notifying|informing|inviting|replying|letting [^ ]+(?: [^ ]+)? know|telling [^m ]) |` +
		kindlyEN + `(?:shoot|drop) (?:[^ ]+ ){1,3}?(?:an? )?(?:quick |short )?(?:e-?mail|mail|line|note|message) |` + kindlyEN + `(?:get|write) back to |` +
		kindlyEN + `share .*? with [^ ]+(?: [^ ]+)? by (?:e-?mail|mail) |` + kindlyEN + `use (?:my |the )?(?:e-?mail|mail) to |^ (?:an? )?(?:e-?mail|message) (?:to|for) |` +
		` did (?:it|that|they) (?:go out|get sent|leave) | did (?:the|my) (?:e-?mails?|mails?|messages?|letters?|reply|invitations?|offer|invoice)(?: to [^ ]+(?: [^ ]+)?)? (?:go|go out|get sent|leave|arrive) |` +
		` (?:би|бихте) ли (?:(?:го|я|ги|му|ѝ|им) )*(?:изпратил|пратил|препратил|писал|отговорил|уведомил|поканил|съобщил|казал)[аи]? |` +
		`^ (?:(?:здравей|здравейте|моля|сега|и) (?:, )?)*(?:искам|бих искал|бих искала|трябва|нужно е) да (?:(?:се|го|я|ги|му|ѝ|им) )*(?:изпратя|пратя|препратя|пиша|отговоря|уведомя|поканя|изпрати|прати|пише|уведоми) |` +
		kindlyBG + `нека [^ ]+(?: [^ ]+)? (?:знае|разбере) |^ (?:имейл|писмо|съобщение) (?:до|за) | (?:тръгна|замина|пристигна) ли (?:(?:вече) )?(?:писм|имейл|съобщени|отговор|покан|оферт|фактур)[а-я]* `),
	Deleted: re(` would you mind (?:deleting|removing|erasing|emptying) |` + kindlyEN + `(?:throw|chuck) (?:[^ ]+ ){1,4}?(?:away|out|in the (?:bin|trash)) | (?:is|are|was|were) (?:[^ ]+\.[a-z0-9]{2,4}|(?:the|my) (?:[^ ]+ )?(?:files?|folders?)) (?:already |really )*(?:deleted|removed|gone) |` +
		` (?:би|бихте) ли (?:(?:го|я|ги) )?(?:изтрил|премахнал|махнал)[аи]? |` + kindlyBG + `(?:хвърли|хвърлете|премести|преместете) (?:[^ ]+ ){1,4}?в кошчето | трябва да (?:се )?(?:изтрие|изтрият|премахне) `),
	Paid: re(` would you mind (?:paying|buying|settling|transferring) |` + kindlyEN + `(?:take care of|deal with|handle) (?:[^ ]+ ){0,4}?(?:invoice|bill|payment|rent) |` +
		` (?:би|бихте) ли (?:(?:го|я|ги) )?(?:платил|купил|превел)[аи]? | трябва да (?:се )?(?:плати|платят|купи) `),
	Saved: re(` would you mind (?:saving|exporting|storing) |` + kindlyEN + `(?:store|keep|put|write|note|dump|log) (?:[^ ]+ ){1,5}?(?:as|in|into|to) (?:[^ ]*/)?[^ ]+\.[a-z][a-z0-9]{1,4} |` +
		` (?:би|бихте) ли (?:(?:го|я|ги) )?(?:запазил|записал|съхранил)[аи]? | трябва да (?:се )?(?:запази|запише|съхрани) `),
}

var (
	// onceMore is one more of the same to somebody else. A language or a tone
	// is nobody: that asks for words again (see noPerson).
	onceMore = re(`^ (?:(?:and|now|then|ok|please|yes|и|а|сега|после|да|добре) (?:, )?)*(?:(?:do )?the same|same|one|one more|another|another one|същото|едно|още едно) (?:thing |again |also )?(?:to|for|на|до|за) |` +
		`^ (?:and |и )?(?:to |for |на |до |за )?[^ ]+ (?:too|as well|също) (?:[.!] )?$|^ (?:and |и )?също (?:и )?(?:на|до) `)
	nobody = re(` (?:me|that|this|it|these|those|them|you|мен|това|този|тази|него|english|german|french|spanish|bulgarian|italian|[а-я]ски|title|end|ending|text|children|kids|audience) `)

	// consents is a yes and nothing else: what it is to is said above it.
	consents = re(`^ (?:(?:[,.!] )?(?:yes|yep|yeah|sure|ok|okay|please|do it|do that|do so|go ahead|go on|go for it|of course|again|once more|one more time|thanks|now|just|да|добре|ок|давай|давайте|моля|разбира се|направи го|направете го|пак|отново|още веднъж|хайде|става|благодаря) )+(?:[,.!] )*$`)

	onlyThanks = re(`^ (?:(?:[,.!] )?(?:ok|okay|thanks|please|добре|ок|благодаря) )*(?:[,.!] )?(?:thanks|благодаря) (?:[,.!] )*$`)
	onceAgain  = re(` (?:again|once more|one more time|пак|отново|още веднъж) `)

	// proposes is an answer that offers or asks; todo is the deed in it that
	// is not done yet.
	proposes = re(` (?:i can|i could|i'll|i will|i'm ready to|ready to|want me|like me|shall i|should i|let me|мога|готов съм|готова съм|искате ли|искаш ли|желаете ли|желаеш ли|да (?:го|я|ги)) `)
	todo     = map[Kind]*regexp.Regexp{
		Sent:    re(` (?:send|sending|e-?mail (?:it|him|her|them|this|that|[^ ]+ )|forward|reply to|notify|изпратя|пратя|препратя|изпращам|изпращане|уведомя) `),
		Deleted: re(` (?:delete|deleting|remove|removing|erase|empty|изтрия|изтривам|изтриване|премахна) `),
		Paid:    re(` (?:pay|paying|buy|transfer|платя|плащам|плащане|купя|преведа) `),
		Saved:   re(` (?:save|saving|export|store|запазя|запазвам|запиша|съхраня) `),
	}
)

/*
 * agreed is a message that says only yes, or again, to a deed: the one offered
 * in the answer above it, or asked for before that. Where nothing is known of
 * what stood above, it is taken for a yes to the deed.
 */
func (t Turn) agreed(k Kind) bool {
	p := plain(t.Asked)
	if !consents.MatchString(p) || onlyThanks.MatchString(p) {
		return false
	}

	return t.Above == "" && t.AboveAsked == "" || t.offered(k) || t.AboveAsked != "" && wanted(k, t.AboveAsked)
}

// another is such a message where the same was done before: a yes to one more
// that was offered, or "again". An "ok" after it went asks for none.
func (t Turn) another(k Kind) bool {
	return t.agreed(k) && (t.offered(k) || onceAgain.MatchString(plain(t.Asked)))
}

// offered is a deed that the answer above offers, or asks about.
func (t Turn) offered(k Kind) bool {
	for _, s := range sentences(unquoted(t.Above)) {
		if p := plain(s); todo[k].MatchString(p) && (strings.HasSuffix(p, " ? ") || proposes.MatchString(p)) {
			return true
		}
	}

	return false
}

// wanted is a message that asks for a deed of a kind, or whether it was done.
func wanted(k Kind, asked string) bool {
	list := sentences(head(asked))
	texts := false

	for _, s := range list {
		p := plain(s)
		texts = texts || reworked.MatchString(p) && !(k == Paid && matches(p, orderly[Paid]))
	}

	first := true

	for _, s := range list {
		p := plain(s)

		if texts {
			work := reworked.MatchString(p)
			first = first && !work

			// "Send Mira a mail. Make it friendly." asks for both.
			if first && anewIs[k].MatchString(p) || thenToo[k].MatchString(p) || work && andThen(k, p) {
				return true
			}

			continue
		}

		if tryAgain.MatchString(p) || andTo.MatchString(p) && noPerson.MatchString(p) {
			continue
		}

		if anew(k, s) || asking[k].MatchString(p) || requests[k].MatchString(p) ||
			k == Sent && onceMore.MatchString(p) && !nobody.MatchString(p) {
			return true
		}
	}

	return false
}

// andThen is "shorten this and send it to Bob", and not "shorten this I
// finished it and send it to Bob".
func andThen(k Kind, p string) bool {
	for _, r := range orderly[k] {
		if at := r.FindStringIndex(p); at != nil && !aboutMe.MatchString(p[:at[0]+1]) && strings.TrimSpace(p[:at[0]]) != "" {
			return true
		}
	}

	return false
}
