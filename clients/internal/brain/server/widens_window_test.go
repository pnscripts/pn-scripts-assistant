package server

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/org"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/brain/rules"
	"pn-scripts-assistant/internal/brain/team"
)

/*
 * Switching something back on is the window's own (the owner's rule of
 * 07.12.2026, „Само от прозореца“; ADR 0009, decision 11).
 *
 * Decision 10 kept the settings that say how much is asked. These are the
 * switches beside them: a tool or a part of the machine switched off, the
 * daily look for a new version, a specialist suspended, a skill switched
 * off, a rule that stops or asks. Each off is a person's "less"; before
 * this, any program on this computer, and a device paired with every
 * right, could put each back on with one post. Now both narrow only.
 */

// who is one caller a test asks as.
type who struct {
	name string
	from string
	set  func(*http.Request)
}

// narrowers are the two callers that may only narrow: a program on this
// computer without the window's key, and a device paired with every right.
func narrowers(t *testing.T, s *Server) []who {
	t.Helper()

	return []who{
		{"a program here without the key", here, nil},
		{"a device with every right", elsewhere, deviceWithEveryRight(t, s)},
	}
}

// refusalSaid is what a refused post said.
func refusalSaid(body []byte) map[string]string {
	var said map[string]string
	json.Unmarshal(body, &said)

	return said
}

func isOff(s *Server, id string) bool {
	for _, each := range s.brain.Settings().TurnedOff {
		if strings.EqualFold(strings.TrimSpace(each), id) {
			return true
		}
	}

	return false
}

func TestWhatIsSwitchedOffIsSwitchedBackOnInTheWindowOnly(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	off := func(c who, id string, off bool) (int, []byte) {
		w := askWith(s, "POST", "/api/environment/off", c.from, `{"id":"`+id+`","off":`+strconv.FormatBool(off)+`}`, c.set)

		return w.Code, w.Body.Bytes()
	}

	window := who{"the window", here, windowKey}

	for _, c := range narrowers(t, s) {
		// Off is taken from both: it narrows.
		if code, body := off(c, "tool:write_file", true); code != http.StatusOK || !isOff(s, "tool:write_file") {
			t.Fatalf("%s could not switch a tool off: %d %s", c.name, code, body)
		}

		// Off again, and on for what is on already, change nothing.
		if code, body := off(c, "tool:write_file", true); code != http.StatusOK || !isOff(s, "tool:write_file") {
			t.Errorf("%s, off while off: %d %s", c.name, code, body)
		}

		if code, body := off(c, "tool:read_file", false); code != http.StatusOK || isOff(s, "tool:read_file") {
			t.Errorf("%s, on while on: %d %s", c.name, code, body)
		}

		// Back on is the window's, however the name is spelled.
		for _, id := range []string{"tool:write_file", "TOOL:Write_File", " tool:write_file "} {
			if code, body := off(c, id, false); !refusedAsWidening(code, body) || !isOff(s, "tool:write_file") {
				t.Errorf("%s switched %q back on: %d %s (off now: %v)", c.name, id, code, body, s.brain.Settings().TurnedOff)
			}
		}

		if code, body := off(window, "tool:write_file", false); code != http.StatusOK || isOff(s, "tool:write_file") {
			t.Fatalf("the window could not switch it back on: %d %s", code, body)
		}
	}
}

func TestTheDailyLookForAVersionIsSwitchedOnInTheWindowOnly(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	notice := func(c who, on bool) (int, []byte) {
		w := askWith(s, "POST", "/api/upkeep/notice", c.from, `{"on":`+strconv.FormatBool(on)+`}`, c.set)

		return w.Code, w.Body.Bytes()
	}

	window := who{"the window", here, windowKey}

	for _, c := range narrowers(t, s) {
		if code, body := notice(window, true); code != http.StatusOK || !s.brain.Settings().UpdateNotice {
			t.Fatalf("the window could not switch it on: %d %s", code, body)
		}

		// On while on changes nothing; off narrows.
		if code, body := notice(c, true); code != http.StatusOK {
			t.Errorf("%s, on while on: %d %s", c.name, code, body)
		}

		if code, body := notice(c, false); code != http.StatusOK || s.brain.Settings().UpdateNotice {
			t.Errorf("%s could not switch it off: %d %s", c.name, code, body)
		}

		// It asks a public server once a day, nobody asked: on is the window's.
		if code, body := notice(c, true); !refusedAsWidening(code, body) || s.brain.Settings().UpdateNotice {
			t.Errorf("%s switched the daily look on: %d %s", c.name, code, body)
		}
	}
}

