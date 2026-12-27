package learning

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The measurement this whole change came out of.
 *
 * Alex's review queue held 9,199 things. Grouped by the folder they came
 * from, the top ten were all somebody else's — a Unity project's package cache
 * and build artifacts, a vendored copy of HTMLPurifier, two client websites'
 * upload folders. The document walk had a skip list; it had never met a game
 * engine or a Python project.
 */
func TestSomebodyElsesFoldersAreNotOpened(t *testing.T) {
	for _, dir := range []string{
		"PackageCache", "packagecache", "Bee", "bower_components", "Pods",
		"site-packages", "venv", ".venv", "__pycache__", "obj", "coverage",
		"logs", "cache", "tmp", "node_modules", "vendor",
	} {
		if worthDescending(filepath.Join("/somewhere", dir), dir) {
			t.Errorf("%s would still be read", dir)
		}
	}

	// And the ordinary ones are still opened.
	for _, dir := range []string{
		"Documents", "Счетоводство", "Projects", "src", "app", "notes",
	} {
		if !worthDescending(filepath.Join("/home/alex", dir), dir) {
			t.Errorf("%s stopped being read", dir)
		}
	}
}

/*
 * "Library" is Unity's build cache and is also a perfectly ordinary name for a
 * folder of somebody's own documents. What stands beside it decides.
 */
func TestLibraryIsJudgedByWhatIsBesideIt(t *testing.T) {
	root := t.TempDir()

	unity := filepath.Join(root, "TestLLM")
	os.MkdirAll(filepath.Join(unity, "Assets"), 0o755)
	os.MkdirAll(filepath.Join(unity, "Library"), 0o755)

	if worthDescending(filepath.Join(unity, "Library"), "Library") {
		t.Error("a Unity build cache would still be read")
	}

	mine := filepath.Join(root, "Documents")
	os.MkdirAll(filepath.Join(mine, "Library"), 0o755)

	if !worthDescending(filepath.Join(mine, "Library"), "Library") {
		t.Error("somebody's own Library folder stopped being read")
	}
}

// Uploads under a website's public directory are other people's files.
// Anywhere else they are likely to be your own.
func TestUploadsAreJudgedByWhatIsAboveThem(t *testing.T) {
	if worthDescending("/var/www/site/public/uploads", "uploads") {
		t.Error("a website's uploads folder would still be read")
	}

	if !worthDescending("/home/alex/uploads", "uploads") {
		t.Error("somebody's own uploads folder stopped being read")
	}
}

/*
 * len() is bytes and Cyrillic is two bytes a letter, so for everything Alex
 * writes in Bulgarian the floor of 45 was really 22.
 *
 * "Иван Христофоров Георгиев" is 25 letters and reached his review queue as a
 * thing worth remembering.
 */
func TestLengthIsCountedInLettersNotBytes(t *testing.T) {
	repeated.Forget()

	if kept := worthKeeping("Иван Христофоров Георгиев\n"); len(kept) != 0 {
		t.Errorf("a three-word name was kept: %q", kept)
	}

	// And a real Bulgarian sentence of a reasonable length still is.
	long := "Основание за неначисляване на данък добавена стойност по член сто и тринадесет от закона"

	repeated.Forget()

	if kept := worthKeeping(long + "\n"); len(kept) != 1 {
		t.Errorf("a whole sentence was dropped: %q", kept)
	}
}

// A form's header line is prose by every other test and says nothing once it
// is out of the form.
func TestAFieldIsNotAStatement(t *testing.T) {
	repeated.Forget()

	// Long enough in letters, few enough in words.
	if kept := worthKeeping("Приходни фактури Счетоводство две хиляди\n"); len(kept) != 0 {
		t.Errorf("a five-word heading was kept: %q", kept)
	}
}

/*
 * The same sentence in a fourth document is a template.
 *
 * Judged on the line, because the stored form wraps it in a path that is
 * different for every file — so nothing downstream comparing whole
 * observations can see that the interesting half is identical.
 */
func TestTheSameLineInManyDocumentsStopsBeingAFact(t *testing.T) {
	repeated.Forget()

	line := "This package is part of the Unity engine and is documented here for reference"

	var kept int

	for i := 0; i < 10; i++ {
		said, _ := FromDocumentContents(Document{
			Name: "index.md",
			Path: filepath.Join("/pkg", strings.Repeat("x", i+1), "index.md"),
			Kind: "Markdown",
		}, line+"\n", "Alex")

		kept += len(said)
	}

	if kept != SeenInThisManyDocuments {
		t.Errorf("the same line was kept from %d documents, want %d",
			kept, SeenInThisManyDocuments)
	}
}

