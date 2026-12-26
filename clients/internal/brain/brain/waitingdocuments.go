package brain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/passages"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * A question about a document nobody has read yet.
 *
 * All that is known of such a document is its name, so its name is what is
 * compared with the question. One the question is about is read there and
 * then, which for most is a moment; when it cannot be, the question is
 * answered by the program and not by a model: that the document waits, and
 * no figure. A small model asked about a price it was never shown says one
 * (26.12.2026: 10,000 leva for a job of 180 euro), and no sentence in its
 * instructions stops it.
 */

// ReadForAQuestion bounds reading what a question is about before it is
// answered, and MostReadForAQuestion how many documents that is.
const (
	ReadForAQuestion     = 5 * time.Second
	MostReadForAQuestion = 3
)

// waitingDocuments is what a question may be about and nobody has read:
// file names, as the person knows them.
type waitingDocuments struct {
	named []string // the question names them
	near  []string // the question shares a word with their name

	// shut is a document the question names that was opened and gave no
	// words, and why (a store.Reason word); empty when there is none, or
	// when another one of that name was read.
	shut, why string

	// question is whether something is asked, and task whether the
	// assistant is told to do something with a file, read or not.
	question, task bool

	// paused is whether they wait because the reading is paused.
	paused bool
}

// waitingFor is the unread documents message may be about, after an attempt
// to read them.
func (b *Brain) waitingFor(ctx context.Context, message string) waitingDocuments {
	out := waitingDocuments{question: asksSomething(message), task: givesATask(message), paused: b.Settings().PauseReading}

	if b.DB == nil {
		return out
	}

	said := map[string]bool{}
	for _, t := range passages.Terms(message) {
		said[t] = true
	}

	var about []string

	how := map[string]closeness{}

	for _, path := range b.unread(func(path string) bool { return nameIn(message, said, filepath.Base(path)) != apart }) {
		how[path] = nameIn(message, said, filepath.Base(path))
		about = append(about, path)
	}

	// The ones it names first: they are the ones to have the time.
	slices.SortStableFunc(about, func(a, c string) int { return int(how[c]) - int(how[a]) })

	if !out.paused {
		if gone, _ := b.DriveGone(); !gone {
			about = b.readNow(ctx, about)
		}
	}

	for _, path := range about {
		if how[path] == named {
			out.named = append(out.named, filepath.Base(path))
		} else {
			out.near = append(out.near, filepath.Base(path))
		}
	}

	if len(out.named) == 0 {
		out.shut, out.why = b.shut(message, said)
	}

	return out
}

// shut is the document of the index a message names that holds nothing: a
// scan with no text, a locked file, one that would not open. A model asked
// about it invents as readily as about one that was not read.
func (b *Brain) shut(message string, said map[string]bool) (name, why string) {
	known, err := b.DB.IndexedDocuments(docindex.Model)
	if err != nil {
		return "", ""
	}

	guide := b.isShippedGuide()

	for _, k := range known {
		base := filepath.Base(k.Path)
		if nameIn(message, said, base) != named || guide(k.Path) || b.hiddenPassage(k.Path) {
			continue
		}

		if k.Passages > 0 {
			return "", ""
		}

		name, why = base, k.Reason
	}

	return name, why
}

// readNow reads the first of these documents and gives the ones that are
// still not read.
func (b *Brain) readNow(ctx context.Context, about []string) []string {
	ctx, cancel := context.WithTimeout(ctx, ReadForAQuestion)
	defer cancel()

	var left []string

	for i, path := range about {
		if i >= MostReadForAQuestion || b.ReadAdded(ctx, path) != nil {
			left = append(left, path)
		}
	}

	return left
}

/*
 * unread is the documents of the person and the office that wait to be read
 * and may be meant (about): in the brain's own two folders as they are on
 * the disk now, elsewhere as the last round left them, because walking a
 * drive is no part of answering.
 */