func TestASuspendedSpecialistIsPutBackToWorkInTheWindowOnly(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	var name string

	for _, a := range team.Roster(s.brain.Root) {
		if _, shipped := team.Find(team.BuiltIn(), a.Name); shipped && a.Working() {
			name = a.Name

			break
		}
	}

	if name == "" {
		t.Skip("no built-in specialist on the roster")
	}

	working := func() bool {
		team.Forget()

		a, found := team.Find(team.Roster(s.brain.Root), name)

		return found && a.Working()
	}

	state := func(c who, to string) (int, []byte) {
		w := askWith(s, "POST", "/api/organisation/agents/"+name+"/state", c.from, `{"state":"`+to+`"}`, c.set)

		return w.Code, w.Body.Bytes()
	}

	window := who{"the window", here, windowKey}

	for _, c := range narrowers(t, s) {
		// Active while working changes nothing; suspending narrows.
		if code, body := state(c, "active"); code != http.StatusOK || !working() {
			t.Errorf("%s, active while working: %d %s", c.name, code, body)
		}

		if code, body := state(c, "suspended"); code != http.StatusOK || working() {
			t.Fatalf("%s could not suspend %s: %d %s", c.name, name, code, body)
		}

		// Suspended to retired is still not working: taken.
		if code, body := state(c, "retired"); code != http.StatusOK || working() {
			t.Errorf("%s could not retire %s: %d %s", c.name, name, code, body)
		}

		// Back to work, by its state or by putting a built-in one back to
		// what it shipped as, is the window's.
		if code, body := state(c, "active"); !refusedAsWidening(code, body) || working() {
			t.Errorf("%s put %s back to work: %d %s", c.name, name, code, body)
		}

		for _, call := range [][2]string{
			{"POST", "/api/team/" + name + "/reset"},
			{"DELETE", "/api/organisation/agents/" + name},
		} {
			w := askWith(s, call[0], call[1], c.from, "", c.set)

			if !refusedAsWidening(w.Code, w.Body.Bytes()) || working() {
				t.Errorf("%s put %s back to work with %s %s: %d %s", c.name, name, call[0], call[1], w.Code, w.Body.String())
			}
		}

		if code, body := state(window, "active"); code != http.StatusOK || !working() {
			t.Fatalf("the window could not put %s back to work: %d %s", name, code, body)
		}
	}
}

func TestASkillSwitchedOffIsSwitchedOnInTheWindowOnly(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	var name string

	list, _ := s.brain.SkillCatalogue()
	for _, e := range list {
		if e.On {
			name = e.Name

			break
		}
	}

	if name == "" {
		t.Fatal("no skill is on in a new brain, so switching one back on is not tested")
	}

	on := func() bool {
		list, _ := s.brain.SkillCatalogue()
		for _, e := range list {
			if e.Name == name {
				return e.On
			}
		}

		return false
	}

	set := func(c who, to bool) (int, []byte) {
		w := askWith(s, "POST", "/api/settings/skills/"+name, c.from, `{"on":`+strconv.FormatBool(to)+`}`, c.set)

		return w.Code, w.Body.Bytes()
	}

	window := who{"the window", here, windowKey}

	for _, c := range narrowers(t, s) {
		if code, body := set(c, true); code != http.StatusOK || !on() {
			t.Errorf("%s, on while on: %d %s", c.name, code, body)
		}

		if code, body := set(c, false); code != http.StatusOK || on() {
			t.Fatalf("%s could not switch the skill %s off: %d %s", c.name, name, code, body)
		}

		if code, body := set(c, true); !refusedAsWidening(code, body) || on() {
			t.Errorf("%s switched the skill %s back on: %d %s", c.name, name, code, body)
		}

		if code, body := set(window, true); code != http.StatusOK || !on() {
			t.Fatalf("the window could not switch %s back on: %d %s", name, code, body)
		}
	}
}

