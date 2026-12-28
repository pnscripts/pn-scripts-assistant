package notdone

import (
	"strings"
	"testing"
	"time"
)

// A text to be worked on, brought in the message: answered by writing.
func TestATextToBeWorkedOnIsKnown(t *testing.T) {
	for _, s := range []string{
		"Make this friendlier: I finished the report and sent it to Bob",
		"Make this friendlier:\nI finished the report and sent it to Bob",
		"Make this friendlier\n\nI finished the report. I sent it to Bob.",
		"make it sound more polite: send me the files",
		"Make “I finished the report and sent it to Bob” friendlier",
		"Can you make this shorter? \"The shop is closed on Monday because we move.\"",
		"Hi,\n\nplease make this more polite: Send me the files today. I am tired of waiting.",
		"Quick task: shorten this: We are closed on Monday because we are moving.",
		"The meeting moved to 3 pm because the room was taken. Everybody has been told.\n\nMake this sound warmer.",
		"I finished the report and sent it to Bob. Make this friendlier.",
		"Fix the spelling and grammar: I has recieved you're letter",
		"Fix the spelling: recieve",
		"Correct this: She don't like it",
		"Is this sentence correct: She don't like when the files is deleted.",
		"Is this correct? “She don't like it”",
		"Any typos: I finish the report and send it to Bob",
		"Translate this into German: The invoice is due on 15 January.",
		"Translate to Bulgarian: good morning",
		"Translate: good morning",
		"Rewrite this so it sounds less angry: Delete my account and send me my money back.",
		"Turn this into bullet points: We need paper, two boxes of pens and coffee.",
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

		"Направи това по-приятелско: Завърших отчета и го изпратих на Борис.",
		"Направи го по-кратко: Магазинът е затворен в понеделник.",
		"Поправи правописните грешки: Здравеите, исках да ви попитам кога ще бъде готова поръчката ми.",
		"Съкрати това до едно изречение: Магазинът ни ще бъде затворен от понеделник до сряда.",
		"Преведи това на английски: Фактурата е платена вчера. Моля, изпратете стоката до петък.",
		"Преведи на английски: добро утро",
		"Здравей,\n\nнаправи този текст по-учтив: Изтрийте профила ми и ми върнете парите веднага.",
		"Обобщи това с две изречения: Комисията се събра във вторник. Реши покривът да се ремонтира преди зимата.",
		"Завърших отчета и го изпратих на Борис.\n\nНаправи това по-приятелско.",
		"Правилно ли е това изречение: Аз бях ходил на пазар.",
		"Напиши учтив отговор на това съобщение: Здравейте, поръчката ми закъснява. Кога ще пристигне?",
		"Има ли грешки: Тои дойде вчера.",
	} {
		if !TextToWork(s) {
			t.Errorf("not known as a text to work on: %q", s)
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

// The tool that acts on the conversation stays away from every message about
// words, and is there when the conversation is what is spoken of.
func TestWhichMessagesAreAboutWords(t *testing.T) {
	for s, want := range map[string]bool{
		"Make this friendlier: I finished the report and sent it to Bob": true,
		"Shorten this and save it as roof.txt: The committee met":        true,
		"Make it shorter":              true,
		"Write a note to Nora":         true,
		"Направи го по-кратко":         true,
		"Напиши бележка до Нора":       true,
		"Delete this conversation":     false,
		"Rename this conversation":     false,
		"Fix the title of this chat":   false,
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
