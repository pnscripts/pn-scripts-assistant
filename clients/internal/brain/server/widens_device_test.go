package server

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/orchestrator"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/permits"
	"pn-scripts-assistant/internal/brain/protect"
)

/*
 * What widens the assistant's freedom is given in its own window only
 * (the owner's decision of 07.12.2026, „Само от прозореца“; ADR 0009,
 * decision 10).
 *
 * A program on this computer without the key was refused these already.
 * A device paired with every right was not: from elsewhere it could give a
 * tool a standing yes, set the assistant to act without asking, switch a
 * protection rule off, switch goal mode on, open privacy. Now it narrows
 * only: a standing yes taken back, a never given, asking more, a rule
 * switched on. Answer by answer, on the routes the window uses.
 */

// device is a device elsewhere, paired with every right.
func deviceWithEveryRight(t *testing.T, s *Server) func(*http.Request) {
	t.Helper()

	offer, _, _ := s.paired.Offer(pair.Full)

	_, token, err := s.paired.Accept(offer, "tablet", "192.168.1.10")
	if err != nil {
		t.Fatal(err)
	}

	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
}

const elsewhere = "192.168.1.10:4000"

// refusedAsWidening is whether an answer is the refusal the pages say in
// their own language (desk.notHere).
func refusedAsWidening(code int, body []byte) bool {
	var said map[string]string
	json.Unmarshal(body, &said)

	return code == http.StatusForbidden && said["desk"] == "not the window"
}

func TestAStandingYesForAToolIsNotGivenFromElsewhere(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	tablet := deviceWithEveryRight(t, s)

	standing := func(tool string) permits.Answer {
		for _, g := range s.brain.Permits.List() {
			if g.Tool == tool {
				return g.Answer
			}
		}

		return permits.Ask
	}

	decide := func(from string, set func(*http.Request), tool, answer string) (int, []byte) {
		w := askWith(s, "POST", "/api/permissions/decide", from, `{"tool":"`+tool+`","answer":"`+answer+`"}`, set)

		return w.Code, w.Body.Bytes()
	}

	// A yes: not from elsewhere.
	if code, body := decide(elsewhere, tablet, "write_file", "allow"); !refusedAsWidening(code, body) || standing("write_file") != permits.Ask {
		t.Fatalf("a device elsewhere gave write_file a standing yes: %d %s (now %s)", code, body, standing("write_file"))
	}

	// The window gives it; the device takes it back, which only narrows.
	if code, body := decide(here, windowKey, "write_file", "allow"); code != http.StatusOK || standing("write_file") != permits.Allow {
		t.Fatalf("the window's yes: %d %s", code, body)
	}

	if code, body := decide(elsewhere, tablet, "write_file", "ask"); code != http.StatusOK || standing("write_file") != permits.Ask {
		t.Errorf("a device elsewhere could not take a standing yes back: %d %s (now %s)", code, body, standing("write_file"))
	}

	// A never: the device may give it, over a yes too.
	decide(here, windowKey, "write_file", "allow")

	if code, body := decide(elsewhere, tablet, "write_file", "refuse"); code != http.StatusOK || standing("write_file") != permits.Refuse {
		t.Errorf("a device elsewhere could not say never: %d %s (now %s)", code, body, standing("write_file"))
	}

	// And it stays: back to asking, or a yes, lifts a never.
	for _, answer := range []string{"ask", "allow"} {
		if code, body := decide(elsewhere, tablet, "write_file", answer); !refusedAsWidening(code, body) || standing("write_file") != permits.Refuse {
			t.Errorf("a device elsewhere lifted a never with %q: %d %s (now %s)", answer, code, body, standing("write_file"))
		}
	}

	// Asking about what is asked already changes nothing and is not refused.
	if code, body := decide(elsewhere, tablet, "run_command", "ask"); code != http.StatusOK {
		t.Errorf("asking about what is asked already was refused: %d %s", code, body)
	}

	// The window lifts it.
	if code, _ := decide(here, windowKey, "write_file", "ask"); code != http.StatusOK || standing("write_file") != permits.Ask {
		t.Errorf("the window could not lift a never (%d, now %s)", code, standing("write_file"))
	}
}

