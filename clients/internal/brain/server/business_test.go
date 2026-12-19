package server

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/business/licence"
	"pn-scripts-assistant/internal/business/office"
	"pn-scripts-assistant/internal/business/seat"
)

/*
 * The routes of the office (business.go). One small read is open to
 * whoever reads Settings; everything under /api/business/ is the window's
 * and this computer's, reading included.
 */

// businessRoutes is every route under the prefix, by what it is.
var businessPosts = []string{
	"/api/business/refresh", "/api/business/look", "/api/business/start", "/api/business/join", "/api/business/leave",
	"/api/business/accept", "/api/business/decline", "/api/business/seat/remove", "/api/business/seat/role",
	"/api/business/seat/publishes", "/api/business/rename", "/api/business/licence", "/api/business/rules",
	"/api/business/approvals", "/api/business/library/publish", "/api/business/library/remove",
	"/api/business/requests/decide", "/api/business/licence/check", "/api/business/audit/save",
}

var businessReads = []string{
	"/api/business/office", "/api/business/joiners", "/api/business/library", "/api/business/requests",
	"/api/business/audit", "/api/business/audit/export",
}

const notFromTheWindow = "That is decided in the assistant's own window."

func TestOnlyTheWindowHereReachesTheOffice(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")
	phone := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	phoneWithKey := func(r *http.Request) { phone(r); windowKey(r) }

	try := func(method, path string) {
		t.Helper()

		body := ""
		if method == "POST" {
			body = "{}"
		}

		*got = false

		if w := askWith(s, method, path, here, body, nil); w.Code != http.StatusForbidden || *got || !strings.Contains(w.Body.String(), notFromTheWindow) {
			t.Errorf("another program here: %s %s gave %d (reached %v): %s", method, path, w.Code, *got, w.Body.String())
		}

		*got = false

		if w := askWith(s, method, path, here, body, func(r *http.Request) { r.Header.Set(DeskHeader, "not-the-key") }); w.Code != http.StatusForbidden || *got {
			t.Errorf("a wrong key: %s %s gave %d (reached %v)", method, path, w.Code, *got)
		}

		*got = false

		if askWith(s, method, path, here, body, windowKey); !*got {
			t.Errorf("the window did not reach %s %s", method, path)
		}

		for name, set := range map[string]func(*http.Request){"a phone with every right": phone, "a phone that has the window's key": phoneWithKey} {
			*got = false

			if w := askWith(s, method, path, "192.168.1.9:4000", body, set); *got || w.Code != http.StatusForbidden {
				t.Errorf("%s reached %s %s (%d)", name, method, path, w.Code)
			}
		}
	}

	for _, path := range businessPosts {
		try("POST", path)
	}

	for _, path := range businessReads {
		try("GET", path)
	}

	// The few lines: read here with no key, and by a paired phone.
	*got = false

	if askWith(s, "GET", "/api/business", here, "", nil); !*got {
		t.Error("the few lines about the office cannot be read here")
	}

	*got = false

	if askWith(s, "GET", "/api/business", "192.168.1.9:4000", "", phone); !*got {
		t.Error("a paired phone cannot read the few lines about the office")
	}

	// And nothing is posted to them.
	*got = false

	if w := askWith(s, "GET", "/api/business", "192.168.1.77:4000", "", nil); *got || w.Code == http.StatusOK {
		t.Errorf("a stranger read about the office (%d)", w.Code)
	}
}

// Every route of the office that the program serves is in the two lists
// above, so a new one cannot be added without being held to the window.
func TestEveryOfficeRouteIsHeldToTheWindow(t *testing.T) {
	raw, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}

	listed := map[string]bool{"GET /api/business": true}

	for _, p := range businessPosts {
		listed["POST "+p] = true
	}

	for _, p := range businessReads {
		listed["GET "+p] = true
	}

	served := 0

	for _, line := range strings.Split(string(raw), "\n") {
		_, rest, ok := strings.Cut(line, `s.mux.HandleFunc("`)
		if !ok || !strings.Contains(rest, "/api/business") {
			continue
		}

		route, _, _ := strings.Cut(rest, `"`)
		served++

		pattern := strings.ReplaceAll(route, "{what}", "remove")
		if !listed[pattern] {
			t.Errorf("%s is served and this test does not hold it to the window", route)
		}

		method, path, _ := strings.Cut(pattern, " ")
		if path == "/api/business" {
			continue
		}

		if !strings.HasPrefix(path, "/api/business/") || !hereOnly(path) {
			t.Errorf("%s can be reached from away", route)
		}

		r, _ := http.NewRequest(method, "http://127.0.0.1"+path, nil)
		if !windowOnly(r) {
			t.Errorf("%s does not take the window's key", route)
		}
	}

	if served < 20 {
		t.Fatalf("only %d routes of the office were found in server.go", served)
	}
}

