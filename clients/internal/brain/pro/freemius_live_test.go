package pro

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

/*
 * What the real Freemius API answered on 18.12.2026, 19:01 to 19:02 UTC,
 * asked by hand with a made-up key and computer for this product (48856):
 * the bodies are as it sent them, with the made-up key and computer put
 * back as the test's own. The stand-in answers as its reference says; these
 * are what it really says, and the program must read them the same way.
 *
 * Two of them the reference does not list, and the program read them as a
 * check that did not get through: a deactivation with a key Freemius does
 * not know (403 license_not_found) kept the key here and asked the person to
 * remove it "anyway", and a check of an install that is not this product's
 * (403 unauthorized_install_access) kept Pro going for two weeks as if
 * Freemius were down.
 */
var liveAnswers = map[string]struct {
	status int
	body   string
}{
	"activate unknown key":             {400, `{"path":":\/plugins\/plugin_id\/licenses\/activate.json","error":{"type":"InvalidArgument","message":"Invalid license key.","code":"invalid_license_key","http":400,"timestamp":"Fri, 18 Dec 2026 19:01:40 +0000"},"request":{"uid":"MACHINE","license_key":"KEY","title":"probe","version":"1.6.0","plugin_id":"48856"}}`},
	"check install of another product": {403, `{"path":":\/plugins\/plugin_id\/installs\/install_id\/license.json","error":{"type":"AccessForbidden","message":"Plugin [48856] not authorized to access Install [1234567].","code":"unauthorized_install_access","http":403,"timestamp":"Fri, 18 Dec 2026 19:01:41 +0000"},"request":{"uid":"MACHINE","license_key":"KEY","plugin_id":"48856","install_id":"1234567"}}`},
	"check no such install":            {404, `{"path":":\/plugins\/plugin_id\/installs\/install_id\/license.json","error":{"type":"ItemNotFound","message":"Install 0 not found.","code":"install_not_found","http":404,"timestamp":"Fri, 18 Dec 2026 19:02:15 +0000"},"request":{"uid":"MACHINE","license_key":"KEY","plugin_id":"48856","install_id":"0"}}`},
	"deactivate unknown key":           {403, `{"path":":\/plugins\/plugin_id\/licenses\/deactivate.json","error":{"type":"AccessForbidden","message":"Invalid license key.","code":"license_not_found","http":403,"timestamp":"Fri, 18 Dec 2026 19:01:42 +0000"},"request":{"uid":"MACHINE","install_id":1234567,"license_key":"KEY","plugin_id":"48856"}}`},
}

// liveFreemius answers every call with the recorded answer named.
func liveFreemius(t *testing.T, name string) *httptest.Server {
	t.Helper()

	a, ok := liveAnswers[name]
	if !ok {
		t.Fatalf("no recorded answer %q", name)
	}

	body := strings.NewReplacer("MACHINE", machine, "KEY", testKey).Replace(a.body)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	return srv
}

func TestTheRealAPIsNoesAreRead(t *testing.T) {
	ctx := context.Background()

	for _, c := range []struct {
		answer string
		call   func(*Client) error
		why    string
	}{
		{"activate unknown key", func(c *Client) error { _, err := c.Activate(ctx, machine, testKey, "x"); return err }, WhyKey},
		{"check install of another product", func(c *Client) error { _, err := c.Check(ctx, machine, testKey, 1234567); return err }, WhyRemoved},
		{"check no such install", func(c *Client) error { _, err := c.Check(ctx, machine, testKey, 1); return err }, WhyRemoved},
		{"deactivate unknown key", func(c *Client) error { return c.Deactivate(ctx, machine, testKey, 1234567) }, WhyKey},
	} {
		err := c.call(client(liveFreemius(t, c.answer)))

		r, ok := IsRefusal(err)
		if !ok || r.Why != c.why {
			t.Errorf("%s: read as %v (refusal %v), want Freemius saying no (%s)", c.answer, err, ok, c.why)

			continue
		}

		// Freemius sends the key back in its answer: the program's words
		// about it never do.
		if strings.Contains(err.Error(), testKey) {
			t.Errorf("%s: the key is in %q", c.answer, err)
		}
	}
}

// Removing a key Freemius no longer knows frees nothing there and needs no
// "remove anyway": the key is gone here and Pro is off.
func TestRemovingAKeyTheRealAPIDoesNotKnowSucceeds(t *testing.T) {
	k, _, _ := activated(t)
	k.Client.Base = liveFreemius(t, "deactivate unknown key").URL

	st, err := k.Deactivate(context.Background(), false)
	if err != nil || st.State != Free || st.Pro {
		t.Fatalf("%+v %v", st, err)
	}
}

// An install Freemius says is not this product's is not this computer's
// place any more: Pro ends now, not after two weeks of "no internet".
func TestAnInstallTheRealAPIDisownsEndsPro(t *testing.T) {
	k, _, _ := activated(t)
	k.Client.Base = liveFreemius(t, "check install of another product").URL

	st, err := k.Check(context.Background())
	if err == nil {
		t.Fatal("no error from a refused check")
	}

	if st.Pro || st.State != Ended || st.Why != WhyRemoved {
		t.Fatalf("%+v %v", st, err)
	}
}
