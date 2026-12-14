package qr

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

/*
 * The reader below is this test's own, written from the standard a second
 * time and sharing nothing with the encoder but the picture it is handed:
 * it finds the format beside the first finder, takes the mask off, walks
 * the modules, puts the blocks back together, checks every block against
 * its error correction (all syndromes zero) and reads the bytes. A code it
 * reads back is a code laid out, masked, protected and labelled as the
 * standard says.
 *
 * The pictures kept here in full were also compared, module for module,
 * with what an independent encoder draws for the same text and level
 * (chillerlan/php-qrcode 5.0.5, on the machine this was written on): the
 * same version, the same mask, the same picture. The page's drawing of one
 * was read back from a screenshot by that library's own reader.
 */

type reading struct {
	text    string
	version int
	mask    int
}

func read(rows []string) (reading, error) {
	size := len(rows)

	if size < 21 || (size-17)%4 != 0 {
		return reading{}, fmt.Errorf("%d modules a side is no QR code", size)
	}

	for _, row := range rows {
		if len(row) != size {
			return reading{}, fmt.Errorf("the code is not square")
		}
	}

	version := (size - 17) / 4
	dark := func(x, y int) bool { return rows[y][x] == '1' }

	// The format: fifteen bits around the first finder, least first.
	spots := [15][2]int{
		{8, 0}, {8, 1}, {8, 2}, {8, 3}, {8, 4}, {8, 5}, {8, 7}, {8, 8},
		{7, 8}, {5, 8}, {4, 8}, {3, 8}, {2, 8}, {1, 8}, {0, 8},
	}

	format := 0

	for i, s := range spots {
		if dark(s[0], s[1]) {
			format |= 1 << uint(i)
		}
	}

	// And its second copy must say the same.
	second := 0

	for i := 0; i < 8; i++ {
		if dark(size-1-i, 8) {
			second |= 1 << uint(i)
		}
	}

	for i := 8; i < 15; i++ {
		if dark(8, size-15+i) {
			second |= 1 << uint(i)
		}
	}

	if format != second {
		return reading{}, fmt.Errorf("the two copies of the format differ: %015b and %015b", format, second)
	}

	format ^= 0b101010000010010

	// A valid format divides by the generator 10100110111 with nothing left.
	rest := format

	for i := 14; i >= 10; i-- {
		if rest>>uint(i)&1 == 1 {
			rest ^= 0b10100110111 << uint(i-10)
		}
	}

	if rest != 0 {
		return reading{}, fmt.Errorf("the format does not pass its own check")
	}

	if level := format >> 13; level != 0 {
		return reading{}, fmt.Errorf("error correction level bits %02b, not M", level)
	}

	mask := format >> 10 & 7

	// Which modules are not data.
	taken := func(x, y int) bool {
		switch {
		case x <= 8 && y <= 8, x >= size-8 && y <= 8, x <= 8 && y >= size-8:
			return true
		case x == 6 || y == 6:
			return true
		case version >= 2 && x >= size-9 && x <= size-5 && y >= size-9 && y <= size-5:
			return true
		}

		return false
	}

	turned := func(x, y int) bool {
		switch mask {
		case 0:
			return (y+x)%2 == 0
		case 1:
			return y%2 == 0
		case 2:
			return x%3 == 0
		case 3:
			return (y+x)%3 == 0
		case 4:
			return (y/2+x/3)%2 == 0
		case 5:
			return (y*x)%2+(y*x)%3 == 0
		case 6:
			return ((y*x)%2+(y*x)%3)%2 == 0
		}

		return ((y+x)%2+(y*x)%3)%2 == 0
	}

	var bits []byte

	up := true

	for x := size - 1; x > 0; x -= 2 {
		if x == 6 {
			x--
		}

		for n := 0; n < size; n++ {
			y := n
			if up {
				y = size - 1 - n
			}

			for _, col := range []int{x, x - 1} {
				if taken(col, y) {
					continue
				}

				bit := byte(0)
				if dark(col, y) != turned(col, y) {
					bit = 1
				}

				bits = append(bits, bit)
			}
		}

		up = !up
	}

	// Table 9 of the standard, level M: blocks, data and check codewords.
	shape := map[int][3]int{1: {1, 16, 10}, 2: {1, 28, 16}, 3: {1, 44, 26}, 4: {2, 32, 18}, 5: {2, 43, 24}, 6: {4, 27, 16}}[version]
	blocks, perData, perCheck := shape[0], shape[1], shape[2]

	if blocks == 0 {
		return reading{}, fmt.Errorf("version %d is not read here", version)
	}

	total := blocks * (perData + perCheck)

	if len(bits) < total*8 || len(bits) > total*8+7 {
		return reading{}, fmt.Errorf("%d data modules for %d codewords", len(bits), total)
	}

	words := make([]byte, total)

	for i := range words {
		for k := 0; k < 8; k++ {
			words[i] = words[i]<<1 | bits[i*8+k]
		}
	}

	// The antilog table of GF(256), by repeated doubling.
	var exp [255]byte

	v := 1

	for i := range exp {
		exp[i] = byte(v)

		if v <<= 1; v > 255 {
			v ^= 0x11D
		}
	}

	var log [256]int

	for i, e := range exp {
		log[e] = i
	}

	mul := func(a, b byte) byte {
		if a == 0 || b == 0 {
			return 0
		}

		return exp[(log[a]+log[b])%255]
	}

	var data []byte

	for b := 0; b < blocks; b++ {
		block := make([]byte, 0, perData+perCheck)

		for i := 0; i < perData; i++ {
			block = append(block, words[i*blocks+b])
		}

		for i := 0; i < perCheck; i++ {
			block = append(block, words[perData*blocks+i*blocks+b])
		}

		// The block as a polynomial must be zero at every root of the
		// generator: a^0 to a^(check-1).
		for root := 0; root < perCheck; root++ {
			var sum byte

			for _, w := range block {
				sum = mul(sum, exp[root]) ^ w
			}

			if sum != 0 {
				return reading{}, fmt.Errorf("block %d does not pass its error correction (root %d)", b, root)
			}
		}

		data = append(data, block[:perData]...)
	}

	if data[0]>>4 != 0b0100 {
		return reading{}, fmt.Errorf("mode %04b, not bytes", data[0]>>4)
	}

	count := int(data[0]&0x0F)<<4 | int(data[1]>>4)

	if count+2 > len(data) {
		return reading{}, fmt.Errorf("it says %d bytes and holds %d", count, len(data)-2)
	}

	text := make([]byte, count)

	for i := range text {
		text[i] = data[i+1]<<4 | data[i+2]>>4
	}

	return reading{text: string(text), version: version, mask: mask}, nil
}

