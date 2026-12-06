package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/passages"
)

// pagedPDF stands in pdftotext with one that prints the given pages, each
// ended by a form feed as the real one ends them, and returns a PDF path.
func pagedPDF(t *testing.T, pages ...string) string {
	t.Helper()

	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")

	text := filepath.Join(t.TempDir(), "pages.txt")
	if err := os.WriteFile(text, []byte(strings.Join(pages, "\f")+"\f"), 0o600); err != nil {
		t.Fatal(err)
	}

	fakeProgram(t, bin, "pdftotext", "cat '"+text+"'\n")

	pdf := filepath.Join(t.TempDir(), "договор.pdf")
	_ = os.WriteFile(pdf, []byte("%PDF-1.4"), 0o600)

	return pdf
}

// Asked a question, a document answers with the passages that say so, each
// with its page, instead of all of it.
func TestAQuestionGetsThePassagesThatAnswerIt(t *testing.T) {
	filler := strings.Repeat("Страните се договарят за условията на ползване на имота. ", 12)

	pdf := pagedPDF(t,
		"ДОГОВОР ЗА НАЕМ\n\n"+filler,
		filler+"\n\nВсяка от страните може да прекрати договора с едномесечно писмено предизвестие.\n\n"+filler,
		"Котелът се преглежда веднъж годишно от сервизен техник.\n\n"+filler,
	)

	out, err := call(t, ReadDocument{}, map[string]any{
		"path": pdf, "question": "Какво е предизвестието за прекратяване?"})
	if err != nil {
		t.Fatal(err)
	}

	found := passages.Parse(out)

	if len(found) == 0 || len(found) > MostPassages {
		t.Fatalf("%d passages in\n%s", len(found), out)
	}

	if found[0].Page != 2 || !strings.Contains(found[0].Text, "едномесечно писмено предизвестие") {
		t.Errorf("the first passage is %+v, expected the notice clause on page 2", found[0])
	}

	if strings.Contains(out, "Котелът") {
		t.Errorf("a passage that shares no word with the question was given:\n%s", out)
	}

	if !strings.Contains(out, "договор.pdf") || !strings.Contains(out, "passages of") {
		t.Errorf("the answer does not say what it read and how much of it:\n%s", out)
	}
}

// The words of a long document past what is read out whole are still found
// by a question: the cut applies to reading out, not to searching.
func TestAQuestionReachesPastTheCut(t *testing.T) {
	long := strings.Repeat("Общи положения на договора без нищо особено в тях.\n", MaxReadBytes/40)

	pdf := pagedPDF(t, long, "Неустойката при забава е 0,5 на сто на ден.")

	whole, err := call(t, ReadDocument{}, map[string]any{"path": pdf})
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(whole, "Неустойката") {
		t.Fatal("the document is not long enough for this test: read whole, it already shows the clause")
	}

	out, err := call(t, ReadDocument{}, map[string]any{"path": pdf, "question": "Каква е неустойката?"})
	if err != nil {
		t.Fatal(err)
	}

	found := passages.Parse(out)

	if len(found) == 0 || !strings.Contains(found[0].Text, "0,5 на сто") || found[0].Page != 2 {
		t.Errorf("the clause past the cut was not found:\n%.600s", out)
	}

	if len(out) > MostPassages*(passages.Size*4)+1000 {
		t.Errorf("a question was answered with %d bytes", len(out))
	}
}

// Words the document does not hold are said as such, not as a failure, and
// no passage is passed off as an answer.
func TestAQuestionTheDocumentCannotAnswer(t *testing.T) {
	pdf := pagedPDF(t, "Наемът на жилището е 450 евро на месец и се плаща до пето число.")

	out, err := call(t, ReadDocument{}, map[string]any{"path": pdf, "question": "трамвай"})
	if err != nil {
		t.Fatal(err)
	}

	if len(passages.Parse(out)) != 0 || !strings.Contains(out, "No passage") {
		t.Errorf("%s", out)
	}
}

// The model is told it can ask, and what the answer is.
func TestTheQuestionIsOffered(t *testing.T) {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}

	if err := json.Unmarshal(ReadDocument{}.Parameters(), &schema); err != nil {
		t.Fatal(err)
	}

	if _, ok := schema.Properties["question"]; !ok {
		t.Error("read_document has no question")
	}

	for _, r := range schema.Required {
		if r == "question" {
			t.Error("the question is required; a document can still be read whole")
		}
	}

	if !strings.Contains(ReadDocument{}.Description(), "question") {
		t.Error("the description does not say a question can be asked")
	}
}

// What the person sees on the step says it searched, and for what.
func TestTheStepSaysWhatWasSearched(t *testing.T) {
	raw, _ := json.Marshal(map[string]string{"path": "/home/you/договор.pdf", "question": "предизвестие"})

	if got := (ReadDocument{}).SummarizeIn(raw, "bg"); got != "Търсене в документа /home/you/договор.pdf: предизвестие" {
		t.Errorf("bg: %q", got)
	}

	if got := (ReadDocument{}).SummarizeIn(raw, "en"); got != "Search the document /home/you/договор.pdf for: предизвестие" {
		t.Errorf("en: %q", got)
	}

	whole, _ := json.Marshal(map[string]string{"path": "/home/you/a.pdf"})

	if got := (ReadDocument{}).SummarizeIn(whole, "en"); got != "Read the document /home/you/a.pdf" {
		t.Errorf("without a question: %q", got)
	}
}
