package protect

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

/*
 * The question about a protected place, and what a yes to it is good for.
 */

// Meeting is what a call was found to hold: the first protected thing, and
// the other places its card has to name (see Met).
type Meeting struct {
	Path string
	Rule Rule
	Also []string

	// More is how many further places there are than the card names.
	More int

	// Text is a text of the call that mentions a protected place, when Path is
	// a place the call names, and TextRule what holds it.
	Text     string
	TextRule Rule
}

// mostAlso is how many more places one card names. Of the rest it says how many
// there are: a tool with a last check refuses them, a command goes with all.
const mostAlso = 5

/*
 * Met is InArguments with everything the question has to say.
 *
 * One protected thing at a time is asked about, and the yes is remembered, so
 * a call that names two is asked about twice and then goes. A yes that is for
 * once only never gets that far: the first place would be asked about for
 * ever. So when any place in the call is of that kind, the card names them
 * all, and one yes is for all it names.
 *
 * A place is asked about before a text that only mentions one, whatever the
 * call calls them, and both are on the card: the text of a file is "content" and
 * comes before its "path", so the first yes was for the text and the write was
 * then refused (review of 2.0.4, pass 13, note 8).
 */
func Met(raw json.RawMessage) (Meeting, bool) {
	var (
		met   Meeting
		seen  = map[string]bool{}
		once  = false
		first = true
	)

	eachHeld(raw, func(path string, rule Rule) bool {
		if !isText(path) {
			if _, keep := kept(path); !keep {
				once = true
			}
		}

		if isText(path) {
			if met.Text == "" {
				met.Text, met.TextRule = path, rule
			}
		} else if first {
			met.Path, met.Rule, first = path, rule, false
		} else if !seen[path] && !isText(path) {
			met.Also = append(met.Also, path)
		}

		seen[path] = true

		return true
	})

	if !once {
		met.Also = nil
	}

	if more := len(met.Also) - mostAlso; more > 0 {
		met.Also, met.More = met.Also[:mostAlso], more
	}

	// Nothing but a text.
	if first && met.Text != "" {
		met.Path, met.Rule, met.Text, first = met.Text, met.TextRule, "", false
	}

	return met, !first
}

// Explain is the question about it, in a language.
func (m Meeting) Explain(what, lang string) string {
	card := ExplainIn(what, m.Path, m.Rule, lang)
	too, to, more, in := also, leadsTo, " And %d more protected places.", wordsEN

	if lang == "bg" {
		too, to, more, in = " Също и: ", leadsToBG, " И още защитени места: %d.", wordsBG
	}

	for _, path := range m.Also {
		card += too + path + "." + leads(path, to)
	}

	if m.More > 0 {
		card += fmt.Sprintf(more, m.More)
	}

	if m.Text != "" {
		card += too + inText(m.Text, m.TextRule, in) + "."
	}

	return card
}

// Yes is what an approval is good for, by what its card named (in English):
// what is to be remembered, and what is allowed for this once.
func (m Meeting) Yes(card string) (remember, once []string) {
	for n, path := range append([]string{m.Path}, m.Also...) {
		if n == 0 && !asked(card, path, m.Rule) || n > 0 && !says(card, also+path+"."+leads(path, leadsTo)) {
			continue
		}

		if place, keep := kept(path); keep {
			remember = append(remember, place)
		} else {
			once = append(once, path)
		}
	}

	if m.Text != "" && says(card, also+inText(m.Text, m.TextRule, wordsEN)+".") {
		remember = append(remember, m.Text)
	}

	return remember, once
}

/*
 * Explain is the question, written for the person who has to answer it.
 *
 * Four things, because with fewer there is no way to decide: what the brain
 * wants to do, which file, why that file is one it stops at, and, when a link
 * takes it somewhere else, where that is. A prompt that says only "allow
 * access?" teaches people to say yes.
 */
func Explain(what, path string, r Rule) string {
	return question(what, path, r, r.What, r.Why, wordsEN)
}

/*
 * ExplainIn is Explain in a language, for the approval card: the rule's
 * name and reason in Bulgarian are the ones the Privacy page shows
 * ('prv.rule.<id>' in i18n.js).
 */
