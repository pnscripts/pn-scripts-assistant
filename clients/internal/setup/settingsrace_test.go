package setup

import (
	"os"
	"strings"
	"sync"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
)

/*
 * A setting saved while the page asks how things stand never changes
 * another setting.
 *
 * The page asks for the state every second or two, and reading the
 * settings also brings an older file up to date (ADR 0007: a file without
 * the mark is "opened up", its freedom written as "everything"). The file
 * used to be written in place: emptied, then filled. A reading that fell
 * between the two saw a file with no mark in it, took it for an old one
 * and wrote "everything" into the settings of a new install, which then
 * acted without asking although nobody chose that (seen 14.12.2026 in one
 * of four walks of the wizard, after the language switch added a save on
 * the first step).
 */
func TestASaveBesideAReadingNeverOpensANewInstallUp(t *testing.T) {
	t.Setenv("BRAIN_FREEDOM", "")
	t.Setenv(config.InterfaceLanguageSetting, "")

	server, envPath := startServer(t)

	// A new install: no settings file until setup writes its first line.
	if err := os.Remove(envPath); err != nil {
		t.Fatal(err)
	}

	if err := server.saveWizardLanguage(bulgarian); err != nil {
		t.Fatal(err)
	}

	var (
		wg      sync.WaitGroup
		stop    = make(chan struct{})
		unknown = make(chan string, 1)
	)

	for reader := 0; reader < 4; reader++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for {
				select {
				case <-stop:
					return
				default:
				}

				// What /state does on every question of the page.
				if got := server.wizardLanguage(); got != bulgarian && got != english {
					select {
					case unknown <- got:
					default:
					}
				}
			}
		}()
	}

	for round := 0; round < 400; round++ {
		language := bulgarian
		if round%2 == 1 {
			language = english
		}

		if err := server.saveWizardLanguage(language); err != nil {
			t.Fatal(err)
		}
	}

	close(stop)
	wg.Wait()

	select {
	case got := <-unknown:
		t.Errorf("a reading beside a save saw no language at all (%q): it read a half-written file", got)
	default:
	}

	data, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "BRAIN_FREEDOM=") && line != "BRAIN_FREEDOM=" {
			t.Errorf("saving the language wrote %q into a new install", line)
		}
	}

	cfg, err := config.LoadFrom(envPath)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Freedom != config.Default().Freedom {
		t.Errorf("a new install is left with freedom %q, want the default %q", cfg.Freedom, config.Default().Freedom)
	}

	if cfg.InterfaceLanguage != english {
		t.Errorf("the last language saved is %q, want en", cfg.InterfaceLanguage)
	}
}
