package server

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
)

/*
 * Listening wider than this computer takes nothing off the two locks for
 * a browser on it, and no answer invites another site to read it
 * (advisory sweep, 2.0.2: a listen address other than loopback kept
 * answering but dropped the checks of the name and of the page, and
 * answered with the asking page's own address as allowed).
 *
 * Through the handler the program serves, with nothing replaced, for a
 * server that answers on this computer only and for one opened to the
 * network:
 *
 *   - a name somebody pointed at this computer is refused, in every way
 *     such a name is written (the DNS rebinding values);
 *   - every route that changes something, read from the server's own
 *     list, refuses a simple post from a page of another site: the kind
 *     a browser sends without asking first, with a form's content type;
 *   - no answer to any of it, a browser's question beforehand (OPTIONS)
 *     included, carries an Access-Control header. There is no page of
 *     another site this program lets read it, so there is nothing to
 *     allow, and a header that repeats the asker's address would allow
 *     everyone.
 */
func TestListeningWiderKeepsBothLocksAndInvitesNoOtherSite(t *testing.T) {
	id := regexp.MustCompile(`\{[^{}]*\}`)

	for _, reach := range []string{config.ReachHere, config.ReachNetwork} {
		s := plain(t, reach)
		served := s.Handler()

		code, _, _ := s.paired.Offer(pair.Full)
		_, token, err := s.paired.Accept(code, "laptop", "192.168.1.9")

		if err != nil {
			t.Fatal(err)
		}

		noInvitation := func(what string, w *httptest.ResponseRecorder) {
			t.Helper()

			for name, values := range w.Header() {
				if strings.HasPrefix(strings.ToLower(name), "access-control-") {
					t.Errorf("%s, %s: the answer carries %s: %v", reach, what, name, values)
				}
			}
		}

		do := func(method, path, from, host string, set func(*http.Request)) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, path, strings.NewReader("{}"))
			r.RemoteAddr = from
			r.Host = host
			r.Header.Set(DeskHeader, testDeskKey)

			if set != nil {
				set(r)
			}

			w := httptest.NewRecorder()
			served.ServeHTTP(w, r)

			return w
		}

		// A name pointed at this computer, asked by a browser on it.
		for _, host := range []string{
			"evil.test:8896", "evil.test", "127.0.0.1.evil.test:8896", "localhost.evil.test:8896",
			"127.0.0.1.nip.io:8896", "localhost.:8896", "a.localhost:8896", "0.0.0.0:8896", "192.168.1.4:8896",
			"2130706433:8896", "0x7f000001:8896", "127.1:8896", "0177.0.0.1:8896", "[::]:8896",
			"127.0.0.1:8896@evil.test", "evil.test#127.0.0.1:8896", "127.0.0.1:8896, evil.test",
			"127.0.0.1 evil.test", "xn--lcalhost-9db:8896",
		} {
			for _, path := range []string{"/api/status", "/api/conversations", "/api/settings", "/"} {
				w := do("GET", path, "127.0.0.1:5555", host, nil)

				if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "answers to localhost") {
					t.Errorf("%s: GET %s asked by the name %q was answered (%d): %s", reach, path, host, w.Code, cut(w.Body.String()))
				}

				noInvitation("a name pointed here", w)
			}
		}

		// The names that are this computer still are.
		for _, host := range []string{"127.0.0.1:8896", "localhost:8896", "LOCALHOST:8896", "[::1]:8896"} {
			if w := do("GET", "/health", "127.0.0.1:5555", host, nil); w.Code != 200 {
				t.Errorf("%s: this computer by the name %q was refused (%d)", reach, host, w.Code)
			}
		}

		// Every route that changes something, posted to by a page elsewhere.
		routes := 0

		for _, pattern := range s.mux.Routes() {
			method, path, found := strings.Cut(pattern, " ")
			if !found || method == "GET" || method == "HEAD" || method == "OPTIONS" {
				continue
			}

			routes++
			path = id.ReplaceAllString(path, "1")

			for _, origin := range []string{
				"http://evil.test", "https://evil.test:8896", "null", "http://127.0.0.1:9999", "http://localhost:8896",
				"http://127.0.0.1:8896.evil.test", "http://evil.test/http://127.0.0.1:8896", "file://", "HTTP://127.0.0.1:8896/",
			} {
				from := func(r *http.Request) {
					r.Header.Set("Origin", origin)
					r.Header.Set("Content-Type", "text/plain;charset=UTF-8")
				}

				w := do(method, path, "127.0.0.1:5555", "127.0.0.1:8896", from)

				if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "came from somewhere else") {
					t.Errorf("%s: %s %s from a page at %q got past the door (%d): %s", reach, method, path, origin, w.Code, cut(w.Body.String()))
				}

				noInvitation("a post from another site", w)

				// The same from a paired device's browser, whose cookie a
				// browser gone wrong might send along.
				if reach == config.ReachNetwork {
					w := do(method, path, "192.168.1.9:4000", "192.168.1.4:8896", func(r *http.Request) {
						from(r)
						r.AddCookie(&http.Cookie{Name: TokenCookie, Value: token})
					})

					if w.Code != http.StatusForbidden {
						t.Errorf("%s: %s %s from a page at %q with a paired device's cookie got past the door (%d)", reach, method, path, origin, w.Code)
					}

					noInvitation("a post from another site with a device's cookie", w)
				}
			}

			// What a browser asks before a post that is not simple.
			w := do("OPTIONS", path, "127.0.0.1:5555", "127.0.0.1:8896", func(r *http.Request) {
				r.Header.Set("Origin", "http://evil.test")
				r.Header.Set("Access-Control-Request-Method", method)
				r.Header.Set("Access-Control-Request-Headers", "content-type, x-pn-desk")
			})

			if w.Code >= 200 && w.Code < 300 {
				t.Errorf("%s: the question before a post to %s from another site was answered yes (%d)", reach, path, w.Code)
			}

			noInvitation("the question before a post", w)
		}

		if routes < 150 {
			t.Errorf("only %d routes that change something were found: the sweep no longer reads the server's list", routes)
		}

		// Reading from another site: answered or not, never with an
		// invitation to read the answer.
		for _, path := range []string{"/", "/health", "/api/status", "/api/conversations", "/api/terms", "/js/console.js"} {
			noInvitation("GET "+path+" from another site", do("GET", path, "127.0.0.1:5555", "127.0.0.1:8896", func(r *http.Request) {
				r.Header.Set("Origin", "http://evil.test")
			}))
		}
	}
}

/*
 * And nothing in the program can write such a header: not a line of it,
 * and not a script of its page, names one. Every route, and every route
 * added later, is covered by there being no word for it anywhere.
 */
func TestNothingInTheProgramWritesAnAccessControlHeader(t *testing.T) {
	root := filepath.Join("..", "..", "..")

	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("the program's source is not where this test looks: %v", err)
	}

	looked := 0

	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if d.IsDir() {
			if d.Name() == "testdata" || d.Name() == "node_modules" || d.Name() == "vendor" {
				return filepath.SkipDir
			}

			return nil
		}

		if strings.HasSuffix(path, "_test.go") || !(strings.HasSuffix(path, ".go") || strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".html")) {
			return nil
		}

		body, err := os.ReadFile(path)
		if err != nil {
			return nil
		}

		looked++

		if strings.Contains(strings.ToLower(string(body)), "access-control-") {
			t.Errorf("%s names an Access-Control header: what it allows, and to whom, has to be decided and tested here first", path)
		}

		return nil
	})

	if looked < 500 {
		t.Errorf("only %d files were looked at: the test no longer finds the source", looked)
	}
}
