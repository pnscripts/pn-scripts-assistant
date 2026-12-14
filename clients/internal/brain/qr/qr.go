/*
 * Package qr draws a QR code for a short text, here the address a phone
 * opens to pair with the assistant.
 *
 * Written from the standard itself (ISO/IEC 18004) and kept to what that
 * one use needs, so that the program takes no library for it: bytes as they
 * are (byte mode), error correction M (about 15 % of the picture may be
 * damaged or covered), versions 1 to 6 (up to 106 bytes), and the mask the
 * standard's penalty rules choose. Nothing here knows what the text is.
 */
package qr

import (
	"errors"
	"strings"
)

// Most is the longest text, in bytes, a code of this package holds.
const Most = 106

// Quiet is the empty border, in modules, the standard asks for around a
// code. A reader finds the corners by it.
const Quiet = 4

// ErrTooLong is a text that does not fit the largest code drawn here.
var ErrTooLong = errors.New("that is too long for a code a phone reads off a screen")

// Code is one QR code: Size modules a side, dark where Dark says so.
type Code struct {
	Version int
	Mask    int
	Size    int

	dark [][]bool
}

// Dark is whether the module in column x of row y is dark. Outside the
// code (the quiet border) nothing is.
func (c Code) Dark(x, y int) bool {
	if x < 0 || y < 0 || x >= c.Size || y >= c.Size {
		return false
	}

	return c.dark[y][x]
}

