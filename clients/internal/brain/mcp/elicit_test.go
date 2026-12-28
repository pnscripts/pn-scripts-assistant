package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

/*
 * A stand-in for a server that asks for a page, in each of the three ways.
 *
 * "stream": an older server (2025-11-25) sends elicitation/create in the
 * stream of the tools/call answer and waits for the reply (posted to it) before
 * it answers. "rounds": a modern server answers "input_required" until the
 * call carries the page's answer. "refuse": any server refuses with -32042.
 */
type pageServer struct {
	t    *testing.T
	how  string
	page map[string]any // the elicitation/create params it sends

	mu        sync.Mutex
	caps      []json.RawMessage // what the client said it offers, per request
	calls     []message         // every tools/call
	replies   []json.RawMessage // what the client answered to its own requests
	replied   chan json.RawMessage
	asksAgain bool // "rounds": asks for the same page on every call

	// "rounds": a second page asked for on the second call, without a state.
	secondPage map[string]any
	srv        *httptest.Server
}

func newPageServer(t *testing.T, how string, page map[string]any) *pageServer {
	t.Helper()

	p := &pageServer{t: t, how: how, page: page, replied: make(chan json.RawMessage, 4)}
	p.srv = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(p.srv.Close)

	return p
}

func (p *pageServer) serve(w http.ResponseWriter, r *http.Request) {
	raw := make([]byte, 0, 1024)
	buf := make([]byte, 1024)

	for {
		n, err := r.Body.Read(buf)
		raw = append(raw, buf[:n]...)

		if err != nil {
			break
		}
	}

	var req message
	json.Unmarshal(raw, &req)

	// The client's answer to the server's own request.
	if req.Method == "" {
		var q incoming
		json.Unmarshal(raw, &q)

		p.mu.Lock()
		p.replies = append(p.replies, raw)
		p.mu.Unlock()

		p.replied <- raw

		w.WriteHeader(http.StatusAccepted)

		return
	}

	var params struct {
		Capabilities json.RawMessage `json:"capabilities"`
		Meta         struct {
			Caps json.RawMessage `json:"io.modelcontextprotocol/clientCapabilities"`
		} `json:"_meta"`
	}

	json.Unmarshal(req.Params, &params)

	p.mu.Lock()
	if req.Method == "initialize" {
		p.caps = append(p.caps, params.Capabilities)
	} else if len(params.Meta.Caps) > 0 {
		p.caps = append(p.caps, params.Meta.Caps)
	}
	p.mu.Unlock()

	era := "modern"
	if p.how == "stream" {
		era = "legacy"
	}

	if req.ID == nil {
		w.WriteHeader(http.StatusAccepted)

		return
	}

	write := func(result any, rpcErr *RPCError) {
		reply := message{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}
		reply.Result, _ = json.Marshal(result)

		if rpcErr != nil {
			reply.Result = nil
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(reply)
	}

	if req.Method != "tools/call" {
		initialized := true

		if era == "legacy" && req.Method == "initialize" {
			write(map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]string{"name": "pages", "version": "1"}}, nil)

			return
		}

		write(answer(era, req, &initialized))

		return
	}

	p.mu.Lock()
	p.calls = append(p.calls, req)
	round := len(p.calls)
	p.mu.Unlock()

	done := map[string]any{"content": []map[string]any{{"type": "text", "text": "done"}}, "resultType": "complete"}

	switch p.how {
	case "stream":
		w.Header().Set("Content-Type", "text/event-stream")

		ask, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "ask-1", "method": "elicitation/create", "params": p.page})
		fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\n")
		fmt.Fprintf(w, "event: message\ndata: %s\n\n", ask)
		w.(http.Flusher).Flush()

		var got json.RawMessage

		select {
		case got = <-p.replied:
		case <-r.Context().Done():
			return
		case <-time.After(20 * time.Second):
			return
		}

		var a struct {
			ID     string `json:"id"`
			Result struct {
				Action string `json:"action"`
			} `json:"result"`
			Error *RPCError `json:"error"`
		}

		json.Unmarshal(got, &a)

		text := "answered " + a.Result.Action
		if a.Error != nil {
			text = fmt.Sprintf("refused %d", a.Error.Code)
		}

		if a.ID != "ask-1" {
			text = "the reply had another id: " + a.ID
		}

		final, _ := json.Marshal(message{JSONRPC: "2.0", ID: req.ID,
			Result: mustJSON(map[string]any{"content": []map[string]any{{"type": "text", "text": text}}})})
		fmt.Fprintf(w, "event: message\ndata: %s\n\n", final)
	case "rounds":
		var call struct {
			InputResponses map[string]struct {
				Action string `json:"action"`
			} `json:"inputResponses"`
			RequestState *string `json:"requestState"`
		}

		json.Unmarshal(req.Params, &call)

		if round == 2 && p.secondPage != nil {
			write(map[string]any{"resultType": "input_required",
				"inputRequests": map[string]any{"connect": map[string]any{"method": "elicitation/create", "params": p.secondPage}}}, nil)

			return
		}

		if round == 1 || p.asksAgain {
			write(map[string]any{"resultType": "input_required", "requestState": fmt.Sprintf("state-%d", round),
				"inputRequests": map[string]any{"connect": map[string]any{"method": "elicitation/create", "params": p.page}}}, nil)

			return
		}

		state := "none"
		if call.RequestState != nil {
			state = *call.RequestState
		}

		done["content"] = []map[string]any{{"type": "text",
			"text": "answered " + call.InputResponses["connect"].Action + " with " + state}}

		write(done, nil)
	case "refuse":
		data, _ := json.Marshal(map[string]any{"elicitations": []map[string]any{p.page}})

		write(nil, &RPCError{Code: codeURLElicitationRequired, Message: "a page first", Data: data})
	}
}

