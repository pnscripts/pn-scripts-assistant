/*
 * Mail (interface 2.0, step 5). What the screen does and why is written in
 * server/mailscreen.go: this file is sent to every phone, that one is not.
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : document.documentElement.lang === 'bg');

    const section = document.querySelector('.view[data-view="mail"]');

    if (!section || !el('mail-list')) return;

    /* ---------- talking to the server ---------- */

    function refusal(status, body) {
        const refused = window.pnDesk && window.pnDesk.refused && window.pnDesk.refused(status, body);
        const elsewhere = body.desk === 'at the computer' || /at the computer/.test(body.error || '');
        const err = new Error(refused ? T('desk.notHere') : (elsewhere ? T('mail.atTheComputer') : (body.error || String(status))));
        err.status = status;
        err.why = body.why || '';

        return err;
    }

    async function read(path) {
        const res = await fetch(path, window.pnDesk ? window.pnDesk.read(path.split('?')[0]) : undefined);
        const body = await res.json().catch(() => ({}));

        if (!res.ok) throw refusal(res.status, body);

        return body.data !== undefined ? body.data : body;
    }

    async function post(path, body, raw) {
        const init = raw
            ? { method: 'POST', headers: { 'Content-Type': raw.type || 'application/octet-stream' }, body: raw }
            : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body || {}) };
        const res = await fetch(path, init);
        const out = await res.json().catch(() => ({}));

        if (!res.ok) throw refusal(res.status, out);

        return out.data !== undefined ? out.data : out;
    }

    function say(id, text, kind) {
        const p = el(id);
        if (!p) return;

        p.textContent = text || '';
        p.hidden = !text;

        if (kind) p.setAttribute('data-kind', kind);
        else p.removeAttribute('data-kind');
    }

    /* ---------- words ---------- */

    const two = (n) => String(n).padStart(2, '0');

    function at(iso) {
        const d = new Date(iso);

        return Number.isNaN(d.getTime()) || d.getFullYear() < 2000 ? null : d;
    }

    const clock = (d) => `${two(d.getHours())}:${two(d.getMinutes())}`;

    // 09:12 today, "yesterday", else the day and month.
    function when(iso) {
        const d = at(iso);
        if (!d) return '';

        const midnight = new Date();
        midnight.setHours(0, 0, 0, 0);

        if (d >= midnight) return clock(d);
        if (d >= new Date(midnight.getTime() - 864e5)) return T('mail.yesterday');

        return `${two(d.getDate())}.${two(d.getMonth() + 1)}`;
    }

    function nameOf(from) {
        const m = String(from || '').match(/^\s*"?([^"<]+?)"?\s*<[^>]+>\s*$/);

        return m ? m[1] : String(from || '').replace(/[<>]/g, '');
    }

    const plural = (n, key) => T(n === 1 ? `${key}1` : `${key}N`, { n });

    // Puts a request in the conversation and goes there.
    function askInChat(text) {
        const input = el('input');
        if (!input) return;

        document.querySelector('.nav-item[data-view="console"]')?.click();
        input.value = text;
        input.dispatchEvent(new Event('input', { bubbles: true }));
        input.focus();
    }

    /* ---------- state ---------- */

    const GROUPS = { reply: 'needs_reply', people: 'from_people', bulk: 'bulk', suspicious: 'suspicious' };

    let digest = null; // the digest's answer
    let drafts = null; // the drafts' answer
    let group = 'reply';
    let chosen = null; // the key of the message chosen
    let draftId = 0; // the draft shown
    let checking = 0;

    const list = (g) => (digest && digest.digest && digest.digest[GROUPS[g]]) || [];
    const waiting = () => (drafts && drafts.waiting) || [];
    const draftOf = (id) => waiting().find((d) => d.id === id) || null;

    function draftFor(item) {
        const d = digest && digest.drafted && digest.drafted[item.key];

        return d || null;
    }

    async function load() {
        say('mail-said', T('mail.reading'));

        const hours = el('mail-hours').value || '24';

        const [got, kept] = await Promise.allSettled([read(`/api/mail/digest?hours=${encodeURIComponent(hours)}`), read('/api/mail/drafts')]);

        if (kept.status === 'fulfilled') drafts = kept.value;
        if (got.status === 'fulfilled') digest = got.value;

        const failed = [got, kept].find((r) => r.status === 'rejected');
        say('mail-said', failed ? T('mail.failed', { why: failed.reason.message }) : '', failed ? 'bad' : '');

        draw();
    }

    async function loadDrafts() {
        try {
            drafts = await read('/api/mail/drafts');
        } catch (err) {
            say('mail-said', T('mail.failed', { why: err.message }), 'bad');
        }

        draw();
    }

    /* ---------- the list ---------- */

    function drawSummary() {
        const box = el('mail-summary');

        if (!digest || digest.none || !digest.digest) {
            box.hidden = true;
            return;
        }

        const d = digest.digest;
        const drafted = d.needs_reply.filter((it) => {
            const x = draftFor(it);
            return x && x.status !== 'sent';
        }).length;

        const parts = [];

        if (d.needs_reply.length) {
            let words = plural(d.needs_reply.length, 'mail.s.reply');

            if (drafted && drafted === d.needs_reply.length) words += ' ' + plural(drafted, 'mail.s.allDrafted');
            else if (drafted) words += ' ' + plural(drafted, 'mail.s.drafted');

            parts.push(words);
        }

        if (d.from_people.length) parts.push(plural(d.from_people.length, 'mail.s.people'));
        if (d.bulk.length) parts.push(plural(d.bulk.length, 'mail.s.bulk'));
        if (d.suspicious.length) parts.push(plural(d.suspicious.length, 'mail.s.suspicious'));

        el('mail-summary-label').textContent = T('mail.sumLabel', { period: T(`mail.p${digest.hours || 24}`) });
        el('mail-summary-text').textContent = d.total
            ? T('mail.sum', { all: plural(d.total, 'mail.s.total'), parts: parts.length > 1 ? parts.slice(0, -1).join(', ') + T('mail.and') + parts[parts.length - 1] : parts.join('') })
            : T('mail.nothing');
        box.hidden = false;
    }

    function stateWords(item) {
        const d = draftFor(item);
        if (!d) return null;

        return { waiting: 'mail.st.ready', failed: 'mail.st.failed', unconfirmed: 'mail.st.unsure', sending: 'mail.st.sending', sent: 'mail.st.sent' }[d.status] || null;
    }

    function row(item) {
        const li = document.createElement('li');

        const b = document.createElement('button');
        b.type = 'button';
        b.className = 'mail-row';

        const drafted = draftFor(item);
        if (chosen ? item.key === chosen : drafted && drafted.id === draftId && draftId) b.setAttribute('aria-current', 'true');

        const who = document.createElement('span');
        who.className = 'mail-who';
        who.textContent = nameOf(item.from);

        const what = document.createElement('span');
        what.className = 'mail-what';
        what.textContent = item.subject || T('mail.noSubject');

        const state = document.createElement('span');
        state.className = 'mail-state';

        const words = stateWords(item);
        if (words) {
            state.textContent = T(words);
            state.setAttribute('data-state', draftFor(item).status);
        } else if (!item.seen) {
            state.textContent = T('mail.unread');
            state.setAttribute('data-state', 'new');
        }

        const time = document.createElement('span');
        time.className = 'mail-when';
        time.textContent = when(item.when);

        b.append(who, what, state, time);
        b.addEventListener('click', () => {
            chosen = item.key;

            const d = draftFor(item);
            draftId = d && draftOf(d.id) ? d.id : 0;
            draw();
            el('mail-side').scrollIntoView?.({ block: 'nearest' });
        });

        li.append(b);

        return li;
    }

    function drawFilters() {
        const box = el('mail-filters');
        const ok = digest && !digest.none && digest.digest;

        box.hidden = !ok;

        if (!ok) return;

        for (const b of box.querySelectorAll('button')) {
            const g = b.getAttribute('data-group');
            b.textContent = T(`mail.f.${g}`, { n: list(g).length });
            b.setAttribute('aria-pressed', String(g === group));
        }
    }

    function suspectCard(item) {
        const card = document.createElement('div');
        card.className = 'mail-suspect';

        const head = document.createElement('div');
        head.className = 'mail-suspect-head';

        const label = document.createElement('span');
        label.className = 'mail-suspect-label';
        label.textContent = T('mail.suspect');

        const time = document.createElement('span');
        time.className = 'mail-when';
        time.textContent = when(item.when);

        head.append(label, time);

        const line = document.createElement('p');
        line.className = 'mail-suspect-line';

        const strong = document.createElement('strong');
        strong.textContent = `„${nameOf(item.from)}“`;

        line.append(strong, document.createTextNode(`, ${item.subject || T('mail.noSubject')}`));

        const why = document.createElement('p');
        why.className = 'mail-hint';

        const flags = (bg() ? item.flags_bg : item.flags) || [];
        const said = flags.length ? flags.join('; ') : '';
        why.textContent = (said ? said.charAt(0).toUpperCase() + said.slice(1) + '. ' : '') + T('mail.notOpened');

        const btns = document.createElement('div');
        btns.className = 'mail-btns';

        const out = document.createElement('p');
        out.className = 'mail-said';
        out.setAttribute('role', 'status');
        out.hidden = true;

        const headers = document.createElement('pre');
        headers.className = 'mail-headers';
        headers.hidden = true;

        if (digest.source === 'server') {
            const spam = document.createElement('button');
            spam.type = 'button';
            spam.className = 'mail-btn mail-btn-warn';
            spam.textContent = T('mail.toSpam');
            spam.addEventListener('click', async () => {
                spam.disabled = true;

                try {
                    const r = await post('/api/mail/junk', { ref: item.ref, key: item.key, from: item.from, subject: item.subject });
                    await load();
                    say('mail-said', T('mail.moved', { folder: r.folder }), 'ok');
                } catch (err) {
                    spam.disabled = false;
                    out.textContent = T('mail.failed', { why: err.message });
                    out.hidden = false;
                }
            });
            btns.append(spam);
        }

        const show = document.createElement('button');
        show.type = 'button';
        show.className = 'mail-btn';
        show.textContent = T('mail.headers');
        show.setAttribute('aria-expanded', 'false');
        show.addEventListener('click', async () => {
            if (!headers.hidden) {
                headers.hidden = true;
                show.textContent = T('mail.headers');
                show.setAttribute('aria-expanded', 'false');
                return;
            }

            show.disabled = true;

            try {
                const r = await read(`/api/mail/headers?ref=${encodeURIComponent(item.ref)}&key=${encodeURIComponent(item.key)}`);
                headers.textContent = r.headers;
                headers.hidden = false;
                out.hidden = true;
                show.textContent = T('mail.hideHeaders');
                show.setAttribute('aria-expanded', 'true');
            } catch (err) {
                out.textContent = T('mail.failed', { why: err.message });
                out.hidden = false;
            } finally {
                show.disabled = false;
            }
        });

        btns.append(show);
        card.append(head, line, why);

        if (digest.source !== 'server') {
            const local = document.createElement('p');
            local.className = 'mail-hint';
            local.textContent = T('mail.junkLocal');
            card.append(local);
        }

        card.append(btns, out, headers);

        return card;
    }

    function drawList() {
        const ul = el('mail-list');
        const empty = el('mail-empty');
        const suspects = el('mail-suspects');

        ul.replaceChildren();
        suspects.replaceChildren();

        el('mail-setup').hidden = !(digest && digest.none);

        if (!digest) {
            empty.hidden = true;
            return;
        }

        if (digest.none) {
            empty.textContent = T('mail.none');
            empty.hidden = false;
            return;
        }

        const items = group === 'suspicious' ? [] : list(group);

        for (const item of items) ul.append(row(item));

        empty.textContent = group === 'suspicious' && !list('suspicious').length ? T('mail.e.suspicious') : T(`mail.e.${group}`);
        empty.hidden = items.length > 0 || (group === 'suspicious' && list('suspicious').length > 0);

        // The suspicious ones: every one under its own filter, the newest
        // under the others with how many more there are.
        const all = list('suspicious');
        const shown = group === 'suspicious' ? all : all.slice(0, 1);

        for (const item of shown) suspects.append(suspectCard(item));

        if (group !== 'suspicious' && all.length > 1) {
            const more = document.createElement('button');
            more.type = 'button';
            more.className = 'mail-btn mail-btn-link';
            more.textContent = T('mail.moreSuspects', { n: all.length - 1 });
            more.addEventListener('click', () => choose('suspicious'));
            suspects.append(more);
        }
    }

    function choose(g) {
        group = g;
        draw();
    }

    /* ---------- the draft ---------- */

    function button(text, cls, act) {
        const b = document.createElement('button');
        b.type = 'button';
        b.className = `mail-btn ${cls || ''}`.trim();
        b.textContent = text;

        if (act) b.addEventListener('click', act);

        return b;
    }

    // Does its work only on a second press within four seconds.
    function twoStep(b, armed, act) {
        let plain = '';

        b.addEventListener('click', async () => {
            if (!b.classList.contains('is-armed')) {
                plain = b.textContent;
                b.classList.add('is-armed');
                b.textContent = armed();
                setTimeout(() => {
                    if (!b.disabled && b.classList.contains('is-armed')) {
                        b.classList.remove('is-armed');
                        b.textContent = plain;
                    }
                }, 4000);
                return;
            }

            b.disabled = true;

            try {
                await act();
            } finally {
                b.disabled = false;
                b.classList.remove('is-armed');
                b.textContent = plain;
            }
        });
    }

    function checkLine(line) {
        const div = document.createElement('div');
        div.className = 'mail-check-line' + (line.ok ? '' : ' is-warn');

        const mark = document.createElement('span');
        mark.className = 'mail-check-mark';
        mark.setAttribute('aria-hidden', 'true');
        mark.textContent = line.ok ? '✓' : '!';

        const words = document.createElement('span');
        const found = (line.found || []).map((f) => `„${f}“`).join(', ');
        const names = (line.found || []).join(', ');

        if (line.key === 'attachment') {
            words.textContent = line.ok ? T('mail.c.attached', { names }) : T('mail.c.missing', { word: String((line.found || [''])[0]).toLowerCase() });
        } else if (line.ok) {
            words.textContent = T(`mail.c.${line.key}`);
        } else {
            words.textContent = T(`mail.c.${line.key}.no`, { found }) + (line.hint ? ' ' + T('mail.c.hint', { hint: line.hint }) : '');
        }

        div.append(mark, words);

        return div;
    }

    // Whether the words in the box are the draft's as it is kept.
    function asKept(d) {
        return !el('mail-body') || el('mail-to').value === (d.to || '') && el('mail-subject').value === (d.subject || '') && el('mail-body').value === (d.body || '');
    }

    function drawCheck(box, actions, d, check) {
        box.replaceChildren(...check.lines.map(checkLine));

        actions.replaceChildren();

        const canSend = !!(drafts && drafts.can_send);
        const send = button(T(check.missing_file ? 'mail.sendWithout' : 'mail.send'), check.missing_file ? 'mail-btn-main' : 'mail-btn-fill');
        const attach = button(T('mail.attach'), check.missing_file ? 'mail-btn-fill' : 'mail-btn-main', () => el('mail-file').click());
        const discard = button(T('mail.discard'), 'mail-btn-link');

        // Asked of the office already, for these words: there is nothing to
        // press until they answer or the words change.
        const waits = window.pnOffice && asKept(d) ? window.pnOffice.line(d) : '';

        send.disabled = !canSend || check.blocking || !!waits;
        send.setAttribute('data-act', 'send');
        attach.setAttribute('data-act', 'attach');
        discard.setAttribute('data-act', 'discard');

        // It may have gone already: said on the button, once more.
        const again = d.status === 'unconfirmed';

        twoStep(send, () => T(again ? 'mail.sendAgain' : 'mail.sendSure'), async () => {
            try {
                await saveShown();
                const done = await post(`/api/mail/send/${d.id}${again ? '?again=yes' : ''}`);

                // The office wants somebody else's yes: nothing is sent yet.
                if (done && done.waits) {
                    const said = window.pnOffice.sent(done.waits);
                    await load();
                    say('mail-said', said, 'ok');
                    return;
                }

                say('mail-draft-said', T('mail.sent', { to: d.to }), 'ok');
                draftId = 0;
                await load();
                say('mail-said', T('mail.sent', { to: d.to }), 'ok');
            } catch (err) {
                // Drawn again: it may now be one nobody confirmed.
                await load().catch(() => {});
                const now = ((drafts && drafts.waiting) || []).find((x) => x.id === d.id);
                say('mail-draft-said', now && now.status === 'unconfirmed' ? T('mail.unsure') : T('mail.failed', { why: err.message }), 'bad');
            }
        });

        twoStep(discard, () => T('mail.discardSure'), async () => {
            try {
                await post(`/api/mail/drafts/${d.id}/discard`);
                draftId = 0;
                await load();
            } catch (err) {
                say('mail-draft-said', T('mail.failed', { why: err.message }), 'bad');
            }
        });

        if (check.missing_file) actions.append(attach, send, discard);
        else actions.append(send, attach, discard);

        if (check.fixed) {
            actions.append(button(T('mail.useFixed'), 'mail-btn-link', () => {
                el('mail-body').value = check.fixed;
                recheck();
            }));
        }

        if (check.blocking) say('mail-draft-said', T('mail.blocking'), 'bad');
        else if (waits) say('mail-draft-said', waits, 'ok');
        else if (d.office) say('mail-draft-said', '', 'ok');
    }

    let shown = null; // { d, to, subject, body } as drawn

    async function saveShown() {
        if (!shown) return;

        const to = el('mail-to').value;
        const subject = el('mail-subject').value;
        const body = el('mail-body').value;
        const d = shown.d;

        if (to === d.to && subject === d.subject && body === d.body) return;

        const saved = await post(`/api/mail/drafts/${d.id}`, { to, subject, body });
        Object.assign(d, saved);
    }

    // The last look again, on the words as they stand in the box.
    function recheck() {
        if (!shown) return;

        const n = ++checking;
        const d = shown.d;

        setTimeout(async () => {
            if (n !== checking || !shown || shown.d !== d) return;

            try {
                const check = await post('/api/mail/check', {
                    body: el('mail-body').value, subject: el('mail-subject').value, files: (d.files || []).map((f) => f.name),
                });

                if (n === checking && shown && shown.d === d) drawCheck(el('mail-check'), el('mail-actions'), d, check);
            } catch {
                // The last check drawn stays; Send checks again on the server.
            }
        }, 500);
    }

    function field(id, labelKey, value) {
        const label = document.createElement('label');
        label.className = 'mail-field';

        const span = document.createElement('span');
        span.textContent = T(labelKey);

        const input = document.createElement('input');
        input.type = 'text';
        input.id = id;
        input.value = value || '';
        input.setAttribute('autocomplete', 'off');
        input.addEventListener('input', recheck);

        label.append(span, input);

        return label;
    }

    function size(n) {
        if (n >= 1 << 20) return T('mail.mb', { n: (n / (1 << 20)).toFixed(1).replace('.', bg() ? ',' : '.') });

        return T('mail.kb', { n: Math.max(1, Math.round(n / 1024)) });
    }

    function drawDraft(d) {
        const box = el('mail-draft');
        box.replaceChildren();
        shown = null;

        if (!d) return;

        shown = { d };

        const title = document.createElement('p');
        title.className = 'mail-draft-subject';
        title.textContent = d.subject || T('mail.noSubject');

        const to = document.createElement('p');
        to.className = 'mail-hint';
        to.textContent = T('mail.toWho', { who: d.to });

        box.append(title, to);

        if (d.warning) {
            const warn = document.createElement('p');
            warn.className = 'mail-warn';
            warn.textContent = bg() ? T('mail.warningPlain') : T('mail.warning', { what: d.warning });
            box.append(warn);
        }

        const unsure = d.status === 'unconfirmed';

        if (unsure || d.status === 'failed' && d.note) {
            const failed = document.createElement('p');
            failed.className = 'mail-warn';
            // The second line is a later try that surely did not go.
            const last = unsure ? (d.note || '').split('\n')[1] : d.note;
            failed.textContent = (unsure ? T('mail.unsure') + ' ' : '') + (last ? T('mail.failedNote', { why: last }) : '');
            box.append(failed);

            if (unsure) {
                box.append(button(T('mail.notArrived'), 'mail-btn-link', async () => {
                    await post(`/api/mail/drafts/${d.id}/notarrived`).catch(() => {});
                    await load();
                }));
            }
        }

        const bodyLabel = document.createElement('label');
        bodyLabel.className = 'sr-only';
        bodyLabel.setAttribute('for', 'mail-body');
        bodyLabel.textContent = T('mail.body');

        const body = document.createElement('textarea');
        body.id = 'mail-body';
        body.className = 'mail-text';
        body.rows = 9;
        body.value = d.body || '';
        body.addEventListener('input', recheck);

        const more = document.createElement('details');
        more.className = 'mail-details';

        const summary = document.createElement('summary');
        summary.textContent = T('mail.addressSubject');

        more.append(summary, field('mail-to', 'mail.to', d.to), field('mail-subject', 'mail.subject', d.subject));

        box.append(bodyLabel, body, more);

        if ((d.files || []).length) {
            const files = document.createElement('ul');
            files.className = 'mail-files';

            for (const f of d.files) {
                const li = document.createElement('li');

                const name = document.createElement('span');
                name.className = 'mail-file-name';
                name.textContent = `${f.name} · ${size(f.size)}`;

                const off = button('×', 'mail-file-off', async () => {
                    try {
                        await saveShown();
                        await post(`/api/mail/drafts/${d.id}/files/${f.id}/remove`);
                        await loadDrafts();
                    } catch (err) {
                        say('mail-draft-said', T('mail.failed', { why: err.message }), 'bad');
                    }
                });
                off.setAttribute('aria-label', T('mail.removeFile', { name: f.name }));

                li.append(name, off);
                files.append(li);
            }

            box.append(files);
        }

        const label = document.createElement('h4');
        label.className = 'mail-label';
        label.textContent = T('mail.lastCheck');

        const check = document.createElement('div');
        check.className = 'mail-check';
        check.id = 'mail-check';

        const actions = document.createElement('div');
        actions.className = 'mail-btns mail-actions';
        actions.id = 'mail-actions';

        const said = document.createElement('p');
        said.className = 'mail-said';
        said.id = 'mail-draft-said';
        said.setAttribute('role', 'status');
        said.setAttribute('aria-live', 'polite');
        said.hidden = true;

        box.append(label, check, actions, said);

        drawCheck(check, actions, d, d.check || { lines: [], missing_file: false, blocking: false });
    }

    function drawSide() {
        const all = waiting();
        const nodraft = el('mail-nodraft');

        let d = draftOf(draftId);
        let item = null;
        let its = '';

        if (chosen && digest && digest.digest) {
            for (const g of Object.keys(GROUPS)) {
                const found = list(g).find((it) => it.key === chosen);
                if (found && !item) {
                    item = found;
                    its = g;
                }
            }
        }

        // A message chosen without a draft: say so, and offer one.
        if (!d && item) {
            const x = draftFor(item);
            d = x ? draftOf(x.id) : null;
        }

        if (!d && !item) d = all[0] || null;

        draftId = d ? d.id : 0;

        // Words being changed in the box stay through a redraw of the same
        // draft (a refresh, the language, a file added).
        const typed = shown && d && shown.d.id === d.id && el('mail-body')
            ? { to: el('mail-to').value, subject: el('mail-subject').value, body: el('mail-body').value } : null;

        el('mail-draft-label').hidden = !d;
        drawDraft(d);

        if (typed && (typed.to !== d.to || typed.subject !== d.subject || typed.body !== d.body)) {
            el('mail-to').value = typed.to;
            el('mail-subject').value = typed.subject;
            el('mail-body').value = typed.body;
            recheck();
        }

        nodraft.replaceChildren();
        nodraft.hidden = !!d;

        if (!d) {
            const x = item && draftFor(item);

            nodraft.textContent = item ? T(x && x.status === 'sent' ? 'mail.wasAnswered' : 'mail.noDraftFor', { who: nameOf(item.from) }) : T('mail.noDrafts');

            if (item && !(x && x.status === 'sent') && (its === 'reply' || its === 'people')) {
                const ask = button(T('mail.draftIt'), 'mail-btn-main', () => askInChat(T('mail.draftAsk', { ref: item.ref, who: nameOf(item.from) })));
                nodraft.append(document.createElement('br'), ask);
            }
        }

        el('mail-nosend').hidden = !drafts || drafts.can_send || all.length === 0;

        const others = all.filter((x) => x.id !== draftId);
        const ul = el('mail-others');
        ul.replaceChildren();

        for (const o of others) {
            const li = document.createElement('li');
            li.append(button(`${o.to} · ${o.subject || T('mail.noSubject')}`, 'mail-other', () => {
                draftId = o.id;
                chosen = null;
                draw();
            }));
            ul.append(li);
        }

        el('mail-others-label').hidden = others.length === 0;
    }

    function drawDone() {
        const ul = el('mail-done');
        ul.replaceChildren();

        const done = (drafts && drafts.done) || [];

        for (const d of done.slice(0, 30)) {
            const li = document.createElement('li');
            li.textContent = `${T(d.status === 'sent' ? 'mail.wasSent' : 'mail.wasDiscarded')} · ${when(d.sent_at || d.updated_at)} · ${d.to} · ${d.subject}`;
            ul.append(li);
        }

        el('mail-done-label').hidden = done.length === 0;
    }

    function drawCount() {
        const count = el('nav-mail');
        if (!count || !drafts) return;

        const n = waiting().length;
        count.textContent = String(n);
        count.hidden = n === 0;
        // The same count in words on the phone's menu (phone.js).
        // Kept as well: this script reads the drafts as it loads, which
        // can be answered before phone.js has run.
        window.pnMailDrafts = n;
        if (window.pnCount) window.pnCount('mail', n);
    }

    function draw() {
        const checked = digest && at(digest.checked_at);
        el('mail-checked').textContent = checked ? T('mail.checked', { at: clock(checked) }) : '';

        el('mail-source').textContent = digest && digest.digest
            ? T('mail.counts', { total: digest.digest.total, unseen: digest.digest.unseen, source: T(digest.source === 'server' ? 'mail.fromServer' : 'mail.fromLocal') })
            : '';

        if (drafts) el('mail-morning').checked = !!drafts.morning;

        drawSummary();
        drawFilters();
        drawSide(); // first: it decides which draft is shown, which the list marks
        drawList();
        drawDone();
        drawCount();
    }

    /* ---------- presses ---------- */

    for (const b of el('mail-filters').querySelectorAll('button')) {
        b.addEventListener('click', () => choose(b.getAttribute('data-group')));
    }

    el('mail-refresh').addEventListener('click', () => load());
    el('mail-hours').addEventListener('change', () => load());

    el('mail-morning').addEventListener('change', async (e) => {
        const box = e.target;
        box.disabled = true;

        try {
            const res = await post('/api/settings/mail-morning', { on: box.checked, lang: bg() ? 'bg' : 'en' });
            box.checked = !!res.morning;
            say('mail-said', T(box.checked ? 'mail.morningOn' : 'mail.morningOff'));
        } catch (err) {
            box.checked = !box.checked;
            say('mail-said', err.why === 'onAtTheComputer' ? T('mail.morningAtComputer') : T('mail.failed', { why: err.message }), 'bad');
        } finally {
            box.disabled = false;
        }
    });

    el('mail-file').addEventListener('change', async () => {
        const input = el('mail-file');
        const files = Array.from(input.files || []);
        const d = shown && shown.d;

        input.value = '';

        if (!d || !files.length) return;

        say('mail-draft-said', T('mail.attaching'));

        try {
            await saveShown();

            for (const f of files) {
                await post(`/api/mail/drafts/${d.id}/files?name=${encodeURIComponent(f.name)}`, null, f);
            }

            await loadDrafts();
            say('mail-draft-said', plural(files.length, 'mail.attached'), 'ok');
        } catch (err) {
            await loadDrafts();
            say('mail-draft-said', T('mail.failed', { why: err.message }), 'bad');
        }
    });

    /* ---------- when it is read ---------- */

    for (const item of document.querySelectorAll('.nav-item[data-view="mail"]')) {
        item.addEventListener('click', () => load());
    }

    window.addEventListener('pn-language', () => {
        if (digest || drafts) draw();
    });

    // The count of drafts waiting is worth seeing from anywhere.
    loadDrafts();

    // For the tests in node.
    window.pnMail = { load, draw, choose, get digest() { return digest; } };
}());