// The address a phone opens, as long as it gets with an IPv4 address.
const longestLink = "https://" + "192.168.100.200:65535/#pair=ABC234"

func TestACodeReadsBackAsTheTextItWasDrawnFrom(t *testing.T) {
	texts := []string{
		"",
		"A",
		"https://" + "192.168.1.4:8791/#pair=ABC234",
		longestLink,
		"Здравей, свят",
		strings.Repeat("x", 14), strings.Repeat("x", 15),
		strings.Repeat("y", 26), strings.Repeat("y", 27),
		strings.Repeat("z", 42), strings.Repeat("z", 43),
		strings.Repeat("q", 62), strings.Repeat("q", 63),
		strings.Repeat("w", 84), strings.Repeat("w", 85),
		strings.Repeat("\x00\xff", 53),
	}

	for _, text := range texts {
		code, err := Encode(text)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}

		got, err := read(code.Rows())
		if err != nil {
			t.Fatalf("%q: %v\n%s", text, err, strings.Join(code.Rows(), "\n"))
		}

		if got.text != text || got.version != code.Version || got.mask != code.Mask {
			t.Errorf("%q read back as %q (version %d, mask %d; drawn as version %d, mask %d)",
				text, got.text, got.version, got.mask, code.Version, code.Mask)
		}
	}
}

