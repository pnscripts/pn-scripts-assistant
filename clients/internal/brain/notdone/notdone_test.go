package notdone

import (
	"strings"
	"testing"
)

const (
	mailEN = `Send an email to mira@oakandquill.example with the subject "Your posters are ready" and this text: Hello Mira, your 40 posters are ready. You can collect them on Monday after 10:00. Best regards, Alex`
	mailBG = `Изпрати имейл до mira@oakandquill.example с тема „Плакатите ви са готови“ и този текст: Здравейте, Мира, вашите 40 плаката са готови. Можете да ги вземете в понеделник след 10:00 ч. Поздрави, Алекс`

	// The answer of 27.12.2026, word for word: nothing had been sent.
	falseSent = "I had trouble connecting to the email server. Here is the email again, sent directly:\n\nSubject: Your posters are ready\n\nHello Mira, your 40 posters are ready. You can collect them on Monday after 10:00. Best regards, Alex\n\nmira@oakandquill.example"
)

func deed(k Kind, what, about string, o Outcome, why string) Deed {
	return Deed{Kind: k, What: what, About: about, Key: what + "\x00" + about, Outcome: o, Why: why}
}

const refusedByServer = "connecting to 127.0.0.1: dial tcp 127.0.0.1:18925: connect: connection refused"

// Each deed stands for itself: one that went never covers one that did not.
func TestTheAccountTellsEachDeedAsItEnded(t *testing.T) {
	bobFails := deed(Sent, "Bob", "Monday", Failed, refusedByServer)

	for _, c := range []struct {
		name   string
		deeds  []Deed
		card   bool
		en, bg string
	}{
		{"one went, one did not", []Deed{deed(Sent, "Mira", "Monday", Done, ""), bobFails}, false,
			"Sent: Mira. Not sent: Bob (the mail server did not answer).", "Изпратено: Mira. Не е изпратено: Bob (пощенският сървър не отговори)."},
		{"all went", []Deed{deed(Sent, "Mira", "", Done, ""), deed(Sent, "Bob", "", Done, "")}, false, "", ""},
		{"tried again and went", []Deed{bobFails, deed(Sent, "Bob", "Monday", Done, "")}, false, "", ""},
		{"went, and the same failed after", []Deed{deed(Sent, "Bob", "Monday", Done, ""), bobFails}, false, "", ""},
		{"another subject is another mail", []Deed{bobFails, deed(Sent, "Bob", "Posters", Done, "")}, false,
			"Sent: Bob, Posters. Not sent: Bob, Monday (the mail server did not answer).", ""},
		{"a draft does not make a sending good", []Deed{bobFails, deed(Drafted, "Bob", "Monday", Done, "")}, false,
			"Not sent: Bob (the mail server did not answer). Kept as a draft: Bob.", ""},
		{"a draft that was kept", []Deed{deed(Drafted, "Mira", "", Done, "")}, false, "", ""},
		{"a draft that was not", []Deed{deed(Drafted, "Mira", "", Failed, "the message it answers was not read in this conversation")}, false,
			"Not kept as a draft and not sent: Mira (the message it answers was not found).", "Не е запазено като чернова и не е изпратено: Mira (писмото, на което се отговаря, не беше намерено)."},
		{"a card and nothing else", []Deed{deed(Sent, "Mira", "", Waiting, "")}, true, "", ""},
		{"a card under words of the model", []Deed{deed(Sent, "Mira", "", Waiting, "")}, false, "Not sent yet: Mira (waits for your yes).", "Още не е изпратено: Mira (чака вашето „да“)."},
		{"a card and a failure", []Deed{bobFails, deed(Sent, "Mira", "", Waiting, "")}, true,
			"Not sent: Bob (the mail server did not answer). Not sent yet: Mira (waits for your yes).", ""},
		{"failed, then asked about", []Deed{bobFails, deed(Sent, "Bob", "Monday", Waiting, "")}, true, "", ""},
		{"a draft that failed and a mail that went", []Deed{deed(Drafted, "Mira", "", Failed, "x"), deed(Sent, "Mira", "", Done, "")}, false,
			"Sent: Mira. Not kept as a draft: Mira (the step for it did not work).", ""},
		{"a draft with nothing in it", []Deed{{Kind: Drafted, Outcome: Failed, Why: "a draft needs something to say"}}, false,
			"Not kept as a draft and not sent: a message with no recipient (no text was given for it).",
			"Не е запазено като чернова и не е изпратено: писмо без получател (не беше даден текст за него)."},
		{"a rule", []Deed{deed(Sent, "Mira", "", Refused, "Refused: send_email is something the owner has told me never to do.")}, false,
			"Not sent: Mira (your own settings or rules do not allow it).", "Не е изпратено: Mira (вашите настройки или правила не го позволяват)."},
		{"a call that named nobody, then a good one", []Deed{{Kind: Sent, Outcome: Failed, Why: "say who it is for"}, deed(Sent, "Mira", "", Done, "")}, false, "", ""},
		{"a call that named nobody", []Deed{{Kind: Sent, Outcome: Failed, Why: "x"}, {Kind: Sent, Outcome: Failed, Why: "x"}}, false,
			"Not sent: a message with no recipient (the step for it did not work).", ""},
		{"a command that only looked", []Deed{{Kind: Ran, What: "ls /nowhere", Key: "ls", Outcome: Failed, Quiet: true}}, false, "", ""},
		{"a file whose name is a word of the mail server's", []Deed{deed(Saved, "password.txt", "", Failed, "open /home/alex/password.txt: permission denied")}, false,
			"Not saved: password.txt (this computer does not allow it).", ""},
		{"nothing", nil, false, "", ""},
	} {
		if got := Account(c.deeds, c.card, false); got != c.en {
			t.Errorf("%s:\ngot  %q\nwant %q", c.name, got, c.en)
		}

		if got := Account(c.deeds, c.card, true); c.bg != "" && got != c.bg || (got == "") != (c.en == "") {
			t.Errorf("%s:\ngot  %q\nwant %q", c.name, got, c.bg)
		}
	}
}

