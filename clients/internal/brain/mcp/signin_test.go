package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/mcpauth"
	"pn-scripts-assistant/internal/brain/mcpauth/authtest"
	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * Signing in to a server elsewhere (MCP authorization): the gateway's side.
 * The stand-in in package authtest is the sign-in service and the server;
 * a signed-in request is answered as a modern MCP server answers.
 */

func sealedBrain(t *testing.T) {
	t.Helper()

	k, err := vault.Generate()
	if err != nil {
		t.Fatal(err)
	}

	vault.Use(k)
	t.Cleanup(func() { vault.Use(nil) })
}

func signInServer(t *testing.T) *authtest.Server {
	t.Helper()

	s := authtest.New(t)
	s.Then = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req message
		json.NewDecoder(r.Body).Decode(&req)

		if req.ID == nil {
			w.WriteHeader(http.StatusAccepted)

			return
		}

		initialized := true
		result, rpcErr := answer("modern", req, &initialized)

		reply := message{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}
		reply.Result, _ = json.Marshal(result)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(reply)
	})

	return s
}

// signInGateway is a gateway with privacy open, one approved server at the
// stand-in, and a browser that signs the person in when an address is opened.
func signInGateway(t *testing.T, s *authtest.Server) (*Gateway, *[]string) {
	t.Helper()

	g, _ := gateway(t)
	g.Online = func() bool { return true }

	var mu sync.Mutex

	opened := &[]string{}

	g.Open = func(address string) bool {
		mu.Lock()
		*opened = append(*opened, address)
		mu.Unlock()

		go authtest.Browse(t, address, nil)

		return true
	}

	if err := g.AddOwn(Server{ID: "files", Title: "Files", Transport: "http", URL: s.Endpoint()}); err != nil {
		t.Fatal(err)
	}

	if _, err := g.Approve("files", nil); err != nil {
		t.Fatal(err)
	}

	return g, opened
}

func viewOf(g *Gateway, id string) View {
	for _, v := range g.List() {
		if v.ID == id {
			return v
		}
	}

	return View{}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()

	deadline := time.Now().Add(15 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited in vain for %s", what)
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func signedIn(t *testing.T, g *Gateway) {
	t.Helper()

	address, err := g.BeginSignIn(context.Background(), "files")
	if err != nil {
		t.Fatalf("begin: %v", err)
	}

	if v := viewOf(g, "files"); v.SigningIn != address {
		t.Fatalf("the card does not show the address: %q", v.SigningIn)
	}

	if err := g.OpenSignIn("files"); err != nil {
		t.Fatalf("open: %v", err)
	}

	waitFor(t, "the server to run signed in", func() bool { v := viewOf(g, "files"); return v.Running && v.SignedIn })
}

// A server that wants a sign-in says so instead of failing; after the
// sign-in it runs with its token, which is what it is sent every time.
func TestASignedInServerRunsWithItsToken(t *testing.T) {
	sealedBrain(t)

	s := signInServer(t)
	g, opened := signInGateway(t, s)

	_, err := g.Activate(context.Background(), "files")
	if !errors.Is(err, mcpauth.ErrSignIn) {
		t.Fatalf("a server that wants a sign-in: %v", err)
	}

	if v := viewOf(g, "files"); !v.NeedsSignIn || v.SignedIn {
		t.Errorf("the card does not offer to sign in: %+v", v)
	}

	address, err := g.BeginSignIn(context.Background(), "files")
	if err != nil {
		t.Fatal(err)
	}

	// Nothing is opened until the person says yes on the card.
	time.Sleep(100 * time.Millisecond)

	if len(*opened) != 0 {
		t.Fatalf("opened before the yes: %v", *opened)
	}

	if err := g.OpenSignIn("files"); err != nil {
		t.Fatal(err)
	}

	if len(*opened) != 1 || (*opened)[0] != address {
		t.Fatalf("opened %v, the card showed %s", *opened, address)
	}

	waitFor(t, "the server to run signed in", func() bool { v := viewOf(g, "files"); return v.Running && v.SignedIn })

	if v := viewOf(g, "files"); v.NeedsSignIn || v.SigningIn != "" || len(v.Tools) == 0 {
		t.Errorf("after the sign-in: %+v", v)
	}

	grant, ok := g.Book.Grant("files")
	if !ok || grant.Access == "" {
		t.Fatal("no grant kept")
	}

	if err := g.Health(context.Background(), "files"); err != nil {
		t.Fatalf("health: %v", err)
	}

	s.Seen(func() {
		signed := 0
		for _, bearer := range s.SeenBearers {
			if bearer != "" && bearer != "Bearer "+grant.Access {
				t.Errorf("the server was sent %q", bearer)
			}

			if bearer != "" {
				signed++
			}
		}

		if signed < 3 {
			t.Errorf("only %d signed requests", signed)
		}
	})

	// A second yes opens nothing: the sign-in is over.
	if err := g.OpenSignIn("files"); err == nil {
		t.Error("an old sign-in was opened again")
	}
}

// The grant is kept sealed: no token, refresh token or client id readable
// on disk; with no key in force it is not kept at all.
func TestTheGrantIsSealedOnDisk(t *testing.T) {
	sealedBrain(t)

	s := signInServer(t)
	g, _ := signInGateway(t, s)
	signedIn(t, g)

	grant, _ := g.Book.Grant("files")

	raw, err := os.ReadFile(g.Book.path("signins.json"))
	if err != nil {
		t.Fatal(err)
	}

	if !vault.IsSealed(raw) {
		t.Error("signins.json is not sealed")
	}

	for _, secret := range []string{grant.Access, grant.Refresh, grant.ClientID, "access_token", s.Endpoint()} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("%q is readable on disk", secret)
		}
	}

	for _, name := range []string{"servers.json", "secrets.json"} {
		other, _ := os.ReadFile(g.Book.path(name))
		if strings.Contains(string(other), grant.Access) || strings.Contains(string(other), grant.Refresh) {
			t.Errorf("a token is in %s", name)
		}
	}

	vault.Use(nil)

	if err := g.Book.KeepGrant("other", grant); err == nil {
		t.Error("a grant was kept with no key in force")
	}
}

