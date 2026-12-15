/*
 * The first run's guide after the question (interface 2.0 step 12). One
 * screen, three steps:
 *
 *   1. what the assistant is used for: the profiles, drawn by profiles.js
 *      and saved as before (POST /api/profiles; "later" is an answer);
 *   2. a first task: a few examples that fit what was chosen. Pressing
 *      one puts it in the conversation's box and closes the guide. Nothing
 *      is sent by itself;
 *   3. a phone, if wanted: a pairing code as a picture a phone's camera
 *      opens, and the same code to type (pairbox.js).
 *
 * Every step can be skipped. The guide is shown while the question has no
 * answer; steps 2 and 3 follow in the same sitting and are not kept: what
 * they offer is always in the empty conversation and in Settings. So once
 * the question is answered or put off, the guide does not come back.
 *
 * profiles.js owns the dialog itself (shown or not, and what is behind it
 * out of reach); this script says which step it is at and draws steps 2
 * and 3. Drawn with textContent only.
 */
(function () {
    'use strict';

    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);

    // 1 while the question is open, 2 and 3 after it, 0 once the guide is
    // finished or skipped.
    let step = 1;
    let chosen = [];

    // The phone step: the last answer of /api/paired, the devices there
    // were before a code was asked for, and what was last said.
    const picked = { name: 'first' };
    let paired = null;
    let before = null;
    let said = '';
    let saidBad = false;
    let busy = false;
    let timer = null;

    // The asking for a code that is under way or was last made, and
    // whether it is under way.
    let offering = null;
    let asking = false;
    let drawn = '';

    const redraw = () => window.dispatchEvent(new CustomEvent('pn-first-run'));

    function make(tag, cls, text) {
        const e = document.createElement(tag);

        if (cls) e.className = cls;
        if (text !== undefined) e.textContent = text;

        return e;
    }

    function button(id, cls, text, onPress) {
        const b = make('button', cls, text);

        b.type = 'button';
        b.id = id;
        b.addEventListener('click', onPress);

        return b;
    }

    /* ---------- the frame: which step, its title, its buttons ---------- */

    const TITLES = {
        1: ['first.title', 'first.lead'],
        2: ['first.taskTitle', 'first.taskLead'],
        3: ['first.phoneTitle', 'first.phoneLead'],
    };

    function words(node, key) {
        if (!node) return;

        node.dataset.i18n = key;
        node.textContent = T(key);
    }

    function frame(n) {
        const steps = el('fp-steps');

        if (steps) {
            for (const li of steps.children) {
                const at = Number(li.dataset.step || 0);

                if (!at) continue;

                if (at === n) li.setAttribute('aria-current', 'step');
                else li.removeAttribute('aria-current');

                li.classList.toggle('is-done', at < n);
            }
        }

        for (const i of [1, 2, 3]) {
            const part = el('fp-step-' + i);

            if (part) part.hidden = i !== n;
        }

        words(el('fp-title'), TITLES[n][0]);
        words(el('fp-lead'), TITLES[n][1]);

        const go = el('fp-go');
        const later = el('fp-later');
        const connected = newDevices().length > 0;

        if (go) {
            go.hidden = n === 2 || (n === 3 && !connected);
            words(go, n === 3 ? 'first.done' : 'first.go');
        }

        if (later) {
            later.hidden = n === 3 && connected;
            words(later, n === 1 ? 'first.later' : (n === 2 ? 'first.skip' : 'first.phoneLater'));
        }

        if (n === 2) drawExamples();
        if (n === 3) drawPhone(true);
    }

    function goTo(n) {
        step = n;
        said = '';
        redraw();

        const title = el('fp-title');

        if (title && n) title.focus();
    }

    /* ---------- step 2: a first task ---------- */

    // What the assistant does on any computer, for when nothing was chosen
    // or the choice has fewer than four of its own (the empty conversation
    // offers the same: states.js).
    const GENERAL = ['states.ex.remind', 'states.ex.find', 'states.ex.translate', 'states.ex.remember'];

    // Every profile has an example of its own (a test holds i18n.js to it).
    function exampleKeys() {
        return chosen.map((key) => 'first.ex.' + key).concat(GENERAL).slice(0, 4);
    }

    function drawExamples() {
        const box = el('fp-examples');

        if (!box) return;

        box.textContent = '';

        for (const key of exampleKeys()) {
            const b = make('button', 'empty-conv-example fp-example', T(key));

            b.type = 'button';
            b.dataset.example = key;
            b.addEventListener('click', () => take(T(key)));
            box.appendChild(b);
        }
    }

    // The example goes into the box for the person to change or send; the
    // guide is done.
    function take(text) {
        const input = el('input');

        finish();

        if (!input) return;

        input.value = text;
        input.dispatchEvent(new Event('input'));
        input.focus();
    }

    /* ---------- step 3: a phone ---------- */

    const devices = () => (paired && paired.devices) || [];
    const newDevices = () => (before ? devices().filter((d) => !before.includes(d.id)) : []);
    const codeShown = () => !!(paired && paired.code);

    async function readPaired() {
        try {
            const res = await fetch('/api/paired', window.pnDesk ? window.pnDesk.read('/api/paired') : undefined);

            if (!res.ok) return;

            paired = await res.json();

            if (!before) before = devices().map((d) => d.id);
        } catch (err) {
            // The next look says more.
        }
    }

    function refusal(res, body) {
        if (window.pnDesk && window.pnDesk.refused(res.status, body)) return T('desk.notHereDevices');

        return (body && body.error) || String(res.status);
    }

    async function post(path, body) {
        if (busy) return null;

        busy = true;
        said = '';

        try {
            const res = await fetch(path, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
                body: JSON.stringify(body || {}),
            });
            const out = await res.json().catch(() => ({}));

            if (!res.ok) {
                said = T('reach.failedWhy', { why: refusal(res, out) });
                saidBad = true;

                return null;
            }

            return out;
        } catch (err) {
            said = T('reach.failedWhy', { why: err.message });
            saidBad = true;

            return null;
        } finally {
            busy = false;
        }
    }

    // A phone paired here talks and watches; what else it may do is
    // chosen in Reaching it, where every device is listed.
    async function showCode() {
        // One asking at a time: a second press while the first is on its
        // way is the same asking.
        if (asking) return;

        asking = true;

        // Kept, so that leaving while it is on its way still takes it
        // back (finish).
        offering = (async () => {
            await readPaired();
            await post('/api/pair/offer', { can: 'limited' });
            await readPaired();
        })();

        try {
            await offering;
        } finally {
            asking = false;
        }

        if (step !== 3) return;

        drawPhone(true);
        watch();
    }

    async function hideCode() {
        await post('/api/pair/stop', {});
        await readPaired();
        drawPhone(true);
    }

    async function allowNetwork() {
        const out = await post('/api/reach', { reach: 'network' });

        if (out) {
            said = T(out.now ? 'reach.saidNetworkNow' : 'reach.saidNetwork');
            saidBad = false;
        }

        await readPaired();
        drawPhone(true);
    }

    // Looked at while a code is on the screen: it runs out by itself, and
    // a phone that used it appears in the list.
    function watch() {
        if (timer) return;

        timer = setInterval(async () => {
            if (step !== 3 || !codeShown()) {
                clearInterval(timer);
                timer = null;

                return;
            }

            const had = newDevices().length;

            await readPaired();

            if (newDevices().length !== had) redraw();
            else drawPhone(false);
        }, 5000);
    }

    /*
     * Drawn again only when what it shows changed, so that somebody
     * choosing an address with the keyboard does not lose their place
     * every five seconds.
     */
    function drawPhone(always) {
        const box = el('fp-phone');

        if (!box) return;

        const fresh = newDevices();
        const code = codeShown();
        const left = code && window.pnPairBox ? window.pnPairBox.leftWords(paired.code_until) : '';
        const mark = JSON.stringify([code && paired.code, left, fresh.map((d) => d.id), paired && paired.reach,
            paired && paired.pairing && paired.pairing.door, said]);

        if (!always && mark === drawn) return;

        drawn = mark;
        box.textContent = '';

        if (fresh.length) {
            box.appendChild(make('p', 'fp-phone-done', T('first.phoneDone', { name: fresh[0].name })));

            if (paired.reach === 'network') {
                box.appendChild(make('p', 'fp-phone-note', T('first.phoneReaches')));
            } else {
                box.appendChild(make('p', 'fp-phone-note', T('first.phoneAllow')));
                box.appendChild(make('p', 'fp-phone-note', T('reach.netWarn')));
                box.appendChild(button('fp-phone-reach', 'day-btn day-btn-main', T('first.phoneAllowGo'), allowNetwork));
            }
        } else if (code && window.pnPairBox) {
            const pair = make('div', 'fp-pair');

            pair.id = 'fp-pair';
            window.pnPairBox.draw(pair, paired, picked);
            box.appendChild(pair);
            box.appendChild(button('fp-phone-stop', 'day-btn', T('first.phoneHide'), hideCode));
        } else {
            box.appendChild(make('p', 'fp-phone-note', T('first.phoneHow')));
            box.appendChild(make('p', 'fp-phone-note', T('first.phoneOpens')));
            box.appendChild(button('fp-phone-show', 'day-btn day-btn-main', T('first.phoneShow'), showCode));
        }

        const line = make('p', 'fp-phone-said' + (saidBad ? ' is-bad' : ''), said);

        line.setAttribute('role', 'status');
        line.setAttribute('aria-live', 'polite');
        line.hidden = !said;
        box.appendChild(line);

        // Said plainly: what the picture on the board promises and the
        // program does not do yet.
        box.appendChild(make('p', 'fp-phone-quiet', T('first.phoneNotYet')));
    }

    /* ---------- the end ---------- */

    function finish() {
        // A code nobody used is taken off the screen with the guide, and
        // with it the door for it (never mind is the window's to say).
        if (step === 3 && offering) {
            const asked = offering;

            offering = null;

            // After the code came, never before: a "never mind" that
            // arrived first would leave the code that follows it.
            asked.catch(() => {}).then(() => {
                if (codeShown() && !newDevices().length) fetch('/api/pair/stop', { method: 'POST' }).catch(() => {});
            });
        }

        if (timer) {
            clearInterval(timer);
            timer = null;
        }

        step = 0;

        // Begun by setup: say it is finished, so it does not come back.
        if (fromSetup) {
            fromSetup = false;
            fetch('/api/profiles/guide', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' }).catch(() => {});
        }

        redraw();
    }

    // Whether the setup window asked step 1 and this goes on from there.
    let fromSetup = false;

    window.pnFirstRun = {
        // Whether the guide is past the question and not yet done.
        open: () => step > 1,
        step: () => step,
        frame,

        // The question was answered (or put off): on to the first task.
        answered(list) {
            chosen = (list || []).filter((key) => key !== 'all');
            goTo(2);
        },

        // Setup asked step 1 (73CM, FirstRun): on at the step it left.
        resume(list, from) {
            if (fromSetup || step !== 1 || (from !== 2 && from !== 3)) return;

            fromSetup = true;
            chosen = (list || []).filter((key) => key !== 'all');
            goTo(from);

            if (from === 3) readPaired().then(() => drawPhone(true));
        },

        // The main button and the quiet one, on steps 2 and 3.
        go() {
            if (step === 3) finish();
        },

        later() {
            if (step === 2) {
                goTo(3);
                readPaired().then(() => drawPhone(true));

                return;
            }

            if (step === 3) finish();
        },
    };

    function start() {
        // The download card of this screen: there only while a model is
        // really being downloaded (downloads.js).
        if (window.pnDownloads && el('fp-prep')) {
            window.pnDownloads.watch(() => el('fp-prep'), () => {
                const box = el('first-profiles');

                return !!box && !box.hidden;
            });
        }

        window.addEventListener('pn-language', () => { drawn = ''; });
    }

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
    else start();
})();