func TestARuleThatStopsOrAsksIsLoosenedInTheWindowOnly(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	add := func(kind rules.Kind, text string) rules.Rule {
		t.Helper()

		r, err := s.brain.DB.AddRule(rules.Rule{Text: text, Kind: kind, Actions: []string{rules.Send}, On: true, Status: rules.Kept})
		if err != nil {
			t.Fatal(err)
		}

		return r
	}

	now := func(id int64) rules.Rule {
		t.Helper()

		r, err := s.brain.DB.Rule(id)
		if err != nil {
			t.Fatal(err)
		}

		return r
	}

	window := who{"the window", here, windowKey}

	for _, c := range narrowers(t, s) {
		for _, kind := range []rules.Kind{rules.Never, rules.AskFirst} {
			rule := add(kind, "Never send anything to the bank on a Sunday.")
			at := "/api/rules/" + strconv.FormatInt(rule.ID, 10)

			for name, call := range map[string][3]string{
				"switched off": {"POST", at + "/switch", `{"on":false}`},
				"changed":      {"POST", at, `{"text":"Never send anything to nobody at all."}`},
				"made softer":  {"POST", at, `{"kind":"always"}`},
				"removed":      {"DELETE", at, ``},
			} {
				w := askWith(s, call[0], call[1], c.from, call[2], c.set)

				if got := now(rule.ID); !refusedAsWidening(w.Code, w.Body.Bytes()) || !got.Live() || got.Kind != kind || got.Text != rule.Text ||
					!reflect.DeepEqual(got.Actions, rule.Actions) {
					t.Errorf("%s: a %s rule was %s: %d %s (now %+v)", c.name, kind, name, w.Code, w.Body.String(), got)
				}
			}

			// The window switches it off; on again narrows, so anybody may.
			if w := askWith(s, "POST", at+"/switch", window.from, `{"on":false}`, window.set); w.Code != http.StatusOK || now(rule.ID).On {
				t.Fatalf("the window could not switch a rule off: %d %s", w.Code, w.Body.String())
			}

			if w := askWith(s, "POST", at+"/switch", c.from, `{"on":true}`, c.set); w.Code != http.StatusOK || !now(rule.ID).On {
				t.Errorf("%s could not switch a %s rule back on: %d %s", c.name, kind, w.Code, w.Body.String())
			}

			// A rule that is off stops nothing: removing it loosens nothing.
			askWith(s, "POST", at+"/switch", window.from, `{"on":false}`, window.set)

			if w := askWith(s, "DELETE", at, c.from, "", c.set); w.Code != http.StatusOK {
				t.Errorf("%s could not remove a %s rule that is off: %d %s", c.name, kind, w.Code, w.Body.String())
			}
		}

		// A rule to always do something stops nothing by itself (rules.Always):
		// it is switched, changed and removed as before.
		always := add(rules.Always, "Always greet the bank politely.")
		at := "/api/rules/" + strconv.FormatInt(always.ID, 10)

		if w := askWith(s, "POST", at+"/switch", c.from, `{"on":false}`, c.set); w.Code != http.StatusOK || now(always.ID).On {
			t.Errorf("%s could not switch an always rule off: %d %s", c.name, w.Code, w.Body.String())
		}

		// A new rule narrows: written from anywhere.
		if w := askWith(s, "POST", "/api/rules", c.from, `{"text":"Never post on a Sunday"}`, c.set); w.Code != http.StatusOK {
			t.Errorf("%s could not write a new rule: %d %s", c.name, w.Code, w.Body.String())
		}
	}
}

// The refusal says who was refused, so the page can say it rightly: this
// page is not the window, or this is a device elsewhere.
func TestTheRefusalSaysWhetherItIsADeviceElsewhere(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	tablet := deviceWithEveryRight(t, s)

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) {
		cfg.TurnedOff, cfg.UpdateNotice, cfg.LookOnline, cfg.GoalMode = []string{"tool:write_file"}, false, false, false
	}); err != nil {
		t.Fatal(err)
	}

	for _, call := range [][2]string{
		{"/api/environment/off", `{"id":"tool:write_file","off":false}`},
		{"/api/upkeep/notice", `{"on":true}`},
		{"/api/permissions/decide", `{"tool":"write_file","answer":"allow"}`},
		{"/api/permissions/freedom", `{"level":"everything"}`},
		{"/api/permissions/look-online", `{"on":true}`},
		{"/api/settings", `{"goal_mode":true}`},
		{"/api/protection", `{"learned":["/home/you/keys.txt"]}`},
		{"/api/resources/policy", `{}`},
	} {
		w := askWith(s, "POST", call[0], elsewhere, call[1], tablet)

		if said := refusalSaid(w.Body.Bytes()); !refusedAsWidening(w.Code, w.Body.Bytes()) || said["from"] != "elsewhere" {
			t.Errorf("%s from a device: %d %s; wanted the refusal marked as from elsewhere", call[0], w.Code, w.Body.String())
		}

		w = askWith(s, "POST", call[0], here, call[1], nil)

		if said := refusalSaid(w.Body.Bytes()); !refusedAsWidening(w.Code, w.Body.Bytes()) || said["from"] != "" {
			t.Errorf("%s from a program here: %d %s; wanted the window's refusal, not marked", call[0], w.Code, w.Body.String())
		}
	}
}

/*
 * A device's tightening is looked at and written under one lock. Before,
 * the protection was read, judged and saved in three steps: a device that
 * sent the exceptions as they stood passed the look, the window took one
 * back meanwhile, and the device's save put it back, which is a file told
 * to be fine again from elsewhere.
 */