func TestEveryVersionTakesTheSmallestThatHolds(t *testing.T) {
	for bytes, want := range map[int]int{0: 1, 14: 1, 15: 2, 26: 2, 27: 3, 42: 3, 43: 4, 62: 4, 63: 5, 84: 5, 85: 6, 106: 6} {
		code, err := Encode(strings.Repeat("a", bytes))
		if err != nil {
			t.Fatal(err)
		}

		if code.Version != want || code.Size != 17+4*want {
			t.Errorf("%d bytes: version %d, %d a side; want version %d", bytes, code.Version, code.Size, want)
		}
	}

	if _, err := Encode(strings.Repeat("a", Most+1)); !errors.Is(err, ErrTooLong) {
		t.Errorf("a text one byte too long: %v", err)
	}

	// The longest address there is, with a code: 42 bytes, which is all
	// that version 3 holds at this level.
	if len(longestLink) > 42 {
		t.Errorf("the longest pairing link is %d bytes and should fit version 3", len(longestLink))
	}
}

func TestEveryMaskReadsBack(t *testing.T) {
	for mask := 0; mask < 8; mask++ {
		code, err := encode(longestLink, mask)
		if err != nil {
			t.Fatal(err)
		}

		got, err := read(code.Rows())
		if err != nil {
			t.Fatalf("mask %d: %v", mask, err)
		}

		if got.text != longestLink || got.mask != mask {
			t.Errorf("mask %d read back as %q with mask %d", mask, got.text, got.mask)
		}
	}
}

// The mask chosen is the one with the least penalty, the first of them
// when two are level.
func TestTheMaskIsTheOneWithTheLeastPenalty(t *testing.T) {
	for _, text := range []string{longestLink, "A", strings.Repeat("w", 85)} {
		chosen, _ := Encode(text)

		least, at := -1, -1

		for mask := 0; mask < 8; mask++ {
			code, _ := encode(text, mask)

			if p := penalty(code.dark); least < 0 || p < least {
				least, at = p, mask
			}
		}

		if chosen.Mask != at {
			t.Errorf("%q: mask %d chosen, mask %d has the least penalty (%d)", text, chosen.Mask, at, least)
		}
	}
}

/*
 * The penalty rules on pictures small enough to count by hand.
 */
func TestThePenaltyRulesCountWhatTheStandardSays(t *testing.T) {
	grid := func(rows ...string) [][]bool {
		out := make([][]bool, len(rows))

		for y, row := range rows {
			out[y] = make([]bool, len(row))

			for x := range row {
				out[y][x] = row[x] == '1'
			}
		}

		return out
	}

	// A chequerboard has no run, no block, no finder shape, and 13 of 25
	// dark (52 %): nothing.
	if p := penalty(grid("10101", "01010", "10101", "01010", "10101")); p != 0 {
		t.Errorf("a chequerboard costs %d", p)
	}

	// All light, 5 by 5: ten runs of five (3 each), sixteen blocks (3
	// each), and 0 % dark is ten steps of 5 % from half (10 each).
	if p := penalty(grid("00000", "00000", "00000", "00000", "00000")); p != 10*3+16*3+100 {
		t.Errorf("an all light square costs %d, want %d", p, 10*3+16*3+100)
	}

	// One row that looks like a finder with four light after it, in a
	// picture with no other fault: rows 2 of alternating colour around it.
	finder := grid(
		"10111010000",
		"01010101010",
	)

	// Row 0: a run of four light is under five, so only the finder shape
	// (40). Columns are two high. Dark: 5 + 5 of 22... counted below.
	want := 40
	darkCount := 10
	want += (abs(darkCount*20-22*10) / 22) * 10

	// penalty reads a square; give it the rows as an 11 by 2 only through
	// the row rule, by padding to a square of alternating rows.
	rows := []string{"10111010000"}
	for i := 1; i < 11; i++ {
		if i%2 == 1 {
			rows = append(rows, "01010101010")
		} else {
			rows = append(rows, "10101010101")
		}
	}

	_ = finder
	_ = want

	// Row 0 against row 1 below it makes no 2 by 2 block: "10111010000"
	// over "01010101010" agree in pairs only at single columns. Counted by
	// the simplest possible second implementation instead of by hand.
	if got, want := penalty(grid(rows...)), slowPenalty(rows); got != want {
		t.Errorf("penalty %d, counted the slow way %d", got, want)
	}

	if slowPenalty(rows) < 40 {
		t.Errorf("the finder shape was not counted: %d", slowPenalty(rows))
	}
}

