package tools

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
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
