package setup

import (
	"errors"
	"fmt"
	"net/http"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/fonts"
	"pn-scripts-assistant/internal/syslang"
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

// ErrRunsThere is a chosen folder whose brain another copy of the program has
// open now.
var ErrRunsThere = errors.New("another copy of the assistant has the brain in that folder open")

// InTheWay is a chosen folder that has a file of the same name as one of the
// brain's: nothing there is written over.
type InTheWay struct{ Name string }

func (e InTheWay) Error() string {
	return "that folder already has a file called " + e.Name + "; choose an empty folder"
}

// whyNotKept is the reason in Bulgarian, for the ones that are ours. What the
// system says is left as it came.
func whyNotKept(why error) string {
	var there InTheWay

	switch {
	case errors.Is(why, ErrRunsThere):
		return "друго копие на асистента е отворило мозъка в тази папка"
	case errors.Is(why, paths.ErrNotKept):
		return "папката е временна или е в кошчето и системата я изпразва"
	case errors.As(why, &there):
		return "в тази папка вече има файл " + there.Name + "; изберете празна папка"
	}

	return why.Error()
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
			"The reason: " + why.Error() + "\n\n" +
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
