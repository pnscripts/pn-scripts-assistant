package server

import (
	"net/http"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/mcp"
	"pn-scripts-assistant/internal/brain/pair"
)

/*
 * The System screen (interface 2.0, step 8). Switching a connection with
 * another program on, approving it, bringing one in, giving it a secret or
 * writing one by hand is the window's (ADR 0009, the owner's rule of
 * 07.12.2026: only the window switches groups and integrations). Before
 * this, /api/integrations/ was refused to a device elsewhere but open to
 * any program on this computer: one could read a card's fingerprint from
 * GET /api/integrations, approve it and start it. The screen itself is
 * read by the window, by a program here and by a paired phone.
 */
func TestTheConnectionsAreTheWindowsOwn(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")
	phone := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	for _, path := range []string{
		"/api/integrations/files/approve", "/api/integrations/files/activate", "/api/integrations/files/deactivate",
		"/api/integrations/files/secret", "/api/integrations/files/grant", "/api/integrations/import", "/api/integrations/own",
	} {
		*got = false

		if w := askWith(s, "POST", path, here, "", nil); w.Code != http.StatusForbidden || *got {
			t.Errorf("another program here: POST %s gave %d (reached %v)", path, w.Code, *got)
		}

		*got = false

		if askWith(s, "POST", path, here, "", windowKey); !*got {
			t.Errorf("the window did not reach POST %s", path)
		}

		*got = false

		if askWith(s, "POST", path, "192.168.1.9:4000", "", phone); *got {
			t.Errorf("a paired phone reached POST %s", path)
		}
	}

	for _, set := range []func(*http.Request){nil, windowKey} {
		*got = false

		if askWith(s, "GET", "/api/system", here, "", set); !*got {
			t.Error("the System screen is not read here")
		}
	}

	*got = false

	if askWith(s, "GET", "/api/system", "192.168.1.9:4000", "", phone); !*got {
		t.Error("a paired phone cannot read the System screen")
	}
}

// What the screen is given, through the real server.
func TestTheSystemScreenAnswers(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	ts, _, _ := newServer(t)

	var d struct {
		Groups []struct {
			ID     string `json:"id"`
			Givers []struct {
				BG string `json:"bg"`
			} `json:"givers"`
		} `json:"groups"`
		Profiles struct {
			Shown []struct {
				Key string `json:"key"`
			} `json:"shown"`
			Count int `json:"count"`
		} `json:"profiles"`
		Connections []any `json:"connections"`
		Models      []struct {
			Task  string `json:"task"`
			Where string `json:"where"`
		} `json:"models"`
	}

	getJSON(t, ts.URL+"/api/system", &d)

	if len(d.Groups) != 9 || len(d.Profiles.Shown) < 7 || d.Profiles.Count != 30 || d.Connections == nil || len(d.Models) != 4 {
		t.Fatalf("answered %+v", d)
	}

	tasks := ""
	for _, m := range d.Models {
		tasks += m.Task + " "
	}

	if tasks != "talk documents code pictures " {
		t.Errorf("tasks %q", tasks)
	}
}

/*
 * Review of step 8: a device elsewhere reads what is on, never what a yes
 * or a bringing in is posted with (fingerprints, keys) nor what a waiting
 * connection would run: it cannot use them, and they are not its to see.
 */
func TestADeviceElsewhereReadsNoTokensOfTheSystemScreen(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	s := plain(t, config.ReachNetwork)
	s.Handler()

	if err := s.brain.Integrations.AddOwn(mcp.Server{ID: "tool", Title: "tool", Transport: "stdio",
		Command: []string{"node", "server.js"}, Env: map[string]string{"A": "b"}}); err != nil {
		t.Fatal(err)
	}

	code, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")
	phone := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	away := askWith(s, "GET", "/api/system", "192.168.1.9:4000", "", phone)
	if away.Code != http.StatusOK {
		t.Fatalf("phone: %d %s", away.Code, away.Body.String())
	}

	for _, leak := range []string{`"shown":"`, `"command"`, `"settings"`, `server.js`} {
		if strings.Contains(away.Body.String(), leak) {
			t.Errorf("a device elsewhere reads %s: %s", leak, away.Body.String())
		}
	}

	window := askWith(s, "GET", "/api/system", here, "", windowKey)
	if !strings.Contains(window.Body.String(), `"shown":"`) || !strings.Contains(window.Body.String(), "server.js") {
		t.Errorf("the window does not read what a yes is for: %s", window.Body.String())
	}
}
