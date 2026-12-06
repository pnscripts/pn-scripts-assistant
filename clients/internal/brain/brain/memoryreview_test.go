package brain

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/undo"
)

/*
 * The review of the Memory screen (06.12.2026): each finding with a test
 * seen failing on a8dca91.
 */

// keptWrite writes a file the way a tool does (the copy first), and its deed.
func keptWrite(t *testing.T, b *Brain, path, before, after string) int64 {
	t.Helper()

	if before != "" {
		_ = os.WriteFile(path, []byte(before), 0o644)
	}

	undo.Keep(b.Root, path, "written")
	_ = os.WriteFile(path, []byte(after), 0o644)

	id, err := b.DB.AddDeed(store.Deed{Tool: "write_file", Summary: "Write", Outcome: agent.DeedDone,
		Changes: true, Touched: path, CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}

	return id
}

// 1. Switched off by its owner, Put back is refused here as in a turn.
func TestPutBackHonoursWhatItsOwnerSwitchedOff(t *testing.T) {
	b := testBrain(t)
	path := filepath.Join(t.TempDir(), "notes.txt")
	id := keptWrite(t, b, path, "before", "after")

	if _, err := b.ChangeConfig(func(c *config.Config) { c.TurnedOff = append(c.TurnedOff, "tool:put_it_back") }); err != nil {
		t.Fatal(err)
	}

	if _, err := b.PutBackDeed(context.Background(), id, ""); !errors.Is(err, ErrPutBackOff) {
		t.Errorf("put back switched off: %v", err)
	}

	if body, _ := os.ReadFile(path); string(body) != "after" {
		t.Errorf("a switched-off put back restored the file: %q", body)
	}
}

// 2. The kept copy is the deed's own file, by its exact name, and recent.
func TestPutBackFindsOnlyTheDeedsOwnCopy(t *testing.T) {
	b := testBrain(t)
	dir := t.TempDir()

	upper := filepath.Join(dir, "Notes.md")
	lower := filepath.Join(dir, "notes.md")

	// A copy of another file whose name differs only in case.
	undo.Keep(b.Root, lower, "written")
	_ = os.WriteFile(lower, []byte("theirs"), 0o644)
	_ = os.WriteFile(upper, []byte("mine"), 0o644)

	id, _ := b.DB.AddDeed(store.Deed{Tool: "write_file", Summary: "Write", Outcome: agent.DeedDone,
		Changes: true, Touched: upper, CreatedAt: time.Now()})

	if samePath(upper, lower) {
		t.Skip("this system names files without regard to case")
	}

	if _, err := b.PutBackPreview(id); !errors.Is(err, ErrNothingToPutBack) {
		t.Errorf("another file's copy was offered: %v", err)
	}

	if _, err := b.PutBackDeed(context.Background(), id, ""); err == nil {
		t.Error("another file's copy was put back")
	}

	if body, _ := os.ReadFile(lower); string(body) != "theirs" {
		t.Errorf("the other file changed: %q", body)
	}

	// A copy kept long before the deed is not its copy.
	old := filepath.Join(dir, "old.txt")
	undo.Keep(b.Root, old, "written")
	_ = os.WriteFile(old, []byte("x"), 0o644)

	late, _ := b.DB.AddDeed(store.Deed{Tool: "write_file", Summary: "Write", Outcome: agent.DeedDone,
		Changes: true, Touched: old, CreatedAt: time.Now().Add(10 * time.Minute)})

	if _, err := b.PutBackPreview(late); !errors.Is(err, ErrNothingToPutBack) {
		t.Errorf("a copy ten minutes older than its deed was offered: %v", err)
	}
}

// 6. A file changed on disk after the change is said to be, before Put back.
func TestThePreviewSaysWhenTheFileChangedSince(t *testing.T) {
	b := testBrain(t)
	path := filepath.Join(t.TempDir(), "plan.txt")
	id := keptWrite(t, b, path, "before", "after")

	if p, err := b.PutBackPreview(id); err != nil || p.ChangedSince {
		t.Fatalf("%+v %v", p, err)
	}

	later := time.Now().Add(time.Minute)
	_ = os.Chtimes(path, later, later)

	if p, _ := b.PutBackPreview(id); !p.ChangedSince {
		t.Error("a file changed since is not said to be")
	}
}

// 7. A correction goes with what it corrected: a new reading of the
// document replaces it, and it is listed with the document.
func TestACorrectionGoesWithItsDocument(t *testing.T) {
	b := testBrain(t)
	b.Learner.Curator.Embedder = fixedEmbedder{}

	source := "document:/docs/ivan.pdf"
	old, _ := b.DB.AddFactFrom("document", "Pay by the 15th.", source, []float32{1, 0})

	corrected, err := b.CorrectFact(context.Background(), old, "Pay by the 10th.")
	if err != nil {
		t.Fatal(err)
	}

	same, _ := b.DB.FactsFromSource(source)
	if len(same) != 1 || same[0].ID != corrected {
		t.Fatalf("a new reading of the document would not replace the correction: %+v", same)
	}

	if path, ok := pathOf(store.CorrectedFrom + source); !ok || path != "/docs/ivan.pdf" {
		t.Errorf("a correction of a document is not retired with it: %q %v", path, ok)
	}

	// Who asked from where: Decide with OnADevice is on the record as such.
	inv, _ := b.DB.RecordInvocation(0, "write_file", `{"path":"/tmp/zz-none/x","content":"x"}`, "Write", "mutating")
	_, _ = b.Decide(OnADevice(context.Background()), inv, false)

	deeds, _ := b.DB.Deeds(store.DeedFilter{Tool: "write_file"})
	if len(deeds) == 0 || deeds[0].DecidedOn != store.DecidedOnDevice {
		t.Errorf("a no given on a device: %+v", deeds)
	}
}

// 1b. Refused for good under Permissions: a press is not a way round it.
func TestPutBackHonoursARefusalUnderPermissions(t *testing.T) {
	b := testBrain(t)
	path := filepath.Join(t.TempDir(), "notes.txt")
	id := keptWrite(t, b, path, "before", "after")

	if err := b.Permits.Remember("put_it_back", permits.Refuse, "test"); err != nil {
		t.Fatal(err)
	}

	if _, err := b.PutBackDeed(context.Background(), id, ""); err == nil {
		t.Error("put back refused under Permissions ran from the screen")
	}

	if body, _ := os.ReadFile(path); string(body) != "after" {
		t.Errorf("the file was put back: %q", body)
	}
}
