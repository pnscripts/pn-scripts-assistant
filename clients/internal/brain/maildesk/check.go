package maildesk

import (
	"regexp"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/polish"
)

/*
 * The last look at a draft before its owner presses Send, as lines that
 * each say whether all is well: from package polish (repetition, filler,
 * placeholders, what the reader already sees, slips, the weekday of a
 * date) and one of its own, a draft that speaks of an attachment and has
 * none. Nothing here reads the message it answers; nothing needs a model.
 *
 * Only a placeholder (or no text) stops sending (the send path refuses it
 * too); every other line is for its owner to judge, and the screen puts
 * "Attach a file" first when a file is missing.
 */

// The lines a check can hold, for the page's words ('mail.c.<key>').
const (
	LineRepeats     = "repeats"     // no repetition or filler
	LinePlaceholder = "placeholder" // nothing left to fill in
	LineVisible     = "visible"     // nothing the reader already sees
	LineAttachment  = "attachment"  // speaks of a file and has one, or has files
	LineSlip        = "slip"
	LineMachine     = "machine_voice"
	LineWeekday     = "wrong_weekday"
)

// LineKeys is every key.
func LineKeys() []string {
	return []string{LineRepeats, LinePlaceholder, LineVisible, LineAttachment, LineSlip, LineMachine, LineWeekday}
}

// CheckLine is one line of the check. Found is the words it is about;
// Hint a correction when one is known.
type CheckLine struct {
	Key   string   `json:"key"`
	OK    bool     `json:"ok"`
	Found []string `json:"found,omitempty"`
	Hint  string   `json:"hint,omitempty"`
}

// Check is the whole last look.
type Check struct {
	Lines []CheckLine `json:"lines"`

	// MissingFile: the text speaks of an attachment and there is none.
	MissingFile bool `json:"missing_file"`

	// Blocking: it will not be sent as it is (placeholder, no text).
	Blocking bool `json:"blocking"`

	// Fixed is the text with what polish can put right put right, when
	// that differs from the draft; empty otherwise.
	Fixed string `json:"fixed,omitempty"`
}

// CheckDraft looks at a draft as it stands. from is the sender's name as the
// reader sees it, files the names of the files attached.
func CheckDraft(body, subject, from string, files []string, now time.Time) Check {
	r := polish.Polish(polish.Draft{Text: body, Subject: subject, From: from}, now)

	c := Check{Blocking: r.Blocking, Lines: []CheckLine{}}
	if r.Changed {
		c.Fixed = r.Text
	}

	repeats := CheckLine{Key: LineRepeats, OK: true}
	placeholder := CheckLine{Key: LinePlaceholder, OK: true}
	visible := CheckLine{Key: LineVisible, OK: true}

	var extra []CheckLine

	for _, f := range r.Findings {
		switch f.Key {
		case polish.Repeated, polish.Filler:
			repeats.OK = false
			repeats.Found = append(repeats.Found, f.Found)
		case polish.Placeholder, polish.Empty:
			placeholder.OK = false
			if f.Found != "" {
				placeholder.Found = append(placeholder.Found, f.Found)
			}
		case polish.AlreadyVisible:
			visible.OK = false
			visible.Found = append(visible.Found, f.Found)
		case polish.Slip, polish.MachineVoice, polish.WrongWeekday:
			if f.Fixed {
				continue
			}

			extra = append(extra, CheckLine{Key: f.Key, Found: []string{f.Found}, Hint: f.Hint})
		}
	}

	c.Lines = append(c.Lines, repeats, placeholder, visible)

	word := MentionsAttachment(body)

	switch {
	case len(files) > 0:
		c.Lines = append(c.Lines, CheckLine{Key: LineAttachment, OK: true, Found: files})
	case word != "":
		c.MissingFile = true
		c.Lines = append(c.Lines, CheckLine{Key: LineAttachment, Found: []string{word}})
	}

	c.Lines = append(c.Lines, extra...)

	return c
}

/*
 * attachmentWords are the ways a letter says a file goes with it, English
 * and Bulgarian. "Приложение" and its plural also mean a program, so only
 * the forms that mean "enclosed" count. Matched as whole words (Go's \b knows only
 * Latin letters, so the edges are written out).
 */
var attachmentWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(attach(?:ed|ment|ments|ing)?|enclosed|please find attached|прикач\p{L}*|приложен(?:о|ите|ата|ият)|прилагам|в приложение(?:то)?)(?:$|[^\p{L}])`)

// MentionsAttachment is the first word in a letter's own lines (not those
// quoted with ">") that says a file goes with it; "" when none does.
func MentionsAttachment(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), ">") {
			continue
		}

		if m := attachmentWords.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}

	return ""
}
