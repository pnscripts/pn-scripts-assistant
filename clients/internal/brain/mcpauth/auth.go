/*
Package mcpauth signs the person in to an MCP server elsewhere, the way the
MCP authorization specification describes: OAuth 2.1 with PKCE (S256), the
authorization server found through the server's protected resource metadata
(RFC 9728) and the authorization server's own metadata (RFC 8414, OpenID
Connect discovery), a client registered dynamically (RFC 7591), the resource
named on every request (RFC 8707), the issuer of the answer checked (RFC
9207), and a loopback redirect that takes one answer with the state it was
given.

The person signs in in their own browser. This program never sees their
password: it sees an address to open and, at the end, tokens, which the
caller seals before keeping them and sends to one server only.

Nothing here follows a redirect. A metadata document, a token endpoint or a
server that answers from somewhere else is not the one that was approved.
*/
package mcpauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// ErrSignIn is a grant that cannot be used or renewed: the person signs in again.
var ErrSignIn = errors.New("sign in again")

/*
 * SignInNeeded is a server asking for a sign-in: Scope is what its challenge
 * asked for (a step-up names the permissions it wants), to be asked for on
 * the next sign-in beside what was granted before.
 */
type SignInNeeded struct {
	Scope string
	Why   string

	// Step is a server that took the grant and wants more (403
	// insufficient_scope), as against one that wants a sign-in at all.
	Step bool
}

func (e *SignInNeeded) Error() string { return e.Why }

func (e *SignInNeeded) Is(target error) bool { return target == ErrSignIn }

/*
 * Refusal is why a sign-in did not go ahead, with a key the page says in
 * either language and a detail for the record.
 */
type Refusal struct {
	Key    string
	Detail string
}

var refusals = map[string]string{
	"unneeded":  "the server let this program in without signing in",
	"metadata":  "the server's sign-in details could not be read",
	"resource":  "the server's sign-in details are for another server",
	"issuer":    "the answer came from another sign-in service than the server names",
	"pkce":      "the sign-in service does not offer PKCE with S256, which is required",
	"address":   "an address in the sign-in details is not a secure web address",
	"near":      "the sign-in details point at this computer or a network near it, which a server elsewhere may not (a sign-in on your own network works for a server on that network)",
	"register":  "the sign-in service does not let programs register or name themselves, and no client was given",
	"client":    "the client you gave was made with another sign-in service, or given for another server address, than this one",
	"secret":    "the sign-in service takes a client secret in neither way this program sends one",
	"port":      "another program holds the port your client's answer address names",
	"state":     "the answer did not belong to this sign-in",
	"denied":    "the sign-in was refused or cancelled",
	"token":     "the sign-in service did not give a usable token",
	"elsewhere": "the token is for another server",
}

func (r *Refusal) Error() string {
	if r.Detail == "" {
		return refusals[r.Key]
	}

	return refusals[r.Key] + ": " + r.Detail
}

// RefusalKeys are every key a Refusal may carry, for the page's words.
func RefusalKeys() []string {
	keys := make([]string, 0, len(refusals))
	for k := range refusals {
		keys = append(keys, k)
	}

	return keys
}

// tooNear is the refusal inside err when a request was held back for reaching too near.
func tooNear(err error) error {
	var r *Refusal
	if errors.As(err, &r) && r.Key == "near" {
		return r
	}

	return nil
}

func refuse(key, format string, args ...any) error {
	return &Refusal{Key: key, Detail: fmt.Sprintf(format, args...)}
}

// ProtectedResource is the MCP server's metadata (RFC 9728).
type ProtectedResource struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
	ScopesSupported      []string `json:"scopes_supported,omitempty"`
}

// AuthServer is the authorization server's metadata (RFC 8414).
type AuthServer struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint,omitempty"`
	RevocationEndpoint    string   `json:"revocation_endpoint,omitempty"`
	CodeChallengeMethods  []string `json:"code_challenge_methods_supported,omitempty"`
	IssInResponse         bool     `json:"authorization_response_iss_parameter_supported,omitempty"`
	ScopesSupported       []string `json:"scopes_supported,omitempty"`

	// Documents is a service that reads a client's metadata document from
	// the client id itself (client_id_metadata_document_supported).
	Documents bool `json:"client_id_metadata_document_supported,omitempty"`

	// TokenAuthMethods is how clients with a secret may prove it (RFC 8414;
	// none said is client_secret_basic).
	TokenAuthMethods []string `json:"token_endpoint_auth_methods_supported,omitempty"`
}

// Plan is what discovery found: where to sign in, and for what.
type Plan struct {
	Endpoint string // the MCP server's address, as approved
	Resource string // what the tokens are for (the metadata's resource)
	Auth     AuthServer
	Scope    string

	place place // how near the sign-in may reach (unknown: from the server's address)
}

/*
 * Grant is what a sign-in leaves: tokens and everything they are bound to.
 * It is personal and secret as a whole: the caller seals it.
 */
