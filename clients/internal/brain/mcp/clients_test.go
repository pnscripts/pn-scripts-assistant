package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/brain/mcpauth"
	"pn-scripts-assistant/internal/brain/vault"
)

func freeLoopbackPort(t *testing.T) int {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer l.Close()

	return l.Addr().(*net.TCPAddr).Port
}

/*
 * A service that neither reads documents nor registers programs says so on
 * the card; the client the person made there by hand then signs them in,
 * is kept sealed, is shown on the card without its secret, and belongs from
 * then on to that service.
 */
func TestAClientGivenByHandSignsInWhereNothingElseCan(t *testing.T) {
	sealedBrain(t)

	s := signInServer(t)
	s.NoRegister = true

	g, _ := signInGateway(t, s)

	var r *mcpauth.Refusal
	if _, err := g.BeginSignIn(context.Background(), "files"); !errors.As(err, &r) || r.Key != "register" {
		t.Fatalf("without a client: %v", err)
	}

	p := mcpauth.Preset{ClientID: "made-by-hand-7", Secret: "pw-only-mine", Host: "127.0.0.1", Port: freeLoopbackPort(t)}
	s.Preregister(p.ClientID, p.Secret, "client_secret_basic", p.Redirect())

	if err := g.SetClient("files", p); err != nil {
		t.Fatalf("set the client: %v", err)
	}

	v := viewOf(g, "files")
	if v.OwnClient == nil || v.OwnClient.ClientID != p.ClientID || !v.OwnClient.Secret || v.OwnClient.Redirect != p.Redirect() {
		t.Fatalf("the card says %+v", v.OwnClient)
	}

	listed, _ := json.Marshal(g.List())
	if bytes.Contains(listed, []byte("pw-only-mine")) {
		t.Error("the list every program reads carries the client's secret")
	}

	raw, _ := os.ReadFile(g.Book.path("signin-clients.json"))
	if len(raw) == 0 || bytes.Contains(raw, []byte("pw-only-mine")) || bytes.Contains(raw, []byte("made-by-hand-7")) {
		t.Errorf("the client is not kept sealed on disk: %q", raw)
	}

	signedIn(t, g)

	grant, _ := g.Book.Grant("files")
	if !grant.Preset || grant.ClientID != p.ClientID {
		t.Errorf("signed in as %q (given by hand: %v)", grant.ClientID, grant.Preset)
	}

	waitFor(t, "the client to be bound to its service", func() bool {
		kept, _ := g.Book.Preset("files")
		return kept.Issuer == s.AS.URL
	})

	s.Seen(func() {
		if len(s.Registered) != 0 {
			t.Errorf("registered %d times", len(s.Registered))
		}
	})
}

// Bound to one service, it is not sent to another; given again, it stays bound;
// another client starts unbound.
func TestAClientGivenByHandStaysWithItsService(t *testing.T) {
	sealedBrain(t)

	s := signInServer(t)
	g, _ := signInGateway(t, s)

	p := mcpauth.Preset{ClientID: "mine", Secret: "kept-secret", Host: "127.0.0.1", Port: freeLoopbackPort(t)}
	if err := g.SetClient("files", p); err != nil {
		t.Fatal(err)
	}

	p.Secret = ""
	bound := p
	bound.Secret = "kept-secret"
	bound.Server = s.Endpoint()
	bound.Issuer = "https://elsewhere.example"

	if err := g.Book.changePreset("files", func(map[string]mcpauth.Preset) bool { return true }, &bound); err != nil {
		t.Fatal(err)
	}

	var r *mcpauth.Refusal
	if _, err := g.BeginSignIn(context.Background(), "files"); !errors.As(err, &r) || r.Key != "client" {
		t.Fatalf("a client of another service: %v", err)
	}

	s.Seen(func() {
		if len(s.AuthAsks) != 0 || len(s.Registered) != 0 {
			t.Error("the service was asked anyway")
		}
	})

	// The same client on another port: still bound.
	again := p
	again.Port = freeLoopbackPort(t)
	again.Issuer = "https://somebody-else.example" // never taken from the caller

	if err := g.SetClient("files", again); err != nil {
		t.Fatal(err)
	}

	if kept, _ := g.Book.Preset("files"); kept.Issuer != "https://elsewhere.example" || kept.Port != again.Port || kept.Secret != "kept-secret" {
		t.Errorf("given again without a secret: %+v", kept)
	}

	again.Secret = "a-new-one"
	g.SetClient("files", again)

	if kept, _ := g.Book.Preset("files"); kept.Secret != "a-new-one" {
		t.Errorf("a new secret was not kept: %+v", kept)
	}

	other := p
	other.ClientID = "another"

	if err := g.SetClient("files", other); err != nil {
		t.Fatal(err)
	}

	if kept, _ := g.Book.Preset("files"); kept.Issuer != "" || kept.Secret != "" {
		t.Errorf("another client inherited the binding or the secret: %+v", kept)
	}
}

