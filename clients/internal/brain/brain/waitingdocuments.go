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
 * compared with the question. One the question may be about is read there and
 * then, which for most is a moment. When it cannot be, and the question
 * clearly names it ("in the document Prices 2027"), the program answers and
 * no model: that the document waits, and no figure. A small model asked about
 * a price it was never shown says one (26.12.2026: 10,000 leva for a job of
 * 180 euro), and no sentence in its instructions stops it.
 *
 * In every other case the model answers from what it has, is told what
 * nobody has read, and the program adds one line that says so. The program
 * never answers for a file that will not become readable by waiting (a scan,
 * an empty or a locked one): "Put milk on my shopping list" was refused for
 * as long as an empty "shopping list.txt" was there (review, 26.12.2026).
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
	named []string // the question clearly names them
	near  []string // it shares a word with their name

	// meant is whether one of near is likely the document that is meant.
	meant bool

	// shut is a document whose whole name is in the question and that was
	// opened and gave no words, and why (a store.Reason word); empty when
	// there is none, or when another one of that name was read. shutNamed is
	// whether it is likely the one that is meant.
	shut, why string
	shutNamed bool

	// question is whether something is asked, as against said or told.
	question bool

	// paused is whether they wait because the reading is paused.
	paused bool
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

	for _, path := range about {
		if how[path] == named {
			out.named = append(out.named, filepath.Base(path))
		} else {
			out.near = append(out.near, filepath.Base(path))
			out.meant = out.meant || how[path] == meant
		}
	}

	if len(out.named) == 0 {
		out.shut, out.why, out.shutNamed = b.shut(m)
	}

	return out
}

// shut is the document of the index whose whole name is in a message and that
// holds nothing: a scan with no text, a locked file, one that would not open.
func (b *Brain) shut(m message) (name, why string, clearly bool) {
	known, err := b.DB.IndexedDocuments(docindex.Model)
	if err != nil {
		return "", "", false
	}

	guide := b.isShippedGuide()

	for _, k := range known {
		base := filepath.Base(k.Path)

		how := m.names(base)
		if how < whole || guide(k.Path) || b.hiddenPassage(k.Path) {
			continue
		}

		if k.Passages > 0 {
			return "", "", false
		}

		name, why, clearly = base, k.Reason, how >= meant
	}

	return name, why, clearly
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
	near            // a word of the name that is not a number
	whole           // every word of it, somewhere in the question
	meant           // beside "document" or "file", or in quotes: likely the document
	named           // nothing but the document
)

// message is what was said, as names are looked for in it.
type message struct {
	lower string
	words []word
}

// word is a word of it, its stem ("" for the small words every sentence
// has), and whether only space or quotation marks stand between it and the
// word before.
type word struct {
	said, stem string
	joined     bool
}

func heard(text string) message {
	m := message{lower: strings.ToLower(text)}

	var said, between strings.Builder

	end := func() {
		if said.Len() == 0 {
			return
		}

		w := word{said: said.String(), joined: len(m.words) > 0 && !strings.ContainsAny(between.String(), ".,;:?!()\n")}
		if stems := passages.Terms(w.said); len(stems) == 1 {
			w.stem = stems[0]
		}

		m.words = append(m.words, w)
		said.Reset()
		between.Reset()
	}

	for _, r := range m.lower {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			said.WriteRune(r)

			continue
		}

		end()
		between.WriteRune(r)
	}

	end()

	return m
}

/*
 * names compares a file's name with what was said.
 *
 * Named is only what cannot be an ordinary phrase, because the program then
 * refuses to let a model guess: the file name with its ending; or the whole
 * name of two words or more, as it is written, in quotation marks or right
 * beside "document" or "file" as a noun ("in the document Prices 2027", "our
 * Prices 2027 file"). A name of one word never: "How do I file a complaint?"
 * is not about "Complaint.docx", nor "What documents does a contract need?"
 * about "Contract.docx" (second review, 26.12.2026).
 *
 * Meant is the same loosely, and only puts a line under the answer.
 */
