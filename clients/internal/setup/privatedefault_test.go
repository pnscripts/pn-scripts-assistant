package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
)

/*
 * Private by default in setup (1.6.0, ADR 0011): the recommended answer to
 * "what may leave this machine" is a new brain's own, private; a file setup
 * starts is a new one and says so; a file from an earlier version keeps what
 * it meant; and a key for a paid service is said to be unused while privacy
 * keeps the answering model here, rather than found out at the first
 * question.
 */

func noPrivacySet(t *testing.T) {
	t.Helper()

	for _, key := range []string{"BRAIN_PRIVACY", "BRAIN_PROFILE_TO_HOSTED", "BRAIN_FREEDOM",
		"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "OPENROUTER_API_KEY"} {
		t.Setenv(key, "")
	}
}

func TestSetupRecommendsPrivateAndStartsAPrivateFile(t *testing.T) {
	noPrivacySet(t)

	for _, want := range []string{
		`RECOMMENDED = {freedom: "granted", privacy: "private"}`,
		`privacySaving || state.privacy || "private"`,
	} {
		if !strings.Contains(setupPage, want) {
			t.Errorf("the page does not say %s", want)
		}
	}

	server, envPath := startServer(t)

	// A first start: no settings file yet.
	if err := os.Remove(envPath); err != nil {
		t.Fatal(err)
	}

	if state := getJSON(t, server.URL()+"/state"); state["privacy"] != "private" {
		t.Errorf("a new setup reads privacy as %v, want private", state["privacy"])
	}

	// Something else is written first, as when nobody touches the privacy
	// step: the file setup starts is a new one, and stays private at every
	// later reading.
	if got := postJSON(t, server.URL()+"/freedom", `{"level":"ask"}`); got["ok"] != true {
		t.Fatalf("freedom was not saved: %v", got)
	}

	raw, _ := os.ReadFile(envPath)
	if !strings.Contains(string(raw), config.PrivateByDefaultKey+"=1") {
		t.Errorf("the file setup started does not carry the mark of a new one:\n%s", raw)
	}

	for round := 1; round <= 2; round++ {
		cfg, err := config.LoadFrom(envPath)
		if err != nil {
			t.Fatal(err)
		}

		if cfg.Privacy != "private" || cfg.ProfileToHosted {
			t.Fatalf("load %d: a file setup started reads as privacy %q, profile %v; want private, false",
				round, cfg.Privacy, cfg.ProfileToHosted)
		}
	}

	raw, _ = os.ReadFile(envPath)
	if strings.Contains(string(raw), "BRAIN_PRIVACY=open") {
		t.Errorf("open was written into a new file:\n%s", raw)
	}
}