type Grant struct {
	Server             string    `json:"server"`
	Resource           string    `json:"resource"`
	Issuer             string    `json:"issuer"`
	TokenEndpoint      string    `json:"token_endpoint"`
	RevocationEndpoint string    `json:"revocation_endpoint,omitempty"`
	ClientID           string    `json:"client_id"`
	ClientSecret       string    `json:"client_secret,omitempty"`
	ClientAuth         string    `json:"client_auth,omitempty"`
	RedirectURI        string    `json:"redirect_uri"`
	Preset             bool      `json:"preset,omitempty"` // the client is one the person gave
	Place              string    `json:"place,omitempty"`  // how near its requests may reach (none: from the server's address)
	Access             string    `json:"access_token"`
	Refresh            string    `json:"refresh_token,omitempty"`
	Expires            time.Time `json:"expires,omitzero"`
	Scope              string    `json:"scope,omitempty"`
}

// Client speaks to MCP servers' sign-in services.
type Client struct {
	// Name is how the program is registered, shown on the sign-in page.
	Name string

	HTTP *http.Client

	// Document is this program's client id at sign-in services that read
	// client metadata documents, and Port the port it names for answers;
	// empty: such services are asked to let the program register instead.
	Document string
	Port     int

	// How names are looked up, addresses dialled and the person's proxy
	// chosen (nil: as the system does); a test pretends a world with them.
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	dialAt func(ctx context.Context, network, address string) (net.Conn, error)
	proxy  func(*http.Request) (*url.URL, error)
}

// NewClient is a client that follows no redirect and waits 30 seconds at most.
func NewClient(name string) *Client {
	c := &Client{Name: name, Document: ClientDocument, Port: DocumentPort}

	c.HTTP = &http.Client{
		Timeout:   30 * time.Second,
		Transport: c.transport(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("the sign-in service answered from somewhere else, which is not followed")
		},
	}

	return c
}

/*
 * safeURL is an address this program may fetch or open: https, or http on
 * this computer; no user name or password in it, no fragment. Anything
 * else (javascript:, file:, a custom scheme a desktop would hand to some
 * program) is never opened, whatever the metadata says.
 */
func safeURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" || !plainHost(u.Hostname()) {
		return nil, false
	}

	switch u.Scheme {
	case "https":
		return u, true
	case "http":
		return u, loopback(u.Hostname())
	}

	return nil, false
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}

	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

// getJSON reads one small JSON document, refusing redirects and anything but 200.
func (c *Client) getJSON(ctx context.Context, address string, into any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, err
	}

	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("%s answered %s", address, resp.Status)
	}

	return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(into)
}

/*
 * Probe asks the server without a token, as the specification starts, and
 * reads the challenge it answers with.
 */
func (c *Client) Probe(ctx context.Context, endpoint string) (Challenge, error) {
	ctx, _ = within(ctx, here) // the server the person chose, wherever it is

	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Challenge{}, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Challenge{}, refuse("metadata", "%v", err)
	}

	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	resp.Body.Close()

	if resp.StatusCode/100 == 2 {
		return Challenge{}, refuse("unneeded", "")
	}

	ch, _ := ParseChallenge(resp.Header.Values("WWW-Authenticate"))

	return ch, nil
}

// Discover finds where and how to sign in to the server at endpoint.
func (c *Client) Discover(ctx context.Context, endpoint string) (Plan, error) {
	ch, err := c.Probe(ctx, endpoint)
	if err != nil {
		return Plan{}, err
	}

	return c.DiscoverFrom(ctx, endpoint, ch)
}

// DiscoverFrom is Discover with the challenge already in hand (a step-up).
func (c *Client) DiscoverFrom(ctx context.Context, endpoint string, ch Challenge) (Plan, error) {
	server, ok := safeURL(endpoint)
	if !ok {
		return Plan{}, refuse("address", "%s", endpoint)
	}

	var places []string

	if ch.ResourceMetadata != "" {
		u, ok := safeURL(ch.ResourceMetadata)
		if !ok || !sameOrigin(u, server) {
			return Plan{}, refuse("resource", "the server points its sign-in details at %s", ch.ResourceMetadata)
		}

		places = []string{u.String()}
	} else {
		root := server.Scheme + "://" + server.Host + "/.well-known/oauth-protected-resource"

		if p := strings.TrimSuffix(server.EscapedPath(), "/"); p != "" {
			places = append(places, root+p)
		}

		places = append(places, root)
	}

	var pr ProtectedResource

	found := false

	// The server is where the person chose; where its answer came from says how near the rest may reach.
	asked, answered := within(ctx, here)

	for _, place := range places {
		var got ProtectedResource

		if _, err := c.getJSON(asked, place, &got); err == nil {
			pr, found = got, true

			break
		}
	}

	if !found {
		return Plan{}, refuse("metadata", "no protected resource metadata at %s", strings.Join(places, " or "))
	}

	if !resourceFits(pr.Resource, server) {
		return Plan{}, refuse("resource", "%q is not %s", pr.Resource, endpoint)
	}

	if len(pr.AuthorizationServers) == 0 {
		return Plan{}, refuse("metadata", "the server names no sign-in service")
	}

	if !issuerFits(endpoint, pr.AuthorizationServers[0]) {
		return Plan{}, refuse("address", "sign-in service %s for a server at %s", pr.AuthorizationServers[0], endpoint)
	}

	reach := c.serverPlace(ctx, endpoint, answered.reached())

	if i, err := url.Parse(pr.AuthorizationServers[0]); err != nil || !fits(namedPlace(i.Hostname()), reach) {
		return Plan{}, refuse("near", "sign-in service %s for a server at %s", pr.AuthorizationServers[0], endpoint)
	}

	served, service := within(ctx, reach)

	as, err := c.authServer(served, pr.AuthorizationServers[0])
	if err != nil {
		return Plan{}, err
	}

	// The service's endpoints may reach no nearer than the service itself.
	reach = farther(reach, service.reached())

	if err := as.checkWithin(reach); err != nil {
		return Plan{}, err
	}

	scope := ch.Scope
	if scope == "" {
		scope = strings.Join(pr.ScopesSupported, " ")
	}

	return Plan{Endpoint: endpoint, Resource: pr.Resource, Auth: as, Scope: scope, place: reach}, nil
}

