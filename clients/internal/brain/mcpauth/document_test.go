package mcpauth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/mcpauth"
	"pn-scripts-assistant/internal/brain/mcpauth/authtest"
)

/*
 * The document as published: what the MCP specification and the draft it
 * follows ask of it, read from the very bytes the Apt repository workflow
 * publishes.
 */
func TestTheClientDocumentIsWhatTheSpecificationAsks(t *testing.T) {
	raw := mcpauth.Document()

	if len(raw) > 5<<10 {
		t.Errorf("the document is %d bytes; services stop reading at 5 kB", len(raw))
	}

	var doc map[string]any

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("the document is not JSON: %v", err)
	}

	u, err := url.Parse(mcpauth.ClientDocument)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.RawQuery != "" ||
		u.Path == "" || u.Path == "/" || strings.Contains("/"+u.Path+"/", "/./") || strings.Contains("/"+u.Path+"/", "/../") {
		t.Errorf("the client id %q is not an https address with a path and nothing else", mcpauth.ClientDocument)
	}

	if u.Host != "pnscripts.github.io" || !strings.HasPrefix(u.Path, "/pn-scripts-assistant/") {
		t.Errorf("the document is published by the Apt repository workflow under pnscripts.github.io/pn-scripts-assistant, not at %s", u)
	}

	if doc["client_id"] != mcpauth.ClientDocument {
		t.Errorf("client_id %v is not the address it is published at, %s", doc["client_id"], mcpauth.ClientDocument)
	}

	if doc["client_name"] != "PN Scripts Assistant" {
		t.Errorf("client_name: %v", doc["client_name"])
	}

	want := []any{"http://127.0.0.1:" + strconv.Itoa(mcpauth.DocumentPort) + "/callback", "http://127.0.0.1/callback"}
	if got, _ := doc["redirect_uris"].([]any); len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("redirect_uris %v, want %v: the port this program listens on first, then the same without a port", doc["redirect_uris"], want)
	}

	// A public client: no secret of any kind, none written or implied.
	for _, never := range []string{"client_secret", "client_secret_expires_at", "jwks", "jwks_uri", "token_endpoint_auth_methods_supported"} {
		if _, there := doc[never]; there {
			t.Errorf("%s is in the document", never)
		}
	}

	if doc["token_endpoint_auth_method"] != "none" || doc["application_type"] != "native" {
		t.Errorf("token_endpoint_auth_method %v, application_type %v", doc["token_endpoint_auth_method"], doc["application_type"])
	}

	grants, _ := doc["grant_types"].([]any)
	if len(grants) != 2 || grants[0] != "authorization_code" || grants[1] != "refresh_token" {
		t.Errorf("grant_types: %v", doc["grant_types"])
	}

	if r, _ := doc["response_types"].([]any); len(r) != 1 || r[0] != "code" {
		t.Errorf("response_types: %v", doc["response_types"])
	}

	// Its links are our own pages.
	for _, k := range []string{"client_uri", "logo_uri"} {
		v, _ := doc[k].(string)
		if !strings.HasPrefix(v, "https://pnscripts.com/") && !strings.HasPrefix(v, "https://pnscripts.github.io/pn-scripts-assistant/") {
			t.Errorf("%s %q is not one of our pages", k, v)
		}
	}

	if c := mcpauth.NewClient("x"); c.Document != mcpauth.ClientDocument || c.Port != mcpauth.DocumentPort {
		t.Errorf("a new client names %q on %d", c.Document, c.Port)
	}
}

/*
 * documentAt serves the published document at an https test address, with
 * its client id changed to that address and its port to port (a test
 * cannot rely on the real one being free): nothing else differs.
 */
func documentAt(t *testing.T, s *authtest.Server, port int) string {
	t.Helper()

	var doc map[string]any
	json.Unmarshal(bytes.ReplaceAll(mcpauth.Document(), []byte(":"+strconv.Itoa(mcpauth.DocumentPort)+"/"),
		[]byte(":"+strconv.Itoa(port)+"/")), &doc)

	var at string

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oauth/client.json" {
			http.NotFound(w, r)

			return
		}

		doc["client_id"] = at
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doc)
	}))
	t.Cleanup(ts.Close)

	at = ts.URL + "/oauth/client.json"
	s.DocClient = ts.Client()

	return at
}

func freePort(t *testing.T) int {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer l.Close()

	return l.Addr().(*net.TCPAddr).Port
}

