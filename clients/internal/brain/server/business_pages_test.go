package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/business/office"
	"pn-scripts-assistant/internal/business/seat"
)

/*
 * What the other pages are told while an office decides (2.0.0): the
 * privacy mode in force and that the office keeps it, the groups of tools
 * it switched off, its shared documents among the places. And the three
 * routes the Business page added to step 2's: a new key read before it is
 * used, the calls the office ended, the log saved as a file.
 */

// twoSeats starts an office on one computer and brings a second in as a
// member who may publish.
func twoSeats(t *testing.T) (admin, pat seatDesk, folder, key string) {
	t.Helper()

	folder = t.TempDir()
	key = businessKey(t, 3)
	admin, pat = newSeatDesk(t), newSeatDesk(t)

	code, out := admin.post("/api/business/start", map[string]any{"folder": folder, "name": "Example Office", "key": key, "my_name": "Vera"})
	if code != http.StatusOK {
		t.Fatalf("starting: %d %v", code, out)
	}

	fingerprint := out["office"].(map[string]any)["fingerprint"].(string)

	code, out = pat.post("/api/business/join", map[string]any{"folder": folder, "my_name": "Pat", "fingerprint": fingerprint})
	if code != http.StatusOK {
		t.Fatalf("joining: %d %v", code, out)
	}

	patSeat := out["office"].(map[string]any)["my_seat"].(string)

	if code, out := admin.post("/api/business/accept", map[string]any{"seat": patSeat, "key": admin.shownKey(patSeat), "role": "member", "publishes": true}); code != http.StatusOK {
		t.Fatalf("accepting: %d %v", code, out)
	}

	if code, out := pat.post("/api/business/refresh", map[string]any{}); code != http.StatusOK || out["office"].(map[string]any)["state"] != seat.StateMember {
		t.Fatalf("after being accepted: %d %v", code, out)
	}

	return admin, pat, folder, key
}

// hosted is a provider that is not on this computer, never reached.
type hosted struct{ onThisComputer }

func (*hosted) Name() string                   { return "openai" }
func (*hosted) Available(context.Context) bool { panic("a provider the office forbids was reached") }

func TestTheOtherPagesSayWhatTheOfficeDecides(t *testing.T) {
	admin, pat, _, _ := twoSeats(t)

	pat.b.Router = llm.NewRouter(pat.b.Router.Mode(), llm.Local, &onThisComputer{}, &hosted{})

	// Before the office says anything: the person's own setting, and
	// nothing is "by the office".
	_, status := pat.get("/api/status")
	if status["privacy_by_office"] != false {
		t.Fatalf("private by the office before the office said so: %v", status["privacy_by_office"])
	}

	own, _ := status["privacy"].(map[string]any)["mode"].(string)
	if own == "" {
		t.Fatalf("the status names no privacy mode: %v", status["privacy"])
	}

	if code, out := pat.post("/api/settings", map[string]any{"privacy": "open"}); code != http.StatusOK || out["privacy_by_office"] != false || out["privacy_in_force"] != "open" {
		t.Fatalf("choosing open with no rule against it: %d %v", code, out)
	}

	code, out := admin.post("/api/business/rules", map[string]any{
		"text": []map[string]any{}, "groups_off": []string{"browser"}, "private_only": true, "audit": true,
	})
	if code != http.StatusOK {
		t.Fatalf("the rules: %d %v", code, out)
	}

	pat.post("/api/business/refresh", map[string]any{})

	// The status every page reads.
	_, status = pat.get("/api/status")
	if status["privacy_by_office"] != true {
		t.Errorf("the status does not say the office keeps it private: %v", status["privacy_by_office"])
	}

	// Settings: private is the mode in force, by the office, and the
	// person's own setting is kept and named.
	_, screen := pat.get("/api/preferences")
	privacy, _ := screen["privacy"].(map[string]any)

	if privacy["mode"] != "private" || privacy["private"] != true || privacy["by_office"] != true || privacy["own"] != "open" {
		t.Errorf("the Settings screen under private only: %v", privacy)
	}

	// The switch is refused with the fixed reason, and nothing changed.
	code, out = pat.post("/api/settings", map[string]any{"privacy": "research"})
	if code != http.StatusConflict || out["why"] != seat.PrivateOnly || out["error"] == "" {
		t.Errorf("leaving private under the office: %d %v", code, out)
	}

	// Saving something else answers with the mode in force.
	code, out = pat.post("/api/settings", map[string]any{"always_name": true})
	if code != http.StatusOK || out["privacy_in_force"] != "private" || out["privacy_by_office"] != true {
		t.Errorf("a save under the office: %d %v", code, out)
	}

	// Control and Models carry the mode in force beside the person's own.
	for _, path := range []string{"/api/permissions", "/api/providers", "/api/deeds"} {
		code, out := pat.get(path)
		if code != http.StatusOK || out["privacy_in_force"] != "private" || out["privacy_by_office"] != true {
			t.Errorf("GET %s: %d in force %v, by the office %v", path, code, out["privacy_in_force"], out["privacy_by_office"])
		}
	}

	// A hosted provider is not tried, and the reason is the office's.
	code, out = pat.post("/api/providers/openai/test", map[string]any{})
	if code != http.StatusOK || out["why_key"] != "office" || out["reachable"] != false {
		t.Errorf("testing a hosted provider under private only: %d %v", code, out)
	}

	// More tools: the group is off by the office, whatever is chosen here.
	_, extras := pat.get("/api/extras")
	found := false

	for _, g := range extras["groups"].([]any) {
		group := g.(map[string]any)
		if group["id"] == "browser" {
			found = true

			if group["by_office"] != true || group["on"] != false {
				t.Errorf("the group the office switched off: %v", group)
			}
		} else if group["by_office"] == true {
			t.Errorf("a group the office did not name is off by the office: %v", group)
		}
	}

	if !found {
		t.Error("More tools does not list the browser group")
	}

	// The administrator takes the rule back: the person's own setting
	// returns, untouched.
	admin.post("/api/business/rules", map[string]any{"text": []map[string]any{}, "groups_off": []string{}, "private_only": false, "audit": true})
	pat.post("/api/business/refresh", map[string]any{})

	_, screen = pat.get("/api/preferences")
	privacy, _ = screen["privacy"].(map[string]any)

	if privacy["mode"] != "open" || privacy["by_office"] == true {
		t.Errorf("after the office let go: %v", privacy)
	}
}