func mustJSON(v any) json.RawMessage {
	raw, _ := json.Marshal(v)

	return raw
}

func (p *pageServer) client(t *testing.T, ask Asker) *Client {
	t.Helper()

	c := NewClient(NewHTTP(p.srv.URL, nil))
	c.SetAsker(ask)

	if err := c.Connect(context.Background()); err != nil {
		t.Fatalf("connect: %v", err)
	}

	return c
}

// asked is a person who answers every page with one answer, and remembers each.
type asked struct {
	mu     sync.Mutex
	answer string
	wait   time.Duration
	seen   []PageRequest
}

func (a *asked) ask(_ context.Context, p PageRequest) string {
	a.mu.Lock()
	a.seen = append(a.seen, p)
	a.mu.Unlock()

	time.Sleep(a.wait)

	return a.answer
}

func (a *asked) times() int {
	a.mu.Lock()
	defer a.mu.Unlock()

	return len(a.seen)
}

var aPage = map[string]any{"mode": "url", "elicitationId": "e-1", "url": "https://pages.example/connect?x=1",
	"message": "Connect your account at Example."}

func textOf(t *testing.T, c *Client, args json.RawMessage) string {
	t.Helper()

	r, err := c.CallTool(context.Background(), "echo", args)
	if err != nil {
		t.Fatalf("call: %v", err)
	}

	return describe(r)
}

// Pages are offered, and only pages: never forms, and nothing at all with nobody to ask.
func TestOnlyPagesAreOfferedAndOnlyWithSomebodyToAsk(t *testing.T) {
	for _, how := range []string{"stream", "rounds"} {
		with := newPageServer(t, how, aPage)
		with.client(t, (&asked{answer: Accepted}).ask)

		without := newPageServer(t, how, aPage)
		without.client(t, nil)

		with.mu.Lock()
		said := string(with.caps[len(with.caps)-1])
		with.mu.Unlock()

		if said != `{"elicitation":{"url":{}}}` {
			t.Errorf("%s: offered %s", how, said)
		}

		without.mu.Lock()
		said = string(without.caps[len(without.caps)-1])
		without.mu.Unlock()

		if said != `{}` {
			t.Errorf("%s: offered %s with nobody to ask", how, said)
		}
	}
}

// An older server asks in the stream of a call, and is answered there, by the id it gave.
func TestAnOlderServerAsksForAPageInTheStream(t *testing.T) {
	for _, answer := range []string{Accepted, Declined, Cancelled} {
		s := newPageServer(t, "stream", aPage)
		person := &asked{answer: answer}

		c := s.client(t, person.ask)

		if got := textOf(t, c, nil); got != "answered "+answer {
			t.Errorf("%s: the server heard %q", answer, got)
		}

		if person.times() != 1 || person.seen[0].Address != aPage["url"] || person.seen[0].ID != "e-1" ||
			person.seen[0].Message != aPage["message"] {
			t.Errorf("%s: the person saw %+v", answer, person.seen)
		}
	}
}

