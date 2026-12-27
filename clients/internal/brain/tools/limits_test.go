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

	// One wide row makes every row as wide.
	wide := anOds(t, func(w *bufio.Writer) {
		w.WriteString(`<table:table-row><table:table-cell table:number-columns-repeated="1000"><text:p>1</text:p></table:table-cell></table:table-row>` +
			`<table:table-row table:number-rows-repeated="240000"><table:table-cell><text:p>1</text:p></table:table-cell></table:table-row>`)
	})

	// The same with a workbook: a cell far to the right in every row.
	far := zipped(t, "far.xlsx", map[string]func(*bufio.Writer){"xl/worksheets/sheet1.xml": func(w *bufio.Writer) {
		w.WriteString(`<worksheet><sheetData><row r="1"><c r="A1"><v>1</v></c><c r="XFD1"><v>1</v></c></row>`)

		for i := 2; i <= 100000; i++ {
			fmt.Fprintf(w, `<row r="%d"><c r="A%d"><v>1</v></c></row>`, i, i)
		}

		w.WriteString(`</sheetData></worksheet>`)
	}})

	for name, path := range map[string]string{"bomb": bomb, "wide": wide, "far": far} {
		most, stop := uint64(0), make(chan bool)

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

		before := heap()
		_, err := summed(t, path)
		stop <- true

		if !errors.Is(err, ErrNotWhole) {
			t.Errorf("%s: %v", name, err)
		}

		if most > before && most-before > 700<<20 {
			t.Errorf("%s: %d MB", name, (most-before)>>20)
		}

		t.Logf("%s: %d MB", name, (max(most, before)-before)>>20)
	}

	honest := anOds(t, func(w *bufio.Writer) {
		for i := 0; i < 240000; i++ {
			fmt.Fprintf(w, `<table:table-row><table:table-cell><text:p>Client %d</text:p></table:table-cell><table:table-cell table:value="1"><text:p>1.00</text:p></table:table-cell></table:table-row>`, i)
		}
	})

	got, err := summed(t, honest)
	if err != nil || len(got.Rows) != 1 || !strings.HasPrefix(got.Rows[0][0], "240000") {
		t.Errorf("240 000 honest rows: %v %v", got.Rows, err)
	}
}
