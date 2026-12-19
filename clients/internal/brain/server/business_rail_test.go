package server

import (
	"strings"
	"testing"
)

/*
 * The number beside "Business" on the rail is what waits for the person
 * at this computer: the requests of other people in the office. It comes
 * with the status every page reads (shell.js draws it, so it is there
 * before the Business page was ever opened), and never counts this
 * computer's own calls that wait for somebody else.
 */
func TestTheRailCountsWhatOfTheOfficeWaitsForThisPerson(t *testing.T) {
	got := runPageScript(t, `
const fs = require('fs');
const path = require('path');
const dir = process.argv[2];
const code = fs.readFileSync(path.join(dir, 'shell.js'), 'utf8');

const ids = {};
const x = (tag, attrs, ...kids) => { const e = h(tag, attrs, ...kids); if (attrs && attrs.id) ids[attrs.id] = e; return e; };
const badge = x('span', { class: 'nav-count', id: 'nav-business' });
badge.hidden = true;
badge.textContent = '0';
const nav = x('nav', { class: 'nav', id: 'nav' }, x('button', { class: 'nav-item', 'data-view': 'business' }, badge));
const shell = x('div', { class: 'shell' }, nav);
const body = h('body', {}, shell);
const document = { body, getElementById: (id) => ids[id] || null, querySelector: (s) => body.querySelector(s),
    querySelectorAll: (s) => body.querySelectorAll(s), addEventListener() {}, activeElement: null };
const heard = {};
const window = { matchMedia, localStorage, addEventListener: (type, fn) => { (heard[type] = heard[type] || []).push(fn); }, dispatchEvent() {},
    pnT: (k) => k, pnLang: () => 'en' };
new Function('window', 'document', 'MutationObserver', code)(window, document, undefined);

const status = (detail) => { for (const fn of heard['pn-status'] || []) fn({ detail }); return badge.hidden ? 'hidden' : String(badge.textContent); };
const out = {};
out.none = status({ memory: {} });
out.own = status({ office: { waiting_for_others: 3, waiting_for_me: 0 } });
out.forMe = status({ office: { waiting_for_others: 3, waiting_for_me: 2 } });
out.many = status({ office: { waiting_for_others: 0, waiting_for_me: 120 } });
out.left = status({ memory: {} });
out.unread = status(null);
window.pnCountOffice(1);
out.recounted = badge.hidden ? 'hidden' : String(badge.textContent);
process.stdout.write(JSON.stringify(out));
`)

	want := map[string]string{
		"none": `"hidden"`, "own": `"hidden"`, "forMe": `"2"`, "many": `"99+"`, "left": `"hidden"`, "unread": `"hidden"`, "recounted": `"1"`,
	}

	for key, w := range want {
		if string(got[key]) != w {
			t.Errorf("%s: the rail says %s, want %s", key, got[key], w)
		}
	}

	// The markup has the place for it, and the page recounts where it
	// draws the list.
	if page := readAsset(t, "index.html"); !strings.Contains(page, `<span class="nav-count" id="nav-business" hidden>0</span>`) {
		t.Error("the Business entry of the rail has no place for its count")
	}

	if script := readAsset(t, "js/business.js"); !strings.Contains(script, "window.pnCountOffice(forMeNow())") {
		t.Error("the Business page does not count again where it draws the list")
	}
}