// A form in the stream is refused as the specification asks, and nobody is asked.
func TestAFormIsRefusedInTheStream(t *testing.T) {
	s := newPageServer(t, "stream", map[string]any{"mode": "form", "message": "Your password, please",
		"requestedSchema": map[string]any{"type": "object"}})
	person := &asked{answer: Accepted}

	c := s.client(t, person.ask)

	if got := textOf(t, c, nil); got != "refused -32602" {
		t.Errorf("the server heard %q", got)
	}

	if person.times() != 0 {
		t.Error("the person was asked for a form")
	}

	// And a page with nobody to ask is refused the same way.
	s2 := newPageServer(t, "stream", aPage)
	c2 := s2.client(t, nil)

	if got := textOf(t, c2, nil); got != "refused -32602" {
		t.Errorf("with nobody to ask the server heard %q", got)
	}
}

// The time a call may take stops while the person decides.
func TestThePersonsTimeIsNotTheCallsTime(t *testing.T) {
	s := newPageServer(t, "stream", aPage)
	person := &asked{answer: Accepted, wait: 600 * time.Millisecond}

	c := s.client(t, person.ask)
	c.Timeout = 300 * time.Millisecond

	if got := textOf(t, c, nil); got != "answered accept" {
		t.Errorf("the server heard %q", got)
	}

	// Without a page the limit holds: a stream that never answers ends.
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req message
		json.NewDecoder(r.Body).Decode(&req)

		if req.Method == "tools/call" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.(http.Flusher).Flush()
			<-r.Context().Done()

			return
		}

		initialized := true
		result, rpcErr := answer("modern", req, &initialized)
		reply := message{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}
		reply.Result, _ = json.Marshal(result)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(reply)
	}))
	defer silent.Close()

	quiet := NewClient(NewHTTP(silent.URL, nil))
	if err := quiet.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}

	quiet.Timeout = 300 * time.Millisecond

	start := time.Now()
	_, err := quiet.CallTool(context.Background(), "echo", nil)

	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Errorf("a silent server: %v after %s", err, time.Since(start))
	}
}

// A modern server asks with "input_required" and is asked again with the answer and its state.
func TestAModernServerIsAskedAgainWithTheAnswer(t *testing.T) {
	s := newPageServer(t, "rounds", map[string]any{"mode": "url", "url": "https://pages.example/connect",
		"message": "Connect"})
	person := &asked{answer: Accepted}

	c := s.client(t, person.ask)

	if got := textOf(t, c, json.RawMessage(`{"text":"hi"}`)); got != "answered accept with state-1" {
		t.Errorf("the server heard %q", got)
	}

	s.mu.Lock()
	calls := s.calls
	s.mu.Unlock()

	if len(calls) != 2 || *calls[0].ID == *calls[1].ID {
		t.Fatalf("calls: %d, the retry must have a new id", len(calls))
	}

	var first, second map[string]any
	json.Unmarshal(calls[0].Params, &first)
	json.Unmarshal(calls[1].Params, &second)

	if _, has := first["requestState"]; has {
		t.Error("the first call carried a state")
	}

	if fmt.Sprint(second["arguments"]) != fmt.Sprint(first["arguments"]) || second["name"] != "echo" {
		t.Errorf("the retry is not the same call: %v", second)
	}

	if person.times() != 1 {
		t.Errorf("asked %d times", person.times())
	}
}

// A page asked for again in the same call is not put to the person again: it is not done yet.
func TestTheSamePageIsNotAskedTwiceInOneCall(t *testing.T) {
	s := newPageServer(t, "rounds", aPage)
	s.asksAgain = true

	person := &asked{answer: Accepted}
	c := s.client(t, person.ask)

	_, err := c.CallTool(context.Background(), "echo", nil)

	var page *PageNeeded
	if !errors.As(err, &page) || !page.Opened || strings.Join(page.Hosts, ",") != "pages.example" {
		t.Fatalf("expected the page to be still under way, got %v", err)
	}

	if person.times() != 1 {
		t.Errorf("asked %d times", person.times())
	}
}

// Anything but a page in "input_required" ends the call, and nobody is asked.
func TestOnlyPagesAreGivenInRounds(t *testing.T) {
	s := newPageServer(t, "rounds", map[string]any{"message": "Your name", "requestedSchema": map[string]any{"type": "object"}})
	person := &asked{answer: Accepted}

	c := s.client(t, person.ask)

	if _, err := c.CallTool(context.Background(), "echo", nil); err == nil || !strings.Contains(err.Error(), "does not provide") {
		t.Errorf("a form in rounds: %v", err)
	}

	if person.times() != 0 {
		t.Error("the person was asked for a form")
	}

	// And with nobody to ask, as before.
	s2 := newPageServer(t, "rounds", aPage)
	c2 := s2.client(t, nil)

	if _, err := c2.CallTool(context.Background(), "echo", nil); err == nil || !strings.Contains(err.Error(), "does not provide") {
		t.Errorf("nobody to ask: %v", err)
	}
}

