/*
 * What the brain may do on this machine.
 *
 * Its own page beside Privacy, not inside it, because they are two questions:
 * privacy is what may leave this machine, permission is what may happen on it.
 * While they were one setting the only way to let the brain do more was to let
 * more leave, and nobody would choose that trade written down plainly.
 *
 * Every capability is listed, including the ones nothing has been decided
 * about. A permissions page showing only what you have agreed to answers the
 * wrong question — the one somebody actually has is "what can this thing do".
 */
(function () {
    const el = (id) => document.getElementById(id);

    async function get(path) {
        const res = await fetch(path, { headers: { Accept: 'application/json' } });
        const body = await res.json().catch(() => ({}));

        if (!res.ok) throw new Error(body.error || `that did not work (${res.status})`);

        return body.data !== undefined ? body.data : body;
    }

    async function post(path, payload) {
        const res = await fetch(path, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
            body: JSON.stringify(payload),
        });
        const body = await res.json().catch(() => ({}));

        if (!res.ok) {
            // The window's refusal in the page's language (desk.js): this
            // page is not the window, or this is a device elsewhere.
            const refused = window.pnDesk ? window.pnDesk.refusedSaying(res.status, body) : '';
            const err = new Error(refused || body.error || `that did not work (${res.status})`);

            err.refused = refused;

            throw err;
        }

        return body.data !== undefined ? body.data : body;
    }

    // Says the window's refusal under the settings, or clears it.
    function saidRefused(err) {
        const note = el('permissions-said');

        if (note) note.textContent = (err && err.refused) || '';
    }

    /*
     * The same beside one capability, where the press was made. Kept by
     * the capability's name, because the list is drawn again by any click
     * on this screen: said once and wiped by the same press, the switch
     * would look as if nothing happened.
     */
    const refusedOn = new Map();

    function saidRefusedOn(item, err, name) {
        if (err && err.refused) refusedOn.set(name, err.refused);
        else refusedOn.delete(name);

        showRefusedOn(item, name);

        // The press itself has the list drawn again (any click on this
        // screen does), so by the time the answer is here the row that was
        // pressed may be gone from the page: said on the one drawn since.
        if (!item.isConnected && last) draw(last);
    }

    function showRefusedOn(item, name) {
        let note = item.querySelector('.permit-refused');

        if (!refusedOn.has(name)) {
            if (note) note.remove();

            return;
        }

        if (!note) {
            note = document.createElement('span');
            note.className = 'permit-note permit-refused';
            note.setAttribute('role', 'status');

            // Under the capability's own words, not as one more column.
            (item.querySelector('.permit-text') || item).appendChild(note);
        }

        note.textContent = refusedOn.get(name);
    }

    /*
     * What each setting means for what happens on this machine.
     *
     * Only that. These once described what may leave the machine too, because
     * the two were one switch; privacy has its own setting now, and a line here
     * about what leaves would promise something this control does not decide.
     * Kept in step with permits.Means, which the server sends after a change.
     */
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);

    // Whether this page is read on a device elsewhere, which only narrows.
    let narrowOnly = false;

    // What each setting means, in the page's language. Kept in step with
    // permits.Means, which the server sends after a change in English.
    const LEVELS = ['ask', 'granted', 'important', 'everything'];
    const means = (level) => T('means.' + (LEVELS.includes(level) ? level : 'ask'));
    const leavesOf = (level) => T('leaves.' + (LEVELS.includes(level) ? level : 'ask'));

    /*
     * The notice an upgrade owes (1.6.0, ADR 0009): said once, in plain
     * words, until its person presses OK or goes to choose. Either ends it
     * on the server; neither changes how much it asks.
     */
    function askingNotice(owed) {
        const box = el('asking-banner');

        if (!box) return;

        box.hidden = !owed;

        if (!owed) return;

        const text = el('asking-banner-text');

        if (text) text.textContent = T('asking.banner');

        const done = async () => {
            box.hidden = true;

            try {
                await post('/api/permissions/asking-notice', {});
            } catch (err) {
                // Said again at the next start; nothing else depends on it.
            }
        };

        const ok = el('asking-banner-ok');

        if (ok) ok.onclick = done;

        const see = el('asking-banner-see');

        if (see) {
            see.onclick = async () => {
                await done();

                if (window.pnShow) window.pnShow('permissions');
                load();
            };
        }
    }

    let last = null;

    let loaded = false;

    async function load() {
        let data;

        try {
            data = await get('/api/permissions');
        } catch (err) {
            return;
        }

        const online = el('look-online');

    if (online) {
        online.onchange = async () => {
            try {
                await post('/api/permissions/look-online', { on: online.checked });
                saidRefused(null);
            } catch (err) {
                // Put it back rather than showing a switch that was not thrown.
                online.checked = !online.checked;
                saidRefused(err);
            }
        };
    }

    const freedom = el('freedom');

        /*
         * The dropdown is not refilled while somebody is using it.
         *
         * The same fault the settings form had: a poll that rewrites a select
         * every few seconds takes the choice out from under the person making
         * it, and it looks like the program arguing back.
         */
        if (freedom && document.activeElement !== freedom) {
            freedom.value = data.freedom || 'ask';
        }

        /*
         * On a device elsewhere only what narrows is offered (the server
         * says so, and refuses the rest): the settings that ask less than
         * the one in use cannot be chosen, and looking things up online
         * cannot be switched on. They are given in the assistant's own
         * window.
         */
        narrowOnly = data.narrow_only === true;

        if (freedom) {
            const now = LEVELS.indexOf(data.freedom || 'ask');

            for (const option of freedom.options) {
                option.disabled = narrowOnly && LEVELS.indexOf(option.value) > now;
            }
        }

        const summary = el('freedom-summary');

        if (summary) summary.textContent = means(data.freedom);

        const leaves = el('freedom-means');

        if (leaves) leaves.textContent = leavesOf(data.freedom);

        askingNotice(data.asking_changed === true);

        /*
         * Privacy named on this page, and only as a pointer.
         *
         * Somebody looking at permissions wants to know the other half exists
         * without the two being run together again.
         */
        const lookingUp = el('look-online');

        if (lookingUp && document.activeElement !== lookingUp) {
            lookingUp.checked = data.look_online !== false;
        }

        if (lookingUp) lookingUp.disabled = narrowOnly && data.look_online === false;

        const note = el('permissions-privacy-note');

        if (note) {
            /*
             * Privacy is its own setting again, so this points at it rather
             * than claiming this switch decides it. For a while it said the
             * opposite, which was true then and is not now.
             */
            // The mode in force: private while the office says so (2.0.0).
            const inForce = data.privacy_in_force || data.privacy;
            const mode = inForce ? T('privacy.' + inForce) : '…';

            note.textContent = data.privacy_by_office
                ? T('office.private')
                : T('control.privacyNote', { p: mode.startsWith('privacy.') ? inForce : mode });
        }

        const cite = el('cite-sources');

        if (cite && document.activeElement !== cite) {
            cite.checked = data.cite_sources !== false;
        }

        last = data.capabilities || [];
        draw(last);
        loaded = true;
    }

    function draw(list) {
        const host = el('permissions-list');

        if (!host) return;

        host.textContent = '';

        const shown = filtered(list);

        // What changes something first: those are the ones a decision is
        // about. The rest is there to be complete, not to be read.
        const order = [...shown].sort((a, b) =>
            (b.changes_something ? 1 : 0) - (a.changes_something ? 1 : 0)
            || a.name.localeCompare(b.name));

        for (const c of order) {
            const item = row(c);

            host.appendChild(item);
            showRefusedOn(item, c.name);
        }

        const summary = el('control-summary');

        if (summary) {
            summary.textContent = T('control.summary', {
                n: list.length,
                l: list.filter((c) => c.leaves).length,
                o: list.filter((c) => c.off).length,
            });
        }

        const count = el('permissions-count');

        if (count) {
            const asked = list.filter((c) => c.changes_something).length;

            count.textContent = asked;
            count.hidden = asked === 0;
        }

        const empty = el('permissions-empty');

        if (empty) {
            empty.hidden = shown.length > 0;
            empty.textContent = list.length ? T('control.nothingHere') : T('control.empty');
        }
    }

    // What the "Show" choice keeps.
    function filtered(list) {
        const which = (el('control-filter') || {}).value || 'all';

        if (which === 'leaves') return list.filter((c) => c.leaves);
        if (which === 'changes') return list.filter((c) => c.changes_something);
        if (which === 'off') return list.filter((c) => c.off);

        return list;
    }

    /*
     * What a capability is called. A skill says its own Bulgarian name (the
     * heading of its Bulgarian text, name_bg); everything else is named by
     * the page (i18n.js). Until 2.0.2 a skill of the built-in set stood on a
     * Bulgarian screen under its English name.
     */
    function called(c) {
        const bg = window.pnLang && window.pnLang() === 'bg';

        if (bg && c.name_bg) return c.name_bg;

        return window.pnToolName ? window.pnToolName(c.name) : c.name.replace(/_/g, ' ');
    }

    function row(c) {
        const item = document.createElement('div');
        item.className = 'permit';
        item.dataset.decision = c.decision;

        const text = document.createElement('span');
        text.className = 'permit-text';

        const name = document.createElement('span');
        name.className = 'permit-name human';
        name.textContent = called(c);
        name.title = c.name;

        const what = document.createElement('span');
        what.className = 'permit-what';
        // A sentence for a person in the page's language (tools.Plain). The
        // tool's own description is written for a model and reads as a
        // paragraph, so it is only the fallback, cut to a line — for a
        // procedure somebody taught it, written in whatever language they
        // taught it in.
        const bg = window.pnLang && window.pnLang() === 'bg';
        what.textContent = (bg ? c.what_bg : c.what_en) || (c.what || '').split('.')[0];
        what.hidden = what.textContent === '';

        text.append(name, what);

        /*
         * Whether using it can send anything off this machine, and what —
         * the question somebody looking at this list is actually asking.
         */
        const leaves = document.createElement('span');
        leaves.className = 'permit-leaves' + (c.leaves ? ' sends' : '');
        leaves.textContent = c.leaves
            ? T('control.canSend', { what: window.pnLeavesWhat ? window.pnLeavesWhat(c.leaves_what) : c.leaves_what })
            : T('control.stays');
        text.appendChild(leaves);

        if (c.hidden) {
            const why = document.createElement('span');
            why.className = 'permit-note';
            // "Why can it not do that" has several different answers — a
            // privacy setting, a decision about this machine, something not
            // installed — and somebody deserves to know which one they are
            // looking at. The reason comes with the answer now.
            why.textContent = c.hidden_by ? T('hidden.' + c.hidden_by) : (c.hidden_why || '');
            text.appendChild(why);
        }

        if (c.only_this_run) {
            const why = document.createElement('span');
            why.className = 'permit-note';
            why.textContent = T('control.thisRun');
            text.appendChild(why);
        }

        item.appendChild(text);
        item.appendChild(toggle(c, item));

        if (!c.changes_something) {
            const looks = document.createElement('span');
            looks.className = 'permit-reading';
            looks.textContent = T('control.onlyLooks');
            item.appendChild(looks);

            return item;
        }

        const choice = document.createElement('select');
        choice.className = 'permit-choice';

        for (const [value, label] of [
            ['ask', T('control.askMe')],
            ['allow', T('control.allow')],
            ['refuse', T('control.never')],
        ]) {
            const option = document.createElement('option');
            option.value = value;
            option.textContent = label;
            choice.appendChild(option);
        }

        choice.value = c.decision;

        // On a device elsewhere: no standing yes, and a never stays (the
        // window gives the first and lifts the second).
        if (narrowOnly) {
            for (const option of choice.options) {
                option.disabled = (option.value === 'allow' && c.decision !== 'allow')
                    || (option.value === 'ask' && c.decision === 'refuse');
            }
        }

        choice.onchange = async () => {
            try {
                await post('/api/permissions/decide', {
                    tool: c.name,
                    answer: choice.value,
                    why: (c.what || '').split('.')[0],
                });

                item.dataset.decision = choice.value;
                saidRefusedOn(item, null, c.name);
            } catch (err) {
                // Put it back rather than showing a decision that was not made.
                choice.value = c.decision;
                saidRefusedOn(item, err, c.name);
            }
        };

        choice.disabled = c.off;
        item.appendChild(choice);

        return item;
    }

    /*
     * On or off, for one capability.
     *
     * Off takes it away completely — hidden from the model and refused if
     * named — through the same list "What is on this machine" keeps
     * (BRAIN_TURNED_OFF), so the two pages cannot disagree.
     */
    function toggle(c, item) {
        const label = document.createElement('label');
        label.className = 'switch';

        const box = document.createElement('input');
        box.type = 'checkbox';
        box.checked = !c.off;
        box.disabled = narrowOnly && c.off === true;
        box.setAttribute('role', 'switch');
        box.setAttribute('aria-label', T('control.switch', {
            name: called(c),
        }));

        const word = document.createElement('span');
        word.className = 'switch-word';
        word.textContent = c.off ? T('control.off') : T('control.on');

        item.dataset.off = c.off ? 'yes' : 'no';

        box.onchange = async () => {
            const off = !box.checked;

            box.disabled = true;

            try {
                await post('/api/environment/off', { id: 'tool:' + c.name, off });

                c.off = off;
                refusedOn.delete(c.name);
                load();
            } catch (err) {
                box.checked = !off;
                word.textContent = T('control.failed');
                saidRefusedOn(item, err, c.name);
            } finally {
                // On a device elsewhere what is off stays off: back on is
                // the window's (narrow_only).
                box.disabled = narrowOnly && c.off === true;
            }
        };

        label.append(box, word);

        return label;
    }

    const freedom = el('freedom');

    if (freedom) {
        freedom.onchange = async () => {
            try {
                const answer = await post('/api/permissions/freedom', { level: freedom.value });

                // Choosing ends the notice of the upgrade (Brain.UseFreedom).
                askingNotice(false);

                const summary = el('freedom-summary');

                if (summary) summary.textContent = means(answer.freedom);

                const leaves = el('freedom-means');

                if (leaves) leaves.textContent = leavesOf(answer.freedom);

                saidRefused(null);
            } catch (err) {
                saidRefused(err);
                load();
            }
        };
    }

    const cite = el('cite-sources');

    if (cite) {
        cite.onchange = async () => {
            try {
                await post('/api/settings/cite-sources', { on: cite.checked });
            } catch (err) {
                cite.checked = !cite.checked;
            }
        };
    }

    const filter = el('control-filter');

    if (filter) filter.onchange = () => { if (last) draw(last); };

    // Drawn again in the other language when it changes.
    window.addEventListener('pn-language', () => load());

    /*
     * Loaded when the page is opened and then left alone.
     *
     * A permissions list does not change on its own — everything on it is a
     * decision somebody made — so polling it would only be a way to fight the
     * dropdown they are using.
     */
    for (const item of document.querySelectorAll('[data-view="permissions"]')) {
        item.addEventListener('click', () => load());
    }

    document.addEventListener('DOMContentLoaded', () => {
        if (!loaded) load();
    });

    load();
}());
