package finder

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * Every folder a test makes is under the system's temporary folder, which
 * Temporary rightly calls temporary. A test about a brain somebody keeps
 * says the temporary folders are elsewhere.
 */
func keptHere(t *testing.T) {
	t.Helper()

	was := TemporaryBases
	TemporaryBases = func() []string { return []string{"/nowhere-temporary"} }

	t.Cleanup(func() { TemporaryBases = was })
}

// brainAt makes a brain at dir with id, facts and messages in it, and
// returns its key. The database is closed when it returns.
func brainAt(t *testing.T, dir, id string, facts []string, messages []string) *vault.Key {
	t.Helper()

	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	marker, _ := json.Marshal(map[string]any{"id": id, "schema": 1, "created": "2026-09-13T10:00:00Z"})
	if err := os.WriteFile(filepath.Join(dir, Marker), marker, 0o644); err != nil {
		t.Fatal(err)
	}

	key, err := vault.Generate()
	if err != nil {
		t.Fatal(err)
	}

	db, err := store.OpenSealed(filepath.Join(dir, Database), key)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, f := range facts {
		if _, err := db.AddFact("person", f, nil); err != nil {
			t.Fatal(err)
		}
	}

	if len(messages) > 0 {
		conv, err := db.NewConversation("t")
		if err != nil {
			t.Fatal(err)
		}

		for i, m := range messages {
			role := "user"
			if i%2 == 1 {
				role = "assistant"
			}

			if _, err := db.AddMessage(conv, role, "", "", m); err != nil {
				t.Fatal(err)
			}
		}
	}

	return key
}

func keysOf(m map[string]*vault.Key) Keys {
	return func(dir string) *vault.Key { return m[filepath.Clean(dir)] }
}

func TestMarkersAreReadByTheirRules(t *testing.T) {
	good := map[string]BrainMark{
		`{"id":"1789046639778292339","schema":1,"created":"2026-09-13T10:00:00Z"}`: {ID: "1789046639778292339", Schema: 1, Created: time.Date(2026, 9, 13, 10, 0, 0, 0, time.UTC)},
		`{"id":"abc_DEF-9"}`:                         {ID: "abc_DEF-9"},
		`{"id":"7","schema":null,"created":"later"}`: {ID: "7"},
		` {"id":"7","other":[1,2,{"x":1}]} `:         {ID: "7"},
	}

	for raw, want := range good {
		got, err := ParseMarker([]byte(raw))
		if err != nil || got != want {
			t.Errorf("%s: got %+v, %v; want %+v", raw, got, err, want)
		}
	}

	for _, raw := range []string{
		``, `null`, `[]`, `"id"`, `{"id":""}`, `{"id":7}`, `{"id":"a b"}`, `{"id":"../x"}`,
		`{"id":"` + strings.Repeat("9", 65) + `"}`, `{"id":"7","schema":"1"}`, `{"id":"7","schema":1.5}`,
		`{"id":"7","schema":-1}`, `{"id":"7"}{"id":"8"}`, `{"id":"7"`, "{\"id\":\"7\xff\"}",
		`{"id":"7","pad":"` + strings.Repeat("x", MostMarkerBytes) + `"}`,
	} {
		if m, err := ParseMarker([]byte(raw)); err == nil {
			t.Errorf("%.60q was read as a marker: %+v", raw, m)
		}
	}
}

func TestNotesAreReadByTheirRules(t *testing.T) {
	if p, err := ParsePointer([]byte(`{"path":"/media/you/DRIVE/PN-BRAIN-DATA/","id":"17"}`)); err != nil || p.Path != "/media/you/DRIVE/PN-BRAIN-DATA" || p.ID != "17" {
		t.Errorf("a note: %+v, %v", p, err)
	}

	if p, err := ParsePointer([]byte(`{"path":"/home/you/brain"}`)); err != nil || p.ID != "" {
		t.Errorf("a note with no id (before 0.7): %+v, %v", p, err)
	}

	for _, raw := range []string{`{}`, `{"path":""}`, `{"path":"relative/dir"}`, `{"path":"/a\u0000b"}`,
		`{"path":"/x","id":"no way"}`, `{"path":5}`, `garbage`} {
		if p, err := ParsePointer([]byte(raw)); err == nil {
			t.Errorf("%q was read as a note: %+v", raw, p)
		}
	}
}