// -32042 puts the page to the person and does not repeat the call by itself.
func TestARefusalUntilAPageIsVisitedAsksThePerson(t *testing.T) {
	for _, answer := range []string{Accepted, Declined} {
		s := newPageServer(t, "refuse", aPage)
		person := &asked{answer: answer}

		c := s.client(t, person.ask)

		_, err := c.CallTool(context.Background(), "echo", nil)

		var page *PageNeeded
		if !errors.As(err, &page) || page.Opened != (answer == Accepted) {
			t.Errorf("%s: %v", answer, err)
		}

		s.mu.Lock()
		calls := len(s.calls)
		s.mu.Unlock()

		if calls != 1 || person.times() != 1 || person.seen[0].ID != "e-1" {
			t.Errorf("%s: %d calls, asked %d times", answer, calls, person.times())
		}
	}

	// With nobody to ask it is the server's error, as it was.
	s := newPageServer(t, "refuse", aPage)
	c := s.client(t, nil)

	_, err := c.CallTool(context.Background(), "echo", nil)

	var rpc *RPCError
	if !errors.As(err, &rpc) || rpc.Code != codeURLElicitationRequired {
		t.Errorf("nobody to ask: %v", err)
	}
}

func TestOnlyPagesThatMayBeOpenedAreShown(t *testing.T) {
	cases := []struct {
		address   string
		here      bool
		ok        bool
		lookalike bool
	}{
		{"https://pages.example/connect?x=1", false, true, false},
		{"https://xn--pple-43d.example/", false, true, true},
		{"https://аpple.example/", false, true, true},
		{"http://pages.example/", false, false, false},
		{"http://127.0.0.1:8790/api/outside/allow", false, false, false},
		{"https://localhost:8790/", false, false, false},
		{"http://localhost:8790/", true, true, false},
		{"http://[::1]:9/", true, true, false},
		{"http://0.0.0.0:8790/", false, false, false},
		{"javascript:alert(1)", true, false, false},
		{"file:///etc/passwd", true, false, false},
		{"https://user:pass@pages.example/", false, false, false},
		{"https://pages.example/‮gnp.exe", false, false, false},
		{"https://pages.example/ a", false, false, false},
		{"https://pages.example/" + strings.Repeat("a", MostAddress), false, false, false},
		{"/relative", true, false, false},
		{"https://localhost./", false, false, false},
		{"https://LOCALHOST/", false, false, false},
		{"https://2130706433/", false, false, false},
		{"https://127.1/", false, false, false},
		{"https://0x7f000001/", false, false, false},
		{"https://0/", false, false, false},
		{"https://[fe80::1%25eth0]/", false, false, false},
		{"https://[::ffff:127.0.0.1]/", false, false, false},
		{"https://127.0.0.2/", false, false, false},
		{"https://1.example/", false, true, false},
	}

	for _, c := range cases {
		page, err := CheckPageAddress(c.address, c.here)

		if (err == nil) != c.ok {
			t.Errorf("%q (server here %v): %v", c.address, c.here, err)

			continue
		}

		if err == nil && page.Lookalike != c.lookalike {
			t.Errorf("%q: lookalike %v", c.address, page.Lookalike)
		}
	}
}

// A program on this computer asks in its own output, and is answered in its input.
func TestAProgramAsksForAPageInItsOutput(t *testing.T) {
	s, err := fakeCommand("page-legacy")
	if err != nil {
		t.Fatal(err)
	}

	stdio, err := StartStdio(s.Command, []string{"MCP_FAKE=page-legacy"}, "")
	if err != nil {
		t.Fatal(err)
	}

	defer stdio.Close()

	person := &asked{answer: Accepted, wait: 300 * time.Millisecond}

	c := NewClient(stdio)
	c.SetAsker(person.ask)
	// Starting a program takes what the machine allows; only the wait for
	// the person below is measured.
	c.Timeout = 20 * time.Second

	if err := c.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}

	c.Timeout = 200 * time.Millisecond

	if got := textOf(t, c, nil); got != "answered accept to p1" {
		t.Errorf("the program heard %q", got)
	}

	if person.times() != 1 || person.seen[0].Address != "https://pages.example/key" || person.seen[0].ID != "e-9" {
		t.Errorf("the person saw %+v", person.seen)
	}
}

