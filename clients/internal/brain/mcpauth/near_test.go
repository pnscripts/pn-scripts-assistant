package mcpauth

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/mcpauth/authtest"
)

/*
 * Found by the review of 1.4.0: a server elsewhere could name a sign-in
 * service (or its endpoints) on the person's own network or on this
 * computer, by address (https://10.0.0.5, https://192.168.1.1,
 * https://0.0.0.0, https://localhost.) or by a name that resolves there,
 * and this program would fetch its metadata, register, post codes and
 * tokens there, and send the browser there. A sign-in reaches no nearer
 * than the server it is for, and no nearer than the service that signs in.
 */

func TestEveryAddressHasItsPlace(t *testing.T) {
	cases := map[string]place{
		"127.0.0.1": here, "127.9.8.7": here, "::1": here, "0.0.0.0": here, "::": here, "0.1.2.3": here,
		"::ffff:127.0.0.1": here, "::ffff:0.0.0.0": here, "64:ff9b::7f00:1": here, "::127.0.0.1": here,
		"10.0.0.5": near, "172.16.0.1": near, "172.31.255.254": near, "192.168.1.1": near, "169.254.169.254": near,
		"100.64.0.1": near, "100.127.255.254": near, "fc00::1": near, "fd12:3456::1": near, "fe80::1": near,
		"ff02::1": near, "224.0.0.1": near, "255.255.255.255": near, "240.0.0.1": near, "::ffff:10.0.0.5": near,
		"::ffff:192.168.0.1": near, "64:ff9b::a00:5": near, "2002:c0a8:101::1": near, "2002:7f00:1::1": here,
		"64:ff9b:1::1": near, "fec0::1": near, "::ffff:0:a00:5": near, "::ffff:0:7f00:1": here, "2001:0:4136:e378::1": near,
		"198.18.0.1": near, "198.19.255.254": near, "192.0.0.8": near,
		"8.8.8.8": elsewhere, "203.0.113.10": elsewhere, "172.32.0.1": elsewhere, "100.128.0.1": elsewhere,
		"2606:4700::1111": elsewhere, "::ffff:1.1.1.1": elsewhere, "64:ff9b::808:808": elsewhere, "2002:808:808::1": elsewhere,
	}

	for addr, want := range cases {
		if got := placeOf(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s is %v, want %v", addr, got, want)
		}
	}

	names := map[string]place{
		"localhost": here, "localhost.": here, "LocalHost": here, "app.localhost": here, "app.localhost.": here,
		"[::1]": here, "0.0.0.0": here, "[::ffff:10.1.1.1]": near, "192.168.0.10": near,
		"auth.example.com": unknown, "localhost.example.com": unknown, "notlocalhost": unknown,
	}

	for name, want := range names {
		if got := namedPlace(name); got != want {
			t.Errorf("name %s is %v, want %v", name, got, want)
		}
	}
}

/*
 * Found by the review of this fix: hosts no resolver here takes for an
 * address (2130706433, 0x7f.1, 127.1, full-width digits) are taken for one
 * by browsers, which would open the person's own router. A host is a plain
 * name or an IP address written the usual way, or it is not opened at all.
 */
func TestAHostThatIsNeitherANameNorAnAddressIsRefused(t *testing.T) {
	for _, raw := range []string{"https://2130706433/x", "https://0x7f.1/x", "https://0x7F000001/x", "https://127.1/x",
		"https://3232235777/x", "https://192.168.257/x", "https://\uff11\uff12\uff17.\uff10.\uff10.\uff11/x", "https://b\u00fccher.example/x",
		"https://auth.example.123/x", "https://auth..example.com/x", "https://-auth.example.com/x"} {
		if _, ok := safeURL(raw); ok {
			t.Errorf("%s was taken", raw)
		}

		as := AuthServer{Issuer: "https://auth.example", AuthorizationEndpoint: raw,
			TokenEndpoint: "https://auth.example/token", CodeChallengeMethods: []string{"S256"}}

		if as.checkWithin(elsewhere) == nil {
			t.Errorf("an authorization endpoint at %s was taken", raw)
		}
	}

	for _, raw := range []string{"https://auth.example.com/x", "https://a-b_c.example.com:8443/x", "https://xn--bcher-kva.example/x",
		"https://auth.example.com./x", "https://203.0.113.5/x", "https://[2606:4700::1111]/x", "http://localhost:8080/x", "https://AUTH.Example.COM/x"} {
		if _, ok := safeURL(raw); !ok {
			t.Errorf("%s was refused", raw)
		}
	}
}

