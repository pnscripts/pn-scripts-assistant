package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/pro"
	"pn-scripts-assistant/internal/brain/routines"
)

/*
 * The Pro card's routes (pro.go). Reading the card is open; every change is
 * the window's and this computer's. The licence steps reach a stand-in for
 * the Freemius licence API, never the real one, and the checkout is "opened"
 * through a stand-in for the system's opener.
 */

const proTestKey = "sk_ServerTestKey0123456789abcd"

// proStandIn is just enough of the Freemius licence API for the card.
type proStandIn struct {
	mu        sync.Mutex
	down      bool
	activateE string
	cancelled bool
	installed bool
}

func (p *proStandIn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.down {
		w.WriteHeader(http.StatusServiceUnavailable)

		return
	}

	io.Copy(io.Discard, r.Body)

	prefix := fmt.Sprintf("/products/%d/", pro.ProductID)

	switch {
	case strings.HasSuffix(r.URL.Path, "/activate.json"):
		if p.activateE != "" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"error":{"code":%q,"message":"stand-in"}}`, p.activateE)

			return
		}

		p.installed = true
		fmt.Fprintf(w, `{"plugin_id":"%d","license_plan_id":"%d","license_pricing_id":"%d","license_plan_name":"pro","install_id":"31"}`,
			pro.ProductID, pro.PlanID, pro.PricingID)
	case strings.HasPrefix(r.URL.Path, prefix+"installs/31/license.json"):
		if !p.installed || r.URL.Query().Get("license_key") != proTestKey {
			w.WriteHeader(http.StatusNotFound)

			return
		}

		fmt.Fprintf(w, `{"id":"8","plugin_id":"%d","plan_id":"%d","pricing_id":"%d","expiration":null,"secret_key":%q,"is_cancelled":%v,"environment":0}`,
			pro.ProductID, pro.PlanID, pro.PricingID, proTestKey, p.cancelled)
	case strings.HasSuffix(r.URL.Path, "/deactivate.json"):
		p.installed = false
		fmt.Fprint(w, `{"id":"31"}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (p *proStandIn) set(f func(*proStandIn)) { p.mu.Lock(); defer p.mu.Unlock(); f(p) }

func TestOnlyTheWindowHereChangesTheProLicence(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")
	phone := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	for _, path := range []string{"/api/pro/open", "/api/pro/activate", "/api/pro/check", "/api/pro/remove"} {
		*got = false

		if w := askWith(s, "POST", path, here, "{}", nil); w.Code != http.StatusForbidden || *got {
			t.Errorf("another program here: POST %s gave %d (reached %v)", path, w.Code, *got)
		}

		*got = false

		if askWith(s, "POST", path, here, "{}", windowKey); !*got {
			t.Errorf("the window did not reach POST %s", path)
		}

		*got = false

		if w := askWith(s, "POST", path, "192.168.1.9:4000", "{}", phone); *got {
			t.Errorf("a phone with every right reached POST %s (%d)", path, w.Code)
		}
	}

	// The card itself is read like Settings: here, and by a paired phone.
	*got = false

	if askWith(s, "GET", "/api/pro", here, "", nil); !*got {
		t.Error("the card cannot be read here")
	}

	*got = false

	if askWith(s, "GET", "/api/pro", "192.168.1.9:4000", "", phone); !*got {
		t.Error("a paired phone cannot read the card")
	}
}

// proServer is a server whose licence talks to a stand-in.
func proServer(t *testing.T) (string, *proStandIn, *pro.Keeper) {
	t.Helper()

	ts, _, b := newServer(t)

	standIn := &proStandIn{}
	api := httptest.NewServer(standIn)
	t.Cleanup(api.Close)

	k := &pro.Keeper{
		Path:    filepath.Join(t.TempDir(), pro.FileName),
		Client:  &pro.Client{Base: api.URL, HTTP: &http.Client{Timeout: 5 * time.Second}},
		Machine: "0123456789abcdef0123456789abcdef",
	}
	b.Pro = k

	return ts.URL, standIn, k
}

func proCard(t *testing.T, base string) map[string]any {
	t.Helper()

	res, err := http.Get(base + "/api/pro")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	var out map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}

	return out
}

