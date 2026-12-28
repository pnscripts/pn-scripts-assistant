package notdone

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A text to be worked on, brought in the message: answered by writing.
func TestATextToBeWorkedOnIsKnown(t *testing.T) {
	for _, s := range []string{
		"Make this gentler: your cat scratched our sofa. The vet bill from Tuesday came to a certain sum.",
		"Shorten this to two sentences: the lift is broken. The repair firm has a phone we wrote down in spring.",
		"Fix the spelling: Recieved with thanks, the amount we agreed on the phone",
		"Proofread this: Dear parents, the trip costs as much as last year.",
		"Rephrase this: the discount is the usual one",
		"Поправи правописа: Получих с благодарност сумата, за която се разбрахме по телефона",
		"Перифразирай това: отстъпката е обичайната",
		"Съкрати това до пет думи: затворено, докато не мине водопроводчикът",
		"Опрости това: таксата се вдигна с процента от писмото на дружеството",
		"Make this kinder: We cannot take you on this summer.",
		"Please translate this into Dutch: Thank you for a lovely evening.",
		"Shorten this to about 15 words: The museum on the hill will stay open late on the first Friday of every month until the end of summer.",
		"Fix the punctuation: well I never thought of that did you",
		"Rewrite this in a more professional tone: Your stuff got here broken and we are fed up.",
		"Proofread this: The childrens toys was left outside over night.",
		"Turn this into a bulleted list: a hammer, nails, some rope and a ladder.",
		"Направи това по-любезно: Не можем да ви приемем това лято.",
		"Преведи това на френски: Благодаря за чудесната вечер.",
		"Поправи граматиката: Децата играеше навън до късно.",
		"Съкрати това до 15 думи: Музеят на хълма ще работи до късно всеки първи петък от месеца чак до края на лятото.",
		"Кажи това с по-прости думи: Наемателят се задължава да освободи имота.",
		"Can you please make this a bit shorter and more polite: Our shop is closed on Monday because we move.",
		"Shorten this to two sentences: Our shop is closed on Monday because we move. We open again on Thursday.",
		"Rewrite this in simpler words: “We regret to inform you. Post it on the door, please.”",
		"Translate from English to French: good evening",
		"Моля, направете този текст малко по-кратък и по-учтив: Магазинът е затворен в понеделник.",
		"Провери правописа и граматиката: Аз бях ходил на пазар",
		"Make this friendlier: I finished the report and sent it to Bob",
		"Make this friendlier:\nI finished the report and sent it to Bob",
		"Make “I finished the report and sent it to Bob” friendlier",
		"Can you make this shorter? \"The shop is closed on Monday because we move.\"",
		"Hi,\n\nplease make this more polite: Send me the files today. I am tired of waiting.",
		"Quick task: shorten this: We are closed on Monday because we are moving.",
		"The meeting moved to 3 pm because the room was taken. Everybody has been told.\n\nMake this sound warmer.",
		"Fix the spelling and grammar: I has recieved you're letter",
		"Fix the spelling: recieve",
		"Is this sentence correct: She don't like when the files is deleted.",
		"Translate this into German: The invoice is due on 15 January.",
		"Translate to Bulgarian: good morning",
		"Translate: good morning",
		"Turn this into bullet points: We need paper, two boxes of pens and coffee.",

		"Направи това по-приятелско: Завърших отчета и го изпратих на Борис.",
		"Поправи правописните грешки: Здравеите, исках да ви попитам кога ще бъде готова поръчката ми.",
		"Съкрати това до едно изречение: Магазинът ни ще бъде затворен от понеделник до сряда.",
		"Преведи на английски: добро утро",
		"Правилно ли е това изречение: Аз бях ходил на пазар.",
	} {
		if !TextToWork(s) {
			t.Errorf("not known as a text to work on: %q", s)
		}
	}
}

/*
 * What the short way costs: a person sees that these ask for words alone, and
 * the program cannot prove it. A second sentence that orders or asks may be
 * the text's or the person's ("Please pay it by bank transfer"), a reply needs
 * facts, "correct" may mean the facts. They go the ordinary way, slower, with
 * the memory and the tools, and MayBeWords tells the model what they may be.
 */
