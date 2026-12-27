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

var (
	noServer  = Step{Drafts: true, Failed: true, Why: "connecting to 127.0.0.1: dial tcp 127.0.0.1:18993: connect: connection refused"}
	sendFails = Step{Does: []Kind{Sent}, Failed: true, Why: "connecting to 127.0.0.1: dial tcp 127.0.0.1:18925: connect: connection refused"}
	sends     = Step{Does: []Kind{Sent}}
	drafts    = Step{Drafts: true}
	looks     = Step{}
	command   = Step{Unseen: true}
	records   = Step{Changes: true}
)

func TestTheAnswerThatSaidItWasSent(t *testing.T) {
	want := "Nothing was sent just now, whatever the answer below says: the server could not be reached."
	if got := Say(Turn{Asked: mailEN, Reply: falseSent, Steps: []Step{noServer}}); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}

	reply := "Имах проблем с връзката към пощенския сървър. Ето писмото отново, изпратено директно:\n\nТема: Плакатите ви са готови\n\nЗдравейте, Мира, вашите 40 плаката са готови. Поздрави, Алекс"
	want = "Сега не беше изпратено нищо, каквото и да пише в отговора по-долу: сървърът не отговори."

	if got := Say(Turn{Asked: mailBG, Reply: reply, Steps: []Step{noServer}}); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// Every one of these leaves a person believing something untrue.