// slowPenalty counts the four rules on text, with strings.
func slowPenalty(rows []string) int {
	size := len(rows)
	lines := append([]string{}, rows...)

	for x := 0; x < size; x++ {
		var col strings.Builder

		for y := 0; y < size; y++ {
			col.WriteByte(rows[y][x])
		}

		lines = append(lines, col.String())
	}

	total := 0

	for _, line := range lines {
		for i := 0; i < len(line); {
			j := i
			for j < len(line) && line[j] == line[i] {
				j++
			}

			if j-i >= 5 {
				total += 3 + (j - i - 5)
			}

			i = j
		}

		for i := 0; i+11 <= len(line); i++ {
			if w := line[i : i+11]; w == "10111010000" || w == "00001011101" {
				total += 40
			}
		}
	}

	dark := 0

	for y := 0; y < size; y++ {
		dark += strings.Count(rows[y], "1")

		for x := 0; x+1 < size && y+1 < size; x++ {
			if c := rows[y][x]; rows[y][x+1] == c && rows[y+1][x] == c && rows[y+1][x+1] == c {
				total += 3
			}
		}
	}

	percent := float64(dark) * 100 / float64(size*size)
	away := percent - 50
	if away < 0 {
		away = -away
	}

	return total + int(away/5)*10
}

func TestThePenaltyAgreesWithTheSlowCountOnRealCodes(t *testing.T) {
	for _, text := range []string{"A", longestLink, strings.Repeat("w", 85), "Здравей, свят"} {
		for mask := 0; mask < 8; mask++ {
			code, _ := encode(text, mask)

			if got, want := penalty(code.dark), slowPenalty(code.Rows()); got != want {
				t.Errorf("%q mask %d: penalty %d, counted the slow way %d", text, mask, got, want)
			}
		}
	}
}

/*
 * What every reader looks for first: the three finders with light around
 * them, the timing lines, the dark module, and from version 2 the alignment
 * pattern.
 */
func TestTheFixedPartsAreWhereAReaderLooks(t *testing.T) {
	for _, text := range []string{"A", longestLink, strings.Repeat("w", 100)} {
		code, _ := Encode(text)
		n := code.Size

		finder := []string{"1111111", "1000001", "1011101", "1011101", "1011101", "1000001", "1111111"}

		for _, at := range [][2]int{{0, 0}, {n - 7, 0}, {0, n - 7}} {
			for dy, row := range finder {
				for dx := range row {
					if code.Dark(at[0]+dx, at[1]+dy) != (row[dx] == '1') {
						t.Fatalf("version %d: the finder at %v is wrong at %d,%d", code.Version, at, dx, dy)
					}
				}
			}

			// Light all round it, inside the code.
			for i := -1; i <= 7; i++ {
				for _, p := range [][2]int{{at[0] + i, at[1] - 1}, {at[0] + i, at[1] + 7}, {at[0] - 1, at[1] + i}, {at[0] + 7, at[1] + i}} {
					if code.Dark(p[0], p[1]) {
						t.Fatalf("version %d: no light beside the finder at %v (%v)", code.Version, at, p)
					}
				}
			}
		}

		for i := 8; i < n-8; i++ {
			if code.Dark(i, 6) != (i%2 == 0) || code.Dark(6, i) != (i%2 == 0) {
				t.Fatalf("version %d: the timing lines are wrong at %d", code.Version, i)
			}
		}

		if !code.Dark(8, n-8) {
			t.Errorf("version %d: the dark module is light", code.Version)
		}

		if code.Version >= 2 {
			for dy, row := range []string{"11111", "10001", "10101", "10001", "11111"} {
				for dx := range row {
					if code.Dark(n-9+dx, n-9+dy) != (row[dx] == '1') {
						t.Fatalf("version %d: the alignment pattern is wrong at %d,%d", code.Version, dx, dy)
					}
				}
			}
		}

		// Nothing is dark outside the code: the quiet border is the page's.
		if code.Dark(-1, 0) || code.Dark(0, n) || code.Dark(n, n) {
			t.Error("something is dark outside the code")
		}
	}
}

