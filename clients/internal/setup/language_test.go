package setup

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/team"
)

/*
 * The page follows the system's language (owner 15.12.2026: a Bulgarian
 * desktop got an English setup). The server says it in <html lang>, because
 * the window's engine does not always pass the locale on to the page.
 */
func TestThePageSpeaksTheSystemLanguage(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"LANGUAGE": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "bg_BG.UTF-8"}, "bg"},
		{map[string]string{"LANGUAGE": "", "LC_ALL": "", "LC_MESSAGES": "bg_BG.UTF-8", "LANG": "en_US.UTF-8"}, "bg"},
		{map[string]string{"LANGUAGE": "bg:en", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "en_GB.UTF-8"}, "bg"},
		{map[string]string{"LANGUAGE": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "en_US.UTF-8"}, "en"},
		{map[string]string{"LANGUAGE": "", "LC_ALL": "C", "LC_MESSAGES": "", "LANG": "bg_BG.UTF-8"}, "en"},
		{map[string]string{"LANGUAGE": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": "de_DE.UTF-8"}, "en"},
		// gettext's order (review 15.12.2026): LANGUAGE before LC_ALL, unless the locale is C.
		{map[string]string{"LANGUAGE": "bg", "LC_ALL": "en_US.UTF-8", "LC_MESSAGES": "", "LANG": ""}, "bg"},
		{map[string]string{"LANGUAGE": "bg", "LC_ALL": "C", "LC_MESSAGES": "", "LANG": ""}, "en"},
	} {
		for k, v := range c.env {
			t.Setenv(k, v)
		}

		if got := systemLanguage(); got != c.want {
			t.Errorf("%v: language %q, want %q", c.env, got, c.want)
		}

		page := servedPage()
		if !strings.Contains(page, `<html lang="`+c.want+`"`) {
			t.Errorf("%v: the page does not open in %q", c.env, c.want)
		}
	}
}

// Every English line the page itself writes has a Bulgarian one: the step
// titles, the buttons, the Ready step's sentences and each reason a
// specialist can be held back by.
func TestEveryFixedLineHasBulgarian(t *testing.T) {
	keys := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^  "((?:[^"\\]|\\.)*)":`).FindAllStringSubmatch(setupWords, -1) {
		keys[strings.ReplaceAll(m[1], `\"`, `"`)] = true
	}

	for _, m := range regexp.MustCompile(`title: "([^"]+)"`).FindAllStringSubmatch(setupPage, -1) {
		if !keys[m[1]] {
			t.Errorf("step title %q has no Bulgarian", m[1])
		}
	}

	for _, want := range []string{"Back", "Next", "Start the program", "Check again", "What was checked", "Start anyway", "with the built-in synthetic voice",
		"Everyone can do their job on this machine", "It can think", "It has somewhere to keep what it learns",
		"Details", "Where everything is"} {
		if !keys[want] {
			t.Errorf("%q has no Bulgarian", want)
		}
	}

	for _, n := range needs {
		if !strings.Contains(setupWords, `"`+n.key+`": n =>`) {
			t.Errorf("the reason %q has no Bulgarian sentence", n.key)
		}
	}

	// The names behind a group's Details are said in Bulgarian too.
	for _, agent := range team.BuiltIn() {
		if title := orTitle(agent); !keys[title] {
			t.Errorf("specialist %q has no Bulgarian name", title)
		}
	}

	if strings.ContainsAny(setupWords, "–—") {
		t.Error("the Bulgarian words use a dash")
	}
}

func servedPage() string {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handlePage(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	b, _ := io.ReadAll(rec.Result().Body)

	return string(b)
}

func TestTheWindowTitleSpeaksTheSystemLanguage(t *testing.T) {
	t.Setenv("LANGUAGE", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "bg_BG.UTF-8")

	if got := WindowTitle("Асистент"); got != "Асистент: настройка" {
		t.Errorf("Bulgarian desktop: %q", got)
	}

	t.Setenv("LANG", "en_US.UTF-8")

	if got := WindowTitle("Assistant"); got != "Assistant: Setup" {
		t.Errorf("English desktop: %q", got)
	}
}

func TestTheNoBrowserAlertSpeaksTheSystemLanguage(t *testing.T) {
	t.Setenv("LANGUAGE", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "bg_BG.UTF-8")

	title, text := NoBrowser("http://127.0.0.1:1")
	if !strings.Contains(title, "настройка") || !strings.Contains(text, "браузърът") ||
		!strings.HasSuffix(text, "http://127.0.0.1:1") {
		t.Errorf("Bulgarian desktop: %q / %q", title, text)
	}

	t.Setenv("LANG", "en_US.UTF-8")

	if _, text := NoBrowser("x"); !strings.HasPrefix(text, "Setup is ready") {
		t.Errorf("English desktop: %q", text)
	}
}