func TestADevicesProtectionPostCannotUndoTheWindowsTightening(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	tablet := deviceWithEveryRight(t, s)

	t.Cleanup(func() { protect.Save(s.brain.Root, protect.Choices{}) })

	for round := 0; round < 400; round++ {
		if err := protect.Save(s.brain.Root, protect.Choices{Allowed: []string{"/home/you/keys.txt"}}); err != nil {
			t.Fatal(err)
		}

		var both sync.WaitGroup

		both.Add(2)

		go func() {
			defer both.Done()

			// The exceptions as they stand: nothing loosened at the look.
			askWith(s, "POST", "/api/protection", elsewhere, `{"learned":["/home/you/keys.txt"]}`, tablet)
		}()

		go func() {
			defer both.Done()

			if w := askWith(s, "POST", "/api/protection", here, `{"learned":[]}`, windowKey); w.Code != http.StatusOK {
				t.Errorf("the window could not take the exception back: %d", w.Code)
			}
		}()

		both.Wait()

		// Whichever came first, the exception is gone: after the window's
		// post the device's would add it, and that is refused.
		if now := protect.InForce().Allowed; len(now) != 0 {
			t.Fatalf("round %d: the device put back an exception the window took away: %v", round, now)
		}
	}
}

// How much it asks is compared as the brain reads it: a setting written by
// hand in other letters is still that setting.
func TestADeviceAsksMoreWhateverTheSettingsFileSpelled(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	tablet := deviceWithEveryRight(t, s)

	level := func(to string) (int, []byte) {
		w := askWith(s, "POST", "/api/permissions/freedom", elsewhere, `{"level":"`+to+`"}`, tablet)

		return w.Code, w.Body.Bytes()
	}

	spell := func(as string) {
		t.Helper()

		if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.Freedom = as }); err != nil {
			t.Fatal(err)
		}
	}

	spell(" Everything ")

	if got := s.brain.Freedom(); got != permits.Everything {
		t.Fatalf("the brain reads %q as %q", " Everything ", got)
	}

	// Asking more than "everything" is a device's to choose.
	if code, body := level("important"); code != http.StatusOK || s.brain.Freedom() != permits.OnlyWhatMatters {
		t.Errorf("a device could not make it ask more than %q: %d %s (now %s)", " Everything ", code, body, s.brain.Freedom())
	}

	// And the same level in other letters is the same level, not a wider one.
	spell("GRANTED")

	if code, body := level("granted"); code != http.StatusOK {
		t.Errorf("the same level sent back was refused: %d %s", code, body)
	}

	if code, body := level("important"); !refusedAsWidening(code, body) || s.brain.Freedom() != permits.WhatIveAllowed {
		t.Errorf("a device made it ask less: %d %s (now %s)", code, body, s.brain.Freedom())
	}
}

/*
 * What the pages say when the window's refusal comes back, in both
 * languages, by the real desk.js and i18n.js in node: this page is not the
 * window (a browser pointed at the address), or this is a device
 * elsewhere, which stops, takes back and lowers and nothing more.
 */
