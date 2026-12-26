package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/latest"
	"pn-scripts-assistant/internal/brain/release"
)

// releasedAs makes this test binary a released copy of a version.
func releasedAs(t *testing.T, version string) {
	t.Helper()

	was := release.Version
	release.Version = version

	t.Cleanup(func() { release.Version = was })
}

// newerOut serves a newest release the way GitHub's API does, counting how
// often it is asked.
func newerOut(t *testing.T, version string) *atomic.Int32 {
	t.Helper()

	var asked atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		fmt.Fprintf(w, `{"tag_name":"v%s","html_url":"https://github.com/pnscripts/pn-scripts-assistant/releases/tag/v%s","assets":[]}`,
			version, version)
	}))

	t.Cleanup(srv.Close)
	t.Setenv(latest.TestEnv, srv.URL)

	return &asked
}

func TestAnOlderReleasedCopySeesTheNewVersion(t *testing.T) {
	releasedAs(t, "0.11.0")
	asked := newerOut(t, "0.12.0")

	_, _, b := newServer(t)
	s := New(b, slog.New(slog.NewTextHandler(io.Discard, nil)))

	item := s.programUpkeep(context.Background(), false)

	if !item.Newer || item.Have != "0.11.0" || item.Latest != "0.12.0" {
		t.Fatalf("the program's row: %+v", item)
	}

	if !strings.HasSuffix(item.Page, "/v0.12.0") || item.Channel == "" {
		t.Fatalf("no release page or channel: %+v", item)
	}

	// Asked once a day, however often the page looks.
	for i := 0; i < 5; i++ {
		s.programUpkeep(context.Background(), false)
	}

	if n := asked.Load(); n != 1 {
		t.Fatalf("GitHub was asked %d times, want once", n)
	}

	// "Check again" asks at once.
	s.programUpkeep(context.Background(), true)

	if n := asked.Load(); n != 2 {
		t.Fatalf("Check again did not ask (%d)", n)
	}
}

// A copy from the Microsoft Store is updated by it: GitHub is not asked, and
// no zip or installer from there is offered, by the row or by the button.
func TestACopyFromTheStoreIsLeftToTheStore(t *testing.T) {
	releasedAs(t, "0.11.0")
	asked := newerOut(t, "0.12.0")
	t.Cleanup(account.PretendPackaged(true))

	ts, _, b := newServer(t)
	s := New(b, slog.New(slog.NewTextHandler(io.Discard, nil)))

	for _, fresh := range []bool{false, true} {
		item := s.programUpkeep(context.Background(), fresh)

		if item.Newer || item.Latest != "" || item.Page != "" || item.Channel != "store" || item.WhyKey != "upd.store" || item.Kept != b.Root {
			t.Errorf("the program's row: %+v", item)
		}
	}

	status, out := codePost(t, ts.URL+"/api/upkeep/self", `{}`)
	if said, _ := json.Marshal(out); status != 200 || strings.Contains(string(said), "github") || !strings.Contains(string(said), "upd.store") {
		t.Errorf("the button: %d %s", status, said)
	}

	b.Cfg.LookOnline = false

	if _, body := call(t, "GET", ts.URL+"/api/upkeep", ""); !strings.Contains(body, `"kept":`) {
		t.Errorf("with looking online off it does not say what stays: %s", body)
	}

	if n := asked.Load(); n != 0 {
		t.Errorf("GitHub was asked %d times", n)
	}
}

