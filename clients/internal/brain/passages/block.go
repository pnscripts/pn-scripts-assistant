package passages

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// indent opens every line of a passage's text in a block, so that no line of
// a document can stand where a header stands.
const indent = "  "

/*
 * Block is a passage as a tool writes it for the model: a header saying which
 * passage and where it is, then its text with every line indented.
 *
 * The citation ledger reads the same blocks back (Parse) to number each
 * passage as its own source. The indent is what makes that safe: a document
 * that holds a line looking like a header ("Passage 9, page 4, lines 1 to
 * 2:") has it indented like every other line of its text, so a document
 * cannot make up a source of its own.
 */
func Block(p Passage) string {
	var b strings.Builder

	b.WriteString(header(p))

	for _, line := range strings.Split(lineEnds.Replace(p.Text), "\n") {
		b.WriteString("\n")
		b.WriteString(indent)
		b.WriteString(line)
	}

	b.WriteString("\n")

	return b.String()
}

// lineEnds are every way a text can end a line that a reader shows as one,
// each made a plain line end so the line after it is indented too.
var lineEnds = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n", "\u0085", "\n")

func header(p Passage) string {
	where := fmt.Sprintf("lines %d to %d", p.FirstLine, p.LastLine)
	if p.FirstLine == p.LastLine {
		where = fmt.Sprintf("line %d", p.FirstLine)
	}

	if p.Page > 0 {
		return fmt.Sprintf("Passage %d, page %d, %s:", p.N, p.Page, where)
	}

	return fmt.Sprintf("Passage %d, %s:", p.N, where)
}

var headerLine = regexp.MustCompile(`^Passage (\d+)(?:, page (\d+))?, (?:lines (\d+) to (\d+)|line (\d+)):$`)

// Parse reads back the passages a tool wrote with Block, in order.
func Parse(output string) []Passage {
	var out []Passage

	for _, f := range scan(strings.Split(output, "\n")) {
		out = append(out, f.passage)
	}

	return out
}

/*
 * Label puts a line of its own before each passage a tool wrote with Block,
 * and changes nothing else: what label returns for a passage goes on the line
 * above its header.
 */
func Label(output string, label func(Passage) string) string {
	lines := strings.Split(output, "\n")
	at := map[int]string{}

	for _, f := range scan(lines) {
		at[f.line] = label(f.passage)
	}

	var b strings.Builder

	for i, line := range lines {
		if i > 0 {
			b.WriteString("\n")
		}

		if l, ok := at[i]; ok && l != "" {
			b.WriteString(l)
			b.WriteString("\n")
		}

		b.WriteString(line)
	}

	return b.String()
}

// found is a passage and the line its header is on.
type found struct {
	line    int
	passage Passage
}

// scan finds the blocks: a header at the start of a line, then the indented
// lines under it. A line that looks like a header inside a block is indented
// like the rest of the block, so it is text.
func scan(lines []string) []found {
	var (
		out  []found
		cur  *found
		body []string
	)

	end := func() {
		if cur != nil {
			cur.passage.Text = strings.Join(body, "\n")
			out = append(out, *cur)
			cur, body = nil, nil
		}
	}

	for i, line := range lines {
		if cur != nil {
			if rest, ok := strings.CutPrefix(line, indent); ok {
				body = append(body, rest)

				continue
			}

			end()
		}

		m := headerLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}

		p := Passage{N: atoi(m[1]), Page: atoi(m[2])}

		if m[5] != "" {
			p.FirstLine, p.LastLine = atoi(m[5]), atoi(m[5])
		} else {
			p.FirstLine, p.LastLine = atoi(m[3]), atoi(m[4])
		}

		cur = &found{line: i, passage: p}
	}

	end()

	return out
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)

	return n
}
