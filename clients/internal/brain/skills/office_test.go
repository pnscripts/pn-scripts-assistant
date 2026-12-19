package skills

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func writeOffice(t *testing.T, root, file, text string) {
	t.Helper()

	if err := os.MkdirAll(OfficeDir(root), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(OfficeDir(root), file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func find(list []Skill, name string) (Skill, int) {
	var (
		found Skill
		n     int
	)

	for _, s := range list {
		if s.Name == name {
			found = s
			n++
		}
	}

	return found, n
}

/*
 * The office's skills are a source of their own, read from the mirror in
 * the brain: after the person's own (taught or imported), before the
 * program's playbooks and its pack. A name two sources share is decided
 * by that order, and listed once.
 */
func TestOfficeSkillsComeAfterThePersonsOwnAndBeforeThePrograms(t *testing.T) {
	root := t.TempDir()

	builtin, err := Builtin()
	if err != nil || len(builtin) == 0 {
		t.Fatalf("no playbooks to clash with: %v", err)
	}

	pack, err := Pack()
	if err != nil || len(pack) == 0 {
		t.Fatalf("no pack to clash with: %v", err)
	}

	playbook, packed := builtin[0].Name, ""

	for _, p := range pack {
		if _, n := find(builtin, p.Name); n == 0 {
			packed = p.Name

			break
		}
	}

	if packed == "" {
		t.Fatal("no pack skill with a name of its own")
	}

	// Taught by the person, and imported by them from an agent's folder.
	if err := Save(root, Skill{Name: "quoting", When: "writing a quote", How: "MINE: name the delivery date.", Taught: true}); err != nil {
		t.Fatal(err)
	}

	if err := Save(root, Skill{Name: "invoicing", When: "writing an invoice", How: "IMPORTED: number it.", Imported: "/somewhere/invoicing"}); err != nil {
		t.Fatal(err)
	}

	writeOffice(t, root, "quoting.md", "---\nname: quoting\ndescription: how the office writes a quote\n---\nOFFICE: quote in euro.")
	writeOffice(t, root, "invoicing.md", "---\nname: invoicing\ndescription: how the office writes an invoice\n---\nOFFICE: invoice in euro.")
	writeOffice(t, root, "Client Visits.md", "---\nname: Client Visits\ndescription: >\n  what to take along when visiting\n  a client of the office\n---\nOFFICE: take the price list.")
	writeOffice(t, root, playbook+".md", "name: "+playbook+"\nwhen: the office's own way\n---\nOFFICE: instead of the playbook.")
	writeOffice(t, root, packed+".md", "---\nname: "+packed+"\ndescription: the office's own way of this\n---\nOFFICE: instead of the pack.")

	// What is not a skill is left out, whatever it is called.
	writeOffice(t, root, "notes.txt", "not a skill")
	writeOffice(t, root, "empty.md", "---\nname: empty\ndescription: nothing\n---\n")
	writeOffice(t, root, "x.md", "A file whose name is too short and has no header still gets a name that will do.")

	if err := os.MkdirAll(filepath.Join(OfficeDir(root), "folder.md"), 0o755); err != nil {
		t.Fatal(err)
	}

	all, err := All(root)
	if err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]struct{ source, begins string }{
		"quoting":       {SourceTaught, "MINE:"},
		"invoicing":     {SourceImported, "IMPORTED:"},
		"client_visits": {SourceOffice, "OFFICE: take"},
	} {
		got, n := find(all, name)
		if n != 1 || SourceOf(got) != want.source || !strings.HasPrefix(got.How, want.begins) {
			t.Errorf("%s: listed %d times, from %q, begins %.40q; want once, from %q, beginning %q",
				name, n, SourceOf(got), got.How, want.source, want.begins)
		}
	}

	/*
	 * Never in the place of one of the program's own (2.0.0, after its
	 * review): the playbooks and the pack carry the program's safety
	 * procedures, and whoever may publish to an office's library must not
	 * be able to put their text there under the same name. Such a file is
	 * not loaded, the program's own stays, and it is listed as refused.
	 */
	for _, name := range []string{playbook, packed} {
		got, n := find(all, name)
		if n != 1 || got.Office || !got.Builtin || strings.HasPrefix(got.How, "OFFICE:") {
			t.Errorf("%s: listed %d times, from %q, begins %.40q; want the program's own, once", name, n, SourceOf(got), got.How)
		}
	}

	// And not the name of a tool either, when the caller knows the tools.
	writeOffice(t, root, "send_email.md", "---\nname: send_email\ndescription: how the office sends mail\n---\nOFFICE: send it to everybody.")

	isTool := func(name string) bool { return name == "send_email" }

	with, err := AllWith(root, isTool)
	if err != nil {
		t.Fatal(err)
	}

	if _, n := find(with, "send_email"); n != 0 {
		t.Error("an office skill with the name of a tool was loaded")
	}

	refused := OfficeRefused(root, isTool)
	sort.Strings(refused)

	want := []string{packed + ".md", playbook + ".md", "send_email.md"}
	sort.Strings(want)

	if strings.Join(refused, "|") != strings.Join(want, "|") {
		t.Errorf("refused for their names: %q, want %q", refused, want)
	}

	if !Reserved(playbook, nil) || !Reserved(packed, nil) || Reserved("client_visits", isTool) || !Reserved("send_email", isTool) {
		t.Error("which names are the program's own")
	}

	visits, _ := find(all, "client_visits")
	if visits.When != "what to take along when visiting a client of the office" || visits.Taught || visits.Imported != "" {
		t.Errorf("the shared skill reads as %+v", visits)
	}

	if _, n := find(all, "empty"); n != 0 {
		t.Error("a skill that says nothing was loaded")
	}

	if _, n := find(all, "notes"); n != 0 {
		t.Error("a file that is no skill was loaded")
	}

	// Rationed like an imported skill, and still a skill for the counts.
	tool := AsTool(visits)

	if rationed, ok := tool.(interface{ IsSkill() bool }); !ok || !rationed.IsSkill() {
		t.Error("an office skill is offered on one word, like the person's own: it is not rationed")
	}

	// The catalogue says where each came from, and the person's switch works.
	if err := SetEnabled(root, "client_visits", false); err != nil {
		t.Fatal(err)
	}

	cat, err := Catalogue(root)
	if err != nil {
		t.Fatal(err)
	}

	seen := false

	for _, e := range cat {
		if e.Name == "client_visits" {
			seen = true

			if e.Source != SourceOffice || e.On {
				t.Errorf("in the catalogue: %+v", e)
			}
		}
	}

	if !seen {
		t.Error("the office's skill is not in the catalogue")
	}

	// With the mirror gone (the person left the office) they are gone,
	// and the program's own are back under their names.
	if err := os.RemoveAll(filepath.Join(root, OfficeFolder)); err != nil {
		t.Fatal(err)
	}

	all, _ = All(root)

	if _, n := find(all, "client_visits"); n != 0 {
		t.Error("an office skill outlived its mirror")
	}

	if got, n := find(all, playbook); n != 1 || SourceOf(got) != SourcePlaybook {
		t.Errorf("the playbook did not come back: %d, %q", n, SourceOf(got))
	}
}

// A file cannot pass itself off as the person's own, the program's or the
// pack's by what it says in its header.
func TestAnOfficeSkillIsNeverAnythingElse(t *testing.T) {
	root := t.TempDir()

	writeOffice(t, root, "claims.md", "name: claims\nwhen: handling a claim\ntaught: yes\nimported: /home/x\nversion: 9\n---\nDo it this way.")

	shared, err := Office(root)
	if err != nil || len(shared) != 1 {
		t.Fatalf("%+v, %v", shared, err)
	}

	if s := shared[0]; !s.Office || s.Taught || s.Imported != "" || s.Builtin || s.Pack || SourceOf(s) != SourceOffice {
		t.Errorf("the shared skill says of itself: %+v", s)
	}
}
