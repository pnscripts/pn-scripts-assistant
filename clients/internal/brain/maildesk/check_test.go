package maildesk

import (
	"strings"
	"testing"
	"time"
)

func line(c Check, key string) (CheckLine, bool) {
	for _, l := range c.Lines {
		if l.Key == key {
			return l, true
		}
	}

	return CheckLine{}, false
}

var now = time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

// The board's draft: fine but for the confirmation it speaks of and lacks.
func TestADraftThatSpeaksOfAFileItDoesNotHaveIsCaught(t *testing.T) {
	body := "Здравейте,\n\nполучихме фактурата за декември, благодаря. Ще я платим до 10.12, както е уговорено. " +
		"Прикачено изпращам потвърждението за поръчката.\n\nПоздрави"

	c := CheckDraft(body, "Re: Фактура за декември", "Алекс", nil, now)

	if !c.MissingFile || c.Blocking {
		t.Fatalf("%+v", c)
	}

	for _, key := range []string{LineRepeats, LinePlaceholder, LineVisible} {
		if l, ok := line(c, key); !ok || !l.OK {
			t.Errorf("%s: %+v", key, l)
		}
	}

	l, ok := line(c, LineAttachment)
	if !ok || l.OK || len(l.Found) != 1 || l.Found[0] != "Прикачено" {
		t.Errorf("attachment line %+v", l)
	}

	// With the file, the same line says so and nothing is missing.
	c = CheckDraft(body, "Re: Фактура за декември", "Алекс", []string{"поръчка.pdf"}, now)
	if l, _ := line(c, LineAttachment); c.MissingFile || !l.OK || l.Found[0] != "поръчка.pdf" {
		t.Errorf("with the file: %+v", c)
	}
}

func TestOnlyWordsThatMeanEnclosedCount(t *testing.T) {
	for text, want := range map[string]string{
		"The invoice is attached.": "attached",
		"See the attachment.":      "attachment",
		"Изпращам ви офертата в приложение.":         "в приложение",
		"Прилагам договора.":                         "Прилагам",
		"Новото ни приложение е готово.":             "",
		"I reattached nothing; detached house.":      "",
		"> Прикачвам фактурата\nБлагодаря, получих.": "",
		"Разработваме мобилни приложения.":           "",
		"Please find the time to call.":              "",
		"Please find attached the offer.":            "Please find attached",
		"Приложените документи са в папката.":        "Приложените",
		"Thanks, see you Monday.":                    "",
	} {
		if got := MentionsAttachment(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestPolishFindingsBecomeTheBoardsLines(t *testing.T) {
	c := CheckDraft("Hello Anna,\nI hope this email finds you well. The offer is ready. The offer is ready by Friday.\n"+
		"The offer is ready by Friday.\nRegards, [Your name]", "Offer", "Alex", nil, now)

	if !c.Blocking {
		t.Error("a placeholder did not block")
	}

	if l, _ := line(c, LineRepeats); l.OK || len(l.Found) != 2 {
		t.Errorf("repeats %+v", l)
	}

	if l, _ := line(c, LinePlaceholder); l.OK || len(l.Found) != 1 || !strings.Contains(l.Found[0], "Your name") {
		t.Errorf("placeholder %+v", l)
	}

	if c.Fixed == "" || strings.Contains(c.Fixed, "finds you well") {
		t.Errorf("fixed text %q", c.Fixed)
	}

	if _, ok := line(c, LineAttachment); ok {
		t.Error("an attachment line without a file or a word for one")
	}

	c = CheckDraft("This is Alex writing.\nThe offer is ready.", "Offer", "Alex", nil, now)
	if l, _ := line(c, LineVisible); l.OK {
		t.Errorf("an introduction the reader sees: %+v", l)
	}

	c = CheckDraft("", "Offer", "Alex", nil, now)
	if l, _ := line(c, LinePlaceholder); !c.Blocking || l.OK {
		t.Errorf("an empty draft: %+v", c)
	}
}

func TestAWrongWeekdayIsALineOfItsOwn(t *testing.T) {
	c := CheckDraft("We meet on Monday, 8 December 2026. Monday, 9 December 2026 suits too.", "", "", nil, now)

	found := false

	for _, l := range c.Lines {
		if l.Key == LineWeekday && !l.OK {
			found = true
		}
	}

	if !found {
		t.Errorf("%+v", c.Lines)
	}
}

func TestTheKeyFollowsTheMessageNotItsNumber(t *testing.T) {
	a := Key("Anna <a@example.com>", "Offer", "Mon, 7 Dec 2026", "<X1@example.com>")
	if a != Key("Other", "Other", "", "<x1@example.com>") {
		t.Error("the Message-ID did not decide")
	}

	b := Key("Anna <a@example.com>", "Offer", "Mon, 7 Dec 2026", "")
	if b == a || b != Key("Anna <a@example.com>", "Offer", "Mon, 7 Dec 2026", " ") || b == Key("Anna <a@example.com>", "Offer", "Tue, 8 Dec 2026", "") {
		t.Error("without a Message-ID: who, what and when")
	}

	d := Sort([]Item{{Ref: "imap:INBOX:4", From: "anna@example.com", Subject: "Question?", MessageID: "<q@example.com>"}}, time.Time{}, nil)
	if d.Reply[0].Key != Key("", "", "", "<q@example.com>") {
		t.Errorf("%+v", d.Reply[0])
	}
}
