/*
 * The Business page (2.0.0; routes in server/business.go, the office in
 * brain/office.go and business/seat): the office this computer is a seat
 * of, for whoever started it (the administrator's computer) and for every
 * other seat.
 *
 * One screen per state: in no office (what Business adds, start one with
 * a licence key, or join one after looking at whose it is), waiting to be
 * accepted, a seat, the administrator's computer, removed, and a file
 * that cannot be used. Across them: the office on hold (why, and what to
 * do), the folder away (what waits), the licence ending, in its days of
 * grace, ended.
 *
 * Everything under /api/business/ is the window's on this computer: read
 * with the window's key (pnDesk.read) and posted with fetch, to which
 * desk.js adds it. A page elsewhere (a paired phone) reads the small
 * GET /api/business and changes nothing. Asked for when the page is first
 * opened (shell.js), with its words (business-words.js) and its styles.
 *
 * Drawn with textContent only: names, rules, notes and summaries are
 * other people's text, shown and never followed. A licence key is typed
 * into a field, sent once, and never drawn again.
 */
(function () {
    'use strict';

    const fix = (s) => String(s).replace(/г\.\./g, 'г.');
    const T = (key, vars) => fix(window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : false);
    const here = () => !!(window.pnDesk && window.pnDesk.here());
    const el = (id) => document.getElementById(id);

    const ACTIONS = ['send', 'post', 'commit', 'files', 'purchase', 'delete'];
    const SHOWN_LINES = 50;

    let data = null;      // GET /api/business/office
    let small = null;     // GET /api/business, for a page that is not the window
    let unread = false;
    let busy = false;
    let timer = null;
    const parts = {};     // joiners, library, requests, audit
    const vals = {};      // what is typed, kept while the page is drawn again
    const said = {};      // one line under a card: { text, bad }
    const ui = { form: '', seen: null, was: '', open: {}, checked: null, focus: '' };

    /* ---------- words ---------- */

    // A day as the server wrote it: "2026-12-31", or a full time.
    function parse(v) {
        const s = String(v || '');
        const m = s.match(/^(\d{4})-(\d{2})-(\d{2})$/);

        if (m) return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));

        const d = new Date(s);

        return s && !Number.isNaN(d.getTime()) && d.getFullYear() > 2000 ? d : null;
    }

    // "31 December 2026", "31 декември 2026 г.". A sentence that ends in
    // it is said through T, which leaves one full stop.
    function day(v) {
        const d = parse(v);

        if (!d) return String(v || '');

        return T('biz.date', { d: d.getDate(), month: T('biz.months').split(' ')[d.getMonth()], y: d.getFullYear() });
    }

    function dayTime(v) {
        const d = parse(v);

        if (!d) return String(v || '');

        const two = (n) => String(n).padStart(2, '0');

        return `${day(v)}, ${two(d.getHours())}:${two(d.getMinutes())}`;
    }

    // A whole number, and a number with one decimal: a comma in Bulgarian.
    function decimal(n) {
        const s = (Math.round(n * 10) / 10).toFixed(1).replace(/\.0$/, '');

        return bg() ? s.replace('.', ',') : s;
    }

    function size(bytes) {
        const n = Number(bytes || 0);

        if (n < 1024) return `${n} B`;
        if (n < 1024 * 1024) return `${decimal(n / 1024)} KB`;

        return `${decimal(n / (1024 * 1024))} MB`;
    }

    const plural = (n, key) => (Number(n) === 1 ? T(key + '1') : T(key + 'N', { n }));
    const days = (n) => plural(Math.max(0, Number(n || 0)), 'biz.day');

    function limits() {
        const l = (data && data.options && data.options.limits) || {};

        return {
            name: l.name || 80, rule_text: l.rule_text || 1000, rule_texts: l.rule_texts || 50, note: l.note || 300,
            doc_mb: Math.round((l.document_bytes || 52428800) / 1048576), skill_mb: Math.round((l.skill_bytes || 1048576) / 1048576),
        };
    }

    // A fixed reason, said plainly; one the page has no words for is said
    // as "that did not work", never as the server's English alone.
    function reason(key) {
        const k = 'biz.why.' + key;
        const s = T(k, limits());

        return s === k ? T('biz.why.office.failed') : s;
    }

    function licenceReason(key) {
        const k = 'biz.lic.' + key;
        const s = T(k);

        return s === k ? T('biz.why.licence.bad') : s;
    }

    // What a refusal's body says, in the page's language.
    function refusal(status, body) {
        const b = body || {};

        if (window.pnDesk && window.pnDesk.refused && window.pnDesk.refused(status, b)) return T('desk.notHere');
        if (status === 403) return T('biz.away.window');
        if (b.why === 'licence.bad' && b.licence_why) return licenceReason(b.licence_why);

        if (b.why === 'office.held' && b.held) {
            return reason(b.held) + (b.licence_why ? ' ' + licenceReason(b.licence_why) : '');
        }

        return reason(b.why || 'office.failed');
    }

    function roleName(role) {
        return T(`biz.role.${role || 'member'}`);
    }

    function groupName(id) {
        const k = `extras.g.${id}.name`;
        const s = T(k);

        return s === k ? id : s;
    }

    function toolName(tool) {
        return window.pnToolName ? window.pnToolName(tool) : tool;
    }

    function actionNames(list) {
        return (list || []).map((a) => T(`biz.act.${a}`)).join(', ');
    }

    // Who approves an action, as the rule says it.
    function whoOf(rule, roster) {
        if (!rule) return T('biz.who.none');
        if (rule.who === 'admin') return T('biz.who.admin');
        if (rule.who === 'approvers') return T('biz.who.approvers');

        const names = (Array.isArray(rule.who) ? rule.who : [])
            .map((seat) => ((roster || []).find((r) => r.seat === seat) || {}).name || seat);

        return T('biz.appr.names', { who: T('biz.who.named'), names: names.join(', ') });
    }

    /* ---------- which screen, and what is said across the top ---------- */

    // The screen a status is drawn as (business_page_test.go).
    function screenOf(o, inWindow) {
        if (!inWindow) return 'small';

        const state = (o && o.state) || 'none';

        return ['none', 'waiting', 'member', 'admin', 'removed', 'damaged'].includes(state) ? state : 'none';
    }

    const holdsKey = (o) => !!o && o.state === 'admin';
    const isAdmin = (o) => holdsKey(o) || !!(o && o.me && o.me.role === 'admin');
    const approves = (o) => !!(o && o.me && (o.me.role === 'admin' || o.me.role === 'approver'));

    // What is said across the top, most pressing first.
    function banners(o) {
        const out = [];

        if (!o) return out;

        const lic = o.licence || null;
        const status = (lic && lic.status) || {};
        const mine = holdsKey(o);
        const until = lic ? day(lic.until) : '';
        const byLicence = status.state === 'ended' || status.state === 'not_yet';

        if (status.state === 'ended') {
            out.push({ kind: 'bad', key: 'ended', text: T(mine ? 'biz.lic.b.endedAdmin' : 'biz.lic.b.endedMember', { date: until }) });
        } else if (status.state === 'not_yet') {
            out.push({ kind: 'bad', key: 'not_yet', text: T('biz.lic.b.notYet', { date: day(lic.from) }) });
        } else if (status.state === 'grace') {
            out.push({ kind: 'warn', key: 'grace', text: T(mine ? 'biz.lic.b.graceAdmin' : 'biz.lic.b.graceMember', { date: until, days: days(status.days_left) }) });
        } else if (status.state === 'ending') {
            out.push({ kind: 'warn', key: 'ending', text: T(mine ? 'biz.lic.b.ending' : 'biz.lic.b.endingMember', { date: until, days: days(status.days_left) }) });
        }

        if (o.held && !(byLicence && (o.held === 'held.ended' || o.held === 'held.not_yet'))) {
            const why = reason(o.held) + (o.held_licence ? ' ' + licenceReason(o.held_licence) : '');

            out.push({ kind: 'bad', key: 'held', title: T('biz.held.title'), text: o.state === 'waiting' ? why : why + ' ' + T('biz.held.still') });
        }

        if (o.reach === 'away') {
            const text = T('biz.away.text', {
                lines: plural(o.waiting_lines || 0, 'biz.away.lines'),
                requests: plural(o.waiting_requests || 0, 'biz.away.requests'),
            });

            out.push({ kind: 'warn', key: 'away', title: T('biz.away.title'),
                text: (o.away_why === 'folder.empty' || o.away_why === 'folder.moved' ? reason(o.away_why) + ' ' : '') + text });
        }

        return out;
    }

    /* ---------- asking the server ---------- */

    function failure(status, body) {
        const err = new Error(refusal(status, body));

        err.status = status;
        err.why = (body && body.why) || '';
        err.body = body;

        return err;
    }

    async function get(path) {
        const init = { headers: { Accept: 'application/json' } };
        const res = await fetch(path, window.pnDesk && window.pnDesk.read ? window.pnDesk.read(path, init) : init);
        const out = await res.json().catch(() => null);

        if (!res.ok) throw failure(res.status, out);

        return out;
    }

    async function post(path, body) {
        const res = await fetch(path, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
            body: JSON.stringify(body || {}),
        });
        const out = await res.json().catch(() => null);

        if (!res.ok) {
            // A refusal comes with where the office stands now.
            if (out && out.office && data) data.office = out.office;

            throw failure(res.status, out);
        }

        return out;
    }

    async function part(name, path) {
        try {
            parts[name] = await get(path);
        } catch (err) {
            parts[name] = { failed: err.message };
        }
    }

    function auditPath() {
        const q = [];

        for (const [k, id] of [['seat', 'log-seat'], ['from', 'log-from'], ['to', 'log-to']]) {
            const v = String(vals[id] || '').trim();

            if (v) q.push(`${k}=${encodeURIComponent(v)}`);
        }

        return '/api/business/audit' + (q.length ? '?' + q.join('&') : '');
    }

    async function load(force) {
        try {
            if (!here()) {
                small = await get('/api/business');
            } else {
                data = await get('/api/business/office');

                const o = data.office || {};

                if (o.state === 'member' || o.state === 'admin') {
                    const jobs = [part('library', '/api/business/library'), part('requests', '/api/business/requests'), part('audit', auditPath())];

                    if (holdsKey(o)) jobs.push(part('joiners', '/api/business/joiners'));

                    await Promise.all(jobs);
                }
            }

            unread = false;
        } catch (err) {
            unread = true;
        }

        draw(force);
    }

    // One press: said under its card, and the page read again.
    async function act(card, run, done) {
        if (busy) return;

        busy = true;
        said[card] = { text: T('biz.working') };
        draw(true);

        try {
            const out = await run();

            if (out && out.office && data) data.office = out.office;

            said[card] = done ? { text: typeof done === 'function' ? done(out) : done } : null;
        } catch (err) {
            said[card] = { text: err.message || T('biz.why.office.failed'), bad: true };
        }

        busy = false;
        await load(true);
    }

    function newID(prefix) {
        let s = '';

        for (let i = 0; i < 14; i++) s += 'abcdefghijklmnopqrstuvwxyz234567'[Math.floor(Math.random() * 32)];

        return prefix + s;
    }

    /* ---------- pieces ---------- */

    function node(tag, className, text) {
        const n = document.createElement(tag);

        if (className) n.className = className;
        if (text !== undefined) n.textContent = text;

        return n;
    }

    function button(label, className, run) {
        const b = node('button', 'day-btn ' + (className || ''), label);

        b.type = 'button';
        b.disabled = busy;
        b.addEventListener('click', run);

        return b;
    }

    function toggle(pressed, label, run) {
        const b = node('button', 'day-switch');

        b.type = 'button';
        b.disabled = busy;
        b.setAttribute('aria-pressed', String(!!pressed));
        b.setAttribute('aria-label', label);
        b.appendChild(node('span'));
        b.addEventListener('click', run);

        return b;
    }

    function card(id, title, lead) {
        const c = node('section', 'prefs-card biz-card');

        c.id = 'biz-' + id;

        if (title) {
            const head = node('div', 'prefs-card-head');

            head.appendChild(node('h3', 'sys-label', title));
            c.appendChild(head);
        }

        if (lead) c.appendChild(node('p', 'sys-note', lead));

        return c;
    }

    // The line under a card: what the last press came to.
    function saidLine(id) {
        const s = said[id];
        const p = node('p', 'sys-said' + (s && s.bad ? ' is-bad' : ''), s ? s.text : '');

        p.id = 'biz-said-' + id;
        p.setAttribute('role', 'status');
        p.hidden = !s;

        return p;
    }

    // A row of a name and what it is.
    function fact(name, value, className) {
        const row = node('div', 'biz-fact');

        row.append(node('span', 'biz-fact-name', name), node('span', 'biz-fact-value ' + (className || ''), value));

        return row;
    }

    // A field whose text is kept while the page is drawn again.
    function field(key, label, opts) {
        const o = opts || {};
        const wrap = node('div', 'day-field biz-field' + (o.wide ? ' biz-field-wide' : ''));
        const id = 'biz-f-' + key;
        const name = node('label', 'biz-label', label);
        const input = document.createElement(o.area ? 'textarea' : (o.choices ? 'select' : 'input'));

        name.setAttribute('for', id);
        input.id = id;
        input.className = 'biz-input' + (o.mono ? ' biz-mono' : '');

        if (o.area) {
            input.rows = o.rows || 4;
        } else if (o.choices) {
            for (const [value, text] of o.choices) {
                const opt = node('option', '', text);

                opt.value = value;
                input.appendChild(opt);
            }
        } else {
            input.type = o.type || 'text';
        }

        if (!o.choices) {
            input.setAttribute('autocomplete', 'off');
            input.setAttribute('spellcheck', o.spell ? 'true' : 'false');
        }

        if (o.most) input.setAttribute('maxlength', String(o.most));
        if (vals[key] === undefined && o.first !== undefined) vals[key] = o.first;

        input.value = vals[key] === undefined ? '' : vals[key];
        input.addEventListener('input', () => { vals[key] = input.value; });

        // A field that grows with its text: nothing typed is out of sight.
        if (o.area && o.grows) {
            const fit = () => {
                input.style.height = 'auto';
                if (input.scrollHeight) input.style.height = (input.scrollHeight + 2) + 'px';
            };

            input.classList.add('biz-grows');
            input.addEventListener('input', fit);
            if (typeof requestAnimationFrame === 'function') requestAnimationFrame(fit);
        }
        input.addEventListener('change', () => {
            vals[key] = input.value;

            if (o.changed) o.changed(input.value);
        });

        wrap.append(name, input);

        if (o.hint) {
            const hint = node('p', 'day-hint', o.hint);

            hint.id = id + '-hint';
            input.setAttribute('aria-describedby', hint.id);
            wrap.appendChild(hint);
        }

        return wrap;
    }

    const val = (key) => String(vals[key] === undefined ? '' : vals[key]).trim();

    // The office's fingerprint, in its four groups.
    function fingerprint(fp) {
        const box = node('span', 'biz-fp');

        box.setAttribute('aria-label', String(fp || '').split('-').join(' '));

        for (const group of String(fp || '').split('-')) box.appendChild(node('span', 'biz-fp-group', group));

        return box;
    }

    /*
     * A question before something that cannot be taken back with one
     * press: a dialog over the whole window, directly under the body, with
     * what it does and what stays. Escape and Cancel close it.
     */
    let closeDialog = null;

    function confirm(title, text, yes, run) {
        const back = node('div', 'biz-dialog-back');
        const box = node('div', 'biz-dialog');
        const head = node('h3', 'biz-dialog-title', title);
        const last = document.activeElement || null;

        head.id = 'biz-dialog-title';
        box.setAttribute('role', 'dialog');
        box.setAttribute('aria-modal', 'true');
        box.setAttribute('aria-labelledby', head.id);

        const close = () => {
            if (back.parentNode) back.parentNode.removeChild(back);
            document.removeEventListener('keydown', onKey);
            closeDialog = null;
            if (last && last.focus) last.focus();
        };

        closeDialog = close;

        function onKey(ev) {
            if (ev.key === 'Escape') close();
        }

        const no = button(T('biz.cancel'), '', close);
        const go = button(yes, 'day-btn-danger', () => { close(); run(); });
        const btns = node('div', 'prefs-btns');

        no.disabled = false;
        go.disabled = false;
        btns.append(no, go);
        box.append(head, node('p', 'biz-dialog-text', text), btns);
        back.appendChild(box);
        back.addEventListener('click', (ev) => { if (ev.target === back) close(); });
        document.addEventListener('keydown', onKey);
        document.body.appendChild(back);
        no.focus();
    }

    /* ---------- in no office ---------- */

    function drawNone(body) {
        const adds = card('adds', T('biz.adds.title'));
        const ul = node('ul', 'biz-list');

        for (const n of [1, 2, 3, 4]) ul.appendChild(node('li', '', T(`biz.adds.${n}`)));

        adds.append(ul, node('p', 'sys-note', T('biz.free')));
        body.appendChild(adds);

        if (!here()) {
            body.appendChild(node('p', 'sys-away', T('biz.away.window')));

            return;
        }

        const go = card('begin');
        const btns = node('div', 'prefs-btns');

        btns.append(
            button(T('biz.start'), 'day-btn-main', () => { ui.form = 'start'; ui.seen = null; ui.focus = 'biz-f-folder'; draw(true); }),
            button(T('biz.join'), '', () => { ui.form = 'join'; ui.seen = null; ui.focus = 'biz-f-folder'; draw(true); }),
        );
        go.append(btns, node('p', 'sys-note biz-key-from', T('biz.keyFrom')), saidLine('begin'));
        body.appendChild(go);

        if (ui.form === 'start') body.appendChild(startForm());
        if (ui.form === 'join') body.appendChild(ui.seen ? lookStep() : joinForm());
    }

    function startForm() {
        const c = card('start', T('biz.start.title'), T('biz.start.what'));
        const example = T('biz.f.folderExample');

        c.append(
            field('folder', T('biz.f.folder'), { hint: T('biz.f.folderHint', { example }), mono: true }),
            field('office', T('biz.f.office'), { most: limits().name, spell: true }),
            field('me', T('biz.f.me'), { most: limits().name, spell: true }),
            field('key', T('biz.f.key'), { area: true, rows: 5, mono: true, hint: T('biz.f.keyHint') }),
        );

        const btns = node('div', 'prefs-btns');

        btns.append(
            button(T('biz.start.go'), 'day-btn-main', () => {
                if (!val('folder') || !val('office') || !val('me') || !val('key')) {
                    said.start = { text: T('biz.fill'), bad: true };
                    draw(true);

                    return;
                }

                act('start', async () => {
                    const out = await post('/api/business/start', { folder: val('folder'), name: val('office'), key: val('key'), my_name: val('me') });

                    // The key is sent once and kept nowhere on the page.
                    delete vals.key;
                    ui.form = '';
                    said.office = { text: T('biz.start.done', { fp: (out.office || {}).fingerprint || '' }) };

                    return out;
                });
            }),
            button(T('biz.cancel'), '', () => { ui.form = ''; delete vals.key; said.start = null; draw(true); }),
        );
        c.append(btns, saidLine('start'));

        return c;
    }

    function joinForm() {
        const c = card('join', T('biz.join.title'), T('biz.join.what'));

        c.append(
            field('folder', T('biz.f.folder'), { mono: true }),
            field('me', T('biz.f.me'), { most: limits().name, spell: true }),
        );

        const btns = node('div', 'prefs-btns');

        btns.append(
            button(T('biz.look.go'), 'day-btn-main', () => {
                if (!val('folder') || !val('me')) {
                    said.join = { text: T('biz.fill'), bad: true };
                    draw(true);

                    return;
                }

                act('join', async () => {
                    const out = await post('/api/business/look', { folder: val('folder') });

                    ui.seen = out.seen || null;

                    return out;
                });
            }),
            button(T('biz.cancel'), '', () => { ui.form = ''; ui.was = ''; said.join = null; draw(true); }),
        );
        c.append(btns, saidLine('join'));

        return c;
    }

    // What joining means here, from what the office says about itself.
    function notice(seen) {
        const lines = [T(seen.audit ? 'biz.notice.auditOn' : 'biz.notice.auditOff'), T('biz.notice.rules')];
        const rules = (seen.rules || []).length;

        if (rules) lines.push(plural(rules, 'biz.notice.rulesNow'));
        if ((seen.groups_off || []).length) lines.push(T('biz.notice.groups', { names: seen.groups_off.map(groupName).join(', ') }));
        if (seen.private_only) lines.push(T('biz.notice.private'));
        if ((seen.approvals || []).length) lines.push(T('biz.notice.approvals', { actions: actionNames(seen.approvals.map((a) => a.action)) }));
        lines.push(T('biz.notice.requests'));

        return lines;
    }

    function lookStep() {
        const seen = ui.seen;
        const c = card('look', T('biz.look.title'));

        c.append(
            fact(T('biz.look.office'), seen.office || '', 'as-typed'),
            fact(T('biz.look.company'), seen.company || '', 'as-typed'),
            fact(T('biz.look.seats'), T('biz.count', { n: seen.seats || 0, max: seen.seats_of || 0 })),
        );

        const fp = node('div', 'biz-fact');

        fp.append(node('span', 'biz-fact-name', T('biz.look.fp')), fingerprint(seen.fingerprint));
        c.append(fp, node('p', 'sys-note', T('biz.look.compare')));

        // Joining again: whether this is the office this computer left.
        if (ui.was) {
            const same = sameOffice(ui.was, seen);

            c.appendChild(node('p', same ? 'sys-note' : 'sys-said is-bad', T(same ? 'biz.look.sameKey' : 'biz.look.otherKey')));
        }

        const box = node('div', 'biz-notice');
        const ul = node('ul', 'biz-list');

        box.appendChild(node('h4', 'biz-notice-title', T('biz.notice.title')));
        for (const line of notice(seen)) ul.appendChild(node('li', '', line));
        box.appendChild(ul);
        c.appendChild(box);

        if (!seen.ok) {
            const why = seen.why === 'licence.bad' && seen.licence_why ? licenceReason(seen.licence_why) : reason(seen.why || 'office.failed');

            c.appendChild(node('p', 'sys-said is-bad', T('biz.look.no') + ' ' + why));
        }

        const btns = node('div', 'prefs-btns');
        const join = button(T('biz.look.join'), 'day-btn-main', () => act('look', async () => {
            const out = await post('/api/business/join', { folder: seen.folder || val('folder'), my_name: val('me'), fingerprint: seen.fingerprint });

            ui.form = '';
            ui.seen = null;
            ui.was = '';
            said.wait = { text: T('biz.join.done') };

            return out;
        }));

        join.disabled = busy || !seen.ok;
        btns.append(join, button(T('biz.cancel'), '', () => { ui.seen = null; said.look = null; draw(true); }));
        c.append(btns, saidLine('look'));

        return c;
    }

    /* ---------- waiting, removed, a file that cannot be used ---------- */

    function leave(cardID, closing, done) {
        return act(cardID, async () => {
            const out = await post('/api/business/leave', { closing: !!closing });

            for (const k of Object.keys(parts)) delete parts[k];

            return out;
        }, done || T('biz.leave.done'));
    }

    function drawWaiting(body, o) {
        const c = card('wait', T('biz.wait.title'));

        c.append(
            node('p', 'prefs-sub as-typed', T('biz.wait.text', { name: o.my_name || '' })),
            fact(T('biz.look.office'), o.office || '', 'as-typed'),
        );

        const fp = node('div', 'biz-fact');

        fp.append(node('span', 'biz-fact-name', T('biz.look.fp')), fingerprint(o.fingerprint));
        c.appendChild(fp);

        // This computer's own key, as the administrator sees it beside
        // the request: read out, so the request accepted is this one.
        if (o.my_key) {
            const mine = node('div', 'biz-fact biz-my-key');

            mine.append(node('span', 'biz-fact-name', T('biz.wait.myKey')), fingerprint(o.my_key));
            c.append(mine, node('p', 'day-hint', T('biz.wait.myKeyHint')));
        }

        const btns = node('div', 'prefs-btns');

        btns.append(
            button(T('biz.lookNow'), '', () => act('wait', () => post('/api/business/refresh', {}), T('biz.looked'))),
            button(T('biz.wait.back'), 'day-btn-danger', () => confirm(T('biz.wait.back'), T('biz.wait.backAsk'), T('biz.wait.backYes'),
                () => leave('begin', false))),
        );
        c.append(btns, saidLine('wait'));
        body.appendChild(c);
    }

    // Leaving, and then the form to join the same folder again.
    function rejoin(o) {
        const folder = o.folder || '';
        const me = o.my_name || (o.me || {}).name || '';
        const was = o.fingerprint || '';

        return leave('join', false, () => {
            ui.form = 'join';
            ui.seen = null;
            ui.was = was;
            vals.folder = folder;
            vals.me = me;
            ui.focus = 'biz-f-folder';

            return T('biz.rejoin.done');
        });
    }

    const sameOffice = (was, seen) => !!was && !!seen && seen.fingerprint === was;

    function rejoinButton(o) {
        return button(T('biz.rejoin'), '', () => confirm(T('biz.rejoin'), T('biz.rejoin.ask'), T('biz.rejoin.yes'), () => rejoin(o)));
    }

    /*
     * What the card of a seat that is out, or whose file cannot be used,
     * says and offers (business_page_test.go). A file that is gone, cut
     * or plain sheds nothing: while the brain's own store says this is a
     * seat of an office (o.applies), its rules go on applying, and the
     * ways on are to leave, or to leave and join again.
     */
    function goneOf(o) {
        if (o.state !== 'damaged') return { title: T('biz.removed.title'), lines: [T('biz.removed.text')], go: 'clear', rejoin: false };

        const why = reason(o.why || 'state.damaged');

        if (o.applies) return { title: T('biz.damaged.title'), lines: [why, T('biz.damaged.still')], go: 'leave', rejoin: true, rules: true };

        return { title: T('biz.damaged.title'), lines: [why, T('biz.damaged.none')], go: 'remove', rejoin: false };
    }

    function drawGone(body, o) {
        const g = goneOf(o);
        const c = card('gone', g.title);

        for (const line of g.lines) c.appendChild(node('p', 'prefs-sub', line));

        if (g.rules) {
            const r = o.rules || {};

            c.append(
                fact(T('biz.look.office'), o.office || '', 'as-typed'),
                fact(T('biz.small.groups'), (r.groups_off || []).length ? r.groups_off.map(groupName).join(', ') : T('biz.small.none')),
                fact(T('biz.small.private'), T(r.private_only ? 'biz.yes' : 'biz.no')),
            );

            // The rules in words, under their name as on a seat's page.
            if ((r.text || []).length) {
                const said = node('div', 'biz-fact biz-gone-rules');
                const list = node('ul', 'biz-list biz-fact-value');

                for (const rule of r.text) list.appendChild(node('li', 'biz-gone-rule as-typed', (bg() ? rule.text : (rule.text_en || rule.text)) || ''));

                said.append(node('span', 'biz-fact-name', T('biz.small.rules')), list);
                c.appendChild(said);
            }

            if ((o.approvals || []).length) c.appendChild(node('p', 'prefs-sub', T('biz.notice.approvals', { actions: actionNames(o.approvals.map((a) => a.action)) })));
        }

        const btns = node('div', 'prefs-btns');

        if (g.go === 'leave') {
            btns.appendChild(button(T('biz.leave'), 'day-btn-danger', () => confirm(T('biz.leave'), T('biz.damaged.leaveAsk'), T('biz.leave.yes'),
                () => leave('begin', false))));
        } else {
            btns.appendChild(button(T(g.go === 'remove' ? 'biz.damaged.go' : 'biz.removed.go'), 'day-btn-main', () => leave('begin', false)));
        }

        if (g.rejoin) btns.appendChild(rejoinButton(o));

        c.append(btns, saidLine('gone'));
        body.appendChild(c);
    }

    /* ---------- the office ---------- */

    function officeCard(o) {
        const mine = holdsKey(o);
        const c = card('office', T('biz.office.title'));
        const lic = o.licence || {};
        const status = lic.status || {};

        c.append(
            fact(T('biz.office.name'), o.office || '', 'as-typed'),
            fact(T('biz.office.company'), lic.company || '', 'as-typed'),
            fact(T('biz.office.role'), roleName(mine ? 'admin' : (o.me || {}).role)),
            fact(T('biz.office.me'), (o.me || {}).name || o.my_name || '', 'as-typed'),
            fact(T('biz.office.seats'), T('biz.office.seatsOf', { n: o.seats || 0, max: o.seats_of || 0 })),
        );

        if (lic.until) {
            c.append(
                fact(T('biz.office.until'), day(lic.until) + (status.state && status.state !== 'active' ? ` (${T(`biz.ls.${status.state}`)})` : '')),
                fact(T('biz.office.number'), (lic.id || '') + (lic.test ? ` (${T('biz.office.test')})` : ''), 'biz-mono'),
            );
        }

        c.appendChild(node('p', 'sys-note', T(mine ? 'biz.office.adminHere' : (isAdmin(o) ? 'biz.office.adminElse' : 'biz.lookEvery'))));

        if (ui.open.details) {
            const fp = node('div', 'biz-fact');

            fp.append(node('span', 'biz-fact-name', T('biz.office.fp')), fingerprint(o.fingerprint));
            c.append(
                fp,
                node('p', 'day-hint', T('biz.office.fpHint')),
                fact(T('biz.office.folder'), o.folder || '', 'biz-mono as-typed'),
                fact(T('biz.office.checked'), o.checked ? dayTime(o.checked) : ''),
                fact(T('biz.office.changed'), o.changed ? dayTime(o.changed) : ''),
            );

            if (mine || isAdmin(o)) c.appendChild(node('p', 'day-hint', T('biz.lookEvery')));
        }

        const btns = node('div', 'prefs-btns');
        const details = button(T('biz.details'), 'day-btn-link', () => { ui.open.details = !ui.open.details; draw(true); });

        details.setAttribute('aria-expanded', String(!!ui.open.details));
        btns.append(button(T('biz.lookNow'), '', () => act('office', () => post('/api/business/refresh', {}), T('biz.looked'))), details);

        if (mine) {
            btns.append(
                button(T('biz.rename'), '', () => { ui.open.rename = !ui.open.rename; vals.rename = o.office || ''; ui.focus = 'biz-f-rename'; draw(true); }),
                button(T('biz.newKey'), '', () => { ui.open.newKey = !ui.open.newKey; ui.checked = null; delete vals.newkey; ui.focus = 'biz-f-newkey'; draw(true); }),
            );
        }

        c.appendChild(btns);

        if (mine && ui.open.rename) {
            const form = node('div', 'biz-form');
            const fb = node('div', 'prefs-btns');

            fb.append(
                button(T('biz.rename.go'), 'day-btn-main', () => act('office', async () => {
                    const out = await post('/api/business/rename', { name: val('rename') });

                    ui.open.rename = false;

                    return out;
                }, T('biz.done'))),
                button(T('biz.cancel'), '', () => { ui.open.rename = false; draw(true); }),
            );
            form.append(field('rename', T('biz.f.office'), { most: limits().name, spell: true }), fb);
            c.appendChild(form);
        }

        if (mine && ui.open.newKey) c.appendChild(newKeyForm(o));

        c.appendChild(saidLine('office'));

        return c;
    }

    // A new key says what it is for before anything changes.
    function newKeyForm(o) {
        const form = node('div', 'biz-form');
        const fb = node('div', 'prefs-btns');
        const seen = ui.checked;

        form.appendChild(node('p', 'sys-note', T('biz.newKey.what')));

        if (!seen) {
            form.appendChild(field('newkey', T('biz.f.key'), { area: true, rows: 5, mono: true }));
            fb.append(button(T('biz.newKey.check'), 'day-btn-main', () => {
                if (!val('newkey')) {
                    said.office = { text: T('biz.fill'), bad: true };
                    draw(true);

                    return;
                }

                act('office', async () => {
                    const out = await post('/api/business/licence/check', { key: val('newkey') });

                    ui.checked = out.licence || null;

                    return null;
                });
            }));
        } else {
            const fewer = Number(seen.seats || 0) < Number(o.seats || 0);
            const over = !!(seen.status && !seen.status.works);

            form.appendChild(node('p', 'prefs-sub as-typed', T('biz.newKey.says', {
                company: seen.company || '', seats: seen.seats || 0, date: day(seen.until), id: seen.id || '',
            })));

            // A key that does not work today is said so, and is not offered.
            if (over) form.appendChild(node('p', 'sys-said is-bad', licenceReason(seen.status.why || seen.status.state)));
            if (fewer) form.appendChild(node('p', 'sys-said is-bad', T('biz.newKey.fewer', { n: o.seats || 0 })));

            const use = button(T('biz.newKey.use'), 'day-btn-main', () => act('office', async () => {
                const out = await post('/api/business/licence', { key: val('newkey') });

                delete vals.newkey;
                ui.checked = null;
                ui.open.newKey = false;

                return out;
            }, T('biz.newKey.done')));

            use.disabled = busy || fewer || over;
            fb.appendChild(use);
        }

        fb.appendChild(button(T('biz.cancel'), '', () => { ui.open.newKey = false; ui.checked = null; delete vals.newkey; draw(true); }));
        form.appendChild(fb);

        return form;
    }

    /* ---------- people ---------- */

    function roleChoices() {
        return ['member', 'approver', 'admin'].map((r) => [r, roleName(r)]);
    }

    function peopleCard(o) {
        const mine = holdsKey(o);
        const c = card('people', T(mine ? 'biz.people.title' : 'biz.people.readOnly'));
        const ul = node('ul', 'biz-rows');

        for (const p of o.roster || []) {
            const li = node('li', 'biz-row' + (mine ? ' biz-person' : ''));
            const text = node('div', 'prefs-text');
            const name = node('span', 'prefs-name as-typed', p.name || p.seat);

            if (p.me) name.textContent = `${p.name || p.seat} (${T('biz.you')})`;

            text.append(name, node('span', 'prefs-sub', mine
                ? T('biz.people.since', { date: day(p.added) })
                : roleName(p.role) + (p.publishes && p.role !== 'admin' ? ', ' + T('biz.people.publishes').toLowerCase() : '')));
            li.appendChild(text);

            if (mine) {
                const tools = node('div', 'biz-row-tools');
                const key = 'role-' + p.seat;

                vals[key] = p.role;
                tools.appendChild(field(key, T('biz.people.role', { name: p.name || p.seat }), {
                    choices: roleChoices(),
                    changed: (role) => act('people', () => post('/api/business/seat/role', { seat: p.seat, role }), T('biz.done')),
                }));

                const pub = node('div', 'biz-switch-row');

                pub.appendChild(node('span', 'biz-switch-name', p.role === 'admin' ? `${T('biz.people.publishes')}: ${T('biz.people.always')}` : T('biz.people.publishes')));

                if (p.role !== 'admin') {
                    pub.appendChild(toggle(p.publishes, T('biz.people.publishesOf', { name: p.name || p.seat }),
                        () => act('people', () => post('/api/business/seat/publishes', { seat: p.seat, publishes: !p.publishes }), T('biz.done'))));
                }

                tools.appendChild(pub);

                if (!p.me) {
                    tools.appendChild(button(T('biz.people.remove'), 'day-btn-danger', () => confirm(T('biz.people.remove'),
                        T('biz.people.removeAsk', { name: p.name || p.seat }), T('biz.people.removeYes'),
                        () => act('people', () => post('/api/business/seat/remove', { seat: p.seat }), T('biz.done')))));
                }

                li.appendChild(tools);
            }

            ul.appendChild(li);
        }

        c.appendChild(ul);

        if (mine) c.appendChild(joinersBox(o));

        c.appendChild(saidLine('people'));

        return c;
    }

    // Accepting names the key that was shown for the request: a request put
    // in its place since is not the one that is accepted.
    function acceptBody(p, role) {
        return { seat: p.seat, key: p.key || '', role: role || 'member', publishes: false };
    }

    function joinersBox(o) {
        const box = node('div', 'biz-sub');
        const j = parts.joiners || {};
        const full = Number(o.seats || 0) >= Number(o.seats_of || 0);

        box.appendChild(node('h4', 'biz-sub-title', T('biz.joiners.title')));

        // Whose request it is, is known only by the key: compared by
        // voice before anybody is accepted.
        box.appendChild(node('p', 'day-hint biz-joiners-hint', T('biz.joiners.hint')));

        if (j.failed) {
            box.appendChild(node('p', 'sys-said is-bad', j.failed));

            return box;
        }

        const list = j.joiners || [];

        if (!list.length) box.appendChild(node('p', 'sys-empty', T('biz.joiners.none')));
        if (list.length && full) box.appendChild(node('p', 'sys-said is-bad', T('biz.joiners.full', { max: o.seats_of || 0 })));

        const ul = node('ul', 'biz-rows');

        for (const p of list) {
            const li = node('li', 'biz-row biz-person');
            const text = node('div', 'prefs-text');
            const key = 'accept-' + p.seat;

            text.append(
                node('span', 'prefs-name as-typed', p.name || p.seat),
                node('span', 'prefs-sub', T('biz.joiners.asked', { when: dayTime(p.asked) })),
                node('span', 'prefs-sub biz-mono', T('biz.joiners.key', { key: p.key || '' })),
            );

            const tools = node('div', 'biz-row-tools');
            const accept = button(T('biz.joiners.accept'), 'day-btn-main', () => act('people',
                () => post('/api/business/accept', acceptBody(p, val(key))), T('biz.done')));

            accept.disabled = busy || full;
            tools.append(
                field(key, T('biz.joiners.role', { name: p.name || p.seat }), { choices: roleChoices(), first: 'member' }),
                accept,
                button(T('biz.joiners.decline'), '', () => act('people', () => post('/api/business/decline', { seat: p.seat }), T('biz.done'))),
            );
            li.append(text, tools);
            ul.appendChild(li);
        }

        if (list.length) box.appendChild(ul);

        if ((j.refused || []).length) {
            box.appendChild(node('h4', 'biz-sub-title', T('biz.joiners.refused')));

            const bad = node('ul', 'biz-list');

            for (const r of j.refused) bad.appendChild(node('li', 'as-typed', `${r.name}: ${reason(r.why)}`));

            box.appendChild(bad);
        }

        return box;
    }

    /* ---------- the office's rules ---------- */

    function rulesBody(o) {
        const r = o.rules || {};

        return {
            text: (r.text || []).map((t) => ({ id: t.id, text: t.text })),
            groups_off: (r.groups_off || []).slice(),
            private_only: !!r.private_only,
            audit: !!r.audit,
        };
    }

    function saveRules(o, change) {
        return act('rules', async () => {
            const body = rulesBody(o);

            change(body);

            return post('/api/business/rules', body);
        }, T('biz.rules.saved'));
    }

    function switchRow(name, what, pressed, label, run) {
        const row = node('div', 'prefs-row biz-switch-line');
        const text = node('div', 'prefs-text');

        text.append(node('span', 'prefs-name', name), node('span', 'prefs-sub', what));
        row.append(text, run ? toggle(pressed, label, run) : node('span', 'sys-pill', T(pressed ? 'biz.on' : 'biz.off')));

        return row;
    }

    function rulesCard(o) {
        const mine = holdsKey(o);
        const r = o.rules || {};
        const c = card('rules', T('biz.rules.title'), T(mine ? 'biz.rules.lead' : 'biz.rules.leadMember'));
        const texts = r.text || [];
        const max = limits().rule_texts;

        if (!texts.length) c.appendChild(node('p', 'sys-empty', T('biz.rules.none')));

        const ul = node('ul', 'biz-rows');

        for (const t of texts) {
            const li = node('li', 'biz-row');

            if (mine && ui.open.rule === t.id) {
                const fb = node('div', 'prefs-btns');

                fb.append(
                    button(T('biz.rules.save'), 'day-btn-main', () => saveRules(o, (body) => {
                        body.text = body.text.map((x) => (x.id === t.id ? { id: x.id, text: val('rule-edit') } : x));
                        ui.open.rule = '';
                    })),
                    button(T('biz.cancel'), '', () => { ui.open.rule = ''; draw(true); }),
                );
                li.append(field('rule-edit', T('biz.rules.text'), { area: true, rows: 3, most: limits().rule_text, spell: true }), fb);
            } else {
                li.appendChild(node('p', 'biz-rule as-typed', (bg() ? t.text : (t.text_en || t.text)) || ''));

                if (mine) {
                    const tools = node('div', 'biz-row-tools');

                    tools.append(
                        button(T('biz.rules.edit'), '', () => { ui.open.rule = t.id; ui.open.addRule = false; vals['rule-edit'] = t.text; ui.focus = 'biz-f-rule-edit'; draw(true); }),
                        button(T('biz.rules.remove'), '', () => saveRules(o, (body) => { body.text = body.text.filter((x) => x.id !== t.id); })),
                    );
                    li.appendChild(tools);
                }
            }

            ul.appendChild(li);
        }

        if (texts.length) c.appendChild(ul);

        if (mine && ui.open.addRule) {
            const form = node('div', 'biz-form');
            const fb = node('div', 'prefs-btns');

            fb.append(
                button(T('biz.rules.save'), 'day-btn-main', () => {
                    if (!val('rule-new')) {
                        said.rules = { text: T('biz.fill'), bad: true };
                        draw(true);

                        return;
                    }

                    saveRules(o, (body) => {
                        body.text.push({ id: newID('r'), text: val('rule-new') });
                        ui.open.addRule = false;
                        delete vals['rule-new'];
                    });
                }),
                button(T('biz.cancel'), '', () => { ui.open.addRule = false; draw(true); }),
            );
            form.append(field('rule-new', T('biz.rules.text'), { area: true, rows: 3, most: limits().rule_text, spell: true }), fb);
            c.appendChild(form);
        } else if (mine) {
            const btns = node('div', 'prefs-btns');
            const add = button(T('biz.rules.add'), '', () => { ui.open.addRule = true; ui.open.rule = ''; ui.focus = 'biz-f-rule-new'; draw(true); });

            add.disabled = busy || texts.length >= max;
            btns.appendChild(add);
            c.appendChild(btns);

            if (texts.length >= max) c.appendChild(node('p', 'day-hint', T('biz.rules.full', { max })));
        }

        // The groups of tools, by the names More tools gives them.
        const groups = node('div', 'biz-sub');
        const off = r.groups_off || [];

        groups.appendChild(node('h4', 'biz-sub-title', T(mine ? 'biz.rules.groupsMine' : 'biz.rules.groups')));

        if (mine) {
            // A lit switch is a group the office allows: each person still
            // switches it on for themselves.
            groups.appendChild(node('p', 'sys-note', T('biz.rules.groupsWhat')));

            for (const id of (data.options || {}).groups || []) {
                const isOff = off.includes(id);
                const name = groupName(id);

                groups.appendChild(switchRow(name, T(isOff ? 'biz.rules.gOff' : 'biz.rules.gAllowed'), !isOff,
                    T(isOff ? 'biz.rules.groupOn' : 'biz.rules.groupOff', { name }),
                    () => saveRules(o, (body) => { body.groups_off = isOff ? body.groups_off.filter((g) => g !== id) : body.groups_off.concat(id); })));
            }
        } else if (off.length) {
            const list = node('ul', 'biz-list');

            for (const id of off) list.appendChild(node('li', '', groupName(id)));

            groups.appendChild(list);
        } else {
            groups.appendChild(node('p', 'sys-empty', T('biz.rules.groupsNone')));
        }

        c.append(
            groups,
            switchRow(T('biz.rules.private'), T('biz.rules.privateWhat'), !!r.private_only, T('biz.rules.private'),
                mine ? () => saveRules(o, (body) => { body.private_only = !body.private_only; }) : null),
            switchRow(T('biz.rules.audit'), T('biz.rules.auditWhat'), !!r.audit, T('biz.rules.audit'),
                mine ? () => saveRules(o, (body) => { body.audit = !body.audit; }) : null),
            saidLine('rules'),
        );

        return c;
    }

    /* ---------- approval rules ---------- */

    function approvalsCard(o) {
        const mine = holdsKey(o);
        const c = card('approvals', T('biz.appr.title'), T('biz.appr.lead'));
        const rules = o.approvals || [];
        const ul = node('ul', 'biz-rows');

        const save = (action, who, note) => act('approvals', () => {
            const next = rules.filter((x) => x.action !== action).map((x) => ({ id: x.id, action: x.action, who: x.who, note: x.note || '' }));
            const was = rules.find((x) => x.action === action);

            if (who !== 'none') {
                next.push({ id: was ? was.id : newID('a'), action, who: who === 'named' ? was.who : who, note: note === undefined ? ((was && was.note) || '') : note });
            }

            return post('/api/business/approvals', { approvals: next });
        }, T('biz.rules.saved'));

        for (const action of ACTIONS) {
            const rule = rules.find((x) => x.action === action);
            const li = node('li', 'biz-row biz-approval');
            const text = node('div', 'prefs-text');

            text.append(node('span', 'prefs-name', T(`biz.act.${action}`)), node('span', 'prefs-sub', T(`biz.act.${action}.what`)));
            li.appendChild(text);

            if (!mine) {
                li.appendChild(node('span', 'biz-who as-typed', whoOf(rule, o.roster)));

                if (rule && rule.note) li.appendChild(node('p', 'day-hint as-typed', rule.note));

                ul.appendChild(li);

                continue;
            }

            const named = !!rule && Array.isArray(rule.who);
            const key = 'who-' + action;
            const choices = [['none', T('biz.who.none')], ['admin', T('biz.who.admin')], ['approvers', T('biz.who.approvers')]];

            if (named) choices.push(['named', whoOf(rule, o.roster)]);

            vals[key] = !rule ? 'none' : (named ? 'named' : rule.who);

            const tools = node('div', 'biz-row-tools');

            tools.appendChild(field(key, T('biz.appr.who', { action: T(`biz.act.${action}`) }), { choices, changed: (who) => save(action, who) }));

            if (rule) {
                const noteKey = 'note-' + action;

                if (vals[noteKey] === undefined) vals[noteKey] = rule.note || '';

                // The whole note is in sight: the field wraps and grows.
                tools.append(
                    field(noteKey, T('biz.appr.note'), { area: true, rows: 1, grows: true, wide: true, most: limits().note, spell: true }),
                    button(T('biz.appr.noteSave'), '', () => save(action, vals[key], val(noteKey).replace(/\s+/g, ' '))),
                );
            }

            li.appendChild(tools);
            ul.appendChild(li);
        }

        c.append(ul, saidLine('approvals'));

        return c;
    }

    /* ---------- the shared library ---------- */

    function libraryCard(o) {
        const c = card('library', T('biz.lib.title'), T('biz.lib.lead'));
        const lib = parts.library || {};

        if (lib.failed) {
            c.append(node('p', 'sys-said is-bad', T('biz.lib.unread') + ' ' + lib.failed), saidLine('library'));

            return c;
        }

        const items = (lib.items || []).filter((i) => !i.removed);

        if (!items.length) c.appendChild(node('p', 'sys-empty', T('biz.lib.none')));

        const ul = node('ul', 'biz-rows');

        for (const item of items) {
            const li = node('li', 'biz-row');
            const text = node('div', 'prefs-text');

            text.append(
                node('span', 'prefs-name as-typed', item.name || ''),
                node('span', 'prefs-sub as-typed', `${T(`biz.kind.${item.kind}`)}, ${size(item.size)}. ${T('biz.lib.by', { name: item.by_name || item.by || '', when: dayTime(item.at) })}`),
            );
            li.appendChild(text);

            if (item.may_remove) {
                li.appendChild(button(T('biz.lib.remove'), '', () => confirm(T('biz.lib.remove'), T('biz.lib.removeAsk', { name: item.name || '' }), T('biz.lib.removeYes'),
                    () => act('library', () => post('/api/business/library/remove', { id: item.id }), T('biz.lib.removed')))));
            }

            ul.appendChild(li);
        }

        if (items.length) c.appendChild(ul);

        if (lib.may_publish) {
            const btns = node('div', 'prefs-btns');

            btns.append(
                button(T('biz.lib.addDoc'), '', () => { ui.open.add = ui.open.add === 'doc' ? '' : 'doc'; ui.focus = 'biz-f-doc-path'; draw(true); }),
                button(T('biz.lib.addSkill'), '', () => { ui.open.add = ui.open.add === 'skill' ? '' : 'skill'; ui.focus = 'biz-f-skill-name'; draw(true); }),
            );
            c.appendChild(btns);

            if (ui.open.add === 'doc') {
                const form = node('div', 'biz-form');
                const fb = node('div', 'prefs-btns');

                fb.append(
                    button(T('biz.lib.publish'), 'day-btn-main', () => {
                        if (!val('doc-path')) {
                            said.library = { text: T('biz.fill'), bad: true };
                            draw(true);

                            return;
                        }

                        act('library', async () => {
                            const out = await post('/api/business/library/publish', { kind: 'document', path: val('doc-path') });

                            delete vals['doc-path'];
                            ui.open.add = '';

                            return out;
                        }, T('biz.lib.published'));
                    }),
                    button(T('biz.cancel'), '', () => { ui.open.add = ''; draw(true); }),
                );
                form.append(field('doc-path', T('biz.lib.path'), { mono: true, hint: T('biz.lib.docHint', { mb: limits().doc_mb }) }), fb);
                c.appendChild(form);
            }

            if (ui.open.add === 'skill') {
                const form = node('div', 'biz-form');
                const fb = node('div', 'prefs-btns');

                fb.append(
                    button(T('biz.lib.publish'), 'day-btn-main', () => {
                        if (!val('skill-name') || !val('skill-text')) {
                            said.library = { text: T('biz.fill'), bad: true };
                            draw(true);

                            return;
                        }

                        act('library', async () => {
                            const out = await post('/api/business/library/publish', { kind: 'skill', name: val('skill-name'), text: vals['skill-text'] });

                            delete vals['skill-name'];
                            delete vals['skill-text'];
                            ui.open.add = '';

                            return out;
                        }, T('biz.lib.published'));
                    }),
                    button(T('biz.cancel'), '', () => { ui.open.add = ''; draw(true); }),
                );
                form.append(
                    field('skill-name', T('biz.lib.skillName'), { most: 60, spell: true }),
                    field('skill-text', T('biz.lib.skillText'), { area: true, rows: 8, spell: true, hint: T('biz.lib.skillHint', { mb: limits().skill_mb }) }),
                    fb,
                );
                c.appendChild(form);
            }
        } else {
            c.appendChild(node('p', 'day-hint', T('biz.lib.mayNot')));
        }

        if (o.carrying && o.carrying.name) {
            c.appendChild(node('p', 'sys-note as-typed biz-carrying', T('biz.lib.carrying',
                { name: o.carrying.name, done: size(o.carrying.done || 0), of: size(o.carrying.of || 0) })));
        }

        if ((lib.refused || []).length) {
            const box = node('div', 'biz-sub');
            const bad = node('ul', 'biz-list');

            box.appendChild(node('h4', 'biz-sub-title', T('biz.lib.refused')));

            for (const r of lib.refused) {
                const by = ((o.roster || []).find((p) => p.seat === r.by) || {}).name || r.by;
                const what = by ? T('biz.lib.refusedBy', { file: r.name || r.file, by }) : (r.name || r.file);

                bad.appendChild(node('li', 'as-typed', `${what}: ${reason(r.why)}`));
            }

            box.appendChild(bad);
            c.appendChild(box);
        }

        c.appendChild(saidLine('library'));

        return c;
    }

    /* ---------- approvals: for me, and my own ---------- */

    function forMeCard(o) {
        const c = card('forme', T('biz.forMe.title'));
        const q = parts.requests || {};

        if (q.failed || q.why) {
            c.append(node('p', 'sys-said is-bad', T('biz.forMe.unread') + ' ' + (q.failed || (q.held ? reason(q.held) : reason(q.why)))), saidLine('forme'));

            return c;
        }

        const list = q.for_me || [];

        if (!list.length) c.appendChild(node('p', 'sys-empty', T('biz.forMe.none')));

        const ul = node('ul', 'biz-rows');

        for (const r of list) {
            const li = node('li', 'biz-row biz-ask');
            const key = 'decide-' + r.id;
            const btns = node('div', 'prefs-btns');

            const decide = (yes) => act('forme', async () => {
                const out = await post('/api/business/requests/decide', { id: r.id, yes, note: val(key) });

                delete vals[key];

                return out;
            }, T(yes ? 'biz.forMe.saidYes' : 'biz.forMe.saidNo'));

            btns.append(button(T('biz.forMe.yes'), 'day-btn-fill', () => decide(true)), button(T('biz.forMe.no'), 'day-btn-no', () => decide(false)));
            li.append(
                node('p', 'prefs-name as-typed', T('biz.forMe.who', { name: r.name || r.seat, actions: actionNames(r.mine && r.mine.length ? r.mine : r.actions) })),
                node('p', 'prefs-sub', T('biz.forMe.tool', { tool: toolName(r.tool) })),
                node('p', 'day-hint', T('biz.forMe.card')),
                node('p', 'biz-quote as-typed', shownSummary(r)),
                ...(cutLine(r) ? [node('p', 'sys-said is-bad biz-cut', cutLine(r))] : []),
                node('p', 'day-hint', T('biz.forMe.until', { asked: dayTime(r.asked), until: dayTime(r.until) })),
                field(key, T('biz.forMe.note'), { most: ((data.options || {}).limits || {}).decision_note || 500, spell: true }),
                btns,
            );
            ul.appendChild(li);
        }

        if (list.length) c.appendChild(ul);

        c.appendChild(saidLine('forme'));

        return c;
    }

    /*
     * A request's line as the page shows it. The line itself is what its
     * seat signed and is not changed. Two parts of it are the program's
     * own fixed words and are said in the page's language: the sentence
     * about the tool it begins with (the server sends that sentence and
     * its Bulgarian beside the request, lead and lead_bg) and the mark a
     * cut line ends in (the count travels as cut, the mark as it was written
     * as mark). Everything between is
     * shown as it was typed.
     */
    function shownSummary(r) {
        let text = String((r && r.summary) || '');
        const n = Number((r && r.cut) || 0);
        const mark = String((r && r.mark) || '');
        let cut = '';

        if (n > 0 && mark && text.endsWith(mark)) {
            text = text.slice(0, text.length - mark.length);
            cut = ' … ' + T(n === 1 ? 'biz.cutMark1' : 'biz.cutMarkN', { n });
        }

        if (bg() && r && r.lead && r.lead_bg && (text === r.lead || text.startsWith(r.lead + ' | '))) text = r.lead_bg + text.slice(r.lead.length);

        return text + cut;
    }

    // A request that was cut says so, and by how much.
    function cutLine(r) {
        const n = Number((r && r.cut) || 0);

        if (!(n > 0)) return '';

        return T(n === 1 ? 'biz.forMe.cut1' : 'biz.forMe.cutN', { n, name: r.name || r.seat || '' });
    }

    function endedWords(e) {
        let state = T(`biz.rs.${e.state}`);

        // Nobody confirmed it: it is looked at before it is asked for again.
        if (e.state === 'approved' && e.unsure) {
            const sends = /mail|draft|reply/.test(String(e.tool || ''));

            state = e.by ? T('biz.mine.by', { state, who: e.by }) : state;

            return `${state}${T('biz.mine.ranUnsure')} ${T(sends ? 'biz.mine.lookSent' : 'biz.mine.lookFirst')}`;
        }

        // Who approved is not who carried it out: the name goes with the yes.
        if (e.state === 'approved' && e.by) return T(e.done ? 'biz.mine.ranOkBy' : 'biz.mine.ranBadBy', { who: e.by });
        if (e.state === 'approved') state = T(e.done ? 'biz.mine.ranOk' : 'biz.mine.ranBad');

        return e.by ? T('biz.mine.by', { state, who: e.by }) : state;
    }

    function mineCard() {
        const c = card('mine', T('biz.mine.title'));
        const q = parts.requests || {};

        if (q.failed) {
            c.appendChild(node('p', 'sys-said is-bad', q.failed));

            return c;
        }

        const list = q.mine || [];
        const ended = q.ended || [];

        if (!list.length) c.appendChild(node('p', 'sys-empty', T('biz.mine.none')));

        const ul = node('ul', 'biz-rows');

        for (const r of list) {
            const li = node('li', 'biz-row biz-ask');
            const names = [];

            for (const w of r.waits || []) for (const n of w.who || []) if (!names.includes(n)) names.push(n);

            li.append(
                node('p', 'biz-quote as-typed', shownSummary(r) || toolName(r.tool)),
                node('p', 'prefs-name as-typed', T('biz.mine.waits', { who: names.length ? names.join(T('office.or')) : T('office.nobody') })),
                node('p', 'day-hint', r.written ? T('biz.mine.until', { asked: dayTime(r.asked), until: dayTime(r.until) }) : T('biz.mine.notWritten')),
            );

            for (const w of r.waits || []) if (w.note) li.appendChild(node('p', 'day-hint as-typed', w.note));

            li.appendChild(button(T('biz.mine.back'), '', () => act('mine', async () => {
                const res = await fetch(`/api/approvals/${r.invocation}/deny`, { method: 'POST' });

                if (!res.ok) throw failure(res.status, await res.json().catch(() => null));

                window.dispatchEvent(new Event('pn-decided'));

                return null;
            }, T('biz.mine.backDone'))));
            ul.appendChild(li);
        }

        if (list.length) c.appendChild(ul);

        if (ended.length) {
            const box = node('div', 'biz-sub');
            const done = node('ul', 'biz-rows');

            box.appendChild(node('h4', 'biz-sub-title', T('biz.mine.ended')));

            for (const e of ended) {
                const li = node('li', 'biz-row biz-ask');

                li.append(
                    node('p', 'biz-quote as-typed', (bg() && e.summary_bg) || e.summary || toolName(e.tool)),
                    node('p', 'prefs-sub as-typed', `${endedWords(e)}. ${dayTime(e.at)}`),
                );

                if (e.note) li.append(node('p', 'day-hint', T('biz.mine.note')), node('p', 'biz-quote as-typed', e.note));

                done.appendChild(li);
            }

            box.appendChild(done);
            c.appendChild(box);
        }

        c.appendChild(saidLine('mine'));

        return c;
    }

    /* ---------- the log ---------- */

    function verdict(log) {
        if (log.error) return { bad: true, text: T('biz.log.unread', { why: reason(log.error) }) };

        const r = log.result || {};

        if (r.intact) return { bad: false, text: `${T('biz.log.intact')}, ${plural(r.lines || 0, 'biz.log.lines')}` };

        // Shorter than it was when it was last read here: its end was cut.
        if (r.why === 'audit.cut') return { bad: true, text: T('biz.log.cut', { n: r.cut_after || 0, why: reason('audit.cut') }) };

        return { bad: true, text: T('biz.log.broken', { n: r.broken_at || 0, why: reason(r.why || 'audit.changed') }) };
    }

    function whatOf(line) {
        // A skill and a tool of an integration are written under one fixed
        // word each, never under the name somebody else gave them.
        const counted = /^\(an? (skill|integration)\)$/.exec(line.what || '');

        if (counted) return T(counted[1] === 'skill' ? 'biz.aw.skill' : 'biz.aw.integration');
        if (line.kind === 'tool') return toolName(line.what);

        const k = 'biz.aw.' + String(line.what || '').replace(/\s+/g, '_');
        const s = T(k);

        return s === k ? String(line.what || '') : s;
    }

    // The line under an entry. A tool's line is the program's own sentence
    // about that tool, written in English; the server sends the Bulgarian
    // of exactly that sentence beside the logs.
    function lineText(line, saidBG) {
        const text = line.summary || '';

        if (bg() && line.kind === 'tool' && saidBG && saidBG[text]) return saidBG[text];

        return text;
    }

    function outcomeOf(line) {
        const k = 'biz.ao.' + line.outcome;
        const s = T(k);

        return s === k ? String(line.outcome || '') : s;
    }

    function logCard(o) {
        const mine = holdsKey(o);
        const c = card('log', T(mine ? 'biz.log.title' : 'biz.log.titleMine'), T('biz.log.lead'));
        const a = parts.audit || {};
        const show = () => act('log', async () => null);
        const filter = node('div', 'biz-filter');

        if (!(o.rules || {}).audit) c.appendChild(node('p', 'day-hint', T('biz.log.off')));

        if (mine) {
            const seats = [['', T('biz.log.all')]];
            const seen = new Set();

            for (const p of o.roster || []) { seats.push([p.seat, p.name || p.seat]); seen.add(p.seat); }
            for (const l of a.logs || []) if (!seen.has(l.seat)) seats.push([l.seat, `${l.name || l.seat} (${T('biz.log.former')})`]);

            filter.appendChild(field('log-seat', T('biz.log.seat'), { choices: seats, first: '' }));
        }

        filter.append(
            field('log-from', T('biz.log.from'), { type: 'date' }),
            field('log-to', T('biz.log.to'), { type: 'date' }),
        );

        const fb = node('div', 'prefs-btns');

        fb.append(
            button(T('biz.log.show'), '', show),
            button(T('biz.log.export'), '', () => act('log', () => post('/api/business/audit/save',
                { seat: val('log-seat'), from: val('log-from'), to: val('log-to'), lang: bg() ? 'bg' : 'en' }),
            (out) => {
                const s = (out && out.saved) || {};

                // The folder as a person names it ("~/Documents"), not the
                // whole path with the account's name in it.
                return T(Number(s.lines) === 1 ? 'biz.log.exported1' : 'biz.log.exportedN', { n: s.lines || 0, name: s.name || '', folder: s.folder_shown || s.folder || '' });
            })),
        );
        filter.appendChild(fb);
        c.appendChild(filter);

        if (a.failed) {
            c.append(node('p', 'sys-said is-bad', a.failed), saidLine('log'));

            return c;
        }

        for (const log of a.logs || []) {
            const box = node('div', 'biz-sub biz-log');
            const head = node('div', 'biz-log-head');
            const v = verdict(log);
            const lines = log.lines || [];
            const shown = lines.slice(-SHOWN_LINES).reverse();

            head.append(
                node('h4', 'biz-sub-title as-typed', (log.name || log.seat) + (log.former ? ` (${T('biz.log.former')})` : '')),
                node('span', 'biz-verdict' + (v.bad ? ' is-bad' : ' is-ok'), v.text),
            );
            box.appendChild(head);

            // A seat that has written nothing for a long time is seen.
            if (log.last && !String(log.last).startsWith('0001')) box.appendChild(node('p', 'day-hint biz-log-last', T('biz.log.last', { when: dayTime(log.last) })));

            if (!lines.length) box.appendChild(node('p', 'sys-empty', T('biz.log.empty')));
            if (lines.length > shown.length) box.appendChild(node('p', 'day-hint', T('biz.log.latest', { n: shown.length, all: lines.length })));

            const ul = node('ul', 'biz-lines');

            for (const line of shown) {
                const li = node('li', 'biz-line');
                const top = node('div', 'biz-line-top');

                top.append(
                    node('span', 'biz-line-when', dayTime(line.at)),
                    node('span', 'biz-line-kind', T(`biz.ak.${line.kind}`)),
                    node('span', 'biz-line-what as-typed', whatOf(line)),
                    node('span', 'biz-line-out', outcomeOf(line)),
                );
                top.children[3].dataset.out = line.outcome || '';
                li.append(top, node('p', 'biz-line-text as-typed', lineText(line, a.said_bg)));
                ul.appendChild(li);
            }

            if (shown.length) box.appendChild(ul);

            c.appendChild(box);
        }

        c.appendChild(saidLine('log'));

        return c;
    }

    /* ---------- leaving ---------- */

    function leaveCard(o) {
        const mine = holdsKey(o);
        const c = card('leave', T('biz.leave.title'));
        const btns = node('div', 'prefs-btns');

        btns.appendChild(button(T(mine ? 'biz.close' : 'biz.leave'), 'day-btn-danger', () => confirm(
            T(mine ? 'biz.close' : 'biz.leave'), T(mine ? 'biz.close.ask' : 'biz.leave.ask'), T(mine ? 'biz.close.yes' : 'biz.leave.yes'),
            () => leave('begin', mine))));
        // Over by this computer's clock: when the clock was wrong and the
        // office goes on for the others, the way back is to join again.
        if (!mine && endedHere(o)) {
            c.appendChild(node('p', 'prefs-sub', T('biz.rejoin.ended')));
            btns.appendChild(rejoinButton(o));
        }

        c.append(btns, saidLine('leave'));

        return c;
    }

    const endedHere = (o) => !!o && (o.held === 'held.ended' || ((o.licence || {}).status || {}).state === 'ended');

    /* ---------- a seat, and the administrator's computer ---------- */

    function drawOffice(body, o) {
        body.appendChild(officeCard(o));

        if (approves(o) || ((parts.requests || {}).for_me || []).length) body.appendChild(forMeCard(o));

        body.append(mineCard());

        if (holdsKey(o)) body.append(peopleCard(o), rulesCard(o), approvalsCard(o), libraryCard(o), logCard(o));
        else body.append(rulesCard(o), approvalsCard(o), libraryCard(o), logCard(o), peopleCard(o));

        body.appendChild(leaveCard(o));
    }

    /* ---------- a page that is not the window ---------- */

    function drawSmall(body) {
        const s = small || {};

        if (!s.state || s.state === 'none') {
            drawNone(body);

            return;
        }

        const c = card('small', T('biz.office.title'));

        c.append(
            fact(T('biz.small.office'), s.office || '', 'as-typed'),
            fact(T('biz.small.state'), T(`biz.st.${s.state}`)),
            fact(T('biz.small.applies'), T(s.applies ? 'biz.yes' : 'biz.no')),
            fact(T('biz.office.folder'), T(`biz.reach.${s.reach || 'reachable'}`)),
        );

        if (s.held) c.appendChild(node('p', 'sys-said is-bad', `${T('biz.held.title')}. ${reason(s.held)}`));
        // Two different things wait, and each is said by itself: this
        // computer's actions for somebody else, and others' for this person.
        if (Number(s.waiting_for_others) > 0) c.appendChild(node('p', 'prefs-sub', plural(s.waiting_for_others, 'biz.small.others')));
        if (Number(s.waiting_for_me) > 0) c.appendChild(node('p', 'prefs-sub', plural(s.waiting_for_me, 'biz.small.forMe')));

        const rules = node('div', 'biz-sub');
        const list = node('ul', 'biz-list');

        rules.appendChild(node('h4', 'biz-sub-title', T('biz.small.rules')));
        for (const r of s.rules || []) list.appendChild(node('li', 'as-typed', r));
        rules.appendChild((s.rules || []).length ? list : node('p', 'sys-empty', T('biz.small.none')));
        c.append(
            rules,
            fact(T('biz.small.groups'), (s.groups_off || []).length ? s.groups_off.map(groupName).join(', ') : T('biz.small.none')),
            fact(T('biz.small.private'), T(s.private_only ? 'biz.yes' : 'biz.no')),
            fact(T('biz.small.audit'), T(s.audit ? 'biz.yes' : 'biz.no')),
        );
        body.append(c, node('p', 'sys-away', T('biz.away.window')));
    }

    /* ---------- drawing ---------- */

    function typing() {
        const a = document.activeElement;
        const body = el('biz-body');

        return !!(a && body && body.contains && body.contains(a) && /^(INPUT|TEXTAREA|SELECT)$/.test(a.tagName || ''));
    }

    function lead(o, screen) {
        if (screen === 'small') return small && small.state && small.state !== 'none' ? T('biz.lead.in', { office: small.office || '' }) : T('biz.lead.none');
        if (screen === 'none') return T('biz.lead.none');
        if (screen === 'waiting') return T('biz.lead.waiting', { office: o.office || '' });
        if (screen === 'removed' || screen === 'damaged') return T('biz.lead.other');

        return T('biz.lead.in', { office: o.office || '' });
    }

    /* ---------- the count on the rail ---------- */

    /*
     * The number beside "Business" (shell.js draws it, from the status
     * every page reads): the requests of others that wait for this
     * person's yes or no. Never this computer's own calls that wait for
     * somebody else: those need nothing from the person here.
     *
     * Counted again where the list is drawn (the rule of "Waiting for
     * you", window.pnCountWaiting): from the list itself when the page
     * has read it, from the status's own count while it has not.
     */
    function forMeNow() {
        if (!here()) return small ? Number(small.waiting_for_me) || 0 : 0;

        const o = (data && data.office) || {};

        if (o.state !== 'member' && o.state !== 'admin') return 0;

        const q = parts.requests;

        if (q && !q.failed && !q.why && Array.isArray(q.for_me)) return q.for_me.length;

        return Number(o.waiting_for_me) || 0;
    }

    function draw(force) {
        const body = el('biz-body');

        // Before anything that may leave the page as it is.
        if (window.pnCountOffice) window.pnCountOffice(forMeNow());

        if (!body) return;

        // Somebody is typing: what they see stays until they press something.
        if (!force && typing()) return;

        const o = (data && data.office) || null;
        const screen = screenOf(o, here());

        if ((!here() && !small) || (here() && !data)) {
            body.replaceChildren(node('p', unread ? 'sys-said is-bad' : 'sys-empty', T(unread ? 'biz.unread' : 'biz.loading')));

            return;
        }

        el('biz-lead').textContent = lead(o, screen);

        const kids = [];
        const into = { appendChild: (k) => kids.push(k), append: (...k) => kids.push(...k) };

        if (unread) kids.push(node('p', 'sys-said is-bad', T('biz.unread')));

        if (screen !== 'small' && screen !== 'none') {
            for (const b of banners(o)) {
                const box = node('div', 'biz-banner');

                box.dataset.kind = b.kind;

                box.setAttribute('role', b.kind === 'bad' ? 'alert' : 'status');
                box.dataset.banner = b.key;
                if (b.title) box.appendChild(node('strong', 'biz-banner-title', b.title));
                box.appendChild(node('p', 'biz-banner-text', b.text));
                kids.push(box);
            }
        }

        if (screen === 'small') drawSmall(into);
        else if (screen === 'none') drawNone(into);
        else if (screen === 'waiting') drawWaiting(into, o);
        else if (screen === 'removed' || screen === 'damaged') drawGone(into, o);
        else drawOffice(into, o);

        body.dataset.screen = screen;
        body.replaceChildren(...kids);

        if (ui.focus) {
            const f = el(ui.focus);

            ui.focus = '';
            if (f && f.focus) f.focus();
        }
    }

    /* ---------- when it is read ---------- */

    const visible = () => {
        const view = document.querySelector('.view-business');

        return !!view && !view.hidden && !document.hidden;
    };

    function shown() {
        load(false);

        // Once a minute while the page is looked at, as often as a seat
        // looks at the folder; never while it is not.
        if (!timer) timer = setInterval(() => { if (visible() && !busy) load(false); }, 60000);
    }

    window.pnBusiness = {
        shown,
        // For business_page_test.go.
        screenOf, banners, day, dayTime, size, refusal, reason, whoOf, notice, verdict, endedWords,
        acceptBody, goneOf, cutLine, sameOffice, endedHere, shownSummary, whatOf,
    };

    // What was said was said in the other language: it goes, the page stays.
    window.addEventListener('pn-language', () => {
        for (const k of Object.keys(said)) delete said[k];
        if (closeDialog) closeDialog();

        draw(true);
    });
    window.addEventListener('pn-decided', () => { if (visible()) load(false); });

    shown();
}());
