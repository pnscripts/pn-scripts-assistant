package server

import (
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * No name or number in an address leads out of the brain's folder
 * (advisory sweep, 2.0.2: a way up the folders through every id in the
 * routes).
 *
 * The routes are not listed here: they are read from the server's own
 * list (routeList), so a route added tomorrow is swept the day it is
 * registered. Every part of a pattern written {so} is given, one at a
 * time, each way of saying "the folder above" that reaches a handler: the
 * dots and the slash written as codes, a backslash, a full path, a zero
 * byte. The standard mux hands a handler "../../x" for "%2e%2e%2f%2e%2e%2fx"
 * (the first part of the test shows it), so the handlers are the lock.
 *
 * Files with known words lie in the brain's folder and in every folder
 * above it, under each ending a handler might add. Afterwards: no answer
 * carried those words, no answer was a fault of the server, no answer
 * named a folder of this computer, every file is as it was, and nothing
 * was made or removed outside the brain's folder.
 *
 * The requests are the window's own (this computer, its key), which is
 * the caller the guard lets furthest in.
 */
func TestNoIDInAnAddressLeadsOutOfTheBrainsFolder(t *testing.T) {
	// What a handler is given for a coded way up, by the mux itself.
	seen := ""
	probe := http.NewServeMux()
	probe.HandleFunc("GET /api/reports/{name}", func(_ http.ResponseWriter, r *http.Request) { seen = r.PathValue("name") })
	probe.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/reports/%2e%2e%2f%2e%2e%2fx", nil))

	if seen != "../../x" {
		t.Fatalf("the mux hands a handler %q for a coded way up: this sweep no longer tests what it says", seen)
	}

	// Nothing outside the test can be started by a handler that gets far.
	t.Setenv("PATH", t.TempDir())

	base := t.TempDir()
	root := filepath.Join(base, "a", "b", "c", "brain")

	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}

	const words = "CANARY-7d1f-words-that-are-in-no-answer"

	endings := []string{"", ".txt", ".md", ".json", ".html", ".pdf", ".conf", ".wav", ".png", ".log", ".srt", ".csv"}

	var planted []string

	for dir := root; ; dir = filepath.Dir(dir) {
		for _, ending := range endings {
			at := filepath.Join(dir, "canary"+ending)

			if err := os.WriteFile(at, []byte(words), 0o600); err != nil {
				t.Fatal(err)
			}

			planted = append(planted, at)
		}

		if dir == base {
			break
		}
	}

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	cfg := config.Default()
	cfg.Reach = config.ReachHere

	agreedTo(t, root)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := New(brain.New(db, cfg, root, filepath.Join(root, "brain.sqlite"), logger), logger)
	served := s.Handler()

	outsideBefore := outsideOf(t, base, root)

	// Each way of writing a way out, as it goes in the address.
	var ways []string

	for _, name := range []string{"canary", "canary.txt", "canary.md", "canary.json"} {
		for up := 0; up <= 5; up++ {
			ways = append(ways,
				strings.Repeat("%2e%2e%2f", up)+name,
				strings.Repeat("..%2f", up)+name,
				strings.Repeat("..%5c", up)+name,
				strings.Repeat("....%2f%2f", up)+name,
			)
		}

		ways = append(ways,
			url.PathEscape(filepath.Join(base, name)),
			url.PathEscape(filepath.Join(root, name)),
			"%2f"+url.PathEscape(filepath.Join(base, name)),
			"file:%2f%2f"+url.PathEscape(filepath.Join(base, name)),
			name+"%00",
			"%2e%2e%2f"+name+"%00.json",
			"../../"+name,
		)
	}

	ways = append(ways, "..", "%2e%2e", ".", "%2e", "%00", "%2f", "%5c", "..%2f", "~", "%7e%2f.ssh%2fid_rsa",
		"%2e%2e%2f%2e%2e%2f%2e%2e%2f%2e%2e%2f%2e%2e%2f%2e%2e%2f%2e%2e%2f%2e%2e%2f%2e%2e%2fetc%2fpasswd",
		"-1", "0", "99999999999999999999", "1%20OR%201=1", "con", "nul.txt", "a%0d%0ab")

	part := regexp.MustCompile(`\{[^{}]*\}`)

	swept, routes := 0, 0

	for _, pattern := range s.mux.Routes() {
		method, path := "GET", pattern

		if m, p, found := strings.Cut(pattern, " "); found {
			method, path = m, p
		}

		parts := part.FindAllStringIndex(path, -1)
		if len(parts) == 0 {
			continue
		}

		routes++

		for at := range parts {
			for _, way := range ways {
				// This part is the way out; the others are an ordinary 1.
				address, last := "", 0

				for i, span := range parts {
					address += path[last:span[0]]

					if i == at {
						address += way
					} else {
						address += "1"
					}

					last = span[1]
				}

				address += path[last:]

				var body io.Reader
				if method != "GET" && method != "HEAD" {
					body = strings.NewReader("{}")
				}

				r, err := http.NewRequest(method, "http://127.0.0.1:8896"+address, body)
				if err != nil {
					// An address the client itself will not write (a raw
					// zero byte): nothing to send.
					continue
				}

				r.RemoteAddr = "127.0.0.1:5555"
				r.Header.Set(DeskHeader, testDeskKey)
				r.Header.Set("Content-Type", "application/json")

				w := httptest.NewRecorder()
				served.ServeHTTP(w, r)

				swept++

				answer := w.Body.String()

				// Saying back the name that was asked for is not naming a
				// folder: only what the server added is looked at for that.
				added := answer
				if said, err := url.PathUnescape(way); err == nil && said != "" {
					added = strings.ReplaceAll(answer, said, "")
				}

				switch {
				case strings.Contains(answer, words):
					t.Errorf("%s %s answered with a file from outside its place (%d)", method, address, w.Code)
				case w.Code >= 500:
					t.Errorf("%s %s was a fault of the server (%d): %s", method, address, w.Code, cut(answer))
				case strings.Contains(added, base):
					t.Errorf("%s %s named a folder of this computer (%d): %s", method, address, w.Code, cut(answer))
				}
			}
		}
	}

	if routes < 50 || swept < 5000 {
		t.Errorf("only %d routes with a name or number in them, %d requests: the sweep no longer finds the routes", routes, swept)
	}

	for _, at := range planted {
		if got, err := os.ReadFile(at); err != nil || string(got) != words {
			t.Errorf("%s was changed or removed: %q %v", at, got, err)
		}
	}

	if after := outsideOf(t, base, root); after != outsideBefore {
		t.Errorf("something was made or removed outside the brain's folder:\nbefore:\n%s\nafter:\n%s", outsideBefore, after)
	}

	// And inside it, nothing was made under a name that is a way out.
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && (strings.Contains(d.Name(), "..") || strings.ContainsAny(d.Name(), `\%`)) {
			t.Errorf("a file was made under the name of a way out: %s", path)
		}

		return nil
	})

	t.Logf("%d routes, %d requests", routes, swept)
}

// outsideOf is every file and folder under base that is not in the brain's
// folder, with its size.
func outsideOf(t *testing.T, base, root string) string {
	t.Helper()

	var lines []string

	filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if path == root {
			return filepath.SkipDir
		}

		size := int64(0)
		if info, err := d.Info(); err == nil && !d.IsDir() {
			size = info.Size()
		}

		lines = append(lines, path+" "+d.Type().String()+" "+strings.Repeat("#", int(size%97)))

		return nil
	})

	sort.Strings(lines)

	return strings.Join(lines, "\n")
}

func cut(s string) string {
	s = strings.TrimSpace(s)

	if len(s) > 300 {
		return s[:300]
	}

	return s
}