/*
 * resourceFits: the metadata's resource is the server, or a part of the same
 * origin that holds it (a path prefix on a segment boundary).
 */
func resourceFits(resource string, server *url.URL) bool {
	r, err := url.Parse(resource)
	if err != nil || r.Fragment != "" || !sameOrigin(r, server) {
		return false
	}

	rp, sp := strings.TrimSuffix(r.EscapedPath(), "/"), strings.TrimSuffix(server.EscapedPath(), "/")

	return rp == "" || sp == rp || strings.HasPrefix(sp, rp+"/")
}

// authServer reads an authorization server's metadata in the order the spec gives.
func (c *Client) authServer(ctx context.Context, issuer string) (AuthServer, error) {
	u, ok := safeURL(issuer)
	if !ok || u.RawQuery != "" {
		return AuthServer{}, refuse("address", "sign-in service %s", issuer)
	}

	origin := u.Scheme + "://" + u.Host
	path := strings.TrimSuffix(u.EscapedPath(), "/")

	places := []string{origin + "/.well-known/oauth-authorization-server" + path,
		origin + "/.well-known/openid-configuration" + path}

	if path != "" {
		places = append(places, origin+path+"/.well-known/openid-configuration")
	}

	for _, place := range places {
		var as AuthServer

		if _, err := c.getJSON(ctx, place, &as); err != nil {
			if near := tooNear(err); near != nil {
				return AuthServer{}, near
			}

			continue
		}

		if as.Issuer != issuer {
			return AuthServer{}, refuse("issuer", "metadata at %s says it is %q", place, as.Issuer)
		}

		if err := as.check(); err != nil {
			return AuthServer{}, err
		}

		return as, nil
	}

	return AuthServer{}, refuse("metadata", "no metadata for the sign-in service %s", issuer)
}

/*
 * check holds a sign-in service's endpoints to where the service is. One on
 * this computer may use plain http on this computer; one elsewhere uses
 * https and never names this computer, where it would aim registration, the
 * code, the token or a revocation at whatever listens here (the assistant's
 * own API among them). Found by the review of the first version.
 */
func (as AuthServer) check() error { return as.checkWithin(here) }

/*
 * checkWithin is check with every address held as near as limit by its name
 * (an IP address, localhost): one that names a nearer place is refused
 * before anything is asked. Names are held at the moment they are dialled.
 */
func (as AuthServer) checkWithin(limit place) error {
	issuer, ok := safeURL(as.Issuer)
	if !ok {
		return refuse("address", "sign-in service %s", as.Issuer)
	}

	if !fits(namedPlace(issuer.Hostname()), limit) {
		return refuse("near", "sign-in service %s", as.Issuer)
	}

	local := loopback(issuer.Hostname())

	for i, endpoint := range []string{as.AuthorizationEndpoint, as.TokenEndpoint, as.RegistrationEndpoint, as.RevocationEndpoint} {
		if endpoint == "" && i >= 2 {
			continue
		}

		u, ok := safeURL(endpoint)
		if !ok || (!local && (u.Scheme != "https" || loopback(u.Hostname()))) {
			return refuse("address", "%q", endpoint)
		}

		if !fits(namedPlace(u.Hostname()), limit) {
			return refuse("near", "%q", endpoint)
		}
	}

	if !has(as.CodeChallengeMethods, "S256") {
		return refuse("pkce", "offered: %s", strings.Join(as.CodeChallengeMethods, ", "))
	}

	return nil
}

// issuerFits: a sign-in service on this computer only for a server on it.
func issuerFits(server, issuer string) bool {
	s, ok := safeURL(server)
	if !ok {
		return false
	}

	i, ok := safeURL(issuer)
	if !ok {
		return false
	}

	if loopback(i.Hostname()) {
		return loopback(s.Hostname())
	}

	return i.Scheme == "https"
}

func has(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}

	return false
}
