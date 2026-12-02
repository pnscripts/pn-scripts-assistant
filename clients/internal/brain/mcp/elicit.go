package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

/*
 * A server asking the person to open a page of its own (URL-mode
 * elicitation, MCP 2025-11-25 and the draft after it).
 *
 * A server that needs something it must not receive through this program (a
 * key for another service, a sign-in of its own with somebody else, a
 * payment) names a page; the person opens it in their own browser and does
 * it there. This program never fetches the page, never opens it unseen, and
 * never sees what is typed there: it shows the whole address on the
 * server's card, with its host set apart, and opens it only on a yes.
 *
 * Three ways it arrives, one answer each:
 *   - an older server sends elicitation/create as a request of its own in
 *     the stream that carries a call's answer, and waits for the reply
 *     (answerServer);
 *   - a modern server answers the call with "input_required" naming the
 *     page, and is asked again with the person's answer (gather);
 *   - any server may refuse a call with -32042 until a page has been
 *     visited: the person is asked, and the call is not repeated by
 *     itself, since nothing here learns when the page is done (PageNeeded).
 *
 * Only pages are offered: form mode is declined with "invalid params", as
 * the specification asks of a mode the client did not declare.
 */

// PageRequest is one page a server asks the person to open.
type PageRequest struct {
	Address string
	Message string

	// ID is the server's elicitationId (older servers and -32042 only).
	ID string
}

// The three answers a person can give.
const (
	Accepted  = "accept"
	Declined  = "decline"
	Cancelled = "cancel"
)

// Asker puts a page request before the person and returns their answer.
type Asker func(ctx context.Context, p PageRequest) string

const (
	codeURLElicitationRequired = -32042
	codeInvalidParams          = -32602
)

// MostRounds is how many times a modern server may ask for more before
// the call is given up.
const MostRounds = 4

/*
 * PageNeeded is a call the server would answer only after the person
 * finished on a page of its own. Opened says whether they agreed to open it
 * (all of them, when there were several).
 */
type PageNeeded struct {
	Opened bool
	Hosts  []string
}

func (e *PageNeeded) Error() string {
	if e.Opened {
		return "the server needs the person to finish on a page of its own first (" + strings.Join(e.Hosts, ", ") + ")"
	}

	return "the server needs the person to open a page of its own first, and they did not"
}

// SetAsker lets the client offer pages; nil offers none.
func (c *Client) SetAsker(a Asker) {
	c.mu.Lock()
	c.ask = a
	c.mu.Unlock()
}

func (c *Client) asker() Asker {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.ask
}

// clientCapabilities is what this client offers servers: pages only, and
// only when somebody is there to be asked.
func (c *Client) clientCapabilities() map[string]any {
	if c.asker() == nil {
		return map[string]any{}
	}

	return map[string]any{"elicitation": map[string]any{"url": map[string]any{}}}
}

/*
 * hold is the time a request may take, which stops while the person is
 * being asked: the server waits for them, and so does the call.
 */
type hold struct {
	mu      sync.Mutex
	timer   *time.Timer
	left    time.Duration
	since   time.Time
	paused  int
	fired   bool
	stopped bool
	cancel  context.CancelFunc
}

func newHold(ctx context.Context, d time.Duration) (context.Context, *hold) {
	ctx, cancel := context.WithCancel(ctx)

	h := &hold{left: d, since: time.Now(), cancel: cancel}
	h.timer = time.AfterFunc(d, h.expire)

	return ctx, h
}

func (h *hold) expire() {
	h.mu.Lock()
	h.fired = true
	h.mu.Unlock()
	h.cancel()
}

// expired is whether the time ran out (rather than the call ending).
func (h *hold) expired() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.fired
}

func (h *hold) pause() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.paused++

	if h.paused == 1 && h.timer.Stop() {
		h.left -= time.Since(h.since)
	}
}

func (h *hold) resume() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.paused--

	if h.paused == 0 && !h.stopped {
		h.since = time.Now()
		h.timer = time.AfterFunc(max(h.left, 0), h.expire)
	}
}

func (h *hold) stop() {
	h.mu.Lock()
	h.stopped = true
	h.timer.Stop()
	h.mu.Unlock()
	h.cancel()
}

// asking stops every request under way on this client while the person is asked.
func (c *Client) asking() func() {
	c.mu.Lock()
	held := make([]*hold, 0, len(c.holds))

	for h := range c.holds {
		held = append(held, h)
	}
	c.mu.Unlock()

	for _, h := range held {
		h.pause()
	}

	return func() {
		for _, h := range held {
			h.resume()
		}
	}
}

func (c *Client) holding(h *hold) func() {
	c.mu.Lock()
	if c.holds == nil {
		c.holds = map[*hold]bool{}
	}
	c.holds[h] = true
	c.mu.Unlock()

	return func() {
		c.mu.Lock()
		delete(c.holds, h)
		if len(c.holds) == 0 {
			c.pagesNow = 0
		}
		c.mu.Unlock()
		h.stop()
	}
}

