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
	client   registered

	listener net.Listener
	server   *http.Server
	answer   chan answer
	taken    sync.Once
	closed   sync.Once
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
 * Begin registers this program where it needs to, opens the loopback
 * address and builds the address the person opens. previous is the grant
 * of an earlier sign-in to the same server, if any: its client is used
 * again (on the same port, since its redirect names one), and the scopes
 * it held are asked for again beside the new ones.
 */
func (c *Client) Begin(ctx context.Context, plan Plan, previous *Grant) (*Flow, error) {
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

	// The earlier client, on its port, when both are still there.
	if previous != nil && previous.Issuer == plan.Auth.Issuer && previous.ClientID != "" {
		if u, err := url.Parse(previous.RedirectURI); err == nil && u.Hostname() == "127.0.0.1" {
			if l, err := net.Listen("tcp", "127.0.0.1:"+u.Port()); err == nil {
				f.listener, f.redirect = l, previous.RedirectURI
				f.client = registered{previous.ClientID, previous.ClientSecret, previous.ClientAuth}
			}
		}
	}

	if f.listener == nil {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}

		f.listener = l
		f.redirect = "http://127.0.0.1:" + strconv.Itoa(l.Addr().(*net.TCPAddr).Port) + "/callback"

		client, err := c.register(ctx, plan.Auth, f.redirect)
		if err != nil {
			l.Close()

			return nil, err
		}

		f.client = client
	}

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

	go f.server.Serve(f.listener)

	return f, nil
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
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, as.RegistrationEndpoint, strings.NewReader(string(body)))
	if err != nil {
		return registered{}, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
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

	if r.Method != http.MethodGet || r.URL.Path != "/callback" || r.Host != f.listener.Addr().String() ||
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
		f.listener.Close()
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
		ClientID: f.client.id, ClientSecret: f.client.secret, ClientAuth: f.client.auth, RedirectURI: f.redirect, Scope: f.scope}

	form := url.Values{"grant_type": {"authorization_code"}, "code": {got.code}, "redirect_uri": {f.redirect},
		"code_verifier": {f.verifier}, "resource": {f.plan.Resource}}

	return f.c.token(ctx, grant, form)
}

/*
 * token asks the token endpoint and returns the grant with what it gave.
 * A refusal of the grant itself (invalid_grant) is ErrSignIn.
 */
func (c *Client) token(ctx context.Context, grant Grant, form url.Values) (Grant, error) {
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