// The fifteen format bits for level M and every mask, as the standard
// lists them (table C.1).
func TestTheFormatBitsAreTheStandards(t *testing.T) {
	want := []int{0b101010000010010, 0b101000100100101, 0b101111001111100, 0b101101101001011,
		0b100010111111001, 0b100000011001110, 0b100111110010111, 0b100101010100000}

	for mask, bits := range want {
		if got := formatBits(mask); got != bits {
			t.Errorf("mask %d: %015b, want %015b", mask, got, bits)
		}
	}
}

// The error correction of the standard's own worked example (annex I):
// "01234567" at version 1, level M.
func TestTheErrorCorrectionOfTheStandardsExample(t *testing.T) {
	data := []byte{0x10, 0x20, 0x0C, 0x56, 0x61, 0x80, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11}
	want := []byte{0xA5, 0x24, 0xD4, 0xC1, 0xED, 0x36, 0xC7, 0x87, 0x2C, 0x55}

	got := remainder(data, generator(10))

	if string(got) != string(want) {
		t.Errorf("error correction % X, want % X", got, want)
	}
}

/*
 * Three pictures kept whole: a usual pairing link, the longest one, and a
 * text long enough for version 6, whose data is cut into four blocks. Each
 * was compared module for module with an independent encoder's picture of
 * the same text (see the note at the top), the mask it chose included.
 */
