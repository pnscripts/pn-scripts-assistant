package server

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/brain"
)

/*
 * What the independent review of step 11 found (13.12.2026), each held by a
 * test that failed on the commit before its fix.
 */

/*
 * Reading aloud never ends in silence without a reason, and never in a
 * fault that is none. The voice stopped on purpose ends its player with an
 * error of the player's own ("signal: killed"): that used to come back as
 * "Could not read it aloud". A long answer is read only at its beginning,
 * and an answer of code alone has nothing a voice can say: both are told.
 */
func TestTheSpeakRouteSaysHowTheReadingEnded(t *testing.T) {
	long := strings.Repeat("This sentence is here to be long. ", 40)

	for _, c := range []struct {
		name            string
		text            string
		err             error
		stopped, silent bool
		problem         string
		want            string
	}{
		{"said to the end", "Hello there.", nil, false, false, "", `{"silent":false,"speaking":true}`},
		{"a silent program", "Hello there.", nil, false, true, "", `{"silent":true,"speaking":true}`},
		{"stopped on purpose", "Hello there.", errors.New("signal: killed"), true, false, "", `{"silent":false,"speaking":true,"stopped":true}`},
		{"stopped, and the player ended cleanly", "Hello there.", nil, true, false, "", `{"silent":false,"speaking":true,"stopped":true}`},
		{"a fault", "Hello there.", errors.New("no sound device"), false, false, "no sound device", `null`},
		{"longer than one utterance", long, nil, false, false, "", `{"cut":true,"silent":false,"speaking":true}`},
		{"only spaces", "  \n ", nil, false, false, "", `{"nothing":true,"silent":false,"speaking":true}`},
	} {
		said, problem := spoken(c.text, c.err, c.stopped, c.silent)
		if problem != c.problem {
			t.Errorf("%s: the problem is %q, want %q", c.name, problem, c.problem)
		}

		raw, _ := json.Marshal(said)

		if string(raw) != c.want {
			t.Errorf("%s: answered %s, want %s", c.name, raw, c.want)
		}
	}

	// Code alone is read as the word for it, so it is not "nothing"; what
	// matters is that neither mark is set by guesswork.
	said, _ := spoken("```\nls -la\n```", nil, false, false)
	if said["cut"] != nil {
		t.Errorf("a short answer of code was called cut: %v", said)
	}

	// And the route counts the stops around its own utterance, since the
	// mark "interrupted" stays set until the next spoken turn.
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}

	for _, line := range []string{
		"cutsBefore := speech.Interrupts()",
		"said, problem := spoken(body.Text, err, speech.Interrupts() != cutsBefore, speech.Silent())",
	} {
		if !strings.Contains(string(src), line) {
			t.Errorf("handleSpeak no longer has %q", line)
		}
	}
}

/*
 * The row under an answer: one answer is read at a time (a second would
 * wait behind the first and its Stop would stop the wrong one), not at all
 * in conversation mode (stopping it there would cut the answer being
 * given), and each ending has its line. Copy leaves the focus on its
 * button, whichever way the text was copied.
 */
