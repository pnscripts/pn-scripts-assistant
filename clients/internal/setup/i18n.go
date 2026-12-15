package setup

import (
	"fmt"
	"net/http"
	"os"
	"pn-scripts-assistant/internal/fonts"
	"strings"
)

/*
 * systemLanguage is the desktop's language, as the locale variables say it,
 * in their order of precedence: LANGUAGE (a list), LC_ALL, LC_MESSAGES, LANG.
 * Only Bulgarian and English exist; anything else is English.
 */
func systemLanguage() string {
	if lc := os.Getenv("LC_ALL"); lc != "" {
		return languageOf(lc)
	}

	if list := os.Getenv("LANGUAGE"); list != "" {
		for _, one := range strings.Split(list, ":") {
			if languageOf(one) == "bg" {
				return "bg"
			}

			if one != "" {
				return "en"
			}
		}
	}

	for _, name := range []string{"LC_MESSAGES", "LANG"} {
		if v := os.Getenv(name); v != "" {
			return languageOf(v)
		}
	}

	return "en"
}

func languageOf(locale string) string {
	if strings.HasPrefix(strings.ToLower(locale), "bg") {
		return "bg"
	}

	return "en"
}

// handlePage serves the page in the system's language, with the Bulgarian
// words beside it; a choice made with the switch on the page wins.
func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	page := strings.Replace(setupPage, `<html lang="en">`, `<html lang="`+systemLanguage()+`">`, 1)
	page = strings.Replace(page, "<style>\n", "<style>\n"+fonts.FaceRules(), 1)
	page = strings.Replace(page, "<!--WORDS-->", "<script>\n"+setupWords+"\n</script>", 1)

	fmt.Fprint(w, page)
}

// WindowTitle is the setup window's title in the system's language: the
// window opens before the page can say anything.
func WindowTitle(name string) string {
	if systemLanguage() == "bg" {
		return name + ": настройка"
	}

	return name + ": Setup"
}

// NoBrowser is the alert shown when setup could not open a browser, in the
// system's language: the title and the words, with the address to open.
func NoBrowser(address string) (title, text string) {
	if systemLanguage() == "bg" {
		return "PN Scripts Assistant: настройка",
			"Настройката е готова, но браузърът не можа да се отвори.\n\n" +
				"Отворете този адрес сами, за да продължите:\n" + address
	}

	return "PN Scripts Assistant: Setup",
		"Setup is ready but the browser could not be opened.\n\n" +
			"Open this address yourself to continue:\n" + address
}
