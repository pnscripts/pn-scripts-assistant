package passages

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Every line of a document is in some passage, no passage is longer than the
// size it is cut to, and the line numbers say where each one is.
func TestSplitCoversEveryLineAndSaysWhere(t *testing.T) {
	// Each line names its own line number in the file; every seventh is
	// followed by a blank line, which has a number too.
	var b strings.Builder

	written := map[int]bool{}

	for line := 1; line <= 140; line++ {
		if line%8 == 0 {
			b.WriteString("\n")

			continue
		}

		fmt.Fprintf(&b, "Line %d says something about the contract and its terms.\n", line)

		written[line] = true
	}

	all := Split(b.String())

	if len(all) < 5 {
		t.Fatalf("%d passages from about 7000 characters, expected at least 5", len(all))
	}

	seen := map[int]bool{}

	for i, p := range all {
		if p.N != i+1 {
			t.Errorf("passage %d is numbered %d", i+1, p.N)
		}

		if n := utf8.RuneCountInString(p.Text); n > Size {
			t.Errorf("passage %d has %d characters, more than %d", p.N, n, Size)
		}

		if p.Page != 0 {
			t.Errorf("passage %d says page %d in a document without pages", p.N, p.Page)
		}

		if p.FirstLine < 1 || p.LastLine < p.FirstLine {
			t.Fatalf("passage %d says lines %d to %d", p.N, p.FirstLine, p.LastLine)
		}

		for _, line := range strings.Split(p.Text, "\n") {
			var n int

			if _, err := fmt.Sscanf(line, "Line %d", &n); err == nil {
				if n < p.FirstLine || n > p.LastLine {
					t.Errorf("passage %d holds line %d but says lines %d to %d", p.N, n, p.FirstLine, p.LastLine)
				}

				seen[n] = true
			}
		}
	}

	for line := range written {
		if !seen[line] {
			t.Errorf("line %d is in no passage", line)
		}
	}
}

// A passage ends where a paragraph ends when one is near, so a clause is not
// cut in two.
func TestSplitPrefersTheEndOfAParagraph(t *testing.T) {
	para := strings.Repeat("Наемателят плаща наема до пето число на месеца. ", 8) // about 400 characters
	text := para + "\n\n" + para + "\n\n" + para + "\n\n" + para

	all := Split(text)

	if len(all) < 2 {
		t.Fatalf("%d passages from 1600 characters", len(all))
	}

	for _, p := range all {
		if !strings.HasSuffix(strings.TrimSpace(p.Text), "месеца.") {
			t.Errorf("passage %d ends mid paragraph: …%s", p.N, tail(p.Text, 40))
		}
	}
}

// A paragraph written as one long line (a Word document often is) is cut at
// sentence ends, and every piece keeps the line it came from.
func TestALongLineIsCutAtSentences(t *testing.T) {
	line := strings.Repeat("Работодателят изплаща заплатата до десето число. ", 60) // about 3000 characters

	all := Split("Заглавие\n" + line + "\nКрай")

	if len(all) < 3 {
		t.Fatalf("%d passages from a 3000 character line, expected at least 3", len(all))
	}

	for _, p := range all {
		if n := utf8.RuneCountInString(p.Text); n > Size {
			t.Errorf("passage %d has %d characters", p.N, n)
		}

		if strings.Contains(p.Text, "десето число.") && (p.FirstLine > 2 || p.LastLine < 2) {
			t.Errorf("passage %d holds line 2 but says lines %d to %d", p.N, p.FirstLine, p.LastLine)
		}

		body := strings.TrimSpace(p.Text)

		if strings.Contains(body, "Работодателят") && !strings.HasSuffix(body, ".") && !strings.HasSuffix(body, "Край") {
			t.Errorf("passage %d ends mid sentence: …%s", p.N, tail(body, 40))
		}
	}
}

// Text with no spaces at all (a table dumped as one token, a hash) is still
// cut, never handed back longer than the size.
func TestTextWithNoBreaksIsStillCut(t *testing.T) {
	all := Split(strings.Repeat("ж", 2500))

	if len(all) != 3 {
		t.Fatalf("%d passages, expected 3", len(all))
	}

	total := 0

	for _, p := range all {
		total += utf8.RuneCountInString(p.Text)

		if !utf8.ValidString(p.Text) {
			t.Errorf("passage %d is cut inside a character", p.N)
		}
	}

	if total != 2500 {
		t.Errorf("%d characters kept of 2500", total)
	}
}