/*
 * mayAsk is whether a server's own request for a page may be put to the
 * person: only while a call of this client is under way (a server has no
 * business asking otherwise), and at most MostRounds pages until no call is
 * (found by the review: a program could send a page each time it was
 * answered and keep its calls waiting for ever).
 */
func (c *Client) mayAsk() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.holds) == 0 || c.pagesNow >= MostRounds {
		return false
	}

	c.pagesNow++

	return true
}

// ask puts one page before the person, with every request waiting meanwhile.
func (c *Client) askPage(ctx context.Context, p PageRequest) string {
	a := c.asker()
	if a == nil {
		return Declined
	}

	resume := c.asking()
	defer resume()

	switch answer := a(ctx, p); answer {
	case Accepted, Declined:
		return answer
	default:
		return Cancelled
	}
}

type pageParams struct {
	Mode          string `json:"mode"`
	Message       string `json:"message"`
	URL           string `json:"url"`
	ElicitationID string `json:"elicitationId"`
}

// answerFunc answers a server's own request: a result, or an error.
type answerFunc func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, *RPCError)

// incoming is a request a server sent this client. Its id may be a number
// or a string, and goes back as it came.
type incoming struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// asking reads a server's own request, when that is what raw is.
func asking(raw []byte) (incoming, bool) {
	var q incoming

	if json.Unmarshal(raw, &q) != nil || q.Method == "" || len(q.ID) == 0 || string(q.ID) == "null" {
		return incoming{}, false
	}

	return q, true
}

type outgoing struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// replyTo is the answer to a server's own request; ping is answered by any client.
func replyTo(ctx context.Context, q incoming, answer answerFunc) outgoing {
	out := outgoing{JSONRPC: "2.0", ID: q.ID}

	switch {
	case q.Method == "ping":
		out.Result = json.RawMessage(`{}`)
	case answer == nil:
		out.Error = &RPCError{Code: codeMethodNotFound, Message: "this client does not offer " + printableScope(q.Method)}
	default:
		out.Result, out.Error = answer(ctx, q.Method, q.Params)
	}

	return out
}

/*
 * answerServer answers a request a server sent this client: a page, and
 * nothing else (no sampling, no roots, no forms).
 */
func (c *Client) answerServer(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, *RPCError) {
	if method != "elicitation/create" {
		return nil, &RPCError{Code: codeMethodNotFound, Message: "this client does not offer " + printableScope(method)}
	}

	var p pageParams

	if json.Unmarshal(params, &p) != nil || p.Mode != "url" || c.asker() == nil {
		return nil, &RPCError{Code: codeInvalidParams, Message: "this client offers pages (url mode) only"}
	}

	if !c.mayAsk() {
		return nil, &RPCError{Code: codeInvalidParams, Message: "a page is asked for only during a call, and only a few"}
	}

	answer := c.askPage(ctx, PageRequest{Address: p.URL, Message: p.Message, ID: p.ElicitationID})

	raw, _ := json.Marshal(map[string]string{"action": answer})

	return raw, nil
}

/*
 * gather answers a modern server's "input_required": every page it names is
 * put before the person, in the order of its keys. Anything else it asks
 * for (a model's answer, a form, the folders) is not offered, and the call
 * ends. asked holds the pages already put to the person in this call: one
 * asked again means it is not done yet, and the person is not asked twice.
 */
func (c *Client) gather(ctx context.Context, raw json.RawMessage, asked map[string]string) (map[string]any, *string, error) {
	var got struct {
		InputRequests map[string]struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		} `json:"inputRequests"`
		RequestState *string `json:"requestState"`
	}

	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, nil, fmt.Errorf("the server's request for more could not be read: %w", err)
	}

	if c.asker() == nil && len(got.InputRequests) > 0 {
		return nil, nil, errors.New("the server asked for more input before answering, which this program does not provide")
	}

	keys := make([]string, 0, len(got.InputRequests))
	pages := map[string]pageParams{}

	for key, req := range got.InputRequests {
		var p pageParams

		if req.Method != "elicitation/create" || json.Unmarshal(req.Params, &p) != nil || p.Mode != "url" {
			return nil, nil, fmt.Errorf("the server asked for %s before answering, which this program does not provide", printableScope(req.Method))
		}

		keys = append(keys, key)
		pages[key] = p
	}

	sort.Strings(keys)

	responses := map[string]any{}

	// Asked again: not done yet. Said to be open only when the person
	// opened every one of them (found by the review: a declined page asked
	// again was reported as opened).
	again := &PageNeeded{Opened: true}

	for _, key := range keys {
		if answer, was := asked[pages[key].URL]; was {
			again.Hosts = append(again.Hosts, hostOf(pages[key].URL))
			again.Opened = again.Opened && answer == Accepted
		}
	}

	if len(again.Hosts) > 0 {
		return nil, nil, again
	}

	for _, key := range keys {
		p := pages[key]
		answer := c.askPage(ctx, PageRequest{Address: p.URL, Message: p.Message})
		asked[p.URL] = answer

		responses[key] = map[string]string{"action": answer}
	}

	return responses, got.RequestState, nil
}

