package learning

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

/*
 * With Bulgarian chosen, the sources and the memory showed the program's own
 * sentences about files in English (27.12.2026). Every sentence it writes
 * itself has a Bulgarian form, made here by the code that writes them.
 */

// ours are the English words these sentences are made of.
var ours = regexp.MustCompile(`\b(The owner|has a|document called|project called|last modified|says:|document at|regularly|visits|most-used|worth|README excerpt|spreadsheet|presentation|film|text)\b`)

func TestEverySentenceItWritesHasABulgarianForm(t *testing.T) {
	const at = "/home/ana/Документи/Договор, наем.docx"

	want := map[string]string{}

	doc := Document{Name: "Договор, наем.docx", Path: at, Kind: "Word", ModifiedAt: "2026-12-05"}
	want[doc.Sentence("")] = "Собственикът има документ на Word „Договор, наем.docx“ в " + at + ", последна промяна 05.12.2026."
	want[doc.Sentence("Ана")] = "Ана има документ на Word „Договор, наем.docx“ в " + at + ", последна промяна 05.12.2026."

	doc.ModifiedAt = ""
	want[doc.Sentence("")] = "Собственикът има документ на Word „Договор, наем.docx“ в " + at + "."

	repeated.Forget()
	t.Cleanup(repeated.Forget)

	line := "Наемната цена е 900 евро на месец, платима до пето число на месеца."

	read, why := FromDocumentContents(doc, line, "")
	if len(read) != 1 {
		t.Fatalf("%v %s", read, why)
	}

	want[read[0].Content] = "Договор, наем.docx, документ на Word в " + at + ", пише: " + line

	project := Project{Path: `C:\Work\shop`, Name: "shop", Stack: "PHP/Composer", ModifiedAt: "2026-01-31", Readme: "A shop. For \"us\".\nSecond line"}
	want[project.Sentence("Ана")] = `Ана има проект (PHP/Composer) „shop“ в C:\Work\shop, последна промяна 31.01.2026. Из README: ` + project.Readme

	for _, o := range FromSites([]Site{{Domain: "bta.bg", Visits: 12}, {Domain: "dir.bg", Visits: 1}}, "") {
		switch {
		case strings.Contains(o.Source, "ranking"):
			want[o.Content] = "Най-посещаваните сайтове (Собственикът), подредени по брой посещения: bta.bg (12), dir.bg (1)."
		case strings.HasSuffix(o.Source, "bta.bg"):
			want[o.Content] = "Собственикът редовно ползва сайта bta.bg (12 посещения в историята на браузъра)."
		default:
			want[o.Content] = "Собственикът редовно ползва сайта dir.bg (1 посещение в историята на браузъра)."
		}
	}

	want[NothingInside("/a/b.pdf", "", NoText).Content] = "Собственикът има PDF документ в /a/b.pdf; там няма какво да се запомни: " + whyNothingBG[NoText] + "."

	for said, bg := range want {
		if got := InBulgarian("", said); got != bg {
			t.Errorf("%s\n reads  %s\n wanted %s", said, got, bg)
		}
	}
}

func TestEveryKindAndEveryReasonIsSaidInBulgarian(t *testing.T) {
	kinds := map[string]bool{KindOf("no.extension"): true}
	for _, kind := range documentKinds {
		kinds[kind] = true
	}

	for kind := range kinds {
		doc := Document{Name: "x", Path: "/a/x", Kind: kind, ModifiedAt: "2026-12-05"}

		if got := InBulgarian("", doc.Sentence("")); got == "" || ours.MatchString(got) {
			t.Errorf("%s reads %q", kind, got)
		}
	}

	for _, why := range []string{NoText, NoProse, ATemplate, ASubtitle} {
		if got := InBulgarian("", NothingInside("/a/"+filepath.Base("x.odt"), "Ана", why).Content); got == "" || ours.MatchString(got) {
			t.Errorf("%s reads %q", why, got)
		}
	}
}

// Somebody's own words are never taken for one of these.
func TestAPersonsWordsAreLeftAlone(t *testing.T) {
	for _, said := range []string{
		"", "Ана работи от вкъщи в петък.",
		"Ana has a dog called \"Rex\" at home.",
		"Ana has a meeting at 10, says: bring the contract",
		"report, a Word document at work, says: hello",
		"Ana has a Klingon document called \"x\" at /a/x.",
	} {
		if got := InBulgarian("", said); got != "" {
			t.Errorf("%q became %q", said, got)
		}
	}
}

// An older answer kept the first 140 characters: read as far as they go.
func TestACutSentenceIsReadAsFarAsItGoes(t *testing.T) {
	for said, bg := range map[string]string{
		`The owner has a PDF document called "a.pdf" at /home/ana/long/a.pdf, last modified…`: "Собственикът има PDF документ „a.pdf“ в /home/ana/long/a.pdf…",
		`The owner has a PDF document called "a.pdf" at /home/ana/lo…`:                        "Собственикът има PDF документ „a.pdf“ в /home/ana/lo…",
		`a.txt, a text document at /home/ana/a.txt, says:…`:                                   "a.txt, текстов документ в /home/ana/a.txt…",
		`a.txt, a text document at /home/ana/a.txt, says: The rent…`:                          "a.txt, текстов документ в /home/ana/a.txt, пише: The rent…",
	} {
		if got := InBulgarian("", said); got != bg {
			t.Errorf("%s\n reads  %s\n wanted %s", said, got, bg)
		}
	}
}

// What a person wrote over one of these sentences is theirs and stays as they
// wrote it, though it begins the same (review of 2.0.8).
func TestAPersonsCorrectionIsNotSaidOtherwise(t *testing.T) {
	said := "rent.txt, a text document at /a/rent.txt, says: The rent is 950."

	for source, translated := range map[string]bool{
		"document:/a/rent.txt": true, "": true,
		"you:document:/a/rent.txt": false, "conversation:7": false,
	} {
		if got := InBulgarian(source, said); (got != "") != translated {
			t.Errorf("from %q it reads %q", source, got)
		}
	}
}
