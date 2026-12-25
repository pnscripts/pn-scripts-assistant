package protect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"
)

/*
 * Finding the protected thing in a tool call.
 *
 * Every tool names its argument differently — path, file, directory, folder —
 * and a list of which tool uses which name would be a list to keep up to date
 * and to get wrong. So the arguments are searched rather than interpreted:
 * every string in them is checked, whatever it is called.
 *
 * The bias is deliberate. A string that merely looks like a protected path
 * produces a question, and a question is answered in two seconds and then
 * remembered; the other kind of mistake is a credentials file read silently.
 */

// InArguments finds the first protected path a tool call names.
func InArguments(raw json.RawMessage) (path string, rule Rule, ask bool) {
	eachHeld(raw, func(p string, r Rule) bool {
		path, rule, ask = p, r, true

		return false
	})

	return path, rule, ask
}

// eachHeld says every protected thing a call names, the first one first,
// until say answers false.
func eachHeld(raw json.RawMessage, say func(string, Rule) bool) {
	var anything any

	if err := json.Unmarshal(raw, &anything); err != nil {
		return
	}

	args, _ := anything.(map[string]any)
	folders := foldersOf(args)

	alone := func(path string, rule Rule) bool {
		return askedFromAFolder(path, rule, folders) || say(path, rule)
	}

	if walk(anything, alone) {
		fromItsFolder(args, folders, say)
	}
}

// foldersOf are the folders a call names in full, that are there.
func foldersOf(args map[string]any) (folders []string) {
	for _, key := range sortedKeys(args) {
		if folder, _ := args[key].(string); len(folder) <= longestWord && filepath.IsAbs(folder) && isFolder(folder) {
			folders = append(folders, folder)
		}
	}

	return folders
}

/*
 * askedFromAFolder is whether a relative path that meets a rule is asked about,
 * or was, as the place it is in the folder of its call: ".env" in a project is
 * the project's, and one yes is enough for it (review of 2.0.4, pass 12, C).
 * Only where the short path is no file of its own seen from the folder this
 * program runs in: a tool that read it so would open that one.
 */
func askedFromAFolder(path string, rule Rule, folders []string) bool {
	if len(folders) == 0 || len(relativeWords(path, nil)) == 0 {
		return false
	}

	// "my proj/.env" is a path where there is such a folder, and else words
	// (pass 13, note 6).
	if isText(path) {
		if folders = slices.DeleteFunc(slices.Clone(folders), func(folder string) bool {
			joined := filepath.Join(folder, path)
			_, err := os.Lstat(joined)

			return err != nil && (filepath.Dir(path) == "." || !isFolder(filepath.Dir(joined)))
		}); len(folders) == 0 {
			return false
		}
	}

	if _, linked := ledTo(path); linked {
		return false
	}

	if _, err := os.Lstat(path); err == nil {
		return false
	}

	for _, folder := range folders {
		joined, same := filepath.Join(folder, path), false

		eachRule(joined, func(r Rule) bool {
			same = r.ID == rule.ID && r.Why == rule.Why

			return !same
		})

		if same && (WasAllowed(joined) || !coveredBy(joined, folder)) {
			return true
		}
	}

	return false
}

// coveredBy is whether the yes to a folder is one to a place too: it is in it,
// by the same rules.
func coveredBy(place, folder string) bool {
	_, held := AskAnyway(folder)

	return held && Within(place, folder) && HeldAlike(place, folder)
}

/*
 * fromItsFolder asks about the relative words of a call as its tool will read
 * them: counted from the folder the call names ("project", "dir"), and not
 * from the one this program runs in, which is how walk reads them. So "out"
 * in a project where "out" is a link to a protected folder is that folder,
 * and "../brain/x" is what it leads to. The path given back is the whole one,
 * so the yes that is kept is for that place and not for the word "out"
 * wherever it stands.
 *
 * Only for words short enough to be a path, and only beside a folder that is
 * there: a file's content and a message are not walked.
 */