func TestTheAnswerRowReadsOneAnswerAtATimeAndSaysHowItEnded(t *testing.T) {
	got := runStep(t, `
load('answer.js');
const A = window.pnAnswer;
const posts = [];
let release = null;
let why = '';
const make = () => { const r = A.actions({
    text: 'An answer.', question: 'A question?', ask: () => true,
    post: (p, b) => { posts.push(p); if (p !== '/api/speak') return Promise.resolve({});
        return new Promise((ok, no) => { release = (answer, fails) => (fails ? no(new Error(fails)) : ok(answer)); }); },
    canSpeak: () => true, here: () => true, mayRead: () => why,
}); body.appendChild(r); return r; };
const one = make(); const two = make();
const btn = (r, act) => r.querySelectorAll('button').find((b) => b.dataset.act === act);
const said = (r) => { const p = r.querySelector('.answer-said'); return p.hidden ? '' : p.textContent; };
const speaks = () => posts.filter((p) => p === '/api/speak').length;
const read = async (r, answer, fails) => { btn(r, 'read').click(); await settle(); release(answer, fails); await settle(); return said(r); };

// One at a time.
btn(one, 'read').click(); await settle();
btn(two, 'read').click(); await settle();
out.second = [said(two), speaks(), btn(two, 'read').classList.contains('is-reading')];
release({ speaking: true }); await settle();
out.afterFirst = said(one);
btn(two, 'read').click(); await settle();
out.thenTheSecond = [speaks(), btn(two, 'read').classList.contains('is-reading')];
release({ speaking: true }); await settle();

// How it ended.
out.cut = await read(one, { speaking: true, cut: true });
out.nothing = await read(one, { speaking: true, nothing: true });
out.stopped = await read(one, { speaking: true, stopped: true, cut: true });
out.silent = await read(one, { speaking: true, silent: true, cut: true });
out.failed = await read(one, null, 'no sound device');
out.plain = await read(one, undefined);
// A fault frees the voice for the next answer.
out.afterAFault = await read(two, { speaking: true, cut: true });

// The answer being read is no longer on the page (a new conversation was
// started): a press on another stops that reading and reads this one.
btn(one, 'read').click(); await settle();
const old = release;
one.remove();
const sofar = posts.length;
btn(two, 'read').click(); await settle();
out.gone = [posts.slice(sofar), said(two) === 'ans.oneAtATime', btn(two, 'read').classList.contains('is-reading')];
old({ speaking: true, stopped: true }); await settle();
out.goneStillReading = btn(two, 'read').classList.contains('is-reading');
release({ speaking: true }); await settle();
out.goneDone = [said(two), btn(two, 'read').classList.contains('is-reading')];
body.appendChild(one);

// Conversation mode: said, and the program is not asked.
why = 'ans.talkOn';
const before = posts.length;
btn(one, 'read').click(); await settle();
out.talkOn = [said(one), posts.length - before];
why = '';

// Copy, the older way: the focus comes back to the button.
document.execCommand = () => true;
btn(one, 'copy').focus();
btn(one, 'copy').click(); await settle();
out.copied = [said(one), focused === btn(one, 'copy')];
`)

	want(t, got, map[string]string{
		"second":           `["ans.oneAtATime",1,false]`,
		"afterFirst":       `""`,
		"thenTheSecond":    `[2,true]`,
		"cut":              `"ans.readPart"`,
		"nothing":          `"ans.nothing"`,
		"stopped":          `""`,
		"silent":           `"ans.silent"`,
		"failed":           `"ans.readFailed{\"why\":\"no sound device\"}"`,
		"plain":            `""`,
		"afterAFault":      `"ans.readPart"`,
		"gone":             `[["/api/interrupt","/api/speak"],false,true]`,
		"goneStillReading": `true`,
		"goneDone":         `["",false]`,
		"talkOn":           `["ans.talkOn",0]`,
		"copied":           `["ans.copied",true]`,
	})

	js := readAsset(t, filepath.Join("js", "i18n.js"))

	for _, key := range []string{"ans.readPart", "ans.nothing", "ans.oneAtATime", "ans.talkOn", "cmdk.openMac", "phone.n.waitsOne", "phone.n.waitsMany"} {
		en, bg := strings2(t, js, key)
		if en == "" || bg == "" || en == bg && !strings.HasPrefix(key, "cmdk.") {
			t.Errorf("%s: %q / %q", key, en, bg)
		}
	}
}

