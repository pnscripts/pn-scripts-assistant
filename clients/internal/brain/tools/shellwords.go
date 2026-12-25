package tools

import (
	"slices"
	"strings"
)

/*
 * lineWords reads a shell's line into its commands with their words whole:
 * quotes, substitutions, braces, brackets, redirections and documents are
 * told apart. splitCommands, which every other question is asked through,
 * only says which programs appear; where a deletion deletes needs its paths
 * (goalline.go).
 *
 * It reads what people and models write, not every line there is. It is one
 * reading beside the others and only adds questions, so a line it reads
 * wrongly is still judged as before.
 */

// The shells whose lines are told apart.
const (
	posixLine = 's'
	batchLine = 'c'
	pwshLine  = 'p'

	// programLine is a line of cmd as a program it starts takes it apart.
	programLine = 'm'
)

// In a word these stand for signs that were not in quotes, and for a setting
// ($NAME) outside and inside of them.
const (
	openBrace, comma, closeBrace   = "\x01", "\x02", "\x03"
	setting, settingQuoted, setEnd = "\x04", "\x06", "\x05"
)

// workedOut stands in a word for what cannot be read from the line.
const workedOut = "$"

type lineCommand struct {
	words []string

	// bracket is "(" or ")" for the start and end of a line of its own, "{"
	// or "}" for those of commands that stand together.
	bracket byte

	// piped is whether the command before it writes into it, and fed
	// whether a file or a text does.
	piped, fed bool

	// inner are the lines in it that work something out, docs the texts it
	// is given to read.
	inner, docs []string
}

type lineReader struct {
	s    string
	i    int
	kind byte

	// escapes is whether \" in quotes is a quote though this is no line of
	// bash.
	escapes bool

	word    strings.Builder
	inWord  bool
	target  byte // the next word is where a redirection leads, or a text ('t')
	command *lineCommand
	out     []*lineCommand
	docs    []awaitedDocument
}

type awaitedDocument struct {
	end string
	of  *lineCommand

	// filled is whether the shell fills in $( ) in it: <<EOF, not <<'EOF'.
	filled bool
}

func lineWords(script string, kind byte) []*lineCommand {
	// The signs above are nobody's text.
	script = strings.Map(func(r rune) rune {
		if r >= 1 && r <= 6 {
			return '$'
		}

		return r
	}, script)

	r := &lineReader{s: script, kind: kind, command: &lineCommand{}}
	if kind == programLine {
		r.kind, r.escapes = batchLine, true
	}

	r.read()

	return r.out
}

func (r *lineReader) next() byte {
	if r.i+1 < len(r.s) {
		return r.s[r.i+1]
	}

	return 0
}

func (r *lineReader) add(text string) {
	r.word.WriteString(text)
	r.inWord = true
}

func (r *lineReader) endWord() {
	if !r.inWord {
		return
	}

	word := r.word.String()
	r.word.Reset()
	r.inWord = false

	// The command before "{" goes on in it, with the pipe that leads there.
	if brace := word == openBrace || word == closeBrace; brace && r.target == 0 && r.kind == posixLine {
		if function := len(r.command.words) > 0 && r.command.words[0] == "function"; function && word == openBrace {
			r.out = append(r.out, r.command)
			r.command = &lineCommand{}
		}

		if len(r.command.words) == 0 {
			r.out = append(r.out, &lineCommand{bracket: plainWord(word)[0]})
		}

		return
	}

	switch {
	case r.target == 't':
		r.command.docs = append(r.command.docs, plainWord(word))
	case r.target != 0, word == openBrace, word == closeBrace:
	default:
		r.command.words = append(r.command.words, word)
	}

	r.target = 0
}

func (r *lineReader) endCommand(pipes bool) {
	r.endWord()
	r.target = 0

	if c := r.command; len(c.words) > 0 || len(c.inner) > 0 || len(c.docs) > 0 || c.fed {
		r.out = append(r.out, c)
	}

	r.command = &lineCommand{piped: pipes}
}

func (r *lineReader) bracket(sign byte) {
	r.endCommand(false)
	r.out = append(r.out, &lineCommand{bracket: sign})
}