func TestAClientGivenByHandIsRefusedWhereItCannotBeKept(t *testing.T) {
	sealedBrain(t)

	g, _ := gateway(t)
	g.AddOwn(Server{ID: "files", Title: "Files", Transport: "http", URL: "https://mcp.example.com/mcp"})
	g.AddOwn(Server{ID: "local", Title: "Local", Transport: "stdio", Command: []string{"true"}})

	good := mcpauth.Preset{ClientID: "mine", Host: "127.0.0.1", Port: 8080}

	if err := g.SetClient("nobody", good); err == nil {
		t.Error("kept for an integration that is not there")
	}

	if err := g.SetClient("local", good); err == nil {
		t.Error("kept for a program on this computer")
	}

	bad := good
	bad.Port = 80

	if err := g.SetClient("files", bad); !errors.Is(err, mcpauth.ErrPreset) {
		t.Errorf("a low port: %v", err)
	}

	vault.Use(nil)

	if err := g.SetClient("files", good); !errors.Is(err, ErrNotSealed) {
		t.Errorf("with no key: %v", err)
	}

	if _, err := os.Stat(g.Book.path("signin-clients.json")); !os.IsNotExist(err) {
		t.Error("something was written")
	}
}

// Taken back, removed with its integration, and never written over an unreadable file.
func TestAClientGivenByHandGoesWithItsIntegration(t *testing.T) {
	sealedBrain(t)

	g, _ := gateway(t)
	g.AddOwn(Server{ID: "files", Title: "Files", Transport: "http", URL: "https://mcp.example.com/mcp"})
	g.AddOwn(Server{ID: "notes", Title: "Notes", Transport: "http", URL: "https://notes.example.com/mcp"})

	p := mcpauth.Preset{ClientID: "mine", Host: "127.0.0.1", Port: 8080}

	g.SetClient("files", p)
	g.SetClient("notes", p)

	if err := g.DropClient("files"); err != nil {
		t.Fatal(err)
	}

	if _, there := g.Book.Preset("files"); there {
		t.Error("taken back, still there")
	}

	if err := g.Forget("notes"); err != nil {
		t.Fatal(err)
	}

	if _, there := g.Book.Preset("notes"); there {
		t.Error("the integration went, its client stayed")
	}

	if _, err := os.Stat(g.Book.path("signin-clients.json")); !os.IsNotExist(err) {
		t.Error("an empty file of clients was left")
	}

	// An unreadable file: nothing is changed, nothing removed.
	g.AddOwn(Server{ID: "notes", Title: "Notes", Transport: "http", URL: "https://notes.example.com/mcp"})

	path := g.Book.path("signin-clients.json")
	os.MkdirAll(filepath.Dir(path), 0o700)

	broken := append(vault.Seal0(), []byte("damaged")...)
	os.WriteFile(path, broken, 0o600)

	if err := g.SetClient("files", p); err == nil {
		t.Error("kept over an unreadable file")
	}

	if err := g.Book.Remove("notes"); err == nil {
		t.Error("removed with the clients unreadable")
	}

	if _, ok := g.Book.Get("notes"); !ok {
		t.Error("the integration went although Remove failed")
	}

	if after, _ := os.ReadFile(path); !bytes.Equal(after, broken) {
		t.Error("the unreadable file was changed")
	}
}

// Forget changes nothing when the clients cannot be read (found by the
// review: it signed out and stopped the server, then failed to remove).
func TestForgetChangesNothingWhenClientsCannotBeRead(t *testing.T) {
	sealedBrain(t)

	s := signInServer(t)
	g, _ := signInGateway(t, s)
	signedIn(t, g)

	path := g.Book.path("signin-clients.json")
	os.WriteFile(path, append(vault.Seal0(), []byte("damaged")...), 0o600)

	if err := g.Forget("files"); err == nil {
		t.Fatal("forgotten with the clients unreadable")
	}

	if _, ok := g.Book.Grant("files"); !ok {
		t.Error("the sign-in was ended although nothing could be removed")
	}

	s.Seen(func() {
		if len(s.Revoked) != 0 {
			t.Error("the service was told to end the sign-in")
		}
	})

	if !viewOf(g, "files").Running {
		t.Error("the server was stopped")
	}
}

// A client given for one address goes no further when the integration's address changes.
func TestAClientGivenByHandIsForTheAddressItWasGivenFor(t *testing.T) {
	sealedBrain(t)

	s := signInServer(t)
	g, _ := signInGateway(t, s)

	p := mcpauth.Preset{ClientID: "mine", Host: "127.0.0.1", Port: freeLoopbackPort(t)}
	if err := g.SetClient("files", p); err != nil {
		t.Fatal(err)
	}

	if kept, _ := g.Book.Preset("files"); kept.Server != s.Endpoint() {
		t.Fatalf("given for %q", kept.Server)
	}

	moved := mcpauth.Preset{ClientID: "mine", Host: "127.0.0.1", Port: p.Port, Server: "https://elsewhere.example/mcp"}
	g.Book.changePreset("files", func(map[string]mcpauth.Preset) bool { return true }, &moved)

	var r *mcpauth.Refusal
	if _, err := g.BeginSignIn(context.Background(), "files"); !errors.As(err, &r) || r.Key != "client" {
		t.Fatalf("a client given for another address: %v", err)
	}
}

// A clients file that cannot be read stops a sign-in instead of signing in some other way unseen.
func TestAnUnreadableClientsFileStopsTheSignIn(t *testing.T) {
	sealedBrain(t)

	s := signInServer(t)
	g, _ := signInGateway(t, s)

	os.WriteFile(g.Book.path("signin-clients.json"), append(vault.Seal0(), []byte("damaged")...), 0o600)

	if _, err := g.BeginSignIn(context.Background(), "files"); err == nil {
		t.Fatal("signed in with the clients unreadable")
	}

	s.Seen(func() {
		if len(s.Registered) != 0 || len(s.AuthAsks) != 0 {
			t.Error("the service was asked")
		}
	})
}