// By address alone, before anything is asked.
func TestAServiceIsHeldAsNearAsTheServerByItsAddresses(t *testing.T) {
	remote := AuthServer{Issuer: "https://auth.example", AuthorizationEndpoint: "https://auth.example/authorize",
		TokenEndpoint: "https://auth.example/token", CodeChallengeMethods: []string{"S256"}}

	if err := remote.checkWithin(elsewhere); err != nil {
		t.Fatalf("a plain remote service: %v", err)
	}

	nearby := []string{"https://10.0.0.5/x", "https://192.168.1.1/x", "https://172.20.0.1/x", "https://0.0.0.0/x",
		"https://localhost./x", "https://app.localhost/x", "https://[fd00::1]/x", "https://169.254.169.254/x",
		"https://[::ffff:192.168.1.1]/x", "https://[::]/x", "https://100.100.100.100/x"}

	for _, at := range nearby {
		for i, field := range []func(*AuthServer){
			func(a *AuthServer) { a.Issuer = at },
			func(a *AuthServer) { a.AuthorizationEndpoint = at },
			func(a *AuthServer) { a.TokenEndpoint = at },
			func(a *AuthServer) { a.RegistrationEndpoint = at },
			func(a *AuthServer) { a.RevocationEndpoint = at },
		} {
			as := remote
			field(&as)

			err := as.checkWithin(elsewhere)
			if r := (*Refusal)(nil); !errors.As(err, &r) || (r.Key != "near" && r.Key != "address") {
				t.Errorf("field %d: a service for a server elsewhere could point at %s (%v)", i, at, err)
			}
		}
	}

	// A server on the person's own network may use a service on it, never one on this computer.
	home := AuthServer{Issuer: "https://192.168.1.20", AuthorizationEndpoint: "https://192.168.1.20/authorize",
		TokenEndpoint: "https://10.0.0.7/token", CodeChallengeMethods: []string{"S256"}}

	if err := home.checkWithin(near); err != nil {
		t.Errorf("a service at home for a server at home: %v", err)
	}

	home.TokenEndpoint = "https://0.0.0.0/token"
	if err := home.checkWithin(near); err == nil {
		t.Error("a service at home could point at this computer")
	}
}

/*
 * world is what names resolve to for a test: every address listens on
 * 127.0.0.1 really (where the stand-ins are), so the program believes the
 * names and reaches the stand-ins only when it decides to dial.
 */
type world struct {
	mu     sync.Mutex
	names  map[string][]netip.Addr
	dialed []string
}

func (w *world) set(name string, addrs ...string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.names[name] = nil
	for _, a := range addrs {
		w.names[name] = append(w.names[name], netip.MustParseAddr(a))
	}
}

func (w *world) dials() []string {
	w.mu.Lock()
	defer w.mu.Unlock()

	return append([]string(nil), w.dialed...)
}

func pretend(t *testing.T, s *authtest.Server) (*Client, *world) {
	t.Helper()

	w := &world{names: map[string][]netip.Addr{}}

	c := NewClient("PN Scripts Assistant")
	c.Document = ""
	c.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		w.mu.Lock()
		defer w.mu.Unlock()

		if addrs, ok := w.names[host]; ok {
			return addrs, nil
		}

		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	c.dialAt = func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, _ := net.SplitHostPort(address)

		w.mu.Lock()
		w.dialed = append(w.dialed, address)
		w.mu.Unlock()

		return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
	}
	c.proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	r := c.HTTP.Transport.(*route)
	r.straight.TLSClientConfig = &tls.Config{RootCAs: s.Roots()}
	r.proxied.TLSClientConfig = &tls.Config{RootCAs: s.Roots()}

	return c, w
}

