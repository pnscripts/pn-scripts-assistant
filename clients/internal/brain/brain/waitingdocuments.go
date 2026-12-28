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
	"unicode/utf8"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/passages"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/proof"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * A question about a document nobody has read yet.
 *
 * All that is known of such a document is its name, so its name is what is
 * compared with the message. One the message may be about is read there and
 * then, which for most is a moment. When it cannot be, a small model asked
 * for a price it was never shown says one (26.12.2026: 10,000 leva for a job
 * of 180 euro), and no sentence in its instructions stops it.
 *
 * So the program says it, itself and first: above the answer, on the screen
 * and out loud, that this document was not read and that nothing below comes
 * from it. It does so whenever the message names the document, whatever else
 * the message is. It never answers in place of the model: for four reviews
 * it did, for messages it took for a question, and every list of words that
 * told a question from a reminder or a task refused "Call Ivan when the
 * document arrives" or let "Remind me of the price in it" through with a
 * guess that nothing marked. A line too many costs a glance, a request that
 * is not carried out or a price that nobody marked costs more.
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
	meant []string // the message names them, as documents
	near  []string // it shares a word with their name

	// older is those it is about that were read and saved again since: what
	// they said before is in the index, and may well be in the answer. other
	// is those of whose name another one was read.
	older, other []string

	// shut is the documents whose whole name is in the message and that were
	// opened and gave no words. Not one of whose name another was read.
	shut []shutDocument

	// question is whether something is asked, as against said or told.
	question bool

	// paused is whether they wait because the reading is paused.
	paused bool
}

// shutDocument is one of them, why (a store.Reason word), and whether the
// message names it as a document.
type shutDocument struct {
	name, why string
	meant     bool
}

// waitingFor is the unread documents message may be about, after an attempt
// to read them.
func (b *Brain) waitingFor(ctx context.Context, message string) waitingDocuments {
	out := waitingDocuments{question: asksSomething(message), paused: b.Settings().PauseReading}

	if b.DB == nil {
		return out
	}

	m := heard(message)

	var about []string

	how := map[string]closeness{}

	for _, path := range b.unread(func(path string) bool { return m.names(filepath.Base(path)) != apart }) {
		how[path] = m.names(filepath.Base(path))
		about = append(about, path)
	}

	// The ones it names first: they are the ones to have the time.
	slices.SortStableFunc(about, func(a, c string) int { return int(how[c]) - int(how[a]) })

	if !out.paused {
		if gone, _ := b.DriveGone(); !gone {
			about = b.readNow(ctx, about)
		}
	}

	known, err := b.DB.IndexedDocuments(docindex.Model)
	if err != nil {
		b.Log.Warn("which documents were read could not be looked up", "error", err)
	}

	before, names := b.readBefore(m, known)

	for _, path := range about {
		name := filepath.Base(path)

		// Of one that was read, or has the name of one, the message may only
		// share a word with the name: its passages were offered like any.
		switch {
		case before[path] && how[path] == meant:
			out.older = append(out.older, name)
		case names[m.calls(name)] && how[path] == meant:
			out.other = append(out.other, name)
		case before[path], names[m.calls(name)]:
		case how[path] == meant:
			out.meant = append(out.meant, name)
		default:
			out.near = append(out.near, name)
		}
	}

	out.shut = b.shut(m, known, about, names)

	return out
}

// readBefore is which documents the index holds words of, by path, and what
// a message calls each of them.
func (b *Brain) readBefore(m message, known []store.IndexedDocument) (before, names map[string]bool) {
	before, names = map[string]bool{}, map[string]bool{}
	guide := b.isShippedGuide()

	for _, k := range known {
		if path := filepath.Clean(k.Path); k.Passages > 0 && !guide(path) && !b.hiddenPassage(path) {
			before[path], names[m.calls(filepath.Base(path))] = true, true
		}
	}

	return before, names
}

/*
 * shut is the documents of the index whose whole name is in a message and
 * that hold nothing: a scan with no text, a locked file, one that would not
 * open. Each is judged by itself: what else the message names, read or not,
 * says nothing of it (sixth review, 28.12.2026: a "Price.txt" that was read
 * silenced it for "the price in the document Contract Ivanov"). Only one of
 * the very same name does, which the answer may come from. Not those in
 * about, which are to be read again.
 */