func TestTheProCardFromBuyingToRemoving(t *testing.T) {
	base, standIn, _ := proServer(t)

	card := proCard(t, base)
	if card["pro"] != false || card["state"] != "free" || card["here"] != true {
		t.Fatalf("a new card: %v", card)
	}

	buy, _ := card["buy"].([]any)
	if len(buy) != 2 {
		t.Fatalf("ways to pay: %v, want a year and a month", card["buy"])
	}

	for _, b := range buy {
		link := b.(map[string]any)["link"].(string)
		if !strings.HasPrefix(link, "https://checkout.freemius.com/product/48856/plan/86291/?") {
			t.Errorf("checkout link %q", link)
		}
	}

	// A Pro template is refused before Pro.
	if status, out := codePost(t, base+"/api/routines/new", `{"template":"pro-invoice-week","lang":"en"}`); status != 400 || out["why"] != "pro" {
		t.Errorf("a Pro template without Pro: %d %v", status, out)
	}

	// A free one is not.
	if status, out := codePost(t, base+"/api/routines/new", `{"template":"memory-backup","lang":"en"}`); status != 200 {
		t.Errorf("a free template: %d %v", status, out)
	}

	// Typing that is not a key goes nowhere.
	if status, out := codePost(t, base+"/api/pro/activate", `{"key":"hello"}`); status != 400 || out["why"] != "format" {
		t.Errorf("a word for a key: %d %v", status, out)
	}

	// A key whose places are all taken.
	standIn.set(func(p *proStandIn) { p.activateE = "license_utilized" })

	if status, out := codePost(t, base+"/api/pro/activate", `{"key":"`+proTestKey+`"}`); status != 409 || out["why"] != "used" {
		t.Errorf("a used-up key: %d %v", status, out)
	}

	standIn.set(func(p *proStandIn) { p.activateE = "" })

	status, out := codePost(t, base+"/api/pro/activate", `{"key":" `+proTestKey+` "}`)
	if status != 200 || out["pro"] != true || out["state"] != "active" || out["key_end"] != "abcd" || out["lifetime"] != true {
		t.Fatalf("activated: %d %v", status, out)
	}

	raw, _ := json.Marshal(proCard(t, base))
	if strings.Contains(string(raw), proTestKey) {
		t.Error("the card shows the whole key")
	}

	// Now the Pro template is set up, and the screen says Pro.
	if status, out := codePost(t, base+"/api/routines/new", `{"template":"pro-invoice-week","lang":"bg"}`); status != 200 || out["title"] != "Седмичен преглед на фактурите" {
		t.Errorf("a Pro template with Pro: %d %v", status, out)
	}

	var screen map[string]any

	windowGet(t, base+"/api/routines", &screen)

	if screen["pro"] != true {
		t.Errorf("the screen does not say Pro: %v", screen["pro"])
	}

	pros := 0
	for _, x := range screen["templates"].([]any) {
		if x.(map[string]any)["pro"] == true {
			pros++
		}
	}

	if pros != len(routines.ProTemplates()) {
		t.Errorf("%d templates of Pro on the screen", pros)
	}

	// A check that does not get through: Pro stays, said as offline.
	standIn.set(func(p *proStandIn) { p.down = true })

	if status, out := codePost(t, base+"/api/pro/check", `{}`); status != 502 || out["why"] != "offline" {
		t.Errorf("offline check: %d %v", status, out)
	} else if card := out["pro"].(map[string]any); card["pro"] != true || card["state"] != "offline" {
		t.Errorf("offline card: %v", card)
	}

	// Removing without the internet keeps the key unless told to forget.
	if status, out := codePost(t, base+"/api/pro/remove", `{}`); status != 502 || out["pro"].(map[string]any)["pro"] != true {
		t.Errorf("offline removal: %d %v", status, out)
	}

	standIn.set(func(p *proStandIn) { p.down = false })

	if status, out := codePost(t, base+"/api/pro/check", `{}`); status != 200 || out["state"] != "active" {
		t.Errorf("back online: %d %v", status, out)
	}

	// A refund: Freemius says the licence is cancelled.
	standIn.set(func(p *proStandIn) { p.cancelled = true })

	if status, out := codePost(t, base+"/api/pro/check", `{}`); status != 409 || out["why"] != "cancelled" {
		t.Errorf("refunded: %d %v", status, out)
	}

	if card := proCard(t, base); card["pro"] != false || card["state"] != "ended" || card["why"] != "cancelled" {
		t.Errorf("card after a refund: %v", card)
	}

	// The routine made with Pro stays its person's.
	windowGet(t, base+"/api/routines", &screen)

	if n := len(screen["routines"].([]any)); n != 2 {
		t.Errorf("%d routines after Pro ended", n)
	}

	if status, out := codePost(t, base+"/api/pro/remove", `{}`); status != 200 || out["state"] != "free" {
		t.Errorf("removed: %d %v", status, out)
	}

	if status, out := codePost(t, base+"/api/pro/check", `{}`); status != 409 || out["why"] != "noKey" {
		t.Errorf("a check with no key: %d %v", status, out)
	}
}

func TestTheProCardOpensOnlyItsOwnPages(t *testing.T) {
	base, _, _ := proServer(t)

	var opened []string

	was := openOutside
	openOutside = func(target string) error { opened = append(opened, target); return nil }
	t.Cleanup(func() { openOutside = was })

	for _, what := range []string{"annual", "monthly", "account"} {
		if status, _ := codePost(t, base+"/api/pro/open", `{"what":"`+what+`"}`); status != 200 {
			t.Errorf("%s: %d", what, status)
		}
	}

	// Pro is a subscription: there is no checkout for a licence without an
	// end, so asking for one opens nothing.
	if status, out := codePost(t, base+"/api/pro/open", `{"what":"lifetime"}`); status != 400 || out["why"] != "what" {
		t.Errorf("a licence without an end: %d %v", status, out)
	}

	want := []string{pro.CheckoutLink(pro.Annual), pro.CheckoutLink(pro.Monthly), pro.AccountLink()}
	if strings.Join(opened, " ") != strings.Join(want, " ") {
		t.Errorf("opened %v", opened)
	}

	for _, bad := range []string{"", "weekly", "https://example.invalid/", "file:///etc/passwd"} {
		if status, _ := codePost(t, base+"/api/pro/open", `{"what":"`+bad+`"}`); status != 400 {
			t.Errorf("%q: %d", bad, status)
		}
	}

	if len(opened) != 3 {
		t.Errorf("something else was opened: %v", opened)
	}
}
