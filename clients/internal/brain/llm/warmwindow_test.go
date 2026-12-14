package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

/*
 * Loading a model ahead of a question does not change its window.
 *
 * Ollama loads a model again whenever the window it is asked with changes,
 * and what the model has already read is lost with the load. The call that
 * loads the model ahead of a turn, and the one that keeps it loaded every
 * few minutes, said no window at all, which Ollama reads as its own 4,096:
 * a model that had been answering with a window of 8,192 was loaded again
 * at 4,096 at the start of every turn, and again at 8,192 a moment later
 * by the turn itself. Measured on llama3.2:3b (docs/decisions/0012): two
 * loads a turn, and every turn read from its first token.
 *
 * So the call says the window the model already has.
 */
func TestWarmingAModelKeepsTheWindowItHas(t *testing.T) {
	type asked struct {
		model    string
		window   int
		said     bool
		messages int
	}

	var (
		mu  sync.Mutex
		got []asked
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string         `json:"model"`
			Options  map[string]any `json:"options"`
			Messages []any          `json:"messages"`
		}

		json.NewDecoder(r.Body).Decode(&body)

		window, said := body.Options["num_ctx"].(float64)

		mu.Lock()
		got = append(got, asked{body.Model, int(window), said, len(body.Messages)})
		mu.Unlock()

		json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]any{"role": "assistant", "content": "ok"},
			"done":    true,
		})
	}))
	defer server.Close()

	o := NewOllama(server.URL, "llama3.2:3b", "bge-m3")

	big := Request{Messages: []Message{
		{Role: RoleSystem, Content: strings.Repeat("who you are and what to do. ", 900)},
		{Role: RoleUser, Content: "say hello"},
	}}

	if _, err := o.Chat(context.Background(), big); err != nil {
		t.Fatal(err)
	}

	if err := o.Warm(context.Background()); err != nil {
		t.Fatal(err)
	}

	if err := o.WarmModel(context.Background(), "llama3.2:3b"); err != nil {
		t.Fatal(err)
	}

	// A model nothing has been asked of yet is loaded with the least
	// window, said in so many words: the same one its first small
	// question will ask with.
	if err := o.WarmModel(context.Background(), "qwen3:4b"); err != nil {
		t.Fatal(err)
	}

	if _, err := o.Chat(context.Background(), Request{Model: "qwen3:4b",
		Messages: []Message{{Role: RoleUser, Content: "hello"}}}); err != nil {
		t.Fatal(err)
	}

	if len(got) != 5 {
		t.Fatalf("%d requests", len(got))
	}

	turn := got[0].window
	if turn <= LeastRoom {
		t.Fatalf("the turn asked for a window of %d", turn)
	}

	for i, warm := range got[1:3] {
		if warm.messages != 0 {
			t.Errorf("warming %d asked the model something", i+1)
		}

		if !warm.said || warm.window != turn {
			t.Errorf("warming %d asked for a window of %d (said: %v); the model is loaded with %d, so it is loaded again and forgets what it read",
				i+1, warm.window, warm.said, turn)
		}
	}

	if !got[3].said || got[3].window != LeastRoom {
		t.Errorf("a model not asked anything yet was warmed with a window of %d (said: %v)", got[3].window, got[3].said)
	}

	if got[4].window != got[3].window {
		t.Errorf("its first small question asked for %d after it was warmed with %d", got[4].window, got[3].window)
	}

	// And warming does not make a window grow.
	if err := o.WarmModel(context.Background(), "qwen3:4b"); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	last := got[len(got)-1]
	mu.Unlock()

	if last.window != LeastRoom {
		t.Errorf("warming again asked for %d", last.window)
	}
}

// A copy of the connection that embeds with another model keeps what was
// learned of this computer and of each model's window, and is a copy: the
// two do not write into each other.
func TestACopyForAnotherMemoryModelKeepsTheWindows(t *testing.T) {
	o := NewOllama("http://127.0.0.1:1", "chat", "first")
	o.MostRoom = 8192
	o.KeepAlive = "7m"
	o.asked = map[string]int{"chat": 8192}

	c := o.RememberingWith("second")

	if c.EmbedModel() != "second" || o.EmbedModel() != "first" {
		t.Errorf("the copy embeds with %q and the first with %q", c.EmbedModel(), o.EmbedModel())
	}

	if c.BaseURL != o.BaseURL || c.ChatModel != "chat" || c.MostRoom != 8192 || c.KeepAlive != "7m" || c.HTTPClient != o.HTTPClient {
		t.Errorf("the copy is %+v", c)
	}

	if c.asked["chat"] != 8192 {
		t.Errorf("the copy was last asked with a window of %d for the chat model, the first with 8192", c.asked["chat"])
	}

	c.asked["chat"] = 12288

	if o.asked["chat"] != 8192 {
		t.Error("the copy writes into the first one's windows")
	}
}