func (b *Brain) shut(m message, known []store.IndexedDocument, about []string, names map[string]bool) []shutDocument {
	guide := b.isShippedGuide()

	var out []shutDocument

	for _, k := range known {
		path := filepath.Clean(k.Path)
		name := filepath.Base(path)

		how := m.names(name)
		if how < whole || k.Passages > 0 || names[m.calls(name)] || slices.Contains(about, path) || guide(path) || b.hiddenPassage(path) {
			continue
		}

		one := shutDocument{name: name, why: k.Reason, meant: how == meant}
		if !slices.Contains(out, one) {
			out = append(out, one)
		}
	}

	return out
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
	var candidates []string

	guide := b.isShippedGuide()

	for _, folder := range []string{places.Office(b.Root), places.Knowledge(b.Root)} {
		docs, err := places.DocumentsIn(places.Place{Path: folder, Kind: places.Documents})
		if err != nil {
			continue
		}

		for _, d := range docs {
			if path := filepath.Clean(d.Path); learning.CanRead(path) && about(path) && !guide(path) && !b.hiddenPassage(path) {
				candidates = append(candidates, path)
			}
		}
	}

	b.passageIdx.mu.Lock()
	for _, path := range b.passageIdx.waiting {
		if about(path) && !slices.Contains(candidates, path) {
			candidates = append(candidates, path)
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

	for _, path := range candidates {
		k, is := read[path]

		// Read, and as it is on the disk now.
		if is {
			info, err := os.Stat(path)
			is = err != nil || info.Size() == k.Size && info.ModTime().Equal(k.Modified)
		}

		if !is {
			out = append(out, path)
		}
	}

	return out
}

// closeness is how much a question is about a document, by its name.
type closeness int

const (
	apart closeness = iota
	near            // a word of the name that is not a number
	whole           // every word of it, somewhere in the message
	meant           // by its file name, in quotes, or with the word "document" or "file"
)

// message is what was said, as names are looked for in it.
type message struct {
	lower string
	words []word
}

// word is a word of it and its stem ("" for the small words every sentence
// has).
type word struct{ said, stem string }

func heard(text string) message {
	m := message{lower: strings.ToLower(text)}

	for _, said := range bareWords(m.lower) {
		w := word{said: said}
		if stems := passages.Terms(said); len(stems) == 1 {
			w.stem = stems[0]
		}

		m.words = append(m.words, w)
	}

	return m
}

/*
 * names compares a file's name with what was said.
 *
 * Meant is by the file name with its ending, by the name in quotation marks,
 * by the name beside any form of "document" or "file", or by every word of it
 * in a message that speaks of a document ("the document called Prices
 * 2027"). "How do I file tax returns?" then means "Tax returns.pdf", and has
 * a line above its answer that it could do without.
 */
func (m message) names(name string) closeness {
	stem := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))

	if holdsName(m.lower, strings.ToLower(name)) || quotes(m.lower, stem) {
		return meant
	}

	terms := passages.Terms(stem)
	if len(terms) == 0 {
		return apart
	}

	if m.besideWord(terms) {
		return meant
	}

	all, some := true, false

	for _, t := range terms {
		there := slices.ContainsFunc(m.words, func(w word) bool { return w.stem == t })
		all = all && there
		some = some || there && strings.Trim(t, "0123456789") != ""
	}

	switch {
	case all && some && slices.ContainsFunc(m.words, func(w word) bool { return documentWord[w.said] }):
		return meant
	case all && some:
		return whole
	case some:
		return near
	}

	return apart
}

// calls is what the message calls a document by: its file name where that is
// written out, else the name without its ending.
func (m message) calls(name string) string {
	name = strings.ToLower(name)
	if holdsName(m.lower, name) {
		return name
	}

	return strings.TrimSuffix(name, filepath.Ext(name))
}

// besideWord is whether the words of a name, small words left out, are
// together with any form of "document" or "file".
func (m message) besideWord(terms []string) bool {
	var words []word

	for _, w := range m.words {
		if w.stem != "" {
			words = append(words, w)
		}
	}

	for i := 0; i+len(terms) <= len(words); i++ {
		together := true
		for n, t := range terms {
			together = together && words[i+n].stem == t
		}

		after := i + len(terms)
		if together && (i > 0 && documentWord[words[i-1].said] || after < len(words) && documentWord[words[after].said]) {
			return true
		}
	}

	return false
}

// holdsName is whether a file name stands in a text by itself: "a.txt" is
// not named by "data.txt".
func holdsName(text, name string) bool {
	for from := 0; ; {
		at := strings.Index(text[from:], name)
		if at < 0 {
			return false
		}

		at += from
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[at+len(name):])

		if !unicode.IsLetter(before) && !unicode.IsDigit(before) && !unicode.IsLetter(after) && !unicode.IsDigit(after) {
			return true
		}

		from = at + len(name)
	}
}

