package mcpauth

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

/*
 * place is where an address is, as far as a sign-in is concerned: on this
 * computer, on a network near it (a private, link-local or shared address,
 * the kind a router, a printer or a cloud's metadata service has), or
 * elsewhere on the internet. Ordered: a sign-in may only reach as near as
 * the server it is for (and as the service that signs in), so a server
 * elsewhere can never aim this program at the person's own network or at
 * this computer, whatever names its details use. Found by the review of
 * 1.4.0.
 */
type place int

const (
	unknown place = iota
	elsewhere
	near
	here
)

func (p place) String() string {
	switch p {
	case elsewhere:
		return "elsewhere"
	case near:
		return "near"
	case here:
		return "here"
	}

	return ""
}

func placeNamed(s string) place {
	for _, p := range []place{elsewhere, near, here} {
		if p.String() == s {
			return p
		}
	}

	return unknown
}

// farther is the one of two places that lets a sign-in reach less far.
func farther(a, b place) place {
	switch {
	case a == unknown:
		return b
	case b == unknown:
		return a
	case a < b:
		return a
	}

	return b
}

var (
	thisNetwork = netip.MustParsePrefix("0.0.0.0/8")
	shared      = netip.MustParsePrefix("100.64.0.0/10") // carrier-grade NAT, also Tailscale
	reserved    = netip.MustParsePrefix("240.0.0.0/4")
	nat64       = netip.MustParsePrefix("64:ff9b::/96")
	nat64Local  = netip.MustParsePrefix("64:ff9b:1::/48")
	compatible  = netip.MustParsePrefix("::/96")           // IPv4-compatible IPv6, long deprecated
	translated  = netip.MustParsePrefix("::ffff:0:0:0/96") // IPv4-translated (SIIT)
	sixToFour   = netip.MustParsePrefix("2002::/16")
	teredo      = netip.MustParsePrefix("2001::/32")
	siteLocal   = netip.MustParsePrefix("fec0::/10")
	benchmark   = netip.MustParsePrefix("198.18.0.0/15")
	protocol    = netip.MustParsePrefix("192.0.0.0/24")
)

// placeOf says where an IP address is.
func placeOf(ip netip.Addr) place {
	ip = ip.Unmap().WithZone("")

	switch {
	case !ip.IsValid():
		return here
	case ip.IsLoopback() || ip.IsUnspecified() || thisNetwork.Contains(ip):
		return here
	case nat64.Contains(ip) || compatible.Contains(ip) || translated.Contains(ip):
		b := ip.As16()

		return placeOf(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
	case sixToFour.Contains(ip):
		b := ip.As16()

		if inside := placeOf(netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]})); inside != elsewhere {
			return inside
		}

		return elsewhere
	case nat64Local.Contains(ip) || ip.IsPrivate() || !ip.IsGlobalUnicast() || shared.Contains(ip) || reserved.Contains(ip) ||
		teredo.Contains(ip) || siteLocal.Contains(ip) || benchmark.Contains(ip) || protocol.Contains(ip):
		return near
	}

	return elsewhere
}

/*
 * plainHost: a host is an IP address written the usual way or a plain name
 * (letters, digits, hyphens and underscores in labels, punycode for the
 * rest, a last label that is not a number). Browsers read 2130706433,
 * 0x7f.1, 127.1 or full-width digits as addresses that no lookup here
 * would see; such a host is not used at all. Found by the review of the fix
 * for 1.4.0's sign-in addresses.
 */
func plainHost(host string) bool {
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")

	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}

	labels := strings.Split(strings.TrimSuffix(host, "."), ".")

	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}

		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}

	last := strings.ToLower(labels[len(labels)-1])
	if strings.HasPrefix(last, "0x") || strings.Trim(last, "0123456789") == "" {
		return false
	}

	return len(host) <= 253
}

/*
 * namedPlace is where a host is by its name alone, with no lookup: an IP
 * address, or a name that is this computer by definition (localhost and
 * every name under it, RFC 6761, with or without the final dot). Any other
 * name is unknown until it is looked up.
 */
func namedPlace(host string) place {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")), ".")

	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return here
	}

	if ip, err := netip.ParseAddr(host); err == nil {
		return placeOf(ip)
	}

	return unknown
}

// fits: an address at p may be reached by a sign-in held to limit.
func fits(p, limit place) bool {
	return p == unknown || limit == here || p <= limit
}

/*
 * bound travels in a request's context: how near the request may reach,
 * and, when asked, every place it did reach (to tell where a server is by
 * where its answer came from, not by a second lookup that may say
 * otherwise).
 */
type bound struct {
	limit place

	mu   sync.Mutex
	seen place
}

type boundKey struct{}

func within(ctx context.Context, limit place) (context.Context, *bound) {
	b := &bound{limit: limit}

	return context.WithValue(ctx, boundKey{}, b), b
}

// limitOf is how near a request may reach; one that does not say reaches nowhere near.
func limitOf(ctx context.Context) *bound {
	if b, ok := ctx.Value(boundKey{}).(*bound); ok {
		return b
	}

	return &bound{limit: elsewhere}
}

func (b *bound) saw(p place) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.seen = farther(b.seen, p)
}

func (b *bound) reached() place {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.seen
}

/*
 * reachable looks a host up and says whether every address it has fits the
 * limit; a name with one address too near is refused as a whole, since the
 * one dialled is not the caller's choice.
 */
