package mcp

import (
	"encoding/json"
	"fmt"
	"os"

	"pn-scripts-assistant/internal/brain/mcpauth"
	"pn-scripts-assistant/internal/brain/redact"
	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * A client the person made by hand with a server's sign-in service and gave
 * the assistant (pre-registration in the MCP authorization specification):
 * for a service that neither reads this program's client document nor lets
 * programs register, and for a person who would rather use their own. It is
 * kept sealed in signin-clients.json, never in the clear (its secret is a
 * password of sorts), and used before anything else at that server's next
 * sign-in. It belongs to the sign-in service it was made with: the first
 * sign-in that uses it writes which one, and a server that names another
 * service later is refused with it instead of being sent somebody else's
 * client.
 */

// OwnClient is what a card says of a client given by hand: never its secret.
type OwnClient struct {
	ClientID string `json:"client_id"`
	Redirect string `json:"redirect"`
	Secret   bool   `json:"has_secret"`
	Issuer   string `json:"issuer,omitempty"`
}

func (b *Book) presets() (map[string]mcpauth.Preset, error) {
	raw, err := vault.ReadFile(b.path("signin-clients.json"))
	if os.IsNotExist(err) {
		return map[string]mcpauth.Preset{}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("the clients given by hand could not be read: %w", err)
	}

	var all map[string]mcpauth.Preset

	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, fmt.Errorf("the clients given by hand could not be read: %w", err)
	}

	if all == nil {
		all = map[string]mcpauth.Preset{}
	}

	return all, nil
}

func (b *Book) savePresets(all map[string]mcpauth.Preset) error {
	if len(all) == 0 {
		if err := os.Remove(b.path("signin-clients.json")); err != nil && !os.IsNotExist(err) {
			return err
		}

		return nil
	}

	k := vault.Active()
	if k == nil {
		return ErrNotSealed
	}

	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(b.path(""), 0o700); err != nil {
		return err
	}

	return vault.WriteAtomic(b.path("signin-clients.json"), k.Seal(raw), 0o600)
}

// Preset is the client given by hand for a server, if any: for signing in, never shown whole.
func (b *Book) Preset(id string) (mcpauth.Preset, bool) {
	p, ok, _ := b.presetOf(id)

	return p, ok
}

// presetOf is Preset with the file's error: a sign-in does not go on unseen without the client.
func (b *Book) presetOf(id string) (mcpauth.Preset, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	all, err := b.presets()
	if err != nil {
		return mcpauth.Preset{}, false, err
	}

	p, ok := all[id]
	if ok {
		redact.Add(p.Secret)
	}

	return p, ok, nil
}

/*
 * readable is whether everything Remove reads can be read: Forget asks it
 * before it signs out and stops anything (found by the review: it did both,
 * then Remove failed on a damaged file).
 */
func (b *Book) readable() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if _, err := b.grants(); err != nil {
		return err
	}

	_, err := b.presets()

	return err
}

// changePreset keeps p for id (nil: forgets it) when when says so.
func (b *Book) changePreset(id string, when func(map[string]mcpauth.Preset) bool, p *mcpauth.Preset) error {
	if p != nil && vault.Active() == nil {
		return ErrNotSealed
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	all, err := b.presets()
	if err != nil {
		return err
	}

	if !when(all) {
		return nil
	}

	if p == nil {
		if _, ok := all[id]; !ok {
			return nil
		}

		delete(all, id)
	} else {
		all[id] = *p
		redact.Add(p.Secret)
	}

	return b.savePresets(all)
}

/*
 * SetClient keeps a client the person made by hand for a server elsewhere.
 * It is given for the server's address as it is now: an address changed
 * later is not sent it. The same client given again for the same address
 * (a new port, a new secret) stays bound to the service it was used with
 * and keeps its secret unless a new one is given; another client, or the
 * same for another address, starts unbound, with only the secret given.
 */
func (g *Gateway) SetClient(id string, p mcpauth.Preset) error {
	s, ok := g.Book.Get(id)

	switch {
	case !ok:
		return fmt.Errorf("there is no integration %s", id)
	case s.Transport != "http":
		return fmt.Errorf("%s runs on this computer and has nothing to sign in to", s.Title)
	}

	p.Issuer, p.Server = "", s.URL

	if err := p.Check(); err != nil {
		return err
	}

	if vault.Active() == nil {
		return ErrNotSealed
	}

	err := g.Book.changePreset(id, func(all map[string]mcpauth.Preset) bool {
		if was, there := all[id]; there && was.ClientID == p.ClientID && was.Server == p.Server {
			p.Issuer = was.Issuer

			// No new secret typed: the kept one stays (the card never shows it to retype).
			if p.Secret == "" {
				p.Secret = was.Secret
			}
		}

		return true
	}, &p)
	if err != nil {
		return err
	}

	g.mu.Lock()
	delete(g.refused, id)
	g.mu.Unlock()

	g.note(id, "own sign-in client set", "", "client "+p.ClientID+", answers at "+p.Redirect())

	return nil
}

// DropClient stops using the client given by hand; a sign-in it made stays until signed out.
func (g *Gateway) DropClient(id string) error {
	if _, there := g.Book.Preset(id); !there {
		return nil
	}

	if err := g.Book.changePreset(id, func(map[string]mcpauth.Preset) bool { return true }, nil); err != nil {
		return err
	}

	g.note(id, "own sign-in client removed", "", "")

	return nil
}

/*
 * bindClient writes, after the first sign-in with a client given by hand,
 * which sign-in service it belongs to: only while it is still the client
 * that signed in, and only when nothing was written before.
 */
func (b *Book) bindClient(id string, grant mcpauth.Grant) error {
	if !grant.Preset {
		return nil
	}

	var bound mcpauth.Preset

	return b.changePreset(id, func(all map[string]mcpauth.Preset) bool {
		p, ok := all[id]
		if !ok || p.ClientID != grant.ClientID || p.Issuer != "" {
			return false
		}

		bound = p
		bound.Issuer = grant.Issuer

		return true
	}, &bound)
}

// ownClient is the card's view of a client given by hand.
func (g *Gateway) ownClient(id string) *OwnClient {
	p, ok := g.Book.Preset(id)
	if !ok {
		return nil
	}

	return &OwnClient{ClientID: p.ClientID, Redirect: p.Redirect(), Secret: p.Secret != "", Issuer: p.Issuer}
}
