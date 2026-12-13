package server

import (
	"net/http"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/routines"
)

/*
 * The Automatic tasks screen's routes (interface 2.0, step 7). A routine is
 * work that starts with nobody asking, so only the window makes, changes,
 * switches or removes one: not a program on this computer without the
 * window's key, and not a paired device, not even with every right. Such a
 * device reads the list (and answers the cards a run waits on through
 * /api/approvals, as everywhere).
 */

func TestOnlyTheWindowSetsUpAnAutomaticTask(t *testing.T) {
	s, got := guarded(t, config.ReachNetwork)

	code, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")
	phone := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	posts := []string{"/api/routines/new", "/api/routines/1/change", "/api/routines/1/on", "/api/routines/1/delete"}

	for _, path := range posts {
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

	// Reading: the window's key from this computer; a paired phone reads.
	*got = false

	if w := askWith(s, "GET", "/api/routines", here, "", nil); w.Code != http.StatusForbidden || *got {
		t.Errorf("another program here read the automatic tasks (%d)", w.Code)
	}

	*got = false

	if askWith(s, "GET", "/api/routines", "192.168.1.9:4000", "", phone); !*got {
		t.Error("a paired phone cannot read the automatic tasks")
	}
}

func TestAnAutomaticTaskIsMadeChangedSwitchedAndRemoved(t *testing.T) {
	ts, _, b := newServer(t)

	// From a template, in Bulgarian.
	status, made := codePost(t, ts.URL+"/api/routines/new", `{"template":"memory-backup","lang":"bg"}`)
	if status != 200 || made["title"] != "Резервно копие на паметта всяка седмица" || made["kind"] != "backup" {
		t.Fatalf("%d %v", status, made)
	}

	// In a person's own words, with a time that cannot be meant: its key.
	status, bad := codePost(t, ts.URL+"/api/routines/new",
		`{"title":"Invoices","instruction":"read the invoices","schedule":{"repeat":"daily","at":"25:00"}}`)
	if status != 400 || bad["why"] != "at" {
		t.Fatalf("%d %v", status, bad)
	}

	status, own := codePost(t, ts.URL+"/api/routines/new",
		`{"title":"Invoices","instruction":"read the invoices","schedule":{"repeat":"weekly","days":[5],"at":"16:00"}}`)
	if status != 200 || own["kind"] != "ask" {
		t.Fatalf("%d %v", status, own)
	}

	// A built-in kind is never made by naming it: only from its template.
	status, sneaky := codePost(t, ts.URL+"/api/routines/new",
		`{"kind":"mail","title":"x","instruction":"x","schedule":{"repeat":"daily","at":"08:00"}}`)
	if status != 200 || sneaky["kind"] != "ask" {
		t.Fatalf("%d %v", status, sneaky)
	}

	id := int64(own["id"].(float64))

	if status, out := codePost(t, ts.URL+"/api/routines/"+itoa(id)+"/change",
		`{"title":"Invoice summary","instruction":"read them","schedule":{"repeat":"weekly","days":[5],"at":"17:00"}}`); status != 200 || out["title"] != "Invoice summary" {
		t.Fatalf("%d %v", status, out)
	}

	if status, _ := codePost(t, ts.URL+"/api/routines/"+itoa(id)+"/on", `{"on":false}`); status != 200 {
		t.Fatal(status)
	}

	var screen map[string]any

	windowGet(t, ts.URL+"/api/routines", &screen)

	list := screen["routines"].([]any)
	if len(list) != 3 || screen["here"] != true || len(screen["templates"].([]any)) != 9 || screen["pro"] != false {
		t.Fatalf("%v", screen)
	}

	// The four free templates first, then the five of Pro, marked.
	for i, x := range screen["templates"].([]any) {
		if marked := x.(map[string]any)["pro"] == true; marked != (i >= 4) {
			t.Errorf("template %d marked Pro: %v", i, marked)
		}
	}

	for _, r := range list {
		row := r.(map[string]any)

		if row["id"].(float64) == float64(id) && (row["on"] != false || row["next"] != nil) {
			t.Fatalf("switched off: %v", row)
		}
	}

	if status, _ := codePost(t, ts.URL+"/api/routines/"+itoa(id)+"/delete", `{}`); status != 200 {
		t.Fatal(status)
	}

	if status, out := codePost(t, ts.URL+"/api/routines/"+itoa(id)+"/on", `{"on":true}`); status != 404 || out["why"] != "gone" {
		t.Fatalf("%d %v", status, out)
	}

	if list, _ := b.DB.Routines(); len(list) != 2 {
		t.Fatalf("%d left", len(list))
	}
}

func TestTheMailScreenSwitchIsTheMailRoutine(t *testing.T) {
	ts, _, b := newServer(t)

	if status, out := codePost(t, ts.URL+"/api/settings/mail-morning", `{"on":true,"lang":"en"}`); status != 200 || out["morning"] != true {
		t.Fatalf("%d %v", status, out)
	}

	list, _ := b.DB.Routines()
	if len(list) != 1 || list[0].Title != "Morning mail summary" || !list[0].On {
		t.Fatalf("%+v", list)
	}

	if status, out := codePost(t, ts.URL+"/api/settings/mail-morning", `{"on":false}`); status != 200 || out["morning"] != false {
		t.Fatalf("%d %v", status, out)
	}

	if list, _ := b.DB.Routines(); len(list) != 1 || list[0].On {
		t.Fatalf("%+v", list)
	}
}

func TestTheMailSwitchTurnsOnNothingFromElsewhere(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	s.Handler()

	code, _, _ := s.paired.Offer(pair.Full)
	_, token, _ := s.paired.Accept(code, "phone", "192.168.1.9")
	phone := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	// The guard lets a device with every right through to the settings;
	// the handler itself says no to switching on from there.

	if w := askWith(s, "POST", "/api/settings/mail-morning", "192.168.1.9:4000", `{"on":true}`, phone); w.Code != http.StatusForbidden {
		t.Errorf("a phone switched the morning summary on (%d)", w.Code)
	}

	if list, _ := s.brain.DB.Routines(); len(list) != 0 {
		t.Fatalf("a routine was made from a phone: %+v", list)
	}

	// Switched on in the window, one mail routine switched off by hand,
	// the setting still on: a program here may not switch it back on.
	if w := askWith(s, "POST", "/api/settings/mail-morning", here, `{"on":true,"lang":"en"}`, windowKey); w.Code != 200 {
		t.Fatalf("the window: %d %s", w.Code, w.Body)
	}

	t2, _ := routines.TemplateByID("mail-summary")
	extra := routines.FromTemplate(t2, "en")
	extra.On = false

	if _, err := s.brain.DB.AddRoutine(extra); err != nil {
		t.Fatal(err)
	}

	if w := askWith(s, "POST", "/api/settings/mail-morning", here, `{"on":true}`, nil); w.Code != http.StatusForbidden {
		t.Errorf("a program here switched a mail routine back on (%d)", w.Code)
	}

	list, _ := s.brain.DB.Routines()
	if len(list) != 2 || list[1].On {
		t.Fatalf("%+v", list)
	}

	// Off is anybody's.
	if w := askWith(s, "POST", "/api/settings/mail-morning", here, `{"on":false}`, nil); w.Code != 200 {
		t.Errorf("a program here could not switch it off (%d)", w.Code)
	}
}
