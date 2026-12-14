package stage

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

/*
 * Both files arrive as scripts a module may import.
 *
 * A browser refuses to run a module served under any other type, and refuses
 * silently as far as the page is concerned: the stage never starts and every
 * panel stays flat, which looks exactly like a machine without WebGL.
 */
func TestTheStageIsServedAsScripts(t *testing.T) {
	handler := Handler()

	for _, name := range []string{"stage.js", "three.module.js"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, Prefix+name, nil))

		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d", name, w.Code)
		}

		if kind := w.Header().Get("Content-Type"); !strings.Contains(kind, "javascript") {
			t.Errorf("%s came as %q, which a module import refuses", name, kind)
		}

		if w.Header().Get("ETag") == "" || w.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s is not revalidated, so an old copy could outlive an update", name)
		}
	}
}

// Nothing else is reachable through it: not the Go source beside the scripts,
// and not a path that climbs out.
func TestTheStageServesNothingElse(t *testing.T) {
	handler := Handler()

	for _, path := range []string{Prefix + "stage.go", Prefix, Prefix + "../stage.js", Prefix + "x/stage.js"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

		if w.Code == http.StatusOK {
			t.Errorf("%s was served", path)
		}
	}
}

// The scene imports three.js from beside itself, which is the same address the
// program's import map gives the core — so the page loads one copy, not two.
func TestTheStageImportsTheThreeBesideIt(t *testing.T) {
	raw, err := files.ReadFile("stage.js")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(raw), "from './three.module.js'") {
		t.Error("stage.js no longer imports ./three.module.js")
	}
}

// The revision written down is the one compiled in.
func TestTheRevisionIsTheOneCompiledIn(t *testing.T) {
	if !strings.Contains(string(Three()[:400]), `const t="`+ThreeRevision+`"`) {
		t.Errorf("three.js is not r%s", ThreeRevision)
	}
}

/*
 * three.js is the largest thing either page asks for, and it is text: a
 * browser that says it reads gzip is sent a quarter of it. One that does
 * not is sent the file, and neither answer passes for the other.
 */
func TestTheStageIsSentCompressedToThoseWhoReadIt(t *testing.T) {
	ask := func(name string, headers ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, Prefix+name, nil)

		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}

		w := httptest.NewRecorder()
		Handler().ServeHTTP(w, r)

		return w
	}

	for _, name := range []string{"three.module.js", "stage.js"} {
		plain := ask(name)
		small := ask(name, "Accept-Encoding", "gzip, deflate")

		if plain.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s asked for plainly came compressed", name)
		}

		if small.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("%s was not sent through gzip to a browser that reads it", name)
		}

		if small.Body.Len()*2 > plain.Body.Len() {
			t.Errorf("%s: %d bytes compressed of %d", name, small.Body.Len(), plain.Body.Len())
		}

		zr, err := gzip.NewReader(small.Body)
		if err != nil {
			t.Fatal(err)
		}

		if back, _ := io.ReadAll(zr); !bytes.Equal(back, plain.Body.Bytes()) {
			t.Errorf("%s compressed does not read back as the file", name)
		}

		for _, w := range []*httptest.ResponseRecorder{plain, small} {
			if w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("Vary") != "Accept-Encoding" ||
				!strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
				t.Errorf("%s: Cache-Control %q, Vary %q, Content-Type %q", name,
					w.Header().Get("Cache-Control"), w.Header().Get("Vary"), w.Header().Get("Content-Type"))
			}
		}

		if plain.Header().Get("ETag") == small.Header().Get("ETag") {
			t.Errorf("%s: the two answers share the validator %s", name, plain.Header().Get("ETag"))
		}

		// Kept and unchanged: not sent again. Kept in the other form: sent.
		if again := ask(name, "Accept-Encoding", "gzip", "If-None-Match", small.Header().Get("ETag")); again.Code != http.StatusNotModified {
			t.Errorf("%s kept compressed and asked for again: %d", name, again.Code)
		}

		if other := ask(name, "Accept-Encoding", "gzip", "If-None-Match", plain.Header().Get("ETag")); other.Code != http.StatusOK {
			t.Errorf("%s kept plain and asked for with gzip: %d", name, other.Code)
		}
	}
}
