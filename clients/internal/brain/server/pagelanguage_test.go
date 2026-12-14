package server

import "testing"

/*
 * The language chosen for the pages in setup (1.6: the wizard is read in
 * Bulgarian or English) is the one the main page is told, before the spoken
 * language: somebody who read setup in one language opens the program in it.
 */
func TestThePageLanguageChosenInSetupComesFirst(t *testing.T) {
	for _, c := range []struct{ chosen, spoken, want string }{
		{"bg", "en", "bg"},
		{"en", "bg", "en"},
		{" BG ", "", "bg"},
		{"", "bg", "bg"},
		{"", "bg-BG", "bg"},
		{"", "de", "en"},
		{"", "", ""},
		{"de", "bg", "bg"}, // not a language of the pages: as if nothing was chosen
	} {
		if got := pageLanguage(c.chosen, c.spoken); got != c.want {
			t.Errorf("chosen %q, spoken %q: %q, want %q", c.chosen, c.spoken, got, c.want)
		}
	}
}