// signInWith is a whole sign-in with the client c and, if any, a client given by hand.
func signInWith(t *testing.T, s *authtest.Server, c *mcpauth.Client, preset *mcpauth.Preset) (mcpauth.Grant, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	plan, err := c.Discover(ctx, s.Endpoint())
	if err != nil {
		return mcpauth.Grant{}, err
	}

	flow, err := c.BeginWith(ctx, plan, nil, preset)
	if err != nil {
		return mcpauth.Grant{}, err
	}

	defer flow.Cancel()

	go authtest.Browse(t, flow.URL, nil)

	return flow.Wait(ctx)
}

func asked(s *authtest.Server) (auth, token url.Values, registered, fetched int) {
	s.Seen(func() {
		if len(s.AuthAsks) > 0 {
			auth = s.AuthAsks[len(s.AuthAsks)-1]
		}

		if len(s.TokenAsks) > 0 {
			token = s.TokenAsks[len(s.TokenAsks)-1]
		}

		registered, fetched = len(s.Registered), s.DocFetches
	})

	return
}

/*
 * A service that reads documents is given the document's address as the
 * client id, the answer comes to the port the document names, and nothing
 * is registered, even where the service would let the program register.
 */
func TestAServiceThatReadsDocumentsIsGivenTheDocument(t *testing.T) {
	s := authtest.New(t)
	s.Documents, s.ExactPorts = true, true

	c := mcpauth.NewClient("PN Scripts Assistant")
	c.Port = freePort(t)
	c.Document = documentAt(t, s, c.Port)

	grant, err := signInWith(t, s, c, nil)
	if err != nil {
		t.Fatalf("sign in: %v", err)
	}

	auth, token, registered, fetched := asked(s)

	if registered != 0 {
		t.Errorf("registered %d times with a service that reads documents", registered)
	}

	if fetched == 0 {
		t.Error("the service never read the document")
	}

	redirect := "http://127.0.0.1:" + strconv.Itoa(c.Port) + "/callback"

	if auth.Get("client_id") != c.Document || token.Get("client_id") != c.Document || auth.Get("redirect_uri") != redirect {
		t.Errorf("client %q / %q, answer address %q, want %q at %q", auth.Get("client_id"), token.Get("client_id"),
			auth.Get("redirect_uri"), c.Document, redirect)
	}

	if grant.ClientID != c.Document || grant.ClientSecret != "" || grant.Preset || grant.RedirectURI != redirect {
		t.Errorf("grant client: %+v", grant)
	}
}

/*
 * The port the document names is taken: a service that also registers
 * programs is asked that way (it takes any port); one that does not gets
 * the document on a free port, which the line without a port allows.
 */
func TestATakenDocumentPortFallsBackTheWayThatStillWorks(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer held.Close()

	port := held.Addr().(*net.TCPAddr).Port

	t.Run("registers where it can", func(t *testing.T) {
		s := authtest.New(t)
		s.Documents = true

		c := mcpauth.NewClient("PN Scripts Assistant")
		c.Document, c.Port = documentAt(t, s, port), port

		grant, err := signInWith(t, s, c, nil)
		if err != nil {
			t.Fatalf("sign in: %v", err)
		}

		if _, _, registered, _ := asked(s); registered != 1 || grant.ClientID == c.Document {
			t.Errorf("registered %d times, client %q", registered, grant.ClientID)
		}
	})

	t.Run("the document on a free port where it cannot", func(t *testing.T) {
		s := authtest.New(t)
		s.Documents, s.NoRegister = true, true

		c := mcpauth.NewClient("PN Scripts Assistant")
		c.Document, c.Port = documentAt(t, s, port), port

		grant, err := signInWith(t, s, c, nil)
		if err != nil {
			t.Fatalf("sign in: %v", err)
		}

		u, _ := url.Parse(grant.RedirectURI)
		if grant.ClientID != c.Document || u.Port() == strconv.Itoa(port) || u.Hostname() != "127.0.0.1" {
			t.Errorf("client %q answered at %q", grant.ClientID, grant.RedirectURI)
		}
	})
}