func (m message) names(name string) closeness {
	stem := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	written := heard(stem).words

	if holdsName(m.lower, strings.ToLower(name)) ||
		len(written) > 1 && (quotes(m.lower, stem) || m.besideNoun(written)) {
		return named
	}

	terms := passages.Terms(stem)
	if len(terms) == 0 {
		return apart
	}

	if quotes(m.lower, stem) || m.besideWord(terms) {
		return meant
	}

	all, some := true, false

	for _, t := range terms {
		there := slices.ContainsFunc(m.words, func(w word) bool { return w.stem == t })
		all = all && there
		some = some || there && strings.Trim(t, "0123456789") != ""
	}

	switch {
	case all && some:
		return whole
	case some:
		return near
	}

	return apart
}

// besideNoun is whether the name stands whole, in order and with its small
// words, right after or right before "document" or "file" as a noun.
func (m message) besideNoun(name []word) bool {
	for i := 0; i+len(name) <= len(m.words); i++ {
		together := true
		for n, w := range name {
			together = together && m.words[i+n].said == w.said && (n == 0 || m.words[i+n].joined)
		}

		if !together {
			continue
		}

		// "the document Prices 2027"
		if i > 0 && m.words[i].joined && m.noun(i-1, i-2) {
			return true
		}

		// "our Prices 2027 document": what stands before the name says
		// whether the word is a noun.
		if after := i + len(name); after < len(m.words) && m.words[after].joined && m.noun(after, i-1) {
			return true
		}
	}

	return false
}

/*
 * noun is whether the word at is "document" or "file" as a noun, one
 * certain one, judged by the word before (at the place before). In English
 * both are verbs too; in Bulgarian the definite forms are enough.
 */
func (m message) noun(at, before int) bool {
	said, was := m.words[at].said, ""
	if before >= 0 {
		was = m.words[before].said
	}

	switch said {
	case "document", "file":
		switch was {
		case "does":
			// "What does document Prices 2027 say?", and not "Why does
			// document version control matter?".
			return slices.ContainsFunc(m.words, func(w word) bool { return sayWords[w.said] })
		case "s":
			// "Anna's document", and not "let's file", "what's file sharing".
			return before > 0 && !shortened[m.words[before-1].said]
		}

		return certainOne[was]
	case "документа", "документът", "файла", "файлът":
		return true
	case "документ", "файл":
		return certainOneBG[was] || strings.HasSuffix(was, "ия") || strings.HasSuffix(was, "ият")
	}

	return false
}

// The words before "document" or "file" that make it one certain document.
var (
	certainOne   = wordSet(`the this that our my your his her their its in from of per new latest last`)
	certainOneBG = wordSet(`по от в във из според този тоя моя моят твоя твоят своя казва гласи посочва`)

	// shortened are the words after which "'s" is "is" or "us".
	shortened = wordSet(`let what that it who how where when why here there he she`)
)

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

// askWords are the words that ask, wherever they stand, and askFirst those
// that ask at the beginning only.
var (
	askWords = wordSet(`колко какво каква какъв какви кога къде защо what which who whose when where why how ли`)
	askFirst = wordSet(`кой коя кое кои как дали има is are does do did can could`)
)

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(words) {
		set[w] = true
	}

	return set
}

// asksSomething is whether a message wants to know something that may be in
// a document: a question mark, a question word, or an order to tell. Not a
// task, a reminder or a statement, and not a question about the file itself.
func asksSomething(text string) bool {
	words := bareWords(text)
	if len(words) == 0 || orders(text) || aboutTheFile(text) {
		return false
	}

	at := afterPoliteness(words)
	first := words[min(at, len(words)-1)]

	// "Remind me what fitting costs" asks; "remind me to give Ivan the
	// document" and "remind me when it arrives" do not.
	if remindWords[first] {
		for _, w := range words[at+1:] {
			if !toMe[w] && !politeWords[w] {
				return askWords[w] && w != "when"
			}
		}

		return false
	}

	if strings.Contains(text, "?") {
		return true
	}

	if noteWords[first] {
		return false
	}

	return askFirst[words[0]] || slices.ContainsFunc(words, func(w string) bool { return askWords[w] }) || tells(text)
}

func bareWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// afterPoliteness is where the first word is that is not politeness.
func afterPoliteness(words []string) int {
	for i, w := range words {
		if !politeWords[w] {
			return i
		}
	}

	return len(words)
}

var (
	// tellWords ask with an order: what they want is in the document.
	tellWords = wordSet(`tell give show summarise summarize read quote explain
		кажи кажете казвай дай дайте покажи покажете обобщи обобщете резюмирай резюмирайте прочети прочетете
		цитирай цитирайте обясни обяснете
		кажеш дадеш дадете покажеш обобщиш резюмираш прочетеш цитираш обясниш`)

	// giveWords of them hand over a thing as well as an answer.
	giveWords = wordSet(`give show read дай дайте покажи покажете прочети прочетете дадеш дадете покажеш прочетеш`)

	// lookWords ask when what is looked for is in a document ("find the
	// price in the document ..."), and are a task when it is the document.
	lookWords = wordSet(`find check look list search намери намерете провери проверете виж вижте изброй избройте потърси потърсете`)

	// wantWords ask for a thing ("I need the price"), and knowWords what one
	// wants to do with an answer ("I want to know").
	wantWords = wordSet(`need want искам трябва`)
	knowWords = wordSet(`know see learn знам зная видя разбера науча`)

	toMe   = wordSet(`me us ми ни`)
	theirs = wordSet(`му ѝ й им ги ти ви`)

	// noteWords begin what is only told, and remindWords a reminder.
	noteWords   = wordSet(`remember note запомни запомнете отбележи отбележете`)
	remindWords = wordSet(`remind напомни напомнете напомниш напомняй`)

	// orderWords begin an order about a file itself, for which it need not
	// have been read.
	orderWords = wordSet(`delete remove move rename copy send mail email open print attach
		изтрий изтрийте изтриеш изтриете изтрия премести преместете преместиш преместите преместя
		преименувай преименувайте преименуваш преименувате копирай копирайте копираш копирате
		изпрати изпратете изпратиш изпратите изпратя прати пратете пратиш отвори отворете отвориш отворите отворя
		разпечатай разпечатайте разпечаташ прикачи прикачете прикачиш`)

	// writeWords begin a task of writing: the model does it, and a line
	// under it says what it had not read.
	writeWords = wordSet(`write draft create make prepare compose translate add put save
		напиши напишете напишеш напиша състави съставете съставиш създай създайте създадеш
		направи направете направиш подготви подгответе подготвиш преведи преведете преведеш добави добавете добавиш
		запиши запишете запишеш сложи сложете`)

	// politeWords may stand before any of these.
	politeWords = wordSet(`please can could would you i want need to me hi hello hey ok okay thanks
		моля можеш може можете ли да би бихте искам трябва ми здравей здравейте здрасти привет благодаря`)

	// articles may stand between a word and "document".
	articles = wordSet(`the a an this that our my your his her their its new latest last
		този тоя нашия вашия моя твоя своя новия последния`)
)

/*
 * orders is whether a message is a task and no question: its first word that
 * is not politeness is one of an order about a file ("Can you delete the
 * document Prices 2027?") or of writing ("Write an offer from ..."). An order
 * about a file that also wants to know something ("open it and tell me the
 * price") is a question.
 */
func orders(text string) bool {
	words := bareWords(text)

	at := afterPoliteness(words)
	if at == len(words) {
		return false
	}

	return orderWords[words[at]] && !tells(text) || writeWords[words[at]]
}

/*
 * tells is whether a message orders an answer: one of its parts, politeness
 * left out, begins with a word like "tell" or "summarise", with "find" and
 * where to look, or with what its person needs. The word anywhere else says
 * nothing: "Ivan needs the document", "I will show them the document".
 */
