package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/orchestrator"
	"pn-scripts-assistant/internal/brain/server"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/terms"
	"pn-scripts-assistant/internal/preflight"
	"pn-scripts-assistant/internal/setup"
)

/*
 * A start of the program downloads no model by itself (26.12.2026: until
 * 2.0.5 every start fetched the memory's model and the one that answers when
 * they were missing, up to 6 GB, without asking). What was pressed for and
 * cut short goes on elsewhere, and only that (server.GoOnDownloading). A
 * model that is installed is still used in place of one that has gone.
 */
func TestAStartDownloadsNoModelNobodyPressedFor(t *testing.T) {
	moveHome(t)

	for _, c := range []struct {
		name  string
		here  string // the models Ollama has
		wants string // the model it then answers with
	}{
		{"nothing is here", ``, "llama3.2:3b"},
		{"another model is here", `{"name":"bge-m3:latest"},{"name":"mistral:7b"}`, "mistral:7b"},
		{"the model is here", `{"name":"mistral:7b"},{"name":"llama3.2:3b"}`, "llama3.2:3b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var (
				mu     sync.Mutex
				pulled []string
			)

			// Ollama and the registry in one: every model there is, small.
			ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/api/pull":
					raw, _ := io.ReadAll(r.Body)

					mu.Lock()
					for _, m := range []string{"bge-m3", "llama3.2:3b", "mistral:7b"} {
						if strings.Contains(string(raw), `"`+m+`"`) {
							pulled = append(pulled, m)
						}
					}
					mu.Unlock()

					io.WriteString(w, `{"status":"success"}`)
				case r.URL.Path == "/api/tags":
					io.WriteString(w, `{"models":[`+c.here+`]}`)
				case strings.HasPrefix(r.URL.Path, "/v2/"):
					io.WriteString(w, `{"config":{"size":1,"digest":"sha256:0"},"layers":[{"size":1000,"digest":"sha256:0"}]}`)
				default:
					io.WriteString(w, `{}`)
				}
			}))
			defer ollama.Close()

			was := orchestrator.Registry
			orchestrator.Registry = ollama.URL
			defer func() { orchestrator.Registry = was }()

			root := t.TempDir()

			cfg, err := config.Load(root)
			if err != nil {
				t.Fatal(err)
			}

			cfg.OllamaURL, cfg.OllamaModel, cfg.EmbedModel = ollama.URL, "llama3.2:3b", "bge-m3"

			db, err := store.Open(filepath.Join(root, "brain.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()

			if _, err := terms.Accept(root, terms.Version, "en", time.Now()); err != nil {
				t.Fatal(err)
			}

			log := slog.New(slog.NewTextHandler(io.Discard, nil))
			b := brain.New(db, cfg, root, filepath.Join(root, "brain.sqlite"), log)

			makeSureOfTheModels(b, cfg, log)(context.Background())
			time.Sleep(1500 * time.Millisecond)

			mu.Lock()
			defer mu.Unlock()

			if len(pulled) != 0 {
				t.Errorf("the start downloaded %v, and nobody pressed for it", pulled)
			}

			if got := b.Settings().OllamaModel; got != c.wants {
				t.Errorf("it answers with %q, want %q", got, c.wants)
			}
		})
	}
}

// Setup opens by itself on a new brain and when something is missing, but not
// for somebody who chose to go on without the download.
func TestSetupStaysClosedForWhoLeftTheDownloadForLater(t *testing.T) {
	moveHome(t)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("OLLAMA_BASE_URL", "http://127.0.0.1:9")

	for _, c := range []struct {
		done, later, opens bool
	}{
		{false, false, true}, {true, false, true}, {true, true, false}, {false, true, true},
	} {
		cfg := config.Default()
		cfg.SetupDone, cfg.ModelLater = c.done, c.later

		if got := opensSetup(cfg); got != c.opens {
			t.Errorf("done %v, later %v: setup opens %v, want %v", c.done, c.later, got, c.opens)
		}
	}
}