// inConsole runs top-level pieces of console.js with everything they do not
// define standing in as a thing that takes any call: what is under test is
// what the piece hands on, not the page around it.
func inConsole(t *testing.T, pieces, script string) map[string]json.RawMessage {
	t.Helper()

	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}

	dir := t.TempDir()

	os.WriteFile(filepath.Join(dir, "pieces.js"), []byte(pieces), 0o644)
	os.WriteFile(filepath.Join(dir, "run.js"), []byte(`
const fs = require('fs');
const stub = new Proxy(function () {}, { get: (t, k) => (k === Symbol.toPrimitive ? () => '' : k === 'then' ? undefined : stub), apply: () => stub, set: () => true });
const known = {};
const scope = new Proxy(known, {
    has: (t, k) => typeof k === 'string' && k !== 'known' && k !== 'out',
    get: (t, k) => (k === Symbol.unscopables ? undefined : k in t ? t[k] : k in globalThis ? globalThis[k] : stub),
});
const made = new Function('scope', 'with (scope) { ' + fs.readFileSync(process.argv[2], 'utf8') + '\nreturn { send: typeof send === "function" ? send : null, shownAnswers: typeof shownAnswers === "function" ? shownAnswers : null, answeredBy: typeof answeredBy === "function" ? answeredBy : null, addMessage: typeof addMessage === "function" ? addMessage : null, NOT_ANSWERS: typeof NOT_ANSWERS === "undefined" ? null : NOT_ANSWERS, restoreConversation: typeof restoreConversation === "function" ? restoreConversation : null }; }')(scope);
const out = {};
(async () => {
`+script+`
    console.log(JSON.stringify(out));
})().catch((e) => { console.error(e); process.exit(1); });
`), 0o644)

	raw, err := exec.Command("node", filepath.Join(dir, "run.js"), filepath.Join(dir, "pieces.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, raw)
	}

	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}

	return got
}

/*
 * A choice pressed under a question goes to the program as its number.
 * Asked again later, that number would be read as a choice of whatever
 * question is the latest by then: the answer to a pressed choice offers no
 * Repeat. A typed question does, with its own words.
 */
func TestAPressedChoiceIsNotAQuestionToRepeat(t *testing.T) {
	src := readAsset(t, filepath.Join("js", "console.js"))

	got := inConsole(t, consoleFunction(t, src, "async function send(")+"\n"+consoleFunction(t, src, "function answersAQuestion("), `
    const added = [];
    known.state = { busy: false, brainName: 'Assistant', conversationId: 1 };
    known.talking = { on: false };
    known.window = { dispatchEvent() {} };
    known.document = { querySelectorAll: () => [], createElement: () => ({ appendChild(c) { (this.kids = this.kids || []).push(c); }, addEventListener(t, f) { this.press = f; }, querySelectorAll: () => [] }) };
    known.addMessage = (who, text, o) => { added.push([who, text, o && o.answered === undefined ? 'unset' : o && o.answered]); return {}; };
    let open = [];
    const msg = (buttons) => ({ querySelectorAll: (sel) => (sel === '.answer' ? buttons : []) });
    let msgs = [];
    known.document.querySelectorAll = (sel) => (sel === '#transcript .answer' ? open : sel === '#transcript .msg' ? msgs : []);
    known.api = { post: async () => ({ reply: 'Done.', conversation_id: 1 }) };
    await made.send('How much do we owe?');
    out.typed = added.filter((a) => a[0] === 'Assistant');
    added.length = 0;
    await made.send('2', { asChoice: true });
    out.chosen = added.filter((a) => a[0] === 'Assistant');

    // A choice typed under a question that is still open ("2", or words of
    // one's own) answers that question too: no Repeat. Once the question
    // has been answered, what is typed is a question again.
    open = [{ disabled: false }, { disabled: false }];
    msgs = [msg([]), msg(open)];
    added.length = 0;
    await made.send('2');
    out.typedChoice = added.filter((a) => a[0] === 'Assistant');
    out.closed = open.every((b) => b.disabled);
    added.length = 0;
    await made.send('And how much last month?');
    out.afterwards = added.filter((a) => a[0] === 'Assistant');

    // Only the latest message counts: an older question whose buttons were
    // never closed (a conversation shown again after a restart, a spoken
    // turn) does not take Repeat away from everything after it.
    const older = [{ disabled: false }];
    open = older;
    msgs = [msg(older), msg([])];
    added.length = 0;
    await made.send('What is on today?');
    out.olderQuestion = added.filter((a) => a[0] === 'Assistant');
`)

	want(t, got, map[string]string{
		"typed":  `[["Assistant","Done.","How much do we owe?"]]`,
		"chosen": `[["Assistant","Done.",""]]`,

		"typedChoice": `[["Assistant","Done.",""]]`,
		"closed":      `true`,
		"afterwards":  `[["Assistant","Done.","And how much last month?"]]`,

		"olderQuestion": `[["Assistant","Done.","What is on today?"]]`,
	})

	// Said aloud in conversation mode, the same.
	for _, line := range []string{
		"            const choice = answersAQuestion();\n            addMessage('you', said);",
		"addMessage(state.brainName, reply.reply, { cssClass: 'brain', answered: choice ? '' : said });",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("console.js no longer has %q", line)
		}
	}

	// And the buttons under a question send their number as a choice.
	got = inConsole(t, consoleFunction(t, src, "function shownAnswers("), `
    const sent = [];
    known.document = { createElement: () => ({ appendChild(c) { (this.kids = this.kids || []).push(c); }, addEventListener(t, f) { this.press = f; }, querySelectorAll: () => [] }) };
    known.send = (text, o) => { sent.push([text, o || null]); };
    const row = made.shownAnswers('1. The first (Recommended)\n2. The second\n3. Something else');
    out.row = Boolean(row && row.kids && row.kids.length >= 2);
    if (out.row) row.kids[1].press();
    out.sent = sent;
`)

	want(t, got, map[string]string{
		"row":  `true`,
		"sent": `[["2",{"asChoice":true}]]`,
	})
}

