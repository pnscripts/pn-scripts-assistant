package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// pageGateway is a gateway with one approved server on this computer that
// asks for a page in the given way, and a browser that records what it opens.
func pageGateway(t *testing.T, how string, page map[string]any) (*Gateway, *pageServer, func() []string) {
	t.Helper()

	s := newPageServer(t, how, page)

	g, _ := gateway(t)

	var mu sync.Mutex

	var opened []string

	g.Open = func(address string) bool {
		mu.Lock()
		opened = append(opened, address)
		mu.Unlock()

		return true
	}

	if err := g.AddOwn(Server{ID: "pages", Title: "Pages", Transport: "http", URL: s.srv.URL}); err != nil {
		t.Fatal(err)
	}

	if _, err := g.Approve("pages", nil); err != nil {
		t.Fatal(err)
	}

	if _, err := g.Activate(context.Background(), "pages"); err != nil {
		t.Fatal(err)
	}

	return g, s, func() []string {
		mu.Lock()
		defer mu.Unlock()

		return append([]string(nil), opened...)
	}
}

type called struct {
	out string
	err error
}

func callEcho(t *testing.T, g *Gateway) chan called {
	t.Helper()

	echo, ok := g.Registry.Get("mcp_pages_echo")
	if !ok {
		t.Fatal("no tool")
	}

	done := make(chan called, 1)

	go func() {
		out, err := echo.Execute(context.Background(), json.RawMessage(`{"text":"hi"}`))
		done <- called{out, err}
	}()

	return done
}

func waitCall(t *testing.T, done chan called) called {
	t.Helper()

	select {
	case c := <-done:
		return c
	case <-time.After(15 * time.Second):
		t.Fatal("the call never ended")
	}

	return called{}
}

/*
 * The page waits on the server's card: the list says only that it waits,
 * the window reads the address, nothing is opened before the yes, an
 * address the card did not show is not opened, and the yes opens exactly
 * the address shown and lets the server go on.
 */
func TestAPageIsOpenedOnlyOnAYesToTheAddressShown(t *testing.T) {
	for _, how := range []string{"stream", "rounds"} {
		g, _, opened := pageGateway(t, how, aPage)

		done := callEcho(t, g)

		waitFor(t, "the card", func() bool { return viewOf(g, "pages").AsksToOpen })

		raw, _ := json.Marshal(g.List())
		if strings.Contains(string(raw), "pages.example") {
			t.Errorf("%s: the address is in the list", how)
		}

		ask, ok := g.PageAsked("pages")
		if !ok || ask.Address != aPage["url"] || ask.Host != "pages.example" || ask.Message != aPage["message"] || ask.Lookalike {
			t.Fatalf("%s: the card shows %+v", how, ask)
		}

		time.Sleep(100 * time.Millisecond)

		if len(opened()) != 0 {
			t.Fatalf("%s: opened before the yes", how)
		}

		if err := g.OpenPage("pages", "https://elsewhere.example/"); err == nil || len(opened()) != 0 {
			t.Errorf("%s: an address the card did not show was opened", how)
		}

		if err := g.OpenPage("pages", ask.Address); err != nil {
			t.Fatal(err)
		}

		c := waitCall(t, done)
		if c.err != nil || !strings.Contains(c.out, "answered accept") {
			t.Errorf("%s: the call came back with %q %v", how, c.out, c.err)
		}

		if got := opened(); len(got) != 1 || got[0] != aPage["url"] {
			t.Errorf("%s: opened %v", how, got)
		}

		if viewOf(g, "pages").AsksToOpen {
			t.Errorf("%s: the card stayed", how)
		}

		if err := g.OpenPage("pages", ask.Address); err == nil {
			t.Errorf("%s: opened again with nothing waiting", how)
		}
	}
}

// No is told to the server, and nothing is opened.
func TestNoToAPageIsToldAndNothingOpens(t *testing.T) {
	g, _, opened := pageGateway(t, "stream", aPage)

	done := callEcho(t, g)

	waitFor(t, "the card", func() bool { return viewOf(g, "pages").AsksToOpen })

	g.DeclinePage("pages")

	if c := waitCall(t, done); c.err != nil || !strings.Contains(c.out, "answered decline") {
		t.Errorf("the call came back with %q %v", c.out, c.err)
	}

	if len(opened()) != 0 {
		t.Error("something was opened")
	}
}

// Nobody answers: the page is given up in time, and stopping the server takes the card down.
func TestAPageNobodyAnswersEnds(t *testing.T) {
	was := HowLongAPageWaits
	HowLongAPageWaits = 300 * time.Millisecond

	t.Cleanup(func() { HowLongAPageWaits = was })

	g, _, _ := pageGateway(t, "stream", aPage)

	if c := waitCall(t, callEcho(t, g)); c.err != nil || !strings.Contains(c.out, "answered cancel") {
		t.Errorf("the call came back with %q %v", c.out, c.err)
	}

	HowLongAPageWaits = time.Minute

	done := callEcho(t, g)

	waitFor(t, "the card", func() bool { return viewOf(g, "pages").AsksToOpen })

	g.Deactivate("pages")

	if _, ok := g.PageAsked("pages"); ok {
		t.Error("the card stayed after the server stopped")
	}

	waitCall(t, done)
}