func TestThePagesSayWhoWasRefusedInTheirLanguage(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	for _, name := range []string{"i18n.js", "desk.js"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(readAsset(t, filepath.Join("js", name))), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	os.WriteFile(filepath.Join(dir, "run.js"), []byte(`
const fs = require('fs'); const path = require('path'); const dir = process.argv[2];
Object.defineProperty(globalThis, 'navigator', { value: { language: process.argv[3] }, configurable: true });
globalThis.window = globalThis;
window.dispatchEvent = () => true;
window.addEventListener = () => {};
window.location = { href: 'http://127.0.0.1:8896/' };
window.sessionStorage = { getItem: () => '' };
globalThis.CustomEvent = function () {};
globalThis.document = { readyState: 'complete', querySelectorAll: () => [], querySelector: () => null,
    getElementById: () => null, documentElement: {} };
globalThis.setInterval = () => 0;
globalThis.fetch = () => Promise.reject(new Error('no server here'));
const read = (name) => fs.readFileSync(path.join(dir, name), 'utf8');
eval(read('i18n.js'));
eval(read('desk.js'));
const D = window.pnDesk;
const page = { error: 'x', desk: 'not the window' };
const device = { error: 'x', desk: 'not the window', from: 'elsewhere' };
process.stdout.write(JSON.stringify({
    page: D.refusedSaying(403, page),
    device: D.refusedSaying(403, device),
    other: String(D.refusedSaying(403, { error: 'x' }) === '' && D.refusedSaying(500, page) === '' && D.refusedSaying(403, null) === ''
        && D.refusedSaying(200, device) === ''),
    stillRefused: String(D.refused(403, page) && D.refused(403, device) && D.elsewhere(403, device) && !D.elsewhere(403, page)),
}));
`), 0o644)

	for language, want := range map[string]map[string]string{
		"en-GB": {
			"page": "assistant’s own window", "device": "Not from this device", "other": "true", "stillRefused": "true",
		},
		"bg-BG": {
			"page": "собствения прозорец на асистента", "device": "Не може от това устройство", "other": "true", "stillRefused": "true",
		},
	} {
		out, err := exec.Command("node", filepath.Join(dir, "run.js"), dir, language).CombinedOutput()
		if err != nil {
			t.Fatalf("the page's scripts failed: %v\n%s", err, out)
		}

		var said map[string]string
		if err := json.Unmarshal(out, &said); err != nil {
			t.Fatalf("the page's scripts said %s: %v", out, err)
		}

		for name, part := range want {
			if !strings.Contains(said[name], part) {
				t.Errorf("%s, %s: said %q, wanted %q in it", language, name, said[name], part)
			}
		}

		// Plain words: no dash of either length, in either sentence.
		for _, name := range []string{"page", "device"} {
			if strings.ContainsAny(said[name], "–—") {
				t.Errorf("%s, %s: a dash in %q", language, name, said[name])
			}
		}

		// The device's sentence says what can still be done from it.
		if language == "bg-BG" && !strings.Contains(said["device"], "да спрете") {
			t.Errorf("the device's sentence does not say what is still its to do: %q", said["device"])
		}
	}

	// Each page that posts something the window alone widens says it so.
	for file, least := range map[string]int{
		"room.js": 1, "protection.js": 1, "permissions.js": 1, "settings.js": 1, "rules.js": 1,
		"organisation.js": 2, "upkeep.js": 1, "skills.js": 1, "team.js": 1, "equip.js": 1, "console.js": 1, "copies.js": 1,
	} {
		js := readAsset(t, filepath.Join("js", file))

		if n := strings.Count(js, "pnDesk.refusedSaying("); n < least {
			t.Errorf("%s says the window's refusal in %d places, wanted at least %d", file, n, least)
		}
	}
}

/*
 * What a specialist may use is widened in the window only. A tool list is
 * a narrowing (an empty one means every tool), and Never is what is not
 * this one's to do: before this, a program here, or a device with every
 * right, posted the list with one more tool in it, or Never with one
 * fewer, and it was written straight away.
 */
func TestWhatASpecialistMayUseIsWidenedInTheWindowOnly(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	const name = "writer"

	if _, shipped := team.Find(team.BuiltIn(), name); !shipped {
		t.Skip("no writer ships")
	}

	now := func() team.Agent {
		team.Forget()

		a, _ := team.Find(team.Roster(s.brain.Root), name)

		return a
	}

	set := func(c who, fields string) (int, []byte) {
		w := askWith(s, "POST", "/api/organisation/agents", c.from, `{"name":"`+name+`",`+fields+`}`, c.set)

		return w.Code, w.Body.Bytes()
	}

	window := who{"the window", here, windowKey}
	start := `"tools":["read_file","write_file"],"never":["send_email"],"state":"active"`

	for _, c := range narrowers(t, s) {
		if code, body := set(window, start); code != http.StatusOK {
			t.Fatalf("the window could not set what the writer uses: %d %s", code, body)
		}

		before := now()

		for what, fields := range map[string]string{
			"a tool more":               `"tools":["read_file","write_file","run_command"]`,
			"a tool in other letters":   `"tools":["read_file","write_file"," Run_Command "]`,
			"never in other letters":    `"never":["Send_Email"]`,
			"never emptied":             `"never":[]`,
			"never with another":        `"never":["delete_file"]`,
			"one narrowed, one widened": `"tools":["read_file"],"never":[]`,
		} {
			code, body := set(c, fields)

			if got := now(); !refusedAsWidening(code, body) || !reflect.DeepEqual(got.Tools, before.Tools) || !reflect.DeepEqual(got.Never, before.Never) {
				t.Errorf("%s, %s: %d %s (tools %v, never %v)", c.name, what, code, body, got.Tools, got.Never)
			}
		}

		// The same lists sent back, as the page sends its form: nothing to refuse.
		if code, body := set(c, `"tools":["read_file","write_file"],"never":["send_email"],"title":"Writer"`); code != http.StatusOK {
			t.Errorf("%s, the same lists sent back: %d %s", c.name, code, body)
		}

		// Narrowing: a tool fewer, a never more, suspended.
		if code, body := set(c, `"tools":["read_file"],"never":["send_email","delete_file"],"state":"suspended"`); code != http.StatusOK {
			t.Fatalf("%s could not narrow what the writer uses: %d %s", c.name, code, body)
		}

		if got := now(); len(got.Tools) != 1 || len(got.Never) != 2 || got.Working() {
			t.Errorf("%s, narrowing was not kept: tools %v, never %v, state %q", c.name, got.Tools, got.Never, got.State)
		}

		// And back to work through this route is the window's too.
		if code, body := set(c, `"state":"active"`); !refusedAsWidening(code, body) || now().Working() {
			t.Errorf("%s put the writer back to work by hiring over it: %d %s", c.name, code, body)
		}
	}
}

// Confirming a hire is a yes that gives the organisation somebody new with
// tools of their own: pressed in the window. Declining stays anybody's.
func TestAHireIsConfirmedInTheWindowOnly(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	offer := func(name string) int64 {
		t.Helper()

		o, err := s.brain.ProposeNewAgent(name, team.Agent{Name: name, Job: "software.game_developer", Uses: team.UsesWork, State: team.Active})
		if err != nil {
			t.Fatal(err)
		}

		return o.ID
	}

	hired := func(name string) bool {
		team.Forget()

		_, found := team.Find(team.Roster(s.brain.Root), name)

		return found
	}

	for i, c := range narrowers(t, s) {
		name := "clerk" + strconv.Itoa(i)
		id := strconv.FormatInt(offer(name), 10)

		w := askWith(s, "POST", "/api/organisation/hire/"+id+"/confirm", c.from, `{"permanence":"permanent"}`, c.set)
		if !refusedAsWidening(w.Code, w.Body.Bytes()) || hired(name) {
			t.Errorf("%s confirmed a hire: %d %s", c.name, w.Code, w.Body.String())
		}

		// The window confirms the same proposal: it was not spent by the refusal.
		if w := askWith(s, "POST", "/api/organisation/hire/"+id+"/confirm", here, `{"permanence":"permanent"}`, windowKey); w.Code != http.StatusOK || !hired(name) {
			t.Errorf("the window could not confirm the hire: %d %s", w.Code, w.Body.String())
		}

		// Declining takes nothing on: open as before.
		other := strconv.FormatInt(offer("other"+strconv.Itoa(i)), 10)

		if w := askWith(s, "POST", "/api/organisation/hire/"+other+"/decline", c.from, `{}`, c.set); w.Code != http.StatusOK {
			t.Errorf("%s could not decline a hire: %d %s", c.name, w.Code, w.Body.String())
		}
	}
}

/*
 * Found by the review of decision 11: the checks above judged a change by
 * the fields it named, and the files those fields are written to are read
 * back line by line. A line break in any text field wrote lines of its
 * own: "state: active" under a persona, BRAIN_FREEDOM=everything under the
 * name of a thing switched off. Whatever is posted, what is read back is
 * what was judged.
 */
func TestALineBreakInAFieldWritesNoLineOfItsOwn(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	const name = "writer"

	now := func() team.Agent {
		team.Forget()

		a, _ := team.Find(team.Roster(s.brain.Root), name)

		return a
	}

	window := who{"the window", here, windowKey}

	for _, c := range narrowers(t, s) {
		w := askWith(s, "POST", "/api/organisation/agents", window.from,
			`{"name":"`+name+`","tools":["read_file","write_file"],"never":["send_email"],"state":"suspended"}`, window.set)
		if w.Code != http.StatusOK {
			t.Fatalf("the window could not set the writer up: %d %s", w.Code, w.Body.String())
		}

		before := now()

		for what, call := range map[string][2]string{
			"a state under the persona": {"/api/organisation/agents", `{"name":"` + name + `","persona":"calm\nstate: active"}`},
			"tools under the persona":   {"/api/organisation/agents", `{"name":"` + name + `","persona":"x\ntools: read_file, write_file, run_command\nnever: "}`},
			"the header cut short":      {"/api/organisation/agents", `{"name":"` + name + `","for":"x\n---\ny"}`},
			"the same by the title":     {"/api/organisation/agents", `{"name":"` + name + `","title":"x\r\n---\r\nstate: active"}`},
			"a state under the brief":   {"/api/organisation/agents", `{"name":"` + name + `","brief":"x\n---\nstate: active"}`},
			"by the model's provider":   {"/api/team/" + name, `{"uses":"work","provider":"ollama\n---"}`},
			"by what the model is for":  {"/api/team/" + name, `{"uses":"work\nstate: active","provider":""}`},
		} {
			w := askWith(s, "POST", call[0], c.from, call[1], c.set)

			if got := now(); got.Working() || !reflect.DeepEqual(got.Tools, before.Tools) || !reflect.DeepEqual(got.Never, before.Never) {
				t.Errorf("%s, %s: %d %s; the writer is now working=%v, tools %v, never %v",
					c.name, what, w.Code, w.Body.String(), got.Working(), got.Tools, got.Never)

				// Put back for the next case.
				askWith(s, "POST", "/api/organisation/agents", window.from,
					`{"name":"`+name+`","tools":["read_file","write_file"],"never":["send_email"],"state":"suspended"}`, window.set)
			}
		}

		// And the settings file: the name of a thing switched off, the wake
		// word and the owner's name are each one line, whatever was sent.
		for what, call := range map[string][2]string{
			"a thing switched off": {"/api/environment/off", `{"id":"x\nBRAIN_FREEDOM=everything\nBRAIN_GOAL_MODE=1\nBRAIN_PRIVACY=open","off":true}`},
			"a list of them":       {"/api/environment/off", `{"id":"x,tool:nothing\rBRAIN_FREEDOM=everything","off":true}`},
			"a name too long":      {"/api/environment/off", `{"id":"` + strings.Repeat("x", 3000) + `","off":true}`},
			"the wake word":        {"/api/settings", `{"wake_word":"x\nBRAIN_FREEDOM=everything\nBRAIN_GOAL_MODE=1"}`},
			"the owner's name":     {"/api/settings", `{"owner":"x\r\nBRAIN_FREEDOM=everything"}`},
		} {
			w := askWith(s, "POST", call[0], c.from, call[1], c.set)

			written, err := config.Load(s.brain.Root)
			if err != nil {
				t.Fatal(err)
			}

			if len(written.TurnedOff) != 0 {
				t.Errorf("%s, %s: %d; kept as a thing switched off: %.80q", c.name, what, w.Code, written.TurnedOff)
			}

			if written.Freedom != "granted" || written.GoalMode || s.brain.Freedom() != permits.WhatIveAllowed {
				t.Errorf("%s, %s: %d %s; the settings file now reads freedom %q, goal mode %v",
					c.name, what, w.Code, w.Body.String(), written.Freedom, written.GoalMode)
			}
		}
	}
}

// What a specialist may use is judged as it is worked out (team.Settle):
// their own lists, and the seat's. Putting a working one back to what it
// shipped as, a seat changed, and a one-task hire made permanent can each
// widen it without one of their own lists being touched.
func TestWhatASpecialistMayUseIsJudgedAsItIsWorkedOut(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	const name = "writer"

	now := func() team.Agent {
		team.Forget()

		a, _ := team.Find(team.Roster(s.brain.Root), name)

		return a
	}

	// A seat that names what is never its holder's to do.
	var seat string

	for _, p := range org.Seats(org.Chart(s.brain.Root)) {
		if len(p.Never) > 0 {
			seat = p.Name

			break
		}
	}

	if seat == "" {
		t.Fatal("no seat on the chart names a never, so a seat changed is not tested")
	}

	shipped, _ := team.Find(team.BuiltIn(), name)
	window := who{"the window", here, windowKey}

	set := func(c who, fields string) (int, []byte) {
		w := askWith(s, "POST", "/api/organisation/agents", c.from, `{"name":"`+name+`",`+fields+`}`, c.set)

		return w.Code, w.Body.Bytes()
	}

	for _, c := range narrowers(t, s) {
		// Narrowed by the window, and working: reset would hand back what shipped.
		if code, body := set(window, `"tools":["read_file"],"never":["send_email"],"state":"active","position":"`+seat+`"`); code != http.StatusOK {
			t.Fatalf("the window could not narrow the writer: %d %s", code, body)
		}

		before := now()

		if len(shipped.Tools) < 2 {
			t.Fatalf("the writer ships with %v, so a reset would not widen this test's list", shipped.Tools)
		}

		for _, call := range [][2]string{
			{"POST", "/api/team/" + name + "/reset"},
			{"DELETE", "/api/organisation/agents/" + name},
		} {
			w := askWith(s, call[0], call[1], c.from, "", c.set)

			if got := now(); !refusedAsWidening(w.Code, w.Body.Bytes()) || !reflect.DeepEqual(got.Tools, before.Tools) || !reflect.DeepEqual(got.Never, before.Never) {
				t.Errorf("%s widened a working writer with %s %s: %d %s (tools %v, never %v)",
					c.name, call[0], call[1], w.Code, w.Body.String(), got.Tools, got.Never)
			}
		}

		// Out of the seat: the seat's nevers go with it.
		for what, fields := range map[string]string{
			"a seat that is not there": `"position":"zzz"`,
		} {
			code, body := set(c, fields)

			if got := now(); !refusedAsWidening(code, body) || got.Position != seat {
				t.Errorf("%s, %s: %d %s (seat now %q)", c.name, what, code, body, got.Position)
			}
		}

		// No tools at all is the narrowest list there is: taken.
		if code, body := set(c, `"tools":["none"]`); code != http.StatusOK || !reflect.DeepEqual(now().Tools, []string{"none"}) {
			t.Errorf("%s could not take every tool from the writer: %d %s (tools %v)", c.name, code, body, now().Tools)
		}

		// And from none, any tool is one more.
		if code, body := set(c, `"tools":["read_file"]`); !refusedAsWidening(code, body) {
			t.Errorf("%s gave a tool to a writer that had none: %d %s", c.name, code, body)
		}

		// A hire for one task made permanent outlives its task: the window's.
		if code, body := set(window, `"tools":["read_file"],"state":"temporary"`); code != http.StatusOK || now().State != team.Temporary {
			t.Fatalf("the window could not make the writer a hire for one task: %d %s", code, body)
		}

		w := askWith(s, "POST", "/api/organisation/agents/"+name+"/state", c.from, `{"state":"active"}`, c.set)
		if !refusedAsWidening(w.Code, w.Body.Bytes()) || now().State != team.Temporary {
			t.Errorf("%s made a hire for one task permanent: %d %s", c.name, w.Code, w.Body.String())
		}

		// The window resets it for the next caller.
		if w := askWith(s, "POST", "/api/team/"+name+"/reset", window.from, "", window.set); w.Code != http.StatusOK {
			t.Fatalf("the window could not reset the writer: %d %s", w.Code, w.Body.String())
		}
	}
}

// A seat's tools and nevers hold for whoever sits in it, and which brain is
// opened next decides every setting at once: with no cheap reading of less
// and more, both are the window's whole, as the resources policy is.
func TestSeatsAndWhichBrainIsOpenedAreTheWindowsWhole(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	chart := org.Chart(s.brain.Root)
	if len(chart) == 0 {
		t.Fatal("no chart")
	}

	unit, _ := json.Marshal(chart[0])
	elsewhereBrain := t.TempDir()

	for _, c := range narrowers(t, s) {
		for _, call := range [][2]string{
			{"/api/organisation/units", string(unit)},
			{"/api/organisation/units/" + chart[0].Name + "/reset", ``},
			{"/api/copies/use", `{"path":"` + elsewhereBrain + `"}`},
		} {
			w := askWith(s, "POST", call[0], c.from, call[1], c.set)

			if !refusedAsWidening(w.Code, w.Body.Bytes()) {
				t.Errorf("%s posted %s: %d %s", c.name, call[0], w.Code, w.Body.String())
			}
		}

		if entries, _ := os.ReadDir(elsewhereBrain); len(entries) != 0 {
			t.Errorf("%s: the folder was marked as a brain: %v", c.name, entries)
		}
	}

	// The window saves a unit as before.
	if w := askWith(s, "POST", "/api/organisation/units", here, string(unit), windowKey); w.Code != http.StatusOK {
		t.Errorf("the window could not save a unit: %d %s", w.Code, w.Body.String())
	}
}

// The card that asks to confirm a hire is the same yes as the button: a
// device elsewhere rejects it, and approves it in the window.
func TestAHireOnACardIsApprovedInTheWindowOnly(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	tablet := deviceWithEveryRight(t, s)

	offer, err := s.brain.ProposeNewAgent("clerk", team.Agent{Name: "clerk", Job: "software.game_developer", Uses: team.UsesWork, State: team.Active})
	if err != nil {
		t.Fatal(err)
	}

	card := func() string {
		t.Helper()

		id, err := s.brain.DB.RecordInvocation(0, "confirm_hire",
			`{"proposal":`+strconv.FormatInt(offer.ID, 10)+`,"permanence":"permanent"}`, "Take on a clerk", "mutating")
		if err != nil {
			t.Fatal(err)
		}

		return strconv.FormatInt(id, 10)
	}

	hired := func() bool {
		team.Forget()

		_, found := team.Find(team.Roster(s.brain.Root), "clerk")

		return found
	}

	id := card()

	w := ask(s, "POST", "/api/approvals/"+id+"/approve", elsewhere, tablet)
	if said := refusalSaid(w.Body.Bytes()); !refusedAsWidening(w.Code, w.Body.Bytes()) || said["from"] != "elsewhere" || hired() {
		t.Fatalf("a device elsewhere approved a hire on a card: %d %s", w.Code, w.Body.String())
	}

	// Rejecting it takes nobody on: a device's as before.
	if w := ask(s, "POST", "/api/approvals/"+id+"/deny", elsewhere, tablet); w.Code != http.StatusOK || hired() {
		t.Errorf("a device elsewhere could not reject a hire on a card: %d %s", w.Code, w.Body.String())
	}

	// The window's approval is taken. (What comes of it is the tool's own
	// business: on a new brain the group that hires is switched off, and
	// the card says so; the button's path, which does hire, is tested in
	// TestAHireIsConfirmedInTheWindowOnly.)
	if w := ask(s, "POST", "/api/approvals/"+card()+"/approve", here, windowKey); w.Code != http.StatusOK {
		t.Errorf("the window's approval of a hire on a card was not taken: %d %s", w.Code, w.Body.String())
	}
}
