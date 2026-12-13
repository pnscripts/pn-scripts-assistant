package routines

/*
 * The ready automatic tasks that come with PN Scripts Assistant Pro (package
 * pro, ADR 0010): the running of a small business, week by week. Each is work
 * in words, done as a task like any other: what it finds it says, and every
 * step that would change or send something waits for its person's yes. None
 * pays, sends, deletes or files anything by itself.
 *
 * The free templates stay free. Anybody may still write any of these in
 * their own words as a routine of their own; Pro is the ready, tested set.
 */

// ProTemplates are the templates that come with Pro, in the order shown.
func ProTemplates() []Template {
	return []Template{
		{
			ID: "pro-invoice-week", Kind: Ask, Pro: true,
			Schedule: Schedule{Repeat: Weekly, Days: []int{1}, At: "09:30"},
			Title:    "Weekly invoice summary", TitleBG: "Седмичен преглед на фактурите",
			What:   "Lists the invoices issued and received last week with their totals, and says which are unpaid. Sends nothing.",
			WhatBG: "Изброява издадените и получените фактури от миналата седмица със сумите им и казва кои не са платени. Не изпраща нищо.",
			Instruction: "Look through my invoices and documents from the last 7 days. " +
				"List the invoices I issued and the ones I received, each with its number, date, client or supplier and amount, then the totals, " +
				"and say which are still unpaid. Change no document and send nothing.",
			InstructionBG: "Прегледай фактурите и документите ми от последните 7 дни. " +
				"Изброй издадените и получените фактури, всяка с номер, дата, клиент или доставчик и сума, след това общите суми, " +
				"и кажи кои още не са платени. Не променяй документи и не изпращай нищо.",
		},
		{
			ID: "pro-overdue", Kind: Ask, Pro: true,
			Schedule: Schedule{Repeat: Weekly, Days: []int{4}, At: "10:00"},
			Title:    "Overdue invoices and polite reminders", TitleBG: "Просрочени фактури и учтиви напомняния",
			What:   "Finds the invoices you issued that are past their due date and drafts a short, polite reminder for each. A reminder goes only with your yes.",
			WhatBG: "Намира издадените от вас фактури с изтекъл срок за плащане и подготвя кратко учтиво напомняне за всяка. Напомняне се изпраща само с вашето „да“.",
			Instruction: "Find the invoices I issued whose due date has passed and that are not marked paid. " +
				"For each, name the client, the invoice number, the amount and how many days it is late, and draft a short, polite payment reminder to the client. " +
				"Send nothing: every draft waits for my yes.",
			InstructionBG: "Намери издадените от мен фактури, чийто срок за плащане е минал и не са отбелязани като платени. " +
				"За всяка назови клиента, номера на фактурата, сумата и с колко дни закъснява и подготви кратко учтиво напомняне за плащане до клиента. " +
				"Не изпращай нищо: всяка чернова чака моето „да“.",
		},
		{
			ID: "pro-month-pack", Kind: Ask, Pro: true,
			Schedule: Schedule{Repeat: Monthly, Day: 1, At: "09:00"},
			Title:    "Month end list for the accountant", TitleBG: "Месечен списък за счетоводителя",
			What:   "Gathers last month's invoices and receipts into one list for your accountant and says what seems to be missing. Sends nothing.",
			WhatBG: "Събира фактурите и разписките от миналия месец в един списък за счетоводителя ви и казва какво изглежда, че липсва. Не изпраща нищо.",
			Instruction: "Gather every invoice and receipt dated last month from my documents and mail into one list: date, number, counterparty, amount and the file it is in. " +
				"Say which numbers in a series are missing and which documents could not be read. Send nothing and change no document.",
			InstructionBG: "Събери в един списък всички фактури и разписки с дата от миналия месец от документите и пощата ми: дата, номер, контрагент, сума и файлът, в който са. " +
				"Кажи кои номера от поредица липсват и кои документи не можаха да се прочетат. Не изпращай нищо и не променяй документи.",
		},
		{
			ID: "pro-renewals", Kind: Ask, Pro: true,
			Schedule: Schedule{Repeat: Monthly, Day: 25, At: "18:00"},
			Title:    "Subscriptions and bills due next month", TitleBG: "Абонаменти и сметки за следващия месец",
			What:   "Looks through your mail and documents for subscriptions and bills that renew or fall due next month and sets a reminder for each. Pays and cancels nothing.",
			WhatBG: "Преглежда пощата и документите ви за абонаменти и сметки, които се подновяват или са дължими следващия месец, и записва напомняне за всяка. Не плаща и не прекратява нищо.",
			Instruction: "Look through my mail and documents for subscriptions, licences and bills that renew or fall due next month. " +
				"For each, name it, the date and the amount when it is written, and set a reminder three days before. Pay nothing, cancel nothing and send nothing.",
			InstructionBG: "Прегледай пощата и документите ми за абонаменти, лицензи и сметки, които се подновяват или са дължими следващия месец. " +
				"За всеки назови го, датата и сумата, когато е написана, и запиши напомняне три дни преди това. Не плащай, не прекратявай и не изпращай нищо.",
		},
		{
			ID: "pro-week-review", Kind: Ask, Pro: true,
			Schedule: Schedule{Repeat: Weekly, Days: []int{5}, At: "17:00"},
			Title:    "Friday review of the week", TitleBG: "Петъчен преглед на седмицата",
			What:   "What was done this week, what is still open and what comes next week, in one short note. Changes nothing.",
			WhatBG: "Какво е свършено тази седмица, какво още е отворено и какво предстои следващата седмица, в една кратка бележка. Не променя нищо.",
			Instruction: "Write me a short review of this week: the to-dos and reminders done, what is still open, the replies waiting for me, " +
				"and what is in the calendar and the reminders for next week. Change nothing and send nothing.",
			InstructionBG: "Напиши ми кратък преглед на седмицата: свършените задачи и напомняния, какво още е отворено, отговорите, които ме чакат, " +
				"и какво има в календара и напомнянията за следващата седмица. Не променяй и не изпращай нищо.",
		},
	}
}
