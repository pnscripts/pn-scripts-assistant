package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/tools"
)

// The pack for the accountant is Pro's: refused in words before Pro, kept
// as a new workbook in the documents folder with Pro, never over a file
// that is there, and never for a period with nothing in it.
func TestThePackForTheAccountantComesWithPro(t *testing.T) {
	base, _, _ := proServer(t)

	folder := t.TempDir()
	was := packFolder
	packFolder = func() string { return folder }

	t.Cleanup(func() { packFolder = was })

	for _, inv := range []string{
		`{"kind":"sale","number":"0000000001","date":"2026-09-02","party":"Алфа ООД","net":"1000","rate":"20","keep":true}`,
		`{"kind":"purchase","number":"77","date":"2026-09-04","party":"Гама","net":"100","rate":"20","keep":true}`,
	} {
		if status, out := codePost(t, base+"/api/books/invoices", inv); status != http.StatusOK {
			t.Fatalf("an invoice was not kept: %d %v", status, out)
		}
	}

	// Before Pro: refused, said why, nothing written.
	status, out := codePost(t, base+"/api/books/pack", `{"period":"2026-09","lang":"en"}`)
	if status != http.StatusBadRequest || out["why"] != "pro" {
		t.Fatalf("a pack without Pro: %d %v", status, out)
	}

	if left, _ := os.ReadDir(folder); len(left) != 0 {
		t.Fatalf("a refused pack left %d files", len(left))
	}

	// The free summary is still free.
	if status, out := codePost(t, base+"/api/books/summary", `{"period":"2026-09"}`); status != http.StatusOK || out["result"] != "180.00" {
		t.Fatalf("the free summary: %d %v", status, out)
	}

	if status, out := codePost(t, base+"/api/pro/activate", `{"key":"`+proTestKey+`"}`); status != http.StatusOK {
		t.Fatalf("Pro was not activated: %d %v", status, out)
	}

	status, out = codePost(t, base+"/api/books/pack", `{"period":"2026-09","lang":"bg"}`)
	if status != http.StatusOK {
		t.Fatalf("a pack with Pro: %d %v", status, out)
	}

	path, _ := out["path"].(string)
	if filepath.Dir(path) != folder || !strings.HasSuffix(path, ".xlsx") || out["name"] != filepath.Base(path) {
		t.Fatalf("kept at %q, named %v", path, out["name"])
	}

	sheets, err := tools.ReadTables(context.Background(), path)
	if err != nil || len(sheets) != 3 {
		t.Fatalf("the pack reads back as %d sheets: %v", len(sheets), err)
	}

	if got := strings.Join(sheets[1].Rows[0], "|"); !strings.HasPrefix(got, "0000000001|2026-09-02|Алфа ООД||1000.00|20|200.00|1200.00") {
		t.Errorf("the sale in the pack: %s", got)
	}

	// A second one for the same period is a second file; the first is as it was.
	first, _ := os.ReadFile(path)

	status, out = codePost(t, base+"/api/books/pack", `{"period":"2026-09","lang":"bg"}`)
	if again, _ := out["path"].(string); status != http.StatusOK || again == path || !strings.Contains(again, "(2)") {
		t.Errorf("a second pack: %d %v", status, out)
	}

	if now, _ := os.ReadFile(path); string(now) != string(first) {
		t.Error("the first pack was written over")
	}

	// A month with nothing in it, and a period that is not one.
	if status, out := codePost(t, base+"/api/books/pack", `{"period":"2026-08","lang":"en"}`); status != http.StatusBadRequest || out["why"] != "empty" {
		t.Errorf("an empty month: %d %v", status, out)
	}

	if status, _ := codePost(t, base+"/api/books/pack", `{"period":"September","lang":"en"}`); status != http.StatusBadRequest {
		t.Errorf("a period that is not one: %d", status)
	}

	if left, _ := os.ReadDir(folder); len(left) != 2 {
		t.Errorf("%d files in the folder, want the two packs", len(left))
	}
}