// A refused token is renewed once and the request goes again; a grant the
// service ended asks for a sign-in again.
func TestARefusedTokenIsRenewedOrAsksToSignInAgain(t *testing.T) {
	sealedBrain(t)

	s := signInServer(t)
	g, _ := signInGateway(t, s)
	signedIn(t, g)

	before, _ := g.Book.Grant("files")

	s.ForgetAccess()

	if err := g.Health(context.Background(), "files"); err != nil {
		t.Fatalf("a renewable token: %v", err)
	}

	after, _ := g.Book.Grant("files")
	if after.Access == before.Access || after.Refresh == before.Refresh {
		t.Error("the renewed grant was not kept")
	}

	s.RevokeAll()

	if err := g.Health(context.Background(), "files"); !errors.Is(err, mcpauth.ErrSignIn) {
		t.Fatalf("a revoked grant: %v", err)
	}

	s2, _ := g.Book.Get("files")
	_, err := (&Wrapped{g: g, server: s2, def: Tool{Name: "echo"}}).Execute(context.Background(), json.RawMessage(`{"text":"x"}`))
	if !errors.Is(err, mcpauth.ErrSignIn) {
		t.Errorf("a call with a revoked grant: %v", err)
	}

	if v := viewOf(g, "files"); !v.NeedsSignIn {
		t.Errorf("the card does not ask to sign in again: %+v", v)
	}

	// Signing in again brings it back.
	signedIn(t, g)
}

// The token is never sent anywhere but the server's own address: not after
// a redirect, not to another server.
func TestATokenNeverGoesElsewhere(t *testing.T) {
	var mu sync.Mutex

	var seen []string

	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Authorization"))
		mu.Unlock()
	}))
	defer elsewhere.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/mcp", http.StatusTemporaryRedirect)
	}))
	defer server.Close()

	grant := mcpauth.Grant{Server: server.URL + "/mcp", Access: "the-token", Expires: time.Now().Add(time.Hour)}
	session := mcpauth.NewSession(mcpauth.NewClient("x"), grant, nil)

	h := NewHTTP(server.URL+"/mcp", nil)
	h.Auth = session

	if _, err := NewClient(h).request(context.Background(), "ping", nil, "modern", Modern); err == nil {
		t.Error("a redirect was followed")
	}

	// The same session on a transport to another address sends nothing.
	other := NewHTTP(elsewhere.URL+"/mcp", nil)
	other.Auth = session

	NewClient(other).request(context.Background(), "ping", nil, "modern", Modern)

	mu.Lock()
	defer mu.Unlock()

	for _, h := range seen {
		if strings.Contains(h, "the-token") {
			t.Errorf("the token went elsewhere: %q", h)
		}
	}
}

// Signing out tells the service, forgets the grant and stops the server.
func TestSigningOutRevokesAndForgets(t *testing.T) {
	sealedBrain(t)

	s := signInServer(t)
	g, _ := signInGateway(t, s)
	signedIn(t, g)

	grant, _ := g.Book.Grant("files")

	if err := g.SignOut(context.Background(), "files"); err != nil {
		t.Fatal(err)
	}

	if _, ok := g.Book.Grant("files"); ok {
		t.Error("the grant is still kept")
	}

	if v := viewOf(g, "files"); v.Running || v.SignedIn {
		t.Errorf("still running or signed in: %+v", v)
	}

	s.Seen(func() {
		if len(s.Revoked) != 2 || s.Access[grant.Access] || s.Refreshes[grant.Refresh] {
			t.Errorf("revoked %v", s.Revoked)
		}
	})

	// Removing a server forgets its grant too.
	signedIn(t, g)

	if err := g.Book.Remove("files"); err != nil {
		t.Fatal(err)
	}

	if _, ok := g.Book.Grant("files"); ok {
		t.Error("a removed server's grant is kept")
	}
}

// What cannot be signed in to is refused before anything is opened.
func TestASignInIsRefusedWhereItCannotBe(t *testing.T) {
	sealedBrain(t)

	s := signInServer(t)
	g, opened := signInGateway(t, s)

	g.AddOwn(Server{ID: "local", Title: "Local", Transport: "stdio", Command: []string{"true"}})
	g.Approve("local", nil)

	if _, err := g.BeginSignIn(context.Background(), "local"); err == nil {
		t.Error("a program on this computer was offered a sign-in")
	}

	g.AddOwn(Server{ID: "unapproved", Title: "Unapproved", Transport: "http", URL: s.Endpoint()})

	if _, err := g.BeginSignIn(context.Background(), "unapproved"); err == nil {
		t.Error("an unapproved server was signed in to")
	}

	g.Online = func() bool { return false }

	g.AddOwn(Server{ID: "remote", Title: "Remote", Transport: "http", URL: "https://mcp.example.com/mcp"})
	g.Approve("remote", nil)

	if _, err := g.BeginSignIn(context.Background(), "remote"); err == nil || !strings.Contains(err.Error(), "privacy") {
		t.Errorf("a sign-in with privacy closed: %v", err)
	}

	if err := g.OpenSignIn("files"); err == nil {
		t.Error("an address was opened with no sign-in under way")
	}

	if len(*opened) != 0 {
		t.Errorf("opened %v", *opened)
	}
}