/*
 * A kept conversation shown again: an answer has the question before it, an
 * answer with none before it (the assistant spoke first, or twice) has no
 * Repeat, and what the program kept in place of an answer that never came
 * is not an answer: no row under it, and the next answer does not take its
 * question either.
 */
func TestAKeptConversationGivesEachAnswerItsOwnQuestion(t *testing.T) {
	src := readAsset(t, filepath.Join("js", "console.js"))

	const list = "const NOT_ANSWERS = ['cc.note.lost', 'cc.note.stopped'];\n"
	if !strings.Contains(src, "\n"+list) {
		t.Fatal("console.js has no list of what is kept in place of an answer")
	}

	js := readAsset(t, filepath.Join("js", "i18n.js"))
	lost, lostBG := strings2(t, js, "cc.note.lost")
	stopped, stoppedBG := strings2(t, js, "cc.note.stopped")

	// The two notes are the program's own, word for word, or the page
	// would not know them.
	if lost != brain.NoteTurnLost || stopped != brain.NoteTurnStopped {
		t.Errorf("i18n.js knows %q and %q; the program keeps %q and %q", lost, stopped, brain.NoteTurnLost, brain.NoteTurnStopped)
	}

	if lostBG == lost || stoppedBG == stopped || lostBG == "" || stoppedBG == "" {
		t.Errorf("the notes have no Bulgarian: %q, %q", lostBG, stoppedBG)
	}

	english, _ := json.Marshal([]string{lost, stopped})

	got := inConsole(t, list+consoleFunction(t, src, "function noteFor(")+"\n"+consoleFunction(t, src, "function answeredBy("), `
    const english = `+string(english)+`;
    known.window = { pnEnglish: (key) => english[made.NOT_ANSWERS.indexOf(key)] || key };
    known.words = (key) => 'bg:' + key;
    const kept = [
        { role: 'assistant', content: 'Good morning.' },
        { role: 'user', content: 'First question?' },
        { role: 'assistant', content: 'First answer.' },
        { role: 'assistant', content: 'And one more thing.' },
        { role: 'user', content: 'Second question?' },
        { role: 'assistant', content: english[1] },
        { role: 'user', content: 'Third question?' },
        { role: 'assistant', content: ' ' + english[0] + '\n' },
        { role: 'assistant', content: 'Late words.' },
        { role: 'user', content: 'Fourth question?' },
        { role: 'assistant', content: 'Fourth answer.' },
    ];
    out.answered = made.answeredBy(kept).map((a) => a.answered);
    out.yours = made.answeredBy(kept).map((a) => a.yours).filter(Boolean).length;
    out.same = made.answeredBy(kept).every((a, i) => a.message === kept[i]);
    out.shown = made.answeredBy(kept).map((a) => a.text).filter((text, i) => text !== kept[i].content);
`)

	want(t, got, map[string]string{
		"answered": `["",null,"First question?","",null,null,null,null,"",null,"Fourth question?"]`,
		"yours":    `4`,
		"same":     `true`,
		// Shown in the page's language, everything else as it was kept.
		"shown": `["bg:cc.note.stopped","bg:cc.note.lost"]`,
	})

	// Both places that show a kept conversation go through it, and the row
	// is for the assistant's own words only.
	for _, line := range []string{
		"answeredBy(said).forEach(({ message: m, yours, answered, text }) => {",
		"yours ? { cssClass: 'you' } : { cssClass: 'brain', sources: m.sources || [], answered }",
		"        .forEach(({ message: m, answered, text }, i, all) => {",
		"                    answered,\n",
		"if (answered !== null && window.pnAnswer && cssClass.includes('brain') && who !== 'system') {",
		"mayRead: () => (talking.on || talking.running ? 'ans.talkOn' : ''),",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("console.js no longer has %q", line)
		}
	}
}

