package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCallsAreCountedByDay(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	for _, call := range [][2]string{
		{"read_file", ""}, {"read_file", ""}, {"read_file", ""},
		{"list_todos", "todo"}, {"list_todos", "todo"},
		{"list_todos", ""},
		{"todo", "todo"}, // a merged name that is its own part: through nothing
		{CountedSkill, ""}, {CountedIntegration, "anything"},
	} {
		if err := d.CountToolUse(call[0], call[1]); err != nil {
			t.Fatal(err)
		}
	}

	used, err := d.ToolUse()
	if err != nil {
		t.Fatal(err)
	}

	var got []string

	for _, u := range used {
		got = append(got, u.Name+"<"+u.Through+"="+string(rune('0'+u.Times)))

		if u.First != u.Last || len(u.First) != 10 {
			t.Errorf("a line holds more than a day: %+v", u)
		}
	}

	// The most used first, then by name.
	want := "read_file<=3 list_todos<todo=2 (a skill)<=1 (an integration)<=1 list_todos<=1 todo<=1"
	if strings.Join(got, " ") != want {
		t.Errorf("counted\n%s\nwant\n%s", strings.Join(got, " "), want)
	}

	n, err := d.ForgetToolUse()
	if err != nil || n != 6 {
		t.Errorf("emptied %d lines (%v), want 6", n, err)
	}

	if used, _ := d.ToolUse(); len(used) != 0 {
		t.Errorf("%d lines left after emptying", len(used))
	}
}

/*
 * Nothing but a built-in tool's name is ever kept.
 *
 * The caller hands in only names it knows; this is the second lock. A
 * sentence, a path, an address, a name with a capital or a space in it, and
 * anything long, is not written at all, and that is not an error: a count
 * that failed a turn would be worse than a count that missed one.
 */
func TestOnlyANameThatLooksBuiltInIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain.sqlite")

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	for _, name := range []string{
		"", " ", "Read_File", "read file", "read-file", "/home/somebody/tax.pdf", "maria@example.com",
		"call my doctor about the results", "x", "9lives", "drop table tool_use; --",
		strings.Repeat("a", 49), "(a skill) ", "(my skill)", "tool\nname", "инструмент",
	} {
		if err := d.CountToolUse(name, ""); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}

	// And what it was reached through is held to the same shape.
	if err := d.CountToolUse("read_file", "the tax return for 2026"); err != nil {
		t.Fatal(err)
	}

	used, err := d.ToolUse()
	if err != nil {
		t.Fatal(err)
	}

	if len(used) != 1 || used[0].Name != "read_file" || used[0].Through != "" || used[0].Times != 1 {
		t.Fatalf("kept %+v, want read_file once and nothing else", used)
	}

	// The table has room for a name, what it was reached through, a day and
	// a number. A column added for anything else has to change this test.
	rows, err := d.sql().Query(`SELECT name FROM pragma_table_info('tool_use') ORDER BY cid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var columns []string

	for rows.Next() {
		var name string

		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}

		columns = append(columns, name)
	}

	if strings.Join(columns, ",") != "name,through,day,times" {
		t.Errorf("tool_use has the columns %v", columns)
	}

	// On disk, too: none of the refused words reached the file.
	d.Close()

	var all []byte

	for _, file := range []string{path, path + "-wal"} {
		raw, err := os.ReadFile(file)
		if err == nil {
			all = append(all, raw...)
		}
	}

	for _, word := range []string{"tax.pdf", "maria@example.com", "my doctor", "tax return"} {
		if strings.Contains(string(all), word) {
			t.Errorf("%q is readable in the database file", word)
		}
	}
}

func TestTheCountWorksOnASealedBrain(t *testing.T) {
	d, err := OpenSealed(filepath.Join(t.TempDir(), "brain.sqlite"), sealKey(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	if err := d.CountToolUse("pnsealed1", ""); err != nil {
		t.Fatal(err)
	}

	if err := d.CountToolUse("read_file", "todo"); err != nil {
		t.Fatal(err)
	}

	used, err := d.ToolUse()
	if err != nil || len(used) != 2 {
		t.Fatalf("%+v, %v", used, err)
	}
}

func TestWhichToolsWereRunBeforeIsReadFromBothRecords(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	conv, _ := d.NewConversation("t")

	// One asked for approval and never run, one done, one never touched.
	if _, err := d.RecordInvocation(conv, "click", `{"x":1}`, "Click Save", "mutating"); err != nil {
		t.Fatal(err)
	}

	if _, err := d.AddDeed(Deed{Tool: "vat_summary", Summary: "A month of VAT", Outcome: "done"}); err != nil {
		t.Fatal(err)
	}

	ran, err := d.ToolsRunBefore([]string{"click", "type_text", "vat_summary", "lesson", "no such; tool"})
	if err != nil {
		t.Fatal(err)
	}

	if !ran["click"] || !ran["vat_summary"] || ran["type_text"] || ran["lesson"] || len(ran) != 2 {
		t.Errorf("ran is %v", ran)
	}

	// The once is the caller's to mark, after it has acted on the answer.
	const chore = "test: once"

	if done, err := d.ChoreDone(chore); err != nil || done {
		t.Fatalf("done before it was marked: %v, %v", done, err)
	}

	for range 2 {
		if err := d.MarkChore(chore); err != nil {
			t.Fatal(err)
		}
	}

	if done, err := d.ChoreDone(chore); err != nil || !done {
		t.Errorf("not done after it was marked: %v, %v", done, err)
	}

	if done, _ := d.ChoreDone("test: another"); done {
		t.Error("a chore with another name was taken for this one")
	}
}
