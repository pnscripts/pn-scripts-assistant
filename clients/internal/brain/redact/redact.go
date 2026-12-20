/*
 * Package redact takes secrets out of text that is about to be kept.
 *
 * Evidence is exact on purpose — the command as it ran, the end of what it
 * printed — and exact is how a key typed into a command line, or printed by a
 * command, ends up in the brain's database, a task's account and the next
 * model call. So everything recorded passes through here first: the values
 * this program knows are secret (its keys, the integrations' credentials) are
 * replaced wherever they appear, and so is anything shaped like a token.
 */
package redact

import (
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Mark is what a secret is replaced with.
const Mark = "[a secret]"

var (
	mu    sync.RWMutex
	known = map[string]bool{}
)

// Add is secret values to take out wherever they appear. Very short values
// are ignored: replacing every "abc" would make text unreadable and protect
// nothing.
func Add(values ...string) {
	mu.Lock()
	defer mu.Unlock()

	for _, v := range values {
		if v = strings.TrimSpace(v); len(v) >= 8 {
			known[v] = true
		}
	}
}

// shapes are tokens by their published forms, and credentials by the words
// people put before them.
var shapes = []*regexp.Regexp{
	regexp.MustCompile(`sk-(?:ant-|proj-)?[A-Za-z0-9_\-]{16,}`),
	regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`xox[abprs]-[A-Za-z0-9\-]{10,}`),
	regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
	regexp.MustCompile(`AIza[0-9A-Za-z_\-]{30,}`),
	regexp.MustCompile(`eyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}`),
	regexp.MustCompile(`(?i)\b(bearer)\s+[A-Za-z0-9_\-\.~+/=]{12,}`),
	regexp.MustCompile(`(?i)((?:api[_-]?key|access[_-]?token|auth[_-]?token|secret|password|passwd|token)["']?\s*[:=]\s*["']?)[^\s"',;]{8,}`),
	regexp.MustCompile(`(?i)(-{1,2}(?:access-?token|api-?key|token|password|secret)[\s=]+)[^\s"']{8,}`),
}

/*
 * A Business licence key (2.0.0): "PNSB1.", a payload that is a JSON
 * object in base64url (so it begins eyJ), a dot, and a signature of 86
 * characters. Taken out by its shape, so also before the program was told
 * the key and on a computer that never held it.
 *
 * As pasted: whole, or wrapped by a mail program. White space inside a
 * key is a LINE WRAP and nothing else: a new line, with spaces, tabs or a
 * reply's quote mark around it. A plain space between words is where a
 * key ends, so the words after one are never taken with it.
 *
 * A wrapped signature is taken as wrapped only when it is whole: its
 * pieces add up to the 86 characters, the last one ends there (the
 * character after it is no key character), and its last character is
 * one a signature can end with. An ed25519 signature is 64 bytes, so in
 * base64url its 86th character carries two bits and four zero bits: it
 * is A, Q, g or w, in every key ever issued. Otherwise the signature was
 * cut short, and the key is taken out up to where its unbroken run of
 * characters ends: the words on the next lines stay, also when a word
 * makes up the missing characters (the third review) and is followed by
 * a comma or a full stop (the fourth). One case is still taken with the
 * key, the safe way: a word of exactly the missing length that ends in
 * one of those four letters ("Long,"), since nothing in the text tells
 * it from the end of a key.
 *
 * Not seen by shape: a key somebody broke up with plain spaces. The key
 * this program was told is taken out as the exact text it is, as before.
 */
const (
	licenceWrap = `(?:[ \t]*\r?\n[ \t>]*)?`
	licenceChar = `[A-Za-z0-9_\-]`
	licenceHead = `PNSB1` + licenceWrap + `\.` + licenceWrap + `e` + licenceWrap + `y` + licenceWrap + `J(?:` + licenceWrap + licenceChar + `){37,}` +
		licenceWrap + `\.` + licenceWrap
)

var (
	// licenceShape finds a key: its head and the unbroken run of its
	// signature that follows.
	licenceShape = regexp.MustCompile(licenceHead + licenceChar + `+`)

	// licenceWrapped is a whole wrapped signature, from the key's start.
	licenceWrapped = regexp.MustCompile(`^` + licenceHead + licenceChar + `(?:` + licenceWrap + licenceChar + `){85}`)
)

// sigEnd is whether b can be the last character of a signature: the
// 86th character of 64 bytes in base64url, its low four bits zero.
func sigEnd(b byte) bool { return b == 'A' || b == 'Q' || b == 'g' || b == 'w' }

// keyChar is whether b is a character a key is written in.
func keyChar(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' || b == '-'
}

// licences takes out every licence key by its shape.
func licences(text string) string {
	var out strings.Builder

	for {
		at := licenceShape.FindStringIndex(text)
		if at == nil {
			out.WriteString(text)

			return out.String()
		}

		end := at[1]

		if w := licenceWrapped.FindStringIndex(text[at[0]:]); w != nil {
			if whole := at[0] + w[1]; whole > end && sigEnd(text[whole-1]) && (whole == len(text) || !keyChar(text[whole])) {
				end = whole
			}
		}

		out.WriteString(text[:at[0]])
		out.WriteString(Mark)
		text = text[end:]
	}
}

// Text is text with every secret taken out.
func Text(text string) string {
	if text == "" {
		return text
	}

	mu.RLock()

	values := make([]string, 0, len(known))
	for v := range known {
		values = append(values, v)
	}

	mu.RUnlock()

	// Longest first, so a secret containing another is taken out whole.
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })

	for _, v := range values {
		text = strings.ReplaceAll(text, v, Mark)
	}

	text = licences(text)

	for _, shape := range shapes {
		if shape.NumSubexp() > 0 {
			text = shape.ReplaceAllString(text, "${1}"+Mark)

			continue
		}

		text = shape.ReplaceAllString(text, Mark)
	}

	return text
}