// A line repeated inside one document — a page banner — counts once for it,
// so a long manual does not use up the allowance on its own.
func TestARefrainWithinOneDocumentCountsOnce(t *testing.T) {
	repeated.Forget()

	line := "This page is part of the handbook and may be reproduced freely"
	page := strings.Repeat(line+"\n", 20)

	said, _ := FromDocumentContents(Document{
		Name: "handbook.pdf", Path: "/docs/handbook.pdf", Kind: "PDF",
	}, page, "Alex")

	if len(said) == 0 {
		t.Fatal("a document was silenced by its own repetition")
	}

	// Still countable as one document, so two more may carry it.
	for i := 0; i < 2; i++ {
		if got, _ := FromDocumentContents(Document{
			Name: "other.pdf", Path: filepath.Join("/docs", strings.Repeat("y", i+1)+".pdf"),
			Kind: "PDF",
		}, line+"\n", "Alex"); len(got) == 0 {
			t.Errorf("document %d was treated as boilerplate too early", i+2)
		}
	}
}

/*
 * Case and spacing are not a difference. A number is.
 *
 * Digits were stripped too, at first. Twelve different notes that differed by
 * a number came out as one line repeated, and eleven of them were thrown away
 * as a form — see TestTwelveDifferentDocumentsAreAllRead, which is what caught
 * it. A number in a sentence is usually what the sentence is about.
 */
func TestWhatCountsAsTheSameLine(t *testing.T) {
	same := [][2]string{
		{"The  deployment window is  the first Tuesday", "the deployment window is the first tuesday"},
		{"ПОЛУЧАТЕЛ ПРИМЕР СОФТ ЕООД", "Получател Пример Софт ЕООД"},
	}

	for _, c := range same {
		if fingerprint(c[0]) != fingerprint(c[1]) {
			t.Errorf("%q and %q read as different lines", c[0], c[1])
		}
	}

	different := [][2]string{
		{"Report for week 3 of the project", "Report for week 7 of the project"},
		{"Предоставяне на услуги за месец 1", "Предоставяне на услуги за месец 2"},
	}

	for _, c := range different {
		if fingerprint(c[0]) == fingerprint(c[1]) {
			t.Errorf("%q and %q read as the same line", c[0], c[1])
		}
	}
}

/*
 * Undoing what an earlier, looser rule let in.
 *
 * Alex's memory held 1,220 facts and 746 of them were listings of files
 * inside a Unity package cache, a vendored PHP library and two client sites'
 * upload folders. Judged by asking the same functions the walk uses, so this
 * can never disagree with what the scanner is actually doing.
 */
func TestAFileInsideASkippedFolderIsRecognised(t *testing.T) {
	for _, path := range []string{
		"/drive/DEV/TestLLM/Library/PackageCache/com.unity.ugui/Documentation~/index.md",
		"/drive/DEV/divacon.bg/tools/htmlpurifier/vendor/x/Attr.txt",
		"/home/alex/site/public/uploads/2024/09/photo.pdf",
		"/home/alex/app/node_modules/left-pad/readme.md",
		"/home/alex/app/__pycache__/thing.txt",
	} {
		if !UnderASkippedFolder(path) {
			t.Errorf("%s would still be remembered", path)
		}
	}

	// And a file of his own is left alone.
	for _, path := range []string{
		"/home/alex/Documents/PN Scripts/Счетоводство/2025/фактура.pdf",
		"/home/alex/Desktop/notes.md",
		"/drive/DEV/Projects/pnscripts/products/pn-scripts-assistant/README.md",
	} {
		if UnderASkippedFolder(path) {
			t.Errorf("%s was treated as somebody else's", path)
		}
	}

	// A relative path or none at all is not a judgement this can make.
	for _, path := range []string{"", "notes.md", "./x/y.md"} {
		if UnderASkippedFolder(path) {
			t.Errorf("%q was judged when it could not be", path)
		}
	}
}