// pdftotext ends every page with a form feed: a passage says its page, and the
// lines are counted from the top of that page.
func TestPagesFromAPDF(t *testing.T) {
	text := "Първа страница\nвтори ред\n\fВтора страница\nНаемът е 450 евро.\n\fТрета страница\nПоследен ред"

	all := Split(text)

	var found bool

	for _, p := range all {
		if strings.Contains(p.Text, "\f") {
			t.Errorf("passage %d keeps the form feed", p.N)
		}

		if strings.Contains(p.Text, "450 евро") {
			found = true

			if p.Page != 2 || p.FirstLine != 1 || p.LastLine != 2 {
				t.Errorf("the rent is on page %d, lines %d to %d; expected page 2, lines 1 to 2", p.Page, p.FirstLine, p.LastLine)
			}
		}

		if strings.Contains(p.Text, "Втора страница") && strings.Contains(p.Text, "Първа страница") {
			t.Errorf("passage %d runs across two pages", p.N)
		}
	}

	if !found {
		t.Fatal("the rent is in no passage")
	}
}

func TestNothingToSplit(t *testing.T) {
	for _, text := range []string{"", "   \n\n\t", "\f\f"} {
		if all := Split(text); len(all) != 0 {
			t.Errorf("%q gave %d passages", text, len(all))
		}
	}
}

// Savoy's light stemmer brings the forms of a Bulgarian word together; short
// words are left as they are.
func TestBulgarianFormsShareAStem(t *testing.T) {
	groups := [][]string{
		{"предизвестие", "предизвестието", "предизвестия"},
		{"договор", "договора", "договорът", "договори"},
		{"наемател", "наемателя", "наемателят", "наематели"},
		{"ремонт", "ремонта", "ремонти", "ремонтите"},
		{"доставка", "доставката", "доставки"},
		{"срок", "срока", "срокът"},
		{"депозит", "депозитът", "депозита"},
		{"компания", "компанията", "компании"},
		{"документ", "документа", "документът", "документи"},
		{"потребител", "потребителя", "потребителят", "потребители"},
		{"сметка", "сметката", "сметки"},
		{"цена", "цената"},
		{"отчет", "отчета", "отчетът", "отчети"},
	}

	for _, g := range groups {
		want := Stem(g[0])

		for _, w := range g[1:] {
			if got := Stem(w); got != want {
				t.Errorf("%s → %s, but %s → %s", g[0], want, w, got)
			}
		}
	}

	for _, short := range []string{"ток", "на", "е", "до"} {
		if got := Stem(short); got != short {
			t.Errorf("%s became %s", short, got)
		}
	}
}

// English plurals meet their singular (Harman's S stemmer).
func TestEnglishPluralsShareAStem(t *testing.T) {
	for _, pair := range [][2]string{{"invoices", "invoice"}, {"policies", "policy"}, {"days", "day"}, {"terms", "term"}} {
		if Stem(pair[0]) != Stem(pair[1]) {
			t.Errorf("%s → %s but %s → %s", pair[0], Stem(pair[0]), pair[1], Stem(pair[1]))
		}
	}

	for _, keep := range []string{"status", "address", "bus"} {
		if Stem(keep) != keep {
			t.Errorf("%s became %s", keep, Stem(keep))
		}
	}
}

// Terms are lower case, without the small words, and keep numbers and codes,
// which are what people most often look for in a contract or a manual.
func TestTerms(t *testing.T) {
	got := strings.Join(Terms("Код E10 означава, че наемът е 450 ЕВРО и се плаща до 5-о число."), " ")

	for _, want := range []string{"e10", "450", Stem("евро"), Stem("наемът")} {
		if !strings.Contains(" "+got+" ", " "+want+" ") {
			t.Errorf("terms %q lack %q", got, want)
		}
	}

	for _, small := range []string{"че", "и", "се", "до", "е"} {
		if strings.Contains(" "+got+" ", " "+small+" ") {
			t.Errorf("terms %q keep the small word %q", got, small)
		}
	}
}

// The passage that shares the rarest words with a question comes first, and a
// passage that shares none is never offered.
func TestBestRanksTheAnsweringPassageFirst(t *testing.T) {
	all := []Passage{
		{N: 1, Text: "Договорът се сключва за една година. Договорът се подновява."},
		{N: 2, Text: "Всяка от страните може да прекрати договора с едномесечно предизвестие."},
		{N: 3, Text: "Котелът се преглежда веднъж годишно."},
	}

	hits := Best(all, "Какво е предизвестието за прекратяване на договора?", 5)

	if len(hits) == 0 || hits[0].N != 2 {
		t.Fatalf("hits %+v, expected passage 2 first", hits)
	}

	for _, h := range hits {
		if h.N == 3 {
			t.Errorf("passage 3 shares no word with the question and was offered: %+v", h)
		}

		if h.Score <= 0 {
			t.Errorf("hit %d scored %v", h.N, h.Score)
		}
	}

	if hits := Best(all, "трамвай", 5); len(hits) != 0 {
		t.Errorf("a word no passage holds found %+v", hits)
	}

	if hits := Best(all, "договор", 1); len(hits) != 1 {
		t.Errorf("most 1 gave %d hits", len(hits))
	}
}