/*
 * pagesRequired reads a -32042 refusal and puts its pages before the person.
 * The call is not repeated: whether the page is done is known only to the
 * server, and the person says when.
 */
func (c *Client) pagesRequired(ctx context.Context, rpc *RPCError) error {
	if c.asker() == nil {
		return rpc
	}

	var data struct {
		Elicitations []pageParams `json:"elicitations"`
	}

	if json.Unmarshal(rpc.Data, &data) != nil || len(data.Elicitations) == 0 {
		return rpc
	}

	need := &PageNeeded{Opened: true}

	for i, p := range data.Elicitations {
		if i >= MostRounds {
			break
		}

		if p.Mode != "url" {
			return rpc
		}

		need.Hosts = append(need.Hosts, hostOf(p.URL))

		if c.askPage(ctx, PageRequest{Address: p.URL, Message: p.Message, ID: p.ElicitationID}) != Accepted {
			need.Opened = false

			break
		}
	}

	return need
}

func hostOf(address string) string {
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		return printableScope(strings.ToLower(u.Hostname()))
	}

	return "an address that could not be read"
}

// PageAddress is a page's address as the card shows it.
type PageAddress struct {
	Address string `json:"address"`
	Host    string `json:"host"`

	// Lookalike: the host is written in other alphabets (punycode), and
	// may imitate another.
	Lookalike bool `json:"lookalike"`
}

// MostAddress is the longest address a card shows.
const MostAddress = 2048

/*
 * CheckPageAddress is whether a server's page may be put before the person
 * at all: a web address (https; http only to this computer, and only when
 * the server itself is on this computer, or a server elsewhere could aim
 * the person's browser at this program's own address), no name or password
 * in it, nothing invisible, not too long to be read.
 */
func CheckPageAddress(raw string, serverHere bool) (PageAddress, error) {
	if len(raw) > MostAddress {
		return PageAddress{}, fmt.Errorf("the address is longer than %d characters", MostAddress)
	}

	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) || unicode.In(r, unicode.Cf) {
			return PageAddress{}, errors.New("the address has characters that cannot be seen")
		}
	}

	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Opaque != "" {
		return PageAddress{}, errors.New("that is not a web address")
	}

	if u.User != nil {
		return PageAddress{}, errors.New("the address carries a name or password")
	}

	host := strings.ToLower(u.Hostname())

	/*
	 * Read the way a browser reads it (found by the review): a final dot
	 * changes nothing, and a name of numbers only (2130706433, 127.1,
	 * 0x7f000001, 0) is an address, which Go's parser does not take but a
	 * browser does; such names and zoned addresses are not opened at all.
	 */
	if strings.Contains(host, "%") {
		return PageAddress{}, errors.New("the address names a network card of this computer")
	}

	bare := strings.TrimSuffix(host, ".")
	here := bare == "localhost" || strings.HasSuffix(bare, ".localhost")

	if ip := net.ParseIP(bare); ip != nil {
		here = ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast()
	} else if numeric(bare) {
		return PageAddress{}, errors.New("the address is written as a number a browser could read as this computer")
	}

	switch {
	case u.Scheme == "https" && (!here || serverHere):
	case u.Scheme == "http" && here && serverHere:
	case here:
		return PageAddress{}, errors.New("a server elsewhere may not send the browser to this computer")
	default:
		return PageAddress{}, errors.New("only web pages (https) are opened")
	}

	// Shown and opened as the server wrote it (checked above to have
	// nothing invisible), not re-encoded into something nobody can read.
	page := PageAddress{Address: raw, Host: bare}

	for _, label := range strings.Split(host, ".") {
		if strings.HasPrefix(label, "xn--") {
			page.Lookalike = true
		}
	}

	for _, r := range host {
		if r > 0x7e {
			page.Lookalike = true
		}
	}

	return page, nil
}

// numeric is a host name of numbers only, in any base a browser reads.
func numeric(host string) bool {
	if host == "" {
		return false
	}

	for _, label := range strings.Split(host, ".") {
		l := strings.TrimPrefix(label, "0x")
		if l == "" && label != "0x" {
			return false
		}

		for _, r := range l {
			if !strings.ContainsRune("0123456789abcdef", r) {
				return false
			}
		}

		if !strings.HasPrefix(label, "0x") {
			for _, r := range label {
				if r < '0' || r > '9' {
					return false
				}
			}
		}
	}

	return true
}

// shownText is a server's words without the marks that cannot be seen
// (direction overrides among them), on one line.
func shownText(text string, most int) string {
	return oneLine(strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cf) {
			return -1
		}

		return r
	}, text), most)
}
