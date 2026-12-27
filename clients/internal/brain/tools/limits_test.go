package tools

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/sheet"
)

/*
 * What is read only in part says so (review pass 2 of 2.0.9, findings 8 and
 * 9): a text longer than is read, a damaged file, a sheet with more rows
 * than are read. A total over some of the rows looks like a total.
 */

func zipped(t *testing.T, name string, parts map[string]func(*bufio.Writer)) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)

	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}

	z := zip.NewWriter(f)

	for part, fill := range parts {
		w, _ := z.Create(part)
		b := bufio.NewWriter(w)
		fill(b)
		b.Flush()
	}

	z.Close()
	f.Close()

	return path
}

func aWorkbook(t *testing.T, rows int, text string) string {
	t.Helper()

	return zipped(t, "sales.xlsx", map[string]func(*bufio.Writer){"xl/worksheets/sheet1.xml": func(w *bufio.Writer) {
		w.WriteString(`<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Client</t></is></c><c r="B1" t="inlineStr"><is><t>Amount</t></is></c></row>`)

		for i := 2; i <= rows+1; i++ {
			fmt.Fprintf(w, `<row r="%d"><c r="A%d" t="inlineStr"><is><t>%s %d</t></is></c><c r="B%d"><v>1</v></c></row>`, i, i, text, i, i)
		}

		w.WriteString(`</sheetData></worksheet>`)
	}})
}

func summed(t *testing.T, path string) (Calculated, error) {
	t.Helper()

	var recipe sheet.Recipe
	if err := json.Unmarshal([]byte(`{"aggregate":[{"column":"Amount","fn":"sum"}]}`), &recipe); err != nil {
		t.Fatal(err)
	}

	return Tables{}.Calculate(context.Background(), path, "", "", &recipe)
}

func heap() uint64 {
	var m runtime.MemStats

	runtime.GC()
	runtime.ReadMemStats(&m)

	return m.HeapAlloc
}

func TestATotalIsOverAllTheRowsOrIsNotGiven(t *testing.T) {
	// The reviewer's export: 90 000 rows, about 9 MB of text.
	path := aWorkbook(t, 90000, "A client whose name is quite long, as names in an export of a shop often are, "+strings.Repeat("x", 12))

	began := time.Now()

	got, err := summed(t, path)
	if err != nil {
		t.Fatal(err)
	}

	raw, _ := json.Marshal(got.Result)
	t.Logf("%s in %s", raw, time.Since(began))

	if !strings.Contains(string(raw), "90000") {
		t.Errorf("%s", raw)
	}

	if _, err := summed(t, aWorkbook(t, MaxTableRows+5, "A")); err == nil || !strings.Contains(err.Error(), "none is given") {
		t.Errorf("a sheet longer than is read: %v", err)
	}

	csv := filepath.Join(t.TempDir(), "sales.csv")
	_ = os.WriteFile(csv, []byte("Client,Amount\n"+strings.Repeat("Mira,1\n", MaxTableRows+5)), 0o600)

	if _, err := summed(t, csv); err == nil || !strings.Contains(err.Error(), "none is given") {
		t.Errorf("a .csv longer than is read: %v", err)
	}
}

func TestADocumentReadInPartSaysSo(t *testing.T) {
	long := zipped(t, "Lease.docx", map[string]func(*bufio.Writer){"word/document.xml": func(w *bufio.Writer) {
		w.WriteString(`<w:document xmlns:w="x"><w:body>`)

		for i := 0; i < mostText/64+10; i++ {
			w.WriteString("<w:p><w:r><w:t>" + strings.Repeat("rent and ", 7) + "</w:t></w:r></w:p>")
		}

		w.WriteString(`<w:p><w:r><w:t>The penalty is 40 euros.</w:t></w:r></w:p></w:body></w:document>`)
	}})

	broken := zipped(t, "Lease.docx", map[string]func(*bufio.Writer){"word/document.xml": func(w *bufio.Writer) {
		w.WriteString(`<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>The lease ends in May.</w:t></w:r></w:p><w:p><w:r><w:t>Notice </w:x`)
	}})

	for path, wants := range map[string]string{long: "holds more text than", broken: "This file is damaged"} {
		for _, question := range []string{"", "What is the penalty?"} {
			var told []Partly

			ctx := WithPartly(context.Background(), func(p Partly) { told = append(told, p) })
			args, _ := json.Marshal(map[string]string{"path": path, "question": question})

			said, err := ReadDocument{}.Execute(ctx, args)
			if err != nil || !strings.Contains(said, wants) {
				t.Errorf("%q: %.200q ... %v", question, said, err)
			}

			if len(told) != 1 || told[0].Damaged != (path == broken) {
				t.Errorf("the answer is not told: %+v", told)
			}
		}
	}
}

func anOds(t *testing.T, rows func(*bufio.Writer)) string {
	t.Helper()

	return zipped(t, "sales.ods", map[string]func(*bufio.Writer){"content.xml": func(w *bufio.Writer) {
		w.WriteString(`<office:document-content xmlns:office="o" xmlns:table="t" xmlns:text="x"><office:body><office:spreadsheet><table:table table:name="Sales">` +
			`<table:table-row><table:table-cell><text:p>Client</text:p></table:table-cell><table:table-cell><text:p>Amount</text:p></table:table-cell></table:table-row>`)
		rows(w)
		w.WriteString(`</table:table></office:spreadsheet></office:body></office:document-content>`)
	}})
}