// browse is the person's browser in that world.
func browse(t *testing.T, s *authtest.Server, address string) {
	t.Helper()

	b := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: s.Roots()},
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				_, port, _ := net.SplitHostPort(address)

				return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
			}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	resp, err := b.Get(address)
	if err != nil {
		t.Errorf("the browser: %v", err)

		return
	}

	resp.Body.Close()

	if back := resp.Header.Get("Location"); back != "" {
		authtest.Visit(t, back)
	}
}

func signInThere(t *testing.T, s *authtest.Server, c *Client) (Grant, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	plan, err := c.Discover(ctx, s.Endpoint())
	if err != nil {
		return Grant{}, err
	}

	flow, err := c.Begin(ctx, plan, nil)
	if err != nil {
		return Grant{}, err
	}

	defer flow.Cancel()

	go browse(t, s, flow.URL)

	return flow.Wait(ctx)
}

func refusedNear(t *testing.T, err error, what string) {
	t.Helper()

	if r := (*Refusal)(nil); !errors.As(err, &r) || r.Key != "near" {
		t.Errorf("%s: want the refusal \"near\", got %v", what, err)
	}
}

func hits(s *authtest.Server) (as, registered, tokens, refreshed int) {
	s.Seen(func() { as, registered, tokens, refreshed = s.ASHits, len(s.Registered), len(s.TokenAsks), s.Refreshed })

	return
}

// The stand-in over TLS under names works the whole way when both are elsewhere.
func TestASignInElsewhereGoesTheWholeWayByName(t *testing.T) {
	s := authtest.NewNamed(t, "mcp.example.com", "auth.example.com")
	c, w := pretend(t, s)
	w.set("mcp.example.com", "203.0.113.10")
	w.set("auth.example.com", "203.0.113.20")

	grant, err := signInThere(t, s, c)
	if err != nil {
		t.Fatalf("sign in: %v", err)
	}

	if grant.Access == "" || grant.Place != "elsewhere" || !strings.HasPrefix(grant.Issuer, "https://auth.example.com:") {
		t.Fatalf("grant: %+v", grant)
	}

	if _, err := c.Refresh(context.Background(), grant); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	for _, d := range w.dials() {
		if !strings.HasPrefix(d, "203.0.113.") {
			t.Errorf("dialled %s", d)
		}
	}
}

// A server elsewhere names a service whose name resolves near: nothing is asked of it.
func TestAServiceWhoseNameResolvesNearIsNotAsked(t *testing.T) {
	for _, at := range [][]string{{"10.0.0.5"}, {"192.168.1.20"}, {"172.16.5.5"}, {"127.0.0.1"}, {"0.0.0.0"},
		{"169.254.169.254"}, {"fd00::5"}, {"::1"}, {"::ffff:10.0.0.5"}, {"100.64.1.1"}, {"203.0.113.20", "10.0.0.5"}} {
		s := authtest.NewNamed(t, "mcp.example.com", "auth.example.com")
		c, w := pretend(t, s)
		w.set("mcp.example.com", "203.0.113.10")
		w.set("auth.example.com", at...)

		_, err := signInThere(t, s, c)
		refusedNear(t, err, strings.Join(at, ","))

		if as, _, _, _ := hits(s); as != 0 {
			t.Errorf("%v: the service was asked %d times", at, as)
		}
	}
}

