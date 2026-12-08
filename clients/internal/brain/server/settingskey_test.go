package server

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/orchestrator"
)

/*
 * What widens what the assistant does without asking is the window's own
 * (1.6.0, ADR 0009 decision 7).
 *
 * /api/settings stays open by its path to programs on this computer, as the
 * guard tests keep it: its name, its wake word, its voice and the rest are
 * theirs to set as before. The fields that let the assistant do more with
 * nobody asked are refused there without the window's key, and only when
 * the post would widen them: goal mode switched on, privacy opened further,
 * the quiet hours moved or cleared (they decide when held work runs by
 * itself), the morning mail summary switched on (it reads the mailbox
 * unasked). And the resources policy (what may be installed and spent
 * without asking) is the window's own by its path.
 */
func TestWhatWidensFreedomInTheSettingsIsTheWindowsOwn(t *testing.T) {
	ts, _, b := newServer(t)

	start := func() {
		t.Helper()

		if _, err := b.UsePrivacy("private"); err != nil {
			t.Fatal(err)
		}

		if _, err := b.ChangeConfig(func(cfg *config.Config) {
			cfg.GoalMode, cfg.MailMorning, cfg.QuietHours, cfg.Name = false, false, "22:00-07:00", "Ada"
		}); err != nil {
			t.Fatal(err)
		}
	}

	start()

	policy, err := orchestrator.LoadPolicy(b.Root)
	if err != nil {
		t.Fatal(err)
	}

	for _, call := range [][2]string{
		{"/api/settings", `{"goal_mode":true}`},
		{"/api/settings", `{"privacy":"research"}`},
		{"/api/settings", `{"privacy":"open"}`},
		{"/api/settings", `{"quiet_hours":""}`},
		{"/api/settings", `{"quiet_hours":"00:00-23:59"}`},
		// Nothing of a post is half saved: the name stays as it was too.
		{"/api/settings", `{"name":"Bob","goal_mode":true}`},
		{"/api/settings/mail-morning", `{"on":true}`},
		{"/api/resources/policy", `{"privacy":"cloud_preferred","budget":{"monthly_api_usd":500},"autonomy":{"install_local_models":true,"install_tools":true}}`},
	} {
		status, said := barePost(t, ts.URL+call[0], call[1])

		if status != http.StatusForbidden || !strings.Contains(said, `"not the window"`) {
			t.Errorf("%s %s without the window's key: %d %s", call[0], call[1], status, said)
		}

		cfg := b.Settings()

		if cfg.GoalMode || cfg.MailMorning || cfg.Privacy != "private" || cfg.QuietHours != "22:00-07:00" || cfg.Name != "Ada" {
			t.Errorf("%s %s changed the settings: goal %v, mail %v, privacy %q, quiet %q, name %q",
				call[0], call[1], cfg.GoalMode, cfg.MailMorning, cfg.Privacy, cfg.QuietHours, cfg.Name)
		}

		if now, _ := orchestrator.LoadPolicy(b.Root); !reflect.DeepEqual(now, policy) {
			t.Errorf("%s changed the resources policy", call[0])
		}
	}

	// What programs here could safely do before, they still do.
	for _, call := range [][2]string{
		{"/api/settings", `{"name":"Bob"}`},
		{"/api/settings", `{"wake_word":"Bob","always_speak":true}`},
		{"/api/settings", `{"goal_mode":false}`},
		{"/api/settings", `{"privacy":"private"}`},
		{"/api/settings", `{"quiet_hours":" 22:00 - 7:00 "}`},
		// The whole form sent back as it was read, as the page does.
		{"/api/settings", `{"name":"Bob","goal_mode":false,"privacy":"private","quiet_hours":"22:00-07:00","auto_model":true}`},
		{"/api/settings/mail-morning", `{"on":false}`},
	} {
		if status, said := barePost(t, ts.URL+call[0], call[1]); status != http.StatusOK {
			t.Errorf("%s %s is refused to a program now: %d %s", call[0], call[1], status, said)
		}
	}

	if cfg := b.Settings(); cfg.Name != "Bob" || cfg.WakeWord != "Bob" || !cfg.AlwaysSpeak || cfg.GoalMode {
		t.Errorf("the open fields were not saved: %+v", cfg)
	}

	// Narrowing is anybody's: privacy closed and goal mode switched off.
	if _, err := b.UsePrivacy("open"); err != nil {
		t.Fatal(err)
	}

	if _, err := b.ChangeConfig(func(cfg *config.Config) { cfg.GoalMode, cfg.MailMorning = true, true }); err != nil {
		t.Fatal(err)
	}

	for _, call := range [][2]string{
		{"/api/settings", `{"privacy":"research","goal_mode":false}`},
		{"/api/settings/mail-morning", `{"on":false}`},
	} {
		if status, said := barePost(t, ts.URL+call[0], call[1]); status != http.StatusOK {
			t.Errorf("%s %s narrows, and was refused: %d %s", call[0], call[1], status, said)
		}
	}

	if cfg := b.Settings(); cfg.Privacy != "research" || cfg.GoalMode || cfg.MailMorning {
		t.Errorf("narrowing was not kept: privacy %q, goal %v, mail %v", cfg.Privacy, cfg.GoalMode, cfg.MailMorning)
	}

	// And the window itself widens them as before.
	start()

	for _, call := range [][2]string{
		{"/api/settings", `{"goal_mode":true,"privacy":"open","quiet_hours":""}`},
		{"/api/settings/mail-morning", `{"on":true}`},
	} {
		send(t, ts.URL+call[0], call[1])
	}

	if cfg := b.Settings(); !cfg.GoalMode || cfg.Privacy != "open" || cfg.QuietHours != "" || !cfg.MailMorning {
		t.Errorf("the window could not widen them: %+v", cfg)
	}

	wanted := policy
	wanted.Budget.MonthlyAPI = 7

	raw, _ := json.Marshal(wanted)
	send(t, ts.URL+"/api/resources/policy", string(raw))

	if now, _ := orchestrator.LoadPolicy(b.Root); now.Budget.MonthlyAPI != 7 {
		t.Errorf("the window could not set the resources policy: %+v", now.Budget)
	}
}

func TestTheResourcesPolicyIsTheWindowsOwn(t *testing.T) {
	if !listed(fromTheWindowOnly, "/api/resources/policy") {
		t.Error("/api/resources/policy is not the window's own")
	}
}
