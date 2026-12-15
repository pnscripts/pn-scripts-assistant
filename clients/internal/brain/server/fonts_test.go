package server

import (
	"net/http"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/fonts"
)

// The program is drawn in the boards' faces, compiled in (see package fonts):
// its stylesheet names each one and its own address serves them.
func TestTheProgramWearsTheBoardsFaces(t *testing.T) {
	css, err := assets.ReadFile("assets/css/console.css")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(css), fonts.FaceRules()) {
		t.Error("console.css does not carry fonts.FaceRules() as it is")
	}

	srv, _, _ := newServer(t)

	for _, face := range fonts.Faces {
		resp, err := http.Get(srv.URL + fonts.Prefix + face.File)
		if err != nil {
			t.Fatal(err)
		}

		resp.Body.Close()

		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "font/woff2" {
			t.Errorf("%s: %d %q", face.File, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
}
