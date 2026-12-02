/*
Package authtest is a stand-in authorization server and a stand-in MCP
server for tests, each on its own origin, written from the specifications
rather than from package mcpauth.
*/
package authtest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

/*
 * Server is a stand-in authorization server and MCP server: the
 * authorization server checks PKCE (S256), the redirect, the client and the
 * resource the way a strict one does, and counts what it was sent, so a test
 * can say what reached it and what did not.
 */
type Server struct {
	t *testing.T

	AS  *httptest.Server
	MCP *httptest.Server

	mu sync.Mutex

	// Settings a test changes before signing in.
	NoS256       bool          // metadata offers plain PKCE only
	NoChallenges bool          // metadata names no PKCE method at all
	OtherIssuer  string        // metadata claims another issuer
	SendIss      bool          // authorization responses carry iss
	IssClaimed   string        // iss the response carries (default: the issuer)
	Lifetime     time.Duration // access token lifetime
	AuthorizeAt  string        // authorization_endpoint override
	Resource     string        // the resource the MCP server's metadata names (default: its URL)
	NoHeaderLink bool          // the 401 names no resource_metadata
	RootMetaOnly bool          // protected resource metadata only at the root
	OIDCOnly     bool          // authorization server metadata only as OpenID configuration
	NoRegister   bool          // no dynamic client registration
	NoRevoke     bool          // no revocation endpoint
	Require      string        // a scope every signed-in request needs (a 403 step-up otherwise)

	// Then answers what a signed-in request asks; nil answers {} to all.
	Then http.Handler

	// What it saw.
	Clients     map[string]string // client id -> its redirect
	Codes       map[string]code
	Access      map[string]string // live access tokens, and the scope each has
	Refreshes   map[string]string // live refresh tokens, and the scope each renews
	Refreshed   int
	Exchanged   int
	TokenAsks   []url.Values
	AuthAsks    []url.Values
	SeenBearers []string // every Authorization header the MCP server saw
	Revoked     []string
}

type code struct {
	client, redirect, challenge, method, resource, scope string
	used                                                 bool
}

func New(t *testing.T) *Server {
	t.Helper()

	s := &Server{t: t, Lifetime: time.Hour, Clients: map[string]string{}, Codes: map[string]code{},
		Access: map[string]string{}, Refreshes: map[string]string{}}

	s.AS = httptest.NewServer(http.HandlerFunc(s.serveAS))
	s.MCP = httptest.NewServer(http.HandlerFunc(s.serveMCP))

	t.Cleanup(s.AS.Close)
	t.Cleanup(s.MCP.Close)

	return s
}

// Endpoint is the MCP server's address, with a path as most have.
func (s *Server) Endpoint() string { return s.MCP.URL + "/mcp" }

func (s *Server) issuer() string {
	if s.OtherIssuer != "" {
		return s.OtherIssuer
	}

	return s.AS.URL
}

func (s *Server) serveAS(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch r.URL.Path {
	case "/.well-known/oauth-authorization-server", "/.well-known/openid-configuration":
		if s.OIDCOnly != (r.URL.Path == "/.well-known/openid-configuration") {
			http.NotFound(w, r)

			return
		}

		meta := map[string]any{
			"issuer":                   s.issuer(),
			"authorization_endpoint":   s.AS.URL + "/authorize",
			"token_endpoint":           s.AS.URL + "/token",
			"scopes_supported":         []string{"files:read", "files:write", "offline_access"},
			"response_types_supported": []string{"code"},
			"authorization_response_iss_parameter_supported": s.SendIss,
		}

		if s.AuthorizeAt != "" {
			meta["authorization_endpoint"] = s.AuthorizeAt
		}

		if !s.NoRevoke {
			meta["revocation_endpoint"] = s.AS.URL + "/revoke"
		}

		if !s.NoRegister {
			meta["registration_endpoint"] = s.AS.URL + "/register"
		}

		switch {
		case s.NoChallenges:
		case s.NoS256:
			meta["code_challenge_methods_supported"] = []string{"plain"}
		default:
			meta["code_challenge_methods_supported"] = []string{"S256"}
		}

		json.NewEncoder(w).Encode(meta)
	case "/register":
		var asked struct {
			RedirectURIs []string `json:"redirect_uris"`
			Method       string   `json:"token_endpoint_auth_method"`
		}

		if json.NewDecoder(r.Body).Decode(&asked) != nil || len(asked.RedirectURIs) != 1 || asked.Method != "none" {
			http.Error(w, `{"error":"invalid_client_metadata"}`, http.StatusBadRequest)

			return
		}

		id := fmt.Sprintf("client-%d", len(s.Clients)+1)
		s.Clients[id] = asked.RedirectURIs[0]

		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{"client_id": id, "redirect_uris": asked.RedirectURIs,
			"token_endpoint_auth_method": "none"})
	case "/authorize":
		q := r.URL.Query()
		s.AuthAsks = append(s.AuthAsks, q)

		redirect, known := s.Clients[q.Get("client_id")]
		if !known || redirect != q.Get("redirect_uri") || q.Get("response_type") != "code" ||
			q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
			http.Error(w, "bad authorization request", http.StatusBadRequest)

			return
		}

		c := fmt.Sprintf("code-%d", len(s.Codes)+1)
		s.Codes[c] = code{client: q.Get("client_id"), redirect: redirect, challenge: q.Get("code_challenge"),
			method: q.Get("code_challenge_method"), resource: q.Get("resource"), scope: q.Get("scope")}

		back, _ := url.Parse(redirect)
		v := url.Values{"code": {c}, "state": {q.Get("state")}}

		if s.SendIss || s.IssClaimed != "" {
			v.Set("iss", orElse(s.IssClaimed, s.issuer()))
		}

		back.RawQuery = v.Encode()

		http.Redirect(w, r, back.String(), http.StatusFound)
	case "/token":
		r.ParseForm()
		s.TokenAsks = append(s.TokenAsks, r.PostForm)

		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			c, ok := s.Codes[r.PostForm.Get("code")]

			sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			if !ok || c.used || c.client != r.PostForm.Get("client_id") || c.redirect != r.PostForm.Get("redirect_uri") ||
				base64.RawURLEncoding.EncodeToString(sum[:]) != c.challenge || c.resource != r.PostForm.Get("resource") {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})

				return
			}

			c.used = true
			s.Codes[r.PostForm.Get("code")] = c
			s.Exchanged++

			s.issue(w, c.scope)
		case "refresh_token":
			old := r.PostForm.Get("refresh_token")
			scope, live := s.Refreshes[old]
			if !live {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})

				return
			}

			delete(s.Refreshes, old) // rotated
			s.Refreshed++

			s.issue(w, scope)
		default:
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": "unsupported_grant_type"})
		}
	case "/revoke":
		r.ParseForm()
		token := r.PostForm.Get("token")
		s.Revoked = append(s.Revoked, token)
		delete(s.Access, token)
		delete(s.Refreshes, token)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) issue(w http.ResponseWriter, scope string) {
	n := len(s.Access) + len(s.Revoked) + s.Exchanged + s.Refreshed
	access, refresh := fmt.Sprintf("access-%d-%d", n, time.Now().UnixNano()), fmt.Sprintf("refresh-%d-%d", n, time.Now().UnixNano())

	s.Access[access], s.Refreshes[refresh] = scope, scope

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]any{"access_token": access, "token_type": "Bearer",
		"expires_in": int(s.Lifetime.Seconds()), "refresh_token": refresh, "scope": scope})
}