/*
 * The commands, as the review broke them: the key by its place (a Bulgarian
 * keyboard types a Cyrillic letter there), never over a page that replaced
 * this one (the locked screen of a device not yet connected), the search
 * opened as the menu's own button opens it, Enter that ends a composed word
 * left to the word, and Cmd on a Mac's button.
 */
func TestTheCommandsOnOtherKeyboardsAndOtherPages(t *testing.T) {
	got := runStep(t, paletteDOM+`
// A Bulgarian keyboard: the K key types "к" (phonetic) or "н" (the standard).
out.cyrillic = [];
for (const letter of ['к', 'н']) {
    const ev = key(letter, { ctrlKey: true, code: 'KeyK' });
    out.cyrillic.push(P.isOpen() && ev.defaultPrevented);
    key('Escape');
}
key('к', { ctrlKey: true, code: 'KeyR' });
out.anotherKey = P.isOpen();
// A Latin layout where that place types another letter (Dvorak: T): the
// letter decides, so Ctrl+T stays the browser's.
const dvorak = key('t', { ctrlKey: true, code: 'KeyK' });
out.dvorak = [P.isOpen(), dvorak.defaultPrevented === true];

// Enter that ends a word being composed is not a command.
P.open();
key('Enter', { isComposing: true });
out.composing = [P.isOpen(), clicks.length, fresh];
P.close();

// The page replaced by the locked screen: nothing opens, nothing is held.
const locked = h('main', { class: 'pairing' });
for (const c of [warning, shellEl, first, pal, tag]) { c.remove(); c.isConnected = false; }
body.appendChild(locked);
key('k', { ctrlKey: true });
out.locked = [P.isOpen(), pal.hidden, locked.inert === true];
`)

	want(t, got, map[string]string{
		"cyrillic":   `[true,true]`,
		"anotherKey": `false`,
		"dvorak":     `[false,false]`,
		"composing":  `[true,0,0]`,
		"locked":     `[false,true,false]`,
	})

	// On a phone the search is on the menu screen: opened by the menu's own
	// button, so what that button reads (the counts, this phone) is read.
	phone := runStep(t, strings.Replace(paletteDOM, "load('palette.js');",
		"const menuButton = h('button', { id: 'menu-open' }); let pressed = 0;\nmenuButton.addEventListener('click', () => { pressed++; });\n"+
			"shellEl.appendChild(menuButton);\ndocument.getElementById('nav').gone = true;\n"+
			"window.navigator = { platform: 'MacIntel' };\ndocument.getElementById('palette-open').appendChild(h('kbd'));\nload('palette.js');", 1)+`
P.open();
type('nav2.searchLabel');
key('Enter');
out.search = [pressed, menus];
const opener = document.getElementById('palette-open');
out.mac = [opener.querySelector('kbd').textContent, opener.dataset.i18nLabel, opener.getAttribute('aria-label')];
`)

	want(t, phone, map[string]string{
		"search": `[1,0]`,
		"mac":    `["Cmd+K","cmdk.openMac","cmdk.openMac"]`,
	})
}