// works takes the line from after an opening sign to its closing one as one
// that works something out, and stands behind it.
func (r *lineReader) works(from int, closing byte) {
	end := closes(r.s, from, closing, r.kind)
	r.command.inner = append(r.command.inner, r.s[from:end])
	r.i = end + 1
}

// closes is where the sign closing what begins at from stands, or the end.
func closes(s string, from int, closing, kind byte) int {
	open := []byte{closing}

	for i := from; i < len(s); i++ {
		c, top := s[i], open[len(open)-1]

		switch {
		case c == '\\' && kind == posixLine, c == '`' && kind == pwshLine:
			i++
		case c == top:
			if open = open[:len(open)-1]; len(open) == 0 {
				return i
			}
		case c == '(' && (top != '"' || (i > 0 && s[i-1] == '$')):
			open = append(open, ')')
		case top == '"':
		case c == '"':
			open = append(open, '"')
		case c == '{' && closing == '}':
			open = append(open, '}')
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return len(s)
			}

			i += end + 1
		}
	}

	return len(s)
}

func (r *lineReader) read() {
	for r.i < len(r.s) {
		c := r.s[r.i]

		switch {
		case c == '\\' && r.kind == posixLine:
			// The end of a line behind it goes on with the command.
			if r.next() != '\n' && r.next() != 0 {
				r.add(r.s[r.i+1 : r.i+2])
			}

			r.i += 2
		case (c == '^' && r.kind == batchLine) || (c == '`' && r.kind == pwshLine):
			if r.next() != '\n' && r.next() != 0 {
				r.add(r.s[r.i+1 : r.i+2])
			}

			r.i += 2
		case c == '\'' && r.kind != batchLine:
			end := strings.IndexByte(r.s[r.i+1:], '\'')
			if end < 0 {
				end = len(r.s) - r.i - 1
			}

			r.add(r.s[r.i+1 : r.i+1+end])
			r.i += end + 2
		case c == '"':
			r.i++
			r.quoted()
		case c == '$', c == '`' && r.kind == posixLine:
			r.dollar(setting)
		case c == ' ', c == '\t', c == '\r':
			r.endWord()
			r.i++
		case c == '\n':
			r.endCommand(false)
			r.i++
			r.documents()
		case c == ';':
			r.endCommand(false)
			r.i++
		case c == '&' && r.next() == '>' && r.kind == posixLine:
			r.endWord()
			r.i++
		case c == '&':
			r.endCommand(false)
			r.i++
		case c == '|':
			either := r.next() == '|'
			r.endCommand(!either)
			r.i++

			if either || (r.i < len(r.s) && r.s[r.i] == '&') {
				r.i++
			}
		case c == '<', c == '>':
			r.redirection(c)
		case c == '#' && !r.inWord && r.kind != batchLine:
			end := strings.IndexByte(r.s[r.i:], '\n')
			if end < 0 {
				end = len(r.s) - r.i
			}

			r.i += end
		case c == '(' && r.kind == posixLine && endsInOneOf(r.word.String(), "@!?+*"):
			// !(keep): names in this folder, unless it says otherwise.
			end := closes(r.s, r.i+1, ')', r.kind)

			if inside := r.s[r.i+1 : end]; strings.Contains(inside, "/") || strings.Contains(inside, "..") {
				r.add(workedOut)
			} else {
				r.add("*")
			}

			r.i = end + 1
		case c == '(' && r.kind == pwshLine && (r.inWord || len(r.command.words) > 0):
			r.add(workedOut)
			r.works(r.i+1, ')')
		case (c == '(' || c == ')') && r.kind == posixLine:
			r.bracket(c)
			r.i++
		case c == '(', c == ')':
			r.endCommand(false)
			r.i++
		case c == '{' && r.kind == pwshLine:
			r.endWord()
			r.add("{}")
			r.works(r.i+1, '}')
			r.endWord()
		case c == '{' && r.kind == posixLine:
			r.add(openBrace)
			r.i++
		case c == '}' && r.kind == posixLine:
			r.add(closeBrace)
			r.i++
		case c == ',' && r.kind == posixLine:
			r.add(comma)
			r.i++
		case c == ',' && r.kind == pwshLine:
			r.endWord()
			r.i++
		default:
			r.add(r.s[r.i : r.i+1])
			r.i++
		}
	}

	r.endCommand(false)
}