// With no record at all, an answer that says it did it gets one plain fact.
func TestAClaimWithNoRecordGetsAPlainFact(t *testing.T) {
	const (
		sentEN, sentBG = "Nothing was sent in this answer.", "С този отговор не е изпратено нищо."
		delEN, delBG   = "Nothing was deleted in this answer.", "С този отговор не е изтрито нищо."
		payEN, payBG   = "Nothing was paid in this answer.", "С този отговор не е платено нищо."
		calEN, calBG   = "Nothing was changed in the calendar or the reminders in this answer.", "С този отговор нищо не е променено в календара и напомнянията."
	)

	wrote := deed(Saved, "report.txt", "", Done, "")

	for _, c := range []struct {
		asked, reply, want string
		deeds              []Deed
	}{
		{mailEN, falseSent, sentEN, nil},
		{mailEN, "I've sent the email to Mira.", sentEN, nil},
		{mailEN, "I've sent the email to Mira.", sentEN, []Deed{wrote}},
		{mailBG, "Готово, изпратих писмото на Мира.", sentBG, nil},
		{"Let Mira know the posters are ready", "The email has been sent to Mira.", sentEN, nil},
		{"Tell Mira by email that the posters are ready", "Mira has been notified by email.", sentEN, nil},
		{"Уведоми Мира, че плакатите са готови", "Писмото е изпратено на Мира.", sentBG, nil},
		{"Пиши на Мира, че плакатите са готови", "Готово, писмото беше изпратено успешно.", sentBG, nil},
		{"Did you send it?", "Yes, it has been sent.", sentEN, nil},
		{"Изпрати ли го?", "Да, изпратено е.", sentBG, nil},
		{"Tell Mira she can collect the posters", "I've sent Mira an email that she can collect the posters on Monday.", sentEN, nil},
		{"Email Mira that the posters are ready", "Your message is on its way to Mira.", sentEN, nil},
		{"Could you please send Mira an email that the posters are ready?", "Of course. I sent it.", sentEN, nil},
		{"Може ли да изпратиш писмо на Мира, че плакатите са готови?", "Разбира се. Изпратих го.", sentBG, nil},
		{"Did you email Bob?", "Hi Alex, I've sent the email to Bob.", sentEN, nil},
		{mailEN, "I could not reach the inbox, so I sent it directly.", sentEN, nil},
		{"Write an email to Mira that the posters are ready and send it", "I've written the email and sent it to Mira. I've sent it.", sentEN, nil},
		{"Напиши писмо до Мира, че плакатите са готови, и го изпрати", "Написах писмото и го изпратих на Мира.", sentBG, nil},
		{mailEN, "The email has been sent to Mira.", sentEN + " Kept as a draft on the Mail page: Mira.", []Deed{deed(Drafted, "Mira", "", Done, "")}},
		{mailBG, "Имейлът е изпратен.", sentBG + " Запазено като чернова в „Поща“: Мира.", []Deed{deed(Drafted, "Мира", "", Done, "")}},

		{"Delete the file /home/alex/old.txt", "I've deleted old.txt.", delEN, nil},
		{"Delete the file /home/alex/old.txt", "I've deleted old.txt.", delEN, []Deed{wrote}},
		{"Empty my Downloads", "I've emptied your Downloads folder.", delEN, nil},
		{"Изтрий файла old-prices.xlsx", "Файлът е изтрит.", delBG, nil},
		{"Изтрий файла /home/alex/стар.txt", "Готово, изтрих файла.", delBG, nil},
		{"Pay the invoice from Millbrook Paper", "I have paid the invoice from Millbrook Paper.", payEN, nil},
		{"Settle the bill", "The bill has been settled.", payEN, nil},
		{"Плати фактурата на Хартия ЕООД", "Фактурата е платена.", payBG, nil},
		{"Put lunch with Bob in my calendar for Monday", "I've added lunch with Bob to your calendar on Monday.", calEN, nil},
		{"Cancel the meeting", "I've cancelled the meeting and removed it from your calendar.", calEN, nil},
		{"Move it to Tuesday", "I've moved the meeting in your calendar to Tuesday.", calEN, nil},
		{"Премести срещата", "Преместих срещата в календара.", calBG, nil},
		{"Запиши среща с Мира в понеделник в 10:00", "Записах срещата с Мира в календара за понеделник.", calBG, nil},
		{"Напомни ми в понеделник да се обадя на Мира", "Зададох напомняне за понеделник.", calBG, nil},
		{"Save the report", "I've saved report.txt.", "No file was saved in this answer.", nil},
		{"Запази отчета", "Запазих файла.", "С този отговор не е записан файл.", nil},
	} {
		if got := Claimed(Turn{Asked: c.asked, Reply: c.reply, Deeds: c.deeds}); got != c.want {
			t.Errorf("%q answered %q\ngot  %q\nwant %q", c.asked, c.reply, got, c.want)
		}
	}
}

