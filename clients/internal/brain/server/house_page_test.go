package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

/*
 * The house in node, on the stand-in document (review 15.12.2026):
 *
 *   - Only a way into the view reloads it. Every [data-view="devices"] was
 *     bound, the section itself among them, so every press inside the view
 *     asked again, and an answer from before a switch could land after it
 *     and show the old state.
 *   - After a switch, the state is asked for once and drawn as the house
 *     says it.
 *   - Group titles and states are words of the page's language, not
 *     Home Assistant's own ("light", "on", "unavailable").
 */
func TestTheHouseReloadsOnlyWhenOpenedAndSpeaksThePagesLanguage(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	src, err := assets.ReadFile("assets/js/house.js")
	if err != nil {
		t.Fatal(err)
	}

	os.WriteFile(filepath.Join(dir, "house.js"), src, 0o644)
	os.WriteFile(filepath.Join(dir, "run.js"), []byte(fakeDOM+`
const fs = require('fs');
const path = require('path');
const code = fs.readFileSync(path.join(process.argv[2], 'house.js'), 'utf8');
const byId = {};
const mk = (tag, id) => { const e = h(tag, { id }); byId[id] = e; return e; };
const card = h('div', { class: 'card' }, mk('p', 'devices-why'), mk('input', 'ha-url'), mk('input', 'ha-token'), mk('button', 'ha-save'), mk('button', 'ha-forget'));
const list = h('div', { class: 'card' }, mk('span', 'devices-count'), mk('div', 'devices-list'));
byId['devices-card'] = list;
const section = h('section', { class: 'view', 'data-view': 'devices' }, h('div', { class: 'view-inner' }, card, list));
const nav = h('button', { type: 'button', class: 'nav-item', 'data-view': 'devices' });
const body = h('body', {}, nav, section);
El.prototype.click = function () { fire(this, 'click', { target: this }); };
Object.defineProperty(El.prototype, 'className', { get() { return this.attrs.class || ''; }, set(v) { this.attrs.class = String(v); } });
Object.defineProperty(El.prototype, 'onclick', { get() { return this._onclick; }, set(f) { this._onclick = f; on(this, 'click', f); } });
const document = { body, activeElement: null, getElementById: (id) => byId[id] || null,
    querySelector: (s) => body.querySelector(s), querySelectorAll: (s) => body.querySelectorAll(s), createElement: (t) => h(t) };
let lamp = 'off';
let readFails = false;
const gets = [];
const posts = [];
const reply = (status, body) => ({ ok: status < 400, status, json: async () => body });
const fetch = async (url, init) => {
    if (init && init.method === 'POST') { posts.push(url + ' ' + init.body); const p = JSON.parse(init.body); if (p.state) lamp = p.state; return reply(200, {}); }
    gets.push(url);
    if (readFails) throw new Error('the house is not answering');
    return reply(200, { connected: true, url: 'http://ha.invalid', has_token: true, devices: [
        { id: 'light.desk', domain: 'light', name: 'Desk lamp', state: lamp },
        { id: 'sensor.t', domain: 'sensor', name: 'Thermometer', state: '21.5', unit: '°C' },
        { id: 'binary_sensor.door', domain: 'binary_sensor', name: 'Door', state: 'unavailable' },
        { id: 'weather.home', domain: 'weather', name: 'Weather', state: 'sunny' },
        { id: 'vacuum.x', domain: 'vacuum', name: 'Robot', state: 'docked' } ] });
};
const window = { pnT: (k, v) => k + (v ? JSON.stringify(v) : ''), pnLang: () => 'bg', addEventListener() {} };
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 8; i++) await tick(); };
(async () => {
    new Function('window', 'document', 'fetch', code)(window, document, fetch);
    await settle();
    const out = { first: gets.length };
    section.click();
    byId['devices-list'].click();
    await settle();
    out.insidePresses = gets.length;
    nav.click();
    await settle();
    out.opened = gets.length;
    out.titles = byId['devices-list'].querySelectorAll('p').map((p) => p.textContent);
    out.states = byId['devices-list'].querySelectorAll('.permit-what').map((p) => p.textContent);
    const before = gets.length;
    byId['devices-list'].querySelectorAll('button')[0].click();
    await settle();
    out.afterSet = gets.length - before;
    out.posts = posts.slice();
    out.lampState = byId['devices-list'].querySelectorAll('.permit-what')[0].textContent;
    out.lampButton = byId['devices-list'].querySelectorAll('button')[0].textContent;
    // The switch goes through, the read after it does not: the button
    // comes back, not stuck on "one moment".
    readFails = true;
    const again = byId['devices-list'].querySelectorAll('button')[0];
    again.click();
    await settle();
    out.stuck = again.disabled || again.textContent === 'house.moment';
    console.log(JSON.stringify(out));
})().catch((e) => { console.error(e); process.exit(1); });
`), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	var out struct {
		First, InsidePresses, Opened, AfterSet int
		Titles, States, Posts                  []string
		LampState, LampButton                  string
		Stuck                                  bool
	}

	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}

	if out.First != 1 {
		t.Errorf("opening the page asked %d times", out.First)
	}

	if out.InsidePresses != out.First {
		t.Errorf("presses inside the view asked again (%d → %d)", out.First, out.InsidePresses)
	}

	if out.Opened != out.InsidePresses+1 {
		t.Errorf("the menu entry did not ask once (%d → %d)", out.InsidePresses, out.Opened)
	}

	if out.AfterSet != 1 || len(out.Posts) != 1 {
		t.Errorf("a switch: %d posts, then %d reads, want 1 and 1 (%v)", len(out.Posts), out.AfterSet, out.Posts)
	}

	if out.LampState != "house.state.on" || out.LampButton != "house.turnOff" {
		t.Errorf("after turning on, the lamp says %q with %q", out.LampState, out.LampButton)
	}

	if out.Stuck {
		t.Error("a switch whose read after it failed left its button on one moment")
	}

	want := []string{"house.kind.light", "house.kind.binary_sensor", "house.kind.sensor", "house.kind.vacuum", "house.kind.other"}
	if len(out.Titles) != len(want) {
		t.Fatalf("titles %v, want %v", out.Titles, want)
	}

	for i := range want {
		if out.Titles[i] != want[i] {
			t.Errorf("titles %v, want %v", out.Titles, want)

			break
		}
	}

	wantStates := map[string]bool{"house.state.off": true, "21,5 °C": true, "house.state.unavailable": true, "house.state.sunny": true, "house.state.docked": true}
	for _, s := range out.States {
		if !wantStates[s] {
			t.Errorf("a state drawn as %q (all: %v)", s, out.States)
		}
	}
}
