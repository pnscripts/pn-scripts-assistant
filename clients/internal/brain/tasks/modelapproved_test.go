package tasks

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"pn-scripts-assistant/internal/brain/catalogue"
	"pn-scripts-assistant/internal/brain/orchestrator"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * A project downloads the model its proposal named and its owner approved,
 * and no other: until 2.0.5 one found missing later was downloaded without a
 * word before it (26.12.2026).
 */
func TestAProjectDownloadsOnlyTheModelItsOwnerApproved(t *testing.T) {
	t.Setenv("PN_TEST_LIBRARY", "1")

	for _, c := range []struct {
		name     string
		approved string
		goal     bool
		pulls    bool
	}{
		{"nothing approved", "", false, false},
		{"another model approved", "some-coder:7b", false, false},
		{"this model approved", "tiny-coder:1b", false, true},
		{"goal mode, whose own yes covers it", "", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var (
				mu     sync.Mutex
				pulled []string
			)

			ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/api/pull":
					raw, _ := io.ReadAll(r.Body)

					mu.Lock()
					pulled = append(pulled, string(raw))
					mu.Unlock()

					io.WriteString(w, `{"error":"the stand-in has no models"}`)
				case strings.HasPrefix(r.URL.Path, "/v2/"):
					io.WriteString(w, `{"config":{"size":1,"digest":"sha256:0"},"layers":[{"size":1000,"digest":"sha256:0"}]}`)
				default:
					io.WriteString(w, `{"models":[]}`)
				}
			}))
			defer ollama.Close()

			was := orchestrator.Registry
			orchestrator.Registry = ollama.URL
			t.Cleanup(func() { orchestrator.Registry = was })

			con, db, _ := newConductor(t, &scripted{})

			con.Orchestrator = orchestrator.New(orchestrator.Sources{DB: db, OllamaURL: ollama.URL,
				Library: func(context.Context) ([]catalogue.Model, error) {
					return []catalogue.Model{{Name: "tiny-coder", Sizes: []string{"1b"}, Can: []string{"tools"}}}, nil
				}})

			con.Agent.GoalMode = func() bool { return c.goal }

			var said []string

			con.Say = func(_ int64, line string) {
				mu.Lock()
				said = append(said, line)
				mu.Unlock()
			}

			how := writeStep(projectFor(t))
			if c.approved != "" {
				how.Evidence = []store.Evidence{{Kind: store.EvidenceApproval, Subject: ModelApproved + c.approved, OK: true}}
			}

			conv, _ := db.NewConversation("t")

			task, _, err := con.TakeWith(context.Background(), conv, "Make me a Tetris game", "scripted", true, how)
			if err != nil {
				t.Fatal(err)
			}

			done := settled(t, db, task.ID)

			mu.Lock()
			defer mu.Unlock()

			if (len(pulled) > 0) != c.pulls {
				t.Fatalf("it asked for %v; the task ended %s (%s)", pulled, done.State, done.Because)
			}

			if talk := strings.Join(said, " "); c.pulls && strings.Contains(talk, "as you approved") == c.goal {
				t.Errorf("goal mode %v, and it says %s", c.goal, talk)
			}

			if steps, _ := db.Steps(task.ID); !c.pulls && !strings.Contains(done.Because+fmt.Sprintf("%+v", steps), "without your word") {
				t.Errorf("it does not say what it needs: %s; %+v", done.Because, steps)
			}
		})
	}
}
