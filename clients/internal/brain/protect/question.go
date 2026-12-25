package protect

import (
	"encoding/json"
	"os"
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
}

// mostAlso is how many more places one card names. A call with more of them
// is refused by its tool for the rest.
const mostAlso = 5

/*
 * Met is InArguments with everything the question has to say.
 *
 * One protected thing at a time is asked about, and the yes is remembered, so
 * a call that names two is asked about twice and then goes. A yes that is for
 * once only never gets that far: the first place would be asked about for
 * ever. So when any place in the call is of that kind, the card names them
 * all, and one yes is for all it names.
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

		if first {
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

	if len(met.Also) > mostAlso {
		met.Also = met.Also[:mostAlso]
	}

	return met, !first
}

// Explain is the question about it, in a language.
func (m Meeting) Explain(what, lang string) string {
	card := ExplainIn(what, m.Path, m.Rule, lang)
	also, to := " Also: ", leadsTo

	if lang == "bg" {
		also, to = " Също и: ", leadsToBG
	}

	for _, path := range m.Also {
		card += also + path + "." + leads(path, to)
	}

	return card
}

// Yes is what an approval is good for, by what its card named (in English):
// what is to be remembered, and what is allowed for this once.
func (m Meeting) Yes(card string) (remember, once []string) {
	for _, path := range append([]string{m.Path}, m.Also...) {
		if !NamedOn(card, path) {
			continue
		}

		if place, keep := kept(path); keep {
			remember = append(remember, place)
		} else {
			once = append(once, path)
		}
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
	return question(what, path, r, r.What, r.Why, words{
		text: "the text mentions %s", some: "a protected place", leads: leadsTo})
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

	return question(what, path, r, bg[0], bg[1], words{
		text: "в текста се споменава %s", some: "защитено място", leads: leadsToBG})
}

type words struct{ text, some, leads string }

const (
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
		if place = mentioned(path, r); place == "" {
			place = in.some
		}

		place, to = strings.Replace(in.text, "%s", place, 1), ""
	}

	if strings.TrimSpace(name) == "" {
		return what + ": " + place + to
	}

	if utf8.RuneCountInString(what)+utf8.RuneCountInString(place) > shortQuestion {
		return name + ". " + why + " " + what + ": " + place + "." + to
	}

	if r.ID == "yours" || rulesBG[r.ID][0] != name {
		name = strings.ToLower(name)
	} else {
		name = lowerFirst(name)
	}

	return what + ": " + place + " (" + name + "). " + why + to
}

// NamedOn is whether a card, in English, named a protected place: the path
// and, for a link, where it leads now. A yes is good for no other. A text is
// no place: the yes to one is for that very text.
func NamedOn(card, path string) bool {
	return isText(path) || (strings.Contains(card, path) && strings.Contains(card, leads(path, leadsTo)))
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

	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, `\`) || strings.HasPrefix(s, "~") || (len(s) > 2 && s[1] == ':') {
		return false
	}

	// Its place would have to be said.
	if leads(s, leadsTo) != "" {
		return false
	}

	for _, word := range strings.Fields(s) {
		if word = bare(word); word != "" && heldAsWords(word, "") {
			return true
		}
	}

	return false
}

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