// quoted reads to the end of "...".
func (r *lineReader) quoted() {
	r.add("")

	for r.i < len(r.s) {
		c := r.s[r.i]

		switch {
		case c == '"':
			r.i++

			return
		case c == '\\' && r.kind == posixLine && strings.IndexByte("\"\\$`\n", r.next()) >= 0:
			if r.next() != '\n' {
				r.add(r.s[r.i+1 : r.i+2])
			}

			r.i += 2
		case c == '\\' && r.escapes && r.next() == '"':
			r.add(`"`)
			r.i += 2
		case c == '`' && r.kind == pwshLine:
			r.i += 2
		case c == '$', c == '`' && r.kind == posixLine:
			r.dollar(settingQuoted)
		default:
			r.add(r.s[r.i : r.i+1])
			r.i++
		}
	}
}

// dollar reads what a shell fills in: $NAME, ${...}, $(...), back quotes.
func (r *lineReader) dollar(how string) {
	if r.s[r.i] == '`' {
		end := r.i + 1
		for end < len(r.s) && r.s[end] != '`' {
			if r.s[end] == '\\' {
				end++
			}

			end++
		}

		end = min(end, len(r.s))
		r.command.inner = append(r.command.inner, r.s[r.i+1:end])
		r.add(workedOut)
		r.i = end + 1

		return
	}

	name := r.i + 1

	switch next := r.next(); {
	case next == '(' && r.kind != batchLine:
		r.add(workedOut)
		r.works(r.i+2, ')')

		return
	case next == '\'' && how == setting && r.kind == posixLine:
		// $'...' spells its signs by their numbers. Only the end of a line is
		// read, where xargs is told that names end there (xargs -d $'\n').
		if ends := `$'\n'`; strings.HasPrefix(r.s[r.i:], ends) && r.delimits() {
			r.add("\n")
			r.i += len(ends)

			return
		}

		r.add(workedOut)
		r.i++

		return
	case next == '{':
		end := strings.IndexByte(r.s[r.i:], '}')
		if end > 2 && isName(r.s[r.i+2:r.i+end]) {
			r.add(how + r.s[r.i+2:r.i+end] + setEnd)
			r.i += end + 1

			return
		}

		// ${NAME:-...}: what stands in it may work something out too.
		end = closes(r.s, r.i+2, '}', r.kind)
		if text := r.s[r.i+2 : end]; strings.Contains(text, "$(") || strings.Contains(text, "`") {
			r.command.inner = append(r.command.inner, "echo "+text)
		}

		r.add(workedOut)
		r.i = end + 1

		return
	}

	end := name
	for end < len(r.s) && isName("_"+r.s[end:end+1]) && (end > name || isName(r.s[end:end+1])) {
		end++
	}

	if end == name {
		r.add(workedOut)
	} else {
		r.add(how + r.s[name:end] + setEnd)
	}

	r.i = end
}

// delimits is whether the word being read says where names end for xargs.
func (r *lineReader) delimits() bool {
	words := r.command.words
	if !slices.ContainsFunc(words, func(word string) bool { return ProgramName(word) == "xargs" }) {
		return false
	}

	word := r.word.String()
	if word == "" {
		word = words[len(words)-1]
	}

	return word == "-d" || word == "--delimiter" || word == "--delimiter="
}

// endsInOneOf is whether a word ends in one of these signs. An empty word
// ("" is one) ends in none.
func endsInOneOf(word, signs string) bool {
	return word != "" && strings.IndexByte(signs, word[len(word)-1]) >= 0
}

func isName(s string) bool {
	for i, c := range []byte(s) {
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}

	return s != ""
}