/*
 * The whole of it through the routes, with two computers and one folder.
 */

type seatDesk struct {
	t    *testing.T
	base string
	b    *brain.Brain
}

func (d seatDesk) call(method, path string, body any, key bool) (int, map[string]any, string, http.Header) {
	d.t.Helper()

	var send io.Reader

	if body != nil {
		raw, _ := json.Marshal(body)
		send = bytes.NewReader(raw)
	}

	req, _ := http.NewRequest(method, d.base+path, send)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	if key {
		req.Header.Set(DeskHeader, testDeskKey)
	}

	res, err := bare.Do(req)
	if err != nil {
		d.t.Fatal(err)
	}
	defer res.Body.Close()

	raw, _ := io.ReadAll(res.Body)

	var out map[string]any
	_ = json.Unmarshal(raw, &out)

	return res.StatusCode, out, string(raw), res.Header
}

func (d seatDesk) post(path string, body any) (int, map[string]any) {
	d.t.Helper()

	code, out, _, _ := d.call("POST", path, body, true)

	return code, out
}

func (d seatDesk) get(path string) (int, map[string]any) {
	d.t.Helper()

	code, out, _, _ := d.call("GET", path, nil, true)

	return code, out
}

func (d seatDesk) office() map[string]any {
	d.t.Helper()

	code, out := d.get("/api/business/office")
	if code != http.StatusOK {
		d.t.Fatalf("reading the office: %d %v", code, out)
	}

	return out["office"].(map[string]any)
}

func newSeatDesk(t *testing.T) seatDesk {
	t.Helper()

	ts, _, b := newServer(t)

	return seatDesk{t: t, base: ts.URL, b: b}
}

func businessKey(t *testing.T, seats int) string {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(licence.TrustInATest("test-server-office", pub))

	text, err := licence.Issue(licence.Licence{
		V: 1, ID: "B-2026-0007", Kid: "test-server-office", Company: "Example Office Ltd", Seats: seats,
		From: "2026-01-01", Until: "2099-12-31", Edition: licence.Edition, Issued: "2026-01-01", Test: true,
	}, priv)
	if err != nil {
		t.Fatal(err)
	}

	return text
}