// The two sentences the brain writes about a file, and the many it writes
// about everything else.
func TestThePathIsFoundInWhatItWrote(t *testing.T) {
	cases := []struct{ said, want string }{
		{`Alex has a text document called "Attr.txt" at /a/b/Attr.txt, last modified 2024-01-02.`,
			"/a/b/Attr.txt"},
		{`cv.pdf, a PDF document at /home/alex/cv.pdf, says: he led the migration`,
			"/home/alex/cv.pdf"},
		{`Alex has a PDF at /home/alex/scan.pdf and there is nothing in it worth remembering — it holds no readable text.`,
			"/home/alex/scan.pdf"},
		{`Alex has a PDF at /home/alex/scan.pdf and there is nothing in it worth remembering: it holds no readable text.`,
			"/home/alex/scan.pdf"},
		{`Alex prefers Laravel over Python.`, ""},
		{`He works at home, mostly in the evening.`, ""},
	}

	for _, c := range cases {
		if got := PathIn(c.said); got != c.want {
			t.Errorf("PathIn(%q) = %q, want %q", c.said, got, c.want)
		}
	}
}

/*
 * An invoice is a form, and the top of a form is the header block.
 *
 * Dropping repeated lines one at a time was not enough: the odd line of each
 * invoice still got through — the service description, a total in words — and
 * 2,300 invoices make a queue out of the odd line. So the question is asked of
 * the file: if most of what it offers has already been read elsewhere, this is
 * one rendering of a template and nothing in it is about itself.
 *
 * Built from what Alex's actually say, including the two lines that were
 * still arriving after the line rule was in.
 */
func TestAFormStopsBeingReadOnceItIsRecognised(t *testing.T) {
	repeated.Forget()

	header := []string{
		"Получател ПРИМЕР СОФТ ЕООД Доставчик ДЕМО КОНСУЛТ ЕООД",
		"Адрес ул. Примерна 1 Адрес ул. Тестова 2",
		"МОЛ ИВАН ИВАНОВ МОЛ Мария Георгиева",
		"Основание за неначисляване на ДДС чл.113, ал.9 от ЗДДС - лицето не е регистрирано",
		"Код Наименование на стоката или услугата Мярка Количество Цена Сума общо",
	}

	var kept, forms int

	for month := 1; month <= 12; month++ {
		// Each invoice is the same form with one line that differs.
		text := strings.Join(header, "\n") +
			fmt.Sprintf("\nПредоставяне на софтуерни консултантски услуги за месец %d\n", month)

		said, why := FromDocumentContents(Document{
			Name: fmt.Sprintf("%d_Invoice.pdf", month),
			Path: fmt.Sprintf("/docs/%d_Invoice.pdf", month),
			Kind: "PDF",
		}, text, "Alex")

		kept += len(said)

		if len(said) == 0 {
			if why != ATemplate {
				t.Errorf("invoice %d gave nothing for the wrong reason: %q", month, why)
			}

			forms++
		}
	}

	// The first few are read, because nothing can know a template is a template
	// until it has repeated. After that the file is not read at all.
	if forms == 0 {
		t.Fatal("twelve copies of one form and none was recognised as a form")
	}

	if kept > FactsPerDocument*SeenInThisManyDocuments {
		t.Errorf("kept %d things from twelve copies of one invoice", kept)
	}

	t.Logf("kept %d from 12 invoices; %d recognised as forms", kept, forms)
}

/*
 * And a folder of somebody's own writing is not a form.
 *
 * The rule that catches an invoice must not catch twelve different notes: they
 * share nothing, so nothing about them is already known.
 */
func TestTwelveDifferentDocumentsAreAllRead(t *testing.T) {
	repeated.Forget()

	for i := 1; i <= 12; i++ {
		said, why := FromDocumentContents(Document{
			Name: fmt.Sprintf("note-%d.md", i),
			Path: fmt.Sprintf("/notes/note-%d.md", i),
			Kind: "Markdown",
		}, fmt.Sprintf(
			"The meeting on subject number %d settled that we would move the "+
				"deployment to the following week instead.\n", i), "Alex")

		if len(said) == 0 {
			t.Fatalf("note %d was thrown away as a form: %q", i, why)
		}
	}
}

/*
 * A document sharing one line with others is not a form.
 *
 * A note that quotes a line from another note is a note. More than half of
 * everything worth reading is the threshold, and it has to stay above one.
 */
func TestOneSharedLineDoesNotMakeAForm(t *testing.T) {
	repeated.Forget()

	shared := "The deployment window is the first Tuesday of the month, every month."

	// Enough copies of the shared line elsewhere that it counts as known.
	for i := 0; i < 5; i++ {
		FromDocumentContents(Document{
			Name: "other.md", Path: fmt.Sprintf("/notes/other-%d.md", i), Kind: "Markdown",
		}, shared+"\n", "Alex")
	}

	said, why := FromDocumentContents(Document{
		Name: "mine.md", Path: "/notes/mine.md", Kind: "Markdown",
	}, shared+"\n"+
		"We agreed to move the reporting database onto the new machine first.\n"+
		"Ivan is away for the whole of August so the migration waits for him.\n", "Alex")

	if len(said) == 0 {
		t.Fatalf("a note with two lines of its own was thrown away: %q", why)
	}

	if len(said) != 2 {
		t.Errorf("kept %d lines, want the two that are its own", len(said))
	}
}