// Rows is the code as text, one line a row, "1" for a dark module: what
// the page draws from.
func (c Code) Rows() []string {
	rows := make([]string, c.Size)

	for y := range rows {
		var b strings.Builder

		for x := 0; x < c.Size; x++ {
			if c.dark[y][x] {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
		}

		rows[y] = b.String()
	}

	return rows
}

// layout is what a version holds at error correction M.
type layout struct {
	blocks int // how many blocks the data is cut into
	data   int // data codewords in each block
	check  int // error correction codewords after each block
}

// layouts are versions 1 to 6 at level M (table 9 of the standard).
var layouts = [...]layout{
	1: {1, 16, 10},
	2: {1, 28, 16},
	3: {1, 44, 26},
	4: {2, 32, 18},
	5: {2, 43, 24},
	6: {4, 27, 16},
}

// Encode draws text as the smallest code that holds it, masked as the
// standard's penalty rules choose.
func Encode(text string) (Code, error) {
	return encode(text, -1)
}

// encode is Encode with the mask said (0 to 7), or chosen when it is -1.
func encode(text string, mask int) (Code, error) {
	raw := []byte(text)

	version := 0

	for v := 1; v < len(layouts); v++ {
		// Four bits say "bytes", eight say how many, so a version holds
		// two bytes fewer than its data codewords.
		if len(raw) <= layouts[v].blocks*layouts[v].data-2 {
			version = v

			break
		}
	}

	if version == 0 {
		return Code{}, ErrTooLong
	}

	words := interleaved(codewords(raw, version), layouts[version])

	size := 17 + 4*version
	base, fixed := frame(version)

	place(base, fixed, words)

	best, bestMask, least := [][]bool(nil), mask, -1

	for m := 0; m < 8; m++ {
		if mask >= 0 && m != mask {
			continue
		}

		tried := masked(base, fixed, m)
		writeFormat(tried, m)

		if p := penalty(tried); least < 0 || p < least {
			best, bestMask, least = tried, m, p
		}
	}

	return Code{Version: version, Mask: bestMask, Size: size, dark: best}, nil
}

// codewords are the data codewords: the mode, the count, the bytes, the
// terminator and the two pad bytes in turn until the version is full.
func codewords(raw []byte, version int) []byte {
	room := layouts[version].blocks * layouts[version].data

	var bits bitWriter

	bits.write(0b0100, 4)
	bits.write(uint(len(raw)), 8)

	for _, b := range raw {
		bits.write(uint(b), 8)
	}

	// The terminator: up to four zero bits, fewer when the room ends.
	for i := 0; i < 4 && len(bits.bits) < room*8; i++ {
		bits.write(0, 1)
	}

	for len(bits.bits)%8 != 0 {
		bits.write(0, 1)
	}

	out := bits.bytes()

	for pad := byte(0xEC); len(out) < room; pad ^= 0xEC ^ 0x11 {
		out = append(out, pad)
	}

	return out
}

type bitWriter struct{ bits []bool }

func (w *bitWriter) write(value uint, count int) {
	for i := count - 1; i >= 0; i-- {
		w.bits = append(w.bits, value>>uint(i)&1 == 1)
	}
}

func (w *bitWriter) bytes() []byte {
	out := make([]byte, len(w.bits)/8)

	for i, bit := range w.bits {
		if bit {
			out[i/8] |= 0x80 >> uint(i%8)
		}
	}

	return out
}

// interleaved cuts the data into its blocks, works out each block's error
// correction, and deals both out a codeword from each block in turn.
func interleaved(data []byte, l layout) []byte {
	divisor := generator(l.check)

	blocks := make([][]byte, l.blocks)
	checks := make([][]byte, l.blocks)

	for b := range blocks {
		blocks[b] = data[b*l.data : (b+1)*l.data]
		checks[b] = remainder(blocks[b], divisor)
	}

	out := make([]byte, 0, l.blocks*(l.data+l.check))

	for i := 0; i < l.data; i++ {
		for b := range blocks {
			out = append(out, blocks[b][i])
		}
	}

	for i := 0; i < l.check; i++ {
		for b := range checks {
			out = append(out, checks[b][i])
		}
	}

	return out
}

/* ---------- Reed-Solomon over GF(256), polynomial x^8+x^4+x^3+x^2+1 ---------- */

func times(a, b byte) byte {
	var z int

	for i := 7; i >= 0; i-- {
		z = z<<1 ^ (z>>7)*0x11D
		z ^= int(b>>uint(i)&1) * int(a)
	}

	return byte(z)
}

// generator is the polynomial (x - a^0)(x - a^1)...(x - a^(degree-1)),
// highest power first and without its leading 1.
func generator(degree int) []byte {
	out := make([]byte, degree)
	out[degree-1] = 1

	root := byte(1)

	for i := 0; i < degree; i++ {
		for j := range out {
			out[j] = times(out[j], root)

			if j+1 < len(out) {
				out[j] ^= out[j+1]
			}
		}

		root = times(root, 2)
	}

	return out
}

// remainder is what is left of data divided by the generator: the block's
// error correction codewords.
func remainder(data, divisor []byte) []byte {
	out := make([]byte, len(divisor))

	for _, b := range data {
		factor := b ^ out[0]

		copy(out, out[1:])
		out[len(out)-1] = 0

		for i := range out {
			out[i] ^= times(divisor[i], factor)
		}
	}

	return out
}

/* ---------- the picture ---------- */

// frame is the empty code with everything that is the same for every text
// of this version: the three finders with their separators, the timing
// lines, the alignment pattern and the dark module. fixed marks those and
// the room kept for the format, which data never takes.
func frame(version int) (dark, fixed [][]bool) {
	size := 17 + 4*version

	dark = make([][]bool, size)
	fixed = make([][]bool, size)

	for y := range dark {
		dark[y] = make([]bool, size)
		fixed[y] = make([]bool, size)
	}

	set := func(x, y int, on bool) {
		if x < 0 || y < 0 || x >= size || y >= size {
			return
		}

		dark[y][x], fixed[y][x] = on, true
	}

	// The timing lines: every other module dark, along row 6 and column 6.
	for i := 0; i < size; i++ {
		set(6, i, i%2 == 0)
		set(i, 6, i%2 == 0)
	}

	// A finder in three corners: 7 by 7, a ring of light inside a ring of
	// dark around a dark 3 by 3, and a light separator around it.
	for _, at := range [][2]int{{3, 3}, {size - 4, 3}, {3, size - 4}} {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				far := max(abs(dx), abs(dy))

				set(at[0]+dx, at[1]+dy, far != 2 && far != 4)
			}
		}
	}

	// One alignment pattern from version 2 on, 5 by 5, near the fourth
	// corner.
	if version >= 2 {
		c := size - 7

		for dy := -2; dy <= 2; dy++ {
			for dx := -2; dx <= 2; dx++ {
				set(c+dx, c+dy, max(abs(dx), abs(dy)) != 1)
			}
		}
	}

	// The room for the format, written once the mask is known.
	for i := 0; i < 9; i++ {
		if !fixed[8][i] {
			set(i, 8, false)
		}

		if !fixed[i][8] {
			set(8, i, false)
		}
	}

	for i := 0; i < 8; i++ {
		set(size-1-i, 8, false)
		set(8, size-1-i, false)
	}

	// The module that is always dark.
	set(8, size-8, true)

	return dark, fixed
}

func abs(n int) int {
	if n < 0 {
		return -n
	}

	return n
}

