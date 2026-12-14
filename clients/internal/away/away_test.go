package away

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/finder"
)

func listed() []finder.Brain {
	return []finder.Brain{
		{Path: "/home/you/brain", ID: "1", Name: "Ana", Owner: "Petya", Facts: 1029, Messages: 40, LastChange: time.Date(2026, 9, 13, 10, 0, 0, 0, time.UTC)},
		{Path: "/tmp/TestX/001", ID: "9", Facts: 7, Temporary: true},
		{Path: "/home/you/<script>alert(1)</script>", ID: "3", Name: "<b>x</b>", Facts: 1},
	}
}

func get(t *testing.T, h http.Handler) string {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))

	return rec.Body.String()
}

func TestTheListSaysWhatAPersonChoosesBy(t *testing.T) {
	for _, lang := range []struct {
		env  string
		want []string
	}{
		{"en_US.UTF-8", []string{"Which brain is yours?", "Ana, for Petya", "1029 memories, 40 messages", "in a temporary folder", "None of these, begin a new brain", "/home/you/brain"}},
		{"bg_BG.UTF-8", []string{"Кой мозък е вашият?", "Ana, на Petya", "1029 спомена, 40 съобщения", "във временна папка", "Никой от тях, започни нов мозък", `lang="bg"`}},
	} {
		t.Setenv("LC_ALL", lang.env)

		s, err := NewAsk(listed(), "more than one brain")
		if err != nil {
			t.Fatal(err)
		}

		page := get(t, s.Handler(func() {}))

		for _, w := range lang.want {
			if !strings.Contains(page, w) {
				t.Errorf("%s: the page does not say %q", lang.env, w)
			}
		}

		if strings.Contains(page, "<script>alert") || strings.Contains(page, "<b>x</b>") {
			t.Errorf("%s: a name from a brain was put in the page as markup", lang.env)
		}

		for _, dash := range []string{"—", "–"} {
			if strings.Contains(page, dash) {
				t.Errorf("%s: the page has a dash", lang.env)
			}
		}

		if lang.env == "bg_BG.UTF-8" {
			for _, en := range []string{"Which brain", "Open this one", "memories", "temporary folder"} {
				if strings.Contains(page, en) {
					t.Errorf("English on the Bulgarian page: %q", en)
				}
			}
		}
	}
}

func TestOnlyABrainFromTheListCanBeChosen(t *testing.T) {
	s, _ := NewAsk(listed(), "x")
	done := make(chan struct{}, 4)
	h := s.Handler(func() { done <- struct{}{} })

	for _, body := range []string{`{"index":7}`, `{"index":-1}`, `{"path":"/etc"}`, `nonsense`} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/choose", strings.NewReader(body)))

		if rec.Code == http.StatusOK || s.Chosen() != "" {
			t.Errorf("%s was accepted: %d %q", body, rec.Code, s.Chosen())
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/choose", nil))

	if rec.Code == http.StatusOK {
		t.Error("a GET chose a brain")
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/choose", strings.NewReader(`{"index":0}`)))
	io.Copy(io.Discard, rec.Body)

	if rec.Code != http.StatusOK || s.Chosen() != "/home/you/brain" || s.StartAgain() {
		t.Errorf("choosing the first: %d %q %v", rec.Code, s.Chosen(), s.StartAgain())
	}

	<-done
}

func TestTheAwayWindowInBothLanguages(t *testing.T) {
	t.Setenv("LC_ALL", "bg_BG.UTF-8")

	s, _ := New("/media/you/DRIVE/PN-SCRIPTS-ASSISTANT-DATA")
	page := get(t, s.Handler(func() {}))

	if !strings.Contains(page, "Мястото го няма, започни отначало") || strings.Contains(page, "plug it in") {
		t.Error("the Bulgarian away window is not in Bulgarian")
	}

	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "C")

	s, _ = New("/x")
	if page := get(t, s.Handler(func() {})); !strings.Contains(page, "That place is gone, begin again") {
		t.Error("the English away window")
	}
}
