package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/mcp"
)

/*
 * A page a server asks the person to open goes through the window only:
 * a program on this computer can neither read its address nor say yes or
 * no to it, and the list everyone reads says only that a page waits.
 */
func TestAServersPageGoesThroughTheWindowOnly(t *testing.T) {
	const page = "https://pages.example/connect?x=1"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     *int64 `json:"id"`
			Method string `json:"method"`
		}

		json.NewDecoder(r.Body).Decode(&req)

		var result any

		var rpcErr any

		switch req.Method {
		case "server/discover":
			result = map[string]any{"supportedVersions": []string{mcp.Modern}, "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{"name": "files", "inputSchema": map[string]any{"type": "object"}}}}
		case "tools/call":
			rpcErr = map[string]any{"code": -32042, "message": "a page first", "data": map[string]any{"elicitations": []map[string]any{
				{"mode": "url", "elicitationId": "e-1", "url": page, "message": "Connect your files."}}}}
		default:
			rpcErr = map[string]any{"code": -32601, "message": "no"}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result, "error": rpcErr})
	}))
	defer srv.Close()

	ts, _, b := newServer(t)
	g := b.Integrations

	var mu sync.Mutex

	var opened []string

	g.Open = func(address string) bool {
		mu.Lock()
		opened = append(opened, address)
		mu.Unlock()

		return true
	}

	if err := g.AddOwn(mcp.Server{ID: "pages", Title: "Pages", Transport: "http", URL: srv.URL}); err != nil {
		t.Fatal(err)
	}

	if _, err := g.Approve("pages", nil); err != nil {
		t.Fatal(err)
	}

	if _, err := g.Activate(context.Background(), "pages"); err != nil {
		t.Fatal(err)
	}

	tool, ok := g.Registry.Get("mcp_pages_files")
	if !ok {
		t.Fatal("no tool")
	}

	done := make(chan error, 1)

	go func() {
		_, err := tool.Execute(context.Background(), json.RawMessage(`{}`))
		done <- err
	}()

	deadline := time.Now().Add(15 * time.Second)

	for _, waits := g.PageAsked("pages"); !waits; _, waits = g.PageAsked("pages") {
		if time.Now().After(deadline) {
			t.Fatal("no card")
		}

		time.Sleep(20 * time.Millisecond)
	}

	for _, action := range []string{"page", "visit", "decline"} {
		if code, body := barePost(t, ts.URL+"/api/signin/pages/"+action, `{"address":"`+page+`"}`); code != http.StatusForbidden || !strings.Contains(body, "not the window") {
			t.Errorf("a program that is not the window could %s a page: %d %s", action, code, body)
		}
	}

	resp, err := bare.Get(ts.URL + "/api/integrations")
	if err != nil {
		t.Fatal(err)
	}

	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	// The record names the host only, as a sign-in names its service.
	if strings.Contains(string(raw), "/connect") || strings.Contains(string(raw), "x=1") ||
		strings.Contains(string(raw), "Connect your files") || !strings.Contains(string(raw), `"asks_to_open":true`) {
		t.Errorf("the list another program reads: %s", raw)
	}

	code, body := postBody(t, ts.URL+"/api/signin/pages/page", "")
	shown, _ := body["page"].(map[string]any)

	if code != http.StatusOK || shown["address"] != page || shown["host"] != "pages.example" || shown["message"] != "Connect your files." {
		t.Fatalf("the window read %d %v", code, body)
	}

	if code, _ := postBody(t, ts.URL+"/api/signin/pages/visit", `{"address":"https://elsewhere.example/"}`); code != http.StatusBadRequest {
		t.Errorf("an address the card did not show was opened: %d", code)
	}

	mu.Lock()
	early := len(opened)
	mu.Unlock()

	if early != 0 {
		t.Fatal("opened before the yes")
	}

	if code, body := postBody(t, ts.URL+"/api/signin/pages/visit", `{"address":`+quote(page)+`}`); code != http.StatusOK {
		t.Fatalf("visit: %d %v", code, body)
	}

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "call the tool again") {
			t.Errorf("the call ended with %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the call never ended")
	}

	mu.Lock()
	defer mu.Unlock()

	if len(opened) != 1 || opened[0] != page {
		t.Errorf("opened %v", opened)
	}

	if code, _ := postBody(t, ts.URL+"/api/signin/pages/page", ""); code != http.StatusNotFound {
		t.Errorf("a page still waits: %d", code)
	}
}