func (c *Client) reachable(ctx context.Context, host string, b *bound) ([]netip.Addr, error) {
	return c.reach(ctx, host, b, false)
}

/*
 * reach is reachable; unfound: a name this computer finds no such host for
 * passes (with no address), for a proxy that looks names up itself. A
 * lookup that fails any other way refuses (found by the second review).
 */
func (c *Client) reach(ctx context.Context, host string, b *bound, unfound bool) ([]netip.Addr, error) {
	if !fits(namedPlace(host), b.limit) {
		return nil, refuse("near", "%s", host)
	}

	var addrs []netip.Addr

	if ip, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")); err == nil {
		addrs = []netip.Addr{ip}
	} else {
		lookup := c.lookup
		if lookup == nil {
			lookup = lookupHost
		}

		found, err := lookup(ctx, host)
		if err != nil {
			var dns *net.DNSError
			if unfound && errors.As(err, &dns) && dns.IsNotFound {
				return nil, nil
			}

			return nil, err
		}

		if len(found) == 0 && unfound {
			return nil, nil
		}

		addrs = found
	}

	if len(addrs) == 0 {
		return nil, refuse("near", "%s has no address", host)
	}

	for _, ip := range addrs {
		if !fits(placeOf(ip), b.limit) {
			return nil, refuse("near", "%s is at %s", host, ip.Unmap())
		}
	}

	for _, ip := range addrs {
		b.saw(placeOf(ip))
	}

	return addrs, nil
}

func lookupHost(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

func dialAddress(ctx context.Context, network, address string) (net.Conn, error) {
	return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, address)
}

/*
 * dial connects to an address the request's limit allows. It looks the
 * name up itself, holds every address it found to the limit, and dials the
 * address it checked, so nothing can answer the lookup twice (once far for
 * the check, once near for the connection).
 */
func (c *Client) dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}

	addrs, err := c.reachable(ctx, host, limitOf(ctx))
	if err != nil {
		return nil, err
	}

	var last error

	for _, ip := range addrs {
		conn, err := c.dialer()(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}

		last = err
	}

	return nil, last
}

func (c *Client) dialer() func(ctx context.Context, network, address string) (net.Conn, error) {
	if c.dialAt != nil {
		return c.dialAt
	}

	return dialAddress
}

type proxyKey struct{}

/*
 * route is how every sign-in request goes: straight, through dial, or,
 * when the person set up a proxy for it, through that proxy after the
 * place it is to reach was checked by name (the proxy looks names up
 * itself; a name this computer cannot look up is left to it, one that is
 * looked up near is not sent). The proxy is dialled by a transport of its
 * own that dials nothing else, so its address is no way around the check.
 */
type route struct {
	c        *Client
	straight *http.Transport
	proxied  *http.Transport
}

func (r *route) RoundTrip(req *http.Request) (*http.Response, error) {
	proxy := r.c.proxy
	if proxy == nil {
		proxy = http.ProxyFromEnvironment
	}

	u, err := proxy(req)
	if err != nil {
		closeBody(req)

		return nil, err
	}

	if u == nil {
		return r.straight.RoundTrip(req)
	}

	if _, err := r.c.reach(req.Context(), req.URL.Hostname(), limitOf(req.Context()), true); err != nil {
		closeBody(req)

		return nil, err
	}

	return r.proxied.RoundTrip(req.WithContext(context.WithValue(req.Context(), proxyKey{}, u)))
}

// closeBody: a RoundTripper closes the body even when it sends nothing.
func closeBody(req *http.Request) {
	if req.Body != nil {
		req.Body.Close()
	}
}

/*
 * transport is the one every sign-in request goes through: each request
 * dials anew (sign-ins are a handful of requests), so a connection made for
 * one limit is never reused under another.
 */
func (c *Client) transport() *route {
	straight := http.DefaultTransport.(*http.Transport).Clone()
	straight.Proxy = nil
	straight.DialContext = c.dial
	straight.DisableKeepAlives = true

	proxied := http.DefaultTransport.(*http.Transport).Clone()
	proxied.Proxy = func(req *http.Request) (*url.URL, error) {
		if u, ok := req.Context().Value(proxyKey{}).(*url.URL); ok {
			return u, nil
		}

		return nil, errors.New("a request without its proxy")
	}
	proxied.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return c.dialer()(ctx, network, address)
	}
	proxied.DisableKeepAlives = true

	return &route{c: c, straight: straight, proxied: proxied}
}

/*
 * serverPlace is where a server is: by its name when that says, by where
 * its answers came from when some did, else by a lookup now; a name that
 * cannot be looked up is elsewhere, the strictest.
 */
func (c *Client) serverPlace(ctx context.Context, server string, answered place) place {
	u, err := url.Parse(server)
	if err != nil {
		return elsewhere
	}

	if p := namedPlace(u.Hostname()); p != unknown {
		return p
	}

	if answered != unknown {
		return answered
	}

	lookup := c.lookup
	if lookup == nil {
		lookup = lookupHost
	}

	addrs, err := lookup(ctx, u.Hostname())
	if err != nil || len(addrs) == 0 {
		return elsewhere
	}

	p := unknown
	for _, ip := range addrs {
		p = farther(p, placeOf(ip))
	}

	return p
}

// grantPlace is how near a grant's requests may reach.
func (c *Client) grantPlace(ctx context.Context, g Grant) place {
	if p := placeNamed(g.Place); p != unknown {
		return p
	}

	return c.serverPlace(ctx, g.Server, unknown)
}