// place writes the codewords into the free modules: two columns at a time
// from the right edge, up then down in turn, skipping the timing column.
// What is left over (seven modules from version 2 on) stays light.
func place(dark, fixed [][]bool, words []byte) {
	size := len(dark)
	i := 0

	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}

		for step := 0; step < size; step++ {
			for j := 0; j < 2; j++ {
				x := right - j
				y := step

				if (right+1)&2 == 0 {
					y = size - 1 - step
				}

				if fixed[y][x] || i >= len(words)*8 {
					continue
				}

				dark[y][x] = words[i/8]>>uint(7-i%8)&1 == 1
				i++
			}
		}
	}
}

// flips is whether mask m turns the module in column x of row y over.
func flips(m, x, y int) bool {
	switch m {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (x/3+y/2)%2 == 0
	case 5:
		return x*y%2+x*y%3 == 0
	case 6:
		return (x*y%2+x*y%3)%2 == 0
	default:
		return ((x+y)%2+x*y%3)%2 == 0
	}
}

// masked is a copy of the code with mask m over its data.
func masked(dark, fixed [][]bool, m int) [][]bool {
	out := make([][]bool, len(dark))

	for y := range dark {
		out[y] = make([]bool, len(dark))

		for x := range dark[y] {
			out[y][x] = dark[y][x] != (!fixed[y][x] && flips(m, x, y))
		}
	}

	return out
}

// formatBits are the fifteen bits that say the level (M is 00) and the
// mask, with their own error correction (BCH 15,5) and the fixed pattern
// the standard puts over them so they are never all light.
func formatBits(mask int) int {
	data := 0b00<<3 | mask
	rem := data

	for i := 0; i < 10; i++ {
		rem = rem<<1 ^ (rem>>9)*0x537
	}

	return (data<<10 | rem) ^ 0x5412
}

// writeFormat puts the format in its two places: around the first finder,
// and split between the other two.
func writeFormat(dark [][]bool, mask int) {
	size := len(dark)
	bits := formatBits(mask)
	bit := func(i int) bool { return bits>>uint(i)&1 == 1 }

	for i := 0; i <= 5; i++ {
		dark[i][8] = bit(i)
	}

	dark[7][8] = bit(6)
	dark[8][8] = bit(7)
	dark[8][7] = bit(8)

	for i := 9; i < 15; i++ {
		dark[8][14-i] = bit(i)
	}

	for i := 0; i < 8; i++ {
		dark[8][size-1-i] = bit(i)
	}

	for i := 8; i < 15; i++ {
		dark[size-15+i][8] = bit(i)
	}
}

/*
 * penalty is how hard a code is to read, by the standard's four rules: long
 * runs of one colour, blocks of one colour, patterns that look like a
 * finder, and too much of one colour overall. The mask with the least
 * wins.
 */
func penalty(dark [][]bool) int {
	size := len(dark)
	total := 0

	at := func(x, y int, across bool) bool {
		if across {
			return dark[y][x]
		}

		return dark[x][y]
	}

	for _, across := range []bool{true, false} {
		for line := 0; line < size; line++ {
			// Rule 1: five in a row cost 3, and every further one 1.
			run := 1

			for i := 1; i <= size; i++ {
				if i < size && at(i, line, across) == at(i-1, line, across) {
					run++

					continue
				}

				if run >= 5 {
					total += run - 2
				}

				run = 1
			}

			// Rule 3: dark, light, three dark, light, dark with four
			// light on either side costs 40.
			for i := 0; i+11 <= size; i++ {
				if looksLikeAFinder(func(k int) bool { return at(i+k, line, across) }) {
					total += 40
				}
			}
		}
	}

	// Rule 2: every 2 by 2 block of one colour costs 3.
	darkCount := 0

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if dark[y][x] {
				darkCount++
			}

			if x+1 < size && y+1 < size && dark[y][x] == dark[y][x+1] &&
				dark[y][x] == dark[y+1][x] && dark[y][x] == dark[y+1][x+1] {
				total += 3
			}
		}
	}

	// Rule 4: every whole 5 % the dark share is away from half costs 10.
	away := abs(darkCount*20-size*size*10) / (size * size)

	return total + away*10
}

var finderLike = [2][11]bool{
	{true, false, true, true, true, false, true, false, false, false, false},
	{false, false, false, false, true, false, true, true, true, false, true},
}

func looksLikeAFinder(at func(int) bool) bool {
	for _, pattern := range finderLike {
		same := true

		for k, want := range pattern {
			if at(k) != want {
				same = false

				break
			}
		}

		if same {
			return true
		}
	}

	return false
}
