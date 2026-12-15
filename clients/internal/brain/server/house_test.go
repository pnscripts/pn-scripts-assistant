package server

import (
	"strings"
	"testing"
)

/*
 * The house had no script from 13.09.2026 (24b49f3) to the audit of
 * 15.12.2026: its card said "Looking…" for ever and Connect did nothing.
 * The page loads js/house.js, the script reads and posts the house's own
 * routes, and every reason the server gives has a key with words in both
 * languages.
 */
func TestTheHouseHasItsScriptAndSaysWhyInBothLanguages(t *testing.T) {
	page := readAsset(t, "index.html")
	if !strings.Contains(page, `<script src="/js/house.js"></script>`) {
		t.Fatal("the page does not load the house's script")
	}

	script := readAsset(t, "js/house.js")
	for _, want := range []string{"'/api/devices'", "'/api/devices/connect'", "'/api/devices/set'",
		"'devices-why'", "'ha-save'", "'ha-forget'", "pn-language"} {
		if !strings.Contains(script, want) {
			t.Errorf("house.js does not use %s", want)
		}
	}

	words := readAsset(t, "js/i18n.js")

	// One thing is one thing (review 15.12.2026, "1 things").
	if !strings.Contains(script, "T(n === 1 ? 'house.connectedOne' : 'house.connected', { n })") {
		t.Error("house.js says one thing in the plural")
	}

	ts, _, _ := newServer(t)

	var got struct {
		WhyKey string `json:"why_key"`
	}

	getJSON(t, ts.URL+"/api/devices", &got)
	if got.WhyKey != "house.notSet" {
		t.Errorf("a brand new brain's reason key is %q", got.WhyKey)
	}

	send(t, ts.URL+"/api/devices/connect", `{"url":"http://homeassistant.local:8123"}`)
	getJSON(t, ts.URL+"/api/devices", &got)
	if got.WhyKey != "house.noToken" {
		t.Errorf("an address alone gives the key %q", got.WhyKey)
	}

	for _, key := range []string{"house.notSet", "house.noAddress", "house.noToken", "house.unreachable",
		"house.connected", "house.title", "house.connect", "house.save", "house.disconnect",
		"house.connectedOne", "house.turnOn", "house.turnOff", "house.readingOnly", "house.tokenSet", "house.tokenWanted", "house.connectedTitle"} {
		if !strings.Contains(words, "'"+key+"': ['") {
			t.Errorf("%q has no words in i18n.js", key)
		}
	}
}
