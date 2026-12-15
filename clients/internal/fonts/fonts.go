// Package fonts is the three typefaces the interface is drawn in: Inter for
// text, Manrope for headings, JetBrains Mono for figures and code, as the
// Interface 2.0 boards (73CM) draw them.
//
// Compiled in, as the rest of the interface is, because a page that asks the
// web for its fonts shows nothing of them offline and tells a font service
// every time it is opened. Its own package because two pages use them: the
// program's and setup's, which another server serves before the brain starts.
//
// Each file is the family's variable font from the Google Fonts repository
// (github.com/google/fonts, ofl/inter, ofl/manrope, ofl/jetbrainsmono, as of
// 15.12.2026), cut by scripts/build-fonts.py to the weights the pages use and
// to Latin and Cyrillic, and kept as WOFF2. Manrope is cut without its
// Bulgarian letter forms (locl): on a page in Bulgarian they replaced the
// common Cyrillic в, г, д… the boards are drawn with. Every family is under the SIL Open
// Font License 1.1, which travels with it here (OFL-*.txt, served beside the
// fonts) and is named in THIRD-PARTY-NOTICES.md.
package fonts

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
)

//go:embed *.woff2 OFL-*.txt
var files embed.FS

// Prefix is where both pages find the fonts.
const Prefix = "/fonts/"

// Face is one family as the pages ask for it.
type Face struct {
	Family    string
	File      string
	Weights   string // the CSS font-weight range the file covers
	Licence   string
	Copyright string // the licence's first line names it
}

// Faces is every family compiled in.
var Faces = []Face{
	{Family: "Inter", File: "inter.woff2", Weights: "300 800", Licence: "OFL-inter.txt", Copyright: "Copyright 2020 The Inter Project Authors"},
	{Family: "Manrope", File: "manrope.woff2", Weights: "500 800", Licence: "OFL-manrope.txt", Copyright: "Copyright 2018 The Manrope Project Authors"},
	{Family: "JetBrains Mono", File: "jetbrains-mono.woff2", Weights: "400 700", Licence: "OFL-jetbrains-mono.txt", Copyright: "Copyright 2020 The JetBrains Mono Project Authors"},
}

// FaceRules is the @font-face block a page carries for every face.
//
// font-display: swap shows the text at once in the system's font and
// redraws it when the face arrives, which from this program's own address
// is a few milliseconds.
func FaceRules() string {
	var b strings.Builder

	for _, f := range Faces {
		fmt.Fprintf(&b, "@font-face { font-family: %q; src: url(\"%s%s\") format(\"woff2\"); font-weight: %s; font-style: normal; font-display: swap; }\n",
			f.Family, Prefix, f.File, f.Weights)
	}

	return b.String()
}

// served is one file as it is sent.
type served struct {
	raw     []byte
	version string
	kind    string
}

var kept = func() map[string]served {
	out := map[string]served{}

	for _, f := range Faces {
		for name, kind := range map[string]string{f.File: "font/woff2", f.Licence: "text/plain; charset=utf-8"} {
			raw, err := files.ReadFile(name)
			if err != nil {
				// Impossible unless a face names a file the embed directive
				// does not carry, which the tests catch.
				panic(err)
			}

			sum := sha256.Sum256(raw)
			out[name] = served{raw: raw, version: `"` + hex.EncodeToString(sum[:8]) + `"`, kind: kind}
		}
	}

	return out
}()

// Handler serves the fonts and their licences under Prefix.
//
// Revalidated on every load, as the stage is: a browser told nothing caches
// heuristically, and an update would keep the old face.
func Handler() http.Handler {
	return http.StripPrefix(strings.TrimSuffix(Prefix, "/"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, known := kept[strings.TrimPrefix(r.URL.Path, "/")]
		if !known {
			http.NotFound(w, r)

			return
		}

		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", file.version)
		w.Header().Set("Content-Type", file.kind)

		if match := r.Header.Get("If-None-Match"); match == file.version {
			w.WriteHeader(http.StatusNotModified)

			return
		}

		_, _ = w.Write(file.raw)
	}))
}