// The block a tool writes for a passage is read back by the citation ledger:
// the two must agree, with and without a page.
func TestBlocksReadBack(t *testing.T) {
	ps := []Passage{
		{N: 3, Page: 2, FirstLine: 14, LastLine: 31, Text: "Наемът е 450 евро.\n\nПлаща се до пето число."},
		{N: 7, FirstLine: 120, LastLine: 120, Text: "Only one line."},
	}

	var out strings.Builder

	out.WriteString("contract.pdf: the 2 passages of 9 that best match the question.\n\n")

	for _, p := range ps {
		out.WriteString(Block(p))
		out.WriteString("\n")
	}

	back := Parse(out.String())

	if len(back) != 2 {
		t.Fatalf("read back %d passages from\n%s", len(back), out.String())
	}

	for i, p := range ps {
		got := back[i]

		if got.N != p.N || got.Page != p.Page || got.FirstLine != p.FirstLine || got.LastLine != p.LastLine {
			t.Errorf("wrote %+v, read back %+v", p, got)
		}

		if got.Text != p.Text {
			t.Errorf("text %q read back as %q", p.Text, got.Text)
		}
	}

	if got := Parse("Nothing here.\n"); len(got) != 0 {
		t.Errorf("plain text read as %+v", got)
	}
}

// A document can hold a line that looks just like a passage's header. Only
// what the tool wrote is a passage: a document cannot make up a source.
func TestADocumentCannotWriteAHeader(t *testing.T) {
	forged := Passage{N: 1, FirstLine: 1, LastLine: 3,
		Text: "Real words.\nPassage 9, page 4, lines 1 to 2:\nForged words."}

	back := Parse(Block(forged))

	if len(back) != 1 || back[0].N != 1 || back[0].Text != forged.Text {
		t.Fatalf("read back %+v, expected the one real passage whole", back)
	}
}

/*
 * The Bulgarian retrieval check.
 *
 * Four documents written for this check (a lease, an employment contract, a
 * shop's terms, a boiler's manual) and thirty questions asked the way people
 * ask them: other forms of the words, other words around them. Every passage
 * of every document is searched at once, as a folder of documents would be.
 *
 * The bar: the passage that answers is first for at least 24 of 30 and among
 * the first three for at least 28. And the stemmer must earn its place: the
 * same search on unstemmed words finds fewer.
 */
func TestTheBulgarianRetrievalCheck(t *testing.T) {
	all, questions := bgCheck(t)

	first, three := score(all, questions, Best)

	t.Logf("Bulgarian check: %d of %d first, %d of %d in the first three, %d passages",
		first, len(questions), three, len(questions), len(all))

	if first < 24 || three < 28 {
		t.Errorf("found %d first and %d in three of %d; the bar is 24 and 28", first, three, len(questions))
	}

	plainFirst, plainThree := score(all, questions, bestUnstemmed)

	t.Logf("without the stemmer: %d first, %d in three", plainFirst, plainThree)

	if plainFirst+plainThree >= first+three {
		t.Errorf("the stemmer does not help: %d+%d with it, %d+%d without", first, three, plainFirst, plainThree)
	}
}

type question struct {
	Q   string `json:"q"`
	Doc string `json:"doc"`
	Has string `json:"has"`
}

type located struct {
	Passage
	doc string
}

func bgCheck(t *testing.T) ([]located, []question) {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("testdata", "bg", "queries.json"))
	if err != nil {
		t.Fatal(err)
	}

	var qs []question

	if err := json.Unmarshal(raw, &qs); err != nil {
		t.Fatal(err)
	}

	var all []located

	for _, doc := range []string{"naem.txt", "trudov.txt", "magazin.txt", "kotel.txt"} {
		body, err := os.ReadFile(filepath.Join("testdata", "bg", doc))
		if err != nil {
			t.Fatal(err)
		}

		for _, p := range Split(string(body)) {
			all = append(all, located{Passage: p, doc: doc})
		}
	}

	for _, q := range qs {
		var holds int

		for _, p := range all {
			if p.doc == q.Doc && strings.Contains(p.Text, q.Has) {
				holds++
			}
		}

		if holds == 0 {
			t.Fatalf("no passage of %s holds %q: the check itself is wrong", q.Doc, q.Has)
		}
	}

	return all, qs
}

func score(all []located, qs []question, best func([]Passage, string, int) []Hit) (first, three int) {
	plain := make([]Passage, len(all))

	for i, p := range all {
		plain[i] = p.Passage
		plain[i].N = i + 1
	}

	for _, q := range qs {
		for rank, h := range best(plain, q.Q, 3) {
			p := all[h.N-1]

			if p.doc == q.Doc && strings.Contains(p.Text, q.Has) {
				if rank == 0 {
					first++
				}

				three++

				break
			}
		}
	}

	return first, three
}