func FuzzParseMarker(f *testing.F) {
	for _, s := range []string{`{"id":"1789046639778292339","schema":1,"created":"2026-09-13T10:00:00Z"}`, `{"id":"7"}`, `{}`, `[`, "\xff"} {
		f.Add([]byte(s))
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		m, err := ParseMarker(raw)
		if err != nil {
			return
		}

		// Whatever is accepted is an id that can be compared, shown and
		// used as a file name, and reads back the same.
		if (m.ID != "" && checkID(m.ID) != nil) || m.Schema < 0 {
			t.Fatalf("accepted %q as %+v", raw, m)
		}

		if m.ID == "" {
			return
		}

		again, err := ParseMarker([]byte(fmt.Sprintf(`{"id":%q,"schema":%d}`, m.ID, m.Schema)))
		if err != nil || again.ID != m.ID || again.Schema != m.Schema {
			t.Fatalf("%+v does not read back: %+v, %v", m, again, err)
		}
	})
}

func FuzzParsePointer(f *testing.F) {
	for _, s := range []string{`{"path":"/home/you/x","id":"17"}`, `{"path":"/"}`, `{"path":"C:\\x"}`, `{`} {
		f.Add([]byte(s))
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		p, err := ParsePointer(raw)
		if err != nil {
			return
		}

		if !filepath.IsAbs(p.Path) || strings.ContainsRune(p.Path, 0) || (p.ID != "" && checkID(p.ID) != nil) {
			t.Fatalf("accepted %q as %+v", raw, p)
		}
	})
}

func FuzzParseIndex(f *testing.F) {
	ix := Index{Version: 1, Brains: []Brain{{Path: "/home/you/b", ID: "1", Facts: 3}}, Sweep: Sweep{Left: []Pending{{Path: "/x", Depth: 2}}}}
	raw, _ := json.Marshal(ix)
	f.Add(raw)
	f.Add([]byte(`{"version":9}`))
	f.Add([]byte(`{"brains":[{"path":"rel"}]}`))

	f.Fuzz(func(t *testing.T, raw []byte) {
		ix, err := ParseIndex(raw)
		if err != nil {
			return
		}

		for _, b := range ix.Brains {
			if !filepath.IsAbs(b.Path) {
				t.Fatalf("accepted a brain at %q", b.Path)
			}
		}

		if ix.Version > IndexVersion {
			t.Fatalf("accepted version %d", ix.Version)
		}
	})
}

