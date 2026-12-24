package tools

import (
	"regexp"
	"strings"
)

/*
 * A redirection (2>/dev/null, >x, >>x, <x, 2>&1, &>x) may stand anywhere in a
 * command, also in front of it or between a wrapper and what it wraps:
 * "timeout 30 2>/dev/null rm -rf x" deletes x. The words of a line are
 * therefore read with their redirections and without them (readBothWays;
 * review of 2.0.3, pass 3, R1).
 *
 * Quotes are not parsed, as nowhere in this reading: a ">" in a text is taken
 * for one too. That hides nothing, the line is always read as it stands
 * first, with what a redirection writes to and what "<( )" runs.
 */

// writtenTo is the word behind a redirection, in quotes or not, with what a
// shell works out in it. A quoted one holds no ; & | and no second line, so a
// quote that only ends a text ('a >' ; rm x) does not swallow what follows.
const writtenTo = "[ \\t]*(?:\"[^\";&|\\n]*\"|'[^';&|\\n]*'|\\$\\([^()\\n]*\\)|`[^`\\n]*`|\\$\\{[^{}\\n]*\\}|\\\\.|[^\\s;&|()<>{}`'\"\\\\])+"

// theStream is what stands before the sign: 2>, *> (PowerShell), {name}>.
const theStream = `(?:\b[0-9]+|\*|\{[A-Za-z_][A-Za-z0-9_]*\})?`

var (
	redirectsOut = regexp.MustCompile(theStream + `(?:&>>?|>>|>\||>&|>)` + writtenTo)

	// One that has another word of the command after it, or several in a row.
	redirectsBefore = regexp.MustCompile(`(?:` + theStream + `(?:&>>?|>>|>\||>&|>|<<<|<<-?|<>|<&|<)` + writtenTo +
		`[ \t]*)+([ \t][^\s;&|()<>{}#])`)

	// aDocument is <<EOF, and not <<<.
	aDocument   = regexp.MustCompile(`(?:^|[^<])<<-?[ \t]*["'\\]?([A-Za-z_][A-Za-z0-9_]*)`)
	namesAShell = regexp.MustCompile(`\b(?:sh|bash|dash|zsh|ksh|ash|fish)\b`)
)

/*
 * withoutRedirections is a line's texts with the redirections taken out, or
 * none when it has none: once those that stand before a word, so that where
 * the last one writes is still seen with the command in front of it ("rm x
 * >/other/log"), and once all but a last one that reads in, which says that
 * the input is not what was fetched (fetchedIntoAShell). "&>x" is one sign to
 * bash; to sh and cmd it is the end of a command and a redirection in front
 * of the next.
 */
func withoutRedirections(script string) []string {
	if !strings.ContainsAny(script, "<>") {
		return nil
	}

	script = withoutDocuments(script)
	texts := []string{script}

	if strings.Contains(script, "&>") {
		texts = append(texts, strings.ReplaceAll(script, "&>", "& >"))
	}

	var out []string

	for _, text := range texts {
		for _, without := range []string{
			redirectsBefore.ReplaceAllString(text, "${1}"),
			redirectsBefore.ReplaceAllString(redirectsOut.ReplaceAllString(text, " "), "${1}"),
		} {
			if without != text {
				out = append(out, without)
			}
		}
	}

	return out
}

/*
 * withoutDocuments is a line without the documents written in it (<<EOF to
 * EOF), whose ">" is a quotation or a tag and no redirection; one handed to a
 * shell stays, it is commands. As everywhere, the document itself was read
 * before.
 */
func withoutDocuments(script string) string {
	if !strings.Contains(script, "<<") {
		return script
	}

	lines := strings.Split(script, "\n")
	last := map[string]int{}

	for i, line := range lines {
		last[strings.TrimSpace(line)] = i
	}

	var kept []string

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		kept = append(kept, line)

		if namesAShell.MatchString(line) {
			continue
		}

		for _, m := range aDocument.FindAllStringSubmatch(line, -1) {
			if last[m[1]] <= i {
				continue
			}

			for i++; strings.TrimSpace(lines[i]) != m[1]; i++ {
			}
		}
	}

	return strings.Join(kept, "\n")
}