func (b *Brain) unread(about func(path string) bool) []string {
	type found struct {
		path string
		doc  learning.Document
	}

	var candidates []found

	guide := b.isShippedGuide()

	for _, folder := range []string{places.Office(b.Root), places.Knowledge(b.Root)} {
		docs, err := places.DocumentsIn(places.Place{Path: folder, Kind: places.Documents})
		if err != nil {
			continue
		}

		for _, d := range docs {
			if path := filepath.Clean(d.Path); learning.CanRead(path) && about(path) && !guide(path) && !b.hiddenPassage(path) {
				candidates = append(candidates, found{path, d})
			}
		}
	}

	b.passageIdx.mu.Lock()
	for _, path := range b.passageIdx.waiting {
		if about(path) && !slices.ContainsFunc(candidates, func(f found) bool { return f.path == path }) {
			candidates = append(candidates, found{path: path})
		}
	}
	b.passageIdx.mu.Unlock()

	if len(candidates) == 0 {
		return nil
	}

	known, err := b.DB.IndexedDocuments(docindex.Model)
	if err != nil {
		return nil
	}

	read := map[string]store.IndexedDocument{}
	for _, k := range known {
		read[filepath.Clean(k.Path)] = k
	}

	var out []string

	for _, c := range candidates {
		k, is := read[c.path]

		// Read, and as it is on the disk now where that was looked at.
		if is && !c.doc.Modified.IsZero() {
			info, err := os.Stat(c.path)
			is = err != nil || info.Size() == k.Size && info.ModTime().Equal(k.Modified)
		}

		if !is {
			out = append(out, c.path)
		}
	}

	return out
}

// closeness is how much a question is about a document, by its name.
type closeness int

const (
	apart closeness = iota
	near
	named
)

/*
 * nameIn compares a file's name with what was said. Named: the file name
 * itself, or every word of it when there are two or more, or its one word
 * beside the word "document" or "file" ("Prices" in "the document Prices").
 * Near: a word of it that is not a number.
 */
func nameIn(message string, said map[string]bool, name string) closeness {
	lower := strings.ToLower(message)

	if strings.Contains(lower, strings.ToLower(name)) {
		return named
	}

	words := passages.Terms(strings.TrimSuffix(name, filepath.Ext(name)))
	all, word := len(words) > 0, false

	for _, w := range words {
		if !said[w] {
			all = false

			continue
		}

		if strings.Trim(w, "0123456789") != "" {
			word = true
		}
	}

	switch {
	case all && word && (len(words) > 1 || saysDocument(lower)):
		return named
	case word:
		return near
	}

	return apart
}

func saysDocument(lower string) bool {
	return slices.ContainsFunc([]string{"документ", "файл", "document", "file"},
		func(w string) bool { return strings.Contains(lower, w) })
}

// questionWords are what a question begins with, in the two languages.
var questionWords = strings.Fields(`колко какво каква какъв какви кой коя кое кои кога къде защо как дали има
	what which who whose when where why how is are does do did can much many`)

// asksSomething is whether a message asks something: a question mark, or a
// question word at the start of it.
func asksSomething(message string) bool {
	if strings.Contains(message, "?") {
		return true
	}

	words := strings.Fields(strings.ToLower(message))

	return len(words) > 0 && slices.Contains(questionWords, words[0])
}

// taskWords begin the words of a task about the file itself, for which it
// need not have been read: "Can you delete the document Prices 2027?".
var taskWords = strings.Fields(`delete remove move rename copy send mail email open print create write save attach
	изтри изтрий премест преимен копир изпра прати отвор разпеч създа напиш запиш прикач`)

func givesATask(message string) bool {
	for _, word := range strings.FieldsFunc(strings.ToLower(message), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if slices.ContainsFunc(taskWords, func(w string) bool { return strings.HasPrefix(word, w) }) {
			return true
		}
	}

	return false
}

