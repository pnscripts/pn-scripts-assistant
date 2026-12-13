package pro

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

/*
 * A stand-in for the Freemius licence API, answering the three calls the way
 * its reference says (read 13.12.2026), and saying what it was asked. Every
 * answer can be bent by a test: another product or plan, a cancelled
 * licence, an error code, a server that is down.
 */
type fakeFreemius struct {
	t *testing.T

	mu        sync.Mutex
	key       string
	plugin    any // what plugin_id is answered as (number or string)
	plan      int64
	expires   string // "" for lifetime
	cancelled bool
	sandbox   bool
	answerKey string // secret_key answered by a check; key when empty
	date      time.Time

	activateErr   string // a Freemius error code answered to an activation
	checkStatus   int    // a status answered to a check instead of a licence
	checkErr      string
	deactivateErr int
	down          bool          // answer 503 to everything
	hold          chan struct{} // the next check waits for it to close
	installs      map[int64]string
	nextInstall   int64

	activations, checks, deactivations int
	lastBody                           map[string]any
	lastQuery                          map[string]string
	sawAuthorization                   bool
}

func newFake(t *testing.T, key string) (*fakeFreemius, *httptest.Server) {
	f := &fakeFreemius{t: t, key: key, plugin: ProductID, plan: PlanID, expires: "2027-12-10 12:00:00",
		installs: map[int64]string{}, nextInstall: 900}

	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)

	return f, srv
}

func (f *fakeFreemius) fail(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"path":"x","error":{"type":"x","message":"said by the stand-in: %s","code":%q,"http":%d}}`, code, code, status)
}

func (f *fakeFreemius) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		f.mu.Lock()
		hold := f.hold
		f.hold = nil
		f.mu.Unlock()

		if hold != nil {
			<-hold
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if r.Header.Get("Authorization") != "" {
		f.sawAuthorization = true
	}

	if !f.date.IsZero() {
		w.Header().Set("Date", f.date.UTC().Format(http.TimeFormat))
	}

	if f.down {
		w.WriteHeader(http.StatusServiceUnavailable)

		return
	}

	f.lastBody, f.lastQuery = nil, map[string]string{}
	for k := range r.URL.Query() {
		f.lastQuery[k] = r.URL.Query().Get(k)
	}

	if r.Body != nil {
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &f.lastBody)
		}
	}

	prefix := fmt.Sprintf("/products/%d/", ProductID)

	switch {
	case r.Method == http.MethodPost && r.URL.Path == prefix+"licenses/activate.json":
		f.activations++
		f.activate(w)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, prefix+"installs/") && strings.HasSuffix(r.URL.Path, "/license.json"):
		f.checks++
		f.check(w, r)
	case r.Method == http.MethodPost && r.URL.Path == prefix+"licenses/deactivate.json":
		f.deactivations++
		f.deactivate(w)
	default:
		f.fail(w, http.StatusNotFound, "not_found")
	}
}

func (f *fakeFreemius) activate(w http.ResponseWriter) {
	if f.activateErr != "" {
		f.fail(w, http.StatusBadRequest, f.activateErr)

		return
	}

	if f.lastBody["license_key"] != f.key {
		f.fail(w, http.StatusBadRequest, "invalid_license_key")

		return
	}

	uid, _ := f.lastBody["uid"].(string)
	if len(uid) != 32 {
		f.fail(w, http.StatusBadRequest, "invalid_uid")

		return
	}

	f.nextInstall++
	f.installs[f.nextInstall] = uid

	_ = json.NewEncoder(w).Encode(map[string]any{
		"user_id": "123456", "plugin_id": f.plugin, "license_plan_name": "pro",
		"license_plan_id": fmt.Sprint(f.plan), "license_pricing_id": fmt.Sprint(PricingID),
		"install_id": fmt.Sprint(f.nextInstall), "install_api_token": "eyJ.stand.in",
		"user_secret_key": "sk_user_stand_in", "install_secret_key": "sk_install_stand_in",
	})
}

func (f *fakeFreemius) check(w http.ResponseWriter, r *http.Request) {
	if f.checkStatus != 0 {
		f.fail(w, f.checkStatus, f.checkErr)

		return
	}

	var install int64
	fmt.Sscanf(strings.TrimPrefix(r.URL.Path, fmt.Sprintf("/products/%d/installs/", ProductID)), "%d", &install)

	if f.installs[install] == "" || f.installs[install] != r.URL.Query().Get("uid") || r.URL.Query().Get("license_key") != f.key {
		f.fail(w, http.StatusNotFound, "not_found")

		return
	}

	answer := f.answerKey
	if answer == "" {
		answer = f.key
	}

	var expiration any
	if f.expires != "" {
		expiration = f.expires
	}

	env := 0
	if f.sandbox {
		env = 1
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "5551", "plugin_id": f.plugin, "user_id": "123456", "plan_id": fmt.Sprint(f.plan),
		"pricing_id": fmt.Sprint(PricingID), "quota": 1, "activated": 1, "expiration": expiration,
		"secret_key": answer, "is_cancelled": f.cancelled, "environment": env, "source": 0,
	})
}

func (f *fakeFreemius) deactivate(w http.ResponseWriter) {
	if f.deactivateErr != 0 {
		f.fail(w, f.deactivateErr, "not_found")

		return
	}

	id, _ := f.lastBody["install_id"].(float64)
	if f.installs[int64(id)] == "" || f.lastBody["license_key"] != f.key {
		f.fail(w, http.StatusNotFound, "not_found")

		return
	}

	delete(f.installs, int64(id))
	_ = json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprint(int64(id)), "is_active": false})
}

func (f *fakeFreemius) set(change func(f *fakeFreemius)) {
	f.mu.Lock()
	defer f.mu.Unlock()

	change(f)
}

func (f *fakeFreemius) counts() (int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.activations, f.checks, f.deactivations
}
