package server

import (
	"net/http"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
)

/*
 * After the setup window asked step 1 of the first run (73CM, FirstRun),
 * the program's guide goes on at the step setup left it at: the profiles
 * answer says which, and the guide says when it is finished, in the window
 * only, so it does not come back.
 */
func TestTheGuideGoesOnWhereSetupLeftIt(t *testing.T) {
	ts, _, b := newServer(t)

	if _, err := b.ChangeConfig(func(c *config.Config) {
		c.Profiles, c.ProfilesChosen, c.FirstRunFrom = []string{"office"}, true, 2
	}); err != nil {
		t.Fatal(err)
	}

	var got struct {
		Answered  bool `json:"answered"`
		GuideFrom int  `json:"guide_from"`
	}

	getJSON(t, ts.URL+"/api/profiles", &got)

	if !got.Answered || got.GuideFrom != 2 {
		t.Fatalf("the guide goes on at %d (answered %v), want 2", got.GuideFrom, got.Answered)
	}

	// Not from a program that is not the window.
	if code, _ := barePost(t, ts.URL+"/api/profiles/guide", `{}`); code != http.StatusForbidden {
		t.Fatalf("another program finished the guide: %d", code)
	}

	if b.Settings().FirstRunFrom != 2 {
		t.Fatal("the guide was finished by a refused post")
	}

	if code, _ := postBody(t, ts.URL+"/api/profiles/guide", `{}`); code != http.StatusOK {
		t.Fatalf("the window could not finish the guide: %d", code)
	}

	getJSON(t, ts.URL+"/api/profiles", &got)

	if got.GuideFrom != 0 || b.Settings().FirstRunFrom != 0 {
		t.Fatalf("a finished guide goes on at %d (settings %d)", got.GuideFrom, b.Settings().FirstRunFrom)
	}
}

// The guide in the window: setup asked step 1, so it opens at step 2 with
// what was chosen there, goes on to the phone, and says when it is finished.
func TestTheGuideOpensAtTheStepSetupLeftItAt(t *testing.T) {
	got := runFirst(t, strings.Replace(guidePage, "answered: false, chosen: []", "answered: true, chosen: ['office'], guide_from: 2", 1)+`
answers['POST /api/profiles/guide'] = () => { state = Object.assign({}, state, { guide_from: 0 }); return { body: { guide_from: 0 } }; };
out.opened = [first.hidden, stepNow(), E('fp-examples').children.map((b) => b.dataset.example)[0]];
press(E('fp-later'));
await settle();
out.phone = stepNow();
press(E('fp-later'));
await settle();
out.done = [first.hidden, window.pnFirstRun.open(), posts.slice()];
window.dispatchEvent({ type: 'pn-extras' });
await settle();
out.again = first.hidden;
`)

	want(t, got, map[string]string{
		"opened": `[false,"2:2","first.ex.office"]`,
		"phone":  `"3:3"`,
		"done":   `[true,false,["/api/profiles/guide {}"]]`,
		"again":  `true`,
	})
}
