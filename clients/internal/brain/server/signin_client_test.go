package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/mcp"
	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * A client given by hand goes through the window only: another program on
 * this computer could otherwise point the person's next sign-in at a client
 * of its own. Its secret never comes back, to the window or anybody else.
 */
func TestAClientGivenByHandGoesThroughTheWindowOnly(t *testing.T) {
	k, err := vault.Generate()
	if err != nil {
		t.Fatal(err)
	}

	vault.Use(k)
	t.Cleanup(func() { vault.Use(nil) })

	ts, _, b := newServer(t)
	g := b.Integrations

	if err := g.AddOwn(mcp.Server{ID: "files", Title: "Files", Transport: "http", URL: "https://mcp.example.com/mcp"}); err != nil {
		t.Fatal(err)
	}

	given := `{"client_id":" made-by-hand ","client_secret":"pw-only-mine","host":"localhost","port":8765}`

	for _, action := range []string{"client", "client-off"} {
		if code, body := barePost(t, ts.URL+"/api/signin/files/"+action, given); code != http.StatusForbidden || !strings.Contains(body, "not the window") {
			t.Errorf("a program that is not the window could %s: %d %s", action, code, body)
		}
	}

	if _, there := g.Book.Preset("files"); there {
		t.Fatal("kept from a program that is not the window")
	}

	code, body := postBody(t, ts.URL+"/api/signin/files/client", given)
	if code != http.StatusOK {
		t.Fatalf("client: %d %v", code, body)
	}

	if p, _ := g.Book.Preset("files"); p.ClientID != "made-by-hand" || p.Secret != "pw-only-mine" || p.Redirect() != "http://localhost:8765/callback" {
		t.Errorf("kept: %+v", p)
	}

	for _, where := range []string{"/api/integrations"} {
		resp, err := bare.Get(ts.URL + where)
		if err != nil {
			t.Fatal(err)
		}

		var raw strings.Builder
		buf := make([]byte, 1<<16)

		for {
			n, err := resp.Body.Read(buf)
			raw.Write(buf[:n])

			if err != nil {
				break
			}
		}

		resp.Body.Close()

		if strings.Contains(raw.String(), "pw-only-mine") || !strings.Contains(raw.String(), `"has_secret":true`) {
			t.Errorf("%s: %s", where, raw.String())
		}
	}

	if raw, _ := json.Marshal(body); strings.Contains(string(raw), "pw-only-mine") {
		t.Error("the answer to the window carries the secret")
	}

	// A client that cannot be used is said with its key, for the page's words.
	if code, body := postBody(t, ts.URL+"/api/signin/files/client", `{"client_id":"a b","host":"127.0.0.1","port":8765}`); code != http.StatusBadRequest || body["refusal"] != "preset" {
		t.Errorf("a client id with a space: %d %v", code, body)
	}

	if code, body := postBody(t, ts.URL+"/api/signin/files/client-off", ""); code != http.StatusOK {
		t.Fatalf("client-off: %d %v", code, body)
	}

	if _, there := g.Book.Preset("files"); there {
		t.Error("still kept after client-off")
	}

	vault.Use(nil)

	if code, body := postBody(t, ts.URL+"/api/signin/files/client", given); code != http.StatusBadRequest || body["refusal"] != "sealed" {
		t.Errorf("with no key: %d %v", code, body)
	}
}
