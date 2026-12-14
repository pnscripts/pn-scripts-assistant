// Package stage is the three.js scene the interface stands in.
//
// Its own package because two pages stand in it: the program's, and setup's,
// which is served by a different server before the brain has started. Each
// carrying a copy would put three.js into the binary twice, at seven hundred
// kilobytes a copy, for the same picture.
//
// The files are compiled in for the reason the rest of the interface is: the
// program is one file, and a page and the code that serves it are never two
// different versions.
package stage

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"net/http"
	"pn-scripts-assistant/internal/compressed"
	"strings"
)

//go:embed three.module.js stage.js
var files embed.FS

// Prefix is where both pages find the stage.
const Prefix = "/stage/"

// served is one file of the stage as it is sent: what its validator is
// made of, and the file through gzip.
type served struct {
	version string
	small   func() []byte
}

// kept is both files, worked out once: embedded files cannot change while
// the program runs.
var kept = func() map[string]served {
	out := map[string]served{}

	for _, name := range []string{"three.module.js", "stage.js"} {
		raw, err := files.ReadFile(name)
		if err != nil {
			// Impossible unless the embed directive above names a file that
			// is not there, which fails the build before it gets here.
			panic(err)
		}

		sum := sha256.Sum256(raw)
		out[name] = served{version: hex.EncodeToString(sum[:8]), small: compressed.Of(raw)}
	}

	return out
}()

// Handler serves the stage under Prefix.
//
// Revalidated on every load rather than cached, for the reason the interface
// gives: a browser told nothing caches heuristically, and the window then runs
// a script from several builds ago while the server is serving the new one.
func Handler() http.Handler {
	server := http.FileServer(http.FS(files))

	return http.StripPrefix(strings.TrimSuffix(Prefix, "/"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		file, known := kept[name]

		if !known {
			http.NotFound(w, r)

			return
		}

		w.Header().Set("Cache-Control", "no-cache")

		// three.js is 690 KB as it is and 170 KB through gzip, and it is
		// the largest thing either page asks for.
		compressed.Serve(w, r, file.version, "text/javascript; charset=utf-8", file.small, server)
	}))
}

// ThreeRevision is the three.js release compiled into this program.
const ThreeRevision = "169"

/*
 * Three is the three.js module itself, for a web game started from here.
 *
 * The same copy the interface stands in, so a game made by this program runs
 * offline on exactly the release it was written against — the one whose
 * documentation it was checked with.
 */
func Three() []byte {
	raw, _ := files.ReadFile("three.module.js")

	return raw
}
