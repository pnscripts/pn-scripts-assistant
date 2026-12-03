package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/mcpauth"
	"pn-scripts-assistant/internal/brain/redact"
	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * Signing in to a server elsewhere (the MCP authorization specification,
 * package mcpauth).
 *
 * The person starts a sign-in on the server's card; the card shows the
 * address of the sign-in page, and it is opened in their own browser only
 * when they say yes on the card. The grant that comes back is kept sealed in
 * signins.json beside the other integration files, never in the clear, and
 * its token goes to that server's own address and nowhere else. A server
 * that refuses it after one renewal asks for a sign-in again on its card.
 */

// HowLongASignInWaits is how long a started sign-in waits for the person.
const HowLongASignInWaits = 10 * time.Minute

// AppName is how this program registers with sign-in services.
const AppName = "PN Scripts Assistant"

// ErrNotSealed is a grant that would have to be kept in the clear.
var ErrNotSealed = errors.New("sign-ins are kept only sealed, and the brain's key is not in force")

// need is a server's request for a sign-in: the scope it named, and
// whether it took the grant and wanted more (a step-up).
type need struct {
	scope string
	step  bool
}

type signing struct {
	address string
	flow    *mcpauth.Flow
	cancel  context.CancelFunc
}

/*
 * grants reads the sealed file. A file that is there and cannot be read is
 * an error, never an empty list: writing an empty list over it would lose
 * every other server's sign-in.
 */
func (b *Book) grants() (map[string]mcpauth.Grant, error) {
	raw, err := vault.ReadFile(b.path("signins.json"))
	if os.IsNotExist(err) {
		return map[string]mcpauth.Grant{}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("the sign-ins could not be read: %w", err)
	}

	var all map[string]mcpauth.Grant

	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, fmt.Errorf("the sign-ins could not be read: %w", err)
	}

	if all == nil {
		all = map[string]mcpauth.Grant{}
	}

	return all, nil
}

func (b *Book) saveGrants(all map[string]mcpauth.Grant) error {
	if len(all) == 0 {
		if err := os.Remove(b.path("signins.json")); err != nil && !os.IsNotExist(err) {
			return err
		}

		return nil
	}

	// Never in the clear: sealed with the key read once, written as it is.
	k := vault.Active()
	if k == nil {
		return ErrNotSealed
	}

	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}

	return vault.WriteAtomic(b.path("signins.json"), k.Seal(raw), 0o600)
}

// Grant is one server's sign-in, for using it: never shown, logged or given to a model.
func (b *Book) Grant(id string) (mcpauth.Grant, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	all, err := b.grants()
	if err != nil {
		return mcpauth.Grant{}, false
	}

	g, ok := all[id]
	if ok {
		redact.Add(g.Access, g.Refresh, g.ClientSecret)
	}

	return g, ok
}

// KeepGrant keeps a server's sign-in, sealed.
func (b *Book) KeepGrant(id string, g mcpauth.Grant) error {
	return b.changeGrant(id, func(map[string]mcpauth.Grant) bool { return true }, &g)
}

/*
 * ReplaceGrant keeps a renewal only while the grant it renewed is still the
 * one kept: a session left over from before a sign-out or a new sign-in
 * does not bring an old grant back or write over a newer one.
 */
func (b *Book) ReplaceGrant(id string, old, next mcpauth.Grant) error {
	return b.changeGrant(id, func(all map[string]mcpauth.Grant) bool {
		current, ok := all[id]

		return ok && current.Access == old.Access && current.Refresh == old.Refresh
	}, &next)
}

// DropGrant forgets a server's sign-in.
func (b *Book) DropGrant(id string) error {
	return b.changeGrant(id, func(all map[string]mcpauth.Grant) bool { _, ok := all[id]; return ok }, nil)
}

