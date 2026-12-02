package mcpauth_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/mcpauth"
	"pn-scripts-assistant/internal/brain/mcpauth/authtest"
)

func signIn(t *testing.T, s *authtest.Server, previous *mcpauth.Grant) (mcpauth.Grant, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	c := mcpauth.NewClient("PN Scripts Assistant")

	plan, err := c.Discover(ctx, s.Endpoint())
	if err != nil {
		return mcpauth.Grant{}, err
	}

	flow, err := c.Begin(ctx, plan, previous)
	if err != nil {
		return mcpauth.Grant{}, err
	}

	defer flow.Cancel()

	go authtest.Browse(t, flow.URL, nil)

	return flow.Wait(ctx)
}

// The whole way, as a person goes it: the server says who signs people in,
// the program registers, the person signs in in their own browser, and the
// code comes back to a loopback address once.
func TestSigningInTakesTheWholeWayWithPKCE(t *testing.T) {
	s := authtest.New(t)

	grant, err := signIn(t, s, nil)
	if err != nil {
		t.Fatalf("sign in: %v", err)
	}

	if grant.Access == "" || grant.Refresh == "" || grant.Server != s.Endpoint() || grant.Resource != s.Endpoint() ||
		grant.Issuer != s.AS.URL || grant.ClientID == "" {
		t.Fatalf("grant: %+v", grant)
	}

	var asks, tokens int
	var asked, got url.Values

	s.Seen(func() {
		asks, tokens = len(s.AuthAsks), len(s.TokenAsks)
		if asks == 1 && tokens == 1 {
			asked, got = s.AuthAsks[0], s.TokenAsks[0]
		}
	})

	if asks != 1 || tokens != 1 {
		t.Fatalf("asked %d times to authorize and %d for a token", asks, tokens)
	}

	// The verifier sent with the code is the one the challenge was made from.
	sum := sha256.Sum256([]byte(got.Get("code_verifier")))
	if asked.Get("code_challenge_method") != "S256" || base64.RawURLEncoding.EncodeToString(sum[:]) != asked.Get("code_challenge") {
		t.Errorf("PKCE: challenge %q (%s), verifier %q", asked.Get("code_challenge"), asked.Get("code_challenge_method"), got.Get("code_verifier"))
	}

	if len(got.Get("code_verifier")) < 43 || len(asked.Get("state")) < 32 {
		t.Errorf("verifier or state too short: %q %q", got.Get("code_verifier"), asked.Get("state"))
	}

	// The resource goes with both requests (RFC 8707).
	if asked.Get("resource") != s.Endpoint() || got.Get("resource") != s.Endpoint() {
		t.Errorf("resource: %q and %q", asked.Get("resource"), got.Get("resource"))
	}

	// The scope the server challenged with, and offline access for a refresh.
	if asked.Get("scope") != "files:read offline_access" {
		t.Errorf("scope asked: %q", asked.Get("scope"))
	}

	redirect, _ := url.Parse(asked.Get("redirect_uri"))
	if redirect.Scheme != "http" || redirect.Hostname() != "127.0.0.1" || redirect.Port() == "" || redirect.Path != "/callback" {
		t.Errorf("redirect: %s", redirect)
	}
}

// Somebody who saw the code in the address bar cannot use it: the token
// endpoint wants the verifier, which never left this program.
func TestAStolenCodeIsWorthNothingWithoutTheVerifier(t *testing.T) {
	s := authtest.New(t)

	if _, err := signIn(t, s, nil); err != nil {
		t.Fatal(err)
	}

	var stolen string
	var asked url.Values

	s.Seen(func() {
		for c := range s.Codes {
			stolen = c
		}
		asked = s.AuthAsks[0]
	})

	resp, err := http.PostForm(s.AS.URL+"/token", url.Values{"grant_type": {"authorization_code"}, "code": {stolen},
		"client_id": {asked.Get("client_id")}, "redirect_uri": {asked.Get("redirect_uri")}, "code_verifier": {strings.Repeat("a", 43)},
		"resource": {asked.Get("resource")}})
	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		t.Error("the stand-in gave a token for a wrong verifier; the test proves nothing")
	}
}