// A service that does not read documents is asked to register, as a native program.
func TestWithoutDocumentsTheProgramRegistersAsANativeOne(t *testing.T) {
	s := authtest.New(t)

	c := mcpauth.NewClient("PN Scripts Assistant")
	c.Port = freePort(t)

	if _, err := signInWith(t, s, c, nil); err != nil {
		t.Fatalf("sign in: %v", err)
	}

	var body map[string]any

	s.Seen(func() {
		if len(s.Registered) == 1 {
			body = s.Registered[0]
		}
	})

	if body == nil || body["application_type"] != "native" || body["token_endpoint_auth_method"] != "none" ||
		body["client_name"] != "PN Scripts Assistant" {
		t.Errorf("registration asked: %v", body)
	}

	auth, _, _, fetched := asked(s)
	if fetched != 0 || auth.Get("client_id") == c.Document {
		t.Errorf("the document was given to a service that does not read them: %q", auth.Get("client_id"))
	}
}

// A service that reads neither and has no client from the person says so.
func TestNeitherDocumentsNorRegistrationNorAClientSaysSo(t *testing.T) {
	s := authtest.New(t)
	s.NoRegister = true

	_, err := signInWith(t, s, mcpauth.NewClient("PN Scripts Assistant"), nil)

	var r *mcpauth.Refusal
	if !errors.As(err, &r) || r.Key != "register" {
		t.Fatalf("got %v, want the register refusal", err)
	}
}

/*
 * A client the person made by hand comes first, before the document and
 * registration, on the answer address they registered for it, and proves
 * its secret the way the service names.
 */
func TestAClientGivenByHandComesFirst(t *testing.T) {
	for _, method := range []string{"client_secret_basic", "client_secret_post"} {
		t.Run(method, func(t *testing.T) {
			s := authtest.New(t)
			s.Documents = true
			s.Methods = []string{method}

			c := mcpauth.NewClient("PN Scripts Assistant")
			c.Port = freePort(t)
			c.Document = documentAt(t, s, c.Port)

			preset := &mcpauth.Preset{ClientID: "made-by-hand", Secret: "s3cr&t=+", Host: "127.0.0.1", Port: freePort(t)}
			s.Preregister("made-by-hand", "s3cr&t=+", method, preset.Redirect())

			grant, err := signInWith(t, s, c, preset)
			if err != nil {
				t.Fatalf("sign in: %v", err)
			}

			auth, token, registered, fetched := asked(s)

			if registered != 0 || fetched != 0 {
				t.Errorf("registered %d times and read the document %d times beside a client given by hand", registered, fetched)
			}

			if auth.Get("client_id") != "made-by-hand" || auth.Get("redirect_uri") != preset.Redirect() {
				t.Errorf("asked as %q at %q", auth.Get("client_id"), auth.Get("redirect_uri"))
			}

			// The secret goes the one way the service named, never in the address.
			if strings.Contains(auth.Encode(), "s3cr") {
				t.Error("the secret was in the address the person opens")
			}

			if (method == "client_secret_post") != (token.Get("client_secret") != "") {
				t.Errorf("%s: client_secret in the form %q", method, token.Get("client_secret"))
			}

			if !grant.Preset || grant.ClientID != "made-by-hand" || grant.ClientSecret != "s3cr&t=+" || grant.ClientAuth != method {
				t.Errorf("grant: %+v", grant)
			}
		})
	}
}

// The localhost form many services' pages ask for is answered there too.
func TestAClientGivenByHandMayAnswerAtLocalhost(t *testing.T) {
	s := authtest.New(t)

	preset := &mcpauth.Preset{ClientID: "public-one", Host: "localhost", Port: freePort(t)}
	s.Preregister("public-one", "", "", preset.Redirect())

	if !strings.HasPrefix(preset.Redirect(), "http://localhost:") {
		t.Fatalf("redirect %q", preset.Redirect())
	}

	grant, err := signInWith(t, s, mcpauth.NewClient("PN Scripts Assistant"), preset)
	if err != nil {
		t.Fatalf("sign in: %v", err)
	}

	if grant.RedirectURI != preset.Redirect() || grant.ClientSecret != "" {
		t.Errorf("grant: %+v", grant)
	}
}

// Made with one sign-in service, it is never offered to another (Authorization Server Binding).
func TestAClientGivenByHandIsForItsOwnServiceOnly(t *testing.T) {
	s := authtest.New(t)

	preset := &mcpauth.Preset{ClientID: "made-by-hand", Host: "127.0.0.1", Port: freePort(t), Issuer: "https://elsewhere.example"}
	s.Preregister("made-by-hand", "", "", preset.Redirect())

	_, err := signInWith(t, s, mcpauth.NewClient("PN Scripts Assistant"), preset)

	var r *mcpauth.Refusal
	if !errors.As(err, &r) || r.Key != "client" {
		t.Fatalf("got %v, want the client refusal", err)
	}

	if auth, _, _, _ := asked(s); auth != nil {
		t.Errorf("the service was asked to authorize: %v", auth)
	}
}

