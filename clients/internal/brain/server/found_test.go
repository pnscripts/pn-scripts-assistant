package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Putting back where the brain is, and the lines about it, are the
// window's: a program on this computer cannot do either by posting.
func TestWhereThingsAreIsTheWindowsToChange(t *testing.T) {
	ts, _, _ := newServer(t)

	for _, path := range []string{"/api/found/undo", "/api/found/seen"} {
		code, said := barePost(t, ts.URL+path, `{}`)
		if code != http.StatusForbidden || !strings.Contains(said, "not the window") {
			t.Errorf("%s from a program: %d %s", path, code, said)
		}
	}

	// From the window: nothing to undo is said, not done.
	res, err := http.Post(ts.URL+"/api/found/undo", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	if res.StatusCode != http.StatusConflict {
		t.Errorf("undo with nothing to undo: %d", res.StatusCode)
	}

	res, err = http.Get(ts.URL + "/api/found")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var got struct {
		Notices []any          `json:"notices"`
		Journal map[string]any `json:"journal"`
	}

	if err := json.NewDecoder(res.Body).Decode(&got); err != nil || got.Journal == nil {
		t.Errorf("GET /api/found: %v %+v", err, got)
	}
}