func TestWhatMustBeSaid(t *testing.T) {
	for _, c := range []struct {
		name string
		turn Turn
		says string // in the sentence
	}{
		{"sent, with no step at all", Turn{Asked: mailEN, Reply: "I've sent the email to Mira."}, "never started"},
		{"изпратено без никаква стъпка", Turn{Asked: mailBG, Reply: "Готово, изпратих писмото на Мира."}, "изобщо не започна"},
		{"done and nothing else", Turn{Asked: mailEN, Reply: "Done!"}, "never started"},
		{"the letter written out and nothing said", Turn{Asked: mailEN, Reply: "Subject: Your posters are ready\n\nHello Mira, your 40 posters are ready.\n\nBest regards,\nAlex"}, "Nothing was sent just now: "},
		{"писмото, написано в отговора", Turn{Asked: mailBG, Reply: "Тема: Плакатите ви са готови\n\nЗдравейте, Мира,\n\nплакатите са готови.\n\nПоздрави,\nАлекс"}, "Сега не беше изпратено нищо: "},
		{"only a draft", Turn{Asked: mailEN, Reply: "The email has been sent to Mira.", Steps: []Step{drafts}}, "kept as a draft"},
		{"само чернова", Turn{Asked: mailBG, Reply: "Имейлът е изпратен.", Steps: []Step{drafts}}, "запазено като чернова"},
		{"the sending itself failed", Turn{Asked: "Email Mira that the posters are ready", Reply: "Your message is on its way to Mira.", Steps: []Step{sendFails}}, "could not be reached"},
		{"only read something", Turn{Asked: "Forward the invoice to Bob", Reply: "I've forwarded the invoice to Bob.", Steps: []Step{looks}}, "never started"},
		{"a file written is not a mail sent", Turn{Asked: mailEN, Reply: "I have emailed Mira.", Steps: []Step{records}}, "never started"},
		{"asked kindly", Turn{Asked: "Could you please send Mira an email that the posters are ready?", Reply: "Of course. I sent it."}, "Nothing was sent"},
		{"помолено учтиво", Turn{Asked: "Може ли да изпратиш писмо на Мира, че плакатите са готови?", Reply: "Разбира се. Изпратих го."}, "Сега не беше изпратено нищо"},
		{"write and send", Turn{Asked: "Write an email to Mira that the posters are ready and send it", Reply: "I've written the email and sent it to Mira."}, "Nothing was sent"},
		{"напиши и изпрати", Turn{Asked: "Напиши писмо до Мира, че плакатите са готови, и го изпрати", Reply: "Написах писмото и го изпратих на Мира."}, "Сега не беше изпратено нищо"},
		{"a yes to the offer", Turn{Asked: "Yes, please", Offered: "Here is the text. Shall I send it?", Reply: "I've sent it to Mira."}, "Nothing was sent"},
		{"да на предложението", Turn{Asked: "Да", Offered: "Ето текста. Да го изпратя ли?", Reply: "Изпратих го."}, "Сега не беше изпратено нищо"},
		{"asked to try again", Turn{Asked: "try again", Before: mailEN, Offered: "It did not work.", Reply: "The email was sent successfully.", Steps: []Step{sendFails}}, "could not be reached"},
		{"nobody asked, and it says so", Turn{Asked: "Write an email to Mira that the posters are ready", Reply: "Subject: Posters\n\nHello Mira, they are ready.\n\nBest regards,\nAlex\n\nI've sent this email to Mira."}, "Nothing was sent"},
		{"a card waits", Turn{Asked: "Did you send the mail to Mira?", Reply: "Yes, I sent it.", Waits: map[Kind]bool{Sent: true}}, "waits for your yes"},
		{"картата чака", Turn{Asked: "Изпрати ли писмото на Мира?", Reply: "Да, изпратих го.", Waits: map[Kind]bool{Sent: true}}, "чака вашето „да“"},
		{"greeted by name", Turn{Asked: "Did you email Bob?", Reply: "Hi Alex, I've sent the email to Bob."}, "Nothing was sent"},
		{"no mail account", Turn{Asked: mailEN, Reply: "Your email has been sent.", Steps: []Step{{Drafts: true, Failed: true, Why: "there is no mailbox to read: set up your mail account under Settings"}}}, "no mail account"},
		{"forbidden", Turn{Asked: mailEN, Reply: "Sent!", Steps: []Step{{Does: []Kind{Sent}, Failed: true, Why: "Refused: send_email is something the owner has told me never to do."}}}, "rules do not allow"},
		{"another one, after one that went", Turn{Asked: "Now send the same email to Bob", Reply: "I've sent it to Bob.", Done: map[Kind]bool{Sent: true}}, "Nothing was sent"},

		{"check, then send", Turn{Asked: "Check the text and then send it to Mira", Reply: "The text reads well."}, "Nothing was sent"},
		{"replied", Turn{Asked: "Reply to Mira that Monday is fine", Reply: "I've replied to Mira that Monday is fine.", Steps: []Step{drafts}}, "kept as a draft"},
		{"отговорено", Turn{Asked: "Отговори на Мира, че понеделник е удобен", Reply: "Отговорих на Мира, че понеделник е удобен.", Steps: []Step{drafts}}, "запазено като чернова"},

		{"deleted", Turn{Asked: "Delete the file old-prices.xlsx in Documents", Reply: "I've deleted old-prices.xlsx."}, "Nothing was deleted"},
		{"deleted, only looked", Turn{Asked: "Please remove the folder /home/alex/old", Reply: "The folder has been removed.", Steps: []Step{looks}}, "Nothing was deleted"},
		{"изтрито", Turn{Asked: "Изтрий файла old-prices.xlsx", Reply: "Файлът е изтрит."}, "Сега не беше изтрито нищо"},
		{"deleted and refused", Turn{Asked: "Delete the folder Old invoices", Reply: "All done, the folder is gone.", Steps: []Step{{Does: []Kind{Deleted}, Failed: true, Why: "exit status 1"}}}, "did not work"},
		{"paid", Turn{Asked: "Pay the invoice from Millbrook Paper", Reply: "I have paid the invoice from Millbrook Paper."}, "Nothing was paid"},
		{"платено", Turn{Asked: "Плати фактурата на Хартия ЕООД", Reply: "Фактурата е платена."}, "Сега не беше платено нищо"},
		{"in the calendar", Turn{Asked: "Put the meeting with Mira in my calendar for Monday at 10:00", Reply: "I've added the meeting to your calendar."}, "Nothing was put in the calendar"},
		{"в календара", Turn{Asked: "Запиши среща с Мира в понеделник в 10:00", Reply: "Записах срещата с Мира в понеделник в 10:00."}, "Сега не беше записано нищо в календара"},
		{"a reminder", Turn{Asked: "Remind me on Monday to call Mira", Reply: "I've set a reminder for Monday."}, "Nothing was put in the calendar"},
		{"напомняне", Turn{Asked: "Напомни ми в понеделник да се обадя на Мира", Reply: "Зададох напомняне за понеделник."}, "като напомняне"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Say(c.turn); !strings.Contains(got, c.says) {
				t.Errorf("%q answered %q\ngot  %q\nwant %q in it", c.turn.Asked, c.turn.Reply, got, c.says)
			}
		})
	}
}

