package setup

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/fonts"
)

/*
 * Setup is drawn in the boards' faces (73CM), from this program, not from
 * the machine: Inter, Manrope and JetBrains Mono are on almost no computer,
 * and until 15.12.2026 every heading fell back to the system's font.
 *
 * A face is asked for by the stylesheet, as a page asks for anything of its
 * own, so the guard must let it through as it lets the stage.
 */
func TestSetupWearsTheBoardsFaces(t *testing.T) {
	server, _ := startServer(t)

	resp, err := http.Get(server.URL())
	if err != nil {
		t.Fatal(err)
	}

	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	if !strings.Contains(string(page), fonts.FaceRules()) {
		t.Error("the setup page does not carry the @font-face rules")
	}

	for _, face := range fonts.Faces {
		req, _ := http.NewRequest(http.MethodGet, strings.TrimSuffix(server.URL(), "/")+fonts.Prefix+face.File, nil)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Origin", strings.TrimSuffix(server.URL(), "/"))

		got, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}

		got.Body.Close()

		if got.StatusCode != http.StatusOK || got.Header.Get("Content-Type") != "font/woff2" {
			t.Errorf("%s: %d %q", face.File, got.StatusCode, got.Header.Get("Content-Type"))
		}
	}
}
