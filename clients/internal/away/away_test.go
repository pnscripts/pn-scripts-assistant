package away

import (
	"fmt"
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

func get(t *testing.T, s *Server, h http.Handler) string {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/"+s.token+"/", nil))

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

		page := get(t, s, s.Handler(func() {}))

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
		h.ServeHTTP(rec, fromThePage(s, "/choose", body))

		if rec.Code == http.StatusOK || s.Chosen() != "" {
			t.Errorf("%s was accepted: %d %q", body, rec.Code, s.Chosen())
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/"+s.token+"/choose", nil))

	if rec.Code == http.StatusOK {
		t.Error("a GET chose a brain")
	}

	// Review 7: a post without the page's token, or from another page,
	// chooses nothing and starts nothing.
	for _, r := range []*http.Request{
		httptest.NewRequest("POST", "/"+s.token+"/choose", strings.NewReader(`{"index":0}`)),
		httptest.NewRequest("POST", "/"+s.token+"/start-again", nil),
		func() *http.Request {
			r := fromThePage(s, "/choose", `{"index":0}`)
			r.Header.Set("Origin", "http://evil.example")
			return r
		}(),
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, r)

		if rec.Code != http.StatusForbidden || s.Chosen() != "" || s.StartAgain() {
			t.Errorf("%s %s without the page: %d %q %v", r.Method, r.URL.Path, rec.Code, s.Chosen(), s.StartAgain())
		}
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, fromThePage(s, "/choose", `{"index":0}`))
	io.Copy(io.Discard, rec.Body)

	if rec.Code != http.StatusOK || s.Chosen() != "/home/you/brain" || s.StartAgain() {
		t.Errorf("choosing the first: %d %q %v", rec.Code, s.Chosen(), s.StartAgain())
	}

	<-done
}

func TestTheAwayWindowInBothLanguages(t *testing.T) {
	t.Setenv("LC_ALL", "bg_BG.UTF-8")

	s, _ := New("/media/you/DRIVE/PN-SCRIPTS-ASSISTANT-DATA")
	page := get(t, s, s.Handler(func() {}))

	if !strings.Contains(page, "Мястото го няма, започни отначало") || strings.Contains(page, "plug it in") {
		t.Error("the Bulgarian away window is not in Bulgarian")
	}

	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "C")

	s, _ = New("/x")
	if page := get(t, s, s.Handler(func() {})); !strings.Contains(page, "That place is gone, begin again") {
		t.Error("the English away window")
	}
}

// fromThePage is a post as the window's own page makes it.
func fromThePage(s *Server, path, body string) *http.Request {
	r := httptest.NewRequest("POST", "/"+s.token+path, strings.NewReader(body))
	r.Header.Set("X-PN-Away", s.token)
	r.Header.Set("Origin", "http://"+s.listener.Addr().String())

	return r
}

// Review 6: a copy, a brain in a temporary folder or the trash, or one
// whose marker cannot be read is listed, with what to do, and cannot be
// chosen as it is.
func TestABrainThatCannotBeOpenedAsItIsIsNotChosen(t *testing.T) {
	brains := []finder.Brain{
		{Path: "/home/you/copy", ID: "1", Copy: true, Messages: 3},
		{Path: "/tmp/TestX/brain", ID: "2", Temporary: true, Messages: 3},
		{Path: "/home/you/.local/share/Trash/files/brain", ID: "3", Trash: true, Messages: 3},
		{Path: "/home/you/broken", Trouble: "marker", Messages: 3},
	}

	s, _ := NewAsk(brains, "x")
	h := s.Handler(func() {})

	if strings.Contains(get(t, s, h), "<button data-choose") {
		t.Error("a brain that cannot be opened as it is has a button")
	}

	for i := range brains {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, fromThePage(s, "/choose", fmt.Sprintf(`{"index":%d}`, i)))

		if rec.Code == http.StatusOK || s.Chosen() != "" {
			t.Errorf("%s was chosen", brains[i].Path)
		}
	}
}

/*
 * Review 2.4: the token was in the page at /, so any program that found
 * the port could read it and choose. The window lives at a secret path
 * now: / and any other path say nothing, and a post under a wrong path
 * chooses nothing even with the token.
 */
func TestTheWindowIsOnlyAtItsSecretPlace(t *testing.T) {
	s, err := NewAsk([]finder.Brain{{Path: "/home/you/brain", ID: "1", Messages: 3}}, "x")
	if err != nil {
		t.Fatal(err)
	}

	h := s.Handler(func() {})

	if !strings.HasSuffix(s.URL(), "/"+s.token+"/") {
		t.Fatalf("the window's address %q is not its secret place", s.URL())
	}

	for _, path := range []string{"/", "/choose", "/start-again", "/x/", "/" + s.token[:8] + "/"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))

		if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), s.token) {
			t.Errorf("GET %s: %d, the token shown: %v", path, rec.Code, strings.Contains(rec.Body.String(), s.token))
		}
	}

	r := httptest.NewRequest("POST", "/choose", strings.NewReader(`{"index":0}`))
	r.Header.Set("X-PN-Away", s.token)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)

	if rec.Code == http.StatusOK || s.Chosen() != "" {
		t.Errorf("a post outside the secret place chose: %d %q", rec.Code, s.Chosen())
	}

	if !strings.Contains(get(t, s, h), s.token) {
		t.Error("the window's own page has no token")
	}
}