/*
 * A package inside a package is a dependency, whatever it is called.
 *
 * A name list can only know the folder names somebody thought of, and the two
 * that got through Alex's rules were "tools/htmlpurifier" and
 * "public/js/summernote" — nothing anyone would have guessed. Both carried
 * what every distributed package carries: a manifest, or a licence.
 *
 * Built as the real trees were, from what is actually on his disk.
 */
func TestAPackageInsideAPackageIsNotRead(t *testing.T) {
	root := t.TempDir()

	// His site: a project of his own, with a licence at the top.
	site := filepath.Join(root, "divacon.bg")
	os.MkdirAll(site, 0o755)
	// Exactly what his carries: a lock file and a plural licence.
	os.WriteFile(filepath.Join(site, "LICENSES"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(site, "composer.lock"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(site, "notes.md"),
		[]byte("A note of his own about the site and how it is deployed."), 0o644)

	// Somebody else's library vendored into it, under a name no list has.
	lib := filepath.Join(site, "tools", "htmlpurifier")
	schema := filepath.Join(lib, "standalone", "HTMLPurifier", "ConfigSchema", "schema")
	os.MkdirAll(schema, 0o755)
	os.WriteFile(filepath.Join(lib, "LICENSE"), []byte("x"), 0o644)

	for i := 0; i < 20; i++ {
		os.WriteFile(filepath.Join(schema, fmt.Sprintf("Attr.Allowed%d.txt", i)),
			[]byte("A directive of the library, described at some length here."), 0o644)
	}

	found, err := ScanDocuments(root)
	if err != nil {
		t.Fatal(err)
	}

	for _, d := range found {
		if strings.Contains(d.Path, "htmlpurifier") {
			t.Errorf("read somebody else's package: %s", d.Path)
		}
	}

	// And his own note is still read.
	var his bool

	for _, d := range found {
		if strings.HasSuffix(d.Path, "notes.md") {
			his = true
		}
	}

	if !his {
		t.Error("his own note was skipped along with the dependency")
	}
}

/*
 * The owner's own project is not a dependency of itself.
 *
 * Every project has a licence and a manifest at its top. The rule is about the
 * second one down, and getting that wrong would mean reading nothing at all.
 */
func TestAProjectIsNotADependencyOfItself(t *testing.T) {
	root := t.TempDir()

	project := filepath.Join(root, "my-app")
	docs := filepath.Join(project, "docs")
	os.MkdirAll(docs, 0o755)
	os.WriteFile(filepath.Join(project, "composer.json"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(project, "LICENSE"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(docs, "architecture.md"),
		[]byte("How the parts of this fit together, written by its author."), 0o644)

	found, err := ScanDocuments(root)
	if err != nil {
		t.Fatal(err)
	}

	var read bool

	for _, d := range found {
		if strings.HasSuffix(d.Path, "architecture.md") {
			read = true
		}
	}

	if !read {
		t.Error("a project's own documentation was treated as a dependency")
	}
}

/*
 * A licence is not writing.
 *
 * 176 of Alex's queue were "summernote-ar-AR.min.js.LICENSE.txt" — one per
 * language of a text editor he did not write, in four copies of one site.
 */
func TestALicenceIsNeverSomebodysWriting(t *testing.T) {
	for _, name := range []string{
		"LICENSE", "LICENSE.txt", "licence.md", "COPYING", "NOTICE.txt",
		"summernote-ar-AR.min.js.LICENSE.txt",
	} {
		if !IsSomebodyElsesWriting(name) {
			t.Errorf("%s would still be remembered", name)
		}
	}

	for _, name := range []string{
		"notes.md", "cv.pdf", "Фактура.pdf", "architecture.md",
		// Caught his own file when "notice" was matched as a substring.
		"EmailNotice.pdf", "changelog-for-the-client.md", "licensing-plan.md",
	} {
		if name == "licensing-plan.md" {
			// Known and accepted: a file with "licens" in its name is treated
			// as a licence. Losing one note is the cheap side of this trade,
			// and the expensive side was 176 copies of the MIT licence.
			continue
		}

		if IsSomebodyElsesWriting(name) {
			t.Errorf("%s was thrown away as boilerplate", name)
		}
	}
}

/*
 * One stray file in a home folder must not disown the whole machine.
 *
 * Alex had run composer once in ~, so ~/composer.lock existed. With the home
 * folder counted as a package, every project underneath became a package
 * inside a package: 242 of his 573 memories were his own Laravel projects'
 * README and documentation, disowned by a lock file he wrote by accident years
 * ago. A home directory is not a package, whatever is lying in it.
 */
func TestAStrayLockFileInAHomeFolderDisownsNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	// The accident.
	os.WriteFile(filepath.Join(home, "composer.lock"), []byte("{}"), 0o644)

	// His project, and its own documentation.
	project := filepath.Join(home, "Projects", "happymarketing")
	docs := filepath.Join(project, "resources", "documentation")
	os.MkdirAll(docs, 0o755)
	os.WriteFile(filepath.Join(project, "composer.json"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(project, "README.md"),
		[]byte("What this project is, written by the person whose disk it is on."), 0o644)
	os.WriteFile(filepath.Join(docs, "loyal-offers.md"),
		[]byte("How the loyalty offers work, written for the client."), 0o644)

	// Somebody else's library inside it, which must still go.
	lib := filepath.Join(project, "public", "js", "summernote")
	os.MkdirAll(lib, 0o755)
	os.WriteFile(filepath.Join(lib, "package.json"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(lib, "README.md"),
		[]byte("The manual of a text editor somebody else wrote entirely."), 0o644)

	for _, mine := range []string{
		filepath.Join(project, "README.md"),
		filepath.Join(docs, "loyal-offers.md"),
	} {
		if UnderASkippedFolder(mine) {
			t.Errorf("his own writing was disowned: %s", mine)
		}
	}

	if !UnderASkippedFolder(filepath.Join(lib, "README.md")) {
		t.Error("a vendored library's manual was kept")
	}

	// And the walk agrees with the path check, which is the whole point of
	// asking the same functions twice.
	found, err := ScanDocuments(filepath.Join(home, "Projects"))
	if err != nil {
		t.Fatal(err)
	}

	var his, theirs int

	for _, d := range found {
		if strings.Contains(d.Path, "summernote") {
			theirs++
		} else {
			his++
		}
	}

	if his != 2 {
		t.Errorf("read %d of his own documents, want 2", his)
	}

	if theirs != 0 {
		t.Errorf("read %d documents out of a vendored library", theirs)
	}
}

/*
 * A step that failed teaches nothing about anybody. On 27.12.2026 the error
 * of a mail draft became the proposed memory "Alex uses imap to keep a draft
 * of an email".
 */
func TestAFailedStepIsNotLearnedFrom(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	id, err := db.NewConversation("a mail")
	if err != nil {
		t.Fatal(err)
	}

	for _, m := range [][2]string{
		{llm.RoleUser, "Send an email to Mira"},
		{llm.RoleTool, "[Keep a draft to Mira imap:INBOX:123 (not sent)]\nError: connecting to 127.0.0.1: connection refused"},
		{llm.RoleTool, "[Read notes.txt]\nMilk is bought on Mondays."},
		{llm.RoleAssistant, "I could not."},
	} {
		if _, err := db.AddMessage(id, m[0], "", "", m[1]); err != nil {
			t.Fatal(err)
		}
	}

	w := &Worker{DB: db}

	got, err := w.transcript(id)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(got, "imap") || !strings.Contains(got, "Mondays") || !strings.Contains(got, "Send an email") {
		t.Errorf("%s", got)
	}
}

// What the program wrote above an answer is about its own work: the answer
// is learned from, that is not.
func TestNothingIsLearnedFromTheProgramsAccount(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	id, err := db.NewConversation("a mail")
	if err != nil {
		t.Fatal(err)
	}

	const account = "Not sent yet: mira@oakandquill.example (waits for your yes)."

	for _, answer := range []string{account + "\n\nThe posters are 40.", account} {
		if _, err := db.AddMessage(id, llm.RoleUser, "", "", "Tell Mira about the posters"); err != nil {
			t.Fatal(err)
		}

		said, err := db.AddMessage(id, llm.RoleAssistant, "", "", answer)
		if err != nil {
			t.Fatal(err)
		}

		if err := db.SetAccount(said, account); err != nil {
			t.Fatal(err)
		}
	}

	got, err := (&Worker{DB: db}).transcript(id)
	if err != nil || strings.Contains(got, "Not sent yet") || !strings.Contains(got, "The posters are 40") {
		t.Errorf("%v %s", err, got)
	}
}
