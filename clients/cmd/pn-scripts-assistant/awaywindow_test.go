package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/away"
	"pn-scripts-assistant/internal/brain/finder"
)

/*
 * The window that asks which brain to open ends once the person has
 * answered. It used to end only when the person closed it: in a window of
 * its own that left "Noted, it opens now" on the screen while nothing
 * opened, and where the page fell back to the system browser (Windows
 * without a working WebView2) closing the tab ends nothing, so the program
 * waited for ever, invisibly, holding the choice it had been given.
 */
func TestTheAskWindowEndsOnceAnswered(t *testing.T) {
	srv, err := away.NewAsk([]finder.Brain{{Path: "/home/you/brain", ID: "1", Facts: 3}}, "x")
	if err != nil {
		t.Fatal(err)
	}

	closed := make(chan struct{})
	wasOpen, wasClose, wasPause := windowOpen, windowClose, answeredPause
	t.Cleanup(func() { windowOpen, windowClose, answeredPause = wasOpen, wasClose, wasPause })

	answeredPause = 0
	windowClose = func() {
		select {
		case <-closed:
		default:
			close(closed)
		}
	}

	// The stand-in window answers as the page would, then waits to be
	// closed, as a browser tab cannot tell anyone it was closed.
	windowOpen = func(url, _ string, _, _ int) error {
		page, err := http.Get(url)
		if err != nil {
			return err
		}

		body := make([]byte, 64<<10)
		n, _ := page.Body.Read(body)
		page.Body.Close()

		token := between(string(body[:n]), `name="pn-away" content="`, `"`)

		req, _ := http.NewRequest("POST", url+"choose", strings.NewReader(`{"index":0}`))
		req.Header.Set("X-PN-Away", token)

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Errorf("choosing: %d", resp.StatusCode)
		}

		<-closed

		return nil
	}

	ended := make(chan struct{})

	go func() {
		showAway(srv, 720, 560)
		close(ended)
	}()

	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the window was answered and never ended")
	}

	if srv.Chosen() != "/home/you/brain" {
		t.Errorf("chosen %q", srv.Chosen())
	}

	// Ended means ended: the window's address answers nothing any more.
	if resp, err := http.Get(srv.URL()); err == nil {
		resp.Body.Close()
		t.Error("the window's address still answers after it ended")
	}
}

func between(s, from, to string) string {
	i := strings.Index(s, from)
	if i < 0 {
		return ""
	}

	s = s[i+len(from):]

	if j := strings.Index(s, to); j >= 0 {
		return s[:j]
	}

	return s
}

/*
 * Review 4.3: where the page is in the system browser, a tab closed
 * without an answer tells nobody, and the program waited for ever with
 * nothing on the screen. The page says it is still open every few
 * seconds; when it has stopped saying so for long enough, the window is
 * ended as if closed (no answer: nothing chosen, nothing changed). A
 * window of the program's own is closed only by the person.
 */
func TestAClosedBrowserTabEndsTheWindow(t *testing.T) {
	for _, inBrowser := range []bool{true, false} {
		srv, err := away.NewAsk([]finder.Brain{{Path: "/home/you/brain", ID: "1", Facts: 3}}, "x")
		if err != nil {
			t.Fatal(err)
		}

		closed := make(chan struct{})
		wasOpen, wasClose, wasIn, wasLost, wasTick := windowOpen, windowClose, windowInBrowser, beatsLost, beatsLooked
		t.Cleanup(func() {
			windowOpen, windowClose, windowInBrowser, beatsLost, beatsLooked = wasOpen, wasClose, wasIn, wasLost, wasTick
		})

		beatsLost, beatsLooked = 300*time.Millisecond, 20*time.Millisecond
		windowInBrowser = func() bool { return inBrowser }

		var once bool
		windowClose = func() {
			if !once {
				once = true
				close(closed)
			}
		}

		// The page loads, beats once, and the tab is closed.
		windowOpen = func(url, _ string, _, _ int) error {
			page, err := http.Get(url)
			if err != nil {
				return err
			}

			body := make([]byte, 64<<10)
			n, _ := page.Body.Read(body)
			page.Body.Close()

			req, _ := http.NewRequest("POST", url+"beat", nil)
			req.Header.Set("X-PN-Away", between(string(body[:n]), `name="pn-away" content="`, `"`))

			if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusOK {
				t.Errorf("the beat was not taken: %v %v", err, resp)
			}

			select {
			case <-closed:
			case <-time.After(3 * time.Second):
			}

			return nil
		}

		start := time.Now()
		showAway(srv, 720, 560)

		took := time.Since(start)
		if inBrowser && took > 2*time.Second {
			t.Errorf("in the browser, a closed tab kept the window %v", took)
		}

		if !inBrowser && took < 2*time.Second {
			t.Errorf("a window of its own was ended by the program after %v", took)
		}

		if srv.Chosen() != "" || srv.StartAgain() {
			t.Error("a closed tab chose something")
		}
	}
}

/*
 * Review 5.2: the silence was measured by the clock, which goes on
 * through sleep: a computer asleep longer than the wait ended the window
 * on its first look after waking, with the tab open and beating again.
 * Silence is counted in the window's own looks, which do not pile up
 * while asleep.
 */
func TestSleepDoesNotEndTheWindow(t *testing.T) {
	srv, err := away.NewAsk([]finder.Brain{{Path: "/home/you/brain", ID: "1", Facts: 3}}, "x")
	if err != nil {
		t.Fatal(err)
	}

	wasOpen, wasClose, wasIn, wasLost, wasTick := windowOpen, windowClose, windowInBrowser, beatsLost, beatsLooked
	t.Cleanup(func() {
		windowOpen, windowClose, windowInBrowser, beatsLost, beatsLooked = wasOpen, wasClose, wasIn, wasLost, wasTick
	})

	beatsLost, beatsLooked = 300*time.Millisecond, 20*time.Millisecond
	windowInBrowser = func() bool { return true }

	// What is tested is that no clock is read: the version that read one
	// failed this test with the clock an hour ahead (a night asleep).

	ended := make(chan struct{})
	var once bool
	windowClose = func() {
		if !once {
			once = true
			close(ended)
		}
	}

	// A tab that stays open and beats every look.
	windowOpen = func(url, _ string, _, _ int) error {
		page, err := http.Get(url)
		if err != nil {
			return err
		}

		body := make([]byte, 64<<10)
		n, _ := page.Body.Read(body)
		page.Body.Close()
		token := between(string(body[:n]), `name="pn-away" content="`, `"`)

		stop := time.After(1500 * time.Millisecond)

		for {
			req, _ := http.NewRequest("POST", url+"beat", nil)
			req.Header.Set("X-PN-Away", token)

			if resp, err := http.DefaultClient.Do(req); err == nil {
				resp.Body.Close()
			}

			select {
			case <-ended:
				t.Error("an open, beating tab was ended")

				return nil
			case <-stop:
				return nil
			case <-time.After(10 * time.Millisecond):
			}
		}
	}

	showAway(srv, 720, 560)
}
