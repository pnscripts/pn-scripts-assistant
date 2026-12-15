package server

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/desktop"
)

// The program's pages wear its icon (owner 15.12.2026, „Орбита“).
func TestThePagesWearTheIcon(t *testing.T) {
	ts, _, _ := newServer(t)

	resp, err := http.Get(ts.URL + "/favicon.svg")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/svg+xml" || !strings.HasPrefix(string(body), "<svg") {
		t.Fatalf("the icon came back %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	// The same picture as the setup window's and the menu's small master.
	if string(body) != string(desktop.Favicon()) {
		t.Error("the pages' icon is not the program's")
	}

	for _, name := range []string{"index.html", "agreement.html"} {
		page, err := assets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(string(page), `<link rel="icon" type="image/svg+xml" href="/favicon.svg">`) {
			t.Errorf("%s does not name its icon", name)
		}
	}
}