/*
 * The commands and the first run's question (profiles.js) both put what is
 * behind them out of reach, and neither undoes the other: the question
 * closes the commands and takes over, and a redraw with no question to ask
 * leaves alone what the commands hold.
 */
func TestTheCommandsAndTheFirstQuestionDoNotUndoEachOther(t *testing.T) {
	got := runStep(t, strings.Replace(paletteDOM, "load('palette.js');", `
for (const id of ['fp-groups', 'fp-gives', 'fp-lang-bg', 'fp-lang-en', 'fp-said']) first.appendChild(h('div', { id }));
first.inert = false;
first.hidden = true;
let profiles = { answered: true, chosen: [], groups: [], catalogue: { groups: [{ en: 'Work', bg: 'Работа', profiles: [{ key: 'office', en: 'Office', bg: 'Офис', what_en: '', what_bg: '', extras: [] }] }] } };
fetch_ = async () => ({ ok: true, json: async () => profiles });
document.readyState = 'complete';
document.createTextNode = (text) => { const n = h('span'); n.textContent = text; return n; };
if (!El.prototype.replaceChildren) El.prototype.replaceChildren = function (...kids) { this.children = []; for (const k of kids) this.appendChild(k); };
if (!El.prototype.append) El.prototype.append = function (...kids) { for (const k of kids) this.appendChild(k); };
load('palette.js');
load('profiles.js');`, 1)+`
await settle();
out.start = [first.hidden, shellEl.inert === true];

// The commands are open and the profiles are read again (More tools
// changed): what is behind the commands stays out of reach.
P.open();
window.dispatchEvent({ type: 'pn-extras' });
await settle();
out.redrawn = [P.isOpen(), shellEl.inert, first.inert, pal.inert === true, warning.inert === true];
P.close();
out.closed = [shellEl.inert, first.inert];

// The question must be asked while the commands are open: they close, the
// question is in reach, and what is behind it is not.
P.open();
profiles = Object.assign({}, profiles, { answered: false });
window.dispatchEvent({ type: 'pn-extras' });
await settle();
out.asked = [P.isOpen(), first.hidden, first.inert === true, shellEl.inert, warning.inert === true];
key('k', { ctrlKey: true });
out.notOverIt = P.isOpen();

// Answered: everything is in reach again, the commands too.
profiles = Object.assign({}, profiles, { answered: true });
window.dispatchEvent({ type: 'pn-extras' });
await settle();
out.answered = [first.hidden, shellEl.inert, pal.inert === true];
key('k', { ctrlKey: true });
out.opensAgain = [P.isOpen(), shellEl.inert];
`)

	want(t, got, map[string]string{
		"start":      `[true,false]`,
		"redrawn":    `[true,true,true,false,false]`,
		"closed":     `[false,false]`,
		"asked":      `[false,false,false,true,false]`,
		"notOverIt":  `false`,
		"answered":   `[true,false,false]`,
		"opensAgain": `[true,true]`,
	})
}
