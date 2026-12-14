package preflight

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/ollamachild"
)

/*
 * theRealOllamaIsKeptAndStopped starts the real program the way the
 * assistant starts its own, hears it answer with the pinned version, and
 * stops it: nothing answers afterwards. No model is pulled.
 */
func theRealOllamaIsKeptAndStopped(t *testing.T, binary string) {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	address := "http://" + listener.Addr().String()
	listener.Close()

	t.Setenv("OLLAMA_MODELS", filepath.Join(t.TempDir(), "models"))

	keeper := &ollamachild.Keeper{StartWait: 2 * time.Minute}
	t.Cleanup(keeper.Stop)

	started, err := keeper.Start(binary, address)
	if err != nil || !started {
		t.Fatalf("the pinned Ollama was not started as the assistant's own: %v, %v", started, err)
	}

	resp, err := http.Get(address + "/api/version")
	if err != nil {
		t.Fatal(err)
	}

	said, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	resp.Body.Close()

	if !strings.Contains(string(said), `"`+pinnedNumber()+`"`) {
		t.Errorf("the running Ollama says %s, want version %s", said, pinnedNumber())
	}

	keeper.Stop()

	until := time.Now().Add(20 * time.Second)

	for ollamachild.Answering(address) {
		if time.Now().After(until) {
			t.Fatal("the Ollama the assistant started still answers 20 seconds after it was stopped")
		}

		time.Sleep(250 * time.Millisecond)
	}
}

/*
 * aModelAsksForAToolThrough runs the Ollama at binary on a loopback address
 * and a models folder of the test's own, pulls model into it, and has the
 * program's own Ollama client ask a question that only a tool can answer.
 *
 * A tool call is the thing a new Ollama is most likely to break for this
 * program: every turn offers tools, and the parsers that turn a model's text
 * into a call are rewritten from release to release (0.40.x changed the
 * qwen3.5 and phi4 ones). A version that answers in words but never calls a
 * tool would pass every other check here.
 */
func aModelAsksForAToolThrough(t *testing.T, binary, model string) {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	address := listener.Addr().String()
	listener.Close()

	env := append(os.Environ(),
		"OLLAMA_HOST="+address,
		"OLLAMA_MODELS="+filepath.Join(t.TempDir(), "models"),
		"HOME="+t.TempDir(),
	)

	var served bytes.Buffer

	serve := exec.Command(binary, "serve")
	serve.Env = env
	serve.Stdout, serve.Stderr = &served, &served

	if err := serve.Start(); err != nil {
		t.Fatal(err)
	}

	/*
	 * Stopped the way a person's Ctrl+C stops it, so that it stops the model
	 * runner it started too. A kill took only the server and left its
	 * llama-server running after the test (the first CI run's job ended by
	 * terminating it as an orphan).
	 */
	t.Cleanup(func() {
		ended := make(chan struct{})

		go func() {
			serve.Wait()
			close(ended)
		}()

		serve.Process.Signal(os.Interrupt)

		select {
		case <-ended:
		case <-time.After(15 * time.Second):
			t.Error("the pinned Ollama did not stop within 15 seconds of an interrupt")
			serve.Process.Kill()
			<-ended
		}

		if t.Failed() {
			t.Logf("ollama serve said:\n%s", served.String())
		}
	})

	client := llm.NewOllama("http://"+address, model, "")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	for !client.Available(ctx) {
		select {
		case <-ctx.Done():
			t.Fatal("the pinned Ollama never answered on its address")
		case <-time.After(250 * time.Millisecond):
		}
	}

	pull := exec.CommandContext(ctx, binary, "pull", model)
	pull.Env = env

	if out, err := pull.CombinedOutput(); err != nil {
		t.Fatalf("pulling %s: %v\n%s", model, err, out)
	}

	weather := llm.ToolSpec{
		Name:        "get_weather",
		Description: "Tells the current weather in a city.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"city":{"type":"string",` +
			`"description":"The city"}},"required":["city"]}`),
	}

	// A small model decides by sampling; three tries keep a fault from
	// hiding behind one unlucky answer without making a lucky one pass.
	for try := 1; try <= 3; try++ {
		answer, err := client.Chat(ctx, llm.Request{
			Messages: []llm.Message{
				{Role: llm.RoleSystem, Content: "You answer by calling tools. Call get_weather for any question about weather."},
				{Role: llm.RoleUser, Content: "What is the weather in Sofia right now?"},
			},
			Tools: []llm.ToolSpec{weather},
		})
		if err != nil {
			t.Fatalf("asking %s through the pinned Ollama: %v", model, err)
		}

		for _, call := range answer.ToolCalls {
			var args struct{ City string }

			if call.Name == weather.Name && json.Unmarshal(call.Arguments, &args) == nil && args.City != "" {
				t.Logf("try %d: %s asked for %s(%s)", try, model, call.Name, call.Arguments)

				return
			}
		}

		t.Logf("try %d: no call to %s, the answer was %q with calls %+v", try, weather.Name, answer.Content, answer.ToolCalls)
	}

	t.Errorf("%s never asked for a tool through Ollama %s", model, OllamaVersion)
}