// An address that may not be opened never reaches a card: declined at once.
func TestAPageThatMayNotBeOpenedIsDeclinedUnseen(t *testing.T) {
	g, _, opened := pageGateway(t, "stream", map[string]any{"mode": "url", "elicitationId": "e-2",
		"url": "javascript:alert(1)", "message": "Click"})

	if c := waitCall(t, callEcho(t, g)); c.err != nil || !strings.Contains(c.out, "answered decline") {
		t.Errorf("the call came back with %q %v", c.out, c.err)
	}

	if _, ok := g.PageAsked("pages"); ok || len(opened()) != 0 {
		t.Error("a script address was put before the person")
	}
}

// A refusal until a page is visited: the model is told to wait for the person, the call is not repeated.
func TestARefusalTellsTheModelToWaitForThePerson(t *testing.T) {
	g, s, opened := pageGateway(t, "refuse", aPage)

	done := callEcho(t, g)

	waitFor(t, "the card", func() bool { return viewOf(g, "pages").AsksToOpen })

	ask, _ := g.PageAsked("pages")

	if err := g.OpenPage("pages", ask.Address); err != nil {
		t.Fatal(err)
	}

	c := waitCall(t, done)
	if c.err == nil || !strings.Contains(c.err.Error(), "call the tool again when they say they are done") {
		t.Errorf("the model was told %v", c.err)
	}

	s.mu.Lock()
	calls := len(s.calls)
	s.mu.Unlock()

	if calls != 1 || len(opened()) != 1 {
		t.Errorf("%d calls, %d opened", calls, len(opened()))
	}
}

// One card per server at a time: a second page while one waits is cancelled, not stacked.
func TestOnePageAtATimePerServer(t *testing.T) {
	g, _, _ := pageGateway(t, "stream", aPage)

	ask := g.askerFor(Server{ID: "pages", Title: "Pages", Transport: "http", URL: "http://127.0.0.1:1/"})

	first := make(chan string, 1)

	go func() { first <- ask(context.Background(), PageRequest{Address: "https://one.example/"}) }()

	waitFor(t, "the first card", func() bool { _, ok := g.PageAsked("pages"); return ok })

	second, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()

	if got := ask(second, PageRequest{Address: "https://two.example/"}); got != Cancelled || second.Err() != nil {
		t.Errorf("the second page was answered %s after waiting", got)
	}

	if a, _ := g.PageAsked("pages"); a.Host != "one.example" {
		t.Errorf("the card now shows %s", a.Host)
	}

	g.DeclinePage("pages")

	select {
	case got := <-first:
		if got != Declined {
			t.Errorf("the first page was answered %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Error("the first page was never answered")
	}
}

// Review 8 and 9: two yeses open the page once; the card shows the address as the server wrote it,
// and the reason without invisible direction marks.
func TestAPageOpensOnceAndReadsAsWritten(t *testing.T) {
	g, _, opened := pageGateway(t, "stream", aPage)

	ask := g.askerFor(Server{ID: "pages", Title: "Pages", Transport: "http", URL: "http://127.0.0.1:1/"})

	answered := make(chan string, 1)

	go func() {
		answered <- ask(context.Background(), PageRequest{Address: "https://пример.example/път?a=б", Message: "Open \u202eevil\u202c this"})
	}()

	waitFor(t, "the card", func() bool { _, ok := g.PageAsked("pages"); return ok })

	shown, _ := g.PageAsked("pages")

	if shown.Address != "https://пример.example/път?a=б" || !shown.Lookalike || strings.ContainsRune(shown.Message, '\u202e') {
		t.Errorf("the card shows %+v", shown)
	}

	// A browser slow to come up: the second press lands while it does.
	quick := g.Open
	g.Open = func(address string) bool {
		time.Sleep(200 * time.Millisecond)

		return quick(address)
	}

	var wg sync.WaitGroup

	for i := 0; i < 2; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()
			g.OpenPage("pages", shown.Address)
		}()
	}

	wg.Wait()

	if got := <-answered; got != Accepted || len(opened()) != 1 {
		t.Errorf("answered %s, opened %d times", got, len(opened()))
	}
}

// Second review: a browser that fails puts the page back only while somebody still waits for it.
func TestAFailedBrowserLeavesNoCardNobodyWaitsFor(t *testing.T) {
	g, _, _ := pageGateway(t, "stream", aPage)

	var mu sync.Mutex

	works := false
	g.Open = func(string) bool {
		mu.Lock()
		defer mu.Unlock()

		return works
	}

	ask := g.askerFor(Server{ID: "pages", Title: "Pages", Transport: "http", URL: "http://127.0.0.1:1/"})

	waiting, stop := context.WithCancel(context.Background())
	answered := make(chan string, 1)

	go func() { answered <- ask(waiting, PageRequest{Address: "https://one.example/"}) }()

	waitFor(t, "the card", func() bool { _, ok := g.PageAsked("pages"); return ok })

	if err := g.OpenPage("pages", "https://one.example/"); !errors.Is(err, ErrNoBrowser) {
		t.Fatalf("a failed browser: %v", err)
	}

	if _, ok := g.PageAsked("pages"); !ok {
		t.Fatal("the card was not put back while the call waits")
	}

	// The call ends while the browser is being asked: nothing put back.
	g.Open = func(string) bool {
		stop()
		<-answered

		return false
	}

	if err := g.OpenPage("pages", "https://one.example/"); !errors.Is(err, ErrNoBrowser) {
		t.Fatalf("a failed browser: %v", err)
	}

	if _, ok := g.PageAsked("pages"); ok {
		t.Error("a card nobody waits for was put back")
	}
}
