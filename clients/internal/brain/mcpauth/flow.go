package mcpauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

/*
 * Flow is one sign-in under way: the address the person opens, and a
 * loopback listener that takes the one answer carrying this flow's state.
 */
type Flow struct {
	// URL is the address the person opens in their own browser.
	URL string

	c        *Client
	plan     Plan
	scope    string
	verifier string
	state    string
	redirect string
	host     string // the redirect's host and port, as the browser names it
	client   registered
	preset   bool

	listeners []net.Listener
	server    *http.Server
	answer    chan answer
	taken     sync.Once
	closed    sync.Once
}

type answer struct {
	code string
	err  error
}

type registered struct {
	id, secret, auth string
}

func random() string {
	b := make([]byte, 32)
	rand.Read(b)

	return base64.RawURLEncoding.EncodeToString(b)
}

/*
 * Preset is a client the person made by hand with a sign-in service and
 * gave this program (pre-registration in the specification): its id, its
 * secret if it has one, and the answer address they registered for it, on
 * this computer. It is used before anything else, and only with the
 * service it was made with: Issuer is that service, written at its first
 * sign-in when the person did not know it.
 */
type Preset struct {
	ClientID string `json:"client_id"`
	Secret   string `json:"client_secret,omitempty"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Issuer   string `json:"issuer,omitempty"`

	// Server is the MCP server's address the client was given for: another
	// server (an integration whose address changed) is not sent it.
	Server string `json:"server,omitempty"`
}

// Redirect is the answer address the person registered for the client.
func (p Preset) Redirect() string {
	return "http://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port)) + "/callback"
}

// ErrPreset is a client that cannot be used as it was given.
var ErrPreset = errors.New("the client cannot be used as given")

/*
 * Check holds a client given by hand to what can be sent: an id and a
 * secret of visible characters (RFC 6749 allows no others in either), and
 * an answer address on this computer, on a port a program may open.
 */
func (p Preset) Check() error {
	switch {
	case p.ClientID == "" || len(p.ClientID) > 255 || printable(p.ClientID, 256) != p.ClientID:
		return fmt.Errorf("%w: the client id must be up to 255 visible characters with no spaces", ErrPreset)
	case len(p.Secret) > 512 || printable(p.Secret, 513) != p.Secret:
		return fmt.Errorf("%w: the client secret must be up to 512 visible characters with no spaces", ErrPreset)
	case p.Host != "127.0.0.1" && p.Host != "localhost":
		return fmt.Errorf("%w: the answer address is on 127.0.0.1 or localhost", ErrPreset)
	case p.Port < 1024 || p.Port > 65535:
		return fmt.Errorf("%w: the port is a number from 1024 to 65535", ErrPreset)
	}

	return nil
}

/*
 * auth is how the preset proves its secret at as, if it has one: basic
 * when the service names it or names nothing (RFC 8414's default), post
 * when it names only that, and "" when it takes neither (a secret is then
 * not sent at all; found by the review).
 */
func (p Preset) auth(as AuthServer) string {
	switch {
	case p.Secret == "":
		return "none"
	case len(as.TokenAuthMethods) == 0 || has(as.TokenAuthMethods, "client_secret_basic"):
		return "client_secret_basic"
	case has(as.TokenAuthMethods, "client_secret_post"):
		return "client_secret_post"
	}

	return ""
}

/*
 * listen opens the answer address: 127.0.0.1, and for "localhost" also
 * ::1 when this computer has it, since a browser may reach localhost by
 * either. port 0 is a free port.
 */
func listen(host string, port int) ([]net.Listener, error) {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}

	ls := []net.Listener{l}

	/*
	 * ::1 too, for localhost: held by another program, it would take the
	 * answer from a browser that tries ::1 first, so that is a held port
	 * like 127.0.0.1 held (found by the review). Only a computer without
	 * ::1 at all goes on with 127.0.0.1 alone.
	 */
	if host == "localhost" {
		l6, err := net.Listen("tcp", net.JoinHostPort("::1", strconv.Itoa(portOf(l))))

		switch {
		case err == nil:
			ls = append(ls, l6)
		case !noIPv6(err):
			l.Close()

			return nil, err
		}
	}

	return ls, nil
}

// noIPv6 is a listen that failed because this computer has no ::1
// (Windows says so with its own numbers, WSAEAFNOSUPPORT and WSAEADDRNOTAVAIL).
func noIPv6(err error) bool {
	return errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.EPROTONOSUPPORT) ||
		errors.Is(err, syscall.Errno(10047)) || errors.Is(err, syscall.Errno(10049))
}

func closeAll(ls []net.Listener) {
	for _, l := range ls {
		l.Close()
	}
}

func portOf(l net.Listener) int { return l.Addr().(*net.TCPAddr).Port }

// Begin is BeginWith without a client given by hand.
func (c *Client) Begin(ctx context.Context, plan Plan, previous *Grant) (*Flow, error) {
	return c.BeginWith(ctx, plan, previous, nil)
}

/*
 * BeginWith opens the loopback address, names this program to the sign-in
 * service the way the specification orders them, and builds the address
 * the person opens:
 *
 *  1. a client the person gave by hand (preset), on its own port;
 *  2. the client of an earlier sign-in that registered (previous), on its
 *     port, when both are still there;
 *  3. this program's client metadata document, when the service reads
 *     them, on the port the document names;
 *  4. a client registered for this sign-in (RFC 7591), on a free port.
 *
 * previous is the grant of an earlier sign-in to the same server, if any:
 * the scopes it held are asked for again beside the new ones.
 */
func (c *Client) BeginWith(ctx context.Context, plan Plan, previous *Grant, preset *Preset) (*Flow, error) {
	if plan.place == unknown {
		plan.place = c.serverPlace(ctx, plan.Endpoint, unknown)
	}

	/*
	 * The person's browser is sent to the authorization endpoint: by its
	 * name it may be no nearer than the sign-in may reach. A name this
	 * computer cannot look up is left to the browser, which shows its own
	 * error; every address this program itself asks is held as it dials.
	 */
	if at, err := url.Parse(plan.Auth.AuthorizationEndpoint); err == nil {
		if _, err := c.reachable(ctx, at.Hostname(), &bound{limit: plan.place}); tooNear(err) != nil {
			return nil, err
		}
	}

	ctx, _ = within(ctx, plan.place)

	f := &Flow{c: c, plan: plan, verifier: random(), state: random(), answer: make(chan answer, 1)}

	var scopes []string

	scopes = appendScopes(scopes, plan.Scope)

	if previous != nil && previous.Issuer == plan.Auth.Issuer {
		scopes = appendScopes(scopes, previous.Scope)
	}

	if has(plan.Auth.ScopesSupported, "offline_access") {
		scopes = appendScopes(scopes, "offline_access")
	}

	f.scope = strings.Join(scopes, " ")

	if err := c.name(ctx, f, plan, previous, preset); err != nil {
		return nil, err
	}

	u, _ := url.Parse(f.redirect)
	f.host = u.Host

	sum := sha256.Sum256([]byte(f.verifier))

	at, _ := url.Parse(plan.Auth.AuthorizationEndpoint)
	q := at.Query()
	q.Set("response_type", "code")
	q.Set("client_id", f.client.id)
	q.Set("redirect_uri", f.redirect)
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	q.Set("code_challenge_method", "S256")
	q.Set("state", f.state)
	q.Set("resource", plan.Resource)

	if f.scope != "" {
		q.Set("scope", f.scope)
	}

	at.RawQuery = q.Encode()
	f.URL = at.String()

	f.server = &http.Server{Handler: http.HandlerFunc(f.serve), ReadHeaderTimeout: 10 * time.Second}

	for _, l := range f.listeners {
		go f.server.Serve(l)
	}

	return f, nil
}

// name chooses the client and opens its answer address (see BeginWith).
func (c *Client) name(ctx context.Context, f *Flow, plan Plan, previous *Grant, preset *Preset) error {
	if preset != nil {
		if err := preset.Check(); err != nil {
			return err
		}

		if preset.Issuer != "" && preset.Issuer != plan.Auth.Issuer {
			return refuse("client", "it was made with %s; the server names %s", preset.Issuer, plan.Auth.Issuer)
		}

		if preset.Server != "" && preset.Server != plan.Endpoint {
			return refuse("client", "it was given for %s, not %s", preset.Server, plan.Endpoint)
		}

		method := preset.auth(plan.Auth)
		if method == "" {
			return refuse("secret", "the service takes %s", strings.Join(plan.Auth.TokenAuthMethods, ", "))
		}

		ls, err := listen(preset.Host, preset.Port)
		if err != nil {
			return refuse("port", "%d", preset.Port)
		}

		f.listeners, f.redirect, f.preset = ls, preset.Redirect(), true
		f.client = registered{preset.ClientID, preset.Secret, method}

		return nil
	}

	// A registered client of an earlier sign-in, on its port: not one the
	// person gave (they took it back) and not the document (named afresh,
	// on the port it names).
	if previous != nil && previous.Issuer == plan.Auth.Issuer && previous.ClientID != "" &&
		!previous.Preset && previous.ClientID != c.Document {
		if u, err := url.Parse(previous.RedirectURI); err == nil && u.Hostname() == "127.0.0.1" {
			if port, err := strconv.Atoi(u.Port()); err == nil {
				if ls, err := listen("127.0.0.1", port); err == nil {
					f.listeners, f.redirect = ls, previous.RedirectURI
					f.client = registered{previous.ClientID, previous.ClientSecret, previous.ClientAuth}

					return nil
				}
			}
		}
	}

	if plan.Auth.Documents && c.Document != "" {
		if c.Port > 0 {
			if ls, err := listen("127.0.0.1", c.Port); err == nil {
				f.listeners, f.redirect = ls, documentRedirect(c.Port)
				f.client = registered{id: c.Document}

				return nil
			}
		}

		// The port is taken: a service that also registers programs is
		// asked that way; one that does not gets the document on a free port.
		if plan.Auth.RegistrationEndpoint == "" {
			ls, err := listen("127.0.0.1", 0)
			if err != nil {
				return err
			}

			f.listeners, f.redirect = ls, documentRedirect(portOf(ls[0]))
			f.client = registered{id: c.Document}

			return nil
		}
	}

	ls, err := listen("127.0.0.1", 0)
	if err != nil {
		return err
	}

	f.redirect = documentRedirect(portOf(ls[0]))

	client, err := c.register(ctx, plan.Auth, f.redirect)
	if err != nil {
		closeAll(ls)

		return err
	}

	f.listeners, f.client = ls, client

	return nil
}

func appendScopes(list []string, scope string) []string {
	for _, s := range strings.Fields(scope) {
		if !has(list, s) {
			list = append(list, s)
		}
	}

	return list
}

// Redirect is the loopback address the answer comes back to.
func (f *Flow) Redirect() string { return f.redirect }

// register asks the sign-in service for a client id (RFC 7591), as a public client.
func (c *Client) register(ctx context.Context, as AuthServer, redirect string) (registered, error) {
	if as.RegistrationEndpoint == "" {
		return registered{}, refuse("register", "%s", as.Issuer)
	}

	body, _ := json.Marshal(map[string]any{
		"client_name":                c.Name,
		"redirect_uris":              []string{redirect},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"application_type":           "native",
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, as.RegistrationEndpoint, strings.NewReader(string(body)))
	if err != nil {
		return registered{}, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		if near := tooNear(err); near != nil {
			return registered{}, near
		}

		return registered{}, refuse("register", "%v", err)
	}

	defer resp.Body.Close()

	var got struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		Method       string `json:"token_endpoint_auth_method"`
	}

	if resp.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&got) != nil || got.ClientID == "" {
		return registered{}, refuse("register", "the sign-in service answered %s", resp.Status)
	}

	return registered{got.ClientID, got.ClientSecret, got.Method}, nil
}

const signedInPage = "Signed in. You can close this tab and go back to PN Scripts Assistant.\n\n" +
	"Влязохте. Можете да затворите този раздел и да се върнете в PN Scripts Assistant.\n"

const notThisPage = "This answer does not belong to a sign-in of PN Scripts Assistant.\n\n" +
	"Този отговор не е от влизане на PN Scripts Assistant.\n"

// serve takes the browser's answer. Only one with the right state counts.
func (f *Flow) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")

	q := r.URL.Query()

	if r.Method != http.MethodGet || r.URL.Path != "/callback" || r.Host != f.host ||
		subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(f.state)) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, notThisPage)

		return
	}

	took := false

	f.taken.Do(func() {
		took = true

		got := f.read(q)
		f.answer <- got

		if got.err != nil {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, "The sign-in did not go through: "+got.err.Error()+"\n")
		} else {
			io.WriteString(w, signedInPage)
		}
	})

	if !took {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, notThisPage)
	}

	go f.close()
}

// read checks an answer with the right state (RFC 9207 for its issuer).
func (f *Flow) read(q url.Values) answer {
	iss, sent := q["iss"]

	switch {
	case sent && (len(iss) != 1 || iss[0] != f.plan.Auth.Issuer):
		return answer{err: refuse("issuer", "the answer names %q", strings.Join(iss, ", "))}
	case !sent && f.plan.Auth.IssInResponse:
		return answer{err: refuse("issuer", "the answer names no issuer, though its service promised to")}
	}

	if e := q.Get("error"); e != "" {
		return answer{err: refuse("denied", "%s", printable(e, 60))}
	}

	if q.Get("code") == "" {
		return answer{err: refuse("denied", "no code")}
	}

	return answer{code: q.Get("code")}
}

// printable keeps a word from somebody else short and plain.
func printable(text string, most int) string {
	var b strings.Builder

	for _, r := range text {
		if b.Len() >= most {
			break
		}

		if r >= 0x21 && r <= 0x7e {
			b.WriteRune(r)
		}
	}

	return b.String()
}

func (f *Flow) close() {
	f.closed.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		f.server.Shutdown(ctx)
		closeAll(f.listeners)
	})
}

// Cancel ends a sign-in nobody finished; the loopback address is closed.
func (f *Flow) Cancel() { f.close() }

// Wait waits for the answer and exchanges its code for tokens.
func (f *Flow) Wait(ctx context.Context) (Grant, error) {
	var got answer

	select {
	case got = <-f.answer:
	case <-ctx.Done():
		f.close()

		return Grant{}, refuse("denied", "nobody finished the sign-in")
	}

	f.close()

	if got.err != nil {
		return Grant{}, got.err
	}

	grant := Grant{Server: f.plan.Endpoint, Resource: f.plan.Resource, Issuer: f.plan.Auth.Issuer,
		TokenEndpoint: f.plan.Auth.TokenEndpoint, RevocationEndpoint: f.plan.Auth.RevocationEndpoint,
		ClientID: f.client.id, ClientSecret: f.client.secret, ClientAuth: f.client.auth, RedirectURI: f.redirect, Scope: f.scope,
		Preset: f.preset, Place: f.plan.place.String()}

	form := url.Values{"grant_type": {"authorization_code"}, "code": {got.code}, "redirect_uri": {f.redirect},
		"code_verifier": {f.verifier}, "resource": {f.plan.Resource}}

	return f.c.token(ctx, grant, form)
}

/*
 * token asks the token endpoint and returns the grant with what it gave.
 * A refusal of the grant itself (invalid_grant) is ErrSignIn.
 */
func (c *Client) token(ctx context.Context, grant Grant, form url.Values) (Grant, error) {
	ctx, _ = within(ctx, c.grantPlace(ctx, grant))

	form.Set("client_id", grant.ClientID)

	if grant.ClientSecret != "" && grant.ClientAuth == "client_secret_post" {
		form.Set("client_secret", grant.ClientSecret)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, grant.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return Grant{}, err
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	if grant.ClientSecret != "" && grant.ClientAuth != "client_secret_post" {
		req.SetBasicAuth(url.QueryEscape(grant.ClientID), url.QueryEscape(grant.ClientSecret))
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		if near := tooNear(err); near != nil {
			return Grant{}, near
		}

		return Grant{}, refuse("token", "%v", err)
	}

	defer resp.Body.Close()

	var got struct {
		Access    string          `json:"access_token"`
		Type      string          `json:"token_type"`
		ExpiresIn json.RawMessage `json:"expires_in"`
		Refresh   string          `json:"refresh_token"`
		Scope     string          `json:"scope"`
		Error     string          `json:"error"`
	}

	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&got); err != nil {
		return Grant{}, refuse("token", "the answer (%s) could not be read", resp.Status)
	}

	if resp.StatusCode != http.StatusOK {
		if got.Error == "invalid_grant" {
			return Grant{}, fmt.Errorf("%w: %w", ErrSignIn, refuse("token", "invalid_grant"))
		}

		return Grant{}, refuse("token", "%s %s", resp.Status, printable(got.Error, 60))
	}

	if got.Access == "" || !strings.EqualFold(got.Type, "bearer") {
		return Grant{}, refuse("token", "no bearer token in the answer")
	}

	grant.Access = got.Access

	if got.Refresh != "" {
		grant.Refresh = got.Refresh
	}

	if got.Scope != "" {
		grant.Scope = got.Scope
	}

	grant.Expires = expiresAfter(string(got.ExpiresIn))

	return grant, nil
}

// LongestLife is the longest a token is taken to live, whatever it says.
const LongestLife = 365 * 24 * time.Hour

// expiresAfter is when a token given now ends; zero when it does not say.
func expiresAfter(raw string) time.Time {
	seconds, err := strconv.ParseFloat(strings.Trim(raw, `"`), 64)
	if errors.Is(err, strconv.ErrRange) && seconds > 0 {
		seconds, err = math.Inf(1), nil
	}

	if err != nil || math.IsNaN(seconds) || seconds <= 0 {
		return time.Time{}
	}

	life := LongestLife
	if seconds < LongestLife.Seconds() {
		life = time.Duration(seconds * float64(time.Second))
	}

	return time.Now().Add(life).UTC()
}

