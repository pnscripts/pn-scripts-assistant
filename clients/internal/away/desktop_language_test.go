package away

import (
	"os"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/syslang"
)

// The tests' desktop is English and read from the locale variables, so a
// test that sets them means the same on every system and whatever this
// machine's LANGUAGE says (as in setup, brain and server).
func init() {
	syslang.Read = syslang.FromEnv

	os.Setenv("LANGUAGE", "")
}

/*
 * UI review N1 (15.12.2026): the "drive not available" and "Which brain is
 * yours?" windows read the language only from LC_ALL, LC_MESSAGES and LANG,
 * so on a Bulgarian Windows or macOS (no such variables) they were in
 * English. They follow the desktop's language as setup does (syslang).
 */
func TestTheWindowsFollowTheDesktopsLanguage(t *testing.T) {
	for _, k := range []string{"LANGUAGE", "LC_ALL", "LC_MESSAGES", "LANG"} {
		t.Setenv(k, "")
	}

	was := syslang.Read
	t.Cleanup(func() { syslang.Read = was })

	for _, c := range []struct{ desktop, ask, away string }{
		{"bg", "Кой мозък е вашият?", "PN Scripts Assistant не може да стигне до това, което знае"},
		{"en", "Which brain is yours?", "PN Scripts Assistant cannot reach what it knows"},
	} {
		syslang.Read = func() string { return c.desktop }

		ask, err := NewAsk(listed(), finder.WhyDriveAwayCopyElsewhere)
		if err != nil {
			t.Fatal(err)
		}

		if page := get(t, ask, ask.Handler(func() {})); !strings.Contains(page, c.ask) {
			t.Errorf("desktop %s: the ask window is not in its language", c.desktop)
		}

		gone, err := New("/media/you/USB/PN-SCRIPTS-ASSISTANT-DATA")
		if err != nil {
			t.Fatal(err)
		}

		if page := get(t, gone, gone.Handler(func() {})); !strings.Contains(page, c.away) {
			t.Errorf("desktop %s: the waiting window is not in its language", c.desktop)
		}
	}
}