// A callback with a state this program did not make is refused, the
// sign-in goes on waiting for the real one, and nothing is exchanged twice.
func TestAWrongStateIsRefusedAndTheRealOneStillWorks(t *testing.T) {
	s := authtest.New(t)
	c := mcpauth.NewClient("PN Scripts Assistant")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	plan, err := c.Discover(ctx, s.Endpoint())
	if err != nil {
		t.Fatal(err)
	}

	flow, err := c.Begin(ctx, plan, nil)
	if err != nil {
		t.Fatal(err)
	}

	defer flow.Cancel()

	var real *url.URL

	status, _ := authtest.Browse(t, flow.URL, func(back *url.URL) {
		copied := *back
		real = &copied

		q := back.Query()
		q.Set("state", "somebody-elses-state")
		back.RawQuery = q.Encode()
	})

	if status != http.StatusBadRequest {
		t.Errorf("a wrong state was answered %d", status)
	}

	// No state at all, and a request to another path, are refused too.
	q := real.Query()
	q.Del("state")
	stateless := *real
	stateless.RawQuery = q.Encode()

	if status, _ := authtest.Visit(t, stateless.String()); status != http.StatusBadRequest {
		t.Errorf("no state was answered %d", status)
	}

	var exchanged int
	s.Seen(func() { exchanged = s.Exchanged })

	if exchanged != 0 {
		t.Fatalf("a code was exchanged for a callback with a wrong state")
	}

	if status, _ := authtest.Visit(t, real.String()); status != http.StatusOK {
		t.Errorf("the real callback was answered %d", status)
	}

	grant, err := flow.Wait(ctx)
	if err != nil || grant.Access == "" {
		t.Fatalf("the real callback did not finish the sign-in: %v", err)
	}

	// Once used, the address answers nothing any more.
	if status, _ := authtest.Visit(t, real.String()); status == http.StatusOK {
		t.Error("the callback was taken a second time")
	}
}

// RFC 9207: an authorization response that says another server issued it
// is refused before its code goes anywhere.
func TestAnAnswerFromAnotherIssuerIsRefused(t *testing.T) {
	s := authtest.New(t)
	s.SendIss, s.IssClaimed = true, "https://attacker.example"

	_, err := signIn(t, s, nil)

	var r *mcpauth.Refusal
	if !errors.As(err, &r) || r.Key != "issuer" {
		t.Fatalf("another issuer: %v", err)
	}

	s.Seen(func() {
		if s.Exchanged != 0 || len(s.TokenAsks) != 0 {
			t.Error("the code went to the token endpoint")
		}
	})
}

// A server that says it sends iss and then does not is refused too.
func TestAMissingIssuerIsRefusedWhenItWasPromised(t *testing.T) {
	s := authtest.New(t)
	s.SendIss = true

	if _, err := signIn(t, s, nil); err != nil {
		t.Fatalf("with iss: %v", err)
	}

	s2 := authtest.New(t)
	s2.SendIss = true
	s2.IssClaimed = ""

	c := mcpauth.NewClient("PN Scripts Assistant")
	ctx := context.Background()

	plan, _ := c.Discover(ctx, s2.Endpoint())
	flow, err := c.Begin(ctx, plan, nil)
	if err != nil {
		t.Fatal(err)
	}

	defer flow.Cancel()

	go authtest.Browse(t, flow.URL, func(back *url.URL) {
		q := back.Query()
		q.Del("iss")
		back.RawQuery = q.Encode()
	})

	wait, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	if _, err := flow.Wait(wait); err == nil {
		t.Error("an answer without the promised iss was taken")
	}
}