// Refresh renews a grant's tokens; ErrSignIn when the service will not.
func (c *Client) Refresh(ctx context.Context, grant Grant) (Grant, error) {
	if grant.Refresh == "" {
		return Grant{}, fmt.Errorf("%w: there is no refresh token", ErrSignIn)
	}

	return c.token(ctx, grant, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {grant.Refresh},
		"resource": {grant.Resource}})
}

// Revoke tells the sign-in service the grant's tokens are no longer wanted (RFC 7009).
func (c *Client) Revoke(ctx context.Context, grant Grant) error {
	if grant.RevocationEndpoint == "" {
		return nil
	}

	ctx, _ = within(ctx, c.grantPlace(ctx, grant))

	var errs []error

	for _, t := range []struct{ token, hint string }{{grant.Refresh, "refresh_token"}, {grant.Access, "access_token"}} {
		if t.token == "" {
			continue
		}

		form := url.Values{"token": {t.token}, "token_type_hint": {t.hint}, "client_id": {grant.ClientID}}

		if grant.ClientSecret != "" && grant.ClientAuth == "client_secret_post" {
			form.Set("client_secret", grant.ClientSecret)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, grant.RevocationEndpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}

		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		if grant.ClientSecret != "" && grant.ClientAuth != "client_secret_post" {
			req.SetBasicAuth(url.QueryEscape(grant.ClientID), url.QueryEscape(grant.ClientSecret))
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			errs = append(errs, err)

			continue
		}

		resp.Body.Close()

		if resp.StatusCode/100 != 2 {
			errs = append(errs, fmt.Errorf("revocation answered %s", resp.Status))
		}
	}

	return errors.Join(errs...)
}