// Its port held by another program is said as such, not as a failed sign-in.
func TestAClientGivenByHandOnATakenPortSaysSo(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer held.Close()

	s := authtest.New(t)
	preset := &mcpauth.Preset{ClientID: "made-by-hand", Host: "127.0.0.1", Port: held.Addr().(*net.TCPAddr).Port}

	_, err = signInWith(t, s, mcpauth.NewClient("PN Scripts Assistant"), preset)

	var r *mcpauth.Refusal
	if !errors.As(err, &r) || r.Key != "port" {
		t.Fatalf("got %v, want the port refusal", err)
	}
}

func TestAClientGivenByHandIsChecked(t *testing.T) {
	good := mcpauth.Preset{ClientID: "abc", Host: "127.0.0.1", Port: 8080}

	if err := good.Check(); err != nil {
		t.Fatalf("a good client: %v", err)
	}

	for name, change := range map[string]func(*mcpauth.Preset){
		"no id":            func(p *mcpauth.Preset) { p.ClientID = "" },
		"space in id":      func(p *mcpauth.Preset) { p.ClientID = "a b" },
		"line in id":       func(p *mcpauth.Preset) { p.ClientID = "a\nb" },
		"long id":          func(p *mcpauth.Preset) { p.ClientID = strings.Repeat("a", 256) },
		"letter not ascii": func(p *mcpauth.Preset) { p.ClientID = "клиент" },
		"space in secret":  func(p *mcpauth.Preset) { p.Secret = "a b" },
		"long secret":      func(p *mcpauth.Preset) { p.Secret = strings.Repeat("a", 513) },
		"another host":     func(p *mcpauth.Preset) { p.Host = "example.com" },
		"all addresses":    func(p *mcpauth.Preset) { p.Host = "0.0.0.0" },
		"low port":         func(p *mcpauth.Preset) { p.Port = 80 },
		"no port":          func(p *mcpauth.Preset) { p.Port = 0 },
		"high port":        func(p *mcpauth.Preset) { p.Port = 65536 },
	} {
		p := good
		change(&p)

		if err := p.Check(); !errors.Is(err, mcpauth.ErrPreset) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

/*
 * A client the person took back is not used again through the grant it
 * left, and the document's grant is not reused on its old port: each is
 * named afresh.
 */
func TestAnEarlierClientIsReusedOnlyWhenItWasRegistered(t *testing.T) {
	s := authtest.New(t)
	s.Documents = true

	c := mcpauth.NewClient("PN Scripts Assistant")
	c.Port = freePort(t)
	c.Document = documentAt(t, s, c.Port)

	preset := &mcpauth.Preset{ClientID: "made-by-hand", Host: "127.0.0.1", Port: freePort(t)}
	s.Preregister("made-by-hand", "", "", preset.Redirect())

	first, err := signInWith(t, s, c, preset)
	if err != nil {
		t.Fatalf("first sign-in: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	plan, err := c.Discover(ctx, s.Endpoint())
	if err != nil {
		t.Fatal(err)
	}

	flow, err := c.BeginWith(ctx, plan, &first, nil)
	if err != nil {
		t.Fatal(err)
	}

	defer flow.Cancel()

	go authtest.Browse(t, flow.URL, nil)

	second, err := flow.Wait(ctx)
	if err != nil {
		t.Fatalf("second sign-in: %v", err)
	}

	if second.ClientID != c.Document || second.Preset {
		t.Errorf("after the client was taken back: %+v", second)
	}
}

// The workflow that publishes the document publishes this file, and checks it there.
func TestTheDocumentIsPublishedFromThisFile(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", ".github", "workflows", "apt-repo.yml"))
	if err != nil {
		t.Fatal(err)
	}

	for _, line := range []string{
		"cp clients/internal/brain/mcpauth/client.json site/oauth/client.json",
		"- 'clients/internal/brain/mcpauth/client.json'",
		"url=" + mcpauth.ClientDocument,
	} {
		if !strings.Contains(string(raw), line) {
			t.Errorf("apt-repo.yml does not have %q", line)
		}
	}
}

/*
 * localhost is reached by 127.0.0.1 or ::1, whichever the browser tries
 * first: another program holding either one would take the answer, so
 * either held is the port refusal (found by the review: ::1 held was
 * skipped and the answer went to that program).
 */
func TestALocalhostClientRefusesWhenEitherAddressIsHeld(t *testing.T) {
	held, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("this computer has no ::1")
	}

	defer held.Close()

	s := authtest.New(t)
	preset := &mcpauth.Preset{ClientID: "public-one", Host: "localhost", Port: held.Addr().(*net.TCPAddr).Port}
	s.Preregister("public-one", "", "", preset.Redirect())

	_, err = signInWith(t, s, mcpauth.NewClient("PN Scripts Assistant"), preset)

	var r *mcpauth.Refusal
	if !errors.As(err, &r) || r.Key != "port" {
		t.Fatalf("got %v, want the port refusal", err)
	}

	// And 127.0.0.1 was let go again: the same port can be taken now.
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(preset.Port))
	if err != nil {
		t.Fatalf("127.0.0.1 was kept after the refusal: %v", err)
	}

	l.Close()
}

/*
 * A client given for one server's address is not used for another (found
 * by the review: an integration whose address changed sent the client, and
 * at the token its secret, to whatever service the new address named
 * before the first sign-in had bound it).
 */
func TestAClientGivenByHandIsForItsServerOnly(t *testing.T) {
	s := authtest.New(t)

	preset := &mcpauth.Preset{ClientID: "made-by-hand", Secret: "pw", Host: "127.0.0.1", Port: freePort(t), Server: "https://another.example/mcp"}
	s.Preregister("made-by-hand", "pw", "client_secret_basic", preset.Redirect())

	_, err := signInWith(t, s, mcpauth.NewClient("PN Scripts Assistant"), preset)

	var r *mcpauth.Refusal
	if !errors.As(err, &r) || r.Key != "client" {
		t.Fatalf("got %v, want the client refusal", err)
	}

	preset.Server = s.Endpoint()

	if _, err := signInWith(t, s, mcpauth.NewClient("PN Scripts Assistant"), preset); err != nil {
		t.Fatalf("for its own server: %v", err)
	}
}

// A service that takes a secret neither way this program sends one is not sent it.
func TestASecretIsNotSentAWayTheServiceDoesNotTake(t *testing.T) {
	s := authtest.New(t)
	s.Methods = []string{"private_key_jwt"}

	preset := &mcpauth.Preset{ClientID: "made-by-hand", Secret: "pw", Host: "127.0.0.1", Port: freePort(t)}
	s.Preregister("made-by-hand", "pw", "client_secret_basic", preset.Redirect())

	_, err := signInWith(t, s, mcpauth.NewClient("PN Scripts Assistant"), preset)

	var r *mcpauth.Refusal
	if !errors.As(err, &r) || r.Key != "secret" {
		t.Fatalf("got %v, want the secret refusal", err)
	}

	if auth, _, _, _ := asked(s); auth != nil {
		t.Error("the service was asked to authorize")
	}

	// A public client is fine there: it has no secret to send.
	preset.Secret = ""
	s.Preregister("made-by-hand", "", "", preset.Redirect())
	s.Seen(func() { delete(s.Secrets, "made-by-hand") })

	if _, err := signInWith(t, s, mcpauth.NewClient("PN Scripts Assistant"), preset); err != nil {
		t.Fatalf("a public client: %v", err)
	}
}

// Signing out proves the secret the way the service names, as the token request does.
func TestSigningOutWithAClientGivenByHandProvesItsSecret(t *testing.T) {
	for _, method := range []string{"client_secret_basic", "client_secret_post"} {
		t.Run(method, func(t *testing.T) {
			s := authtest.New(t)
			s.Methods = []string{method}

			preset := &mcpauth.Preset{ClientID: "made-by-hand", Secret: "pw&=", Host: "127.0.0.1", Port: freePort(t)}
			s.Preregister("made-by-hand", "pw&=", method, preset.Redirect())

			c := mcpauth.NewClient("PN Scripts Assistant")

			grant, err := signInWith(t, s, c, preset)
			if err != nil {
				t.Fatalf("sign in: %v", err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			if err := c.Revoke(ctx, grant); err != nil {
				t.Fatalf("revoke: %v", err)
			}

			s.Seen(func() {
				if s.Live(grant.Access) || s.Live(grant.Refresh) {
					t.Error("a token is still live after signing out")
				}
			})
		})
	}
}
