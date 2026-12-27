package setup

import (
	"fmt"
	"net/http"
	"pn-scripts-assistant/internal/fonts"
	"pn-scripts-assistant/internal/syslang"
	"strconv"
	"strings"
)

// systemLanguage is the desktop's language, "bg" or "en" (package syslang:
// the locale variables in gettext's order on Linux, the display language on
// Windows, the preferred languages on macOS).
func systemLanguage() string { return syslang.Language() }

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

// whyNotKept is the reason in Bulgarian, for the ones that are ours. What the
// system says is left as it came.
func whyNotKept(why error) string {
	said := inWords(why).Error()

	if _, after, ok := strings.Cut(setupWords, strconv.Quote(said)+": \""); ok {
		said, _, _ = strings.Cut(after, "\",\n")
	}

	return said
}

// NotKept is what is said when the folder chosen in setup could not be used
// and everything stays where it was: the title and the words, in the system's
// language.
func NotKept(chosen, stays string, why error) (title, text string) {
	if systemLanguage() == "bg" {
		return "PN Scripts Assistant: папката не е сменена",
			"Избраната папка не може да се използва: " + chosen + "\n" +
				"Причината: " + whyNotKept(why) + "\n\n" +
				"Всичко остава тук: " + stays + "\n" +
				"Затворете асистента и го преместете с: pn-scripts-assistant move <папка>"
	}

	return "PN Scripts Assistant: the folder was not changed",
		"The chosen folder cannot be used: " + chosen + "\n" +
			"The reason: " + inWords(why).Error() + "\n\n" +
			"Everything stays here: " + stays + "\n" +
			"To move it, close the assistant and run: pn-scripts-assistant move <folder>"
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
