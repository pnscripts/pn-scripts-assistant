package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

/*
 * Who set a reminder is kept with it, sealed like its words, and asked of
 * the database: the reminders of programs are never told apart by how
 * their words begin (review of 1.3.0).
 */
func TestWhoSetAReminderIsKeptWithItAndSealed(t *testing.T) {
	for name, sealed := range map[string]bool{"a sealed brain": true, "a brain with no key": false} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "brain.sqlite")

			var (
				d   *DB
				err error
			)

			if sealed {
				d, err = OpenSealed(path, sealKey(t))
			} else {
				d, err = Open(path)
			}

			if err != nil {
				t.Fatal(err)
			}

			at := time.Now().Add(time.Hour)

			mine, _ := d.AddReminder("From another program (petrel-zzq): water the plants", at)
			theirs, err := d.AddReminderFor("petrel-zzq 2.0", "From another program (petrel-zzq 2.0): call the bank", at)
			if err != nil {
				t.Fatal(err)
			}

			got, err := d.RemindersOfPrograms()
			if err != nil || len(got) != 1 || got[0].ID != theirs.ID || got[0].AskedBy != "petrel-zzq 2.0" {
				t.Fatalf("the reminders of programs: %+v, %v", got, err)
			}

			all, _ := d.Reminders(false, 10)
			if len(all) != 2 || all[0].ID != mine.ID || all[0].AskedBy != "" || all[1].AskedBy != "petrel-zzq 2.0" {
				t.Fatalf("every reminder: %+v", all)
			}

			// Said is no longer waiting.
			d.MarkReminderSaid(theirs.ID, theirs.At, time.Now())

			if got, _ := d.RemindersOfPrograms(); len(got) != 0 {
				t.Errorf("a reminder said is still counted as waiting: %+v", got)
			}

			d.Close()

			if !sealed {
				return
			}

			raw, _ := os.ReadFile(path)
			wal, _ := os.ReadFile(path + "-wal")

			if strings.Contains(string(raw)+string(wal), "petrel-zzq") {
				t.Error("who set a reminder is readable on disk")
			}
		})
	}
}

// Naming who set the reminders an older version left runs once, touches
// only the ones not said that name nobody, and leaves what it is told to.
func TestNamingTheRemindersOfAnOlderVersionRunsOnce(t *testing.T) {
	d, err := OpenSealed(filepath.Join(t.TempDir(), "brain.sqlite"), sealKey(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { d.Close() })

	at := time.Now().Add(time.Hour)

	theirs, _ := d.AddReminder("theirs", at)
	mine, _ := d.AddReminder("mine", at)
	said, _ := d.AddReminder("theirs, said", at)
	d.MarkReminderSaid(said.ID, said.At, time.Now())

	asked := 0

	name := func(r Reminder) string {
		asked++

		if strings.HasPrefix(r.What, "theirs") {
			return "Cursor 3.0"
		}

		return ""
	}

	n, err := d.NameRemindersOnce("test chore", name)
	if err != nil || n != 1 || asked != 2 {
		t.Fatalf("named %d after asking about %d: %v", n, asked, err)
	}

	got, _ := d.RemindersOfPrograms()
	if len(got) != 1 || got[0].ID != theirs.ID || got[0].AskedBy != "Cursor 3.0" {
		t.Fatalf("after naming: %+v", got)
	}

	all, _ := d.Reminders(true, 10)
	for _, r := range all {
		if (r.ID == mine.ID || r.ID == said.ID) && r.AskedBy != "" {
			t.Errorf("a reminder it was not told to name was named: %+v", r)
		}
	}

	if n, err := d.NameRemindersOnce("test chore", name); err != nil || n != 0 || asked != 2 {
		t.Errorf("the second time: named %d, asked about %d, %v", n, asked, err)
	}
}

// What waits that is not marked is counted in one query, marks of every
// other kind and no mark at all included.
func TestLessonsNotMarkedAreCountedTogether(t *testing.T) {
	d := open(t)

	d.AddLesson(0, "a", "proposed", "told", "")
	d.AddLesson(0, "b", "proposed", "high", "")
	d.AddLesson(0, "c", "proposed", "", "")
	d.AddLesson(0, "d", "rejected", "high", "")

	if n, err := d.CountLessonsNotMarked("proposed", "told"); err != nil || n != 2 {
		t.Errorf("not marked: %d, %v", n, err)
	}
}
