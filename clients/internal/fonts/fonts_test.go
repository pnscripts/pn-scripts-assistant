package fonts

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

/*
 * Every face arrives as a web font, from the address the pages name.
 *
 * A face that does not load is not an error a person sees: the page falls
 * back to the system's font and simply stops looking like its boards
 * (73CM), which is how the program looked until 15.12.2026.
 */
func TestEveryFaceIsServedAsAWebFont(t *testing.T) {
	handler := Handler()

	for _, face := range Faces {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, Prefix+face.File, nil))

		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d", face.File, w.Code)
		}

		if kind := w.Header().Get("Content-Type"); kind != "font/woff2" {
			t.Errorf("%s came as %q", face.File, kind)
		}

		if !bytes.HasPrefix(w.Body.Bytes(), []byte("wOF2")) {
			t.Errorf("%s is not a WOFF2 file", face.File)
		}

		if w.Header().Get("ETag") == "" || w.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s is not revalidated, so an old copy could outlive an update", face.File)
		}
	}
}

// The three families the boards are drawn in, each with its licence.
func TestTheFacesAreTheBoardsAndEachCarriesItsLicence(t *testing.T) {
	want := map[string]bool{"Inter": false, "Manrope": false, "JetBrains Mono": false}

	for _, face := range Faces {
		if _, ok := want[face.Family]; !ok {
			t.Errorf("unexpected family %q", face.Family)
		}

		want[face.Family] = true

		licence, err := files.ReadFile(face.Licence)
		if err != nil {
			t.Fatalf("%s: no licence: %v", face.Family, err)
		}

		text := string(licence)
		if !strings.Contains(text, "SIL OPEN FONT LICENSE Version 1.1") || !strings.Contains(text, face.Copyright) {
			t.Errorf("%s: %s is not its OFL 1.1 licence", face.Family, face.Licence)
		}

		w := httptest.NewRecorder()
		Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, Prefix+face.Licence, nil))

		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "text/plain") {
			t.Errorf("%s: the licence is not served beside the font (%d %q)", face.Family, w.Code, w.Header().Get("Content-Type"))
		}
	}

	for family, seen := range want {
		if !seen {
			t.Errorf("%s is missing", family)
		}
	}
}

// Every embedded file is a face or a licence of one, and the notices name each.
func TestEveryFileIsAccountedFor(t *testing.T) {
	known := map[string]bool{}

	for _, face := range Faces {
		known[face.File] = true
		known[face.Licence] = true
	}

	entries, err := files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range entries {
		if !known[e.Name()] {
			t.Errorf("%s is embedded but is no face's", e.Name())
		}
	}

	notices, err := os.ReadFile(filepath.Join("..", "..", "..", "THIRD-PARTY-NOTICES.md"))
	if err != nil {
		t.Fatal(err)
	}

	for _, face := range Faces {
		if !strings.Contains(string(notices), "clients/internal/fonts/"+face.File) {
			t.Errorf("THIRD-PARTY-NOTICES.md does not name %s", face.File)
		}
	}
}

// Nothing else is reachable: not the Go source, not a path that climbs out.
func TestTheFontsServeNothingElse(t *testing.T) {
	for _, path := range []string{Prefix + "fonts.go", Prefix, Prefix + "../fonts.go", Prefix + "x/inter.woff2"} {
		w := httptest.NewRecorder()
		Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

		if w.Code == http.StatusOK {
			t.Errorf("%s was served", path)
		}
	}
}

/*
 * FaceRules is the @font-face block both pages carry: every face once, by
 * its family, its weight range and its address.
 */
func TestTheRulesNameEveryFace(t *testing.T) {
	rules := FaceRules()

	for _, face := range Faces {
		block := regexp.MustCompile(`@font-face\s*\{[^}]*font-family:\s*"` + regexp.QuoteMeta(face.Family) + `"[^}]*\}`).FindString(rules)
		if block == "" {
			t.Errorf("no @font-face for %s", face.Family)

			continue
		}

		if !strings.Contains(block, `url("`+Prefix+face.File+`") format("woff2")`) || !strings.Contains(block, "font-weight: "+face.Weights) {
			t.Errorf("%s: %s", face.Family, block)
		}

		if !strings.Contains(block, "font-display: swap") {
			t.Errorf("%s: text waits for the font instead of showing at once", face.Family)
		}
	}
}
