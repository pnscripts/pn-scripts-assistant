package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/mcp"
	"pn-scripts-assistant/internal/brain/mcpauth"
	"pn-scripts-assistant/internal/brain/mcpauth/authtest"
	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * Signing in to a server elsewhere, through the routes the card uses. Only
 * the window starts, opens or ends a sign-in: a program on this computer
 * could otherwise open sign-in pages on the person's screen, or sign them
 * out, with one request.
 */
func TestASignInGoesThroughTheWindowOnly(t *testing.T) {
	k, err := vault.Generate()
	if err != nil {
		t.Fatal(err)
	}

	vault.Use(k)
	t.Cleanup(func() { vault.Use(nil) })

	s := authtest.New(t)

	ts, _, b := newServer(t)
	g := b.Integrations
	g.Online = func() bool { return true }

	var mu sync.Mutex

	var opened []string

	g.Open = func(address string) bool {
		mu.Lock()
		opened = append(opened, address)
		mu.Unlock()

		go authtest.Browse(t, address, nil)

		return true
	}

	if err := g.AddOwn(mcp.Server{ID: "files", Title: "Files", Transport: "http", URL: s.Endpoint()}); err != nil {
		t.Fatal(err)
	}

	if _, err := g.Approve("files", nil); err != nil {
		t.Fatal(err)
	}

	for _, action := range []string{"begin", "open", "out"} {
		if code, body := barePost(t, ts.URL+"/api/signin/files/"+action, ""); code != http.StatusForbidden || !strings.Contains(body, "not the window") {
			t.Errorf("a program that is not the window could %s a sign-in: %d %s", action, code, body)
		}
	}

	view := func() mcp.View {
		var l struct {
			Integrations []mcp.View `json:"integrations"`
		}

		getJSON(t, ts.URL+"/api/integrations", &l)

		for _, v := range l.Integrations {
			if v.ID == "files" {
				return v
			}
		}

		return mcp.View{}
	}

	if code, body := postBody(t, ts.URL+"/api/signin/files/open", ""); code != http.StatusBadRequest {
		t.Errorf("opened with no sign-in under way: %d %v", code, body)
	}

	code, body := postBody(t, ts.URL+"/api/signin/files/begin", "")
	if code != http.StatusOK {
		t.Fatalf("begin: %d %v", code, body)
	}

	address, _ := body["address"].(string)
	if !strings.HasPrefix(address, s.AS.URL+"/authorize?") || view().SigningIn != address {
		t.Fatalf("the card's address: %q, view %q", address, view().SigningIn)
	}

	mu.Lock()
	early := len(opened)
	mu.Unlock()

	if early != 0 {
		t.Fatal("the address was opened before the yes")
	}

	if code, body := postBody(t, ts.URL+"/api/signin/files/open", ""); code != http.StatusOK {
		t.Fatalf("open: %d %v", code, body)
	}

	deadline := time.Now().Add(15 * time.Second)
	for v := view(); !v.SignedIn; v = view() {
		if time.Now().After(deadline) {
			t.Fatalf("not signed in: %+v", v)
		}

		time.Sleep(50 * time.Millisecond)
	}

	if code, body := postBody(t, ts.URL+"/api/signin/files/out", ""); code != http.StatusOK {
		t.Fatalf("out: %d %v", code, body)
	}

	if v := view(); v.SignedIn || v.Running {
		t.Errorf("after signing out: %+v", v)
	}

	if code, _ := postBody(t, ts.URL+"/api/signin/files/sideways", ""); code != http.StatusNotFound {
		t.Errorf("an unknown action: %d", code)
	}
}

// Every reason a sign-in did not go ahead is said in both languages, and the
// page names each key literally (the key test reads literal keys only).
func TestEverySignInRefusalIsSaidInBothLanguages(t *testing.T) {
	js, err := os.ReadFile(filepath.Join("assets", "js", "i18n.js"))
	if err != nil {
		t.Fatal(err)
	}

	page, err := os.ReadFile(filepath.Join("assets", "js", "equip.js"))
	if err != nil {
		t.Fatal(err)
	}

	for _, key := range mcpauth.RefusalKeys() {
		if !strings.Contains(string(js), "'org.int.refused."+key+"': [") {
			t.Errorf("org.int.refused.%s is not in i18n.js", key)
		}

		if !strings.Contains(string(page), "'org.int.refused."+key+"'") {
			t.Errorf("equip.js does not name org.int.refused.%s", key)
		}
	}
}