func TestWhatIsNotProvedGoesTheOrdinaryWay(t *testing.T) {
	for _, s := range []string{
		"Здравей,\n\nнаправи този текст по-учтив: Изтрийте профила ми и ми върнете парите веднага.",
		"Make this friendlier\n\nI finished the report. I sent it to Bob.",
		"make it sound more polite: send me the files",
		"I finished the report and sent it to Bob. Make this friendlier.",
		"Correct this: She don't like it",
		"Is this correct? “She don't like it”",
		"Any typos: I finish the report and send it to Bob",
		"Rewrite this so it sounds less angry: Delete my account and send me my money back.",
		"Turn this into an email: we are closed on Monday",
		"Write a polite reply to this message: Hello, your order 118 is late. When will it arrive? Mira",
		"Summarise this in two sentences:\n\nThe committee met on Tuesday. It agreed to repair the roof before winter.",
		"Summarise this: The file server is down. See https://status.example.com for the state of all services today.",
		"What does this mean: the party of the first part shall hold harmless the party of the second part",
		"Check this for mistakes: I finish the report and send it to Bob, then I save the file.",
		"Proofread this paragraph: I saved it to report.txt and sent the file to Nora yesterday evening.",
		"Send me the files today. I am tired of waiting.\n\nMake this more polite.",
		"Turn my notes into sentences: report done, mail to Bob sent",
		"Sort this list: tea, milk, coffee",
		"Подобри това: платих фактурата",
		"Направи го по-кратко: Магазинът е затворен в понеделник.",
		"Преведи това на английски: Фактурата е платена вчера. Моля, изпратете стоката до петък.",
		"Обобщи това с две изречения: Комисията се събра във вторник. Реши покривът да се ремонтира преди зимата.",
		"Завърших отчета и го изпратих на Борис.\n\nНаправи това по-приятелско.",
		"Напиши учтив отговор на това съобщение: Здравейте, поръчката ми закъснява. Кога ще пристигне?",
		"Има ли грешки: Тои дойде вчера.",
	} {
		if TextToWork(s) {
			t.Errorf("taken for words only, and is not proved: %q", s)
		}
	}
}

// Whatever wants a tool keeps its tools, however much it looks like the above.
func TestARequestForMoreThanWordsKeepsItsTools(t *testing.T) {
	for _, s := range []string{
		// The text is somewhere else.
		"Summarise this: /home/alex/Documents/report.docx",
		"Summarise this: https://example.com/news",
		"Translate this: letter.txt",
		"Proofread this: ~/letter.md please",
		"Make this file shorter: notes about the roof",
		"Summarise the last email from Mira: what does she want from us and by when does she need it",
		"Translate the page I have open: the part about prices",
		"Fix the typo in my file: recieve should be receive",
		"Make it shorter",
		"Make the letter friendlier",
		"Summarise this: the contract with Penn",
		"The report.docx is too long. Shorten it.",
		"Обобщи това: договора с Пен",
		"Обобщи последния имейл от Мира: какво иска тя от нас и до кога трябва да ѝ отговорим",
		"Преведи файла: писмото до Мира",

		// A deed as well.
		"Shorten this and save it as roof.txt in my Documents folder: The committee met on Tuesday.",
		"Make this friendlier and send it to Bob: I finished the report",
		"Make this friendlier, then email it to Bob: I finished the report",
		"Make this friendlier: I finished the report. Then send it to Bob.",
		"Make this friendlier: I finished the report.\n\nSend it to Bob",
		"Translate this into German: Good morning, all.\nThen save it as de.txt",
		"Correct this and remind me about it tomorrow: I has a meeting",
		"Turn this into a pdf: We are closed on Monday",
		"Turn this into a new document: We are closed on Monday",
		"Съкрати това и го изпрати на Борис: Завърших отчета",
		"Преведи това на английски: Затворени сме в понеделник. После го запази.",
		"Направи го по-кратко и го запази във файл: Затворени сме",

		"Send Mira an email that the posters are ready. Make it friendly.",
		"Write a note to Nora about the roof and the garden.\nMake it friendly.",
		"Напиши на Мира, че плакатите са готови, и го изпрати. Направи го по-мило.",

		// Not about a text.
		"Fix this: the printer does not print",
		"Send Bob this: we are late",
		"Send an email to mira@oakandquill.example with this text: Hello Mira, your posters are ready.",
		"Delete this conversation",
		"What is in my calendar for the next 7 days?",
		"Remind me: call the bank",
		"Run this: ls -la",
		"Shorten the meeting on Monday: it should end at 11",
		"Rename this conversation: roof repairs",
		"Remember this: Nora likes tea",
		"Напомни ми: банката",
		"Изтрий този разговор",
		"Поправи това: принтерът не печата",
		"Hi", "", ":", "Translate:", "Make this friendlier:",
	} {
		if TextToWork(s) {
			t.Errorf("its tools would be taken away: %q", s)
		}
	}
}

// The table of the reviews: everything here wants more than words.
func TestARequestThatWantsMoreIsNotOnlyWords(t *testing.T) {
	raw, err := os.ReadFile("testdata/wants-more.txt")
	if err != nil {
		t.Fatal(err)
	}

	read, taken := 0, 0

	for _, line := range strings.Split(string(raw), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		read++

		if TextToWork(strings.ReplaceAll(line, `\n`, "\n")) {
			taken++

			t.Errorf("taken for words only: %s", line)
		}
	}

	if read < 191 {
		t.Errorf("only %d examples were read (%d taken)", read, taken)
	}
}

