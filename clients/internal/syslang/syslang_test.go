package syslang

import "testing"

/*
 * The desktop's language, read the way gettext reads it on Linux: LANGUAGE
 * first (a list, each entry tried until one has words here), but only when
 * the locale is not C or POSIX; then LC_ALL, LC_MESSAGES, LANG. Review of
 * 15.12.2026: LC_ALL was read before LANGUAGE, so "LANGUAGE=bg LC_ALL=en_US"
 * gave an English setup on a desktop whose menus were Bulgarian.
 */
func TestTheLocaleVariablesInGettextsOrder(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"LANG": "bg_BG.UTF-8"}, "bg"},
		{map[string]string{"LC_MESSAGES": "bg_BG.UTF-8", "LANG": "en_US.UTF-8"}, "bg"},
		{map[string]string{"LANGUAGE": "bg:en", "LANG": "en_GB.UTF-8"}, "bg"},
		{map[string]string{"LANGUAGE": "bg", "LC_ALL": "en_US.UTF-8"}, "bg"},
		{map[string]string{"LANGUAGE": "en", "LC_ALL": "bg_BG.UTF-8"}, "en"},
		{map[string]string{"LANGUAGE": "de:bg", "LANG": "en_US.UTF-8"}, "bg"},
		{map[string]string{"LANGUAGE": "de:fr", "LANG": "bg_BG.UTF-8"}, "en"},
		{map[string]string{"LANGUAGE": "bg", "LC_ALL": "C"}, "en"},
		{map[string]string{"LANGUAGE": "bg", "LANG": "POSIX"}, "en"},
		{map[string]string{"LC_ALL": "C", "LANG": "bg_BG.UTF-8"}, "en"},
		{map[string]string{"LANG": "en_US.UTF-8"}, "en"},
		{map[string]string{"LANG": "de_DE.UTF-8"}, "en"},
		{map[string]string{}, ""},
	} {
		got := fromEnv(func(k string) string { return c.env[k] })
		if got != c.want {
			t.Errorf("%v: %q, want %q", c.env, got, c.want)
		}
	}
}

// Windows names the user's display language by a LANGID; Bulgarian is the
// primary language 0x02 in any of its sublanguages.
func TestWindowsDisplayLanguage(t *testing.T) {
	for id, want := range map[uint16]string{0x0402: "bg", 0x0409: "en", 0x0809: "en", 0x0407: "en", 0x0002: "bg", 0: ""} {
		if got := fromLangID(id); got != want {
			t.Errorf("%#04x: %q, want %q", id, got, want)
		}
	}
}

// macOS keeps the order of the user's languages in AppleLanguages; the
// first that has words here decides.
func TestMacPreferredLanguages(t *testing.T) {
	for out, want := range map[string]string{
		"(\n    \"bg-BG\",\n    \"en-GB\"\n)\n": "bg",
		"(\n    \"en-US\",\n    \"bg-BG\"\n)\n": "en",
		"(\n    \"de-DE\",\n    \"bg\"\n)\n":    "bg",
		"(\n    \"de-DE\"\n)\n":                 "en",
		"":                                      "",
	} {
		if got := fromAppleLanguages(out); got != want {
			t.Errorf("%q: %q, want %q", out, got, want)
		}
	}
}
