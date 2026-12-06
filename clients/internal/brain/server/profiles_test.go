package server

import (
	"net/http"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
)

/*
 * Profiles through the window (1.6.0): read with the catalogue, chosen in
 * one post, applied at once (the count of tools offered moves), saved, and
 * refused for a key nobody has.
 */
func TestProfilesAreChosenInTheWindowAndAppliedAtOnce(t *testing.T) {
	ts, _, b := newServer(t)

	var before struct {
		Chosen    []string `json:"chosen"`
		Answered  bool     `json:"answered"`
		Offered   int      `json:"offered"`
		Catalogue struct {
			Popular []string `json:"popular"`
			Groups  []struct {
				Key      string `json:"key"`
				Profiles []struct {
					Key    string   `json:"key"`
					BG     string   `json:"bg"`
					Skills []string `json:"skills"`
				} `json:"profiles"`
			} `json:"groups"`
		} `json:"catalogue"`
	}

	getJSON(t, ts.URL+"/api/profiles", &before)

	if before.Answered || len(before.Chosen) != 0 || len(before.Catalogue.Groups) != 5 || len(before.Catalogue.Popular) == 0 {
		t.Fatalf("a new brain: %+v", before)
	}

	var after struct {
		Chosen   []string `json:"chosen"`
		Answered bool     `json:"answered"`
		Offered  int      `json:"offered"`
		Groups   []struct {
			ID   string   `json:"id"`
			On   bool     `json:"on"`
			From []string `json:"from"`
		} `json:"groups"`
	}

	if status := windowPost(t, ts.URL+"/api/profiles", `{"chosen":["developer","smallbiz"]}`, &after); status != http.StatusOK {
		t.Fatalf("choosing: %d", status)
	}

	if !after.Answered || strings.Join(after.Chosen, ",") != "smallbiz,developer" || after.Offered <= before.Offered {
		t.Errorf("after choosing: chosen %v, answered %v, offered %d (was %d)", after.Chosen, after.Answered, after.Offered, before.Offered)
	}

	for _, g := range after.Groups {
		want := g.ID == "development" || g.ID == "books"
		if g.On != want {
			t.Errorf("group %s on %v, want %v (from %v)", g.ID, g.On, want, g.From)
		}
	}

	if b.Agent.OffLimits("vat_summary") || !b.Agent.OffLimits("click") {
		t.Error("the choice was not applied to what may run")
	}

	if cfg, err := config.Load(b.Root); err != nil || strings.Join(cfg.Profiles, ",") != "smallbiz,developer" {
		t.Errorf("the settings file holds %v (%v)", cfg.Profiles, err)
	}

	for _, body := range []string{`{"chosen":["developer","root"]}`, `not json`} {
		if status := windowPost(t, ts.URL+"/api/profiles", body, nil); status != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, status)
		}
	}

	if strings.Join(b.Cfg.Profiles, ",") != "smallbiz,developer" {
		t.Errorf("a refused choice changed the profiles to %v", b.Cfg.Profiles)
	}
}

/*
 * Another program on this computer cannot choose a profile: it would
 * switch on "computer" with "everything" and then ask through the door.
 */
func TestAProgramThatIsNotTheWindowCannotChooseAProfile(t *testing.T) {
	ts, _, b := newServer(t)

	for _, body := range []string{`{"chosen":["all"]}`, `{"chosen":["computer"]}`} {
		status, said := barePost(t, ts.URL+"/api/profiles", body)

		if status != http.StatusForbidden || !strings.Contains(said, `"not the window"`) {
			t.Errorf("%s: %d %s, want a refusal that says it is not the window", body, status, said)
		}
	}

	if len(b.Cfg.Profiles) != 0 || b.Cfg.ProfilesChosen || !b.Agent.OffLimits("click") {
		t.Fatalf("a profile was chosen without the window's key: %v", b.Cfg.Profiles)
	}

	if !listed(fromTheWindowOnly, "/api/profiles") || !hereOnly("/api/profiles") {
		t.Error("/api/profiles is not held to the window and to this computer")
	}
}
