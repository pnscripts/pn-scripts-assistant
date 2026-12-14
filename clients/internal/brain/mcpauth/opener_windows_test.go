//go:build windows

package mcpauth_test

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/mcpauth"
	"pn-scripts-assistant/internal/brain/mcpauth/authtest"
	"pn-scripts-assistant/internal/brain/window"
)

/*
 * The sign-in address reaches a real browser on Windows whole, through the
 * opener the program uses for it (window.OpenInBrowser: rundll32's URL
 * handler, never "cmd /c start", which cuts an address at its first & and
 * runs the rest). The browser opens the stand-in sign-in service's page,
 * follows its redirect back to the loopback address, and the sign-in
 * finishes: the state, the PKCE challenge, the resource and the scope all
 * arrived as they were sent.
 *
 * It opens a browser on the machine it runs on, so it runs only where
 * PN_TEST_WINDOWS_OPENER=1 says that is wanted: ci.yml, job "The Windows
 * window opens".
 */
func TestTheWindowsBrowserTakesTheSignInAddressWhole(t *testing.T) {
	if os.Getenv("PN_TEST_WINDOWS_OPENER") != "1" {
		t.Skip("opens the browser of the machine it runs on; PN_TEST_WINDOWS_OPENER=1 runs it (CI)")
	}

	/*
	 * The browser this opens keeps running, and keeps files open in the
	 * scratch account the test binary has (its profile is under
	 * LOCALAPPDATA there), inside go's own work folder: go then cannot
	 * remove that folder and fails the run after the test passed. So the
	 * browser is ended when the test ends; on CI it is the runner's only
	 * one.
	 */
	t.Cleanup(func() {
		_ = exec.Command("taskkill", "/IM", "msedge.exe", "/F", "/T").Run()
		time.Sleep(2 * time.Second)
	})

	s := authtest.New(t)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	c := mcpauth.NewClient("PN Scripts Assistant")

	plan, err := c.Discover(ctx, s.Endpoint())
	if err != nil {
		t.Fatalf("discover: %v", err)
	}

	// Scopes with a space and a colon, and a resource with a path: an
	// address with every character a shell or a handler could take apart.
	plan.Scope = "files:read files:write"

	flow, err := c.Begin(ctx, plan, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}

	defer flow.Cancel()

	sent, _ := url.Parse(flow.URL)

	if strings.Count(flow.URL, "&") < 6 || !strings.Contains(flow.URL, "%3A") || !strings.Contains(flow.URL, "+") {
		t.Fatalf("the address does not carry what is to be proved: %s", flow.URL)
	}

	if !window.OpenInBrowser(flow.URL) {
		t.Fatal("the opener did not start")
	}

	grant, err := flow.Wait(ctx)
	if err != nil {
		t.Fatalf("the sign-in through the browser: %v", err)
	}

	if grant.Access == "" || grant.Resource != s.Endpoint() {
		t.Fatalf("grant: %+v", grant)
	}

	var got url.Values

	s.Seen(func() {
		if len(s.AuthAsks) > 0 {
			got = s.AuthAsks[0]
		}
	})

	for _, k := range []string{"response_type", "client_id", "redirect_uri", "code_challenge", "code_challenge_method", "state", "resource", "scope"} {
		if got.Get(k) != sent.Query().Get(k) {
			t.Errorf("%s reached the sign-in page as %q, sent %q", k, got.Get(k), sent.Query().Get(k))
		}
	}

	t.Logf("signed in through the browser: %d parts of the address arrived whole", len(got))
}