// The office's shared documents are a place the person can neither
// rename nor take off the list while the computer is in the office.
func TestTheOfficesPlaceIsNotThePersonsToRemove(t *testing.T) {
	admin, pat, _, _ := twoSeats(t)

	doc := filepath.Join(t.TempDir(), "prices.txt")
	if err := os.WriteFile(doc, []byte("A day of work costs what the offer says.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if code, out := admin.post("/api/business/library/publish", map[string]any{"kind": "document", "path": doc}); code != http.StatusOK {
		t.Fatalf("publishing: %d %v", code, out)
	}

	pat.post("/api/business/refresh", map[string]any{})

	_, out := pat.get("/api/places")

	var place map[string]any

	for _, p := range out["places"].([]any) {
		if p.(map[string]any)["office"] == true {
			if place != nil {
				t.Error("two places are the office's")
			}

			place = p.(map[string]any)
		}
	}

	if place == nil {
		t.Fatalf("no place is marked as the office's: %v", out["places"])
	}

	path, _ := place["path"].(string)
	if !strings.HasPrefix(path, pat.b.Root) {
		t.Errorf("the office's place is %q, outside the assistant's folder", path)
	}

	for _, step := range []struct {
		path string
		body map[string]any
	}{
		{"/api/places/forget", map[string]any{"path": path}},
		{"/api/places/rename", map[string]any{"path": path, "name": "Mine now"}},
	} {
		code, out := pat.post(step.path, step.body)
		if code != http.StatusConflict || out["why"] != OfficePlaceWhy || out["error"] == "" {
			t.Errorf("POST %s on the office's place: %d %v", step.path, code, out)
		}
	}

	_, after := pat.get("/api/places")
	if len(after["places"].([]any)) != len(out["places"].([]any)) {
		t.Error("a refused step changed the places")
	}
}

// A new key is read and said before it is used: what it is for, or why it
// is none; nothing changes, and the key is in no answer.
func TestANewKeyIsReadBeforeItIsUsed(t *testing.T) {
	admin, pat, _, key := twoSeats(t)

	before := admin.office()["version"]

	code, out, raw, _ := admin.call("POST", "/api/business/licence/check", map[string]any{"key": key}, true)
	lic, _ := out["licence"].(map[string]any)

	if code != http.StatusOK || lic["company"] != "Example Office Ltd" || lic["seats"] != float64(3) || lic["until"] != "2099-12-31" ||
		lic["id"] != "B-2026-0007" || lic["status"].(map[string]any)["works"] != true {
		t.Fatalf("reading a key: %d %v", code, out)
	}

	if strings.Contains(raw, key) {
		t.Error("the answer carries the key itself")
	}

	code, out, raw, _ = admin.call("POST", "/api/business/licence/check", map[string]any{"key": key[:len(key)-6] + "AAAAAA"}, true)
	if code != http.StatusConflict || out["why"] != office.BadLicence || out["licence_why"] != "bad_signature" || strings.Contains(raw, key[:40]) {
		t.Errorf("reading a changed key: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/licence/check", map[string]any{"key": "hello"}); code != http.StatusConflict || out["licence_why"] != "bad_shape" {
		t.Errorf("reading what is no key: %d %v", code, out)
	}

	if after := admin.office()["version"]; after != before {
		t.Errorf("reading a key changed the office: version %v, then %v", before, after)
	}

	// Only the computer that holds the office's key reads one.
	if code, out := pat.post("/api/business/licence/check", map[string]any{"key": key}); code != http.StatusConflict || out["why"] != seat.NotAdmin {
		t.Errorf("a member read a key: %d %v", code, out)
	}
}

// "Export CSV" in the assistant's own window writes the table into the
// person's documents and says where: a new file each time, theirs only.
func TestTheLogIsSavedAsAFileOfThePersons(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	admin, pat, _, _ := twoSeats(t)

	// The administrator's own lines reach the folder at a look.
	admin.post("/api/business/refresh", map[string]any{})

	code, out := admin.post("/api/business/audit/save", map[string]any{"seat": "", "from": "", "to": "", "lang": "bg"})
	saved, _ := out["saved"].(map[string]any)

	if code != http.StatusOK || saved == nil {
		t.Fatalf("saving the log: %d %v", code, out)
	}

	path, _ := saved["path"].(string)
	name, _ := saved["name"].(string)

	if filepath.Dir(path) != brain.DocumentsFolder() || saved["folder"] != brain.DocumentsFolder() || filepath.Base(path) != name ||
		!strings.HasPrefix(name, "office-log-") || !strings.HasSuffix(name, ".csv") || !strings.HasPrefix(path, home) {
		t.Fatalf("where the log was saved: %v", saved)
	}

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the saved file: %v %v", info, err)
	}

	raw, _ := os.ReadFile(path)
	text := string(raw)
	lines := int(saved["lines"].(float64))

	// The table has its head and one row for each line said.
	if lines < 2 || strings.Count(strings.TrimSpace(text), "\n") != lines || !strings.Contains(text, "Vera") {
		t.Errorf("%d lines said, and the file is:\n%s", lines, text)
	}

	// Bulgarian headings were asked for.
	if !strings.ContainsAny(strings.SplitN(text, "\n", 2)[0], "абвгдежзийклмнопрстуфхцчшщъьюя") {
		t.Errorf("the head of a Bulgarian table: %q", strings.SplitN(text, "\n", 2)[0])
	}

	// Again: beside the first, never over it.
	code, out = admin.post("/api/business/audit/save", map[string]any{"seat": "", "from": "", "to": "", "lang": "en"})
	second, _ := out["saved"].(map[string]any)

	if code != http.StatusOK || second["path"] == path || !strings.HasSuffix(second["name"].(string), " (2).csv") {
		t.Errorf("saving again: %d %v", code, out)
	}

	if again, _ := os.ReadFile(path); string(again) != text {
		t.Error("the first file was written over")
	}

	// A member saves their own lines only.
	code, out = pat.post("/api/business/audit/save", map[string]any{"seat": "", "from": "", "to": "", "lang": "en"})
	if code != http.StatusOK {
		t.Fatalf("a member saving their own lines: %d %v", code, out)
	}

	mine, _ := os.ReadFile(out["saved"].(map[string]any)["path"].(string))
	if strings.Contains(string(mine), "Started the office") || !strings.Contains(string(mine), "Joined the office") {
		t.Errorf("a member's file:\n%s", mine)
	}

	// An unknown field is refused like everywhere under the prefix.
	if code, out := admin.post("/api/business/audit/save", map[string]any{"seat": "", "folder": "/tmp"}); code != http.StatusBadRequest || out["why"] != seat.BadRequest {
		t.Errorf("a save that names a folder: %d %v", code, out)
	}
}

// The page is told what the office ended, beside what still waits.
func TestTheRequestsCarryWhatTheOfficeEnded(t *testing.T) {
	_, pat, _, _ := twoSeats(t)

	code, out := pat.get("/api/business/requests")
	if code != http.StatusOK {
		t.Fatalf("the requests: %d %v", code, out)
	}

	for _, part := range []string{"for_me", "mine", "ended"} {
		if list, is := out[part].([]any); !is || len(list) != 0 {
			t.Errorf("%s with nothing asked: %v", part, out[part])
		}
	}
}