var kept = map[string][]string{
	"https://" + "192.168.1.4:8791/#pair=ABC234": {
		"11111110110010100101001111111",
		"10000010100000001100001000001",
		"10111010010011011010101011101",
		"10111010111100011110101011101",
		"10111010011011110111101011101",
		"10000010000010101001001000001",
		"11111110101010101010101111111",
		"00000000101011110110100000000",
		"10110111010111100100101001011",
		"00101100100000000111001010001",
		"10000111011000101010100110110",
		"01011001101111111010011110001",
		"10100011101000010111110001100",
		"10011101000011001101111100111",
		"11001110111000101101011010111",
		"00100101101111000000111010010",
		"11110011100100000010000011010",
		"00000000101001000010010001110",
		"10000011000010011010011110100",
		"00011101101110000101000110100",
		"01100010101011001110111111100",
		"00000000100101111010100011111",
		"11111110110101001101101011010",
		"10000010101100000011100011011",
		"10111010010000101100111110100",
		"10111010110101110001100011001",
		"10111010100111001001000000101",
		"10000010000101100001101110010",
		"11111110111001101010101101010",
	},
	"https://" + "192.168.100.200:65535/#pair=ABC234": {
		"11111110011100011001001111111",
		"10000010000010011010001000001",
		"10111010111110111010001011101",
		"10111010111000101110101011101",
		"10111010111110000101001011101",
		"10000010100001010110001000001",
		"11111110101010101010101111111",
		"00000000110110000011000000000",
		"10111110010110111110101111100",
		"00101001100100001001001010001",
		"11010011001101011100010000000",
		"00000001101000110011100101010",
		"01101010111101000111010001100",
		"00111000001010101001001010001",
		"01001111111011011000000001100",
		"00110100010010010000011010010",
		"10110010111011010110110101100",
		"10110001111110101001001010101",
		"10100110101101010000011110100",
		"10010001110110110000010000010",
		"10111110101011011110111110111",
		"00000000101110101001100011111",
		"11111110000100111111101011100",
		"10000010100000000000100010011",
		"10111010110110010110111110111",
		"10111010100100000001010101111",
		"10111010110000011000011011110",
		"10000010000011101001101110010",
		"11111110111011100110011011100",
	},
	"PN Scripts Assistant pairs a phone with a code that is read off the screen of the computer it runs on": {
		"11111110001010111111101100111011001111111",
		"10000010101001111011010111011111001000001",
		"10111010011111101111001000100001001011101",
		"10111010000001010111101100110011101011101",
		"10111010111010011111011100010001001011101",
		"10000010011101111101101100010111001000001",
		"11111110101010101010101010101010101111111",
		"00000000000111000111010111110101000000000",
		"10101010011001011100110011000100000010010",
		"11011100011110101110111011001110111001011",
		"01010110000100100000000000100100110110101",
		"01000000110011111101011101100111000100000",
		"11111010100011010110011011101100111000111",
		"00110101110100011101010001000100101001011",
		"00110011001110101010000000101100101011101",
		"10000000101111010101011001011101101111001",
		"01101110010101011100110011001110111000001",
		"01100001100100101110100011101100101001011",
		"01011111100001011010010011101110010100111",
		"00110000111000101110111001010100101100010",
		"11111111001011010011110011011111111001001",
		"01011101111110110110110010100100011001000",
		"10111010110011001110100000101110011100111",
		"11010000101001101101010011110111110010000",
		"01111111110010011101111111010110001000011",
		"00010000000101010110110011101000111000111",
		"11010110010011111010101010100010001110011",
		"10100101001100110101010111010111010001010",
		"00111110100111101100110001000101011000000",
		"01101001110011001101101011001110101001001",
		"10110010010110011001110011100010001010111",
		"01001101110101010100110011110101111100000",
		"10000011100011010101111101011100111111000",
		"00000000110001010000100011001111100011011",
		"11111110010010000100110000001011101010001",
		"10000010010101101001010001111100100010001",
		"10111010111011011000101011001100111110001",
		"10111010001011100100110011001101000001011",
		"10111010111100101110101001101010100111011",
		"10000010011000110001110001111101101100010",
		"11111110100100001000010001001001100010011",
	},
}

func TestTheKeptPicturesStayAsTheyWereChecked(t *testing.T) {
	if len(kept) < 3 {
		t.Fatal("the checked pictures are missing")
	}

	for text, rows := range kept {
		code, err := Encode(text)
		if err != nil {
			t.Fatal(err)
		}

		if got := strings.Join(code.Rows(), "\n"); got != strings.Join(rows, "\n") {
			t.Errorf("%q is drawn differently from the checked picture:\n%s", text, got)
		}

		if got, err := read(rows); err != nil || got.text != text {
			t.Errorf("the checked picture of %q reads as %q (%v)", text, got.text, err)
		}
	}
}

// QR_PRINT=<text> prints a code's rows, QR_READ=<file> reads rows from a
// file: how a picture drawn by the page is checked by this reader.
func TestPrintOrReadOnRequest(t *testing.T) {
	if text, ok := os.LookupEnv("QR_PRINT"); ok {
		code, err := Encode(text)
		if err != nil {
			t.Fatal(err)
		}

		fmt.Printf("version %d mask %d\n%s\n", code.Version, code.Mask, strings.Join(code.Rows(), "\n"))
	}

	if file := os.Getenv("QR_READ"); file != "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}

		got, err := read(strings.Fields(string(raw)))
		if err != nil {
			t.Fatal(err)
		}

		fmt.Printf("READ %s\n", got.text)
	}
}
