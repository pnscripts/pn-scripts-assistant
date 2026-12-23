package server

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

/*
 * Nothing the page shows can take the window to another address (advisory
 * sweep, 2.0.2: what a tool or a connected server returned was shown as a
 * link, or as markup, and one press, or none, moved the program's own
 * window to a page that then looked like the program).
 *
 * The window has no address bar, so the page is the first lock and the
 * window's own rule the second (package window, sameOrigin). This is the
 * first, read from every script and page the program serves, so one added
 * tomorrow is held to it:
 *
 *   - the page moves itself only to its own first page: location is set
 *     to '/' and to nothing else;
 *   - a link whose address is not written in the script itself (it came
 *     from a report, a source, a server) never follows that address: its
 *     press is taken (preventDefault) and the program opens it in the
 *     system's browser;
 *   - a new window is asked for only as a separate one ('_blank'), and
 *     with an address that is not the program's own only with no way back
 *     to this window (noopener);
 *   - a script is loaded only by the one loader, from the program's own
 *     files; no frame, no base address, no refresh, and no form that
 *     posts anywhere by itself is in the markup.
 */
func TestNothingThePageShowsTakesTheWindowElsewhere(t *testing.T) {
	var (
		moves    = regexp.MustCompile(`\blocation\s*(\.href\s*)?=[^=]|\blocation\.(assign|replace)\(`)
		movesOwn = regexp.MustCompile(`\blocation\.replace\('/'\)`)
		href     = regexp.MustCompile(`\.href\s*=\s*(.*)`)
		own      = regexp.MustCompile("^(['\"`])(/[^/]|#)")
		opens    = regexp.MustCompile(`window\.open\(\s*(\S*)`)
		sets     = regexp.MustCompile(`\.src\s*=[^=]|setAttribute\(\s*['"](href|src|action|formaction|srcdoc)['"]|\.(action|formAction|srcdoc)\s*=[^=]`)
		markup   = regexp.MustCompile(`(?i)<iframe|<frame|<base[\s>]|http-equiv\s*=\s*["']?refresh|<form[^>]*\saction=|<object|<embed|formaction=|href\s*=\s*["']?(https?:|//|javascript:)`)
	)

	// The one place a script or a picture is given an address by a script.
	setsAnAddress := map[string]int{"js/shell.js": 1}

	scripts, pages, links := 0, 0, 0

	err := fs.WalkDir(assets, "assets", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		name := strings.TrimPrefix(path, "assets/")

		switch {
		case strings.HasSuffix(name, ".html"):
			pages++

			body, _ := fs.ReadFile(assets, path)

			for n, line := range strings.Split(string(body), "\n") {
				if markup.MatchString(line) {
					t.Errorf("%s:%d: markup that can take the window elsewhere: %s", name, n+1, strings.TrimSpace(line))
				}
			}

			return nil
		case !strings.HasSuffix(name, ".js"):
			return nil
		}

		scripts++

		body, _ := fs.ReadFile(assets, path)
		lines := strings.Split(string(body), "\n")
		set := 0

		for n, line := range lines {
			code := strings.TrimSpace(line)

			if strings.HasPrefix(code, "//") || strings.HasPrefix(code, "*") || strings.HasPrefix(code, "/*") {
				continue
			}

			if moves.MatchString(code) && !movesOwn.MatchString(code) {
				t.Errorf("%s:%d: the page is moved somewhere other than its own first page: %s", name, n+1, code)
			}

			if m := href.FindStringSubmatch(code); m != nil && !strings.Contains(code, "location.href") && !own.MatchString(m[1]) {
				links++

				// An address from somewhere else: the press has to be taken
				// in the lines that make the link.
				taken := false

				for _, next := range lines[n+1 : min(n+6, len(lines))] {
					if strings.Contains(next, "preventDefault()") {
						taken = true
					}
				}

				if !taken {
					t.Errorf("%s:%d: a link is given an address the script did not write, and its press is not taken: %s", name, n+1, code)
				}
			}

			if m := opens.FindStringSubmatch(code); m != nil {
				switch {
				case !strings.Contains(code, "'_blank'"):
					t.Errorf("%s:%d: a window is opened that is not a separate one: %s", name, n+1, code)
				case !strings.HasPrefix(m[1], "'/") && !strings.Contains(code, "noopener"):
					t.Errorf("%s:%d: an address the script did not write is opened with a way back to this window: %s", name, n+1, code)
				}
			}

			if sets.MatchString(code) {
				set++
			}
		}

		if set != setsAnAddress[name] {
			t.Errorf("%s gives a script, a frame or a form an address in %d places, and %d are known: each is read and counted here first", name, set, setsAnAddress[name])
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if scripts < 40 || pages < 2 || links < 2 {
		t.Errorf("%d scripts, %d pages, %d links from elsewhere: the test no longer reads the page", scripts, pages, links)
	}
}
