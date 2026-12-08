package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/places"
)

/*
 * The Documents screen's routes (interface 2.0, step 2): the list, a
 * document's text, the search, pause, read again, adding documents and
 * recognising a scan. A document's words are the window's only: another
 * program on this computer reads none of them and changes nothing.
 */

func addDocuments(t *testing.T, base string, files map[string]string) (int, map[string]any) {
	t.Helper()

	var body bytes.Buffer

	form := multipart.NewWriter(&body)

	for name, text := range files {
		part, _ := form.CreateFormFile("file", name)
		_, _ = part.Write([]byte(text))
	}

	_ = form.Close()

	res, err := http.Post(base+"/api/documents/add", form.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)

	return res.StatusCode, out
}

func TestTheDocumentsScreenRoutes(t *testing.T) {
	ts, _, b := newServer(t)

	status, out := addDocuments(t, ts.URL, map[string]string{
		"Договор за наем.txt": "Наемателят дава едномесечно писмено предизвестие, преди да напусне жилището.",
		"program.exe":         "MZ",
	})
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, out)
	}

	added, _ := out["added"].([]any)
	refused, _ := out["refused"].([]any)

	if len(added) != 1 || len(refused) != 1 {
		t.Fatalf("%v", out)
	}

	path := filepath.Join(places.Knowledge(b.Root), "Договор за наем.txt")

	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}

	// Read in the background: shown once it is.
	var list brain.DocumentsView

	deadline := time.Now().Add(10 * time.Second)

	for {
		windowGet(t, ts.URL+"/api/documents", &list)

		if len(list.Documents) == 1 && list.Documents[0].State == brain.DocReady {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("not read: %+v", list)
		}

		time.Sleep(50 * time.Millisecond)
	}

	var text struct {
		Name     string `json:"name"`
		Passages []struct {
			N    int    `json:"n"`
			Page int    `json:"page"`
			Text string `json:"text"`
		} `json:"passages"`
	}

	windowGet(t, ts.URL+"/api/documents/text?path="+url.QueryEscape(path), &text)

	if text.Name != "Договор за наем.txt" || len(text.Passages) != 1 || text.Passages[0].N != 1 ||
		!strings.Contains(text.Passages[0].Text, "предизвестие") {
		t.Fatalf("%+v", text)
	}

	var found struct {
		Hits    []brain.DocumentHit `json:"hits"`
		Meaning bool                `json:"meaning"`
	}

	windowGet(t, ts.URL+"/api/documents/search?q="+url.QueryEscape("предизвестие"), &found)

	if len(found.Hits) != 1 || found.Hits[0].Path != path || found.Meaning {
		t.Fatalf("%+v", found)
	}

	res, _ := http.Post(ts.URL+"/api/documents/pause", "application/json", strings.NewReader(`{"paused":true}`))
	res.Body.Close()

	if res.StatusCode != http.StatusOK || !b.Settings().PauseReading {
		t.Fatalf("pause: %d", res.StatusCode)
	}

	res, _ = http.Post(ts.URL+"/api/documents/again", "application/json", strings.NewReader(`{}`))
	res.Body.Close()

	if res.StatusCode != http.StatusOK || b.Settings().PauseReading {
		t.Fatalf("again: %d", res.StatusCode)
	}

	// Not a scan in the index: refused, said.
	res, _ = http.Post(ts.URL+"/api/documents/recognise", "application/json",
		strings.NewReader(`{"path":"/nowhere/scan.pdf"}`))
	res.Body.Close()

	if res.StatusCode != http.StatusNotFound {
		t.Errorf("recognising a file that is not in the index: %d", res.StatusCode)
	}
}

// Another program on this computer reads no document and changes nothing:
// every route is the window's.
func TestTheDocumentsAreTheWindowsOnly(t *testing.T) {
	ts, _, b := newServer(t)

	for _, path := range []string{"/api/documents", "/api/documents/text?path=%2Fx", "/api/documents/search?q=x"} {
		res, err := bare.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}

		res.Body.Close()

		if res.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s by another program: %d", path, res.StatusCode)
		}
	}

	for _, path := range []string{"/api/documents/pause", "/api/documents/again", "/api/documents/recognise", "/api/documents/add"} {
		status, body := barePost(t, ts.URL+path, `{"paused":true}`)
		if status != http.StatusForbidden || !strings.Contains(body, "not the window") {
			t.Errorf("POST %s by another program: %d %s", path, status, body)
		}
	}

	if b.Settings().PauseReading {
		t.Error("another program paused the reading")
	}
}

// A device paired with limited rights reads and changes none of it: the
// documents are what it learns from, like /api/places (review, 06.12.2026).
func TestALimitedDeviceHasNoDocuments(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Limited)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")

	carry := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	for _, c := range []struct{ method, path string }{
		{"GET", "/api/documents"}, {"GET", "/api/documents/text?path=%2Fx"}, {"GET", "/api/documents/search?q=x"},
		{"POST", "/api/documents/pause"}, {"POST", "/api/documents/add"}, {"POST", "/api/documents/again"},
		{"POST", "/api/documents/recognise"},
	} {
		*got = false

		w := ask(s, c.method, c.path, "192.168.1.9:4000", carry)

		if w.Code != http.StatusForbidden || *got {
			t.Errorf("a limited device: %s %s gave %d (reached %v)", c.method, c.path, w.Code, *got)
		}
	}
}
