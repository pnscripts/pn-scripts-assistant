package mcpauth

import (
	"context"
	"errors"
	"sync"
	"time"
)

// RefreshAhead is how long before its end a token is renewed.
const RefreshAhead = time.Minute

/*
 * Session holds one server's grant while it is used: the token goes to that
 * server's address and nowhere else, is renewed before it ends, and every
 * renewal is kept through save (which seals it).
 */
type Session struct {
	c    *Client
	save func(old, next Grant) error

	mu    sync.Mutex
	grant Grant
}

/*
 * NewSession uses a grant; save keeps each renewal (nil keeps nothing). It
 * is given the grant renewed as well as the new one, so a renewal by a
 * session that is no longer current (signed out, or signed in anew since)
 * can be dropped instead of written over what is current.
 */
func NewSession(c *Client, g Grant, save func(old, next Grant) error) *Session {
	return &Session{c: c, grant: g, save: save}
}

// Grant is the grant as it stands.
func (s *Session) Grant() Grant {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.grant
}

/*
 * TokenFor is the token for a request to target, which must be the very
 * address the grant was made for: not another path, port, scheme or host
 * spelling. A token near its end is renewed first.
 */
func (s *Session) TokenFor(ctx context.Context, target string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if target != s.grant.Server {
		return "", refuse("elsewhere", "")
	}

	if !s.grant.Expires.IsZero() && time.Until(s.grant.Expires) < RefreshAhead && s.grant.Refresh != "" {
		if err := s.renew(ctx); err != nil {
			if errors.Is(err, ErrSignIn) || time.Now().After(s.grant.Expires) {
				return "", err
			}
			// Not reachable now and not yet over: the old one is still good.
		}
	}

	return s.grant.Access, nil
}

/*
 * Renew is called when the server refused the token used: renewed once,
 * unless somebody else already did. ErrSignIn when it cannot be.
 */
func (s *Session) Renew(ctx context.Context, used string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if used != s.grant.Access {
		return nil
	}

	return s.renew(ctx)
}

func (s *Session) renew(ctx context.Context) error {
	old := s.grant

	next, err := s.c.Refresh(ctx, old)
	if err != nil {
		return err
	}

	s.grant = next

	if s.save != nil {
		return s.save(old, next)
	}

	return nil
}
