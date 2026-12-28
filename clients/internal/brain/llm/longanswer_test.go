package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// endless is a model that lost its way: it writes until nobody reads.
func endless(t *testing.T, each time.Duration) (server *httptest.Server, left chan struct{}) {
	t.Helper()

	left = make(chan struct{}, 1)

	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read whole, or the server does not notice that nobody listens.
		io.Copy(io.Discard, r.Body)

		for i := 0; r.Context().Err() == nil && i < 1_000_000; i++ {
			fmt.Fprintf(w, `{"message":{"role":"assistant","content":"again "},"done":false}`+"\n")
			w.(http.Flusher).Flush()

			if each > 0 {
				select {
				case <-time.After(each):
				case <-r.Context().Done():
				}
			}
		}

		left <- struct{}{}
	}))

	t.Cleanup(server.Close)

	return server, left
}

/*
 * One answer has an end (walk of 2.0.9: a mail in Bulgarian ran on for 47
 * minutes, the whole window of llama3.2:3b). It is as many words as anybody
 * reads, what was written is kept, it is said to be cut, and the model is let
 * go of.
 */
func TestOneAnswerCannotRunOn(t *testing.T) {
	server, left := endless(t, 0)
	o := NewOllama(server.URL, "llama3.2:3b", "bge-m3")

	heard := 0

	answer, err := o.ChatStream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Content: "Напиши писмо"}}}, func(string) { heard++ })
	if err != nil {
		t.Fatal(err)
	}

	if n := strings.Count(answer.Content, "again "); n != AnswerTokens || heard != n || !answer.OutOfRoom {
		t.Errorf("%d pieces written, %d shown, said to be cut: %v", n, heard, answer.OutOfRoom)
	}

	select {
	case <-left:
	case <-time.After(10 * time.Second):
		t.Error("the model goes on writing")
	}
}

// On a slow computer the time ends it.
func TestASlowAnswerEndsByItsTime(t *testing.T) {
	was := answerTime
	answerTime = 300 * time.Millisecond

	t.Cleanup(func() { answerTime = was })

	for name, each := range map[string]time.Duration{"slowly": 40 * time.Millisecond} {
		server, _ := endless(t, each)
		o := NewOllama(server.URL, "llama3.2:3b", "bge-m3")

		started := time.Now()

		answer, err := o.ChatStream(context.Background(), Request{}, nil)
		if err != nil || !answer.OutOfRoom || !strings.HasPrefix(answer.Content, "again ") || time.Since(started) > 20*time.Second {
			t.Errorf("%s: %q, cut %v (%v) after %v", name, answer.Content, answer.OutOfRoom, err, time.Since(started))
		}
	}
}

// What is not an answer in words is left alone: the reading before the first
// word, a call, a limit of the caller's own, and a turn that was stopped.
func TestTheLimitIsForAnswersInWords(t *testing.T) {
	was := answerTime
	answerTime = 200 * time.Millisecond

	t.Cleanup(func() { answerTime = was })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(500 * time.Millisecond)
		io.WriteString(w, `{"message":{"role":"assistant","content":"","tool_calls":[{"function":{"name":"write_file","arguments":{"path":"/a"}}}]},"done":false}`+"\n")
		w.(http.Flusher).Flush()
		time.Sleep(500 * time.Millisecond)
		io.WriteString(w, `{"message":{"role":"assistant","content":""},"done":true,"done_reason":"stop"}`+"\n")
	}))
	defer server.Close()

	answer, err := NewOllama(server.URL, "llama3.2:3b", "bge-m3").ChatStream(context.Background(), Request{}, nil)
	if err != nil || answer.OutOfRoom || len(answer.ToolCalls) != 1 {
		t.Errorf("a call after a long reading: %+v (%v)", answer, err)
	}

	slow, _ := endless(t, 20*time.Millisecond)
	o := NewOllama(slow.URL, "llama3.2:3b", "bge-m3")

	ctx, stop := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer stop()

	// Longer than the time, and ended by the caller: an error, as before.
	if answer, err := o.ChatStream(ctx, Request{MaxTokens: 90}, nil); err == nil {
		t.Errorf("a limit of the caller's own: %+v", answer)
	}

	// A file the model writes as a call in text is as long as it is.
	long, _ := json.Marshal("```json\n" + strings.Repeat("x", 40))
	n := 0

	text := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for ; n < AnswerTokens+50; n++ {
			said := []byte(`"x"`)
			if n == 0 {
				said = long
			}

			fmt.Fprintf(w, `{"message":{"role":"assistant","content":%s},"done":false}`+"\n", said)
		}

		io.WriteString(w, `{"done":true,"done_reason":"stop"}`+"\n")
	}))
	defer text.Close()

	answerTime = time.Minute

	if answer, err := NewOllama(text.URL, "llama3.2:3b", "bge-m3").ChatStream(context.Background(), Request{}, nil); err != nil || answer.OutOfRoom || len(answer.Content) < AnswerTokens+50 {
		t.Errorf("a call written as text was cut at %d (%v)", len(answer.Content), err)
	}
}

// A call that the model writes after a sentence is not thrown away: whole, in
// pieces of text, and as a real one that comes long after the words (review 1
// of 2.1). Ollama says nothing while a call is being written.
func TestACallBehindASentenceIsNotCut(t *testing.T) {
	was := answerTime
	answerTime = 100 * time.Millisecond

	t.Cleanup(func() { answerTime = was })

	for name, start := range map[string]string{
		"in a fence":       "Sure, I'll write it.\n\n```json\n",
		"on its own line":  "Sure, I'll write it.\n",
		"after some words": "```\nold\n```\nand now:\n",
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			say := func(s string) {
				said, _ := json.Marshal(s)
				fmt.Fprintf(w, `{"message":{"role":"assistant","content":%s},"done":false}`+"\n", said)
				w.(http.Flusher).Flush()
			}

			say(start + `{"name":"write_file","arguments":{"path":"/a","content":"`)
			time.Sleep(200 * time.Millisecond)

			for range 5000 {
				say("x ")
			}

			say(`"}}`)
			io.WriteString(w, `{"done":true,"done_reason":"stop"}`+"\n")
		}))

		answer, err := NewOllama(server.URL, "llama3.2:3b", "bge-m3").ChatStream(context.Background(), Request{}, nil)
		server.Close()

		if err != nil || answer.OutOfRoom || !strings.HasSuffix(answer.Content, strings.Repeat("x ", 5000)+`"}}`) {
			t.Errorf("%s: cut %v at %d (%v)", name, answer.OutOfRoom, len(answer.Content), err)
		}
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"message":{"role":"assistant","content":"I'll save it."},"done":false}`+"\n")
		w.(http.Flusher).Flush()
		time.Sleep(400 * time.Millisecond)
		io.WriteString(w, `{"message":{"role":"assistant","content":"","tool_calls":[{"function":{"name":"write_file","arguments":{"path":"/a"}}}]},"done":false}`+"\n")
		io.WriteString(w, `{"done":true,"done_reason":"stop"}`+"\n")
	}))
	defer server.Close()

	answer, err := NewOllama(server.URL, "llama3.2:3b", "bge-m3").ChatStream(context.Background(), Request{}, nil)
	if err != nil || answer.OutOfRoom || len(answer.ToolCalls) != 1 {
		t.Errorf("a real call: %+v (%v)", answer, err)
	}
}