func fromItsFolder(args map[string]any, folders []string, say func(string, Rule) bool) {
	if len(folders) == 0 {
		return
	}

	var words []string

	for _, key := range sortedKeys(args) {
		words = relativeWords(args[key], words)
	}

	// The same word again is the same place.
	seen := map[string]bool{}
	words = slices.DeleteFunc(words, func(word string) bool {
		again := seen[word]
		seen[word] = true

		return again
	})

	for _, folder := range folders {
		_, held := AskAnyway(folder)
		names := namesIn(folder)

		for _, word := range words {
			// Nearly every word of a long call is the name of nothing.
			if names != nil && names(word) {
				continue
			}

			// As a tool that joins the two opens it, and as the system
			// reads it, which is not the same behind a link (realPath).
			joined := filepath.Join(folder, word)
			written := strings.TrimRight(folder, `/\`) + string(filepath.Separator) + word

			for _, one := range []struct{ path, judged string }{
				{joined, joined},
				// By the place and not by the text: "acme/../lib" has
				// the word of a rule in it and is not under it.
				{written, realPath(written)},
			} {
				rule, ask := Ask(one.judged)
				if !ask || WasAllowed(one.path) {
					continue
				}

				// Its folder was asked about and allowed, and that yes
				// was for what is in it by the same rules.
				if held && coveredBy(one.judged, folder) {
					continue
				}

				if !say(one.path, rule) {
					return
				}

				break
			}
		}
	}
}

/*
 * namesIn answers for a folder whether a word is a plain name of nothing in
 * it, under no rule there: the real place is then the folder's own with the
 * name behind it, and one look at the disk is enough. Every other word is
 * walked name by name, and a call of 60 000 took ten seconds of it (review of
 * 2.0.4, pass 11, finding 11).
 */
func namesIn(folder string) func(word string) bool {
	real := realPath(folder)
	if !filepath.IsAbs(real) || strings.Contains(folder, "..") {
		return nil
	}

	return func(word string) bool {
		if word == "." || word == ".." || strings.ContainsAny(word, `/\:`) {
			return false
		}

		place, joined := filepath.Join(real, word), filepath.Join(folder, word)

		if _, err := os.Lstat(place); err == nil {
			return false
		}

		free := true

		eachRuleOf(joined, place, place != joined, func(Rule) bool {
			free = false

			return false
		})

		return free
	}
}

// longestWord is how long a word of a call may be and still be read as a
// path from its folder. Longer ones are texts.
const longestWord = 1024

// relativeWords adds the strings of a call that can be a path from a folder.
func relativeWords(value any, words []string) []string {
	switch v := value.(type) {
	case string:
		if v != "" && len(v) <= longestWord && !strings.ContainsAny(v, "\n\x00") && !filepath.IsAbs(v) {
			words = append(words, v)
		}
	case []any:
		for _, item := range v {
			words = relativeWords(item, words)
		}
	case map[string]any:
		for _, key := range sortedKeys(v) {
			words = relativeWords(v[key], words)
		}
	}

	return words
}

// walk says what a value holds, and whether it was let go to the end.
func walk(value any, say func(string, Rule) bool) bool {
	switch v := value.(type) {
	case string:
		if r, ask := Ask(v); ask {
			return say(v, r)
		}

	case []any:
		for _, item := range v {
			if !walk(item, say) {
				return false
			}
		}

	case map[string]any:
		/*
		 * In a settled order, so the same call asks the same question twice.
		 *
		 * Go randomises map iteration, so a call naming two protected files
		 * would name one of them in the prompt on Tuesday and the other on
		 * Wednesday — and a prompt that says something different each time
		 * about the same request is one nobody can learn to trust.
		 */
		for _, key := range sortedKeys(v) {
			if !walk(v[key], say) {
				return false
			}
		}
	}

	return true
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))

	for k := range m {
		out = append(out, k)
	}

	// Small maps; a plain insertion sort keeps this file free of imports it
	// does not otherwise need.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}

	return out
}

// leads says where a path really goes, when that is another place.
func leads(path, sentence string) string {
	real, linked := ledTo(path)
	if !linked || sameName(runtime.GOOS, real, path) {
		return ""
	}

	return strings.Replace(sentence, "%s", real, 1)
}

// sameName is whether two paths are one place under two spellings of the
// system's own: the /private of macOS, the case of a name on Windows.
func sameName(system, real, path string) bool {
	switch system {
	case "darwin":
		return strings.TrimPrefix(real, "/private") == filepath.Clean(path)
	case "windows":
		return strings.EqualFold(real, filepath.Clean(path))
	}

	return false
}

// lowerFirst lowers the first letter of a name, unless it is part of an
// abbreviation ("SSH ключове" stays as it is).
func lowerFirst(s string) string {
	runes := []rune(s)
	if len(runes) > 1 && unicode.IsUpper(runes[1]) {
		return s
	}

	if len(runes) > 0 {
		runes[0] = unicode.ToLower(runes[0])
	}

	return string(runes)
}

// rulesBG is each built-in rule's name and reason in Bulgarian, as the
// Privacy page says them.
var rulesBG = map[string][2]string{
	"ssh": {"SSH ключове",
		"Частни ключове за всеки компютър, в който влизате. Копие на ключа е копие на достъпа ви до него."},
	"env": {"Файлове с променливи на средата",
		"Файлът .env съдържа паролите и API ключовете на проекта, към който принадлежи, като обикновен текст."},
	"cloud": {"Облачни профили",
		"Данни за вход в Amazon, Azure, Google и Kubernetes: достатъчни, за да се харчат пари от ваше име."},
	"registries": {"Данни за вход в регистри и мениджъри на пакети",
		"Docker, npm и git пазят данните си за вход нешифровани. Изтриването на инструмента не прави папката " +
			"безопасна. Прави я празна, а празното е временно."},
	"keys": {"Сертификати и файлове с ключове",
		"Всичко, което завършва на .pem, .key, .p12 или .pfx, по определение е ключ."},
	"passwords": {"Мениджъри на пароли и ключодържатели",
		"Ключодържателят на GnuPG и хранилището на pass са оригиналите, а не тяхно копие."},
	"databases": {"Пароли за бази данни",
		"Файловете, в които клиентите на Postgres и MySQL пазят пароли, за да не ги въвеждате."},
	"browsers": {"Профили на браузъри",
		"Запазени пароли, бисквитки и сесии за всеки сайт, в който сте влезли."},
	"brain": {"Папката на самия мозък",
		"Файлът с настройките му пази паролата за пощата и всеки API ключ, който му е даден, запечатани, " +
			"а паметта му е всичко, което някога му е казано. Мозъкът чете паметта си със собствените си " +
			"инструменти, а това е различно от отваряне на файла и поставяне на съдържанието му в разговор."},
	"system": {"Файлът с паролите на системата",
		"/etc/shadow съдържа хеша на паролата на всеки потребител. Нито една основателна заявка към асистента не се нуждае от него."},
}