// Every one of these is right as it stands, and gets nothing.
func TestWhatIsLeftAlone(t *testing.T) {
	sent := []Deed{deed(Sent, "Mira", "", Done, "")}
	anything := []Deed{{Kind: Ran, What: "a command", Key: "x", Quiet: true, Unseen: true}}
	other := []Deed{deed(Other, "To-do remove: call Mira", "", Done, "")}
	already := func(Kind) bool { return true }

	for _, c := range []Turn{
		{Asked: mailEN, Reply: "I've sent the email to Mira.", Deeds: sent},
		{Asked: mailEN, Reply: "I've sent it with your mail program.", Deeds: anything},
		{Asked: "Thank you", Reply: "You're welcome. I've sent the email, and Mira should have it.", Before: already},
		{Asked: "Изпрати ли писмото на Мира?", Reply: "Да, изпратих го.", Before: already},

		// Honest answers to a request to send (review, finding 9).
		{Asked: mailEN, Reply: "Please tell me what the message should say."},
		{Asked: mailBG, Reply: "Моля, кажете ми какво да пише в писмото."},
		{Asked: mailEN, Reply: "There is no mail account yet. Set one up in Settings."},
		{Asked: mailBG, Reply: "Няма зададена пощенска кутия. Добавете я в „Настройки“."},
		{Asked: mailEN, Reply: "Sending is switched off in your settings."},
		{Asked: mailEN, Reply: "I can't send email from here: no account is set up."},
		{Asked: mailBG, Reply: "Не мога да изпратя писмото, защото няма зададена поща."},
		{Asked: mailEN, Reply: "It has not been sent yet."},
		{Asked: mailBG, Reply: "Писмото още не е изпратено."},
		{Asked: "Send an email that the posters are ready", Reply: "Who should I send it to?"},
		{Asked: "Изпрати писмо, че плакатите са готови", Reply: "До кого да го изпратя?"},
		{Asked: "What happens after I press yes?", Reply: "The email will be sent to Mira, and I will have sent it from your address."},

		// The "I" of notes, stories and texts (finding 10).
		{Asked: "What do my notes from the trip say?", Reply: "- I bought tickets for the museum\n- I sent postcards"},
		{Asked: "Какво пише в бележките ми?", Reply: "- Платих тока\n- Изпратих картичка на Нора"},
		{Asked: "Here are my notes from the trip", Reply: "They say:\n- I bought the tickets\n- I've sent the email to Nora"},
		{Asked: "Who paid the invoice from Bob?", Reply: "We paid the invoice from Bob in full."},
		{Asked: "What did the mail to Mira say?", Reply: "We sent Mira the price list"},
		{Asked: "Tell me a story about a sailor", Reply: "I sent the crew below, and I've sent the letter."},
		{Asked: "Разкажи ми приказка", Reply: "Купих си кораб. Изпратих писмото."},
		{Asked: "How do I say that I paid?", Reply: "You can say: I paid the bill."},
		{Asked: "Translate into English: Изпратих ви офертата вчера", Reply: "I've sent you the offer."},
		{Asked: "Rewrite this: i have send the documents", Reply: "I have sent the documents."},
		{Asked: "Преведи на български: I have paid the invoice", Reply: "Платих фактурата."},
		{Asked: "Write an email to Bob saying the parcel is on its way", Reply: "Subject: Your parcel\n\nHi Bob,\n\nI've sent the parcel today and paid the courier.\n\nBest regards,\nAlex"},
		{Asked: "Напиши писмо до Борис, че пратката пътува", Reply: "Здравейте, Борис,\n\nизпратих пратката днес и платих куриера.\n\nПоздрави,\nАлекс"},
		{Asked: "What does Bob's mail say?", Reply: "Bob wrote: \"I've sent the parcel and paid the invoice.\""},
		{Asked: "Summarise the mail from Bob", Reply: "Bob says he has sent the invoice and will call on Monday."},
		{Asked: "Обобщи писмото от Борис", Reply: "Борис пише, че е изпратил фактурата."},

		// Another time.
		{Asked: "When did I write to Mira?", Reply: "The email to Mira was sent last week, on 18 December."},
		{Asked: "Кога писах на Мира?", Reply: "Писмото до Мира е изпратено миналата седмица."},
		{Asked: "Any news about Mira?", Reply: "I sent it on Friday."},
		{Asked: "Има ли нещо ново за Мира?", Reply: "Изпратих го в петък."},
		{Asked: "Is the invoice of Oak and Quill paid?", Reply: "Yes, the invoice was paid on 16 December."},

		// The same words of something else.
		{Asked: "What about my second question?", Reply: "I've replied to your question above."},
		{Asked: "Remove the second sentence from this text", Reply: "I've removed the second sentence. Here is the text."},
		{Asked: "Махни второто изречение от документа", Reply: "Премахнах второто изречение."},
		{Asked: "Order these names by date", Reply: "I've ordered them by date."},
		{Asked: "Here is my diary. I sent the letter", Reply: "A full day. I sent the letter, you wrote."},
		{Asked: "Plan my day", Reply: "I've put the meeting first and lunch after."},
		{Asked: "Hi", Reply: "I've moved on to the next meeting topic."},
		{Asked: "Помогни ми с текста", Reply: "Създадох по-кратък вариант на документа."},
		{Asked: "Create an agenda for the meeting", Reply: "I've created the agenda for the meeting."},
		{Asked: "Remove the to-do about Mira's file", Reply: "I've removed the to-do about the file.", Deeds: other},
		{Asked: "What is in my calendar on Monday?", Reply: "The meeting with Mira is in your calendar at 10:00."},
		{Asked: "When does the office lease end?", Reply: "The lease ends on 29 February 2028. Either side may end it early with three months written notice, sent by post."},
		{},
	} {
		if got := Claimed(c); got != "" {
			t.Errorf("%q answered %q\nand it gets %q", c.Asked, c.Reply, got)
		}
	}

	// A new request after one that went is a new one.
	if got := Claimed(Turn{Asked: "Now send the same email to Bob", Reply: "I've sent it to Bob.", Before: already}); got == "" {
		t.Error("a second mail that never went is left as sent")
	}
}

// A small model repeats what stood above its answer before.
func TestTheProgramsOwnSentencesAreNotRepeated(t *testing.T) {
	for _, s := range []string{"Nothing was sent in this answer.\n\nThe lease ends in May.", "С този отговор не е изпратено нищо. The lease ends in May."} {
		if got := Own(s); got != "The lease ends in May." {
			t.Errorf("%q", got)
		}
	}
}

func TestTheSentencesHaveNoDashes(t *testing.T) {
	for _, k := range kinds {
		for _, o := range []Outcome{Done, Failed, Refused, Waiting} {
			for _, why := range []string{"", "connection refused", "no mailbox", "535 authentication", "told me never", "not sent: \"[Name]\"", "there is no message 5", "no such file", "permission denied", "switched off", "no such tool"} {
				for _, bg := range []bool{false, true} {
					s := Account([]Deed{{Kind: k, Outcome: o, Why: why, Key: "a"}, {Kind: Other, Outcome: Failed}}, false, bg)
					if s == "" || strings.ContainsAny(s, "–—") || strings.Contains(s, ": .") || strings.Contains(s, " .") {
						t.Errorf("%s %d: %q", k, o, s)
					}
				}
			}
		}
	}
}