// No PKCE with S256, no sign-in: the spec says refuse.
func TestNoS256MeansNoSignIn(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*authtest.Server)
	}{
		{"plain only", func(s *authtest.Server) { s.NoS256 = true }},
		{"none named", func(s *authtest.Server) { s.NoChallenges = true }},
	} {
		s := authtest.New(t)
		tc.set(s)

		_, err := mcpauth.NewClient("x").Discover(context.Background(), s.Endpoint())

		var r *mcpauth.Refusal
		if !errors.As(err, &r) || r.Key != "pkce" {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

// Metadata that names another issuer than the one it was fetched for is
// somebody else's, and is not used.
func TestMetadataOfAnotherIssuerIsRefused(t *testing.T) {
	s := authtest.New(t)
	s.OtherIssuer = "https://honest.example"

	_, err := mcpauth.NewClient("x").Discover(context.Background(), s.Endpoint())

	var r *mcpauth.Refusal
	if !errors.As(err, &r) || r.Key != "issuer" {
		t.Fatalf("another issuer's metadata: %v", err)
	}
}

// Protected resource metadata for another server is not taken as this one's.
func TestResourceMetadataForAnotherServerIsRefused(t *testing.T) {
	s := authtest.New(t)
	s.Resource = "https://elsewhere.example/mcp"

	_, err := mcpauth.NewClient("x").Discover(context.Background(), s.Endpoint())

	var r *mcpauth.Refusal
	if !errors.As(err, &r) || r.Key != "resource" {
		t.Fatalf("another resource: %v", err)
	}
}

// A sign-in address that is not https (or http on this computer) is never
// handed to the browser: javascript:, file: and plain http elsewhere.
func TestOnlyWebAddressesAreOpened(t *testing.T) {
	for _, at := range []string{"javascript:alert(1)", "file:///etc/passwd", "http://auth.example/authorize",
		"https://user:pass@auth.example/authorize", "ms-settings:", "https://auth.example/authorize#x", "/authorize"} {
		s := authtest.New(t)
		s.AuthorizeAt = at

		_, err := mcpauth.NewClient("x").Discover(context.Background(), s.Endpoint())

		var r *mcpauth.Refusal
		if !errors.As(err, &r) || r.Key != "address" {
			t.Errorf("%s: %v", at, err)
		}
	}
}

// Discovery finds what it needs without the header's link, at the root, and
// through OpenID configuration.
func TestDiscoveryFallsBackInTheOrderTheSpecGives(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*authtest.Server)
	}{
		{"no link, metadata at the path", func(s *authtest.Server) { s.NoHeaderLink = true }},
		{"no link, metadata at the root", func(s *authtest.Server) { s.NoHeaderLink, s.RootMetaOnly = true, true }},
		{"OpenID configuration only", func(s *authtest.Server) { s.OIDCOnly = true }},
	} {
		s := authtest.New(t)
		tc.set(s)

		if _, err := signIn(t, s, nil); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

// No registration offered and no client given: said, not guessed.
func TestAServerWithoutRegistrationSaysSo(t *testing.T) {
	s := authtest.New(t)
	s.NoRegister = true

	_, err := signIn(t, s, nil)

	var r *mcpauth.Refusal
	if !errors.As(err, &r) || r.Key != "register" {
		t.Fatalf("no registration: %v", err)
	}
}

// A second sign-in to the same server keeps the client it registered, and
// asks for the scopes granted before as well as the new ones.
func TestSigningInAgainKeepsTheClientAndTheScopes(t *testing.T) {
	s := authtest.New(t)

	first, err := signIn(t, s, nil)
	if err != nil {
		t.Fatal(err)
	}

	first.Scope = "files:read files:write"

	second, err := signIn(t, s, &first)
	if err != nil {
		t.Fatal(err)
	}

	s.Seen(func() {
		if second.ClientID != first.ClientID || len(s.Clients) != 1 {
			t.Errorf("registered again: %s then %s (%d clients)", first.ClientID, second.ClientID, len(s.Clients))
		}

		if got := s.AuthAsks[1].Get("scope"); got != "files:read files:write offline_access" {
			t.Errorf("scope on the second sign-in: %q", got)
		}
	})
}

// The person never answers: the wait ends with the context, and the
// loopback address is closed.
func TestASignInNobodyFinishesEnds(t *testing.T) {
	s := authtest.New(t)
	c := mcpauth.NewClient("x")

	plan, err := c.Discover(context.Background(), s.Endpoint())
	if err != nil {
		t.Fatal(err)
	}

	flow, err := c.Begin(context.Background(), plan, nil)
	if err != nil {
		t.Fatal(err)
	}

	redirect := flow.Redirect()

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	if _, err := flow.Wait(ctx); err == nil {
		t.Fatal("a sign-in nobody finished returned a grant")
	}

	if status, _ := authtest.Visit(t, redirect+"?code=x&state=y"); status != 0 {
		t.Errorf("the loopback address still answered %d", status)
	}
}

// Tokens are sent only to the server they were given for.
func TestATokenIsOnlyForItsServer(t *testing.T) {
	s := authtest.New(t)

	grant, err := signIn(t, s, nil)
	if err != nil {
		t.Fatal(err)
	}

	session := mcpauth.NewSession(mcpauth.NewClient("x"), grant, nil)

	if token, err := session.TokenFor(context.Background(), s.Endpoint()); err != nil || token != grant.Access {
		t.Errorf("its own server: %q %v", token, err)
	}

	for _, other := range []string{s.AS.URL + "/mcp", strings.Replace(s.Endpoint(), "127.0.0.1", "localhost", 1),
		s.MCP.URL + "/other", strings.Replace(s.Endpoint(), "http://", "https://", 1), s.Endpoint() + "/../x"} {
		if token, err := session.TokenFor(context.Background(), other); err == nil || token != "" {
			t.Errorf("%s was given the token", other)
		}
	}
}

// A token close to its end is refreshed before it is used; the new one
// is kept.
func TestATokenIsRefreshedBeforeItEnds(t *testing.T) {
	s := authtest.New(t)
	s.Lifetime = 30 * time.Second

	grant, err := signIn(t, s, nil)
	if err != nil {
		t.Fatal(err)
	}

	var kept []mcpauth.Grant

	session := mcpauth.NewSession(mcpauth.NewClient("x"), grant, func(g mcpauth.Grant) error { kept = append(kept, g); return nil })

	token, err := session.TokenFor(context.Background(), s.Endpoint())
	if err != nil {
		t.Fatal(err)
	}

	var refreshed int
	s.Seen(func() { refreshed = s.Refreshed })

	if token == grant.Access || refreshed != 1 || len(kept) != 1 || kept[0].Access != token || kept[0].Refresh == grant.Refresh {
		t.Fatalf("not refreshed: token %q, refreshed %d, kept %d", token, refreshed, len(kept))
	}

	// Scope and the client stay; only the tokens change.
	if kept[0].ClientID != grant.ClientID || kept[0].Server != grant.Server {
		t.Errorf("refresh lost the grant's binding: %+v", kept[0])
	}

	// Two at once refresh once.
	s.Seen(func() { s.Lifetime = time.Hour })
	soon := kept[0]
	soon.Expires = time.Now().Add(10 * time.Second)
	again := mcpauth.NewSession(mcpauth.NewClient("x"), soon, nil)

	done := make(chan string, 2)
	for range 2 {
		go func() { tok, _ := again.TokenFor(context.Background(), s.Endpoint()); done <- tok }()
	}

	if a, b := <-done, <-done; a != b || a == "" {
		t.Errorf("two callers got %q and %q", a, b)
	}

	s.Seen(func() { refreshed = s.Refreshed })

	if refreshed != 2 {
		t.Errorf("refreshed %d times", refreshed)
	}
}

// After the server refuses a token: refreshed once if it can be, otherwise
// the person is asked to sign in again.
func TestARevokedGrantAsksToSignInAgain(t *testing.T) {
	s := authtest.New(t)

	grant, err := signIn(t, s, nil)
	if err != nil {
		t.Fatal(err)
	}

	session := mcpauth.NewSession(mcpauth.NewClient("x"), grant, nil)

	if err := session.Renew(context.Background(), grant.Access); err != nil {
		t.Fatalf("a refusal of a live grant: %v", err)
	}

	s.RevokeAll()

	current, _ := session.TokenFor(context.Background(), s.Endpoint())

	if err := session.Renew(context.Background(), current); !errors.Is(err, mcpauth.ErrSignIn) {
		t.Fatalf("a revoked grant: %v", err)
	}

	// A grant with no refresh token cannot be renewed at all.
	bare := grant
	bare.Refresh = ""

	if err := mcpauth.NewSession(mcpauth.NewClient("x"), bare, nil).Renew(context.Background(), bare.Access); !errors.Is(err, mcpauth.ErrSignIn) {
		t.Errorf("no refresh token: %v", err)
	}
}

// Revoking at sign-out reaches the authorization server.
func TestSigningOutRevokes(t *testing.T) {
	s := authtest.New(t)

	grant, err := signIn(t, s, nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := mcpauth.NewClient("x").Revoke(context.Background(), grant); err != nil {
		t.Fatal(err)
	}

	s.Seen(func() {
		if len(s.Revoked) != 2 || s.Access[grant.Access] || s.Refreshes[grant.Refresh] {
			t.Errorf("revoked %v", s.Revoked)
		}
	})
}

func TestChallengesAreRead(t *testing.T) {
	for _, tc := range []struct {
		in   []string
		want mcpauth.Challenge
		ok   bool
	}{
		{[]string{`Bearer resource_metadata="https://a.example/.well-known/oauth-protected-resource", scope="files:read"`},
			mcpauth.Challenge{ResourceMetadata: "https://a.example/.well-known/oauth-protected-resource", Scope: "files:read"}, true},
		{[]string{`Basic realm="x"`, `Bearer error="insufficient_scope", scope="a b", error_description="needs \"b\""`},
			mcpauth.Challenge{Error: "insufficient_scope", Scope: "a b", Description: `needs "b"`}, true},
		{[]string{`Basic realm="x"`}, mcpauth.Challenge{}, false},
		{[]string{`bearer`}, mcpauth.Challenge{}, true},
		{[]string{`Bearer realm="x", Basic realm="y"`}, mcpauth.Challenge{}, true},
	} {
		got, ok := mcpauth.ParseChallenge(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("%q: %+v %v", tc.in, got, ok)
		}
	}
}

// Every refusal has a key the page can say in Bulgarian.
func TestEveryRefusalHasAKey(t *testing.T) {
	keys := map[string]bool{}
	for _, k := range mcpauth.RefusalKeys() {
		keys[k] = true
	}

	for _, k := range []string{"pkce", "issuer", "resource", "address", "register", "state", "denied", "metadata", "token"} {
		if !keys[k] {
			t.Errorf("no key %q", k)
		}
	}
}