func tells(text string) bool {
	first := true

	for _, words := range parts(text) {
		if afterPoliteness(words) == len(words) {
			continue // "Hello,"
		}

		if partTells(words, first) {
			return true
		}

		first = false
	}

	// In Bulgarian this can be nothing but an order, wherever it stands.
	words := bareWords(text)
	for i := range len(words) - 1 {
		if imperative[words[i]] && (words[i+1] == "ми" || words[i+1] == "ни") {
			return true
		}
	}

	return false
}

var imperative = wordSet(`кажи кажете дай дайте покажи покажете обясни обяснете прочети прочетете`)

// parts is the words of a message between its marks and "and".
func parts(text string) [][]string {
	var out [][]string

	for _, piece := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(".,;:!?\n", r) }) {
		var part []string

		for _, w := range bareWords(piece) {
			if w == "and" || w == "then" || w == "и" {
				out, part = append(out, part), nil

				continue
			}

			part = append(part, w)
		}

		out = append(out, part)
	}

	return slices.DeleteFunc(out, func(p []string) bool { return len(p) == 0 })
}

// partTells is tells for one part; first is whether it is the first one that
// says something.
func partTells(words []string, first bool) bool {
	at := afterPoliteness(words)
	word, rest := words[at], words[at+1:]

	// What its person wants, does ("I want to ..."), or asks the assistant
	// to do ("... you to ...").
	var wants, does, own bool

	for _, w := range words[:at] {
		switch {
		case wantWords[w]:
			wants = true
		case w == "to" || w == "да":
			does = true
		case w == "i":
			own = true
		case w == "you":
			own = false
		}
	}

	switch {
	case wants && !does:
		// A thing: the price, and not the document, or that somebody does
		// something, or what somebody else needs ("трябва му").
		return !theirs[word] && !startsWithDocument(words[at:]) && !slices.Contains(rest, "to") && !slices.Contains(rest, "да")
	case wants && knowWords[word]:
		return !startsWithDocument(rest)
	case own:
		return false // "I read the document", "I need to give it to Ivan"
	case tellWords[word]:
		return first || !giveWords[word] || len(rest) > 0 && toMe[rest[0]]
	case lookWords[word]:
		return first && !startsWithDocument(rest) && !startsClause(rest) && inADocument(rest)
	}

	return false
}

func startsWithDocument(words []string) bool {
	for _, w := range words {
		if !articles[w] {
			return documentWord[w]
		}
	}

	return false
}

func startsClause(words []string) bool { return len(words) > 0 && clauseWords[words[0]] }

// inADocument is whether "in the document" or the like is among the words.
func inADocument(words []string) bool {
	for i, w := range words {
		if fromWords[w] && startsWithDocument(words[i+1:]) {
			return true
		}
	}

	return false
}

var (
	clauseWords = wordSet(`that if whether че дали`)
	fromWords   = wordSet(`in from of per в във от из по според`)
)

/*
 * aboutTheFile is whether a question is about a file itself and not about
 * what is in it: where it is, when it was added, whether it was read. The
 * answer to that does not wait for the reading.
 */
func aboutTheFile(text string) bool {
	all := bareWords(text)

	asking := 0

	for _, w := range all {
		if sayWords[w] {
			return false
		}

		if askWords[w] && w != "ли" {
			asking++
		}
	}

	if asking > 1 || tells(text) {
		return false
	}

	// What is left without the small words between.
	words := slices.DeleteFunc(slices.Clone(all), func(w string) bool { return fileGlue[w] || articles[w] })
	if len(words) < 2 {
		return false
	}

	begins := all[0]

	switch {
	case words[0] == "where" || words[0] == "къде":
		return documentWord[words[1]] || len(words) > 2 && fileDone[words[1]] && documentWord[words[2]]
	case words[0] == "when" || words[0] == "who" || words[0] == "кога" || words[0] == "кой":
		return documentWord[words[1]] && slices.ContainsFunc(words[2:], func(w string) bool { return fileDone[w] }) ||
			len(words) > 2 && fileDone[words[1]] && documentWord[words[2]]
	case asking > 0:
		return false
	}

	return fileDone[words[0]] && documentWord[words[1]] && (fileAsk[begins] || fileDoneBG[words[0]])
}

