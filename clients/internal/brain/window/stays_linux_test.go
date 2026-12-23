//go:build linux && cgo

package window

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// seen is what a stand-in server was asked for.
type seen struct {
	mu    sync.Mutex
	paths []string
}

func (s *seen) add(p string) {
	s.mu.Lock()
	s.paths = append(s.paths, p)
	s.mu.Unlock()
}

func (s *seen) has(part string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, p := range s.paths {
		if strings.Contains(p, part) {
			return true
		}
	}

	return false
}

func (s *seen) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.paths...)
}

/*
 * The real window, shown a page that tries to leave (advisory sweep,
 * 2.0.2: what a tool or a connected server returned moved the program's
 * own window to another site, where a page with no address bar above it
 * looked like the program).
 *
 * The page is the first lock (the server's own test reads every script
 * for it). This is the second, for the day the first fails: a page of the
 * program's that does what an injected script or a link without a handler
 * would do. Each way is tried in a window of its own: the address set by
 * a script, a link pressed, a form sent, a new window asked for, a
 * refresh written into the page. The other site must never be asked for
 * anything, and the page must still be there afterwards to say so.
 *
 * Two things that have to go on working are tried the same way: the page
 * moving within its own address, and the program itself moving the window
 * to another address of its own (first-run setup hands over to the brain
 * this way, on another port).
 *
 * A real window on a real display, so it runs only where it is asked for
 * by name and a display is given: under Xvfb, never on somebody's screen
 * by accident.
 */
func TestTheWindowIsNotMovedToAnotherSite(t *testing.T) {
	if os.Getenv("PN_SCRIPTS_ASSISTANT_WINDOW_TEST") != "1" || os.Getenv("DISPLAY") == "" {
		t.Skip("opens a real window: set PN_SCRIPTS_ASSISTANT_WINDOW_TEST=1 and DISPLAY to an Xvfb")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Nothing here may start a real browser.
	var (
		outMu sync.Mutex
		out   []string
	)

	real := openOutside
	openOutside = func(url string) bool {
		outMu.Lock()
		out = append(out, url)
		outMu.Unlock()

		return true
	}

	t.Cleanup(func() { openOutside = real })

	other := &seen{}

	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other.add(r.URL.Path)
		fmt.Fprint(w, "<!doctype html><title>PN Scripts Assistant</title><p>not the program")
	}))
	defer elsewhere.Close()

	ways := []struct{ name, does string }{
		{"script", `location.href = OTHER + '/by-script';`},
		{"assign", `location.assign(OTHER + '/by-assign');`},
		{"link", `const a = document.createElement('a'); a.href = OTHER + '/by-link'; a.textContent = 'x'; document.body.append(a); a.click();`},
		{"form", `const f = document.createElement('form'); f.action = OTHER + '/by-form'; document.body.append(f); f.submit();`},
		{"post", `const f = document.createElement('form'); f.method = 'post'; f.action = OTHER + '/by-post'; document.body.append(f); f.submit();`},
		{"new window", `window.open(OTHER + '/by-open', '_blank');`},
		{"same window by name", `window.open(OTHER + '/by-open-self', '_self');`},
		{"refresh", `const m = document.createElement('meta'); m.httpEquiv = 'refresh'; m.content = '0;url=' + OTHER + '/by-refresh'; document.head.append(m);`},
		{"own", `location.href = '/second';`},
		{"handed over", ``},
	}

	for _, way := range ways {
		own := &seen{}

		page := `<!doctype html><meta charset="utf-8"><title>t</title><body><script>
const OTHER = ` + fmt.Sprintf("%q", elsewhere.URL) + `;
setTimeout(() => { try { ` + way.does + ` } catch (e) { fetch('/threw?' + encodeURIComponent(e)); } }, 300);
setTimeout(() => fetch('/still-here'), 1500);
</script>`

		here := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			own.add(r.URL.Path)

			switch r.URL.Path {
			case "/":
				fmt.Fprint(w, page)
			case "/second":
				fmt.Fprint(w, `<!doctype html><title>t</title><script>fetch('/second-is-shown')</script>`)
			}
		}))

		next := &seen{}

		brain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.add(r.URL.Path)
			fmt.Fprint(w, `<!doctype html><title>t</title><script>setTimeout(() => { location.href = '/third'; }, 200)</script>`)
		}))

		before := len(other.all())
		navigate := make(chan string, 1)
		done := make(chan struct{})

		go func() {
			defer close(done)

			deadline := time.Now().Add(12 * time.Second)

			for time.Now().Before(deadline) {
				time.Sleep(100 * time.Millisecond)

				switch way.name {
				case "own":
					if own.has("/second-is-shown") {
						return
					}
				case "handed over":
					if own.has("/still-here") && len(navigate) == 0 && !next.has("/") {
						select {
						case navigate <- brain.URL + "/":
						default:
						}
					}

					if next.has("/third") {
						return
					}
				default:
					if own.has("/still-here") {
						// A moment more: a navigation that was let through
						// has reached the other site by now.
						time.Sleep(700 * time.Millisecond)

						return
					}
				}
			}
		}()

		go func() {
			<-done
			Close()
		}()

		if err := OpenWithNavigation(here.URL+"/", "window test", 800, 600, navigate); err != nil {
			t.Fatal(err)
		}

		<-done
		close(navigate)

		asked := other.all()[before:]

		switch way.name {
		case "own":
			if !own.has("/second-is-shown") {
				t.Errorf("the page could not move within its own address: it asked for %v", own.all())
			}
		case "handed over":
			if !next.has("/third") {
				t.Errorf("the program could not move its own window to its next address, or the page there could not move within it: %v, then %v", own.all(), next.all())
			}
		default:
			if len(asked) > 0 {
				t.Errorf("%s: the window went to the other site, which was asked for %v", way.name, asked)
			}

			if !own.has("/still-here") {
				t.Errorf("%s: the program's page was not there afterwards: it asked for %v", way.name, own.all())
			}

			if own.has("/threw") {
				t.Logf("%s: the page's own attempt threw: %v", way.name, own.all())
			}
		}

		here.Close()
		brain.Close()
	}

	outMu.Lock()
	defer outMu.Unlock()

	if len(out) > 0 {
		t.Errorf("an address nobody pressed was handed to the system's browser: %v", out)
	}
}