// The first answer is the answer: a second post (another tab, a double
// click before the buttons are off) neither changes it nor ends the
// window twice, which closed a closed channel and ended the program.
func TestTheFirstAnswerIsTheAnswer(t *testing.T) {
	s, _ := NewAsk(listed(), "x")

	var ended int
	h := s.Handler(func() { ended++ })

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, fromThePage(s, "/choose", `{"index":0}`))

	if rec.Code != http.StatusOK {
		t.Fatalf("choosing the first: %d", rec.Code)
	}

	for _, r := range []*http.Request{
		fromThePage(s, "/start-again", ""),
		fromThePage(s, "/choose", `{"index":0}`),
	} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, r)

		if rec.Code != http.StatusConflict {
			t.Errorf("%s after the answer: %d, want %d", r.URL.Path, rec.Code, http.StatusConflict)
		}
	}

	if s.Chosen() != "/home/you/brain" || s.StartAgain() {
		t.Errorf("the answer changed: %q %v", s.Chosen(), s.StartAgain())
	}

	if ended != 1 {
		t.Errorf("the window was ended %d times, want once", ended)
	}
}

/*
 * Review 19.3: the brain's drive is away and the same brain is found
 * elsewhere: the window says so in one line, in the person's language,
 * and that plugging the drive in is still a way.
 */
func TestTheAskSaysTheDriveIsAwayAndTheSameBrainIsElsewhere(t *testing.T) {
	for _, lang := range []struct{ env, want string }{
		{"en_US.UTF-8", "The drive it was on is not plugged in, or another drive is in its place"},
		{"bg_BG.UTF-8", "Дискът, на който беше, не е включен, или на негово място има друг диск"},
	} {
		t.Setenv("LC_ALL", lang.env)

		s, err := NewAsk(listed(), finder.WhyDriveAwayCopyElsewhere)
		if err != nil {
			t.Fatal(err)
		}

		if page := get(t, s, s.Handler(func() {})); !strings.Contains(page, lang.want) {
			t.Errorf("%s: the page does not say %q", lang.env, lang.want)
		}
	}
}

/*
 * Review 20.2 and 20.3: when the brain's drive is away and the same brain
 * is elsewhere, the window's other way out is the waiting window's (the
 * place is gone, begin again: only the note is let go of, nothing made
 * at once), with closing the window named as waiting for the drive; and
 * in Bulgarian it asks to choose one of them, as there may be several.
 * Review 21.3: what letting go of the drive leads to is said: the same
 * brain found elsewhere is opened at the next start, or asked about.
 */
func TestTheAskWithTheDriveAwayOffersWhatTheWaitingWindowDoes(t *testing.T) {
	for _, lang := range []struct {
		env                     string
		want, wait, said, never []string
	}{
		{"en_US.UTF-8",
			[]string{"That place is gone, begin again"},
			[]string{"or close this window to wait for the drive"},
			[]string{"PN Scripts Assistant will stop waiting for the drive. At the next start it opens the same brain if it is found elsewhere, or asks again; a new, empty brain is made only when none is found. Nothing listed here or at the old place is changed or deleted."},
			[]string{"None of these, begin a new brain"}},
		{"bg_BG.UTF-8",
			[]string{"Мястото го няма, започни отначало", "Изберете един от тях"},
			[]string{"или затворете прозореца, за да изчакате диска"},
			[]string{"PN Scripts Assistant спира да чака диска. При следващото стартиране отваря същия мозък, ако е намерен другаде, или пита отново; нов, празен мозък се прави само ако не е намерен никакъв. Нищо от изброеното и на старото място не се променя и не се изтрива."},
			[]string{"Никой от тях, започни нов мозък", "Изберете го "}},
	} {
		t.Setenv("LC_ALL", lang.env)

		s, err := NewAsk(listed(), finder.WhyDriveAwayCopyElsewhere)
		if err != nil {
			t.Fatal(err)
		}

		page := get(t, s, s.Handler(func() {}))

		for _, w := range append(append(append([]string{}, lang.want...), lang.wait...), lang.said...) {
			if !strings.Contains(page, w) {
				t.Errorf("%s: the page does not say %q", lang.env, w)
			}
		}

		for _, n := range lang.never {
			if strings.Contains(page, n) {
				t.Errorf("%s: the page still says %q", lang.env, n)
			}
		}
	}

	// Any other ask keeps its own way out: a new brain.
	t.Setenv("LC_ALL", "en_US.UTF-8")

	s, err := NewAsk(listed(), "more than one brain")
	if err != nil {
		t.Fatal(err)
	}

	if page := get(t, s, s.Handler(func() {})); !strings.Contains(page, "None of these, begin a new brain") || strings.Contains(page, "That place is gone") {
		t.Error("an ask of another kind lost its own way out")
	}
}
