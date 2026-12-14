package setup

import (
	"os"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
)

/*
 * Asking by default in setup (1.6.0, ADR 0009): the recommended choice is a
 * new brain's own („За новото“), „Само за важното“ is offered, a choice
 * made here is written as a choice, and a file setup starts carries the mark
 * that it is not an old one, so the brain does not owe a notice it has no
 * reason to give.
 */
func TestSetupRecommendsAskingAndWritesAChoiceAsOne(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "")

	for _, want := range []string{
		`RECOMMENDED = {freedom: "granted", privacy: "private"}`, // privacy: ADR 0011
		`{level: "important"`,
	} {
		if !strings.Contains(setupPage, want) {
			t.Errorf("the page does not say %s", want)
		}
	}

	server, envPath := startServer(t)

	// A first start: no settings file yet, and something else written
	// first. The file setup starts is a new one, not an old one.
	if err := os.Remove(envPath); err != nil {
		t.Fatal(err)
	}
	if got := postJSON(t, server.URL()+"/privacy", `{"mode":"research"}`); got["ok"] != true {
		t.Fatalf("privacy was not saved: %v", got)
	}

	cfg, err := config.LoadFrom(envPath)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Freedom != "granted" || cfg.AskingChanged || cfg.FreedomChosen {
		t.Errorf("a file setup started reads as %q, notice %v, chosen %v", cfg.Freedom, cfg.AskingChanged, cfg.FreedomChosen)
	}

	if state := getJSON(t, server.URL()+"/state"); state["freedom"] != "granted" {
		t.Errorf("setup shows a new brain as %v", state["freedom"])
	}

	for _, level := range []string{"important", "everything"} {
		if got := postJSON(t, server.URL()+"/freedom", `{"level":"`+level+`"}`); got["ok"] != true {
			t.Fatalf("%s was not saved: %v", level, got)
		}

		cfg, err = config.LoadFrom(envPath)
		if err != nil {
			t.Fatal(err)
		}

		if cfg.Freedom != level || !cfg.FreedomChosen || cfg.AskingChanged {
			raw, _ := os.ReadFile(envPath)
			t.Errorf("chose %s in setup: %q, chosen %v, notice %v\n%s", level, cfg.Freedom, cfg.FreedomChosen, cfg.AskingChanged, raw)
		}
	}
}
