package server

import (
	"strings"
	"testing"
)

/*
 * The window asks for its greeting in the language it is drawn in (review
 * 15.12.2026), and the page says which: a Bulgarian page on an English or
 * unset install was greeted in English.
 */
func TestTheGreetingIsAskedForInThePagesLanguage(t *testing.T) {
	ts, _, b := newServer(t)
	b.Cfg.Language = "en"

	var got struct {
		Text string `json:"text"`
	}

	getJSON(t, ts.URL+"/api/greeting?lang=bg", &got)

	if !strings.Contains(got.Text, "Още не знам нищо") {
		t.Errorf("asked in Bulgarian: %q", got.Text)
	}

	script := readAsset(t, "js/console.js")
	if !strings.Contains(script, "api.get('/api/greeting?lang=' + encodeURIComponent(window.pnLang ? window.pnLang() : ''))") {
		t.Error("the page does not say its language when it asks for the greeting")
	}
}
