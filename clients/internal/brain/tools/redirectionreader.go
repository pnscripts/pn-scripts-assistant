package tools

import "strings"

/*
 * Where the redirections of a line begin and end.
 *
 * A quote pairs with the next one, and which that is depends on where the
 * reading begins: from every sign it has to begin anew. An expression did so,
 * read to the end of the line each time, and took a time that grew with the
 * square of the length (review of 2.0.3, pass 6, R1: 28 KB took 13 seconds).
 * Here the line is gone through once, from its end to its beginning, and for
 * each place it is written down how far a word that begins there goes. What
 * follows a sign is then looked up and not read again.
 */
type redirections struct {
	text string

	// For each place in text: where the word that begins there ends, itself
	// for none; where the blanks, the digits and the letters of a name end.
	word, blanks, digits, name []int32

	// before is, for each sign, the end of the redirections that begin with
	// it and of the first letter of the word behind them; 0 when no word of
	// the command is behind them.
	before []int32
}

func readRedirections(text string) *redirections {
	n := len(text)
	room := make([]int32, 5*(n+2))
	part := func(i int) []int32 { return room[i*(n+2) : (i+1)*(n+2)] }
	r := &redirections{text: text, word: part(0), blanks: part(1), digits: part(2), name: part(3), before: part(4)}

	for _, ends := range [][]int32{r.word, r.blanks, r.digits, r.name} {
		ends[n], ends[n+1] = int32(n), int32(n)
	}

	// Where the next of each sign stands that ends what began before it, 0
	// for none in reach: a quote with no ; & | and no second line before it
	// (so a quote that only ends a text, 'a >' ; rm x, does not swallow what
	// follows), a back quote, and a bracket or brace with none of its kind
	// before it.
	var double, single, back, bracket, brace int32

	// The same as seen from behind the ( and { just read.
	var behindBracket, behindBrace int32

	for i := n - 1; i >= 0; i-- {
		at, c := int32(i), text[i]
		r.word[i], r.blanks[i], r.digits[i], r.name[i] = at, at, at, at

		switch {
		case c == ' ' || c == '\t':
			r.blanks[i] = r.blanks[i+1]
		case c >= '0' && c <= '9':
			r.digits[i], r.name[i] = r.digits[i+1], r.name[i+1]
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			r.name[i] = r.name[i+1]
		}

		// closed is a word that goes on behind the sign that ends this one.
		closed := func(end int32) {
			if end > 0 {
				r.word[i] = r.word[end+1]
			}
		}

		switch c {
		case '"':
			closed(double)
		case '\'':
			closed(single)
		case '`':
			closed(back)
		case '\\':
			if i+1 < n && text[i+1] != '\n' {
				r.word[i] = r.word[i+2]
			}
		case '$':
			// $( ) and ${ }; alone it is a sign like any other.
			r.word[i] = r.word[i+1]

			if i+1 < n && text[i+1] == '(' {
				if behindBracket > 0 && text[behindBracket] == ')' {
					closed(behindBracket)
				}
			} else if i+1 < n && text[i+1] == '{' && behindBrace > 0 && text[behindBrace] == '}' {
				closed(behindBrace)
			}
		default:
			if !endsAWord(c) {
				r.word[i] = r.word[i+1]
			}
		}

		switch c {
		case '"':
			double = at
		case '\'':
			single = at
		case '`':
			back = at
		case '\n':
			double, single, back, bracket, brace = 0, 0, 0, 0, 0
		case ';', '&', '|':
			double, single = 0, 0
		}

		switch c {
		case '(', ')':
			behindBracket, bracket = bracket, at
		case '{', '}':
			behindBrace, brace = brace, at
		}

		if c == '<' || c == '>' || c == '&' {
			r.before[i] = r.beforeAWord(i)
		}
	}

	return r
}

// endsAWord are the signs that stand in no word of a redirection, unless in
// quotes or brackets of their own.
func endsAWord(c byte) bool {
	return c == ' ' || c >= '\t' && c <= '\r' && c != '\v' || strings.IndexByte(";&|()<>{}`'\"\\", c) >= 0
}

func (r *redirections) at(i int) byte {
	if i < len(r.text) {
		return r.text[i]
	}

	return 0
}

