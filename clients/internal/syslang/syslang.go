// Package syslang is the language of the desktop the program runs on:
// Bulgarian or English, the two it has words for.
//
// Setup's window title, its no-browser alert and its page follow it before
// anything is configured, and the greeting follows it while no language is
// set. Each system says it its own way: the locale variables on Linux (in
// gettext's order), the user's display language on Windows, the preferred
// languages on macOS.
package syslang

import (
	"os"
	"strings"
)

// Read is how the system is asked: the system's own way (fromSystem).
// Tests that set the locale variables to choose a language set it to
// FromEnv, so they mean the same on Windows and macOS as on Linux.
var Read = fromSystem

// FromEnv is the language the locale variables name, "" for none.
func FromEnv() string { return fromEnv(os.Getenv) }

// Language is "bg" or "en".
func Language() string {
	if lang := Read(); lang != "" {
		return lang
	}

	return "en"
}

// ours is "bg" or "en" for a locale or language tag that names one, else "".
func ours(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))

	switch {
	case tag == "bg" || strings.HasPrefix(tag, "bg_") || strings.HasPrefix(tag, "bg-") || strings.HasPrefix(tag, "bg."):
		return "bg"
	case tag == "en" || strings.HasPrefix(tag, "en_") || strings.HasPrefix(tag, "en-") || strings.HasPrefix(tag, "en."):
		return "en"
	}

	return ""
}

/*
 * fromEnv reads the locale variables as gettext does.
 *
 * The locale is the first of LC_ALL, LC_MESSAGES and LANG that is set. When
 * it is C or POSIX, LANGUAGE is ignored and the answer is English. Otherwise
 * LANGUAGE, a list, wins: its first entry that has words here. With no
 * locale set at all LANGUAGE is still read (gettext would take that as C and
 * ignore it): a desktop that names only LANGUAGE means it. A locale of a
 * language with no words here is English. Nothing set at all is "", for the
 * caller to decide.
 */
func fromEnv(getenv func(string) string) string {
	locale := ""

	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := getenv(name); v != "" {
			locale = v

			break
		}
	}

	if locale == "C" || locale == "POSIX" || strings.HasPrefix(locale, "C.") {
		return "en"
	}

	if list := getenv("LANGUAGE"); list != "" {
		for _, one := range strings.Split(list, ":") {
			if lang := ours(one); lang != "" {
				return lang
			}
		}

		return "en"
	}

	if locale == "" {
		return ""
	}

	if ours(locale) == "bg" {
		return "bg"
	}

	return "en"
}

// fromLangID is a Windows LANGID's language: Bulgarian is primary 0x02.
func fromLangID(id uint16) string {
	switch {
	case id == 0:
		return ""
	case id&0x3ff == 0x02:
		return "bg"
	}

	return "en"
}

// fromAppleLanguages is the first language with words here in the output of
// `defaults read -g AppleLanguages`, English when none has.
func fromAppleLanguages(out string) string {
	if strings.TrimSpace(out) == "" {
		return ""
	}

	for _, line := range strings.Split(out, "\n") {
		tag := strings.Trim(strings.TrimSpace(line), `",()`)
		if lang := ours(tag); lang != "" {
			return lang
		}
	}

	return "en"
}
