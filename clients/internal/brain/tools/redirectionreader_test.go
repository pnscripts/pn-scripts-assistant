package tools

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

/*
 * The redirections are found in one pass over the line (review of 2.0.3, pass
 * 6, R1), and they are the ones the two expressions of the versions before
 * found: these, whose time grew with the square of the length.
 */
func TestTheReaderFindsWhatTheExpressionsFound(t *testing.T) {
	const (
		writtenTo = "[ \\t]*(?:\"[^\";&|\\n]*\"|'[^';&|\\n]*'|\\$\\([^()\\n]*\\)|`[^`\\n]*`|\\$\\{[^{}\\n]*\\}|\\\\.|[^\\s;&|()<>{}`'\"\\\\])+"
		theStream = `(?:\b[0-9]+|\*|\{[A-Za-z_][A-Za-z0-9_]*\})?`
	)

	out := regexp.MustCompile(theStream + `(?:&>>?|>>|>\||>&|>)` + writtenTo)
	before := regexp.MustCompile(`(?:` + theStream + `(?:&>>?|>>|>\||>&|>|<<<|<<-?|<>|<&|<)` + writtenTo + `[ \t]*)+([ \t][^\s;&|()<>{}#])`)

	random := rand.New(rand.NewSource(66))
	pieces := strings.Split(`"~'~""~''~(~)~{~}~$(~$(x)~${~${A}~$~$A~`+"`"+`~\~\\~;~&~|~&&~>~>~>~>>~>|~>&~&>~&>>~<~<~<<~<<<~<<-~<<- ~<>~<&~#~*~*>~{a}~{a}>~{a1_}>~{1}>~2~2>~12~a2>~2>&1~-~_~,~=~ ~ ~ ~  ~a~b~x y~rm~ш~#x`, "~")
	pieces = append(pieces, "\n", "\t", "\r", "\v", "\f", "\xff", "\xc3", "\x00", "~", "\\\n", "\\ш")

	for range 300_000 {
		var line strings.Builder

		for range 1 + random.Intn(16) {
			line.WriteString(pieces[random.Intn(len(pieces))])
		}

		text := line.String()

		if got, want := readRedirections(text).withoutThoseBefore(), before.ReplaceAllString(text, "${1}"); got != want {
			t.Fatalf("before a word, %q:\n got %q\nwant %q", text, got, want)
		}

		if got, want := readRedirections(text).withoutThoseOut(), out.ReplaceAllString(text, " "); got != want {
			t.Fatalf("that lead out, %q:\n got %q\nwant %q", text, got, want)
		}
	}
}

// The same for the quotes as a shell pairs them.
func TestQuotesPairAsTheExpressionPairedThem(t *testing.T) {
	pairs := regexp.MustCompile(`"(?:[^"\\]|\\[\s\S])*"|'[^']*'`)
	random := rand.New(rand.NewSource(67))
	pieces := []string{`"`, `"`, `"`, `'`, `'`, `\`, `\`, `\"`, `\'`, `\\`, " ", "\n", "a", "x y", "ш", `\ш`, "\xff", "$", ";", `""`, `''`}

	for range 300_000 {
		var line strings.Builder

		for range 1 + random.Intn(14) {
			line.WriteString(pieces[random.Intn(len(pieces))])
		}

		text := line.String()
		marked := func(quoted string) string { return "<" + quoted + ">" }

		if got, want := asAShellPairs(text, marked), pairs.ReplaceAllStringFunc(text, marked); got != want {
			t.Fatalf("%q:\n got %q\nwant %q", text, got, want)
		}
	}
}

// And for where a substitution closes, as it was looked for sign by sign.
func TestSubstitutionsCloseWhereTheyDid(t *testing.T) {
	random := rand.New(rand.NewSource(68))

	for range 100_000 {
		line := make([]byte, 1+random.Intn(14))
		for i := range line {
			line[i] = "(()))`\\ab"[random.Intn(9)]
		}

		for _, backquote := range []bool{true, false} {
			brackets, backquotes := closingSigns(string(line))

			for i := range len(line) + 1 {
				want, open := -1, 1

			looking:
				for j := i; j < len(line); j++ {
					switch c := line[j]; {
					case c == '\\':
						j++
					case backquote && c == '`':
						want = j

						break looking
					case !backquote && c == '(':
						open++
					case !backquote && c == ')':
						if open--; open == 0 {
							want = j

							break looking
						}
					}
				}

				got := int(brackets[i])
				if backquote {
					got = int(backquotes[i])
				}

				if got != want {
					t.Fatalf("%q from %d, backquote %v: %d, want %d", line, i, backquote, got, want)
				}
			}
		}
	}
}