// Seen runs f with the stand-in's records held still.
func (s *Server) Seen(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()

	f()
}

// RevokeAll ends every token it ever gave, as a person signing out elsewhere does.
func (s *Server) RevokeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.Access, s.Refreshes = map[string]string{}, map[string]string{}
}

func (s *Server) serveMCP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	resource := orElse(s.Resource, s.Endpoint())
	meta := map[string]any{"resource": resource, "authorization_servers": []string{s.AS.URL},
		"scopes_supported": []string{"files:read"}}

	switch r.URL.Path {
	case "/.well-known/oauth-protected-resource/mcp":
		if s.RootMetaOnly {
			http.NotFound(w, r)

			return
		}

		json.NewEncoder(w).Encode(meta)

		return
	case "/.well-known/oauth-protected-resource":
		json.NewEncoder(w).Encode(meta)

		return
	case "/mcp":
	default:
		http.NotFound(w, r)

		return
	}

	bearer := r.Header.Get("Authorization")
	s.SeenBearers = append(s.SeenBearers, bearer)

	scope, live := s.Access[strings.TrimPrefix(bearer, "Bearer ")]

	if live && s.Require != "" && !strings.Contains(" "+scope+" ", " "+s.Require+" ") {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="`+s.Require+`", resource_metadata="`+
			s.MCP.URL+`/.well-known/oauth-protected-resource/mcp"`)
		w.WriteHeader(http.StatusForbidden)

		return
	}

	if !live {
		challenge := `Bearer scope="files:read"`
		if !s.NoHeaderLink {
			challenge = `Bearer resource_metadata="` + s.MCP.URL + `/.well-known/oauth-protected-resource/mcp", scope="files:read"`
		}

		w.Header().Set("WWW-Authenticate", challenge)
		w.WriteHeader(http.StatusUnauthorized)

		return
	}

	if s.Then != nil {
		s.mu.Unlock()
		defer s.mu.Lock()

		s.Then.ServeHTTP(w, r)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
}

func orElse(value, fallback string) string {
	if value == "" {
		return fallback
	}

	return value
}

/*
 * Browse is the person's browser: it opens the address, lets the
 * authorization server sign them in at once, and follows its redirect back
 * to the loopback address, as a browser would. It returns what the
 * callback page said.
 */
func Browse(t *testing.T, address string, change func(*url.URL)) (int, string) {
	t.Helper()

	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	resp, err := noFollow.Get(address)
	if err != nil {
		t.Errorf("the browser could not open the sign-in page: %v", err)

		return 0, ""
	}

	resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		t.Errorf("the sign-in page answered %s", resp.Status)

		return resp.StatusCode, ""
	}

	back, _ := url.Parse(resp.Header.Get("Location"))
	if change != nil {
		change(back)
	}

	return Visit(t, back.String())
}

func Visit(t *testing.T, address string) (int, string) {
	t.Helper()

	resp, err := http.Get(address)
	if err != nil {
		return 0, err.Error()
	}

	defer resp.Body.Close()

	var b strings.Builder
	buf := make([]byte, 4096)
	n, _ := resp.Body.Read(buf)
	b.Write(buf[:n])

	return resp.StatusCode, b.String()
}

// ForgetAccess ends every access token but keeps the refresh tokens, as a
// service that shortened its tokens' lives does.
func (s *Server) ForgetAccess() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.Access = map[string]string{}
}

// Live is whether a token still works; call it inside Seen.
func (s *Server) Live(token string) bool {
	_, access := s.Access[token]
	_, refresh := s.Refreshes[token]

	return access || refresh
}