// The same by the address itself, or by a name that is this computer by definition.
func TestAServiceNamedByANearAddressIsNotAsked(t *testing.T) {
	for _, host := range []string{"10.0.0.5", "192.168.1.1", "0.0.0.0", "localhost.", "auth.localhost", "127.0.0.1", "::1"} {
		s := authtest.NewNamed(t, "mcp.example.com", host)
		c, w := pretend(t, s)
		w.set("mcp.example.com", "203.0.113.10")

		_, err := signInThere(t, s, c)

		var r *Refusal
		if !errors.As(err, &r) || (r.Key != "near" && r.Key != "address") {
			t.Errorf("%s: %v", host, err)
		}

		if as, _, _, _ := hits(s); as != 0 {
			t.Errorf("%s: the service was asked %d times", host, as)
		}
	}
}

// A server on the person's own network may use a service on it, and nothing on this computer.
func TestAServerAtHomeMayUseAServiceAtHome(t *testing.T) {
	s := authtest.NewNamed(t, "nas.example.com", "auth.example.com")
	c, w := pretend(t, s)
	w.set("nas.example.com", "192.168.1.10")
	w.set("auth.example.com", "192.168.1.20")

	grant, err := signInThere(t, s, c)
	if err != nil {
		t.Fatalf("a home server with a home sign-in: %v", err)
	}

	if grant.Place != "near" {
		t.Errorf("place %q", grant.Place)
	}

	s = authtest.NewNamed(t, "nas.example.com", "auth.example.com")
	c, w = pretend(t, s)
	w.set("nas.example.com", "192.168.1.10")
	w.set("auth.example.com", "127.0.0.1")

	_, err = signInThere(t, s, c)
	refusedNear(t, err, "a home server naming this computer")

	if as, _, _, _ := hits(s); as != 0 {
		t.Errorf("the service on this computer was asked %d times", as)
	}
}

// A service elsewhere may not name endpoints at home even for a server at home.
func TestAServiceElsewhereCannotNameEndpointsAtHome(t *testing.T) {
	s := authtest.NewNamed(t, "nas.example.com", "auth.example.com")
	c, w := pretend(t, s)
	w.set("nas.example.com", "192.168.1.10")
	w.set("auth.example.com", "203.0.113.20")
	s.AuthorizeAt = "https://192.168.1.1/authorize"

	_, err := signInThere(t, s, c)
	refusedNear(t, err, "an endpoint at home named by a service elsewhere")
}

// A name that moves near after the sign-in was found is not followed there.
func TestANameThatMovesNearLaterIsNotFollowed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Before registering.
	s := authtest.NewNamed(t, "mcp.example.com", "auth.example.com")
	c, w := pretend(t, s)
	w.set("mcp.example.com", "203.0.113.10")
	w.set("auth.example.com", "203.0.113.20")

	plan, err := c.Discover(ctx, s.Endpoint())
	if err != nil {
		t.Fatalf("discover: %v", err)
	}

	w.set("auth.example.com", "10.0.0.5")

	_, err = c.Begin(ctx, plan, nil)
	refusedNear(t, err, "the browser sent to a name that moved near")

	if _, registered, _, _ := hits(s); registered != 0 {
		t.Errorf("registered %d times", registered)
	}

	// Before the code is exchanged.
	w.set("auth.example.com", "203.0.113.20")

	flow, err := c.Begin(ctx, plan, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}

	defer flow.Cancel()

	browse(t, s, flow.URL)
	w.set("auth.example.com", "192.168.1.1")

	_, err = flow.Wait(ctx)
	refusedNear(t, err, "the token endpoint moved near")

	if _, _, tokens, _ := hits(s); tokens != 0 {
		t.Errorf("asked for a token %d times", tokens)
	}

	// When renewing, also a grant kept by 1.4.0 (no place in it), and when revoking.
	w.set("auth.example.com", "203.0.113.20")

	grant, err := signInThere(t, s, c)
	if err != nil {
		t.Fatalf("sign in: %v", err)
	}

	w.set("auth.example.com", "127.0.0.1")

	old := grant
	old.Place = ""

	for _, g := range []Grant{grant, old} {
		_, err := c.Refresh(ctx, g)
		refusedNear(t, err, "renewing at a name that moved to this computer (place "+g.Place+")")
		refusedNear(t, c.Revoke(ctx, g), "revoking at a name that moved to this computer")
	}

	if _, _, _, refreshed := hits(s); refreshed != 0 {
		t.Errorf("renewed %d times", refreshed)
	}

	s.Seen(func() {
		if len(s.Revoked) != 0 {
			t.Errorf("revoked %d tokens", len(s.Revoked))
		}
	})
}

