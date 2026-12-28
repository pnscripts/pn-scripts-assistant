package docindex

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/store"
)

// A document read only in part says so on its row and in every search, found
// or not: what is missing may stand in the rest of it.
func TestADocumentReadInPartIsKnownAsOne(t *testing.T) {
	db := opened(t)
	dir := t.TempDir()

	write(t, filepath.Join(dir, "naem.txt"), lease)
	write(t, filepath.Join(dir, "log.txt"), strings.Repeat("Плакатите се печатат в понеделник сутрин.\n", 5<<20/78))

	f, err := os.Create(filepath.Join(dir, "half.docx"))
	if err != nil {
		t.Fatal(err)
	}

	z := zip.NewWriter(f)
	w, _ := z.Create("word/document.xml")
	_, _ = w.Write([]byte(`<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>The boiler is serviced in May.</w:t></w:r></w:p><w:p><w:r><w:t>Notice </w:x`))
	z.Close()
	f.Close()

	if _, err := Take(context.Background(), db, []Root{rootOf(t, dir)}, nil, Model, EachBite); err != nil {
		t.Fatal(err)
	}

	got := reasons(t, db)
	if got["naem.txt"] != "" || got["log.txt"] != store.ReasonLong || got["half.docx"] != store.ReasonDamaged {
		t.Errorf("%v", got)
	}

	x := &Index{DB: db, Model: Model}

	for _, question := range []string{"when is the boiler serviced", "zeppelin"} {
		hits, way, err := x.Search(context.Background(), question, nil, 3)
		if err != nil {
			t.Fatal(err)
		}

		if said := Format(hits, way); !strings.Contains(said, `Read only in part`) || !strings.Contains(said, `"half.docx", "log.txt"`) || strings.Contains(said, `"naem.txt",`) {
			t.Errorf("%s: %s", question, said)
		}
	}

	// A protected file is not named.
	x = &Index{DB: db, Model: Model, Hidden: func(path string) bool { return filepath.Base(path) == "log.txt" }}

	if _, way, _ := x.Search(context.Background(), "zeppelin", nil, 3); len(way.Part) != 1 {
		t.Errorf("%v", way.Part)
	}
}
