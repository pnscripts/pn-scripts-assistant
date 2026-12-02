package mcp

import (
	"context"
	"errors"
	"time"

	"pn-scripts-assistant/internal/brain/progress"
)

/*
 * The gateway's side of a server's page (elicit.go): the request waits on
 * the server's card in Integrations, with the whole address and its host
 * set apart, and the address goes to the person's own browser only on their
 * yes there. The address is the window's only (PageAsked), like a sign-in's.
 */

// HowLongAPageWaits is how long a server's page waits for the person's answer.
var HowLongAPageWaits = 5 * time.Minute

// MostPageMessage is how much of a server's reason the card shows.
const MostPageMessage = 300

type pageAsk struct {
	page    PageAddress
	message string
	answer  chan string
	done    chan struct{} // closed when nobody waits for the answer any more
}

// ErrNoBrowser is a page the browser could not be asked to open.
var ErrNoBrowser = errors.New("the browser could not be opened; copy the address from the card instead")

// PageAsk is a page a server waits to have opened, as the window shows it.
type PageAsk struct {
	PageAddress

	// Message is the server's reason: its own words, shown as such.
	Message string `json:"message"`
}

/*
 * askerFor puts a server's page on its card and waits for the person. An
 * address that may not be opened is declined without asking; a second page
 * while one waits is cancelled (one card at a time per server).
 */
func (g *Gateway) askerFor(s Server) Asker {
	return func(ctx context.Context, p PageRequest) string {
		page, err := CheckPageAddress(p.Address, !s.Remote())
		if err != nil {
			g.note(s.ID, "page not shown", "", err.Error())

			return Declined
		}

		a := &pageAsk{page: page, message: shownText(p.Message, MostPageMessage), answer: make(chan string, 1), done: make(chan struct{})}

		g.mu.Lock()
		if g.pages == nil {
			g.pages = map[string]*pageAsk{}
		}

		if g.pages[s.ID] != nil {
			g.mu.Unlock()
			g.note(s.ID, "page not shown", "", "another page of this server waits for an answer")

			return Cancelled
		}

		g.pages[s.ID] = a
		g.mu.Unlock()

		defer func() {
			g.mu.Lock()
			close(a.done)
			if g.pages[s.ID] == a {
				delete(g.pages, s.ID)
			}
			g.mu.Unlock()
		}()

		g.note(s.ID, "asks to open a page", "", "at "+page.Host)

		progress.DetailForIn(ctx,
			s.Title+" asks you to open a page of its own: its card in Integrations shows the address",
			s.Title+" ви моли да отворите негова страница: картата му в Интеграции показва адреса")

		wait := time.NewTimer(HowLongAPageWaits)
		defer wait.Stop()

		select {
		case answer := <-a.answer:
			return answer
		case <-ctx.Done():
			g.note(s.ID, "page not opened", "", "the call ended first")
		case <-wait.C:
			g.note(s.ID, "page not opened", "", "nobody answered in time")
		}

		return Cancelled
	}
}

// PageAsked is the page a server waits to have opened, for the window only.
func (g *Gateway) PageAsked(id string) (PageAsk, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	a := g.pages[id]
	if a == nil {
		return PageAsk{}, false
	}

	return PageAsk{PageAddress: a.page, Message: a.message}, true
}

/*
 * OpenPage opens a server's page after the person's yes on the card that
 * showed shown: a page asked for since has another address, unseen.
 */
func (g *Gateway) OpenPage(id, shown string) error {
	// Taken off the card before the browser is asked (found by the review:
	// two presses, or the wait running out in between, opened it twice or
	// after the server was told no), and put back if the browser fails.
	g.mu.Lock()
	a := g.pages[id]

	switch {
	case a == nil:
		g.mu.Unlock()

		return errors.New("this server is not waiting for a page to be opened")
	case shown != a.page.Address:
		g.mu.Unlock()

		return errors.New("the server asked for another page since its card was drawn; look at the address again")
	}

	delete(g.pages, id)
	g.mu.Unlock()

	if g.Open == nil || !g.Open(a.page.Address) {
		// Back on the card only while somebody still waits for it (found by
		// the second review: a wait that ran out meanwhile left a card no
		// call would ever hear).
		g.mu.Lock()
		select {
		case <-a.done:
		default:
			if g.pages[id] == nil {
				g.pages[id] = a
			}
		}
		g.mu.Unlock()

		return ErrNoBrowser
	}

	g.answerPage(id, a, Accepted)
	g.note(id, "page opened", "", "at "+a.page.Host)

	return nil
}

// DeclinePage says no to a server's page.
func (g *Gateway) DeclinePage(id string) {
	g.mu.Lock()
	a := g.pages[id]
	g.mu.Unlock()

	if a != nil {
		g.answerPage(id, a, Declined)
		g.note(id, "page declined", "", "at "+a.page.Host)
	}
}

// answerPage answers once and takes the card down at once.
func (g *Gateway) answerPage(id string, a *pageAsk, answer string) {
	g.mu.Lock()
	if g.pages[id] == a {
		delete(g.pages, id)
	}
	g.mu.Unlock()

	select {
	case a.answer <- answer:
	default:
	}
}

// dropPage cancels a page waiting on a server that stops.
func (g *Gateway) dropPage(id string) {
	g.mu.Lock()
	a := g.pages[id]
	g.mu.Unlock()

	if a != nil {
		g.answerPage(id, a, Cancelled)
	}
}