// Setup asks the Ollama that the settings name, on another computer for one:
// it opened at every second start and offered what was there already.
func TestSetupAsksTheOllamaOfTheSettings(t *testing.T) {
	t.Setenv("OLLAMA_BASE_URL", "")
	t.Cleanup(func() { preflight.AskOllamaAt("") })

	at := filepath.Join(t.TempDir(), "brain.conf")
	if err := os.WriteFile(at, []byte("OLLAMA_BASE_URL=http://192.0.2.7:11434/\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	setupRemembersWith(at)

	if got := preflight.OllamaURL(); got != "http://192.0.2.7:11434" {
		t.Errorf("setup asks %s", got)
	}
}

// Setup stands beside the assistant only while one runs on this brain.
func TestSetupKnowsWhetherTheAssistantRuns(t *testing.T) {
	root := t.TempDir()

	if assistantRuns(root) {
		t.Error("nothing runs here")
	}

	lock, err := server.Claim(root)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()

	if !assistantRuns(root) {
		t.Error("the assistant holds this brain and is not seen")
	}
}

// A computer that shuts down during setup's download goes on with it at the
// next start; a window that somebody closes lets go of it.
func TestAShutdownIsNotAChangeOfMind(t *testing.T) {
	for _, shutdown := range []bool{true, false} {
		at := filepath.Join(t.TempDir(), "brain.conf")
		if err := os.WriteFile(at, []byte(config.DownloadPressedKey+"=bge-m3\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		srv, err := setup.New(at)
		if err != nil {
			t.Fatal(err)
		}

		ctx, stop := context.WithCancel(context.Background())
		if shutdown {
			stop()
		}

		putBack(ctx, srv, io.Discard)
		stop()

		cfg, err := config.LoadFrom(at)
		if err != nil {
			t.Fatal(err)
		}

		if goesOn := len(cfg.DownloadPressed) > 0; goesOn != shutdown {
			t.Errorf("shutting down %v: goes on %v", shutdown, goesOn)
		}
	}
}

// Setup seen through with "Continue without downloading" from the setup
// command: the program that starts after it does not open setup again.
func TestSetupSeenThroughByItsCommandIsNotOpenedAgain(t *testing.T) {
	root := t.TempDir()

	if err := os.WriteFile(config.Path(root), []byte(config.ModelLaterKey+"=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := setupIsDone(root); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if !cfg.SetupDone || opensSetup(cfg) {
		t.Errorf("seen through %v, and setup opens again %v", cfg.SetupDone, opensSetup(cfg))
	}

	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}

	body := regexp.MustCompile(`(?s)\nfunc runSetup\(.*?\n}\n`).FindString(string(src))
	if done, starts := strings.Index(body, "setupIsDone("), strings.Index(body, "brain.Start()"); done < 0 || done > starts {
		t.Error("the setup command starts the program without recording that setup was seen through")
	}
}

// Setup closed with the terms not accepted ends the program, as the page
// says; closed after that, or seen through, it does not.
func TestTermsNotAcceptedEndTheProgram(t *testing.T) {
	root := t.TempDir()

	if !notAccepted(false, root) || notAccepted(true, root) {
		t.Error("closed with the terms not accepted, the program goes on")
	}

	if _, err := terms.Accept(root, terms.Version, "en", time.Now()); err != nil {
		t.Fatal(err)
	}

	if notAccepted(false, root) {
		t.Error("accepted, and setup closed later: the program ends")
	}

	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}

	body := regexp.MustCompile(`(?s)\nfunc runApp\(.*?\n}\n`).FindString(string(src))
	if !regexp.MustCompile(`(?s)runFirstRunSetup\(.*?notAccepted\(finished, root\.Path\) \{\s+return nil`).MatchString(body) {
		t.Error("the program does not ask whether the terms were accepted")
	}
}

// Told to end by a signal, setup's window asks what is being installed to end.
func TestASignalEndsWhatSetupInstalls(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{
		"putBack":          `ctx\.Err\(\) != nil \{\s+srv\.EndNow\(`,
		"runFirstRunSetup": `ctx\.Err\(\) != nil \{\s+srv\.EndNow\(`,
		"runSetup":         `(?s)signal\.NotifyContext\(.*runFirstRunSetup\(ctx,`,
	} {
		body := regexp.MustCompile(`(?s)\nfunc ` + name + `\(.*?\n}\n`).FindString(string(src))
		if !regexp.MustCompile(want).MatchString(body) {
			t.Errorf("%s does not", name)
		}
	}
}