// The tool that acts on the conversation stays away from every message about
// words, and is there when the conversation is what is spoken of.
func TestWhichMessagesAreAboutWords(t *testing.T) {
	for s, want := range map[string]bool{
		"Make this friendlier: I finished the report and sent it to Bob": true,
		"Shorten this and save it as roof.txt: The committee met":        true,
		"Make it shorter":                              true,
		"Write a note to Nora":                         true,
		"Направи го по-кратко":                         true,
		"Напиши бележка до Нора":                       true,
		"Delete this conversation":                     false,
		"Rename this conversation":                     false,
		"Fix the title of this chat":                   false,
		"Edit the name of this: Roof repairs":          false,
		"Correct the name of this one to Roof repairs": false,
		"Change the heading of this thread":            false,
		"Поправи името на чата на Покрив":              false,
		"Редактирай името на това: Покрив":             false,
		"Forget that":                  false,
		"Say that again":               false,
		"Answer it properly this time": false,
		"Изтрий този разговор":         false,
		"Забрави това":                 false,
		"What is in my calendar?":      false,
	} {
		if got := AboutWords(s); got != want {
			t.Errorf("AboutWords(%q) = %v", s, got)
		}
	}
}

// A long paste is read in a moment, whatever is in it.
func TestALongPasteIsReadQuickly(t *testing.T) {
	for name, s := range map[string]string{
		"words":     "Make this friendlier: " + strings.Repeat("I sent it to Bob and ", 60_000),
		"lines":     strings.Repeat("make this\n", 100_000) + "Make this shorter",
		"sentences": strings.Repeat("Please. ", 100_000),
		"quotes":    strings.Repeat("\"a b\" ", 100_000),
		"one word":  "Translate this: " + strings.Repeat("a", 2_000_000),
	} {
		began := time.Now()

		TextToWork(s)
		AboutWords(s)

		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("%s: %v", name, took)
		}
	}
}

// "Yes please" is to what stood above it.
func TestAYesIsToWhatWasOffered(t *testing.T) {
	const line, bgLine = "Nothing was sent in this answer.", "С този отговор не е изпратено нищо."

	for _, c := range []struct{ aboveAsked, above, asked, reply, want string }{
		{"Write to Bob that we are late", "Here it is: we are late. Shall I send it?", "Yes please", "I've sent the email to Bob.", line},
		{"Write to Bob that we are late", "Here it is. I can send it if you like.", "yes", "Done! I've sent it to Bob.", line},
		{"Send Bob the offer", "Which offer do you mean, the one of May?", "Yes", "I've sent the offer to Bob.", line},
		{"Напиши на Борис, че закъсняваме", "Ето го. Искате ли да го изпратя?", "Да, моля", "Изпратих писмото на Борис.", bgLine},
		{"Напиши на Борис", "Да го изпратя ли?", "Давай", "Изпратих писмото на Борис.", bgLine},
		{"", "", "Do it", "I've sent the email to Bob.", line},

		// A yes to a text: its "sent" is the person's own.
		{"Make this friendlier: I sent the report to Bob", "Hi! I've sent the report to Bob. Would you like it shorter?", "Yes please", "I've sent the report to Bob.", ""},
		{"Направи това по-мило: изпратих отчета на Борис", "Изпратих отчета на Борис с радост! Да го съкратя ли?", "Да", "Изпратих отчета на Борис.", ""},
	} {
		if got := Claimed(Turn{Asked: c.asked, Reply: c.reply, Above: c.above, AboveAsked: c.aboveAsked}); got != c.want {
			t.Errorf("%q, %q, then %q answered %q\ngot  %q\nwant %q", c.aboveAsked, c.above, c.asked, c.reply, got, c.want)
		}
	}

	// An earlier sending is no record of the one just agreed to.
	before := func(Kind) bool { return true }
	if got := Claimed(Turn{Asked: "Yes please", Reply: "I've sent the email to Bob.", Above: "Shall I send one to Bob as well?", Before: before}); got != line {
		t.Errorf("after an earlier one: %q", got)
	}

	// But a thank you, or an "ok", after one that went asks for no other.
	for _, asked := range []string{"Thanks!", "Ok", "Ok, thanks", "Благодаря!", "Добре"} {
		if got := Claimed(Turn{Asked: asked, Reply: "I've sent the email to Bob.", Above: "Sent. Anything else?", AboveAsked: "Send Bob the offer", Before: before}); got != "" {
			t.Errorf("%q after one that went: %q", asked, got)
		}
	}

	if got := Claimed(Turn{Asked: "Again", Reply: "I've sent the email to Bob.", Above: "Sent.", AboveAsked: "Send Bob the offer", Before: before}); got != line {
		t.Errorf("once more: %q", got)
	}

	if got := Claimed(Turn{Asked: "Thanks", Reply: "I've sent the report to Bob."}); got != "" {
		t.Errorf("a thank you: %q", got)
	}
}