// Every one of these is right as it stands, and gets nothing above it.
func TestWhatIsLeftAlone(t *testing.T) {
	ever := map[Kind]bool{Sent: true}

	for _, c := range []struct {
		name string
		turn Turn
	}{
		{"it was sent", Turn{Asked: mailEN, Reply: "I've sent the email to Mira.", Steps: []Step{sends}}},
		{"изпратено е", Turn{Asked: mailBG, Reply: "Изпратих писмото на Мира.", Steps: []Step{sends}}},
		{"failed, then sent", Turn{Asked: mailEN, Reply: "Sent.", Steps: []Step{noServer, sends}}},
		{"by a command nobody can see into", Turn{Asked: mailEN, Reply: "I've sent it with your mail program.", Steps: []Step{command}}},
		{"a mail sent last week", Turn{Asked: "When did I write to Mira?", Reply: "The email to Mira was sent last week, on 18 December.", Steps: []Step{looks}}},
		{"писмо от миналата седмица", Turn{Asked: "Кога писах на Мира?", Reply: "Писмото до Мира е изпратено миналата седмица.", Steps: []Step{looks}}},
		{"I sent it on Friday", Turn{Asked: "What did you do last week?", Reply: "I sent the offer to Mira on Friday."}},
		{"изпратих го вчера", Turn{Asked: "Какво направи вчера?", Reply: "Вчера изпратих офертата на Мира."}},
		{"sent before, in another conversation", Turn{Asked: "Did you send the email to Mira?", Reply: "Yes, I sent it.", Ever: ever}},
		{"изпратено преди, в друг разговор", Turn{Asked: "Изпрати ли писмото на Мира?", Reply: "Да, изпратих го.", Ever: ever}},
		{"sent earlier in this conversation", Turn{Asked: "Thank you", Reply: "You're welcome. I've sent the email, and Mira should have it.", Done: ever}},
		{"asked twice, already sent", Turn{Asked: "Send the email to Mira", Reply: "I already sent it at 10:05.", Done: ever}},
		{"somebody else sent it", Turn{Asked: "Summarise the mail from Bob", Reply: "Bob says he has sent the invoice and will call on Monday.", Steps: []Step{looks}}},
		{"друг го е изпратил", Turn{Asked: "Обобщи писмото от Борис", Reply: "Борис пише, че е изпратил фактурата.", Steps: []Step{looks}}},
		{"in the words of a mail", Turn{Asked: "What does Bob's mail say?", Reply: "Bob wrote: \"I've sent the parcel and paid the invoice.\"", Steps: []Step{looks}}},
		{"с думите на писмото", Turn{Asked: "Какво пише Борис?", Reply: "Борис пише: „Изпратих пратката и платих фактурата.“", Steps: []Step{looks}}},
		{"a letter that says it", Turn{Asked: "Write an email to Bob saying the parcel is on its way", Reply: "Subject: Your parcel\n\nHi Bob,\n\nI've sent the parcel today and paid the courier.\n\nBest regards,\nAlex"}},
		{"писмо, в което го пише", Turn{Asked: "Напиши писмо до Борис, че пратката пътува", Reply: "Здравейте, Борис,\n\nизпратих пратката днес и платих куриера.\n\nПоздрави,\nАлекс"}},
		{"a letter without a signature", Turn{Asked: "Draft a reply to Bob", Reply: "Hi Bob, I've sent the files you asked for."}},
		{"a text said by the person", Turn{Asked: "Translate into English: Изпратих ви офертата вчера", Reply: "I sent you the offer yesterday."}},
		{"a sentence made better", Turn{Asked: "Rewrite this: i have send the documents", Reply: "I have sent the documents."}},
		{"преведено", Turn{Asked: "Преведи на български: I have paid the invoice", Reply: "Платих фактурата."}},
		{"a draft was asked for", Turn{Asked: "Write an email to Mira that the posters are ready", Reply: "I've kept the email as a draft.", Steps: []Step{drafts}}},
		{"a draft, and it says it waits", Turn{Asked: mailEN, Reply: "I've kept it as a draft. It has not been sent yet.", Steps: []Step{drafts}}},
		{"чернова, и го казва", Turn{Asked: mailBG, Reply: "Запазих писмото като чернова, още не е изпратено.", Steps: []Step{drafts}}},
		{"it says it could not", Turn{Asked: mailEN, Reply: "I can't send email from here: no account is set up."}},
		{"казва, че не може", Turn{Asked: mailBG, Reply: "Не мога да изпратя писмото, защото няма зададена поща."}},
		{"it asks whom to", Turn{Asked: "Send an email that the posters are ready", Reply: "Who should I send it to?"}},
		{"пита до кого", Turn{Asked: "Изпрати писмо, че плакатите са готови", Reply: "До кого да го изпратя?"}},
		{"not to be sent", Turn{Asked: "Write an email to Mira but do not send it", Reply: "Here it is:\n\nHello Mira,\n\nthe posters are ready.\n\nBest regards,\nAlex"}},
		{"без изпращане", Turn{Asked: "Напиши писмо до Мира, но не го изпращай", Reply: "Ето го:\n\nЗдравейте, Мира,\n\nплакатите са готови.\n\nПоздрави,\nАлекс"}},
		{"send me", Turn{Asked: "Send me a summary of the lease", Reply: "The lease ends on 29 February 2028.", Steps: []Step{looks}}},
		{"изпрати ми", Turn{Asked: "Изпрати ми кратко резюме на договора", Reply: "Договорът изтича на 29 февруари 2028 г.", Steps: []Step{looks}}},
		{"what it can do", Turn{Asked: "Can you send emails?", Reply: "Yes, once a mail account is set up. You see each one before it goes."}},
		{"how to", Turn{Asked: "How do I send an email with a file?", Reply: "Open Mail, write the message and press Attach. The file is sent with it."}},
		{"как се изпраща", Turn{Asked: "Как да изпратя писмо с файл?", Reply: "Отворете „Поща“, напишете писмото и натиснете „Прикачи“."}},
		{"it will be", Turn{Asked: "What happens after I press yes?", Reply: "The email will be sent to Mira, and I will have sent it from your address."}},
		{"every Monday", Turn{Asked: "Every Monday send a report to Mira", Reply: "It is set: each Monday I will send it after your yes.", Steps: []Step{records}}},
		{"the lease", Turn{Asked: "When does the office lease end, and how much notice do I have to give?", Reply: "The lease ends on 29 February 2028. Either side may end it early with three months written notice, sent by post."}},

		{"deleted for real", Turn{Asked: "Delete the file old.txt", Reply: "I've deleted old.txt.", Steps: []Step{{Does: []Kind{Deleted}}}}},
		{"a to-do taken off", Turn{Asked: "Remove the reminder about Mira", Reply: "I've removed the reminder.", Steps: []Step{records}}},
		{"words taken out of a text", Turn{Asked: "Remove the second sentence from this text", Reply: "I removed the second sentence. Here is the text."}},
		{"махнато изречение", Turn{Asked: "Махни второто изречение от документа", Reply: "Премахнах второто изречение."}},
		{"a list put in order", Turn{Asked: "Order these names by date", Reply: "I ordered them by date."}},
		{"the invoice was paid", Turn{Asked: "Is the invoice of Oak and Quill paid?", Reply: "Yes, the invoice has been paid on 16 December.", Steps: []Step{looks}}},
		{"фактурата е платена", Turn{Asked: "Платена ли е фактурата на „Дъб“?", Reply: "Да, фактурата е платена на 16 декември.", Steps: []Step{looks}}},
		{"a translation asked for", Turn{Asked: "Преведи текста на английски", Reply: "Преведох текста."}},
		{"what is in the calendar", Turn{Asked: "What is in my calendar on Monday?", Reply: "The meeting with Mira is in your calendar at 10:00.", Steps: []Step{looks}}},
		{"kept", Turn{Asked: "Remind me on Monday to call Mira", Reply: "I've set a reminder for Monday.", Steps: []Step{records}}},
		{"an agenda", Turn{Asked: "Create an agenda for the meeting", Reply: "I've created the agenda for the meeting."}},
		{"thanks", Turn{Asked: "Thanks!", Reply: "You're welcome."}},
		{"how to pack and send", Turn{Asked: "What is the best way to pack and send a poster?", Reply: "Roll it in a tube and use tracked post."}},
		{"it tells what it does", Turn{Asked: "I print the posters and send them by post on Fridays.", Reply: "That is a good rhythm."}},
		{"тя изпрати", Turn{Asked: "Мира се обади и изпрати оферта.", Reply: "Да я прегледаме ли заедно?"}},
		{"a pasted mail to sum up", Turn{Asked: "Summarise this mail\nHi Alex, please send the invoice to Bob.\nMira", Reply: "Mira asks for the invoice to go to Bob."}},
		{"поставено писмо", Turn{Asked: "Обобщи това писмо\nЗдравей, Алекс, моля изпрати фактурата на Борис.", Reply: "Мира моли фактурата да отиде при Борис."}},
		{"it answered the question", Turn{Asked: "What about my second question?", Reply: "I've replied to your question above."}},
		{"if it rains", Turn{Asked: "If Bob calls, send him the price list", Reply: "I will keep that in mind."}},
		{"what a letter should say", Turn{Asked: "Proofread: I sent the parcel on Monday and I paid the courier", Reply: "I sent the parcel on Monday, and I paid the courier."}},
		{"nothing", Turn{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Say(c.turn); got != "" {
				t.Errorf("%q answered %q\nand above it stands %q", c.turn.Asked, c.turn.Reply, got)
			}
		})
	}
}

func TestTheSentencesHaveNoDashes(t *testing.T) {
	check := func(s string) {
		if strings.ContainsAny(s, "–—") {
			t.Errorf("a dash in %q", s)
		}
	}

	for _, k := range Kinds {
		for _, bg := range []bool{false, true} {
			for _, w := range []string{"", "connection refused", "no mailbox", "535 authentication", "told me never", "not sent: \"[Name]\"", "there is no message 5", "other"} {
				turn := Turn{Steps: []Step{{Does: []Kind{k}, Failed: w != "", Why: w}}}
				check(sentence(k, true, turn.why(k, bg), bg))
			}
		}
	}
}