func TestWhatIsTemporaryIsTemporary(t *testing.T) {
	for path, want := range map[string]bool{
		os.TempDir(): true,
		filepath.Join(os.TempDir(), "TestX1/001"):          true,
		"/tmp/TestServer123/001":                           true,
		"/var/tmp/brain":                                   true,
		"/dev/shm/b":                                       true,
		"/home/you/.local/share/pn-scripts-assistant/data": false,
		"/media/you/DRIVE/PN-SCRIPTS-ASSISTANT-DATA":       false,
		"/tmpfiles/brain":                                  false,
	} {
		if got := Temporary(path); got != want {
			t.Errorf("Temporary(%q) = %v, want %v", path, got, want)
		}
	}

	if !InTrash("/home/you/.local/share/Trash/files/data") || !InTrash("/media/you/D/.Trash-1000/files/x") || InTrash("/home/you/Trashy") {
		t.Error("the trash is not told apart")
	}

	for path, want := range map[string]bool{
		"/home/you/backup/data": true, "/home/you/data.bak": true, "/home/you/brain-old": true,
		"/home/you/Резерв копие": true, "/home/you/data": false, "/home/you/bold": false, "/home/you/oldest": false,
		// Review 2.2: a drive labelled Backup, or a brain kept in a folder
		// named old, is still the brain; only its own name, or a folder
		// on the way plainly saying backup, makes it one.
		"/media/you/Backup/PN-SCRIPTS-ASSISTANT-DATA": false, "/run/media/you/BACKUP/data": false,
		"/home/you/old/PN-SCRIPTS-ASSISTANT-DATA": false, "/media/you/Backup/backups/data": true,
	} {
		if got := LooksLikeABackup(path); got != want {
			t.Errorf("LooksLikeABackup(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestAWalkFindsBrainsCopiesAndSkillsAndStopsWhereItShould(t *testing.T) {
	root := t.TempDir()

	brainAt(t, filepath.Join(root, "a", "PN-SCRIPTS-ASSISTANT-DATA"), "1", []string{"x"}, nil)
	brainAt(t, filepath.Join(root, "b", "c", "d"), "2", nil, nil)

	copyDir := filepath.Join(root, "copies", "one")
	os.MkdirAll(copyDir, 0o700)
	os.WriteFile(filepath.Join(copyDir, CopyMarker), []byte(`{"brain_id":"1"}`), 0o644)

	skill := filepath.Join(root, "proj", ".claude", "skills", "tidy")
	os.MkdirAll(skill, 0o700)
	os.WriteFile(filepath.Join(skill, SkillFile), []byte("---\nname: tidy\n---\n"), 0o644)

	// A brain inside node_modules and inside .git is not where anybody
	// keeps one; a brain inside a brain is the brain's own.
	brainAt(t, filepath.Join(root, "node_modules", "x"), "3", nil, nil)
	brainAt(t, filepath.Join(root, "a", "PN-SCRIPTS-ASSISTANT-DATA", "inner"), "4", nil, nil)

	// A loop of links, and a link to a brain: never followed.
	os.Symlink(root, filepath.Join(root, "b", "loop"))
	os.Symlink(filepath.Join(root, "a"), filepath.Join(root, "link-to-a"))

	var got []string

	p := Walk(context.Background(), []Pending{{Path: root}}, Limits{}, func(h Hit) {
		rel, _ := filepath.Rel(root, h.Path)
		got = append(got, string(h.Kind)+" "+rel)
	})

	sort.Strings(got)

	want := []string{"brain a/PN-SCRIPTS-ASSISTANT-DATA", "brain b/c/d", "copy copies/one", "skills proj/.claude/skills"}
	if fmt.Sprint(got) != fmt.Sprint(want) || !p.Done() {
		t.Errorf("found %v (%+v), want %v", got, p, want)
	}

	// Two folders down, b/c/d is not reached.
	got = nil
	Walk(context.Background(), []Pending{{Path: root}}, Limits{Depth: 2}, func(h Hit) { got = append(got, h.Path) })

	for _, g := range got {
		if strings.HasSuffix(g, filepath.Join("c", "d")) {
			t.Errorf("a walk two deep found %s", g)
		}
	}
}

func TestAWalkStoppedGoesOnWhereItStopped(t *testing.T) {
	root := t.TempDir()

	for i := 0; i < 300; i++ {
		os.MkdirAll(filepath.Join(root, fmt.Sprintf("d%03d", i), "x"), 0o700)
	}

	brainAt(t, filepath.Join(root, "d299", "x"), "9", nil, nil)

	calls := 0
	pause := errors.New("the person is using the computer")

	first := Walk(context.Background(), []Pending{{Path: root}}, Limits{Pace: func(context.Context, int) error {
		calls++
		if calls == 2 {
			return pause
		}

		return nil
	}}, func(Hit) { t.Error("found before the pause") })

	if first.Stopped != "paused" || len(first.Left) == 0 {
		t.Fatalf("not paused: %+v", first.Stopped)
	}

	var found []string

	second := Walk(context.Background(), first.Left, Limits{}, func(h Hit) { found = append(found, h.Path) })

	if !second.Done() || len(found) != 1 || first.Looked+second.Looked != 1+300+300 {
		t.Errorf("after the pause: found %v, looked %d+%d", found, first.Looked, second.Looked)
	}

	// Time and a count stop it too, and say so.
	if p := Walk(context.Background(), []Pending{{Path: root}}, Limits{Most: 10}, func(Hit) {}); p.Stopped != "most" || p.Looked != 10 {
		t.Errorf("most: %+v", p.Stopped)
	}

	if p := Walk(context.Background(), []Pending{{Path: root}}, Limits{Until: time.Now().Add(-time.Second)}, func(Hit) {}); p.Stopped != "time" {
		t.Errorf("time: %+v", p.Stopped)
	}
}

// fileState is every file of a folder by name, size, time and contents.
func fileState(t *testing.T, dir string) string {
	t.Helper()

	var lines []string

	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, _ := d.Info()
		sum := ""

		if !d.IsDir() {
			raw, _ := os.ReadFile(path)
			sum = fmt.Sprintf("%x", sha256.Sum256(raw))
		}

		lines = append(lines, fmt.Sprintf("%s %d %d %s", path, info.Size(), info.ModTime().UnixNano(), sum))

		return nil
	})

	return strings.Join(lines, "\n")
}

func TestLookingIntoABrainChangesNothingInIt(t *testing.T) {
	keptHere(t)

	dir := filepath.Join(t.TempDir(), "kept")
	key := brainAt(t, dir, "42", []string{"The dentist is on Tuesday.", "Мария is my sister"}, []string{"hello", "hi"})

	before := fileState(t, dir)
	b := Inspect(dir, keysOf(map[string]*vault.Key{dir: key}))

	if after := fileState(t, dir); after != before {
		t.Fatalf("looking changed the brain:\nbefore\n%s\nafter\n%s", before, after)
	}

	if b.ID != "42" || b.Facts != 2 || b.Messages != 2 || b.Conversations != 1 || b.Trouble != "" || b.Meaning == "" || b.Content == "" || !b.Ordinary() {
		t.Errorf("read as %+v", b)
	}

	// Without its key it is still counted and fingerprinted, by size.
	if nokey := Inspect(dir, nil); nokey.Facts != 2 || nokey.Content != b.Content || nokey.Meaning != "" {
		t.Errorf("without the key: %+v", nokey)
	}
}

/*
 * A brain still open in another program (or cut off by a pulled drive)
 * has its newest writes in the write-ahead file only. They are counted,
 * and the brain's own files are not touched by the counting.
 */
func TestAnOpenBrainsNewestWritesAreSeenAndNotTouched(t *testing.T) {
	keptHere(t)

	dir := filepath.Join(t.TempDir(), "open")
	key := brainAt(t, dir, "43", []string{"one"}, nil)

	db, err := store.OpenSealed(filepath.Join(dir, Database), key)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for i := 0; i < 5; i++ {
		db.AddFact("person", fmt.Sprintf("fact %d", i), nil)
	}

	if info, err := os.Stat(filepath.Join(dir, Database+"-wal")); err != nil || info.Size() == 0 {
		t.Fatalf("the test needs writes in the write-ahead file: %v", err)
	}

	before := fileState(t, dir)
	b := Inspect(dir, keysOf(map[string]*vault.Key{dir: key}))

	if after := fileState(t, dir); after != before {
		t.Fatalf("looking changed the open brain")
	}

	if b.Facts != 6 {
		t.Errorf("counted %d facts, want 6 (one closed, five in the write-ahead file)", b.Facts)
	}

	if _, err := db.AddFact("person", "after the look", nil); err != nil {
		t.Errorf("the brain could not be written after it was looked at: %v", err)
	}

	// And nothing of the private copy is left behind.
	if left, _ := filepath.Glob(filepath.Join(store.LookFolder(), "pn-look-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestABrainThatCannotBeReadIsStillFound(t *testing.T) {
	keptHere(t)

	dir := filepath.Join(t.TempDir(), "broken")
	brainAt(t, dir, "44", []string{"x"}, nil)
	os.WriteFile(filepath.Join(dir, Marker), []byte("{not json"), 0o644)

	b := Inspect(dir, nil)
	if b.Trouble == "" || b.Ordinary() || b.Facts != 1 {
		t.Errorf("a brain with a broken marker: %+v", b)
	}
}

func TestTheSameMeaningInOtherBytesIsTheSame(t *testing.T) {
	keptHere(t)

	root := t.TempDir()
	facts := []string{"The dentist is on Tuesday.", "Зъболекарят е във вторник."}
	k1 := brainAt(t, filepath.Join(root, "one"), "1", facts, []string{"Hello there", "Hi!"})
	// The same, written in the other order, with other spacing and case,
	// under another key (so every sealed byte differs).
	k2 := brainAt(t, filepath.Join(root, "two"), "1", []string{"зъболекарят  е във вторник", "the dentist is on tuesday"}, []string{"hello  there.", "hi"})
	k3 := brainAt(t, filepath.Join(root, "three"), "1", []string{"The dentist is on Thursday.", "Зъболекарят е във вторник.", "Зъболекарят е във вторник."}, []string{"Hello there", "Hi!"})

	keys := keysOf(map[string]*vault.Key{filepath.Join(root, "one"): k1, filepath.Join(root, "two"): k2, filepath.Join(root, "three"): k3})
	one, two, three := Inspect(filepath.Join(root, "one"), keys), Inspect(filepath.Join(root, "two"), keys), Inspect(filepath.Join(root, "three"), keys)

	if one.Meaning == "" || one.Meaning != two.Meaning {
		t.Errorf("the same meaning in other bytes: %s and %s", one.Meaning, two.Meaning)
	}

	if one.Meaning == three.Meaning {
		t.Error("another meaning has the same fingerprint")
	}

	m1, m3 := meaningOf(t, filepath.Join(root, "one"), k1), meaningOf(t, filepath.Join(root, "three"), k3)
	d := Compare(m1, m3)

	if d.Same() || len(d.Lost) != 1 || len(d.Gained) != 1 || len(d.Twice) != 1 || len(d.Contradicted) != 1 {
		t.Errorf("the difference: %+v", d)
	}

	if d.Contradicted[0] != [2]string{"the dentist is on tuesday", "the dentist is on thursday"} {
		t.Errorf("the contradiction: %q", d.Contradicted)
	}

	if !Compare(m1, m1).Same() {
		t.Error("a brain differs from itself")
	}
}

func meaningOf(t *testing.T, dir string, key *vault.Key) Meaning {
	t.Helper()

	db, err := store.OpenToLook(filepath.Join(dir, Database), key)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	m, err := ReadMeaning(db)
	if err != nil {
		t.Fatal(err)
	}

	return m
}

func TestNormalKeepsWhatChangesTheMeaning(t *testing.T) {
	for _, pair := range [][2]string{
		{"The meeting is at 10:30.", "the meeting is at 10:30"},
		{"Ёлка  е  тук!", "елка е тук"},
	} {
		if Normal(pair[0]) != Normal(pair[1]) {
			t.Errorf("%q and %q differ: %q, %q", pair[0], pair[1], Normal(pair[0]), Normal(pair[1]))
		}
	}

	for _, pair := range [][2]string{
		{"The meeting is at 10", "The meeting is at 11"},
		{"-5 degrees", "5 degrees"},
		{"3.5 kg", "35 kg"},
		{"not today", "today"},
	} {
		if Normal(pair[0]) == Normal(pair[1]) {
			t.Errorf("%q and %q mean different things and were made the same", pair[0], pair[1])
		}
	}
}

func TestWritingAFileWholeOrNotAtAll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.json")

	if err := WriteFileAtomic(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := WriteFileAtomic(path, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(path)
	entries, _ := os.ReadDir(dir)

	if string(raw) != "two" || len(entries) != 1 {
		t.Errorf("read %q, %d files", raw, len(entries))
	}

	// A folder that cannot be written: the old file stays whole.
	if os.Getuid() != 0 {
		os.Chmod(dir, 0o500)
		defer os.Chmod(dir, 0o700)

		if err := WriteFileAtomic(path, []byte("three"), 0o600); err == nil {
			t.Error("written into a folder that refuses")
		}

		if raw, _ := os.ReadFile(path); string(raw) != "two" {
			t.Errorf("after a refused write: %q", raw)
		}
	}
}

func TestTheIndexIsWrittenByOneAtATime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings", IndexName)

	var wg sync.WaitGroup

	for i := 0; i < 40; i++ {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()

			if err := updateIndexAt(path, func(ix *Index) {
				ix.Note(Brain{Path: fmt.Sprintf("/b/%02d", i), ID: "1"})
			}); err != nil {
				t.Error(err)
			}
		}(i)
	}

	wg.Wait()

	if ix := loadIndexAt(path); len(ix.Brains) != 40 {
		t.Errorf("%d of 40 brains in the index: a write was lost", len(ix.Brains))
	}

	// A damaged index is put aside and read as empty.
	os.WriteFile(path, []byte("{damaged"), 0o600)

	if ix := loadIndexAt(path); len(ix.Brains) != 0 {
		t.Error("a damaged index was read")
	}

	if aside, _ := filepath.Glob(path + ".damaged-*"); len(aside) != 1 {
		t.Errorf("the damaged index was not kept aside: %v", aside)
	}
}

// Drives named for a run replace the computer's own, and "none" is none.
func TestDrivesNamedForARunReplaceTheComputersOwn(t *testing.T) {
	base := t.TempDir()
	t.Setenv("PN_SCRIPTS_ASSISTANT_DRIVES", base)

	if got := Drives(); len(got) != 1 || got[0] != base {
		t.Errorf("drives %q", got)
	}

	if d, ok := DriveOf(filepath.Join(base, "STICK", "brain")); !ok || d != filepath.Join(base, "STICK") {
		t.Errorf("drive of a brain on a named drive: %q %v", d, ok)
	}

	if _, ok := DriveOf(base); ok {
		t.Error("the folder of drives is itself a drive")
	}

	t.Setenv("PN_SCRIPTS_ASSISTANT_DRIVES", "none")

	if got := Drives(); len(got) != 0 {
		t.Errorf("none named, drives %q", got)
	}
}

// A marker of "{}" (no id: a release before ids, a brain made by hand) is
// a brain as it always was to the program, not a damaged one.
func TestAMarkerWithNoIDIsStillABrain(t *testing.T) {
	keptHere(t)

	dir := filepath.Join(t.TempDir(), "old-brain")
	brainAt(t, dir, "7", nil, []string{"user: hello"})

	if err := os.WriteFile(filepath.Join(dir, Marker), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	b := Inspect(dir, nil)
	if b.Trouble != "" || b.ID != "" || !b.Ordinary() || b.Empty() {
		t.Errorf("%+v", b)
	}
}

/*
 * Review 2.6: a brain written while it is looked at (read in place, it
 * can be read half old and half new) is looked at again, so what is said
 * of it is one moment of it.
 */
func TestABrainWrittenWhileLookedAtIsLookedAtAgain(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	key := brainAt(t, dir, "1", nil, []string{"a"})

	looks := 0
	was := lookedAt
	lookedAt = func(string) {
		looks++
		if looks > 1 {
			return
		}

		db, err := store.OpenSealed(filepath.Join(dir, Database), key)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()

		conv, _ := db.NewConversation("later")
		db.AddMessage(conv, "user", "", "", "said while looked at")
	}
	t.Cleanup(func() { lookedAt = was })

	b := Inspect(dir, func(string) *vault.Key { return key })

	if looks != 2 || b.Messages != 2 {
		t.Errorf("looked %d times, %d messages; want 2 and 2", looks, b.Messages)
	}
}

// Review 3.3: a brain read from a private copy (it has writes in its
// write-ahead file) is copied again by the look itself when it changes;
// Inspect does not wrap that in copies of its own.
func TestABrainReadFromACopyIsLookedAtOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	key := brainAt(t, dir, "1", nil, []string{"a"})

	live, err := store.OpenSealed(filepath.Join(dir, Database), key)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()

	conv, _ := live.NewConversation("open")

	looks := 0
	was := lookedAt
	lookedAt = func(string) {
		looks++
		live.AddMessage(conv, "user", "", "", "still talking")
	}
	t.Cleanup(func() { lookedAt = was })

	Inspect(dir, func(string) *vault.Key { return key })

	if looks > 1 {
		t.Errorf("a copied brain was looked at %d times", looks)
	}
}