// The person's browser is not sent to an authorization endpoint whose name resolves near.
func TestTheBrowserIsNotSentNear(t *testing.T) {
	s := authtest.NewNamed(t, "mcp.example.com", "auth.example.com")
	c, w := pretend(t, s)
	w.set("mcp.example.com", "203.0.113.10")
	w.set("auth.example.com", "203.0.113.20")
	w.set("router.example.com", "192.168.1.1")

	u, _ := url.Parse(s.AS.URL)
	s.AuthorizeAt = "https://router.example.com:" + u.Port() + "/authorize"

	_, err := signInThere(t, s, c)
	refusedNear(t, err, "the browser sent to a router")

	if _, registered, _, _ := hits(s); registered != 0 {
		t.Errorf("registered %d times before refusing", registered)
	}
}

/*
 * connectProxy is a person's proxy: it takes CONNECT and joins the stand-ins
 * on 127.0.0.1, noting every place it was asked to reach.
 */
func connectProxy(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()

	var mu sync.Mutex

	var asked []string

	p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Host)
		mu.Unlock()

		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT only", http.StatusMethodNotAllowed)

			return
		}

		_, port, _ := net.SplitHostPort(r.Host)

		far, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", port))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)

			return
		}

		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			far.Close()

			return
		}

		conn.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))

		go func() { io.Copy(far, bufio.NewReader(buf)); far.Close() }()
		go func() { io.Copy(conn, far); conn.Close() }()
	}))

	t.Cleanup(p.Close)

	return p, func() []string {
		mu.Lock()
		defer mu.Unlock()

		return append([]string(nil), asked...)
	}
}

// Through the person's proxy (on this computer, as many are), the places are held by name.
func TestThroughAProxyThePlacesAreHeldByName(t *testing.T) {
	p, asked := connectProxy(t)
	proxy, _ := url.Parse(p.URL)

	s := authtest.NewNamed(t, "mcp.example.com", "auth.example.com")
	c, w := pretend(t, s)
	c.proxy = func(*http.Request) (*url.URL, error) { return proxy, nil }
	w.set("mcp.example.com", "203.0.113.10")
	w.set("auth.example.com", "203.0.113.20")

	if _, err := signInThere(t, s, c); err != nil {
		t.Fatalf("through a proxy: %v", err)
	}

	if len(asked()) == 0 {
		t.Fatal("the proxy was not asked")
	}

	for _, d := range w.dials() {
		if d != proxy.Host {
			t.Errorf("dialled %s, not the proxy %s", d, proxy.Host)
		}
	}

	s = authtest.NewNamed(t, "mcp.example.com", "auth.example.com")
	c, w = pretend(t, s)
	c.proxy = func(*http.Request) (*url.URL, error) { return proxy, nil }
	w.set("mcp.example.com", "203.0.113.10")
	w.set("auth.example.com", "10.0.0.5")

	before := len(asked())

	_, err := signInThere(t, s, c)
	refusedNear(t, err, "through a proxy to a name near")

	for _, a := range asked()[before:] {
		if strings.HasPrefix(a, "auth.example.com") {
			t.Errorf("the proxy was asked for %s", a)
		}
	}

	if as, _, _, _ := hits(s); as != 0 {
		t.Errorf("the service was asked %d times", as)
	}
}

