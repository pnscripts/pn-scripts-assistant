/*
 * Automatic tasks (interface 2.0, step 7; server/routines.go,
 * brain/routines.go): every routine with when it comes round, what it does
 * in plain words, when it runs next and its switch; a new one in a
 * person's own words or from a ready template; and the latest runs: done
 * with its result, waiting for its person with Approve and See (the
 * approvals' own route), caught up after the computer was off with why.
 *
 * Only what the server says is shown. Making, changing and switching a
 * routine is the window's: a paired device reads the list and answers what
 * waits, and is told the rest is done at the computer. Drawn with
 * textContent only. It reads when shown, after each press and when a card
 * is answered; while a run is under way and the screen is in front it
 * reads again every ten seconds, and never otherwise.
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : document.documentElement.lang === 'bg');

    const section = document.querySelector('.view[data-view="routines"]');

    if (!section) return;

    /* ---------- talking to the server ---------- */

    function refusal(status, body) {
        const refused = window.pnDesk && window.pnDesk.refused && window.pnDesk.refused(status, body);
        const elsewhere = body.desk === 'at the computer' || /at the computer/.test(body.error || '');
        let text = body.error || String(status);

        if (refused) text = T('desk.notHere');
        else if (elsewhere || status === 403) text = T('rt.atTheComputer');
        else if (body.why && T('rt.err.' + body.why) !== 'rt.err.' + body.why) text = T('rt.err.' + body.why);

        const err = new Error(text);
        err.status = status;

        return err;
    }

    async function read(path) {
        const res = await fetch(path, window.pnDesk ? window.pnDesk.read(path) : undefined);
        const body = await res.json().catch(() => ({}));

        if (!res.ok) throw refusal(res.status, body);

        return body;
    }

    async function post(path, body) {
        const res = await fetch(path, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body || {}),
        });
        const out = await res.json().catch(() => ({}));

        if (!res.ok) throw refusal(res.status, out);

        return out;
    }

    /* ---------- words ---------- */

    const two = (n) => String(n).padStart(2, '0');
    const lang = () => (bg() ? 'bg' : 'en');

    function at(iso) {
        if (!iso || iso.startsWith('0001-')) return null;

        const d = new Date(iso);

        return Number.isNaN(d.getTime()) ? null : d;
    }

    const clock = (d) => `${two(d.getHours())}:${two(d.getMinutes())}`;
    const dayMonth = (d) => `${two(d.getDate())}.${two(d.getMonth() + 1)}`;

    const SHORT = {
        en: ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'],
        bg: ['нд', 'пн', 'вт', 'ср', 'чт', 'пт', 'сб'],
    };

    function startOfDay(d) {
        return new Date(d.getFullYear(), d.getMonth(), d.getDate());
    }

    // "today 08:00", "tomorrow 08:00", "Fri 11.12, 16:00".
    function when(d, now) {
        const days = Math.round((startOfDay(d) - startOfDay(now)) / 864e5);

        if (days === 0) return T('rt.todayAt', { time: clock(d) });
        if (days === 1) return T('rt.tomorrowAt', { time: clock(d) });
        if (days === -1) return T('rt.yesterdayAt', { time: clock(d) });

        return `${SHORT[lang()][d.getDay()]} ${dayMonth(d)}, ${clock(d)}`;
    }

    // The day of a run, said first: "Today", "Yesterday", "Fri 04.12".
    function dayOf(d, now) {
        const days = Math.round((startOfDay(d) - startOfDay(now)) / 864e5);

        if (days === 0) return T('rt.today');
        if (days === -1) return T('rt.yesterday');

        const short = SHORT[lang()][d.getDay()];

        return `${short.charAt(0).toUpperCase()}${short.slice(1)} ${dayMonth(d)}`;
    }

    // "every day · 08:00", "every Friday · 16:00", "Mon, Thu · 09:30".
    function scheduleOf(s) {
        const time = s.at || '';

        switch (s.repeat) {
        case 'daily':
            return T('rt.s.daily', { time });
        case 'weekly': {
            const days = s.days || [];

            if (days.length === 1) return T(`rt.s.weekly${days[0]}`, { time });
            if (days.length === 7) return T('rt.s.daily', { time });

            return `${days.map((d) => SHORT[lang()][d]).join(', ')} · ${time}`;
        }
        case 'monthly':
            return T('rt.s.monthly', { day: s.day, time });
        case 'hours':
            return s.every === 1 ? T('rt.s.hourly', { time }) : T('rt.s.hours', { n: s.every, time });
        default:
            return time;
        }
    }

    const STATE = {
        done: 'rt.st.done',
        waiting: 'rt.st.waiting',
        running: 'rt.st.running',
        failed: 'rt.st.failed',
        skipped: 'rt.st.skipped',
        stopped: 'rt.st.stopped',
    };

    const LATE = {
        off: 'rt.late.off',
        closed: 'rt.late.closed',
        asleep: 'rt.late.asleep',
        busy: 'rt.late.busy',
        quiet: 'rt.late.quiet',
        asked: 'rt.late.asked',
    };

    const resultOf = (run) => (bg() ? run.result_bg || run.result : run.result || run.result_bg) || '';

    // What a waiting run asks for: its one card, or how many.
    function wantsOf(run) {
        const cards = run.waiting || [];

        if (cards.length === 1) return (bg() && cards[0].summary_bg) || cards[0].summary || cards[0].tool;
        if (cards.length > 1) return T('rt.wantsMany', { n: cards.length });

        return T('rt.wantsSomething');
    }

    // The line under a run: when, and what came of it or why it was late.
    function runLine(run, now) {
        const due = at(run.due);
        const started = at(run.started);

        if (run.late && started && due) {
            return T('rt.caughtUp', { day: dayOf(started, now), time: clock(started), why: T(LATE[run.late] || 'rt.late.busy', { time: clock(due) }) });
        }

        const head = due ? `${dayOf(due, now)} ${clock(due)}` : '';

        if (run.state === 'waiting') return `${head} · ${(run.waiting || []).length ? wantsOf(run) : (resultOf(run) || wantsOf(run))}`;
        if (run.state === 'running') return `${head} · ${T('rt.runningNow')}`;

        // The first part of what came of it; the whole behind Open the result.
        const result = resultOf(run).split(/[;\n]/)[0].trim();

        return result ? `${head} · ${result}` : head;
    }

    /* ---------- what is shown ---------- */

    let last = null;
    let busy = false;
    let editing = null; // the routine being changed, or null for a new one
    let template = null; // the template a new one is made from
    const open = new Set(); // runs whose result or cards are shown

    function say(text, kind, where) {
        const p = el(where || 'rt-said');

        p.textContent = text || '';
        p.hidden = !text;

        if (kind) p.dataset.kind = kind;
        else delete p.dataset.kind;
    }

    function button(label, cls, onclick) {
        const b = document.createElement('button');
        b.type = 'button';
        b.className = 'day-btn' + (cls ? ' ' + cls : '');
        b.textContent = label;
        b.addEventListener('click', onclick);

        return b;
    }

    function span(cls, text) {
        const s = document.createElement('span');
        s.className = cls;
        s.textContent = text;

        return s;
    }

    async function act(work, where) {
        if (busy) return;

        busy = true;

        try {
            await work();
            await load();
        } catch (err) {
            say(err.message || String(err), 'bad', where);
        } finally {
            busy = false;
        }
    }

    const here = () => !last || last.here !== false;

    /* ---------- the routines ---------- */

    function nextLine(r, now) {
        if (!r.on) return T('rt.off');
        if (r.running) return T('rt.runningNow');

        const next = at(r.next);

        if (!next) return '';

        return T(r.quiet ? 'rt.nextQuiet' : 'rt.next', { when: when(next, now) });
    }

    // The phone's line: the last run, then the next.
    function phoneLine(r, now) {
        const parts = [];
        const run = r.last;
        const due = run ? at(run.due) : null;

        if (run && due && r.on && run.state !== 'skipped') {
            parts.push(`${when(due, now)} ${T(run.late && run.state === 'done' ? 'rt.st.caughtUp' : (STATE[run.state] || 'rt.st.done'))}`);
        }

        if (!r.on) parts.push(T('rt.off'));
        else if (r.running) parts.push(T('rt.runningNow'));
        else if (at(r.next)) parts.push(T(r.quiet ? 'rt.nextQuietShort' : 'rt.nextShort', { when: when(at(r.next), now) }));

        return parts.join(' · ');
    }

    function row(r, now) {
        const li = document.createElement('li');
        li.className = 'rt-row' + (r.on ? '' : ' is-off');

        const name = span('rt-name', r.title);
        const sched = span('rt-sched', scheduleOf(r.schedule));

        const sw = document.createElement('button');
        sw.type = 'button';
        sw.className = 'day-switch rt-switch';
        sw.setAttribute('aria-pressed', String(!!r.on));
        sw.setAttribute('aria-label', `${T(r.on ? 'rt.switchOff' : 'rt.switchOn')}: ${r.title}`);
        sw.appendChild(document.createElement('span'));
        sw.disabled = !here();
        sw.addEventListener('click', () => act(async () => {
            await post(`/api/routines/${r.id}/on`, { on: !r.on });
            say(T(r.on ? 'rt.switchedOff' : 'rt.switchedOn', { name: r.title }), 'ok');
        }));

        const what = span('rt-what', bg() ? r.what_bg || r.what : r.what || r.what_bg);
        const next = span('rt-next', nextLine(r, now));
        const phone = span('rt-phone-line', phoneLine(r, now));

        li.append(name, sched, sw, what, next);

        if (here()) {
            const change = button(T('rt.change'), 'day-btn-link rt-change', () => openForm(r, null));
            change.setAttribute('aria-label', `${T('rt.change')}: ${r.title}`);
            li.appendChild(change);
        } else {
            li.appendChild(span('rt-change-none', ''));
        }

        li.appendChild(phone);

        return li;
    }

    function drawList(v, now) {
        const list = v.routines || [];
        const on = list.filter((r) => r.on).length;

        el('rt-list').replaceChildren(...list.map((r) => row(r, now)));
        el('rt-empty').hidden = list.length > 0;
        el('rt-count').textContent = T('rt.count', { n: on });
        el('rt-count').hidden = list.length === 0;

        // The templates not set up yet; all of them when every one is.
        const used = new Set(list.map((r) => r.template).filter(Boolean));
        const ready = (v.templates || []).filter((t) => !used.has(t.id));
        const free = ready.filter((t) => !t.pro);
        const withPro = ready.filter((t) => t.pro);

        el('rt-templates').replaceChildren(...free.map((t) => {
            const b = button(bg() ? t.title_bg : t.title, 'rt-template', () => openForm(null, t));
            b.disabled = !here();

            return b;
        }));
        el('rt-templates-box').hidden = free.length === 0;

        // The templates of Pro: set up like the others while Pro is active;
        // without it a press shows the Pro card under Settings (the server
        // refuses them anyway: brain.AddRoutine).
        el('rt-pro-templates').replaceChildren(...withPro.map((t) => {
            const b = button(bg() ? t.title_bg : t.title, 'rt-template rt-template-pro', () => {
                if (v.pro) openForm(null, t);
                else if (window.pnPro) window.pnPro.show();
            });
            b.appendChild(span('rt-pro-badge', 'Pro')); // a name: the same in both languages
            b.disabled = !here();

            return b;
        }));
        el('rt-pro-box').hidden = withPro.length === 0;
        el('rt-pro-note').hidden = !!v.pro;

        const full = list.length >= (v.most || 20);
        el('rt-new').disabled = !here() || full;
        el('rt-full').hidden = !full;
        el('rt-away').hidden = here();
    }

    /* ---------- the runs ---------- */

    function decideAll(run) {
        // A refusal stops at that card and is said (act); the ones before
        // it stay answered.
        return act(async () => {
            let sent = '';
            let amiss = '';

            for (const card of run.waiting || []) {
                // Its yes is given already; the office's is awaited.
                if (window.pnOffice && window.pnOffice.waiting(card)) {
                    sent = sent || window.pnOffice.line(card);

                    continue;
                }

                const answer = await post(`/api/approvals/${card.id}/approve`);

                amiss = amiss || window.pnAfterYes(answer);
                if (window.pnOffice) sent = sent || window.pnOffice.sent(answer && answer.invocation);
            }

            window.dispatchEvent(new Event('pn-decided'));
            say(amiss || sent || T('rt.approved'), amiss ? 'bad' : sent ? '' : 'ok');
        });
    }

    function cardsOf(run) {
        const ul = document.createElement('ul');
        ul.className = 'rt-cards';

        for (const card of run.waiting || []) {
            const li = document.createElement('li');
            li.className = 'rt-card';
            li.appendChild(span('rt-card-text', (bg() && card.summary_bg) || card.summary || card.tool));

            if (card.taken_back === 'yes' || card.taken_back === 'no') {
                li.appendChild(span('day-ask-back ' + (card.taken_back === 'yes' ? 'can' : 'cannot'), T(card.taken_back === 'yes' ? 'cc.canUndo' : 'cc.cannotUndo')));
            }

            // Waits for the office after its person's yes (2.0.0).
            const atOffice = window.pnOffice ? window.pnOffice.line(card) : '';
            if (atOffice) li.appendChild(span('day-hint', atOffice));

            ul.appendChild(li);
        }

        return ul;
    }

    function runCard(run, now) {
        const li = document.createElement('li');
        const waiting = run.state === 'waiting';
        const caught = run.late && run.state === 'done';
        li.className = 'rt-run rt-run-' + run.state + (caught ? ' is-caught' : '');

        const head = document.createElement('div');
        head.className = 'rt-run-head';
        head.append(span('rt-run-name', run.title), span('rt-run-state', '● ' + T(caught ? 'rt.st.caughtUp' : (STATE[run.state] || 'rt.st.done'))));

        li.append(head, span('rt-run-line', runLine(run, now)));

        const result = resultOf(run);

        if (waiting) {
            const cards = run.waiting || [];
            const elsewhere = cards.some((c) => c.at_the_computer_only);

            if (open.has(run.id)) li.appendChild(cardsOf(run));

            if (elsewhere || (!cards.length && !resultOf(run))) {
                li.appendChild(span('day-hint', T(cards.length ? 'rt.atTheComputerCard' : 'rt.inConversation')));
            }

            const btns = document.createElement('div');
            btns.className = 'rt-run-btns';

            // Approve answers every card of the run, so it is offered once
            // they can be read: one is said in the line, more after See.
            if (cards.length && !elsewhere && (cards.length === 1 || open.has(run.id))) {
                btns.appendChild(button(T(cards.length === 1 ? 'rt.approve' : 'rt.approveAll'), 'day-btn-fill', () => decideAll(run)));
            }

            if (cards.length) {
                const see = button(T(open.has(run.id) ? 'rt.hide' : 'rt.see'), 'rt-see', () => { toggle(run.id); });
                see.setAttribute('aria-expanded', String(open.has(run.id)));
                btns.appendChild(see);
            }

            if (btns.children.length) li.appendChild(btns);
        } else if (result && (run.state === 'done' || caught)) {
            if (open.has(run.id)) li.appendChild(span('rt-run-result', result));

            const see = button(T(open.has(run.id) ? 'rt.hideResult' : 'rt.openResult'), 'day-btn-link rt-open', () => { toggle(run.id); });
            see.setAttribute('aria-expanded', String(open.has(run.id)));
            li.appendChild(see);
        }

        return li;
    }

    function toggle(id) {
        if (open.has(id)) open.delete(id);
        else open.add(id);

        draw();
    }

    function drawRuns(v, now) {
        const runs = v.runs || [];
        const waiting = runs.filter((r) => r.state === 'waiting');

        el('rt-runs').replaceChildren(...runs.map((r) => runCard(r, now)));
        el('rt-runs-empty').hidden = runs.length > 0;

        // On a phone the runs that wait come first, above the list.
        el('rt-waiting').replaceChildren(...waiting.map((r) => runCard(r, now)));
        el('rt-waiting').hidden = waiting.length === 0;
    }

    function draw() {
        if (!last) return;

        const now = at(last.now) || new Date();

        drawList(last, now);
        drawRuns(last, now);

        el('rt-problem').hidden = !last.problem;
        el('rt-problem').textContent = last.problem ? (bg() ? T('rt.problem') : `${T('rt.problem')} ${last.problem}`) : '';
    }

    /* ---------- reading, and again while something runs ---------- */

    let again = null;

    function underWay(v) {
        return (v.routines || []).some((r) => r.running) || (v.runs || []).some((r) => r.state === 'running');
    }

    // quiet: a read for the count alone (phone.js), whose failure is not
    // said on a screen nobody opened.
    async function load(quiet) {
        try {
            last = await read('/api/routines');
            draw();

            // The runs waiting for their person, for the phone's menu.
            if (window.pnCount) window.pnCount('routines', (last.runs || []).filter((r) => r.state === 'waiting').length);
        } catch (err) {
            if (quiet !== true) say(err.message || String(err), 'bad');
        }

        clearTimeout(again);
        again = null;

        if (last && underWay(last) && !section.hidden && !document.hidden) {
            again = setTimeout(() => { if (!section.hidden) load(); }, 10000);
        }
    }

    /* ---------- a new routine, or a change ---------- */

    const DAYS_ORDER = [1, 2, 3, 4, 5, 6, 0];

    function drawDays(chosen) {
        el('rt-f-days').replaceChildren(...DAYS_ORDER.map((d) => {
            const b = document.createElement('button');
            b.type = 'button';
            b.className = 'rt-day';
            b.dataset.day = String(d);
            b.textContent = SHORT[lang()][d];
            b.setAttribute('aria-pressed', String(chosen.includes(d)));
            b.addEventListener('click', () => b.setAttribute('aria-pressed', String(b.getAttribute('aria-pressed') !== 'true')));

            return b;
        }));
    }

    function showRepeat() {
        const repeat = el('rt-f-repeat').value;

        el('rt-f-days-box').hidden = repeat !== 'weekly';
        el('rt-f-day-box').hidden = repeat !== 'monthly';
        el('rt-f-every-box').hidden = repeat !== 'hours';
        el('rt-f-at-label').textContent = T(repeat === 'hours' ? 'rt.f.from' : 'rt.f.at');
    }

    function openForm(r, t) {
        const form = el('rt-form');

        editing = r;
        template = t;

        const kind = r ? r.kind : (t ? t.kind : 'ask');
        const s = r ? r.schedule : (t ? t.schedule : { repeat: 'daily', at: '08:00' });
        const title = r ? r.title : (t ? (bg() ? t.title_bg : t.title) : '');
        const words = r ? (r.instruction || '') : (t ? (bg() ? t.instruction_bg : t.instruction) || '' : '');
        const about = r ? (bg() ? r.what_bg : r.what) : (t ? (bg() ? t.what_bg : t.what) : '');

        el('rt-form-title').textContent = T(r ? 'rt.f.changeTitle' : 'rt.f.newTitle');
        el('rt-f-title').value = title;
        el('rt-f-words').value = words;
        el('rt-f-words-box').hidden = kind !== 'ask';
        el('rt-f-about').textContent = kind === 'ask' ? '' : about;
        el('rt-f-about').hidden = kind === 'ask';
        el('rt-f-repeat').value = s.repeat || 'daily';
        el('rt-f-at').value = s.at || '08:00';
        el('rt-f-day').value = String(s.day || 1);
        el('rt-f-every').value = String(s.every || 3);
        el('rt-f-heavy').hidden = !(last && last.heavy && last.heavy[kind] && last.quiet);
        el('rt-f-heavy').textContent = last && last.quiet ? T('rt.f.heavy', { window: last.quiet }) : '';
        el('rt-f-delete').hidden = !r;
        sure = false;
        el('rt-f-delete').textContent = T('rt.f.delete');
        drawDays(s.days || [1]);
        showRepeat();

        form.hidden = false;
        el('rt-new').setAttribute('aria-expanded', 'true');
        say('');
        say('', '', 'rt-f-said');
        el('rt-f-title').focus();
    }

    function closeForm() {
        el('rt-form').hidden = true;
        el('rt-new').setAttribute('aria-expanded', 'false');
        editing = null;
        template = null;
    }

    function scheduleFromForm() {
        const repeat = el('rt-f-repeat').value;
        const s = { repeat, at: el('rt-f-at').value };

        if (repeat === 'weekly') {
            s.days = Array.from(el('rt-f-days').querySelectorAll('button'))
                .filter((b) => b.getAttribute('aria-pressed') === 'true')
                .map((b) => Number(b.dataset.day));
        }

        if (repeat === 'monthly') s.day = Number(el('rt-f-day').value);
        if (repeat === 'hours') s.every = Number(el('rt-f-every').value);

        return s;
    }

    el('rt-new').addEventListener('click', () => {
        if (!el('rt-form').hidden && !editing && !template) {
            closeForm();

            return;
        }

        openForm(null, null);
    });

    el('rt-f-repeat').addEventListener('change', showRepeat);

    el('rt-f-cancel').addEventListener('click', () => {
        closeForm();
        el('rt-new').focus();
    });

    // Remove asks once more: it takes the record of the runs with it.
    let sure = false;

    el('rt-f-delete').addEventListener('click', () => {
        const r = editing;

        if (!r) return;

        if (!sure) {
            sure = true;
            el('rt-f-delete').textContent = T('rt.f.deleteSure');
            say(T('rt.f.deleteWhat', { name: r.title }), '', 'rt-f-said');

            return;
        }

        sure = false;

        act(async () => {
            await post(`/api/routines/${r.id}/delete`);
            closeForm();
            say(T('rt.removed', { name: r.title }), 'ok');
        }, 'rt-f-said');
    });

    el('rt-form').addEventListener('submit', (e) => {
        e.preventDefault();

        const body = {
            title: el('rt-f-title').value.trim(),
            instruction: el('rt-f-words').value.trim(),
            schedule: scheduleFromForm(),
            lang: lang(),
        };

        const r = editing;
        const t = template;

        act(async () => {
            if (r) {
                await post(`/api/routines/${r.id}/change`, body);
                say(T('rt.saved', { name: body.title }), 'ok');
            } else {
                if (t) body.template = t.id;

                await post('/api/routines/new', body);
                say(T('rt.made', { name: body.title }), 'ok');
            }

            closeForm();
        }, 'rt-f-said');
    });

    /* ---------- when it is read ---------- */

    // The column's entry; the tab on the Day screen presses it (dashboard.js).
    document.querySelector('.nav-item[data-view="routines"]')?.addEventListener('click', () => load());

    window.addEventListener('pn-language', () => {
        draw();

        if (!el('rt-form').hidden) {
            const repeat = el('rt-f-repeat').value;
            drawDays(scheduleFromForm().days || []);
            el('rt-f-repeat').value = repeat;
            showRepeat();
        }
    });
    window.addEventListener('pn-decided', () => {
        if (!section.hidden) load();
    });

    // Back in front while a run was under way: read again, and go on.
    document.addEventListener && document.addEventListener('visibilitychange', () => {
        if (!document.hidden && !section.hidden && last && underWay(last) && !again) load();
    });

    // For the tests in node: the screen's drawing, as it draws.
    window.pnRoutines = { load, draw, scheduleOf, runLine, nextLine, get last() { return last; } };
})();