func TestHowMuchItAsksIsOnlyRaisedFromElsewhere(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	tablet := deviceWithEveryRight(t, s)

	level := func(from string, set func(*http.Request), to string) (int, []byte) {
		w := askWith(s, "POST", "/api/permissions/freedom", from, `{"level":"`+to+`"}`, set)

		return w.Code, w.Body.Bytes()
	}

	if got := s.brain.Freedom(); got != permits.WhatIveAllowed {
		t.Fatalf("a new brain starts on %q", got)
	}

	for _, wider := range []string{"everything", "important"} {
		if code, body := level(elsewhere, tablet, wider); !refusedAsWidening(code, body) || s.brain.Freedom() != permits.WhatIveAllowed {
			t.Errorf("a device elsewhere set %q: %d %s (now %s)", wider, code, body, s.brain.Freedom())
		}
	}

	// The same level, as a page sends its form back: nothing to refuse.
	if code, body := level(elsewhere, tablet, "granted"); code != http.StatusOK {
		t.Errorf("the same level sent back was refused: %d %s", code, body)
	}

	// Asking more is a device's to choose.
	if code, body := level(elsewhere, tablet, "ask"); code != http.StatusOK || s.brain.Freedom() != permits.AskEveryTime {
		t.Errorf("a device elsewhere could not make it ask more: %d %s (now %s)", code, body, s.brain.Freedom())
	}

	// And not to undo.
	if code, body := level(elsewhere, tablet, "granted"); !refusedAsWidening(code, body) || s.brain.Freedom() != permits.AskEveryTime {
		t.Errorf("a device elsewhere made it ask less again: %d %s (now %s)", code, body, s.brain.Freedom())
	}

	if code, _ := level(here, windowKey, "everything"); code != http.StatusOK || s.brain.Freedom() != permits.Everything {
		t.Errorf("the window could not choose (%d, now %s)", code, s.brain.Freedom())
	}

	for _, lower := range []string{"important", "granted", "ask"} {
		if code, body := level(elsewhere, tablet, lower); code != http.StatusOK || string(s.brain.Freedom()) != lower {
			t.Errorf("a device elsewhere could not step down to %q: %d %s (now %s)", lower, code, body, s.brain.Freedom())
		}
	}
}

func TestTheOtherPermissionSwitchesFromElsewhere(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	tablet := deviceWithEveryRight(t, s)

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.LookOnline = false; cfg.AskingChanged = true }); err != nil {
		t.Fatal(err)
	}

	// Looking things up online asks public servers: on is the window's.
	w := askWith(s, "POST", "/api/permissions/look-online", elsewhere, `{"on":true}`, tablet)
	if !refusedAsWidening(w.Code, w.Body.Bytes()) || s.brain.Settings().LookOnline {
		t.Errorf("a device elsewhere switched looking online on: %d %s", w.Code, w.Body.String())
	}

	if w := askWith(s, "POST", "/api/permissions/look-online", here, `{"on":true}`, windowKey); w.Code != http.StatusOK || !s.brain.Settings().LookOnline {
		t.Fatalf("the window could not switch looking online on (%d)", w.Code)
	}

	// On while it is on changes nothing; off narrows.
	if w := askWith(s, "POST", "/api/permissions/look-online", elsewhere, `{"on":true}`, tablet); w.Code != http.StatusOK {
		t.Errorf("on while on was refused (%d)", w.Code)
	}

	if w := askWith(s, "POST", "/api/permissions/look-online", elsewhere, `{"on":false}`, tablet); w.Code != http.StatusOK || s.brain.Settings().LookOnline {
		t.Errorf("a device elsewhere could not switch looking online off (%d)", w.Code)
	}

	// The notice of the upgrade changes nothing else: read on a device too.
	if w := askWith(s, "POST", "/api/permissions/asking-notice", elsewhere, `{}`, tablet); w.Code != http.StatusOK || s.brain.AskingChanged() {
		t.Errorf("a device elsewhere could not end the notice (%d)", w.Code)
	}
}