func ExplainIn(what, path string, r Rule, lang string) string {
	if lang != "bg" {
		return Explain(what, path, r)
	}

	bg := rulesBG[r.ID]

	if r.ID == "yours" {
		bg = [2]string{"Нещо, което сте добавили",
			"Помолихте да ви се казва, преди нещо тук да бъде отворено: " + strings.TrimPrefix(r.Why, yoursWhy)}
	}

	return question(what, path, r, bg[0], bg[1], wordsBG)
}

type words struct{ text, some, leads string }

var (
	wordsEN = words{text: "the text mentions %s", some: "a protected place", leads: leadsTo}
	wordsBG = words{text: "в текста се споменава %s", some: "защитено място", leads: leadsToBG}
)

// inText is what is said of a text in its place: what it mentions.
func inText(text string, r Rule, in words) string {
	place := mentioned(text, r)
	if place == "" {
		place = in.some
	}

	return strings.Replace(in.text, "%s", place, 1)
}

const (
	also      = " Also: "
	leadsTo   = " It leads to %s."
	leadsToBG = " Води до %s."
)

/*
 * shortQuestion is how long what is done and where may be together for the
 * reason to stand behind them. The notice on a phone shows the first 200
 * characters, so behind anything longer the reason would not be seen.
 */
const shortQuestion = 120

func question(what, path string, r Rule, name, why string, in words) string {
	place, to := path, leads(path, in.leads)

	// A text is not repeated, however short: what it mentions is.
	if isText(path) {
		place, to = inText(path, r, in), ""
	}

	if strings.TrimSpace(name) == "" {
		return what + ": " + place + to
	}

	if utf8.RuneCountInString(what)+utf8.RuneCountInString(place) > shortQuestion {
		return ahead(name, why, place) + " " + what + ": " + place + "." + to
	}

	if r.ID == "yours" || rulesBG[r.ID][0] != name {
		name = strings.ToLower(name)
	} else {
		name = lowerFirst(name)
	}

	return what + ": " + place + " (" + name + "). " + why + to
}

// longReason is how long a name and a reason may be together for the place to
// be seen behind them, and placeAhead how much of its end is said before them.
const longReason, placeAhead = 150, 45

/*
 * ahead is the name and the reason, as they stand before a long place. With a
 * long reason the end of the place is said between them, or the notice on a
 * phone would hold the reason and not what it is about (pass 13, note 7).
 */
func ahead(name, why, place string) string {
	if utf8.RuneCountInString(name)+utf8.RuneCountInString(why) <= longReason {
		return name + ". " + why
	}

	if end := []rune(place); len(end) > placeAhead {
		place = "..." + string(end[len(end)-placeAhead:])
	}

	return name + " (" + place + "). " + why
}

/*
 * asked is whether a card, in English, was the question about a protected
 * place: the path, whole, with this reason and, for a link, where it leads
 * now. A yes is good for no other, and on a card about another protected place
 * words of the tool's own that hold this path are no question about it (review
 * of 2.0.4, pass 12, F). A card with no reason on it at all, from an earlier
 * version, is a question about the place it names whole. A text is no place: the
 * yes to one is for that very text.
 */
func asked(card, path string, r Rule) bool {
	if isText(path) {
		return true
	}

	// The two ways question writes it: with the reason behind it, and before.
	short := question("", path, r, r.What, r.Why, wordsEN)
	to := leads(path, leadsTo)

	if to == "" && !givesAReason(card) {
		return namesWhole(card, path)
	}

	if utf8.RuneCountInString(path) > shortQuestion {
		return strings.Contains(card, ahead(r.What, r.Why, path)+" ") && says(card, ": "+path+"."+to)
	}

	return says(card, short) || strings.Contains(card, ahead(r.What, r.Why, path)+" ") && says(card, ": "+path+"."+to)
}

// givesAReason is whether a card says of any protected place why it is one.
func givesAReason(card string) bool {
	return strings.Contains(card, yoursWhy) || slices.ContainsFunc(BuiltIn, func(r Rule) bool { return strings.Contains(card, r.Why) })
}

// namesWhole is whether a path stands in a card as a name of its own, and not
// as the beginning or the end of another.
func namesWhole(card, path string) bool {
	for from := 0; ; {
		at := strings.Index(card[from:], path)
		if at < 0 || path == "" {
			return false
		}

		at += from
		from = at + 1

		before, behind := card[:at], strings.TrimLeft(card[at+len(path):], ".,:;)\"'")
		if (before == "" || strings.ContainsAny(before[len(before)-1:], " \n(\"'")) && (behind == "" || behind[0] == ' ' || behind[0] == '\n') {
			return true
		}
	}
}