// Requests that do not say how near they may reach reach nowhere near.
func TestARequestThatDoesNotSayReachesNowhereNear(t *testing.T) {
	s := authtest.NewNamed(t, "mcp.example.com", "auth.example.com")
	c, w := pretend(t, s)
	w.set("auth.example.com", "192.168.1.20")

	req, _ := http.NewRequest(http.MethodGet, s.AS.URL+"/.well-known/oauth-authorization-server", nil)

	resp, err := c.HTTP.Do(req)
	if err == nil {
		resp.Body.Close()
	}

	refusedNear(t, err, "a request with no limit")

	w.set("auth.example.com", "203.0.113.20")

	resp, err = c.HTTP.Do(req)
	if err != nil {
		t.Fatalf("a request elsewhere: %v", err)
	}

	resp.Body.Close()
}

/*
 * Found by the review of this fix: the proxy's address was remembered as a
 * string, and any later request to the same host and port (a name the
 * proxy is not used for, NO_PROXY) was dialled without its place checked.
 */
func TestTheProxysAddressIsNoWayAround(t *testing.T) {
	p, _ := url.Parse(func() string { s, _ := connectProxy(t); return s.URL }())
	proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("proxy.example.com", p.Port())}

	s := authtest.NewNamed(t, "mcp.example.com", "auth.example.com")
	c, w := pretend(t, s)
	w.set("mcp.example.com", "203.0.113.10")
	w.set("auth.example.com", "203.0.113.20")
	w.set("proxy.example.com", "10.0.0.9")

	// The proxy is for everything but itself, as NO_PROXY=.example.com:<its port> would say.
	c.proxy = func(r *http.Request) (*url.URL, error) {
		if r.URL.Hostname() == "proxy.example.com" {
			return nil, nil
		}

		return proxy, nil
	}

	if _, err := signInThere(t, s, c); err != nil {
		t.Fatalf("through a proxy: %v", err)
	}

	req, _ := http.NewRequest(http.MethodPost, "https://"+proxy.Host+"/token", strings.NewReader("x"))

	resp, err := c.HTTP.Do(req)
	if err == nil {
		resp.Body.Close()
	}

	refusedNear(t, err, "the proxy's own address, asked directly")
}

/*
 * Where names outside resolve only through the proxy (many offices), a name
 * this computer cannot look up goes to the proxy; one it looks up near does not.
 */
func TestThroughAProxyANameOnlyTheProxyKnowsStillWorks(t *testing.T) {
	p, asked := connectProxy(t)
	proxy, _ := url.Parse(p.URL)

	s := authtest.NewNamed(t, "mcp.example.com", "auth.example.com")
	c, _ := pretend(t, s)
	c.proxy = func(*http.Request) (*url.URL, error) { return proxy, nil }

	grant, err := signInThere(t, s, c)
	if err != nil {
		t.Fatalf("names only the proxy knows: %v", err)
	}

	if grant.Place != "elsewhere" || len(asked()) == 0 {
		t.Errorf("place %q, proxy asked %v", grant.Place, asked())
	}
}

/*
 * Found by the second review: only "no such host" is left to the proxy. A
 * lookup that fails some other way (a timeout, a server failure), which
 * whoever runs the name's DNS can cause, refuses the request.
 */
func TestThroughAProxyOnlyANameNotFoundIsLeftToIt(t *testing.T) {
	p, asked := connectProxy(t)
	proxy, _ := url.Parse(p.URL)

	s := authtest.NewNamed(t, "mcp.example.com", "auth.example.com")
	c, w := pretend(t, s)
	c.proxy = func(*http.Request) (*url.URL, error) { return proxy, nil }
	w.set("mcp.example.com", "203.0.113.10")

	found := c.lookup
	c.lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
		if host == "auth.example.com" {
			return nil, &net.DNSError{Err: "server misbehaving", Name: host, IsTemporary: true}
		}

		return found(ctx, host)
	}

	if _, err := signInThere(t, s, c); err == nil {
		t.Fatal("a name whose lookup failed went to the proxy")
	}

	for _, a := range asked() {
		if strings.HasPrefix(a, "auth.example.com") {
			t.Errorf("the proxy was asked for %s", a)
		}
	}
}
