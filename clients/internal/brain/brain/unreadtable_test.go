package brain

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * What is known of a document is said of that document, whatever else the
 * message names: every pair of states a document can be in, in both languages,
 * in a question and as a job. For two reviews in a row a document in one
 * state silenced the line about one in another.
 */

// aState is one thing that can be true of a document, how a brain is brought
// there while its reading is paused, and what is then said of it.
type aState struct {
	name   string
	is     func(t *testing.T, b *Brain, file string)
	en, bg string // empty: nothing is said
}

var documentStates = []aState{
	{"read", func(t *testing.T, b *Brain, file string) { readHere(t, b, file, "Fitting costs 180 euro.\n", "") }, "", ""},
	{"never read", func(t *testing.T, b *Brain, file string) { delivered(t, b, file, "Fitting costs 180 euro.\n") },
		"Not read yet: %s", "Още непрочетено: %s"},
	{"saved again", func(t *testing.T, b *Brain, file string) {
		savedAgain(t, readHere(t, b, file, "Fitting costs 180 euro.\n", ""), "Fitting costs 200 euro.\n")
	}, "Read in an earlier version: %s", "Прочетено в по-ранен вид: %s"},
	{"a scan", func(t *testing.T, b *Brain, file string) { readHere(t, b, file, "", store.ReasonNoText) },
		"There is no text in the document %s", "В документа %s няма текст"},
	{"locked", func(t *testing.T, b *Brain, file string) { readHere(t, b, file, "", store.ReasonLocked) },
		"The document %s is protected", "Документът %s е защитен"},
	{"broken", func(t *testing.T, b *Brain, file string) { readHere(t, b, file, "", store.ReasonUnreadable) },
		"The document %s could not be opened", "Документът %s не можа да бъде отворен"},
	{"a scan saved again", func(t *testing.T, b *Brain, file string) {
		savedAgain(t, readHere(t, b, file, "", store.ReasonNoText), "Fitting costs 200 euro.\n")
	}, "Not read yet: %s", "Още непрочетено: %s"},
	{"one of two read", func(t *testing.T, b *Brain, file string) {
		readHere(t, b, file, "Fitting costs 180 euro.\n", "")
		written(t, filepath.Join(places.Knowledge(b.Root), file), "Another.\n")
	}, "another document called %s", "друг документ с името %s"},
}

