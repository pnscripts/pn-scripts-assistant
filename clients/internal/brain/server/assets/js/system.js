/*
 * The System screen (interface 2.0, step 8; GET /api/system,
 * brain/systemscreen.go), "for advanced use", in plain words:
 *
 *   - the groups of tools that are off until switched on, with the profiles
 *     that switch each on, why it is on or off and how often it was used;
 *   - the connections with other programs, each in one state with the one
 *     thing to do about it (stop, start, approve after seeing what it runs,
 *     sign in, bring in);
 *   - which model does which kind of work, the names behind Details;
 *   - what Claude Code, Claude Desktop and Cursor may ask, and connecting
 *     Claude Code after showing the line it writes.
 *
 * Every switch is posted with fetch, so desk.js adds the window's key; a
 * page that is not the window (a device elsewhere) is shown what is on and
 * no switch at all. Drawn with textContent only: names of connections and
 * models come from other programs' settings.
 */
(function () {
    'use strict';

    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : document.documentElement.lang === 'bg');
    const here = () => !!(window.pnDesk && window.pnDesk.here());

    let data = null;
    let use = null;
    let outside = null;
    let plan = null;
    let failed = false;
    let signingTimer = null;

    // What is open on the page, kept while it is drawn again.
    const open = { approve: '', plan: false, models: false, more: false };
    const signInAt = {};
    const saidOn = {};

    function node(tag, className, text) {
        const n = document.createElement(tag);

        if (className) n.className = className;
        if (text !== undefined) n.textContent = text;

        return n;
    }

    function button(label, className, run) {
        const b = node('button', 'day-btn ' + (className || ''), label);

        b.type = 'button';
        b.addEventListener('click', run);

        return b;
    }

    function toggle(pressed, label, run) {
        const b = node('button', 'day-switch sys-switch');

        b.type = 'button';
        b.setAttribute('aria-pressed', String(!!pressed));
        b.setAttribute('aria-label', label);
        b.appendChild(node('span'));
        b.addEventListener('click', run);

        return b;
    }

    function say(id, text, bad) {
        const n = el(id);
        if (!n) return;

        n.textContent = text || '';
        n.hidden = !text;
        n.classList.toggle('is-bad', !!bad);
    }

    function nameOf(p) {
        return bg() ? p.bg : p.en;
    }

    function quoted(names) {
        return names.map((name) => T('extras.quoted', { name })).join(', ');
    }

    function count(n) {
        return Number(n || 0).toLocaleString(bg() ? 'bg-BG' : 'en-GB');
    }

    function usedWords(n) {
        return n === 1 ? T('sys2.used1') : T('sys2.usedN', { n: count(n) });
    }

    function goTo(view) {
        const item = document.querySelector(`.nav-item[data-view="${view}"]`);
        if (item) item.click();
    }

    async function send(path, body) {
        const res = await fetch(path, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
            body: JSON.stringify(body || {}),
        });
        const out = await res.json().catch(() => null);

        if (!res.ok) {
            const err = new Error(window.pnDesk && window.pnDesk.refused(res.status, out)
                ? T('desk.notHere')
                : (res.status === 403 ? T('sys2.atComputer') : ((out && out.error) || String(res.status))));

            err.status = res.status;
            err.body = out;

            throw err;
        }

        return out;
    }

    /* ---------- the groups ---------- */

    // How many times its tools were called (the count of the Upkeep page).
    function groupUse(g) {
        if (!use) return 0;

        return (use.used || []).filter((u) => u.state !== 'other' && (g.tools || []).includes(u.name))
            .reduce((n, u) => n + Number(u.times || 0), 0);
    }

    function groupLine(g) {
        const parts = [];
        const lead = { computer: 'sys2.g.computer', admin: 'sys2.g.admin' }[g.id];

        if (lead) parts.push(T(lead));

        const n = (g.tools || []).length;
        if (g.id !== 'admin') parts.push(n === 1 ? T('sys2.tools1') : T('sys2.toolsN', { n }));

        const givers = (g.givers || []).map(nameOf);
        if (givers.length) parts.push(T(givers.length === 1 ? 'sys2.profile1' : 'sys2.profileN', { names: quoted(givers) }));

        const times = groupUse(g);
        if (times) parts.push(usedWords(times));

        return parts.join(' · ');
    }

    // Why it is on or off now: a chosen profile, or the person's own switch.
    function groupState(g) {
        // Off for everybody in the office (2.0.0), whatever is chosen here.
        if (g.by_office) return T('office.groupOff');

        const from = (g.givers || []).filter((p) => (g.from || []).includes(p.key)).map(nameOf);

        if (g.by_hand === 'on' && g.on) return T('sys2.onByYou');
        if (g.by_hand === 'off') return T('sys2.offByYou');
        if (g.on && from.length) return T(from.length === 1 ? 'sys2.onByProfile1' : 'sys2.onByProfileN', { names: quoted(from) });
        if (g.on) return T('sys2.on');

        return T('sys2.off');
    }

    function drawGroups() {
        const groups = data.groups || [];
        const on = groups.filter((g) => g.on).length;

        el('sys-groups-label').textContent = T('sys2.groupsCount', { on, n: groups.length });

        el('sys-groups').replaceChildren(...groups.map((g) => {
            const li = node('li', 'sys-group' + (g.on ? ' is-on' : ''));
            const words = node('div', 'sys-group-text');
            const name = T(`extras.g.${g.id}.name`);

            words.append(node('span', 'sys-group-name', name), node('span', 'sys-group-line', groupLine(g)),
                node('span', 'sys-group-state', groupState(g)));
            li.appendChild(words);

            if (here() && g.by_office) {
                // The switch stays, and says why it does nothing.
                const sw = toggle(false, T('sys2.switchOn', { name }), () => say('sys-said', T('office.groupOffSaid'), true));

                sw.setAttribute('aria-disabled', 'true');
                sw.classList.add('is-office');
                li.appendChild(sw);
            } else if (here()) {
                li.appendChild(toggle(g.on, T(g.on ? 'sys2.switchOff' : 'sys2.switchOn', { name }), () => setGroup(g.id, !g.on, name)));
            } else {
                li.appendChild(node('span', 'sys-pill' + (g.on ? ' is-on' : ''), T(g.on ? 'sys2.pillOn' : 'sys2.pillOff')));
            }

            return li;
        }));
    }

    async function setGroup(id, on, name) {
        say('sys-said', '');

        try {
            await send('/api/extras', { id, on });
            window.dispatchEvent(new CustomEvent('pn-extras'));
            say('sys-said', T(on ? 'extras.switchedOn' : 'extras.switchedOff', { name }));
        } catch (err) {
            say('sys-said', err.message, true);
        }

        await load();
    }

    /* ---------- the connections ---------- */

    const STATE = {
        works: 'sys2.c.works', waits: 'sys2.c.waits', signin: 'sys2.c.signin', signing: 'sys2.c.signing', stopped: 'sys2.c.stopped',
        missing: 'sys2.c.missing', gone: 'sys2.c.gone', found: 'sys2.c.found', unusable: 'sys2.c.unusable',
    };

    function connLine(c) {
        const parts = [];

        if (c.client) {
            const key = c.state === 'found' || c.state === 'unusable' ? 'sys2.c.foundIn' : (c.changed ? 'sys2.c.changedIn' : 'sys2.c.from');
            parts.push(T(key, { client: c.client }));
        } else {
            parts.push(T(c.remote ? 'sys2.c.remote' : 'sys2.c.local'));
        }

        const why = {
            waits: c.changed ? 'sys2.c.asksAgain' : 'sys2.c.waitsYes', signin: 'sys2.c.wantsSignIn', found: 'sys2.c.notIn',
            unusable: 'sys2.c.cannot', gone: 'sys2.c.goneThere', missing: 'sys2.c.needsPart', stopped: 'sys2.c.stoppedNow',
        }[c.state];

        // The part by name where it is known (the window); a device
        // elsewhere is told only that one is missing.
        if (why === 'sys2.c.needsPart' && !c.missing) parts.push(T('sys2.c.needsAPart'));
        else if (why) parts.push(T(why, { part: c.missing || '' }));
        if (c.calls) parts.push(usedWords(c.calls));

        return parts.join(' · ');
    }

    // How it would be reached and run, as equip.js says it.
    function whereWords(c) {
        const command = (c.command || []).join(' ');

        if (c.transport === 'http' && c.remote) return T('org.int.whereRemote', { url: c.url || '' });
        if (c.transport === 'http') return T('org.int.whereLocal', { url: c.url || '' });
        if (c.network && c.client) return T('org.int.whereImported', { command });
        if (c.network) return T('org.int.whereNetwork', { command });

        return T('org.int.whereProgram', { command });
    }

    function approvePanel(c) {
        const box = node('div', 'sys-approve');

        box.setAttribute('id', 'sys-approve-' + c.id);
        box.appendChild(node('p', 'sys-approve-lead', T('sys2.c.approveLead')));

        const what = node('p', 'sys-approve-what');
        what.dir = 'auto';
        what.appendChild(node('bdi', '', whereWords(c)));
        box.appendChild(what);

        // Each setting with its value, as the fingerprint covers it: a value
        // can change what the command runs. Secrets by name only.
        if ((c.settings || []).length) {
            const given = node('p', 'sys-note sys-approve-what');
            given.dir = 'auto';
            given.appendChild(node('bdi', '', T('sys2.c.settings', { names: c.settings.join(', ') })));
            box.appendChild(given);
        }

        if ((c.secrets || []).length) box.appendChild(node('p', 'sys-note', T('sys2.c.secrets', { names: c.secrets.join(', ') })));
        if (c.remote) box.appendChild(node('p', 'sys-note is-warn', T('sys2.c.leaves')));

        const btns = node('div', 'sys-approve-btns');

        btns.append(
            button(T('sys2.c.approveYes'), 'day-btn-fill', () => act(c, 'approve', { agents: (c.agents || []).length ? c.agents : ['assistant'], shown: c.shown })),
            button(T('day.cancel'), 'day-btn-link', () => { open.approve = ''; draw(); }),
        );
        box.appendChild(btns);

        return box;
    }

    function signInPanel(c) {
        const box = node('div', 'sys-approve');
        const at = signInAt[c.id];

        box.appendChild(node('p', 'sys-approve-lead', T('org.int.signin.card')));

        const address = node('p', 'sys-approve-what');
        address.dir = 'ltr';
        address.appendChild(node('bdi', '', at || '…'));
        box.appendChild(address);

        if (!at) signIn(c, 'show');

        const btns = node('div', 'sys-approve-btns');

        if (at) btns.appendChild(button(T('org.int.signin.open'), 'day-btn-fill', () => signIn(c, 'open')));
        btns.appendChild(button(T('org.int.signin.cancel'), 'day-btn-link', () => signIn(c, 'cancel')));
        box.appendChild(btns);

        return box;
    }

    function connAction(c) {
        const title = c.title;

        switch (c.state) {
        case 'works':
            return toggle(true, T('sys2.c.stop', { name: title }), () => act(c, 'deactivate'));
        case 'stopped':
            return toggle(false, T('sys2.c.start', { name: title }), () => act(c, 'activate'));
        case 'waits': {
            const b = button(T('sys2.c.approve'), 'day-btn-fill', () => {
                open.approve = open.approve === c.id ? '' : c.id;
                draw();
            });

            b.setAttribute('aria-expanded', String(open.approve === c.id));
            b.setAttribute('aria-controls', 'sys-approve-' + c.id);
            b.setAttribute('aria-label', T('sys2.c.approveAria', { name: title }));

            return b;
        }
        case 'signin': {
            const b = button(T('sys2.c.signIn'), 'day-btn-main', () => signIn(c, 'begin'));

            b.setAttribute('aria-label', T('sys2.c.signInAria', { name: title }));

            return b;
        }
        case 'found': {
            const b = button(T('sys2.c.bringIn'), '', () => bringIn(c));

            b.setAttribute('aria-label', T('sys2.c.bringInAria', { name: title, client: c.client }));

            return b;
        }
        default:
            return null;
        }
    }

    function drawConnections() {
        const list = data.connections || [];

        el('sys-conns-empty').hidden = list.length > 0;

        el('sys-conns').replaceChildren(...list.map((c, i) => {
            const li = node('li', 'sys-conn sys-conn-' + c.state);
            const words = node('div', 'sys-conn-text');
            const head = node('div', 'sys-conn-head');

            head.append(node('span', 'sys-conn-name', c.title), node('span', 'sys-conn-state', '● ' + T(STATE[c.state] || 'sys2.c.stopped')));
            words.append(head, node('span', 'sys-conn-line', connLine(c)));
            li.appendChild(words);

            const key = c.id || 'found-' + i;
            const action = here() ? connAction(c) : null;

            if (action) li.appendChild(action);

            if (here() && c.state === 'waits' && open.approve === c.id) li.appendChild(approvePanel(c));
            if (here() && c.state === 'signing') li.appendChild(signInPanel(c));
            if (saidOn[key]) li.appendChild(node('p', 'sys-note is-bad sys-conn-said', saidOn[key]));

            return li;
        }));
    }

    // What was done, said under the list (literal keys: a test reads them).
    const DONE = { approve: 'sys2.c.done.approve', activate: 'sys2.c.done.activate', deactivate: 'sys2.c.done.deactivate' };

    async function act(c, action, body) {
        delete saidOn[c.id];

        try {
            await send('/api/integrations/' + encodeURIComponent(c.id) + '/' + action, body);
            open.approve = '';
            say('sys-conns-said', T(DONE[action], { name: c.title }));
        } catch (err) {
            saidOn[c.id] = err.status === 409 ? T('org.int.changed') : err.message;
            say('sys-conns-said', '');
        }

        await load();
    }

    async function bringIn(c) {
        try {
            await send('/api/integrations/import', { key: c.key, print: c.print });
            say('sys-conns-said', T('sys2.c.done.import', { name: c.title }));
        } catch (err) {
            say('sys-conns-said', err.status === 409 ? T('org.imp.changed') : err.message, true);
        }

        await load();
    }

    async function signIn(c, action) {
        delete saidOn[c.id];

        const init = { method: 'POST', headers: { Accept: 'application/json' } };

        if (action === 'open') {
            init.headers['Content-Type'] = 'application/json';
            init.body = JSON.stringify({ address: signInAt[c.id] || '' });
        }

        try {
            const res = await fetch('/api/signin/' + encodeURIComponent(c.id) + '/' + action, init);
            const out = await res.json().catch(() => ({}));

            if (!res.ok) {
                if (action === 'show') return;

                saidOn[c.id] = window.pnDesk && window.pnDesk.refused(res.status, out) ? T('desk.notHere') : (out.error || T('org.failed'));
            } else if (out.address) {
                signInAt[c.id] = out.address;
            }

            if (action === 'cancel' || action === 'open') delete signInAt[c.id];
        } catch (err) {
            saidOn[c.id] = err.message;
        }

        if (action === 'show') {
            if (signInAt[c.id]) draw();

            return;
        }

        await load();
    }

    /* ---------- the models ---------- */

    const TASK = { talk: 'sys2.m.talk', documents: 'sys2.m.documents', code: 'sys2.m.code', pictures: 'sys2.m.pictures' };

    const SPEED = { quick: 'sys2.m.quick', careful: 'sys2.m.careful' };

    function modelWords(m) {
        switch (m.where) {
        case 'here':
            return m.speed ? T('sys2.m.speedHere', { speed: T(SPEED[m.speed]) }) : T('sys2.m.here');
        case 'key':
            return T('sys2.m.key', { service: m.service || '' });
        case 'off':
            return T('sys2.m.off');
        case 'stopped':
            return T('sys2.m.stopped');
        case 'blocked':
            return T('sys2.m.blocked');
        default:
            return T('sys2.m.missing');
        }
    }

    // Where each kind of work is changed.
    function changeAt(m) {
        if (m.task === 'code') return () => goTo('code');

        if (m.task === 'pictures' && m.where === 'off') {
            return () => {
                const sw = el('sys-groups') && Array.from(el('sys-groups').querySelectorAll('.sys-switch'))
                    .find((b) => b.getAttribute('aria-label') === T('sys2.switchOn', { name: T('extras.g.pictures.name') }));
                if (sw) sw.focus();
            };
        }

        return () => goTo('models');
    }

    function changeWhere(m) {
        if (m.task === 'code') return T('sys2.m.atCode');
        if (m.task === 'pictures' && m.where === 'off') return T('sys2.m.atSwitch');

        return T('sys2.m.atSettings');
    }

    function detailLine(m) {
        const task = T(TASK[m.task]);

        if (m.task === 'talk' && m.auto && m.model) return T('sys2.m.detailAuto', { task, model: m.model, careful: m.careful });
        if (m.model && m.service) return T('sys2.m.detailService', { task, model: m.model, service: m.service });
        if (m.model) return T('sys2.m.detail', { task, model: m.model });

        return T('sys2.m.detailNone', { task, words: modelWords(m) });
    }

    function drawModels() {
        const models = data.models || [];

        el('sys-models').replaceChildren(...models.map((m) => {
            const li = node('li', 'sys-model');
            const words = modelWords(m);

            li.appendChild(node('span', 'sys-model-task', T(TASK[m.task] || m.task)));

            if (here()) {
                const b = button(words, 'sys-model-btn', changeAt(m));

                b.setAttribute('aria-label', T('sys2.m.aria', { task: T(TASK[m.task] || m.task), words, where: changeWhere(m) }));
                li.appendChild(b);
            } else {
                li.appendChild(node('span', 'sys-model-words', words));
            }

            return li;
        }));

        el('sys-models-toggle').setAttribute('aria-expanded', String(open.models));
        el('sys-models-details').hidden = !open.models;
        el('sys-models-details').replaceChildren(...models.map((m) => node('li', '', detailLine(m))));
    }

    /* ---------- the profiles, on a device elsewhere ---------- */

    function drawProfilesAway() {
        const away = !here();

        el('sys-prof-away').hidden = !away;
        if (!away) return;

        const p = data.profiles || { shown: [] };
        const items = (p.shown || []).map((x) => {
            const li = node('li', 'sys-prof' + (x.chosen ? ' is-on' : ''), nameOf(x));

            if (x.chosen) li.setAttribute('aria-label', T('sys2.chosenAria', { name: nameOf(x) }));

            return li;
        });

        const all = node('li', 'sys-prof' + (p.all ? ' is-on' : ''), T('prof.all'));
        if (p.all) all.setAttribute('aria-label', T('sys2.chosenAria', { name: T('prof.all') }));
        items.push(all);

        el('sys-prof-list').replaceChildren(...items);
    }

    /* ---------- the connection with Claude ---------- */

    const ASKS = ['programs', 'memory', 'reminders'];
    const ASK_WORDS = { programs: 'sys2.q.programs', memory: 'sys2.q.memory', reminders: 'sys2.q.reminders' };
    // What a program may do beyond asking, each said as what it does (the
    // hand-over switches, and permission questions: a yes there lets it act).
    const HANDS = {
        remember: 'sys2.h.remember', reminders: 'sys2.h.reminders', todos: 'sys2.h.todos', tell: 'sys2.h.tell', speak: 'sys2.h.speak',
        actions: 'sys2.h.actions', permissions: 'sys2.h.permissions',
    };

    function claudeWhat() {
        const handing = (outside.subjects || []).filter((s) => s.allowed && HANDS[s.id]).map((s) => T(HANDS[s.id]));

        return T('sys2.claudeWhat') + ' ' + (handing.length ? T('sys2.claudeLeaves', { list: handing.join(', ') }) : T('sys2.claudeNothing'));
    }

    function drawClaude() {
        const card = el('sys-claude');
        card.hidden = !here() || !outside;
        if (card.hidden) return;

        el('sys-claude-what').textContent = claudeWhat();

        const subjects = outside.subjects || [];

        el('sys-claude-list').replaceChildren(...ASKS.map((id) => subjects.find((s) => s.id === id)).filter(Boolean).map((s) => {
            const li = node('li', 'sys-claude-row');
            const label = T(ASK_WORDS[s.id]);

            li.append(node('span', '', label), toggle(s.allowed, label, () => allow(s.id, !s.allowed)));

            return li;
        }));

        const p = plan;
        const connectBtn = el('sys-claude-connect');
        const note = el('sys-claude-connect-note');

        if (!p) {
            connectBtn.hidden = true;
            note.textContent = T('sys2.connectUnread');
        } else if (p.state === 'same') {
            connectBtn.hidden = true;
            note.textContent = T('sys2.connected');
        } else if (p.state === 'unread' || p.state === 'noname') {
            connectBtn.hidden = true;
            note.textContent = T(p.state === 'unread' ? 'con.state.unread' : 'con.state.noName');
        } else {
            connectBtn.hidden = false;
            connectBtn.textContent = T(p.state === 'different' ? 'sys2.connectReplace' : 'sys2.connectCode');
            connectBtn.setAttribute('aria-expanded', String(open.plan));
            note.textContent = T('sys2.connectNote');
        }

        const box = el('sys-claude-plan');
        box.hidden = !(p && open.plan && !connectBtn.hidden);

        if (!box.hidden) {
            const lines = [[T('con.file'), p.file], [T('con.entry'), p.entry]];
            if (p.now) lines.push([T('con.now'), p.now]);

            const kids = [];

            for (const [label, text] of lines) {
                const pre = node('pre', 'sys-plan-text', text);
                pre.dir = 'ltr';
                kids.push(node('p', 'sys-plan-label', label), pre);
            }

            kids.push(node('p', 'sys-note', T('con.promise')), button(T('con.write'), 'day-btn-fill', () => connect(p)));
            box.replaceChildren(...kids);
        }
    }

    async function allow(subject, allowed) {
        say('sys-claude-said', '');

        try {
            const out = await send('/api/outside/allow', { subject, allowed });
            outside = out && out.data ? out.data : out;
        } catch (err) {
            say('sys-claude-said', err.status === 403 && !window.pnDesk.refused(err.status, err.body) ? T('out.desk') : err.message, true);
        }

        drawClaude();
    }

    async function connect(p) {
        say('sys-claude-said', '');

        try {
            const out = await send('/api/outside/connect', { client: p.client, seen: p.seen });
            const done = (out && out.data ? out.data : out).done;

            open.plan = false;
            say('sys-claude-said', done && done.file
                ? (done.backup ? T('con.done', { file: done.file, backup: done.backup }) : T('con.doneNew', { file: done.file })) : '');
        } catch (err) {
            const why = err.body && err.body.why;
            const words = { changed: 'con.bad.changed', unread: 'con.bad.unread', same: 'con.bad.same' };

            say('sys-claude-said', why ? T(words[why] || 'con.bad.other') : err.message, true);
        }

        await loadClaude();
    }

    async function loadClaude() {
        outside = null;
        plan = null;

        if (!here()) {
            drawClaude();

            return;
        }

        try {
            const res = await fetch('/api/outside', { headers: { Accept: 'application/json' } });
            if (res.ok) {
                const out = await res.json();
                outside = out && out.data ? out.data : out;
            }

            const init = { headers: { Accept: 'application/json' } };
            const read = await fetch('/api/outside/connect', window.pnDesk.read('/api/outside/connect', init));

            if (read.ok) {
                const out = await read.json();
                const state = out && out.data ? out.data : out;

                plan = (state.programs || []).find((x) => x.client === 'claude-code') || null;
            }
        } catch (err) {
            // Said by the card staying away.
        }

        drawClaude();
    }

    /* ---------- the whole screen ---------- */

    function draw() {
        if (!el('sys-groups')) return;

        el('sys-away').hidden = here();

        // Not the window: the profiles are shown, not chosen (profiles.js
        // draws the buttons wherever /api/profiles answers).
        el('sys-away').closest('.sys').classList.toggle('is-away', !here());

        if (failed || !data) {
            say('sys-said', failed ? T('sys2.failed') : '', failed);

            return;
        }

        drawGroups();
        drawConnections();
        drawModels();
        drawProfilesAway();
        drawClaude();

        el('sys-more').hidden = !open.more;
        el('sys-more-toggle').setAttribute('aria-expanded', String(open.more));
        el('sys-more-toggle').textContent = T(open.more ? 'sys2.moreHide' : 'sys2.moreShow');
    }

    // One look at a time: a press while one is under way asks for one more.
    let loading = null;
    let again = false;

    async function load() {
        if (loading) {
            again = true;

            return loading;
        }

        loading = look();
        await loading;
        loading = null;

        if (again) {
            again = false;
            await load();
        }
    }

    async function look() {
        try {
            const [sys, used] = await Promise.all([
                fetch('/api/system', { headers: { Accept: 'application/json' } }),
                fetch('/api/upkeep/use', { headers: { Accept: 'application/json' } }),
            ]);

            if (!sys.ok) throw new Error(String(sys.status));

            data = await sys.json();
            use = used.ok ? await used.json() : null;
            failed = false;
        } catch (err) {
            failed = true;
        }

        draw();

        // A sign-in under way is looked at again while the screen is open.
        const signing = data && (data.connections || []).some((c) => c.state === 'signing');
        const shown = el('sys-groups') && el('sys-groups').closest('section.view');

        if (signing && shown && !shown.hidden && !document.hidden && !signingTimer) {
            signingTimer = setTimeout(() => { signingTimer = null; load(); }, 4000);
        }
    }

    function wire() {
        if (!el('sys-groups')) return;

        for (const item of document.querySelectorAll('[data-view="system"]')) {
            if (item.tagName === 'BUTTON') item.addEventListener('click', () => { load(); loadClaude(); });
        }

        el('sys-more-toggle').addEventListener('click', () => { open.more = !open.more; draw(); });
        el('sys-models-toggle').addEventListener('click', () => { open.models = !open.models; draw(); });
        el('sys-conns-all').addEventListener('click', () => goTo('organisation'));
        el('sys-claude-all').addEventListener('click', () => goTo('programs'));
        el('sys-claude-connect').addEventListener('click', () => { open.plan = !open.plan; drawClaude(); });

        window.addEventListener('pn-language', draw);
        window.addEventListener('pn-profiles', () => { if (data) load(); });

        load();
        loadClaude();
    }

    // For the page test (system_page_test.go).
    window.pnSystem = { load, loadClaude };

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', wire);
    else wire();
}());