func (b *Book) changeGrant(id string, when func(map[string]mcpauth.Grant) bool, g *mcpauth.Grant) error {
	if g != nil && vault.Active() == nil {
		return ErrNotSealed
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	all, err := b.grants()
	if err != nil {
		return err
	}

	if !when(all) {
		return nil
	}

	if g == nil {
		delete(all, id)
	} else {
		all[id] = *g
		redact.Add(g.Access, g.Refresh, g.ClientSecret)
	}

	return b.saveGrants(all)
}

func (g *Gateway) auth() *mcpauth.Client {
	if g.Auth != nil {
		return g.Auth
	}

	return mcpauth.NewClient(AppName)
}

// session is the sign-in a server's requests carry, or nil.
func (g *Gateway) session(s Server) *mcpauth.Session {
	grant, ok := g.Book.Grant(s.ID)
	if !ok || grant.Server != s.URL {
		return nil
	}

	return mcpauth.NewSession(g.auth(), grant, func(old, next mcpauth.Grant) error {
		return g.Book.ReplaceGrant(s.ID, old, next)
	})
}

/*
 * wantsSignIn notes a server that asked for a sign-in, for its card, with
 * the permissions its challenge named (a step-up), which the next sign-in
 * asks for beside what was granted before.
 */
func (g *Gateway) wantsSignIn(id string, err error) {
	if !errors.Is(err, mcpauth.ErrSignIn) {
		return
	}

	var asked *mcpauth.SignInNeeded

	n := need{}
	if errors.As(err, &asked) {
		n = need{scope: asked.Scope, step: asked.Step}
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if g.needs == nil {
		g.needs = map[string]need{}
	}

	was := g.needs[id]
	g.needs[id] = need{scope: unionScopes(was.scope, n.scope), step: was.step || n.step}
}

// unionScopes joins scope lists, each scope once, in the order first named.
func unionScopes(lists ...string) string {
	var out []string

	seen := map[string]bool{}

	for _, list := range lists {
		for _, s := range strings.Fields(list) {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}

	return strings.Join(out, " ")
}

/*
 * started is a server that started: a plain request for a sign-in is met.
 * A step-up is not (the server starts with the grant it has and wants more
 * only for some calls): it waits for the next sign-in.
 */
func (g *Gateway) started(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.needs[id].step {
		delete(g.needs, id)
	}
}

/*
 * BeginSignIn starts a sign-in to an approved server elsewhere and returns
 * the address of its sign-in page, for the card to show. Nothing is opened
 * here: OpenSignIn does that, when the person says yes.
 */
func (g *Gateway) BeginSignIn(ctx context.Context, id string) (string, error) {
	s, ok := g.Book.Get(id)

	switch {
	case !ok:
		return "", fmt.Errorf("there is no integration %s", id)
	case s.Transport != "http":
		return "", fmt.Errorf("%s runs on this computer and has nothing to sign in to", s.Title)
	case s.Gone():
		return "", fmt.Errorf("%s is no longer in the settings it came from", s.Title)
	case !s.Approved:
		return "", fmt.Errorf("%s has not been approved; approve it first", s.Title)
	}

	free := g.Unbounded != nil && g.Unbounded()

	if s.Remote() && !free && (g.Online == nil || !g.Online()) {
		return "", fmt.Errorf("%s would send things off this machine, and your privacy setting keeps them here", s.Title)
	}

	// A grant that could not be kept is not asked for at all.
	if vault.Active() == nil {
		return "", ErrNotSealed
	}

	g.stopSigning(id)

	found, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	c := g.auth()

	plan, err := c.Discover(found, s.URL)
	if err != nil {
		g.note(id, "sign-in not started", "", err.Error())

		return "", err
	}

	var previous *mcpauth.Grant

	if grant, ok := g.Book.Grant(id); ok {
		previous = &grant
	}

	g.mu.Lock()
	stepUp := g.needs[id].scope
	g.mu.Unlock()

	plan.Scope = unionScopes(plan.Scope, stepUp)

	var preset *mcpauth.Preset

	p, has, err := g.Book.presetOf(id)
	if err != nil {
		g.note(id, "sign-in not started", "", err.Error())

		return "", err
	}

	if has {
		preset = &p
	}

	flow, err := c.BeginWith(found, plan, previous, preset)
	if err != nil {
		g.note(id, "sign-in not started", "", err.Error())

		return "", err
	}

	wait, stop := context.WithTimeout(context.Background(), HowLongASignInWaits)

	g.mu.Lock()
	if g.signing == nil {
		g.signing = map[string]*signing{}
	}
	earlier := g.signing[id] // started while this one was being found
	g.signing[id] = &signing{address: flow.URL, flow: flow, cancel: stop}
	delete(g.refused, id)
	g.mu.Unlock()

	if earlier != nil {
		earlier.cancel()
		earlier.flow.Cancel()
	}

	g.note(id, "sign-in started", "", "at "+plan.Auth.Issuer)

	go g.finishSignIn(wait, stop, id, flow)

	return flow.URL, nil
}

func (g *Gateway) finishSignIn(ctx context.Context, stop context.CancelFunc, id string, flow *mcpauth.Flow) {
	defer stop()

	grant, err := flow.Wait(ctx)

	/*
	 * Kept only while this is still the sign-in under way, checked and kept
	 * under one lock: a sign-out or a new sign-in in between wins.
	 */
	g.mu.Lock()
	current := g.signing[id]
	still := current != nil && current.flow == flow

	if still {
		delete(g.signing, id)

		// Removed meanwhile: kept for nobody (a later one of the same name
		// would use it unasked).
		if _, there := g.Book.Get(id); err == nil && !there {
			err = errors.New("the integration was removed before the sign-in finished")
		}

		if err == nil {
			err = g.Book.KeepGrant(id, grant)
		}

		// A client given by hand belongs from now on to the service it signed in with.
		if err == nil {
			if bind := g.Book.bindClient(id, grant); bind != nil {
				g.logWarn("the service of a client given by hand was not written", "id", id, "error", bind)
			}
		}
	}
	g.mu.Unlock()

	if !still {
		return // replaced or stopped
	}

	if err != nil {
		key := "denied"

		var r *mcpauth.Refusal
		if errors.As(err, &r) {
			key = r.Key
		}

		g.mu.Lock()
		if g.refused == nil {
			g.refused = map[string]string{}
		}
		g.refused[id] = key
		g.mu.Unlock()

		g.note(id, "sign-in did not finish", "", err.Error())

		return
	}

	g.mu.Lock()
	delete(g.needs, id)
	g.mu.Unlock()

	g.note(id, "signed in", "", "at "+grant.Issuer+"; scope "+printableScope(grant.Scope))

	if _, err := g.Activate(context.Background(), id); err != nil {
		g.logWarn("a server did not start after its sign-in", "id", id, "error", err)
	}
}

/*
 * SignInAddress is the address of a sign-in under way, for the window only:
 * it carries the sign-in's state, with which somebody else could finish it
 * with their own account.
 */
func (g *Gateway) SignInAddress(id string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if under := g.signing[id]; under != nil {
		return under.address, true
	}

	return "", false
}

// CancelSignIn stops a sign-in under way; a grant already kept stays.
func (g *Gateway) CancelSignIn(id string) {
	if g.stopSigning(id) {
		g.note(id, "sign-in cancelled", "", "")
	}
}

// Forget removes an integration: a sign-in under way is stopped, a sign-in
// kept is ended with its service, the server stopped, and it is taken off
// the list with its secrets.
func (g *Gateway) Forget(id string) error {
	if err := g.Book.readable(); err != nil {
		return err
	}

	g.stopSigning(id)

	// Signed in: signed out first, so the sign-in service is told as well.
	if _, signed := g.Book.Grant(id); signed {
		if err := g.SignOut(context.Background(), id); err != nil {
			return err
		}
	}

	g.Deactivate(id)

	return g.Book.Remove(id)
}

/*
 * OpenSignIn opens the sign-in page of a sign-in under way, after the
 * person's yes on the card that showed shown: a sign-in started anew since
 * has another address, which they have not seen.
 */
func (g *Gateway) OpenSignIn(id, shown string) error {
	g.mu.Lock()
	under := g.signing[id]
	g.mu.Unlock()

	if under == nil {
		return fmt.Errorf("no sign-in to %s is under way", id)
	}

	if shown != under.address {
		return errors.New("the sign-in was started again since its card was drawn; look at the address again")
	}

	if g.Open == nil || !g.Open(under.address) {
		return errors.New("the browser could not be opened; copy the address from the card instead")
	}

	return nil
}

func (g *Gateway) stopSigning(id string) bool {
	g.mu.Lock()
	under := g.signing[id]
	delete(g.signing, id)
	g.mu.Unlock()

	if under != nil {
		under.cancel()
		under.flow.Cancel()
	}

	return under != nil
}

// SignOut ends a sign-in: the service is told, the grant forgotten, the server stopped.
func (g *Gateway) SignOut(ctx context.Context, id string) error {
	g.stopSigning(id)

	grant, ok := g.Book.Grant(id)

	g.Deactivate(id)

	if !ok {
		return nil
	}

	free := g.Unbounded != nil && g.Unbounded()
	detail := "the sign-in service was told"

	if s, found := g.Book.Get(id); found && s.Remote() && !free && (g.Online == nil || !g.Online()) {
		detail = "the sign-in service was not told: your privacy setting keeps everything here"
	} else {
		told, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()

		if err := g.auth().Revoke(told, grant); err != nil {
			detail = "the sign-in service could not be told: " + err.Error()
		}
	}

	if err := g.Book.DropGrant(id); err != nil {
		return err
	}

	g.mu.Lock()
	delete(g.needs, id)
	g.mu.Unlock()

	g.note(id, "signed out", "", detail)

	return nil
}