func TestTheSameVersionIsCurrent(t *testing.T) {
	releasedAs(t, "0.12.0")
	newerOut(t, "0.12.0")

	_, _, b := newServer(t)
	s := New(b, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if item := s.programUpkeep(context.Background(), false); item.Newer || item.Why != "" {
		t.Fatalf("an up-to-date copy was told otherwise: %+v", item)
	}
}

func TestWithTheNoticeOffNothingIsAskedUnlessAsked(t *testing.T) {
	releasedAs(t, "0.11.0")
	asked := newerOut(t, "0.12.0")

	_, _, b := newServer(t)
	b.Cfg.UpdateNotice = false

	s := New(b, slog.New(slog.NewTextHandler(io.Discard, nil)))

	item := s.programUpkeep(context.Background(), false)

	if asked.Load() != 0 || item.WhyKey != "upd.noticeOff" || item.Newer {
		t.Fatalf("with the notice off: asked %d, %+v", asked.Load(), item)
	}

	if item := s.programUpkeep(context.Background(), true); !item.Newer || asked.Load() != 1 {
		t.Fatalf("Check again with the notice off: asked %d, %+v", asked.Load(), item)
	}
}

func TestOfflineSaysSoAndIsNotKept(t *testing.T) {
	releasedAs(t, "0.11.0")
	t.Setenv(latest.TestEnv, "http://127.0.0.1:9/latest")

	_, _, b := newServer(t)
	s := New(b, slog.New(slog.NewTextHandler(io.Discard, nil)))

	item := s.programUpkeep(context.Background(), false)

	if item.WhyKey != "upd.offline" || item.Newer {
		t.Fatalf("offline: %+v", item)
	}

	// The network back: noticed at the next look, not a day later.
	newerOut(t, "0.12.0")

	if item := s.programUpkeep(context.Background(), false); !item.Newer {
		t.Fatalf("the network came back and was not noticed: %+v", item)
	}
}

func TestTheNoticeSwitchIsKept(t *testing.T) {
	ts, _, b := newServer(t)

	resp, err := http.Post(ts.URL+"/api/upkeep/notice", "application/json", strings.NewReader(`{"on":false}`))
	if err != nil {
		t.Fatal(err)
	}

	resp.Body.Close()

	if resp.StatusCode != 200 || b.Cfg.UpdateNotice {
		t.Fatalf("switching it off: %d, still %v", resp.StatusCode, b.Cfg.UpdateNotice)
	}
}

func TestACopyNothingInstalledIsSentToTheReleasePage(t *testing.T) {
	releasedAs(t, "0.11.0")
	newerOut(t, "0.12.0")

	ts, _, _ := newServer(t)

	// This test binary sits in a build folder: a loose copy, which nothing
	// may replace by itself.
	resp, err := http.Post(ts.URL+"/api/upkeep/self", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	var out latest.Outcome

	json.NewDecoder(resp.Body).Decode(&out)

	if resp.StatusCode != 200 || out.Started || !strings.HasSuffix(out.Open, "/v0.12.0") {
		t.Fatalf("%d %+v", resp.StatusCode, out)
	}
}

// The page in a copy from the Microsoft Store: who updates it and what stays
// after removal, and neither the daily look at GitHub nor a "Get it".
func TestThePageLeavesTheStoresCopyToTheStore(t *testing.T) {
	got := runStep(t, `
const ids = ['upkeep-list', 'upkeep-note', 'upkeep-notice', 'upkeep-notice-row', 'upkeep-privacy', 'update-banner'];
for (const id of ids) { const e = document.createElement('div'); e.id = id; body.appendChild(e); }
const at = (id) => document.getElementById(id);
window.pnT = (k, v) => k + (v ? JSON.stringify(v) : '');
at('upkeep-list').contains = () => false;
globalThis.setInterval = () => 0;
let item = { name: 'P', have: '2.0.7', newer: false, channel: 'store', why: 'x', why_key: 'upd.store', kept: 'C:/brain' };
fetch_ = async () => ({ ok: true, status: 200, json: async () => ({ data: { items: [item], waiting: 0, notice: true } }) });
const see = () => [at('upkeep-list').textContent, at('upkeep-note').textContent, !!at('upkeep-notice-row').hidden, !!at('upkeep-privacy').hidden, !!at('update-banner').hidden];
load('upkeep.js');
await settle();
window.dispatchEvent({ type: 'pn-language' }); await settle();
out.store = see();
item.leaves = true;
window.dispatchEvent({ type: 'pn-language' }); await settle();
out.leaves = see()[0];
`)

	want(t, got, map[string]string{
		"store":  `["Pupd.store upd.kept{\"where\":\"C:/brain\"}upd.byStore","",true,true,true]`,
		"leaves": `"Pupd.store upd.leaves{\"where\":\"C:/brain\"}upd.byStore"`,
	})

	// ".switch" says how it is shown, which beats hidden without this.
	if css, _ := assets.ReadFile("assets/css/console.css"); !strings.Contains(string(css), "#upkeep-notice-row[hidden]") {
		t.Error("the switch stays on the page though it is hidden")
	}
}
