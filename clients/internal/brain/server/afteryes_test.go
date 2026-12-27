package server

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/store"
)

/*
 * After a yes the page says what became of the action by its status (review
 * pass 3 of 2.0.9): a command that failed has no "error", and the chat wrote
 * "Done: Exited with code 1. rm: cannot remove ...". The scripts of the page
 * themselves, on what the server really answers.
 */
func TestAfterAYesThePageSaysHowItEnded(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	type answer struct {
		Invocation map[string]any `json:"invocation"`
		Error      string         `json:"error,omitempty"`
	}

	answers := []answer{
		{Invocation: map[string]any{"status": "done", "result": "Written."}},
		{Invocation: map[string]any{"status": "failed", "result": "Exited with code 1.\n\nrm: cannot remove 'a'"}},
		{Invocation: map[string]any{"status": "failed", "result": "The service answered: no such event."}},
		{Invocation: map[string]any{"status": "done", "result": "Exited with code 4.\n\ninactive"}},
		{Invocation: map[string]any{"status": "failed", "result": "x"}, Error: "refused"},
		{Invocation: map[string]any{"status": "pending"}},
	}

	dir := t.TempDir()

	for _, name := range []string{"status.js", "console.js", "day.js", "routines.js", "room.js", "i18n.js"} {
		src, err := assets.ReadFile("assets/js/" + name)
		if err != nil {
			t.Fatal(err)
		}

		_ = os.WriteFile(filepath.Join(dir, name), src, 0o600)
	}

	given, _ := json.Marshal(answers)

	_ = os.WriteFile(filepath.Join(dir, "run.js"), []byte(`
const fs = require('fs');
const read = (n) => fs.readFileSync(process.argv[2] + '/' + n, 'utf8');
const cut = (src, from, to) => { const a = src.indexOf(from); if (a < 0) return ''; return src.slice(a, src.indexOf(to, a) + to.length); };
const words = read('i18n.js');
let at = 0;
const T = (k, v) => {
    const m = words.match(new RegExp("'" + k.replace(/\./g, '\\.') + "': \\[\\s*('(?:[^'\\\\]|\\\\.)*'),\\s*('(?:[^'\\\\]|\\\\.)*')"));
    let s = m ? eval(m[1 + at]) : k;
    for (const [n, x] of Object.entries(v || {})) s = s.split('{' + n + '}').join(x);
    return s;
};
(async () => {
    const out = {};
    for (const lang of ['en', 'bg']) {
        at = lang === 'bg' ? 1 : 0;
        for (const page of ['chat', 'day', 'routines', 'room']) {
            const said = [];
            for (const a of `+string(given)+`) {
                const window = { dispatchEvent() {}, pnT: T };
                new Function('window', 'T', cut(read('status.js'), 'window.pnAfterYes = ', '\n    };\n'))(window, T);
                const api = { post: async () => a };
                const fetch = async () => ({ ok: true, json: async () => a });
                const none = () => {};
                let last = '';
                if (page === 'chat') {
                    await new Function('window', 'words', 'api', 'addMessage', 'refreshApprovals', 'refreshLessons', 'refreshDrives', 'refreshActivity', 'refreshStatus',
                        cut(read('console.js'), 'async function decide(', '\n}\n') + "; return decide(1, 'approve');")(
                        window, T, api, (_, text) => { last = text; }, none, none, none, none, none);
                } else if (page === 'day') {
                    await new Function('window', 'T', 'post', 'act', 'say', cut(read('day.js'), '    function decide(', '\n    }\n') + "; return decide(1, 'approve');")(
                        window, T, async () => a, (f) => f(), (_, text) => { last = text; });
                } else if (page === 'routines') {
                    await new Function('window', 'T', 'post', 'act', 'say', cut(read('routines.js'), '    function decideAll(', '\n    }\n') + "; return decideAll({ waiting: [{ id: 1 }] });")(
                        window, T, async () => a, (f) => f(), (text) => { last = text; });
                } else {
                    last = await new Function('window', 'T', 'fetch', 'refresh', 'notHere', 'atTheComputer', "let amiss = '';" + cut(read('room.js'), '    async function decide(', '\n    }\n') +
                        "; return decide(1, true).then(() => amiss);")(window, T, fetch, none, false, false);
                }
                said.push(last);
            }
            out[lang + ' ' + page] = said;
        }
    }
    process.stdout.write(JSON.stringify(out));
})().catch((e) => { console.error(e); process.exit(1); });
`), 0o600)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js"), dir).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, raw)
	}

	var got map[string][]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v %s", err, raw)
	}

	amiss := map[string][]string{
		"en": {"Failed: ended with code 1. rm: cannot remove 'a'", "Failed: The service answered: no such event.", "The command ended with code 4. inactive", "Failed: refused"},
		"bg": {"Не стана: приключи с код 1. rm: cannot remove 'a'", "Не стана: The service answered: no such event.", "Командата приключи с код 4. inactive", "Не стана: refused"},
	}

	for _, lang := range []string{"en", "bg"} {
		for _, page := range []string{"chat", "day", "routines", "room"} {
			said := got[lang+" "+page]
			if len(said) != len(answers) {
				t.Fatalf("%s %s: %q", lang, page, said)
			}

			if strings.Join(said[1:5], "|") != strings.Join(amiss[lang], "|") {
				t.Errorf("%s %s: %q", lang, page, said)
			}

			for _, one := range []string{said[0], said[5]} {
				if strings.Contains(one, "Failed") || strings.Contains(one, "Не стана") || (one == "") != (page == "room") {
					t.Errorf("%s %s, done: %q", lang, page, one)
				}
			}
		}
	}
}

// A message nobody confirmed is not "not sent" on the Mail page, and a
// second sending is asked about by itself.
func TestAnUnconfirmedDraftIsNotSentAgainUnasked(t *testing.T) {
	ts, db, _ := newServer(t)

	d, err := db.AddDraft("anna@example.com", "Offer", "Thanks.", "", "")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := db.ClaimDraft(d.ID); err != nil {
		t.Fatal(err)
	}

	if err := db.UnconfirmedDraft(d.ID, "no answer"); err != nil {
		t.Fatal(err)
	}

	var list struct {
		Waiting []store.Draft `json:"waiting"`
	}

	windowGet(t, ts.URL+"/api/mail/drafts", &list)

	if len(list.Waiting) != 1 || list.Waiting[0].Status != "unconfirmed" {
		t.Errorf("%+v", list)
	}

	send := ts.URL + "/api/mail/send/1"
	if code := sendJSON(t, send, nil, nil); code != http.StatusConflict {
		t.Errorf("sent again unasked: %d", code)
	}

	// Asked again and a yes: it goes on (and stops at the missing account).
	if code := sendJSON(t, send+"?again=yes", nil, nil); code != http.StatusBadRequest {
		t.Errorf("after the second yes: %d", code)
	}

	// It can still be changed and thrown away.
	if _, err := db.ChangeDraft(d.ID, d.To, d.Subject, "Thank you."); err != nil {
		t.Error(err)
	}

	if err := db.SetDraftStatus(d.ID, store.DraftDiscarded, ""); err != nil {
		t.Error(err)
	}

}