// A few bytes can say that a cell and a row stand a million times: what is
// built has a limit, and past it the sheet is refused like a long one.
func TestASheetOfRepeatedCellsDoesNotFillTheMemory(t *testing.T) {
	bomb := anOds(t, func(w *bufio.Writer) {
		w.WriteString(`<table:table-row table:number-rows-repeated="1000000"><table:table-cell table:number-columns-repeated="1000"><text:p>1</text:p></table:table-cell></table:table-row>`)
	})

	// The same with a workbook: a cell in the last column of every row.
	far := zipped(t, "far.xlsx", map[string]func(*bufio.Writer){"xl/worksheets/sheet1.xml": func(w *bufio.Writer) {
		w.WriteString(`<worksheet><sheetData><row r="1"><c r="A1"><v>1</v></c><c r="B1" t="str"><v>Amount</v></c></row>`)

		for i := 2; i <= 1900; i++ {
			fmt.Fprintf(w, `<row r="%d"><c r="XFD%d"><v>1</v></c></row>`, i, i)
		}

		w.WriteString(`</sheetData></worksheet>`)
	}})

	commas := filepath.Join(t.TempDir(), "commas.csv")
	_ = os.WriteFile(commas, []byte("Client,Amount\n"+strings.Repeat(strings.Repeat(",", 1000)+"1\n", 40000)), 0o600)

	for name, path := range map[string]string{"bomb": bomb, "far": far, "commas": commas} {
		if _, err := peak(t, name, 500, func() (Calculated, error) { return summed(t, path) }); !errors.Is(err, ErrNotWhole) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// peak is a calculation with the most memory it took, held to a limit in MB.
func peak(t *testing.T, name string, limit uint64, run func() (Calculated, error)) (Calculated, error) {
	t.Helper()

	most, stop, before := uint64(0), make(chan bool), heap()

	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				var m runtime.MemStats

				runtime.ReadMemStats(&m)
				most = max(most, m.HeapAlloc)
			}
		}
	}()

	began := time.Now()
	got, err := run()
	stop <- true

	took := (max(most, before) - before) >> 20
	if took > limit {
		t.Errorf("%s: %d MB", name, took)
	}

	t.Logf("%s: %d MB, %s", name, took, time.Since(began).Round(time.Millisecond))

	return got, err
}

/*
 * Honest wide sheets are added up (review pass 4): a cell counts as it
 * stands, so one stray cell far to the right costs one row, and what 2.0.8
 * read is read.
 */
func TestAHonestWideSheetIsAddedUp(t *testing.T) {
	stray := func(rows int) string {
		return zipped(t, "stray.xlsx", map[string]func(*bufio.Writer){"xl/worksheets/sheet1.xml": func(w *bufio.Writer) {
			w.WriteString(`<worksheet><sheetData><row r="1"><c r="A1" t="str"><v>Client</v></c><c r="B1" t="str"><v>Amount</v></c></row>`)

			for i := 2; i <= rows+1; i++ {
				fmt.Fprintf(w, `<row r="%d"><c r="A%d" t="str"><v>C%d</v></c><c r="B%d"><v>1</v></c>`, i, i, i, i)

				if i == rows/2 {
					fmt.Fprintf(w, `<c r="XFD%d"><v>7</v></c>`, i)
				}

				w.WriteString(`</row>`)
			}

			w.WriteString(`</sheetData></worksheet>`)
		}})
	}

	wide := filepath.Join(t.TempDir(), "wide.csv")
	header := "Client,Amount"

	for i := 3; i <= 100; i++ {
		header += fmt.Sprintf(",C%d", i)
	}

	_ = os.WriteFile(wide, []byte(header+"\n"+strings.Repeat("Mira,1"+strings.Repeat(",22", 98)+"\n", 90000)), 0o600)

	long := anOds(t, func(w *bufio.Writer) {
		w.WriteString(`<table:table-row><table:table-cell table:number-columns-repeated="1000"><text:p>1</text:p></table:table-cell></table:table-row>`)

		for i := 1; i < 240000; i++ {
			fmt.Fprintf(w, `<table:table-row><table:table-cell><text:p>Client %d</text:p></table:table-cell><table:table-cell table:value="1"><text:p>1.00</text:p></table:table-cell></table:table-row>`, i)
		}
	})

	for _, c := range []struct {
		name, path, total string
	}{
		{"600 rows and a stray cell", stray(600), "600"}, {"100 000 rows and a stray cell", stray(100000), "100000"},
		{"90 000 rows of 100 columns", wide, "90000"}, {"240 000 rows, one of them wide", long, "240000"},
	} {
		got, err := peak(t, c.name, 700, func() (Calculated, error) { return summed(t, c.path) })
		if err != nil || len(got.Rows) != 1 || strings.TrimSuffix(got.Rows[0][0], ".00") != c.total {
			t.Errorf("%s: %v %v", c.name, got.Rows, err)
		}
	}

	// Looked over, and asked for its rows: as wide as its header.
	looked, err := Tables{}.Look(context.Background(), stray(600), "")
	if err != nil || len(looked.Header) != 16384 || len(looked.First[0]) != len(looked.Header) || looked.Summary.Columns[1].Sum != "600" ||
		looked.Summary.Columns[16383].Filled != 1 || looked.Summary.Columns[5].Kind != "empty" || looked.Summary.Columns[5].Blank != 600 {
		t.Errorf("%v", err)
	}
}