// A state is sent back only with the round that gave it: a later round without one sends none.
func TestAStateIsSentOnlyWithTheRoundThatGaveIt(t *testing.T) {
	s := newPageServer(t, "rounds", aPage)
	s.secondPage = map[string]any{"mode": "url", "url": "https://pages.example/second", "message": "And this"}

	person := &asked{answer: Accepted}
	c := s.client(t, person.ask)

	if got := textOf(t, c, nil); got != "answered accept with none" {
		t.Errorf("the server heard %q", got)
	}

	if person.times() != 2 {
		t.Errorf("asked %d times", person.times())
	}
}

// Review 1: with no limit on the HTTP client, a notification a server never answers must still end.
func TestANotificationNobodyAnswersEnds(t *testing.T) {
	was := HowLongANotificationWaits
	HowLongANotificationWaits = 300 * time.Millisecond

	t.Cleanup(func() { HowLongANotificationWaits = was })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req message
		json.NewDecoder(r.Body).Decode(&req)

		if req.ID == nil {
			<-r.Context().Done() // the notification: never answered

			return
		}

		initialized := true
		result, rpcErr := answer("legacy", req, &initialized)
		reply := message{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}
		reply.Result, _ = json.Marshal(result)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(reply)
	}))
	defer srv.Close()

	done := make(chan error, 1)

	go func() { done <- NewClient(NewHTTP(srv.URL, nil)).Connect(context.Background()) }()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a start without a deadline hung on a notification")
	}
}

// Review 2: a page the person declined, asked for again, is not reported as opened.
func TestADeclinedPageAskedAgainIsNotSaidToBeOpen(t *testing.T) {
	s := newPageServer(t, "rounds", aPage)
	s.asksAgain = true

	person := &asked{answer: Declined}
	c := s.client(t, person.ask)

	_, err := c.CallTool(context.Background(), "echo", nil)

	var page *PageNeeded
	if !errors.As(err, &page) || page.Opened {
		t.Fatalf("a declined page: %v", err)
	}

	if person.times() != 1 {
		t.Errorf("asked %d times", person.times())
	}
}

// Review 4: a server's page while no call of this client is under way is refused unasked,
// and a call gets at most MostRounds pages, however they arrive.
func TestPagesComeOnlyWithACallAndAreCounted(t *testing.T) {
	person := &asked{answer: Accepted}

	c := NewClient(NewHTTP("http://127.0.0.1:1/", nil))
	c.SetAsker(person.ask)

	params := mustJSON(aPage)

	if _, rpc := c.answerServer(context.Background(), "elicitation/create", params); rpc == nil || person.times() != 0 {
		t.Errorf("a page with no call under way: %v, asked %d", rpc, person.times())
	}

	_, h := newHold(context.Background(), time.Minute)
	done := c.holding(h)

	defer done()

	for i := 0; i < MostRounds; i++ {
		if _, rpc := c.answerServer(context.Background(), "elicitation/create", params); rpc != nil {
			t.Fatalf("page %d: %v", i+1, rpc)
		}
	}

	if _, rpc := c.answerServer(context.Background(), "elicitation/create", params); rpc == nil || person.times() != MostRounds {
		t.Errorf("page %d was put to the person", MostRounds+1)
	}
}

// Review 7: a state is echoed exactly, an empty one too.
func TestAnEmptyStateIsEchoed(t *testing.T) {
	var seen []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req message
		json.NewDecoder(r.Body).Decode(&req)

		initialized := true
		result, rpcErr := answer("modern", req, &initialized)

		if req.Method == "tools/call" {
			var p map[string]any
			json.Unmarshal(req.Params, &p)
			seen = append(seen, p)

			if len(seen) == 1 {
				result = map[string]any{"resultType": "input_required", "requestState": ""}
			}
		}

		reply := message{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}
		reply.Result, _ = json.Marshal(result)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(reply)
	}))
	defer srv.Close()

	c := NewClient(NewHTTP(srv.URL, nil))
	c.SetAsker((&asked{answer: Accepted}).ask)

	if err := c.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}

	if _, err := c.CallTool(context.Background(), "echo", nil); err != nil {
		t.Fatal(err)
	}

	if state, has := seen[len(seen)-1]["requestState"]; len(seen) != 2 || !has || state != "" {
		t.Errorf("the retry carried %v", seen[len(seen)-1])
	}
}

// Review 6: a hold stopped while the person was asked stays stopped.
func TestAStoppedHoldIsNotStartedAgain(t *testing.T) {
	ctx, h := newHold(context.Background(), time.Minute)

	h.pause()
	h.stop()
	h.resume()

	h.mu.Lock()
	stopped := h.timer.Stop()
	h.mu.Unlock()

	if stopped || ctx.Err() == nil {
		t.Error("a stopped hold started a new timer")
	}
}