// readHere puts a document among the office's and its words in the index.
func readHere(t *testing.T, b *Brain, file, text, reason string) string {
	t.Helper()

	path := delivered(t, b, file, text+"\n")

	if err := docindex.ReadOne(context.Background(), b.DB, mustRoots(t, b), path); err != nil {
		t.Fatal(err)
	}

	if reason != "" {
		known, err := b.DB.IndexedDocuments(docindex.Model)
		if err != nil {
			t.Fatal(err)
		}

		for _, k := range known {
			if k.Path == path {
				if _, err := b.DB.IndexDocumentWhy(k.ID, path, k.Size, k.Modified, nil, reason); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	return path
}

func mustRoots(t *testing.T, b *Brain) []docindex.Root {
	t.Helper()

	roots, err := b.placeRoots()
	if err != nil {
		t.Fatal(err)
	}

	return roots
}

func TestEachNamedDocumentIsSpokenForByItself(t *testing.T) {
	// The second document's name is a word of the question about the first:
	// one for each state, so that one brain holds a whole row.
	words := [][2]string{{"Price", "цена"}, {"Rent", "наем"}, {"Fee", "такса"}, {"Deposit", "депозит"},
		{"Tax", "данък"}, {"Discount", "отстъпка"}, {"Total", "сума"}, {"Penalty", "неустойка"}}

	if len(words) != len(documentStates) {
		t.Fatal("a word for each state")
	}

	for _, first := range documentStates {
		t.Run(first.name, func(t *testing.T) {
			b := newlyInstalled(t)
			if err := b.PauseDocuments(true); err != nil {
				t.Fatal(err)
			}

			first.is(t, b, "Contract Ivanov.txt")
			first.is(t, b, "Договор Иванов.txt")

			for i, second := range documentStates {
				second.is(t, b, words[i][0]+".txt")
				second.is(t, b, words[i][1]+".txt")
			}

			for i, second := range documentStates {
				en, bg := words[i][0], words[i][1]

				for _, c := range []struct{ lang, message string }{
					{"en", "What is the " + en + " in the document Contract Ivanov.txt?"},
					{"en", "What is the " + en + " in the document Contract Ivanov?"},
					{"en", "Compare the document " + en + ".txt with the document Contract Ivanov.txt"},
					{"bg", "Каква е " + bg + " по документа Договор Иванов?"},
					{"bg", "Сравни документите " + bg + ".txt и Договор Иванов.txt"},
				} {
					one, two := "“Contract Ivanov.txt”", "“"+en+".txt”"
					if c.lang == "bg" {
						one, two = "„Договор Иванов.txt“", "„"+bg+".txt“"
					}

					w := b.waitingFor(context.Background(), c.message)

					for _, line := range []string{w.above(c.lang), w.atWork(c.lang)} {
						saysOf(t, c.lang, c.message, line, one, first)
						saysOf(t, c.lang, c.message, line, two, second)
					}

					// And the model is told of the first too.
					if first.en != "" && !strings.Contains(w.note(), strings.Trim(one, "“”„")) {
						t.Errorf("%q: the model is told %q", c.message, w.note())
					}
				}
			}
		})
	}
}

// saysOf is whether a line says of a document what is true of it.
func saysOf(t *testing.T, lang, message, line, name string, state aState) {
	t.Helper()

	want := state.en
	if lang == "bg" {
		want = state.bg
	}

	if want == "" {
		if strings.Contains(line, name) {
			t.Errorf("%q: of one that was read: %q", message, line)
		}

		return
	}

	// Two in one state stand in one list.
	begins, ends, _ := strings.Cut(want, "%s")
	if !strings.Contains(line, name) || !strings.Contains(line, begins) || !strings.Contains(line, ends) {
		t.Errorf("%q: %s is %s, and what is said is %q", message, name, state.name, line)
	}
}

// The reviewer's case, through a whole turn and as a job.
func TestAScanIsSaidBesideADocumentThatWasRead(t *testing.T) {
	b := newlyInstalled(t)
	delivered(t, b, "Contract Ivanov.txt", "\n")
	delivered(t, b, "Договор Иванов.txt", "\n")
	delivered(t, b, "Price.txt", "Fitting an air conditioner costs 180 euro without tax.\n")
	delivered(t, b, "Цена.txt", "Монтажът на климатик струва 180 евро без данък.\n")
	readAll(b)

	for message, says := range map[string]string{
		"What is the price in the document Contract Ivanov.txt?":               "There is no text in the document “Contract Ivanov.txt”",
		"Каква е цената по документа Договор Иванов?":                          "В документа „Договор Иванов.txt“ няма текст",
		"As a task: write down the price in the document Contract Ivanov.txt":  "There is no text in the document “Contract Ivanov.txt”",
		"Като задача: запиши цената от документа Договор Иванов":               "В документа „Договор Иванов.txt“ няма текст",
		"Compare the document Price.txt with the document Contract Ivanov.txt": "There is no text in the document “Contract Ivanov.txt”",
	} {
		model := &citing{reply: "900 euro."}

		if got := replyOf(t, b, model, message); !strings.HasPrefix(got, says) {
			t.Errorf("%q is answered %q", message, got)
		}

		if !strings.Contains(message, "As a task") && !strings.Contains(message, "Като задача") && !model.wasShown("(it cannot be read)") {
			t.Errorf("%q: the model was not told", message)
		}
	}
}

// More than are named are counted.
func TestManyUnreadDocumentsAreCounted(t *testing.T) {
	b := newlyInstalled(t)
	if err := b.PauseDocuments(true); err != nil {
		t.Fatal(err)
	}

	var names []string

	for _, n := range []string{"Alpha", "Bravo", "Charlie", "Delta", "Foxtrot"} {
		names = append(names, n+".txt")
		delivered(t, b, n+".txt", "Something.\n")
	}

	w := b.waitingFor(context.Background(), "Sum up "+strings.Join(names, ", "))
	for lang, more := range map[string]string{"en": " and 2 more.", "bg": " и още 2."} {
		if got := w.above(lang); !strings.Contains(got, more) {
			t.Errorf("%q", got)
		}
	}

	if !strings.Contains(w.note(), "and 2 more") {
		t.Errorf("%q", w.note())
	}
}
