package brain

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/store"
)

// seesItsTools is a model that notes whether it was offered tools, and
// asks for one of them when it was.
type seesItsTools struct {
	offered []int
	names   map[string]bool
	asked   bool
	told    string
}

func (*seesItsTools) Name() string                   { return "sees-its-tools" }
func (*seesItsTools) Available(context.Context) bool { return true }

func (m *seesItsTools) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	m.offered = append(m.offered, len(req.Tools))

	for _, spec := range req.Tools {
		m.names[spec.Name] = true
	}

	if m.asked || !m.names["todo"] {
		for _, msg := range req.Messages {
			if msg.Role == llm.RoleTool {
				m.told = msg.Content
			}
		}

		return llm.Response{Content: "Done."}, nil
	}

	m.asked = true

	return llm.Response{Content: "Doing it.", ToolCalls: []llm.ToolCall{{
		ID: "c1", Name: "todo", Arguments: json.RawMessage(`{"action":"add","text":"Buy paper for the printer"}`),
	}}}, nil
}

/*
 * "Choose the model automatically" switched off pins one model for every
 * turn. It is the working model, the one that uses the tools: a turn must
 * be offered them exactly as it is with the switch on. From 0.2.0 to
 * 1.7.0 the pinned choice was handed over without them, so an assistant
 * with the switch off could answer and could do nothing: no file, no
 * to-do, no mail, and no word of why.
 */
func TestAPinnedModelIsOfferedItsTools(t *testing.T) {
	for _, auto := range []bool{true, false} {
		name := "chosen automatically"
		if !auto {
			name = "pinned by the switch"
		}

		t.Run(name, func(t *testing.T) {
			root := t.TempDir()

			db, err := store.Open(filepath.Join(root, "brain.sqlite"))
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { db.Close() })

			cfg := config.Default()
			cfg.Owner = "Alex"
			cfg.AutoModel = auto

			b := New(db, cfg, root, filepath.Join(root, "brain.sqlite"), slog.New(slog.NewTextHandler(io.Discard, nil)))

			// The choice itself, as the loop asks for it.
			if choice := b.Agent.Model("Put paper for the printer on my to-do list."); !choice.Tools {
				t.Errorf("the model for a turn that does something is handed over without its tools: %+v", choice)
			}

			// And a whole turn through the loop: the tools reach the model,
			// and what it asks for is carried out.
			conv, err := db.NewConversation("a to-do")
			if err != nil {
				t.Fatal(err)
			}

			model := &seesItsTools{names: map[string]bool{}}

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			if _, err := b.Agent.Run(ctx, conv, model, []llm.Message{{Role: llm.RoleUser, Content: "Put paper for the printer on my to-do list."}}); err != nil {
				t.Fatalf("the turn failed: %v", err)
			}

			if len(model.offered) == 0 || model.offered[0] == 0 || !model.names["todo"] {
				t.Fatalf("the model was offered %v tools in its calls, the to-do list among them: %v", model.offered, model.names["todo"])
			}

			todos, err := db.Todos("", false)
			if err != nil {
				t.Fatal(err)
			}

			if !model.asked || len(todos) != 1 {
				t.Errorf("asked for the tool: %v; on the list: %+v; the tool said %q", model.asked, todos, model.told)
			}
		})
	}
}