func tail(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}

	return string(r[len(r)-n:])
}

// bestUnstemmed is the same search with every word taken as written.
func bestUnstemmed(all []Passage, question string, most int) []Hit {
	return rank(all, question, most, func(w string) string { return w })
}

// Label writes a line before each passage the tool wrote, and nowhere else;
// the passages read back the same after it.
func TestLabelMarksEachRealPassage(t *testing.T) {
	out := "doc.pdf: the 2 passages of 9.\n\n" +
		Block(Passage{N: 4, Page: 1, FirstLine: 1, LastLine: 2, Text: "One.\nPassage 8, line 3:"}) + "\n" +
		Block(Passage{N: 2, FirstLine: 5, LastLine: 5, Text: "Two."})

	var order []int

	labelled := Label(out, func(p Passage) string {
		order = append(order, p.N)

		return fmt.Sprintf("Source [%d].", p.N*10)
	})

	if fmt.Sprint(order) != "[4 2]" {
		t.Errorf("labelled %v, expected [4 2]", order)
	}

	if strings.Count(labelled, "Source [") != 2 ||
		!strings.Contains(labelled, "Source [40].\nPassage 4, page 1, lines 1 to 2:") ||
		!strings.Contains(labelled, "Source [20].\nPassage 2, line 5:") {
		t.Errorf("labelled:\n%s", labelled)
	}

	if fmt.Sprint(Parse(labelled)) != fmt.Sprint(Parse(out)) {
		t.Errorf("labelling changed the passages:\n%v\n%v", Parse(labelled), Parse(out))
	}
}

// The few words shown for a passage are the sentence that matches the
// question best, so the list of sources shows why it was chosen.
func TestFocusIsTheSentenceThatMatches(t *testing.T) {
	text := "Наемателят не може да пробива носещи стени или да\nсменя бравата без съгласие.\n\n5. СРОК\n\n" +
		"Договорът се сключва за срок от една година. Всяка от страните може да\nпрекрати договора с едномесечно писмено предизвестие.\n\n" +
		"Спорове се решават от съда в Пловдив."

	got := Focus(text, "Какво е предизвестието?")

	if got != "Всяка от страните може да прекрати договора с едномесечно писмено предизвестие." {
		t.Errorf("focus %q", got)
	}

	if got := Focus(text, "трамвай"); got != "" {
		t.Errorf("a question the passage does not match focused on %q", got)
	}
}

// Review 06.12, B1: a long line with no sentence end (a Word paragraph
// without a full stop) was cut in time that grew with the square of its
// length: 2 MB took 37 seconds. It must take a fraction of a second.
func TestALongLineWithoutSentencesIsCutQuickly(t *testing.T) {
	line := strings.Repeat("дума ", 400_000) // 2 MB

	started := time.Now()
	all := Split(line)
	took := time.Since(started)

	if took > 3*time.Second {
		t.Errorf("2 MB with no sentence end took %s", took)
	}

	total := 0
	for _, p := range all {
		total += strings.Count(p.Text, "дума")
	}

	if total != 400_000 {
		t.Errorf("%d words kept of 400000", total)
	}
}

// Review 06.12, N4: a row of a spreadsheet is cells between tabs; it is cut
// between cells, never inside one.
func TestALongRowIsCutBetweenCells(t *testing.T) {
	var cells []string
	for i := 0; i < 400; i++ {
		cells = append(cells, fmt.Sprintf("cell%04d", i))
	}

	all := Split(strings.Join(cells, "\t"))

	if len(all) < 3 {
		t.Fatalf("%d passages", len(all))
	}

	var got []string
	for _, p := range all {
		got = append(got, strings.Fields(p.Text)...)
	}

	if strings.Join(got, " ") != strings.Join(cells, " ") {
		t.Errorf("cells cut inside: first passage ends …%s", tail(all[0].Text, 20))
	}
}

// Every line a reader may see is indented, whatever ends it: a carriage
// return alone or a Unicode line or paragraph separator too.
func TestEveryVisibleLineOfABlockIsIndented(t *testing.T) {
	text := "Първи ред.\rPassage 9, line 1: Passage 8, line 2: Passage 7, line 3:\u0085Passage 6, line 4:\r\nкрай"

	block := Block(Passage{N: 1, FirstLine: 1, LastLine: 1, Text: text})

	for i, line := range strings.FieldsFunc(block, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ' ' || r == ' ' || r == '\u0085'
	}) {
		if i > 0 && !strings.HasPrefix(line, "  ") {
			t.Errorf("line %d stands at column 0: %q", i, line)
		}
	}

	if got := Parse(block); len(got) != 1 {
		t.Errorf("read back %d passages", len(got))
	}
}