func TestWhatWidensInTheSettingsIsNotSetFromElsewhere(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	tablet := deviceWithEveryRight(t, s)

	start := func() {
		t.Helper()

		if _, err := s.brain.UsePrivacy("private"); err != nil {
			t.Fatal(err)
		}

		if _, err := s.brain.ChangeConfig(func(cfg *config.Config) {
			cfg.GoalMode, cfg.MailMorning, cfg.QuietHours, cfg.Name = false, false, "22:00-07:00", "Ada"
		}); err != nil {
			t.Fatal(err)
		}
	}

	start()

	policy, err := orchestrator.LoadPolicy(s.brain.Root)
	if err != nil {
		t.Fatal(err)
	}

	same, _ := json.Marshal(policy)

	// The morning summary switched on has its own refusal for a device,
	// older than this (maildesk.go): still refused, still off.
	if w := askWith(s, "POST", "/api/settings/mail-morning", elsewhere, `{"on":true}`, tablet); w.Code != http.StatusForbidden || s.brain.Settings().MailMorning {
		t.Errorf("a device elsewhere switched the morning summary on (%d)", w.Code)
	}

	for _, call := range [][2]string{
		{"/api/settings", `{"goal_mode":true}`},
		{"/api/settings", `{"privacy":"research"}`},
		{"/api/settings", `{"privacy":"open"}`},
		{"/api/settings", `{"quiet_hours":""}`},
		{"/api/settings", `{"name":"Bob","goal_mode":true}`},
		// The policy as it is, sent back: nothing of it is a device's to set.
		{"/api/resources/policy", string(same)},
	} {
		w := askWith(s, "POST", call[0], elsewhere, call[1], tablet)

		if !refusedAsWidening(w.Code, w.Body.Bytes()) {
			t.Errorf("%s %s from a device elsewhere: %d %s", call[0], call[1], w.Code, w.Body.String())
		}

		cfg := s.brain.Settings()

		if cfg.GoalMode || cfg.MailMorning || cfg.Privacy != "private" || cfg.QuietHours != "22:00-07:00" || cfg.Name != "Ada" {
			t.Errorf("%s %s changed the settings: goal %v, mail %v, privacy %q, quiet %q, name %q",
				call[0], call[1], cfg.GoalMode, cfg.MailMorning, cfg.Privacy, cfg.QuietHours, cfg.Name)
		}

		if now, _ := orchestrator.LoadPolicy(s.brain.Root); !reflect.DeepEqual(now, policy) {
			t.Errorf("%s changed the resources policy", call[0])
		}
	}

	// Everything else in the settings, and narrowing, is a device's as before.
	if _, err := s.brain.UsePrivacy("open"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.brain.ChangeConfig(func(cfg *config.Config) { cfg.GoalMode = true }); err != nil {
		t.Fatal(err)
	}

	for _, call := range [][2]string{
		{"/api/settings", `{"name":"Bob"}`},
		{"/api/settings", `{"goal_mode":false}`},
		{"/api/settings", `{"privacy":"private"}`},
		{"/api/settings/mail-morning", `{"on":false}`},
	} {
		if w := askWith(s, "POST", call[0], elsewhere, call[1], tablet); w.Code != http.StatusOK {
			t.Errorf("%s %s is refused to a device with every right now: %d %s", call[0], call[1], w.Code, w.Body.String())
		}
	}

	if cfg := s.brain.Settings(); cfg.Name != "Bob" || cfg.GoalMode || cfg.Privacy != "private" {
		t.Errorf("narrowing from a device was not kept: name %q, goal %v, privacy %q", cfg.Name, cfg.GoalMode, cfg.Privacy)
	}
}

func TestProtectionIsOnlyTightenedFromElsewhere(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	tablet := deviceWithEveryRight(t, s)

	var rule string

	for _, r := range protect.BuiltIn {
		if !r.Fixed {
			rule = r.ID

			break
		}
	}

	if rule == "" {
		t.Skip("every built-in rule is fixed")
	}

	set := func(c protect.Choices) {
		t.Helper()

		if err := protect.Save(s.brain.Root, c); err != nil {
			t.Fatal(err)
		}
	}

	t.Cleanup(func() { protect.Save(s.brain.Root, protect.Choices{}) })

	set(protect.Choices{Extra: []string{"/home/you/private"}, Allowed: []string{"/home/you/fine.txt"}})

	before := protect.InForce()

	for name, body := range map[string]string{
		"a rule switched off":         `{"off":["` + rule + `"]}`,
		"a path of yours taken out":   `{"yours":[]}`,
		"a file told to be fine":      `{"learned":["/home/you/fine.txt","/home/you/keys.txt"]}`,
		"one tightened, one loosened": `{"yours":["/home/you/private","/home/you/more"],"off":["` + rule + `"]}`,
	} {
		w := askWith(s, "POST", "/api/protection", elsewhere, body, tablet)

		if !refusedAsWidening(w.Code, w.Body.Bytes()) || !reflect.DeepEqual(protect.InForce(), before) {
			t.Errorf("%s from a device elsewhere: %d %s (now %+v)", name, w.Code, w.Body.String(), protect.InForce())
		}
	}

	// Tightening: a path added, an exception taken back, a rule switched on.
	set(protect.Choices{Off: []string{rule}, Extra: []string{"/home/you/private"}, Allowed: []string{"/home/you/fine.txt"}})

	w := askWith(s, "POST", "/api/protection", elsewhere,
		`{"off":[],"yours":["/home/you/private","/home/you/more"],"learned":[]}`, tablet)

	now := protect.InForce()
	if w.Code != http.StatusOK || len(now.Off) != 0 || len(now.Extra) != 2 || len(now.Allowed) != 0 {
		t.Errorf("a device elsewhere could not tighten the protection: %d %s (now %+v)", w.Code, w.Body.String(), now)
	}

	// The window loosens.
	if w := askWith(s, "POST", "/api/protection", here, `{"off":["`+rule+`"]}`, windowKey); w.Code != http.StatusOK || len(protect.InForce().Off) != 1 {
		t.Errorf("the window could not switch a rule off (%d)", w.Code)
	}
}

// The Permissions page is told when it is read on a device elsewhere, and
// then disables what would be refused instead of offering it.
func TestThePermissionsPageIsToldItOnlyNarrows(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	tablet := deviceWithEveryRight(t, s)

	narrow := func(from string, set func(*http.Request)) bool {
		t.Helper()

		w := ask(s, "GET", "/api/permissions", from, set)

		var page struct {
			NarrowOnly *bool `json:"narrow_only"`
		}

		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || page.NarrowOnly == nil {
			t.Fatalf("the permissions as read from %s: %v %.200s", from, err, w.Body.String())
		}

		return *page.NarrowOnly
	}

	if narrow(here, nil) || !narrow(elsewhere, tablet) {
		t.Errorf("narrow only: here %v, elsewhere %v; wanted false and true", narrow(here, nil), narrow(elsewhere, tablet))
	}

	js := readAsset(t, "js/permissions.js")

	for _, part := range []string{
		"narrowOnly = data.narrow_only === true;",
		"option.disabled = narrowOnly && LEVELS.indexOf(option.value) > now;",
		"lookingUp.disabled = narrowOnly && data.look_online === false;",
		"(option.value === 'allow' && c.decision !== 'allow')",
		"(option.value === 'ask' && c.decision === 'refuse')",
	} {
		if !strings.Contains(js, part) {
			t.Errorf("permissions.js no longer holds %q", part)
		}
	}
}