// asked is whether what was said is about what is in a document that waits,
// so there is nothing to answer it from.
func (w waitingDocuments) asked() bool { return !w.task && (len(w.named) > 0 || w.shut != "") }

// answer is what the person is told then.
func (w waitingDocuments) answer(lang string) string {
	if len(w.named) == 0 {
		return w.shutAnswer(lang)
	}

	names, many := quotedNames(w.named, lang), len(w.named) > 1

	if lang == "bg" {
		out := "Документът " + names + " още не е прочетен"
		if many {
			out = "Документите " + names + " още не са прочетени"
		}

		out += ", затова не мога да отговоря по него и няма да предполагам. "
		if many {
			out = strings.Replace(out, "по него", "по тях", 1)
		}

		if w.paused {
			return out + "Четенето на документи е на пауза: пуснете го на страницата „Документи“ и попитайте отново."
		}

		return out + "Попитайте отново след малко; на страницата „Документи“ се вижда кога е прочетен."
	}

	out := "The document " + names + " has not been read yet, so I cannot answer from it and will not guess. "
	if many {
		out = "The documents " + names + " have not been read yet, so I cannot answer from them and will not guess. "
	}

	if w.paused {
		return out + "The reading of documents is paused: resume it on the Documents page and ask again."
	}

	return out + "Ask again in a little while; the Documents page shows when it has been read."
}

// shutAnswer is the same for a document that was opened and gave no words.
func (w waitingDocuments) shutAnswer(lang string) string {
	name := quotedNames([]string{w.shut}, lang)

	if lang == "bg" {
		why := "не можа да бъде отворен"

		switch w.why {
		case store.ReasonNoText:
			why = "е отворен, но в него няма текст, който мога да прочета (може да е сканиран)"
		case store.ReasonLocked:
			why = "е защитен с парола"
		}

		return "Документът " + name + " " + why + ", затова не мога да отговоря по него и няма да предполагам. " +
			"Вижте го на страницата „Документи“."
	}

	why := "could not be opened"

	switch w.why {
	case store.ReasonNoText:
		why = "was opened, but there is no text in it that I can read (it may be a scan)"
	case store.ReasonLocked:
		why = "is protected with a password"
	}

	return "The document " + name + " " + why + ", so I cannot answer from it and will not guess. See it on the Documents page."
}

// all is every document the question may be about.
func (w waitingDocuments) all() []string { return slices.Concat(w.named, w.near) }

// note tells the model which documents it has not seen. Their names are
// somebody else's words, so each is quoted.
func (w waitingDocuments) note() string {
	if len(w.all()) == 0 {
		return ""
	}

	var names []string
	for _, n := range firstFew(w.all()) {
		names = append(names, fmt.Sprintf("%q", n))
	}

	return "Not read yet, so nothing in them is known to you: " + strings.Join(names, ", ") +
		". If the answer may be in one of them, say that it has not been read yet and give no figure, date or name as if it were."
}

/*
 * said is the answer with a line on what was not read, when the question may
 * have been about it: written by the program, because the model was only
 * asked to. Nothing is added to an answer that has a source.
 */
func (w waitingDocuments) said(reply, lang string, sources []cite.Source) string {
	if !w.question || len(w.all()) == 0 || slices.ContainsFunc(sources, func(s cite.Source) bool { return s.Cited }) {
		return reply
	}

	names := quotedNames(w.all(), lang)

	if lang == "bg" {
		return reply + "\n\nОще непрочетено: " + names + ". Ако отговорът е там, горното не идва от него."
	}

	return reply + "\n\nNot read yet: " + names + ". If the answer is there, what is above does not come from it."
}

func firstFew(names []string) []string { return names[:min(len(names), MostReadForAQuestion)] }

func quotedNames(names []string, lang string) string {
	open, end := "“", "”"
	if lang == "bg" {
		open, end = "„", "“"
	}

	var out []string
	for _, n := range firstFew(names) {
		out = append(out, open+n+end)
	}

	return strings.Join(out, ", ")
}