// outOf is where the sign at i ends that leads out: > >> >| >& &> &>>. It is
// i when there is none.
func (r *redirections) outOf(i int) int {
	switch {
	case r.at(i) == '&' && r.at(i+1) == '>' && r.at(i+2) == '>':
		return i + 3
	case r.at(i) == '&' && r.at(i+1) == '>':
		return i + 2
	case r.at(i) != '>':
		return i
	case r.at(i+1) == '>' || r.at(i+1) == '|' || r.at(i+1) == '&':
		return i + 2
	}

	return i + 1
}

// beforeAWord is before for the sign at i.
func (r *redirections) beforeAWord(i int) int32 {
	if out := r.outOf(i); out > i {
		return r.behind(out)
	}

	rest := r.text[i:]

	switch {
	case strings.HasPrefix(rest, "<<<"):
		return r.behind(i + 3)
	case strings.HasPrefix(rest, "<<-"):
		// "<<- x", or "<<" and a word that begins with "-".
		if end := r.behind(i + 3); end > 0 {
			return end
		}

		return r.behind(i + 2)
	case strings.HasPrefix(rest, "<<"), strings.HasPrefix(rest, "<>"), strings.HasPrefix(rest, "<&"):
		return r.behind(i + 2)
	case strings.HasPrefix(rest, "<"):
		return r.behind(i + 1)
	}

	return 0
}

// behind is before for a sign that ends at i: the word it leads to, then more
// redirections, or a blank and a word of the command.
func (r *redirections) behind(i int) int32 {
	from := r.blanks[i]
	to := r.word[from]

	if to == from {
		return 0
	}

	next := int(r.blanks[to])

	if end := r.before[r.signBehind(next)]; end > 0 {
		return end
	}

	if next > int(to) && next < len(r.text) && !strings.ContainsRune("\n\f\r;&|()<>{}#", rune(r.text[next])) {
		return int32(next) + 1
	}

	return 0
}

// signBehind is where the sign stands of a redirection that begins at i with
// what is redirected (2>, *> of PowerShell, {name}>), or i.
func (r *redirections) signBehind(i int) int {
	switch c := r.at(i); {
	case c == '*':
		return i + 1
	case c == '{':
		if end := int(r.name[i+1]); end > i+1 && r.digits[i+1] == int32(i+1) && r.at(end) == '}' {
			return end + 1
		}
	case int(r.digits[i]) > i && !r.inAName(i):
		return int(r.digits[i])
	}

	return i
}

// inAName is whether a letter, a digit or _ stands before i.
func (r *redirections) inAName(i int) bool {
	return i > 0 && r.name[i-1] > int32(i-1)
}

// beginning is where the redirection of the sign at i begins, not before
// from.
func (r *redirections) beginning(i, from int) int {
	if i == from {
		return i
	}

	switch at := i - 1; r.text[at] {
	case '*':
		return at
	case '}':
		for at--; at > from && r.name[at] > int32(at); at-- {
		}

		if at >= from && r.text[at] == '{' && r.signBehind(at) == i {
			return at
		}
	default:
		for at = i; at > from && r.digits[at-1] > int32(at-1); at-- {
		}

		if at < i && !r.inAName(at) {
			return at
		}
	}

	return i
}

// withoutThoseBefore is the text without the redirections, one or several in a
// row, that another word of the command stands behind.
func (r *redirections) withoutThoseBefore() string {
	var out strings.Builder

	from := 0

	for i := 0; i < len(r.text); i++ {
		end := int(r.before[i])
		if end == 0 {
			continue
		}

		// The blank and the first letter of that word stay.
		out.WriteString(r.text[from:r.beginning(i, from)])
		out.WriteString(r.text[end-2 : end])

		from, i = end, end-1
	}

	if from == 0 {
		return r.text
	}

	out.WriteString(r.text[from:])

	return out.String()
}

// withoutThoseOut is the text with a blank for each redirection that leads out.
func (r *redirections) withoutThoseOut() string {
	var out strings.Builder

	from := 0

	for i := 0; i < len(r.text); i++ {
		sign := r.outOf(i)
		if sign == i {
			continue
		}

		word := r.blanks[sign]
		end := int(r.word[word])

		if end == int(word) {
			continue
		}

		out.WriteString(r.text[from:r.beginning(i, from)])
		out.WriteByte(' ')

		from, i = end, end-1
	}

	if from == 0 {
		return r.text
	}

	out.WriteString(r.text[from:])

	return out.String()
}
