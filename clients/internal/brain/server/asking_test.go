package server

import (
	"net/http"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
)

/*
 * Asking by default (1.6.0, ADR 0009) on the page: a new brain says it asks
 * about the new, „Само за важното“ can be chosen, the notice an upgrade owes
 * is said and ended, and how much it asks is the window's own to change: a
 * program on this computer that could post it would let itself act freely.
 */
func TestThePermissionsPageSaysANewBrainAsks(t *testing.T) {
	ts, _, b := newServer(t)

	var page struct {
		Freedom       string `json:"freedom"`
		AskingChanged bool   `json:"asking_changed"`
		Everything    bool   `json:"everything_allowed"`
	}

	getJSON(t, ts.URL+"/api/permissions", &page)

	if page.Freedom != "granted" || page.Everything || page.AskingChanged {
		t.Errorf("a new brain's page: %+v", page)
	}

	send(t, ts.URL+"/api/permissions/freedom", `{"level":"important"}`)

	getJSON(t, ts.URL+"/api/permissions", &page)

	if page.Freedom != "important" {
		t.Errorf("„Само за важното“ was not kept: %+v", page)
	}

	// The notice an upgrade owes: said, then ended by its person.
	if _, err := b.ChangeConfig(func(cfg *config.Config) { cfg.AskingChanged = true }); err != nil {
		t.Fatal(err)
	}

	getJSON(t, ts.URL+"/api/permissions", &page)

	if !page.AskingChanged {
		t.Error("the notice is not said")
	}

	send(t, ts.URL+"/api/permissions/asking-notice", `{}`)

	getJSON(t, ts.URL+"/api/permissions", &page)

	if page.AskingChanged || page.Freedom != "important" {
		t.Errorf("after the notice was seen: %+v", page)
	}
}

func TestHowMuchItAsksIsTheWindowsOwn(t *testing.T) {
	ts, _, b := newServer(t)

	if !listed(fromTheWindowOnly, "/api/permissions/") {
		t.Error("/api/permissions/ is not the window's own")
	}

	for _, path := range []string{"/api/protection"} {
		if !listed(fromTheWindowOnly, path) {
			t.Errorf("%s is not the window's own", path)
		}
	}

	for _, call := range [][2]string{
		// Protection decides which files ask: switching a rule off widens
		// what runs with nobody asked (review of ADR 0009).
		{"/api/protection", `{"off":["ssh"]}`},
		{"/api/permissions/freedom", `{"level":"everything"}`},
		{"/api/permissions/decide", `{"tool":"send_email","answer":"allow","why":"x"}`},
		{"/api/permissions/asking-notice", `{}`},
	} {
		status, said := barePost(t, ts.URL+call[0], call[1])

		if status != http.StatusForbidden || !strings.Contains(said, `"not the window"`) {
			t.Errorf("%s without the window's key: %d %s", call[0], status, said)
		}
	}

	if f := b.Freedom(); f != "granted" {
		t.Errorf("a program that is not the window changed it to %q", f)
	}

}