// A file an earlier version left, with no privacy line: it meant open, and
// setup, run again on it, shows and keeps that.
func TestSetupKeepsWhatAnOlderFileMeant(t *testing.T) {
	noPrivacySet(t)

	server, envPath := startServer(t)

	old := config.OpenedKey + "=1\n" + config.FreedomChosenKey + "=0\nBRAIN_NAME=Ada\n"
	if err := os.WriteFile(envPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	if state := getJSON(t, server.URL()+"/state"); state["privacy"] != "open" {
		t.Errorf("setup shows an older brain that was open as %v", state["privacy"])
	}

	if got := postJSON(t, server.URL()+"/freedom", `{"level":"ask"}`); got["ok"] != true {
		t.Fatalf("freedom was not saved: %v", got)
	}

	cfg, err := config.LoadFrom(envPath)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Privacy != "open" || !cfg.ProfileToHosted {
		t.Errorf("after setup wrote something else the older brain reads as %q, %v; it was open, true",
			cfg.Privacy, cfg.ProfileToHosted)
	}
}

func TestAKeyForAPaidServiceIsSaidToBeUnusedWhilePrivacyKeepsTheModelHere(t *testing.T) {
	noPrivacySet(t)

	server, envPath := startServer(t)

	if err := os.Remove(envPath); err != nil {
		t.Fatal(err)
	}

	if state := getJSON(t, server.URL()+"/state"); state["paid_held"] != false {
		t.Errorf("with no key the page is told a paid service is held back: %v", state["paid_held"])
	}

	if got := postJSON(t, server.URL()+"/api-key", `{"provider":"anthropic","key":"sk-ant-api03-`+strings.Repeat("a", 40)+`"}`); got["ok"] != true {
		t.Fatalf("the key was not saved: %v", got)
	}

	state := getJSON(t, server.URL()+"/state")
	if state["has_api_key"] != true || state["paid_held"] != true || state["privacy"] != "private" {
		t.Fatalf("a key on a private brain: has_api_key %v, paid_held %v, privacy %v; want true, true, private",
			state["has_api_key"], state["paid_held"], state["privacy"])
	}

	// Saving the key opened nothing.
	raw, _ := os.ReadFile(envPath)
	if strings.Contains(string(raw), "BRAIN_PRIVACY=open") {
		t.Errorf("saving a key opened privacy:\n%s", raw)
	}

	for _, mode := range []string{"research", "open"} {
		if got := postJSON(t, server.URL()+"/privacy", `{"mode":"`+mode+`"}`); got["ok"] != true {
			t.Fatalf("%s was not saved: %v", mode, got)
		}

		want := mode != "open"

		if state := getJSON(t, server.URL()+"/state"); state["paid_held"] != want {
			t.Errorf("privacy %s: paid_held %v, want %v", mode, state["paid_held"], want)
		}
	}

	// And the page says it where the choice is made and where the brain
	// is counted as there.
	for _, want := range []string{
		`id="leave-held"`,
		`state.has_api_key && !state.paid_held`,
		"is not used while this is set to",
	} {
		if !strings.Contains(setupPage, want) {
			t.Errorf("the page does not have %s", want)
		}
	}
}

// A part that needs the administrator password says so on its card, and
// that it is optional: nobody meets a password prompt they were not told
// about, and nobody thinks the first answer waits on it.
func TestAPartThatNeedsThePasswordSaysSoOnItsCard(t *testing.T) {
	for _, want := range []string{
		`r.needs_password`,
		"Optional. Installing it needs the administrator password",
		"some need the administrator password",
	} {
		if !strings.Contains(setupPage, want) {
			t.Errorf("the page does not have %q", want)
		}
	}
}

/*
 * Where the older file could not be weighed in place (its folder does not
 * let a new file be made beside it) setup still writes into the file
 * itself. It then wrote the mark of a new file without the meaning of the
 * old one, and an open brain became a private one.
 */
func TestSetupWritesWhatAnOlderFileMeantWhenTheUpgradeCouldNot(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes into any folder")
	}

	noPrivacySet(t)

	server, envPath := startServer(t)

	old := config.OpenedKey + "=1\n" + config.FreedomChosenKey + "=0\nBRAIN_NAME=Ada\n"
	if err := os.WriteFile(envPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Dir(envPath)

	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { os.Chmod(dir, 0o755) })

	if got := postJSON(t, server.URL()+"/freedom", `{"level":"ask"}`); got["ok"] != true {
		t.Fatalf("freedom was not saved: %v", got)
	}

	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(envPath)

	cfg, err := config.LoadFrom(envPath)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Privacy != "open" || !cfg.ProfileToHosted {
		t.Errorf("the older brain reads as %q, %v; it was open, true. The file:\n%s", cfg.Privacy, cfg.ProfileToHosted, raw)
	}
}

/*
 * A brain from before 1.6.0 with no settings file at all (its settings
 * were in the environment): setup opens by itself for it, and whatever is
 * chosen there starts a file. That file must say what the brain meant, or
 * the first choice in setup made an open brain private.
 */
func TestSetupStartingAFileForABrainFromBeforeWritesWhatItMeant(t *testing.T) {
	noPrivacySet(t)

	server, envPath := startServer(t)

	os.Remove(envPath)

	if err := os.WriteFile(filepath.Join(filepath.Dir(envPath), "brain.sqlite"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if state := getJSON(t, server.URL()+"/state"); state["privacy"] != "open" {
		t.Errorf("setup shows a brain from before with no file as %v", state["privacy"])
	}

	if got := postJSON(t, server.URL()+"/freedom", `{"level":"ask"}`); got["ok"] != true {
		t.Fatalf("freedom was not saved: %v", got)
	}

	raw, _ := os.ReadFile(envPath)

	cfg, err := config.LoadFrom(envPath)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Privacy != "open" || !cfg.ProfileToHosted {
		t.Errorf("after the first choice in setup the brain reads as %q, %v; it was open, true. The file:\n%s",
			cfg.Privacy, cfg.ProfileToHosted, raw)
	}
}