var (
	// fileDone is what is done with a file, not with what it says.
	fileDone = wordSet(`read open opened receive received get got see seen find found add added upload uploaded put
		save saved store stored delete deleted move moved change changed copy copied print printed
		прочете прочетохте прочел прочела прочели чел чела чели отворихте отворил получи получихте получил получен
		добави добавихте добавил добавен качи качихте качил качен промени променил променен записа записан изтри изтрит
		премести преместен намери сложи сложен`)

	fileDoneBG = wordSet(`прочете прочетохте прочел прочела прочели чел чела чели отворихте отворил
		получихте получил добавихте добавил качихте качил`)

	fileAsk = wordSet(`did have has had was were is are`)

	fileGlue = wordSet(`is are was were did do have has had been you we i already yet just still ever hi hello hey please
		е са беше бе бяха се си ли ти вие вече още съм сте`)

	// sayWords are about what a document says.
	sayWords = wordSet(`say says said state states mention mentions show shows tell tells contain contains
		казва пише споменава гласи съдържа посочва`)
)

// asked is whether the question is about what is in a document that waits and
// will be read, so there is nothing to answer it from yet.
func (w waitingDocuments) asked() bool { return w.question && len(w.named) > 0 }

// answer is what the person is told then.
func (w waitingDocuments) answer(lang string) string {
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

// shutLine says why nothing of a document that was opened is known.
func (w waitingDocuments) shutLine(lang string) string {
	name := quotedNames([]string{w.shut}, lang)

	if lang == "bg" {
		switch w.why {
		case store.ReasonNoText:
			return "В документа " + name + " няма текст, който мога да прочета (може да е сканиран)."
		case store.ReasonLocked:
			return "Документът " + name + " е защитен с парола и не е прочетен."
		}

		return "Документът " + name + " не можа да бъде отворен и не е прочетен."
	}

	switch w.why {
	case store.ReasonNoText:
		return "There is no text in the document " + name + " that I can read (it may be a scan)."
	case store.ReasonLocked:
		return "The document " + name + " is protected with a password and has not been read."
	}

	return "The document " + name + " could not be opened and has not been read."
}

// all is every document the question may be about.
func (w waitingDocuments) all() []string { return slices.Concat(w.named, w.near) }

// note tells the model which documents it has not seen. Their names are
// somebody else's words, so each is quoted.
func (w waitingDocuments) note() string {
	var names []string
	for _, n := range firstFew(w.all()) {
		names = append(names, fmt.Sprintf("%q", n))
	}

	if w.shut != "" {
		names = append(names, fmt.Sprintf("%q (it cannot be read)", w.shut))
	}

	if len(names) == 0 {
		return ""
	}

	return "Not read, so nothing in them is known to you: " + strings.Join(names, ", ") +
		". If the answer may be in one of them, say that it has not been read and give no figure, date or name as if it were."
}

/*
 * said is the answer with one line on what was not read, written by the
 * program because the model was only asked to. When something was asked, or
 * the document was clearly named; not under an answer that has a source,
 * unless the document was clearly named.
 */
func (w waitingDocuments) said(reply, lang string, sources []cite.Source) string {
	clearly := len(w.named) > 0 || w.meant || w.shutNamed
	sourced := slices.ContainsFunc(sources, func(s cite.Source) bool { return s.Cited })

	if !clearly && (!w.question || sourced) || len(w.all()) == 0 && w.shut == "" {
		return reply
	}

	bg := lang == "bg"

	var line string

	if len(w.all()) > 0 {
		line = "Not read yet: " + quotedNames(w.all(), lang) + "."
		if bg {
			line = "Още непрочетено: " + quotedNames(w.all(), lang) + "."
		}
	}

	if w.shut != "" {
		line = strings.TrimSpace(line + " " + w.shutLine(lang))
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

	return strings.Join(out, ", ")
}
