package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// llama3.2:3b, asked how much a bookkeeper costs a month, wrote for an hour
// and fifty-five minutes, until it was stopped (27.12.2026): with no limit
// given, Ollama forgets the beginning when the window is full and goes on.
// Past its window an answer no longer knows the question, so it ends there.
func TestAnAnswerEndsAtTheLatestWithItsWindow(t *testing.T) {
	var asked struct {
		Options map[string]float64 `json:"options"`
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Options = nil
		json.NewDecoder(r.Body).Decode(&asked)
		io.WriteString(w, `{"message":{"role":"assistant","content":"ok"},"done":true}`+"\n")
	}))
	defer server.Close()

	o := NewOllama(server.URL, "llama3.2:3b", "bge-m3")

	for name, ask := range map[string]func(Request) error{
		"at once":  func(r Request) error { _, err := o.Chat(context.Background(), r); return err },
		"streamed": func(r Request) error { _, err := o.ChatStream(context.Background(), r, func(string) {}); return err },
	} {
		req := Request{Messages: []Message{{Role: RoleUser, Content: "How much?"}}}

		if err := ask(req); err != nil {
			t.Fatal(err)
		}

		if n := asked.Options["num_predict"]; n <= 0 || n != asked.Options["num_ctx"] {
			t.Errorf("%s: an answer of %v tokens in a window of %v", name, n, asked.Options["num_ctx"])
		}

		// A limit of the caller's own stays.
		req.MaxTokens = 90

		if err := ask(req); err != nil || asked.Options["num_predict"] != 90 {
			t.Errorf("%s: %v (%v)", name, asked.Options, err)
		}
	}
}

// And the one who asked is told that it was cut there, when the limit was not
// theirs.
func TestAnAnswerCutAtItsWindowSaysSo(t *testing.T) {
	why := "length"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"message":{"role":"assistant","content":"ok"},"done":true,"done_reason":"`+why+`"}`+"\n")
	}))
	defer server.Close()

	o := NewOllama(server.URL, "llama3.2:3b", "bge-m3")

	for _, c := range []struct {
		why   string
		most  int
		ended bool
	}{{"length", 0, true}, {"length", 90, false}, {"stop", 0, false}} {
		why = c.why
		req := Request{MaxTokens: c.most, Messages: []Message{{Role: RoleUser, Content: "How much?"}}}

		whole, err := o.Chat(context.Background(), req)
		if err != nil || whole.OutOfRoom != c.ended {
			t.Errorf("%+v at once: %v (%v)", c, whole.OutOfRoom, err)
		}

		streamed, err := o.ChatStream(context.Background(), req, func(string) {})
		if err != nil || streamed.OutOfRoom != c.ended {
			t.Errorf("%+v streamed: %v (%v)", c, streamed.OutOfRoom, err)
		}
	}
}