func TestAnOfficeThroughItsRoutes(t *testing.T) {
	folder := t.TempDir()
	key := businessKey(t, 2)

	admin, pat := newSeatDesk(t), newSeatDesk(t)

	// Nothing yet: the few lines say so, and the page is given all it
	// chooses from and every reason it must be able to say.
	code, few, _, _ := admin.call("GET", "/api/business", nil, false)
	if code != http.StatusOK || few["state"] != seat.StateNone || few["applies"] != false || few["waiting_for_others"] != float64(0) || few["waiting_for_me"] != float64(0) {
		t.Fatalf("the few lines with no office: %d %v", code, few)
	}

	code, page := admin.get("/api/business/office")
	options, _ := page["options"].(map[string]any)

	if code != http.StatusOK || page["office"].(map[string]any)["state"] != seat.StateNone || options == nil {
		t.Fatalf("the page with no office: %d %v", code, page)
	}

	for _, part := range []string{"actions", "roles", "who", "groups", "kinds", "limits", "reasons"} {
		if options[part] == nil {
			t.Errorf("the page is not given its %s", part)
		}
	}

	reasons := options["reasons"].(map[string]any)["why"].([]any)

	knows := func(why any) bool {
		for _, r := range reasons {
			if r == why {
				return true
			}
		}

		return false
	}

	// Refusals carry a fixed reason the page was told of.
	for _, try := range []struct {
		path string
		body any
		code int
		why  string
	}{
		{"/api/business/leave", map[string]any{}, http.StatusConflict, seat.NoOffice},
		{"/api/business/rename", map[string]any{"name": "x"}, http.StatusConflict, seat.NoOffice},
		{"/api/business/look", map[string]any{"folder": "relative"}, http.StatusConflict, seat.FolderBad},
		{"/api/business/look", map[string]any{"folder": filepath.Join(folder, "nothing")}, http.StatusServiceUnavailable, seat.FolderAway},
		{"/api/business/look", map[string]any{"folder": folder}, http.StatusConflict, seat.FolderEmpty},
		{"/api/business/look", map[string]any{"folder": folder, "more": 1}, http.StatusBadRequest, seat.BadRequest},
		{"/api/business/start", map[string]any{"folder": folder, "name": "Example Office", "key": "PNSB1.not.akey", "my_name": "Vera"}, http.StatusConflict, office.BadLicence},
		{"/api/business/seat/paint", map[string]any{"seat": "s1"}, http.StatusBadRequest, seat.BadRequest},
		{"/api/business/requests/decide", map[string]any{"id": "r1"}, http.StatusBadRequest, seat.BadRequest},
		{"/api/business/library/publish", map[string]any{"kind": "document", "text": "x"}, http.StatusBadRequest, seat.BadRequest},
	} {
		code, out := admin.post(try.path, try.body)
		if code != try.code || out["why"] != try.why || out["error"] == "" || out["office"] == nil || !knows(out["why"]) {
			t.Errorf("POST %s %v: %d %v (want %d %s)", try.path, try.body, code, out, try.code, try.why)
		}
	}

	// Started.
	code, out := admin.post("/api/business/start", map[string]any{"folder": folder, "name": "Example Office", "key": key, "my_name": "Vera"})
	if code != http.StatusOK {
		t.Fatalf("starting: %d %v", code, out)
	}

	started := out["office"].(map[string]any)
	if started["state"] != seat.StateAdmin || started["office"] != "Example Office" || started["seats"] != float64(1) || started["seats_of"] != float64(2) ||
		started["applies"] != true || started["reach"] != "reachable" {
		t.Fatalf("the office after starting: %v", started)
	}

	// The key itself is never sent back: its end only.
	if raw, _ := json.Marshal(out); strings.Contains(string(raw), key) {
		t.Error("the licence key came back from the route")
	}

	fingerprint := started["fingerprint"].(string)

	// Looked at and joined from the other computer.
	code, out = pat.post("/api/business/look", map[string]any{"folder": folder})
	seen, _ := out["seen"].(map[string]any)

	if code != http.StatusOK || seen["office"] != "Example Office" || seen["company"] != "Example Office Ltd" || seen["fingerprint"] != fingerprint || seen["ok"] != true {
		t.Fatalf("looking: %d %v", code, out)
	}

	if code, out := pat.post("/api/business/join", map[string]any{"folder": folder, "my_name": "Pat", "fingerprint": "AAAA-BBBB-CCCC-DDDD"}); code != http.StatusConflict || out["why"] != seat.JoinChanged {
		t.Fatalf("joining another office than the one shown: %d %v", code, out)
	}

	code, out = pat.post("/api/business/join", map[string]any{"folder": folder, "my_name": "Pat", "fingerprint": fingerprint})
	if code != http.StatusOK || out["office"].(map[string]any)["state"] != seat.StateWaiting {
		t.Fatalf("joining: %d %v", code, out)
	}

	patSeat := out["office"].(map[string]any)["my_seat"].(string)

	// A member-to-be reads no joiners; the administrator does, and accepts.
	if code, out := pat.get("/api/business/joiners"); code != http.StatusConflict || out["why"] != seat.NotAdmin {
		t.Errorf("a seat that is not the administrator read the joiners: %d %v", code, out)
	}

	code, out = admin.get("/api/business/joiners")
	joiners, _ := out["joiners"].([]any)

	if code != http.StatusOK || len(joiners) != 1 || joiners[0].(map[string]any)["name"] != "Pat" || joiners[0].(map[string]any)["seat"] != patSeat {
		t.Fatalf("the joiners: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/accept", map[string]any{"seat": patSeat, "role": "member", "publishes": false}); code != http.StatusOK {
		t.Fatalf("accepting: %d %v", code, out)
	}

	// The office of two is full.
	third := newSeatDesk(t)

	_, out = third.post("/api/business/join", map[string]any{"folder": folder, "my_name": "Zed", "fingerprint": fingerprint})
	zed := out["office"].(map[string]any)["my_seat"].(string)

	if code, out := admin.post("/api/business/accept", map[string]any{"seat": zed}); code != http.StatusConflict || out["why"] != office.SeatsFull {
		t.Fatalf("the third of two: %d %v", code, out)
	}

	if code, _ := admin.post("/api/business/decline", map[string]any{"seat": zed}); code != http.StatusOK {
		t.Errorf("declining: %d", code)
	}

	if code, out := pat.post("/api/business/refresh", map[string]any{}); code != http.StatusOK || out["office"].(map[string]any)["state"] != seat.StateMember {
		t.Fatalf("after being accepted: %d %v", code, out)
	}

	// Rules, and what a paired device may read of them.
	rules := map[string]any{
		"text":       []map[string]any{{"id": "r1", "text": "Quote prices only from the spring list."}},
		"groups_off": []string{"browser"}, "private_only": false, "audit": true,
	}

	if code, out := pat.post("/api/business/rules", rules); code != http.StatusConflict || out["why"] != seat.NotAdmin {
		t.Errorf("a member set the rules: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/rules", map[string]any{"text": []any{}, "groups_off": []string{"no-such-group"}}); code != http.StatusBadRequest || out["why"] != seat.BadRequest {
		t.Errorf("a group nobody has: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/rules", rules); code != http.StatusOK {
		t.Fatalf("setting the rules: %d %v", code, out)
	}

	pat.post("/api/business/refresh", map[string]any{})

	_, few, _, _ = pat.call("GET", "/api/business", nil, false)
	if few["state"] != seat.StateMember || few["office"] != "Example Office" || few["applies"] != true || few["audit"] != true ||
		len(few["rules"].([]any)) != 1 || few["rules"].([]any)[0] != "Quote prices only from the spring list." ||
		len(few["groups_off"].([]any)) != 1 {
		t.Fatalf("the few lines on a member's computer: %v", few)
	}

	// No name of anybody, no folder and no key in the few lines.
	raw, _ := json.Marshal(few)
	for _, private := range []string{"Vera", "Pat", folder, fingerprint, patSeat} {
		if strings.Contains(string(raw), private) {
			t.Errorf("the few lines carry %q: %s", private, raw)
		}
	}

	// The More tools page says the group is off by the office.
	res, err := http.Get(pat.base + "/api/extras")
	if err == nil {
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()

		if !strings.Contains(string(body), `"by_office":true`) {
			t.Errorf("the groups of tools do not say which the office switched off: %s", body)
		}
	}

	// The library.
	if code, out := pat.post("/api/business/library/publish", map[string]any{"kind": "skill", "name": "quoting", "text": "name: quoting\nwhen: writing a quote\n---\nName the date."}); code != http.StatusConflict || out["why"] != seat.MayNotPublish {
		t.Errorf("a seat that may not publish: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/seat/publishes", map[string]any{"seat": patSeat, "publishes": true}); code != http.StatusOK {
		t.Fatalf("letting Pat publish: %d %v", code, out)
	}

	pat.post("/api/business/refresh", map[string]any{})

	doc := filepath.Join(t.TempDir(), "Prices.txt")
	if err := os.WriteFile(doc, []byte("Paper costs 4.20."), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out = pat.post("/api/business/library/publish", map[string]any{"kind": "document", "path": doc})
	if code != http.StatusOK || out["entry"].(map[string]any)["name"] != "Prices.txt" {
		t.Fatalf("publishing a document: %d %v", code, out)
	}

	entry := out["entry"].(map[string]any)["id"].(string)

	if code, out := pat.post("/api/business/library/publish", map[string]any{"kind": "document", "path": filepath.Join(pat.b.Root, "brain.sqlite")}); code != http.StatusConflict || out["why"] != seat.Protected {
		t.Errorf("publishing the brain's own memory: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/library/publish", map[string]any{"kind": "skill", "name": "quoting", "text": "name: quoting\nwhen: writing a quote\n---\nName the date."}); code != http.StatusOK {
		t.Fatalf("publishing a skill: %d %v", code, out)
	}

	code, out = admin.get("/api/business/library")
	if items, _ := out["items"].([]any); code != http.StatusOK || len(items) != 2 || out["may_publish"] != true || out["refused"] == nil {
		t.Fatalf("the library: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/library/remove", map[string]any{"id": entry}); code != http.StatusOK || out["removed"] != entry {
		t.Errorf("removing from the library: %d %v", code, out)
	}

	// Roles and approval rules.
	if code, out := admin.post("/api/business/seat/role", map[string]any{"seat": patSeat, "role": "captain"}); code != http.StatusConflict || out["why"] != office.BadRole {
		t.Errorf("a role there is none of: %d %v", code, out)
	}

	approvals := map[string]any{"approvals": []map[string]any{{"id": "a1", "action": "send", "who": "admin", "note": "Anything sent"}}}

	code, out = admin.post("/api/business/approvals", approvals)
	if code != http.StatusOK || len(out["office"].(map[string]any)["approvals"].([]any)) != 1 {
		t.Fatalf("setting approval rules: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/approvals", map[string]any{"approvals": []map[string]any{{"id": "a1", "action": "dance", "who": "admin"}}}); code != http.StatusConflict || out["why"] != office.BadApproval {
		t.Errorf("an approval rule about nothing: %d %v", code, out)
	}

	// What waits: nothing yet, in the shape the page reads.
	code, out = admin.get("/api/business/requests")
	if code != http.StatusOK || out["for_me"] == nil || out["mine"] == nil || len(out["for_me"].([]any)) != 0 {
		t.Fatalf("what waits: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/requests/decide", map[string]any{"id": "r-none", "yes": true}); code != http.StatusConflict || out["why"] != seat.NoRequest {
		t.Errorf("deciding what nobody asked: %d %v", code, out)
	}

	// The log, and its export as a file.
	admin.post("/api/business/refresh", map[string]any{})
	pat.post("/api/business/refresh", map[string]any{})

	code, out = admin.get("/api/business/audit")
	logs, _ := out["logs"].([]any)

	if code != http.StatusOK || len(logs) != 2 {
		t.Fatalf("the administrator's reading of the log: %d %v", code, out)
	}

	var names []string

	for _, l := range logs {
		log := l.(map[string]any)
		names = append(names, log["name"].(string))

		if result := log["result"].(map[string]any); result["intact"] != true || log["lines"] == nil {
			t.Errorf("the log of %v: %v", log["name"], result)
		}
	}

	sort.Strings(names)

	if strings.Join(names, ",") != "Pat,Vera" {
		t.Errorf("whose logs: %v", names)
	}

	if _, out := pat.get("/api/business/audit"); len(out["logs"].([]any)) != 1 {
		t.Errorf("a member reads %d logs", len(out["logs"].([]any)))
	}

	if _, out := admin.get("/api/business/audit?seat=" + patSeat + "&from=1999-01-01&to=1999-01-02"); len(out["logs"].([]any)) != 1 ||
		len(out["logs"].([]any)[0].(map[string]any)["lines"].([]any)) != 0 {
		t.Errorf("days with nothing: %v", out)
	}

	code, _, csv, head := admin.call("GET", "/api/business/audit/export?lang=bg", nil, true)
	if code != http.StatusOK || !strings.HasPrefix(head.Get("Content-Type"), "text/csv") ||
		!strings.Contains(head.Get("Content-Disposition"), `attachment; filename="office-log-`) ||
		!strings.Contains(csv, "Работно място") || !strings.Contains(csv, "Vera") {
		t.Errorf("the export: %d %v\n%s", code, head, csv)
	}

	if code, _, raw, _ := admin.call("GET", "/api/business/audit/export", nil, false); code != http.StatusForbidden || !strings.Contains(raw, notFromTheWindow) || strings.Contains(raw, "Vera") {
		t.Errorf("the export without the window's key: %d %s", code, raw)
	}

	// A new licence key; then the member leaves, and the administrator
	// only by saying that it closes the office.
	if code, out := admin.post("/api/business/licence", map[string]any{"key": key}); code != http.StatusOK {
		t.Errorf("the same key again: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/rename", map[string]any{"name": "Example Bureau"}); code != http.StatusOK || out["office"].(map[string]any)["office"] != "Example Bureau" {
		t.Errorf("renaming: %d %v", code, out)
	}

	if code, out := pat.post("/api/business/leave", map[string]any{}); code != http.StatusOK || out["office"].(map[string]any)["state"] != seat.StateNone {
		t.Fatalf("leaving: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/seat/remove", map[string]any{"seat": patSeat}); code != http.StatusOK || out["office"].(map[string]any)["seats"] != float64(1) {
		t.Errorf("removing the seat that left: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/leave", map[string]any{}); code != http.StatusConflict || out["why"] != seat.AdminKeyHere {
		t.Fatalf("the administrator leaving: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/leave", map[string]any{"closing": true}); code != http.StatusOK || admin.office()["state"] != seat.StateNone {
		t.Fatalf("closing the office: %d %v", code, out)
	}
}

// Every reason is said once, so a page's strings can be held to the list.
func TestTheOfficesReasonsAreEachSaidOnce(t *testing.T) {
	for field, list := range BusinessReasons() {
		seen := map[string]bool{}

		if len(list) == 0 {
			t.Errorf("no %s", field)
		}

		for _, key := range list {
			if key == "" || seen[key] || strings.ContainsAny(key, " \n") {
				t.Errorf("%s: %q is empty, said twice or not one word", field, key)
			}

			seen[key] = true
		}
	}
}
