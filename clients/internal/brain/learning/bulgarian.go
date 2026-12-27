package learning

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * What it learned from files and the browser, said in Bulgarian.
 *
 * These facts are sentences this package writes (Document.Sentence,
 * FromReading, NothingInside, Project.Sentence, FromSites), and it writes
 * them in English: they are embedded, compared and read back in that form,
 * and a brain holds thousands of them. With the interface in Bulgarian the
 * Memory screen and the sources of an answer showed them so (27.12.2026).
 * The stored sentence stays as it is; what is shown is said here.
 */

// kindsBG is every kind of document, as "a Word document" reads.
var kindsBG = map[string]string{
	"PDF": "PDF документ", "Word": "документ на Word", "Word template": "шаблон на Word",
	"OpenDocument": "документ OpenDocument", "spreadsheet": "електронна таблица",
	"presentation": "презентация", "Markdown": "документ Markdown", "text": "текстов документ",
	"film": "филм", "document": "документ",
}

// whyNothingBG is every reason a document taught nothing.
var whyNothingBG = map[string]string{
	NoText:    "няма четлив текст, най-вероятно е сканиран или е изображение",
	NoProse:   "съдържа заглавия, числа или откъси, а не изречения",
	ATemplate: "всичко в него го има и в други документи, тоест е формуляр или шаблон, а не текст за нещо конкретно",
	ASubtitle: "това са субтитри на филм, тоест диалог от история, а не нещо за вас",
}

// place is a file or a folder on this computer, whole.
const place = `((?:/|[A-Za-z]:[\\/]).*?)`

var (
	aThing = regexp.MustCompile(`(?s)^(.{1,80}?) has a (.{1,30}?) (document|project) called ("(?:[^"\\]|\\.)*") at ` + place +
		`(?:, last modified (\d{4}-\d\d-\d\d))?(?:\.(?: README excerpt: (.*))?)?$`)

	aReading = regexp.MustCompile(`(?s)^(.+?), a (.{1,20}?) document at ` + place + `(?:, says: (.*))?$`)

	nothing = regexp.MustCompile(`(?s)^(.{1,80}?) has a (.{1,20}?) at ` + place + ` and there is nothing in it worth remembering: (.*)\.$`)

	aSite = regexp.MustCompile(`^(.{1,80}?) regularly uses the website (\S+) \((\d+) visits in browser history\)\.$`)

	mostUsed = regexp.MustCompile(`(?s)^(.{1,80}?)'s most-used websites, in order of how often they are visited: (.*)$`)

	// cutShort is the end of a sentence an older answer kept only the
	// beginning of, cut inside the words after the place.
	cutShort = regexp.MustCompile(`(, last( modified( [\d-]*)?)?|, says:)…$`)
)

// InBulgarian is a fact this package wrote, as it reads in Bulgarian; empty
// for every other text, which is somebody's own words. One that was cut
// ("…" at its end) is read as far as it goes.
//
// source is the fact's own: what a person wrote over one of these sentences
// (store.CorrectedFrom) or said in a conversation is theirs, however it
// begins.
func InBulgarian(source, fact string) string {
	if strings.HasPrefix(source, store.CorrectedFrom) || strings.HasPrefix(source, "conversation") {
		return ""
	}

	fact = cutShort.ReplaceAllString(strings.TrimSpace(fact), "…")

	if m := nothing.FindStringSubmatch(fact); m != nil {
		why, known := whyNothingBG[m[4]]
		if kind := kindsBG[m[2]]; kind != "" && known {
			return ownerBG(m[1]) + " има " + kind + " в " + m[3] + "; там няма какво да се запомни: " + why + "."
		}
	}

	if m := aThing.FindStringSubmatch(fact); m != nil {
		what := "проект (" + m[2] + ")"
		if m[3] == "document" {
			what = kindsBG[m[2]]
		}

		if what != "" {
			said := ownerBG(m[1]) + " има " + what + " „" + unquoted(m[4]) + "“ в " + m[5]

			if day, err := time.Parse("2006-01-02", m[6]); err == nil {
				said += ", последна промяна " + day.Format("02.01.2006")
			}

			if !strings.HasSuffix(said, "…") {
				said += "."
			}

			if m[7] != "" {
				said += " Из README: " + m[7]
			}

			return said
		}
	}

	if m := aReading.FindStringSubmatch(fact); m != nil && kindsBG[m[2]] != "" {
		said := m[1] + ", " + kindsBG[m[2]] + " в " + m[3]
		if m[4] != "" {
			return said + ", пише: " + m[4]
		}

		if strings.HasSuffix(said, "…") {
			return said
		}
	}

	if m := aSite.FindStringSubmatch(fact); m != nil {
		times := "посещения"
		if m[3] == "1" {
			times = "посещение"
		}

		return ownerBG(m[1]) + " редовно ползва сайта " + m[2] + " (" + m[3] + " " + times + " в историята на браузъра)."
	}

	if m := mostUsed.FindStringSubmatch(fact); m != nil {
		return "Най-посещаваните сайтове (" + ownerBG(m[1]) + "), подредени по брой посещения: " + m[2]
	}

	return ""
}

/*
 * ForAModel is a remembered fact as a model reads it with a question: what a
 * document says, by the document's name and without its whole place, which
 * was often longer than what was said and left no room for it. Every other
 * fact is as it is; the one that names the document gives its place.
 */
func ForAModel(fact string) string {
	if m := aReading.FindStringSubmatch(strings.TrimSpace(fact)); m != nil && kindsBG[m[2]] != "" && m[4] != "" {
		return strconv.Quote(m[1]) + " says: " + m[4]
	}

	return fact
}

// ownerBG is whose it is: a name as it is, and the word used without one.
func ownerBG(owner string) string {
	if owner == "The owner" {
		return "Собственикът"
	}

	return owner
}

func unquoted(name string) string {
	if s, err := strconv.Unquote(name); err == nil {
		return s
	}

	return strings.Trim(name, `"`)
}
