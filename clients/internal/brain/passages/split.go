package passages

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// unit is a line, or a piece of a line too long to be one passage.
type unit struct {
	text string
	line int

	// endsParagraph is a blank line after it: the best place to cut.
	endsParagraph bool
}

/*
 * Split cuts a document into passages of at most Size characters.
 *
 * Cut where a reader would: at the end of a paragraph when one is in the
 * second half of the passage, else at the end of a line, and a line too long
 * to fit (a paragraph of a Word file is one line) at the end of a sentence.
 * Text with no break at all is cut at Size, between characters.
 *
 * Passages do not overlap. They end where a paragraph or a sentence ends, so
 * a repeat at the start of the next would carry nothing new, and the same
 * sentence would be found, shown and cited twice.
 */
func Split(text string) []Passage {
	var out []Passage

	pages := strings.Split(text, "\f")
	paged := len(pages) > 1

	for i, page := range pages {
		number := 0
		if paged {
			number = i + 1
		}

		for _, p := range pack(units(page)) {
			p.Page = number
			p.N = len(out) + 1

			out = append(out, p)
		}
	}

	return out
}

// units turns a page into lines, long lines into sentences, and marks where
// paragraphs end.
func units(page string) []unit {
	var out []unit

	for i, line := range strings.Split(page, "\n") {
		line = strings.TrimSpace(line)

		if line == "" {
			if len(out) > 0 {
				out[len(out)-1].endsParagraph = true
			}

			continue
		}

		for _, piece := range pieces(line) {
			out = append(out, unit{text: piece, line: i + 1})
		}
	}

	return out
}

// sentenceEnd is where a sentence can end inside a line.
var sentenceEnd = regexp.MustCompile(`[.!?…;:]["»”)]*\s+`)

// pieces cuts a line longer than Size at sentence ends, then at spaces, then
// anywhere.
func pieces(line string) []string {
	if utf8.RuneCountInString(line) <= Size {
		return []string{line}
	}

	var (
		out  []string
		cur  strings.Builder
		size int
	)

	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
			size = 0
		}
	}

	for _, s := range sentences(line) {
		for _, part := range hardCut(s) {
			n := utf8.RuneCountInString(part)

			if size > 0 && size+1+n > Size {
				flush()
			}

			if size > 0 {
				cur.WriteString(" ")
				size++
			}

			cur.WriteString(part)
			size += n
		}
	}

	flush()

	return out
}

// hardCut cuts a sentence longer than Size at the last space (or tab) that
// fits, or at Size characters when there is none. One pass over the runes:
// a megabyte paragraph with no full stop is cut as fast as a short one.
func hardCut(s string) []string {
	r := []rune(s)

	var out []string

	for len(r) > Size {
		cut := Size

		for j := Size - 1; j > 0; j-- {
			if unicode.IsSpace(r[j]) {
				cut = j

				break
			}
		}

		if piece := strings.TrimSpace(string(r[:cut])); piece != "" {
			out = append(out, piece)
		}

		r = r[cut:]

		for len(r) > 0 && unicode.IsSpace(r[0]) {
			r = r[1:]
		}
	}

	if rest := strings.TrimSpace(string(r)); rest != "" {
		out = append(out, rest)
	}

	return out
}

// pack gathers units into passages.
func pack(all []unit) []Passage {
	var out []Passage

	for len(all) > 0 {
		take, size, paragraph := 0, 0, 0

		for take < len(all) {
			n := utf8.RuneCountInString(all[take].text)

			if take > 0 {
				n += joint(all[take-1])
			}

			if take > 0 && size+n > Size {
				break
			}

			size += n
			take++

			if all[take-1].endsParagraph && size >= Size/2 {
				paragraph = take
			}
		}

		// Stopped by the size with a paragraph end in the second half: cut
		// there instead.
		if take < len(all) && paragraph > 0 {
			take = paragraph
		}

		out = append(out, passageOf(all[:take]))
		all = all[take:]
	}

	return out
}

// joint is what goes between a unit and the next: a line break, or a blank
// line where a paragraph ended.
func joint(u unit) int {
	if u.endsParagraph {
		return 2
	}

	return 1
}

func passageOf(us []unit) Passage {
	var b strings.Builder

	for i, u := range us {
		if i > 0 {
			b.WriteString(strings.Repeat("\n", joint(us[i-1])))
		}

		b.WriteString(u.text)
	}

	return Passage{Text: b.String(), FirstLine: us[0].line, LastLine: us[len(us)-1].line}
}