// quotes is whether a name stands in quotation marks.
func quotes(text, name string) bool {
	for _, marks := range [][2]string{{"„", "“"}, {"„", "”"}, {"“", "”"}, {"\"", "\""}, {"«", "»"}, {"'", "'"}, {"„", "\""}} {
		if strings.Contains(text, marks[0]+name+marks[1]) {
			return true
		}
	}

	return false
}

// documentWord are the words that say a name is a document's, whole words
// only: "file" is in "profile" too.
var documentWord = wordSet(`document documents file files
	документ документа документът документи документите файл файла файлът файлове файловете`)

var (
	// askWords ask wherever they stand, askFirst at the beginning only.
	askWords = wordSet(`колко какво каква какъв какви кога къде защо what which who whose when where why how ли`)
	askFirst = wordSet(`кой коя кое кои как дали има кажи кажете дай дайте покажи покажете обобщи обобщете
		is are does do did can could tell give show summarise summarize explain`)

	// noteWords begin what is only told.
	noteWords = wordSet(`remember note запомни запомнете отбележи отбележете`)
)

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(words) {
		set[w] = true
	}

	return set
}

// asksSomething is whether a message asks. It decides one thing only:
// whether a document that merely shares a word with the message has a line
// under the answer.
func asksSomething(text string) bool {
	words := bareWords(text)
	if len(words) == 0 {
		return false
	}

	return strings.Contains(text, "?") || askFirst[words[0]] ||
		!noteWords[words[0]] && slices.ContainsFunc(words, func(w string) bool { return askWords[w] })
}

func bareWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

/*
 * above is what the program says before the answer when the message names a
 * document that was not read, or not as it is now; empty when it names none.
 * Also over an answer that has other sources.
 */
func (w waitingDocuments) above(lang string) string {
	return w.about(lang, notFromThere, notAsNow)
}

// atWork is above for a job: the answer comes from the job, which may open
// the document itself.
func (w waitingDocuments) atWork(lang string) string {
	return w.about(lang, jobMayGuess, jobNotAsNow)
}

// What the lines about a document end with, in English and in Bulgarian.
type ending struct{ en, bg string }

func (e ending) in(lang string) string {
	if lang == "bg" {
		return e.bg
	}

	return e.en
}

var (
	notFromThere = ending{learning.NotFromThere + ": a price, a date or a name from that document would be a guess.",
		learning.NotFromThereBG + ": цена, дата или име от този документ би било предположение."}
	notAsNow = ending{"It was saved again since, so what is below may be out of date.",
		"След това е записан отново, затова написаното по-долу може да не е актуално."}

	jobMayGuess = ending{learning.JobMayGuess + ", a price, a date or a name from that document in its result would be a guess.",
		learning.JobMayGuessBG + ", цена, дата или име от този документ в резултата би било предположение."}
	jobNotAsNow = ending{"It was saved again since, so the result may be out of date unless the job opens it.",
		"След това е записан отново, затова резултатът може да не е актуален, ако при работата не бъде отворен."}

	unread  = ending{"Not read yet: ", "Още непрочетено: "}
	earlier = ending{"Read in an earlier version: ", "Прочетено в по-ранен вид: "}
	another = ending{"Not read yet: another document called ", "Още непрочетено: друг документ с името "}
	paused  = ending{"The reading of documents is paused; resume it on the Documents page.",
		"Четенето на документи е на пауза; пуснете го на страницата „Документи“."}
	fromTheRead = ending{"One of that name was read, and an answer may come from it.",
		"Един с това име е прочетен и отговорът може да идва от него."}
)

func (w waitingDocuments) about(lang string, never, notNow ending) string {
	var said []string

	waits := func(line ending, names []string) {
		said = append(said, line.in(lang)+quotedNames(names, lang)+".")

		if p := paused.in(lang); w.paused && !slices.Contains(said, p) {
			said = append(said, p)
		}
	}

	if len(w.meant) > 0 {
		waits(unread, w.meant)
	}

	for _, one := range w.shut {
		if one.meant {
			said = append(said, one.line(lang))
		}
	}

	if len(said) > 0 {
		said = append(said, never.in(lang))
	}

	if len(w.older) > 0 {
		waits(earlier, w.older)
		said = append(said, notNow.in(lang))
	}

	if len(w.other) > 0 {
		waits(another, w.other)
		said = append(said, fromTheRead.in(lang))
	}

	return strings.Join(said, " ")
}

