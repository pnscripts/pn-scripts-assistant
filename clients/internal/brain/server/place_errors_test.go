package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/store"
)

// placeFields are the names a request's body gives a place of a person's own by.
var placeFields = map[string]bool{"path": true, "folder": true, "out": true}

// systemWords are how the system and Go say what went wrong, which is not how
// a page says it to a person.
var systemWords = regexp.MustCompile(`(?i)(?:^|: )(?:open|stat|lstat|mkdir|read|readlink|write|create|createtemp|rename|chdir|fdopendir|readdirent|openat|statat) [^ ]*[/\\]|no such file or directory|permission denied|is a directory|not a directory|file exists|too many levels|invalid argument|cannot find the (?:file|path)|access is denied`)

/*
 * A place a person named that cannot be used is said in words, and with no
 * other place in them (the rest of the sweep of answers of 2.0.3, which read
 * these by hand): a path that is not there, a folder where a file is meant, a
 * file where a folder is, one that may not be opened, and links that lead into
 * the brain's own folder or nowhere.
 */
func TestAPlaceThatCannotBeUsedIsSaidInWords(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	base := t.TempDir()
	root := filepath.Join(base, "hidden-brain")
	theirs := filepath.Join(base, "theirs")

	for _, dir := range []string{root, filepath.Join(theirs, "folder.pdf"), filepath.Join(theirs, "folder.xlsx"), filepath.Join(theirs, "folder.ics"), filepath.Join(theirs, "folder.txt")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	cfg := config.Default()
	cfg.Reach = config.ReachHere
	cfg.OllamaURL = "http://127.0.0.1:9"

	agreedTo(t, root)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	b := brain.New(db, cfg, root, filepath.Join(root, "brain.sqlite"), logger)

	t.Cleanup(func() {
		b.Jobs.StopAll()
		b.Jobs.Wait()
	})

	var places []string

	for _, ending := range []string{"", ".pdf", ".xlsx", ".csv", ".ics", ".txt", ".onnx"} {
		file, closed := filepath.Join(theirs, "file"+ending), filepath.Join(theirs, "closed"+ending)

		for _, at := range []string{file, closed} {
			if err := os.WriteFile(at, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		places = append(places, filepath.Join(theirs, "missing"+ending), filepath.Join(file, "under"+ending))

		if runtime.GOOS != "windows" && os.Geteuid() != 0 {
			os.Chmod(closed, 0)
			places = append(places, closed)
		}

		for name, to := range map[string]string{"nowhere": filepath.Join(root, "nothing-here"), "round": "round" + ending, "inside": filepath.Join(root, "under", "x")} {
			if os.Symlink(to, filepath.Join(theirs, name+ending)) == nil {
				places = append(places, filepath.Join(theirs, name+ending))
			}
		}
	}

	for _, ending := range []string{".pdf", ".xlsx", ".ics", ".txt"} {
		places = append(places, filepath.Join(theirs, "folder"+ending))
	}

	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		shut := filepath.Join(theirs, "shut")
		os.Mkdir(shut, 0o700)
		os.Chmod(shut, 0)
		t.Cleanup(func() { os.Chmod(shut, 0o700) })

		places = append(places, shut, filepath.Join(shut, "x.pdf"), filepath.Join(shut, "x.xlsx"), filepath.Join(shut, "x.csv"), filepath.Join(shut, "x.ics"))
	}

	served := New(b, logger).Handler()
	addresses := bodyFields(t, placeFields)
	part := regexp.MustCompile(`\{[^{}]*\}`)
	asked, refused := 0, 0
	seen := map[string]bool{}

	for pattern, names := range addresses {
		method, path, _ := strings.Cut(pattern, " ")
		path = part.ReplaceAllString(path, "1")

		for _, name := range names {
			for _, place := range places {
				// Made by the request before, perhaps: not there again.
				if strings.HasPrefix(filepath.Base(place), "missing") {
					os.RemoveAll(place)
				}

				given := map[string]any{"question": "how many", "request": "a small page", "text": "", "kind": "purchase", "name": "x", "my_name": "y",
					"values": map[string]string{"a": "b"}, "path": filepath.Join(theirs, "file.txt")}
				given[name] = place

				if strings.HasSuffix(path, "/publish") {
					given["kind"] = "document"
				}

				body, _ := json.Marshal(given)

				r := httptest.NewRequest(method, "http://127.0.0.1:8896"+path, strings.NewReader(string(body)))
				r.RemoteAddr = "127.0.0.1:5555"
				r.Header.Set(DeskHeader, testDeskKey)
				r.Header.Set("Content-Type", "application/json")

				w := httptest.NewRecorder()
				served.ServeHTTP(w, r)

				asked++

				if w.Code == http.StatusForbidden || w.Code == http.StatusUnauthorized {
					refused++
				}

				var said any

				json.Unmarshal(w.Body.Bytes(), &said)

				for _, text := range textsIn(said) {
					// What was given, said back, is not the system's; and a
					// brain that was moved says where it was.
					rest := strings.ReplaceAll(text, place, "")
					fault := ""

					switch {
					case strings.Contains(rest, root) && w.Code != http.StatusOK:
						fault = "names the brain's folder"
					case systemWords.MatchString(text):
						fault = "says it in the system's words"
					}

					if key := pattern + name + systemWords.FindString(text) + fault; fault != "" && !seen[key] {
						seen[key] = true

						t.Errorf("%s, %s %q (%d) %s: %q", pattern, name, strings.TrimPrefix(place, theirs), w.Code, fault, cut(text))
					}
				}
			}
		}
	}

	if len(addresses) < 15 || asked < 500 || refused > asked/3 {
		t.Errorf("%d addresses, %d requests, %d refused for who asked: the sweep no longer finds them", len(addresses), asked, refused)
	}

	t.Logf("%d addresses, %d requests, %d refused for who asked", len(addresses), asked, refused)
}

// textsIn is every text in an answer.
func textsIn(value any) []string {
	var out []string

	switch v := value.(type) {
	case string:
		out = append(out, v)
	case []any:
		for _, one := range v {
			out = append(out, textsIn(one)...)
		}
	case map[string]any:
		for _, one := range v {
			out = append(out, textsIn(one)...)
		}
	}

	return out
}