func (r *lineReader) redirection(sign byte) {
	// 2>, *> and {name}> are not words of the command.
	if before := plainWord(r.word.String()); strings.Trim(before, "0123456789") == "" || before == "*" ||
		(strings.HasPrefix(before, "{") && strings.HasSuffix(before, "}")) {
		r.word.Reset()
		r.inWord = false
	}

	if r.next() == '(' && r.kind == posixLine {
		r.add(workedOut)
		r.works(r.i+2, ')')

		return
	}

	r.endWord()

	r.command.fed = r.command.fed || sign == '<'
	r.target = 'f'
	rest := r.s[r.i:]

	switch {
	case strings.HasPrefix(rest, "<<<"):
		r.target = 't'
		r.i += 3
	case strings.HasPrefix(rest, "<<"):
		r.target = 0
		r.i += 2

		for r.i < len(r.s) && strings.IndexByte("- \t", r.s[r.i]) >= 0 {
			r.i++
		}

		end := r.i
		for end < len(r.s) && strings.IndexByte(" \t\n;&|()<>", r.s[end]) < 0 {
			end++
		}

		name := strings.Trim(r.s[r.i:end], `"'\`)
		r.docs = append(r.docs, awaitedDocument{name, r.command, name == r.s[r.i:end]})
		r.i = end
	default:
		r.i++

		if r.i < len(r.s) && ((sign == '>' && strings.IndexByte(">|&", r.s[r.i]) >= 0) || (sign == '<' && strings.IndexByte(">&", r.s[r.i]) >= 0)) {
			r.i++
		}
	}
}

// documents reads the documents the line just ended has announced.
func (r *lineReader) documents() {
	for _, d := range r.docs {
		from, to := r.i, len(r.s)

		for r.i < len(r.s) {
			end := strings.IndexByte(r.s[r.i:], '\n')
			if end < 0 {
				end = len(r.s) - r.i
			}

			line, at := r.s[r.i:r.i+end], r.i
			r.i = min(r.i+end+1, len(r.s))

			if strings.TrimSpace(line) == d.end {
				to = at

				break
			}
		}

		text := r.s[min(from, to):to]
		d.of.docs = append(d.of.docs, text)

		if d.filled && (strings.Contains(text, "$(") || strings.Contains(text, "`")) {
			(&lineReader{s: strings.ReplaceAll(text, `"`, ""), kind: r.kind, command: d.of}).quoted()
		}
	}

	r.docs = nil
}

var plainSigns = strings.NewReplacer(openBrace, "{", comma, ",", closeBrace, "}", setting, "$", settingQuoted, "$", setEnd, "")

// plainWord is a word as it was written, without its quotes.
func plainWord(word string) string { return plainSigns.Replace(word) }

// mostWords is how many words braces may be spelled out to.
const mostWords = 256

/*
 * spelledOut is a word with its braces spelled out: x{a,b} is xa and xb. One
 * of more words than mostWords is one that cannot be read. {1..9} stays as it
 * is: letters and numbers lead nowhere else. What is gone through and written
 * out for it is counted.
 */
func spelledOut(word string, left *budget) []string {
	open := strings.Count(word, openBrace)
	if open == 0 {
		return []string{word}
	}

	if open > mostWords {
		return []string{workedOut}
	}

	done, todo := []string(nil), []string{word}

	for len(todo) > 0 {
		word = todo[len(todo)-1]

		if len(done)+len(todo) > mostWords || !left.builds(len(word)*(1+strings.Count(word, openBrace)/8)) {
			return []string{workedOut}
		}

		todo = todo[:len(todo)-1]

		if before, choices, after, ok := braces(word); ok {
			if !left.builds(len(choices) * (len(before) + len(after))) {
				return []string{workedOut}
			}

			for _, choice := range choices {
				todo = append(todo, before+choice+after)
			}
		} else {
			done = append(done, word)
		}
	}

	return done
}

// braces are the choices of a word's first pair that has any.
func braces(word string) (before string, choices []string, after string, ok bool) {
	for i := 0; i < len(word); i++ {
		if word[i] != openBrace[0] {
			continue
		}

		depth, from := 0, i+1
		choices = nil

	pair:
		for j := i + 1; j < len(word); j++ {
			switch {
			case word[j] == openBrace[0]:
				depth++
			case word[j] == comma[0] && depth == 0:
				choices = append(choices, word[from:j])
				from = j + 1
			case word[j] == closeBrace[0] && depth > 0:
				depth--
			case word[j] == closeBrace[0] && choices == nil:
				break pair
			case word[j] == closeBrace[0]:
				return word[:i], append(choices, word[from:j]), word[j+1:], true
			}
		}
	}

	return "", nil, "", false
}
