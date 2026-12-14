package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

/*
 * What a call cost is read from Ollama's own answer, on both paths.
 *
 * How much of the prompt was read again and how long that took is the one
 * measure of whether the start of the prompt was kept between two turns
 * (docs/decisions/0012). Ollama says it in the last piece of an answer; a
 * client that drops it leaves only a stopwatch, which cannot tell reading
 * the prompt from writing the answer.
 */
func TestWhatACallCostIsReadFromOllama(t *testing.T) {
	const cost = `"prompt_eval_count":1234,"prompt_eval_duration":5600000000,` +
		`"eval_count":21,"eval_duration":7000000000,"load_duration":900000000`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Both shapes carry the same numbers; which one is asked for is told
		// by the request, which the two paths set themselves.
		var body struct {
			Stream bool `json:"stream"`
		}

		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}

		if body.Stream {
			fmt.Fprintln(w, `{"message":{"role":"assistant","content":"Hel"},"done":false}`)
			fmt.Fprintln(w, `{"message":{"role":"assistant","content":"lo"},"done":false}`)
			fmt.Fprintln(w, `{"message":{"role":"assistant","content":""},"done":true,`+cost+`}`)

			return
		}

		fmt.Fprintln(w, `{"model":"m","message":{"role":"assistant","content":"Hello"},"done":true,`+cost+`}`)
	}))
	defer server.Close()

	o := NewOllama(server.URL, "m", "e")
	ask := Request{Messages: []Message{{Role: RoleUser, Content: "hello"}}}

	whole, err := o.Chat(context.Background(), ask)
	if err != nil {
		t.Fatal(err)
	}

	streamed, err := o.ChatStream(context.Background(), ask, nil)
	if err != nil {
		t.Fatal(err)
	}

	want := Reading{
		PromptTokens: 1234, PromptTime: 5600 * time.Millisecond,
		AnswerTokens: 21, AnswerTime: 7 * time.Second,
		LoadTime: 900 * time.Millisecond,
	}

	if whole.Reading != want {
		t.Errorf("the whole answer's cost was read as %+v, want %+v", whole.Reading, want)
	}

	if streamed.Reading != want {
		t.Errorf("the streamed answer's cost was read as %+v, want %+v", streamed.Reading, want)
	}

	if streamed.Content != "Hello" {
		t.Errorf("the streamed answer is %q", streamed.Content)
	}
}