// line says why nothing of a document that was opened is known.
func (d shutDocument) line(lang string) string {
	name := quotedNames([]string{d.name}, lang)

	if lang == "bg" {
		switch d.why {
		case store.ReasonNoText:
			return "В документа " + name + " няма текст, който мога да прочета (може да е сканиран)."
		case store.ReasonLocked:
			return "Документът " + name + " е защитен с парола и не е прочетен."
		}

		return "Документът " + name + " не можа да бъде отворен и не е прочетен."
	}

	switch d.why {
	case store.ReasonNoText:
		return "There is no text in the document " + name + " that I can read (it may be a scan)."
	case store.ReasonLocked:
		return "The document " + name + " is protected with a password and has not been read."
	}

	return "The document " + name + " could not be opened and has not been read."
}

// all is every document the question may be about.
func (w waitingDocuments) all() []string { return slices.Concat(w.meant, w.near) }

// note tells the model which documents it has not seen, or not as they are
// now. Their names are somebody else's words, so each is quoted.
func (w waitingDocuments) note() string {
	return w.told("Not read, so nothing in them is known to you: ",
		". If the answer may be in one of them, say that it has not been read and give no figure, date or name as if it were.")
}

// toldAtWork is note for the model that does a job: it can open them.
func (w waitingDocuments) toldAtWork() string {
	return w.told("Not read when this job began, so nothing in them is known to you: ",
		". Open one with a tool before you use anything from it; if you cannot, say so and give no figure, date or name as if it were from there.")
}

func (w waitingDocuments) told(first, then string) string {
	quoted := func(names []string) []string {
		var out []string
		for _, n := range firstFew(names) {
			out = append(out, fmt.Sprintf("%q", n))
		}

		if more := len(names) - len(out); more > 0 {
			out = append(out, fmt.Sprintf("and %d more", more))
		}

		return out
	}

	var said []string

	names := quoted(w.all())
	for _, one := range w.shut {
		names = append(names, fmt.Sprintf("%q (it cannot be read)", one.name))
	}

	if len(names) > 0 {
		said = append(said, first+strings.Join(names, ", ")+then)
	}

	if len(w.older) > 0 {
		said = append(said, "Known to you only in an earlier version, and saved again since: "+strings.Join(quoted(w.older), ", ")+
			". What you were shown of it may be out of date.")
	}

	if len(w.other) > 0 {
		said = append(said, "There is another document of this name that has not been read: "+strings.Join(quoted(w.other), ", ")+".")
	}

	return strings.Join(said, " ")
}

// unreadAtWork is what is said of the documents a job is about that are not
// read, after an attempt to read them (tasks.Conductor.Unread).
func (b *Brain) unreadAtWork(ctx context.Context, request string) (said, told string) {
	w := b.waitingFor(ctx, request)
	if said = w.atWork(proof.Language(request)); said == "" {
		return "", ""
	}

	// Only what it names: a word shared with a name is not said to anybody.
	w.near = nil

	return said, w.toldAtWork()
}

// say puts what the program says about what was not read on an answer: the
// line above it is the program's own (Result.Account), so the model is not
// given it later as words of its own.
func (w waitingDocuments) say(result *agent.Result, lang string, sources []cite.Source) {
	above := w.above(lang)
	if above == "" {
		result.Reply = w.said(result.Reply, lang, sources)

		return
	}

	own := strings.TrimSpace(strings.TrimPrefix(result.Reply, result.Account))
	result.Account = strings.TrimSpace(above + "\n\n" + result.Account)
	result.Reply = result.Account + "\n\n" + own
}

// said is the answer with what the program says about what was not read:
// above it (above), or one line under it when something was asked, the answer
// has no source, and a document that was not read shares a word with it.
func (w waitingDocuments) said(reply, lang string, sources []cite.Source) string {
	if above := w.above(lang); above != "" {
		return above + "\n\n" + reply
	}

	sourced := slices.ContainsFunc(sources, func(s cite.Source) bool { return s.Cited })
	if !w.question || sourced || len(w.near)+len(w.shut) == 0 {
		return reply
	}

	bg := lang == "bg"

	var line string

	if len(w.near) > 0 {
		line = "Not read yet: " + quotedNames(w.near, lang) + "."
		if bg {
			line = "Още непрочетено: " + quotedNames(w.near, lang) + "."
		}
	}

	for _, one := range w.shut {
		line = strings.TrimSpace(line + " " + one.line(lang))
	}

	if bg {
		return reply + "\n\n" + line + " Ако отговорът е там, горното не идва от него."
	}

	return reply + "\n\n" + line + " If the answer is there, what is above does not come from it."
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

	list := strings.Join(out, ", ")

	if more := len(names) - len(out); more > 0 && lang == "bg" {
		list += fmt.Sprintf(" и още %d", more)
	} else if more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	}

	return list
}
