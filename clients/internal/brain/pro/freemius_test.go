package pro

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testKey = "sk_TestKey0123456789abcdefghij"

func client(srv *httptest.Server) *Client {
	return &Client{Base: srv.URL, Version: "9.9.9", HTTP: &http.Client{Timeout: 5 * time.Second}}
}

func TestActivateSendsWhatFreemiusAsksForAndNoSecret(t *testing.T) {
	f, srv := newFake(t, testKey)

	got, err := client(srv).Activate(context.Background(), machine, testKey, "PN Scripts Assistant on Linux")
	if err != nil {
		t.Fatal(err)
	}

	if got.InstallID != 901 || got.PlanID != PlanID || got.PricingID != PricingID || got.PlanName != "pro" {
		t.Errorf("activation %+v", got)
	}

	b := f.lastBody
	if b["uid"] != machine || b["license_key"] != testKey || b["title"] != "PN Scripts Assistant on Linux" || b["version"] != "9.9.9" {
		t.Errorf("activation body %v", b)
	}

	if len(b) != 4 {
		t.Errorf("the activation sent more than uid, key, title and version: %v", b)
	}

	if f.sawAuthorization {
		t.Error("an Authorization header was sent")
	}
}

func TestAnActivationForAnotherProductOrPlanIsRefused(t *testing.T) {
	for name, change := range map[string]func(*fakeFreemius){
		"product": func(f *fakeFreemius) { f.plugin = 99999 },
		"plan":    func(f *fakeFreemius) { f.plan = PlanID + 7 },
	} {
		f, srv := newFake(t, testKey)
		f.set(change)

		_, err := client(srv).Activate(context.Background(), machine, testKey, "x")
		if r, ok := IsRefusal(err); !ok || r.Why != WhyProduct {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestIDsAreReadAsNumbersOrStrings(t *testing.T) {
	f, srv := newFake(t, testKey)
	f.set(func(f *fakeFreemius) { f.plugin = "48856" })

	if _, err := client(srv).Activate(context.Background(), machine, testKey, "x"); err != nil {
		t.Errorf("plugin id as a string: %v", err)
	}

	f.set(func(f *fakeFreemius) { f.plugin = ProductID })

	if _, err := client(srv).Activate(context.Background(), machine, testKey, "x"); err != nil {
		t.Errorf("plugin id as a number: %v", err)
	}
}

func TestFreemiusErrorCodesAreRefusals(t *testing.T) {
	want := map[string]string{
		"invalid_license_key": WhyKey,
		"license_expired":     WhyExpired,
		"license_utilized":    WhyUsed,
		"license_activated":   WhyAlready,
		"license_error":       WhyRefused,
	}

	for code, why := range want {
		f, srv := newFake(t, testKey)
		f.set(func(f *fakeFreemius) { f.activateErr = code })

		_, err := client(srv).Activate(context.Background(), machine, testKey, "x")

		r, ok := IsRefusal(err)
		if !ok || r.Why != why || r.Code != code {
			t.Errorf("%s: %v", code, err)
		}
	}
}

func TestWhatIsNotANoIsNotARefusal(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"down":     func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) },
		"busy":     func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) },
		"not json": func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<html>maintenance</html>")) },
		"too long": func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte(`{"id":"` + strings.Repeat("1", MostAnswer) + `"}`))
		},
		"no code": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) },
		"unknown": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"code":"unauthorized_access"}}`))
		},
		"no answer": func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) },
	} {
		srv := httptest.NewServer(handler)

		_, err := client(srv).Check(context.Background(), machine, testKey, 5)
		srv.Close()

		if err == nil {
			t.Errorf("%s: no error", name)

			continue
		}

		if _, ok := IsRefusal(err); ok {
			t.Errorf("%s: taken as Freemius saying no: %v", name, err)
		}
	}
}

func TestACheckReadsTheLicence(t *testing.T) {
	f, srv := newFake(t, testKey)
	c := client(srv)
	date := time.Date(2027, 2, 3, 4, 5, 6, 0, time.UTC)
	f.set(func(f *fakeFreemius) { f.date = date })

	a, err := c.Activate(context.Background(), machine, testKey, "x")
	if err != nil {
		t.Fatal(err)
	}

	l, err := c.Check(context.Background(), machine, testKey, a.InstallID)
	if err != nil {
		t.Fatal(err)
	}

	if f.lastQuery["uid"] != machine || f.lastQuery["license_key"] != testKey {
		t.Errorf("check query %v", f.lastQuery)
	}

	if l.ID != 5551 || l.PlanID != PlanID || l.Expires == nil || !l.Expires.Equal(time.Date(2027, 12, 10, 12, 0, 0, 0, time.UTC)) || l.Test || !l.Date.Equal(date) {
		t.Errorf("licence %+v", l)
	}

	f.set(func(f *fakeFreemius) { f.expires, f.sandbox = "", true })

	l, err = c.Check(context.Background(), machine, testKey, a.InstallID)
	if err != nil || l.Expires != nil || !l.Test {
		t.Errorf("lifetime sandbox licence %+v %v", l, err)
	}

	f.set(func(f *fakeFreemius) { f.expires = "10.12.2027" })

	if _, err := c.Check(context.Background(), machine, testKey, a.InstallID); err == nil {
		t.Error("an end date that cannot be read was taken")
	}
}

func TestACheckRefusesAnAnswerThatIsNotThisLicence(t *testing.T) {
	cases := map[string]struct {
		change func(*fakeFreemius)
		why    string
	}{
		"another key answered": {func(f *fakeFreemius) { f.answerKey = "sk_SomebodyElsesKey00000000000" }, WhyProduct},
		"another product":      {func(f *fakeFreemius) { f.plugin = 1 }, WhyProduct},
		"another plan":         {func(f *fakeFreemius) { f.plan = 1 }, WhyProduct},
		"cancelled":            {func(f *fakeFreemius) { f.cancelled = true }, WhyCancelled},
		"not on this computer": {func(f *fakeFreemius) { f.installs = map[int64]string{} }, WhyRemoved},
	}

	for name, c := range cases {
		f, srv := newFake(t, testKey)
		cl := client(srv)

		a, err := cl.Activate(context.Background(), machine, testKey, "x")
		if err != nil {
			t.Fatal(err)
		}

		f.set(c.change)

		_, err = cl.Check(context.Background(), machine, testKey, a.InstallID)
		if r, ok := IsRefusal(err); !ok || r.Why != c.why {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDeactivateSendsTheInstall(t *testing.T) {
	f, srv := newFake(t, testKey)
	c := client(srv)

	a, err := c.Activate(context.Background(), machine, testKey, "x")
	if err != nil {
		t.Fatal(err)
	}

	if err := c.Deactivate(context.Background(), machine, testKey, a.InstallID); err != nil {
		t.Fatal(err)
	}

	if f.lastBody["uid"] != machine || f.lastBody["license_key"] != testKey || f.lastBody["install_id"] != float64(a.InstallID) {
		t.Errorf("deactivation body %v", f.lastBody)
	}

	if _, ok := IsRefusal(c.Deactivate(context.Background(), machine, testKey, a.InstallID)); !ok {
		t.Error("a second deactivation was not told the install is gone")
	}
}

func TestAnUnreachableFreemiusNeverRepeatsTheKey(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	base := "http://" + l.Addr().String()
	l.Close()

	c := &Client{Base: base, HTTP: &http.Client{Timeout: 2 * time.Second}}

	_, err = c.Check(context.Background(), machine, testKey, 5)
	if err == nil {
		t.Fatal("a closed port answered")
	}

	if strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), machine) {
		t.Errorf("the error repeats the key or the id: %v", err)
	}

	if _, ok := IsRefusal(err); ok {
		t.Error("no network was taken as Freemius saying no")
	}
}

func TestTheDefaultAddressIsFreemius(t *testing.T) {
	if (&Client{}).base() != "https://api.freemius.com/v1" {
		t.Error(API)
	}

	if (&Client{}).http().Timeout == 0 {
		t.Error("the default client has no timeout")
	}
}