// says is whether a card holds these words with nothing behind them that would
// make them others: the rest of a name, or another place it leads to.
func says(card, words string) bool {
	for {
		at := strings.Index(card, words)
		if at < 0 {
			return false
		}

		card = card[at+len(words):]

		if card == "" || (card[0] == ' ' || card[0] == '\n') && !strings.HasPrefix(card, strings.TrimSuffix(leadsTo, "%s.")) {
			return true
		}
	}
}

// LedElsewhere is whether a card was the question about this very path, and it
// said another place it leads to than the one it leads to now.
func LedElsewhere(card, path string) bool {
	named := strings.Contains(card, ": "+path+" (") || strings.Contains(card, ": "+path+".")

	return named && (strings.Contains(card, strings.TrimSuffix(leadsTo, "%s.")) || leads(path, leadsTo) != "")
}

/*
 * isText is whether what met a rule is words with a path among them and not a
 * path: a file to be written, a message, a command. A path can have blanks in
 * it, so one line is a text only when it does not begin as a whole path does
 * and one of its words meets a rule alone.
 */
func isText(s string) bool {
	s = strings.TrimSpace(s)

	if len(s) > longestPath {
		return true
	}

	if !strings.ContainsAny(s, " \t\n\r") {
		return false
	}

	if _, err := os.Lstat(s); err == nil {
		return false
	}

	if strings.ContainsAny(s, "\n\r") {
		return true
	}

	// Its place would have to be said.
	if leads(s, leadsTo) != "" {
		return false
	}

	/*
	 * What begins as a whole path does is one, blanks and all, unless another
	 * path begins behind a blank in it and is what a rule holds: a line of a
	 * script that starts with a comment (pass 13, note 1). A name to be made
	 * in a folder that is there is a path in any case.
	 */
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, `\`) || strings.HasPrefix(s, "~") || (len(s) > 2 && s[1] == ':') {
		if isFolder(filepath.Dir(s)) {
			return false
		}

		for _, found := range anotherPath.FindAllStringSubmatch(s, -1) {
			if word := bare(found[1]); word != "" && heldAsWords(word, "") {
				return true
			}
		}

		return false
	}

	for _, word := range strings.Fields(s) {
		if word = bare(word); word != "" && heldAsWords(word, "") {
			return true
		}
	}

	return false
}

// anotherPath is a whole path that begins behind a blank, perhaps in quotes or
// brackets.
var anotherPath = regexp.MustCompile(`\s(?:[^\s/~\\]*["'(=])?((?:/[^\s/*]|~/|[A-Za-z]:\\)\S*)`)

const (
	// mostWords is how many words of a text are looked through for the
	// place to be named, and longestNamed how long that place may be.
	mostWords    = 20_000
	longestNamed = 100
)

// mentioned is the place in a text that a rule holds, or nothing when none is
// found or it is too long to be said.
func mentioned(text string, r Rule) string {
	for n := 0; n < mostWords; n++ {
		text = strings.TrimLeft(text, " \t\r\n")
		if text == "" {
			return ""
		}

		end := strings.IndexAny(text, " \t\r\n")
		if end < 0 {
			end = len(text)
		}

		word := bare(text[:min(end, 4*longestNamed)])

		if end <= 4*longestNamed && word != "" && len(word) <= longestNamed && utf8.ValidString(word) && heldAsWords(word, r.ID+"\x00"+r.Why) {
			return word
		}

		text = text[end:]
	}

	return ""
}

// bare is a word without the signs a text puts around it.
func bare(word string) string {
	return strings.TrimRight(strings.Trim(word, "\"'`()[]{}<>,;:*"), ".!?")
}

// heldAsWords is whether a word meets a rule, or any with none given, by its
// letters alone: nothing on the disk is looked at.
func heldAsWords(word, rule string) bool {
	held := false

	eachRuleOf(word, "", false, func(r Rule) bool {
		held = rule == "" || r.ID+"\x00"+r.Why == rule

		return !held
	})

	return held
}
