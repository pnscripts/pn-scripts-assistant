/*
 * Day and tasks (interface 2.0, step 4; server/day.go, brain/day.go): the
 * calendar writes waiting for a yes (Save / Cancel, the approvals' own
 * route), today in time order across the assistant's diary, the online
 * calendar, the reminders, the to-do items due and the automatic tasks,
 * with Done and "Snooze 1 hour" on a reminder; the next days; the to-do
 * items with a field for a new one (the lists' own routes); the calendars,
 * when each was read and what it may do, with Show switches kept on this
 * device; and a new reminder.
 *
 * Only what the server says is shown: a calendar that could not be read
 * says so (why behind Details), whether a calendar write asks first is the
 * server's answer, and nothing here writes to a calendar. Drawn with
 * textContent only. Nothing polls: it reads when shown, on Refresh and
 * after each press.
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : document.documentElement.lang === 'bg');

    const section = document.querySelector('.view[data-view="day"]');
    const narrow = window.matchMedia ? window.matchMedia('(max-width: 760px)') : { matches: false };

    if (!section) return;

    /* ---------- talking to the server ---------- */

    function refusal(status, body) {
        const refused = window.pnDesk && window.pnDesk.refused && window.pnDesk.refused(status, body);
        const elsewhere = body.desk === 'at the computer' || /at the computer/.test(body.error || '');
        const err = new Error(refused ? T('desk.notHere') : (elsewhere ? T('day.atTheComputer') : (body.error || String(status))));
        err.status = status;

        return err;
    }

    async function read(path) {
        const res = await fetch(path, window.pnDesk ? window.pnDesk.read(path.split('?')[0]) : undefined);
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

    function at(iso) {
        const d = new Date(iso);

        return Number.isNaN(d.getTime()) ? null : d;
    }

    const clock = (d) => `${two(d.getHours())}:${two(d.getMinutes())}`;
    const dayMonth = (d) => `${two(d.getDate())}.${two(d.getMonth() + 1)}`;

    const DAYS = {
        en: ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'],
        bg: ['неделя', 'понеделник', 'вторник', 'сряда', 'четвъртък', 'петък', 'събота'],
    };
    const SHORT = {
        en: ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'],
        bg: ['нд', 'пн', 'вт', 'ср', 'чт', 'пт', 'сб'],
    };

    const lang = () => (bg() ? 'bg' : 'en');

    function minutes(item) {
        const from = at(item.at);
        const to = item.ends ? at(item.ends) : null;

        if (!from || !to || item.all_day) return '';

        const n = Math.round((to - from) / 60000);

        if (n <= 0) return '';
        if (n < 60) return T('day.min', { n });
        if (n % 60 === 0) return T('day.hours', { n: n / 60 });

        return T('day.hoursMin', { h: Math.floor(n / 60), m: n % 60 });
    }

    const WRITES = { ask: 'day.asks', free: 'day.free', some: 'day.some', off: 'day.off', partoff: 'day.partoff' };

    const KIND = {
        diary: 'day.k.calendar',
        online: 'day.k.calendar',
        reminder: 'day.k.reminder',
        todo: 'day.k.todo',
        automatic: 'day.k.automatic',
    };

    // The second line of a row: where it is from and what is known of it.
    function lineOf(item) {
        const parts = [];
        const due = item.due ? at(item.due) : null;

        if (item.began) {
            const from = at(item.at);
            if (from) parts.push(T('day.began', { when: `${dayMonth(from)} ${clock(from)}` }));
        }

        switch (item.kind) {
        case 'diary':
            parts.push(T('day.fromDiary'));
            if (minutes(item)) parts.push(minutes(item));
            break;
        case 'online':
            parts.push(item.calendar ? T('day.fromCalendar', { name: item.calendar }) : T('day.fromOnline'));
            if (minutes(item)) parts.push(minutes(item));
            break;
        case 'reminder': {
            const said = item.said_at ? at(item.said_at) : null;

            if (said) parts.push(T(item.early ? 'day.doneAt' : 'day.saidAt', { time: clock(said) }));
            else if (item.late && due) parts.push(T('day.owedSince', { when: `${dayMonth(due)} ${clock(due)}` }));
            else parts.push(T('day.saysAloud'));

            if (item.asked_by) parts.push(T('day.setBy', { name: item.asked_by }));
            break;
        }
        case 'todo':
            if (item.late && due) parts.push(T('day.lateSince', { date: dayMonth(due) }));
            parts.push(T('day.onList', { name: listName(item.list) }));
            break;
        case 'automatic':
            if (item.late && due) parts.push(T('day.dueSince', { date: dayMonth(due) }));
            parts.push(T('day.fromRoutines'));
            parts.push(T(item.starts_itself ? 'day.startsItself' : 'day.youStart'));
            break;
        default:
        }

        if (item.place) parts.push(item.place);

        return parts.join(' · ');
    }

    function listName(list) {
        return !list || list === 'to do' ? T('day.generalList') : list;
    }

    function timeOf(item) {
        const d = at(item.at);

        if (!d) return '';
        if (item.late || item.began) return T('day.earlier');
        if (item.all_day) return T('day.allDay');

        return clock(d);
    }

    /* ---------- what is shown ---------- */

    let last = null;
    let busy = false;

    // The calendars hidden on this device (Show switches): a convenience of
    // this screen only, so the browser's storage, and nothing breaks without it.
    function hidden() {
        try {
            return new Set(JSON.parse(localStorage.getItem('pn-day-hidden') || '[]'));
        } catch (_) {
            return new Set();
        }
    }

    function setHidden(kind, hide) {
        const set = hidden();

        if (hide) set.add(kind);
        else set.delete(kind);

        try {
            localStorage.setItem('pn-day-hidden', JSON.stringify([...set]));
        } catch (_) { /* kept for this visit only */ }

        hiddenNow = set;
    }

    let hiddenNow = hidden();

    function say(id, text, kind) {
        const p = el(id);

        if (!p) return;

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

    async function act(work, sayIn) {
        if (busy) return;

        busy = true;

        try {
            await work();
            await load(false);
        } catch (err) {
            say(sayIn || 'day-said', err.message || String(err), 'bad');
        } finally {
            busy = false;
        }
    }

    /* ---------- the waiting cards ---------- */

    function drawWaiting(cards) {
        const box = el('day-waiting');

        box.replaceChildren();
        box.hidden = !cards.length;

        for (const card of cards) {
            const div = document.createElement('div');
            div.className = 'day-ask';

            const head = document.createElement('div');
            head.className = 'day-ask-head';

            const waits = document.createElement('span');
            waits.className = 'day-ask-label';
            waits.textContent = T(window.pnOffice && window.pnOffice.waiting(card) ? 'office.cardWaits' : 'cc.approvalWaits');
            head.appendChild(waits);

            if (card.taken_back === 'yes' || card.taken_back === 'no') {
                const back = document.createElement('span');
                back.className = 'day-ask-back ' + (card.taken_back === 'yes' ? 'can' : 'cannot');
                back.textContent = T(card.taken_back === 'yes' ? 'cc.canUndo' : 'cc.cannotUndo');
                head.appendChild(back);
            }

            const text = document.createElement('p');
            text.className = 'day-ask-text';
            text.textContent = (bg() && card.summary_bg) || card.summary || card.tool;

            div.append(head, text);

            if (card.at_the_computer_only) {
                const note = document.createElement('p');
                note.className = 'day-hint';
                note.textContent = T('day.atTheComputer');
                div.appendChild(note);
            } else {
                // Waits for the office after its person's yes (2.0.0):
                // said, with only the way to take it back.
                const atOffice = window.pnOffice ? window.pnOffice.line(card) : '';

                if (atOffice) {
                    const note = document.createElement('p');
                    note.className = 'day-hint';
                    note.textContent = atOffice;
                    div.appendChild(note);
                }

                const btns = document.createElement('div');
                btns.className = 'day-ask-btns';
                if (!atOffice) btns.append(button(T('day.write'), 'day-btn-fill', () => decide(card.id, 'approve')));
                btns.append(button(T(atOffice ? 'office.takeBack' : 'day.refuse'), 'day-btn-no', () => decide(card.id, 'deny')));
                div.appendChild(btns);
            }

            box.appendChild(div);
        }
    }

    function decide(id, decision) {
        return act(async () => {
            const answer = await post(`/api/approvals/${id}/${decision}`);

            window.dispatchEvent(new Event('pn-decided'));

            const sent = decision === 'approve' && window.pnOffice ? window.pnOffice.sent(answer.invocation) : '';

            if (sent) {
                say('day-said', sent);
            } else if (decision === 'approve') {
                say('day-said', answer.error ? T('day.notWritten', { why: answer.error }) : T('day.written'), answer.error ? 'bad' : 'ok');
            } else {
                say('day-said', T('day.refused'));
            }
        });
    }

    /* ---------- the day ---------- */

    function row(item, next) {
        const li = document.createElement('li');
        li.className = 'day-row day-row-' + item.kind;

        const d = at(item.at);
        const owed = item.kind === 'reminder' && !item.said_at;

        if (!next && owed && d && (item.late || d <= new Date())) li.classList.add('is-due');
        if (item.said_at) li.classList.add('is-said');

        const time = document.createElement('span');
        time.className = 'day-time';

        if (next && d) {
            time.textContent = item.all_day
                ? `${SHORT[lang()][d.getDay()]} ${dayMonth(d)}`
                : `${SHORT[lang()][d.getDay()]} ${dayMonth(d)} · ${clock(d)}`;
        } else {
            time.textContent = timeOf(item);
        }

        const kind = document.createElement('span');
        kind.className = 'day-kind day-kind-' + item.kind;
        kind.textContent = T(KIND[item.kind] || 'day.k.calendar');

        const what = document.createElement('span');
        what.className = 'day-what';

        const title = document.createElement('span');
        title.className = 'day-what-title';
        title.textContent = item.what;

        const line = document.createElement('span');
        line.className = 'day-what-line';
        line.textContent = lineOf(item);

        what.append(title, line);
        li.append(time, kind, what);

        if (!next && item.kind === 'reminder') {
            const btns = document.createElement('span');
            btns.className = 'day-row-btns';

            if (owed) {
                btns.appendChild(button(T('day.done'), '', () => act(() => post(`/api/day/reminders/${item.id}/done`).then(() => say('day-said', T('day.doneSaid'), 'ok')))));
            }

            btns.appendChild(button(T(narrow.matches ? 'day.snoozeShort' : 'day.snooze'), '', () => act(() => post(`/api/day/reminders/${item.id}/snooze`, { minutes: 60 })
                .then((r) => say('day-said', T('day.snoozed', { time: clock(at(r.at)) }), 'ok')))));

            li.appendChild(btns);
        }

        return li;
    }

    function visible(items) {
        return items.filter((i) => !((i.kind === 'diary' || i.kind === 'online') && hiddenNow.has(i.kind)));
    }

    function drawDay(v) {
        const now = at(v.now) || new Date();

        el('day-today-label').textContent = T('day.today', { day: DAYS[lang()][now.getDay()], date: dayMonth(now) });

        const today = visible(v.today || []);
        const next = visible(v.next || []);

        el('day-today').replaceChildren(...today.map((i) => row(i, false)));
        el('day-today-empty').hidden = today.length > 0;
        el('day-next').replaceChildren(...next.map((i) => row(i, true)));
        el('day-next-empty').hidden = next.length > 0;

        const missing = v.missing || [];
        el('day-missing').hidden = !missing.length;
        el('day-missing-list').replaceChildren(...missing.map((m) => {
            const li = document.createElement('li');
            li.textContent = `${T('day.m.' + (m.what || 'diary'))} ${m.why || ''}`.trim();

            return li;
        }));
    }

    /* ---------- the tasks ---------- */

    function drawTodos(items) {
        const list = el('day-todos');
        const now = new Date();
        const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());

        list.replaceChildren(...items.map((t) => {
            const li = document.createElement('li');
            const label = document.createElement('label');
            label.className = 'day-todo' + (t.done_at ? ' is-done' : '');

            const box = document.createElement('input');
            box.type = 'checkbox';
            box.checked = !!t.done_at;
            box.addEventListener('change', () => act(() => post(`/api/todos/${t.id}/tick`, { done: box.checked }), 'day-todo-said'));

            const mark = document.createElement('span');
            mark.className = 'day-check';
            mark.setAttribute('aria-hidden', 'true');

            const words = document.createElement('span');
            words.className = 'day-todo-words';

            const text = document.createElement('span');
            text.className = 'day-todo-text';
            text.textContent = t.text;
            words.appendChild(text);

            const parts = [];
            const done = t.done_at ? at(t.done_at) : null;
            const due = t.due ? at(t.due) : null;

            if (done) {
                parts.push(T('day.todoDone', { time: done.toDateString() === now.toDateString() ? clock(done) : dayMonth(done) }));
            } else if (due) {
                const day = new Date(due.getFullYear(), due.getMonth(), due.getDate());

                if (day.getTime() === today.getTime()) parts.push(T('day.todoToday'));
                else if (day < today) parts.push(T('day.lateSince', { date: dayMonth(day) }));
                else parts.push(T('day.todoBy', { date: dayMonth(day) }));
            }

            if (t.list && t.list !== 'to do') parts.push(t.list);

            if (parts.length) {
                const line = document.createElement('span');
                line.className = 'day-todo-line';
                line.textContent = parts.join(' · ');
                words.appendChild(line);
            }

            label.append(box, mark, words);
            li.appendChild(label);

            return li;
        }));

        el('day-todos-empty').hidden = items.length > 0;
    }

    /* ---------- the calendars ---------- */

    function ago(iso) {
        const d = at(iso);

        if (!d) return '';

        const n = Math.max(0, Math.round((Date.now() - d.getTime()) / 60000));

        return n < 1 ? T('day.readNow') : T('day.readAgo', { n });
    }

    function drawCalendars(v) {
        const list = el('day-cals');

        list.replaceChildren(...(v.calendars || []).map((c) => {
            const li = document.createElement('li');
            li.className = 'day-cal';

            const words = document.createElement('span');
            words.className = 'day-cal-words';

            const name = document.createElement('span');
            name.className = 'day-cal-name';
            name.textContent = c.kind === 'diary' ? T('day.diaryName') : (c.name || T('day.onlineName'));

            const line = document.createElement('span');
            line.className = 'day-cal-line';

            if (c.kind === 'diary') {
                line.textContent = T('day.diaryLine');
            } else if (c.problem) {
                line.textContent = T('day.notRead');
                line.classList.add('is-bad');
            } else {
                line.textContent = `${ago(c.read_at)} · ${T('day.readsAdds')}`;
            }

            words.append(name, line);

            if (c.problem) {
                const why = document.createElement('details');
                why.className = 'day-details';
                const sum = document.createElement('summary');
                sum.textContent = T('day.details');
                const p = document.createElement('p');
                p.textContent = c.problem;
                why.append(sum, p);
                words.appendChild(why);
            }

            const show = document.createElement('button');
            show.type = 'button';
            show.className = 'day-switch';
            show.setAttribute('aria-pressed', String(!hiddenNow.has(c.kind)));
            show.setAttribute('aria-label', T('day.show', { name: name.textContent }));
            show.appendChild(document.createElement('span'));
            show.addEventListener('click', () => {
                setHidden(c.kind, !hiddenNow.has(c.kind));
                draw();
            });

            li.append(words, show);

            return li;
        }));

        // Whether writing to each calendar waits for a yes: the server's
        // answer, one sentence when they agree, a line each when not.
        const cals = (v.calendars || []).filter((c) => c.writes);
        const states = [...new Set(cals.map((c) => c.writes))];
        const note = el('day-cal-note');

        if (states.length === 1) {
            note.textContent = T(WRITES[states[0]] || 'day.asks');
        } else {
            note.textContent = cals.map((c) => T('day.w.one', {
                name: c.kind === 'diary' ? T('day.diaryName') : (c.name || T('day.onlineName')),
                state: T('day.ws.' + c.writes),
            })).join(' ');
        }

        el('day-permissions').hidden = !states.length || (states.length === 1 && states[0] === 'ask');

        const add = el('day-cal-add');
        add.textContent = T(v.online_set_up ? 'day.changeCalendar' : 'day.addCalendar');
        el('day-cal-remove').hidden = !v.online_set_up;
    }

    function draw() {
        if (!last) return;

        drawWaiting(last.waiting || []);
        drawDay(last);
        drawTodos(last.todos || []);
        drawCalendars(last);
    }

    /*
     * What of today is still ahead: not a reminder already said or done,
     * and not an event that is over. The number on the phone's Day tab and
     * beside Day on its menu (phone.js); now is the moment the program
     * read the day at.
     */
    function ahead(items, now) {
        return items.filter((i) => {
            if (i.said_at) return false;
            if (i.kind !== 'diary' && i.kind !== 'online') return true;
            if (i.all_day) return true;

            const end = at(i.ends || i.at);

            return !end || end >= now;
        });
    }

    /*
     * Read and drawn. quiet is a read made for the count alone, while the
     * screen may not be the one shown (phone.js): what it cannot read is
     * not said on a screen nobody opened, where it would still be standing
     * when they do.
     */
    async function load(refresh, quiet) {
        try {
            last = await read('/api/day' + (refresh ? '?refresh=1' : ''));
            draw();

            if (window.pnCount) window.pnCount('day', ahead(visible(last.today || []), at(last.now) || new Date()).length);
        } catch (err) {
            if (quiet !== true) say('day-said', err.message || String(err), 'bad');
        }
    }

    /* ---------- presses ---------- */

    function openForm(button, form, open) {
        form.hidden = !open;
        button.setAttribute('aria-expanded', String(open));
    }

    el('day-new').addEventListener('click', () => {
        const form = el('day-new-form');
        const open = form.hidden;

        if (open) {
            // An hour from now, on the hour.
            const soon = new Date(Date.now() + 60 * 60000);
            soon.setMinutes(0, 0, 0);
            el('day-new-date').value = `${soon.getFullYear()}-${two(soon.getMonth() + 1)}-${two(soon.getDate())}`;
            el('day-new-time').value = clock(soon);
        }

        openForm(el('day-new'), form, open);

        if (open) el('day-new-what').focus();
    });

    el('day-new-cancel').addEventListener('click', () => {
        openForm(el('day-new'), el('day-new-form'), false);
        el('day-new').focus();
    });

    el('day-new-form').addEventListener('submit', (e) => {
        e.preventDefault();

        const what = el('day-new-what').value.trim();
        const when = `${el('day-new-date').value}T${el('day-new-time').value}`;

        act(async () => {
            const r = await post('/api/day/reminders', { what, at: when });
            const d = at(r.at);

            el('day-new-what').value = '';
            openForm(el('day-new'), el('day-new-form'), false);
            say('day-said', T('day.reminderSet', { when: d ? `${dayMonth(d)} ${clock(d)}` : '' }), 'ok');
        });
    });

    el('day-todo-new').addEventListener('keydown', (e) => {
        if (e.key !== 'Enter') return;

        e.preventDefault();

        const input = el('day-todo-new');
        const text = input.value.trim();

        if (!text) return;

        act(async () => {
            await post('/api/todos', { text });
            input.value = '';
            say('day-todo-said', '');
        }, 'day-todo-said');
    });

    el('day-refresh').addEventListener('click', () => load(true));

    el('day-cal-add').addEventListener('click', () => {
        const form = el('day-cal-form');
        const open = form.hidden;

        if (open && last) {
            el('day-cal-url').value = last.online_url || '';
            el('day-cal-user').value = last.online_user || '';
            el('day-cal-password').value = '';
        }

        openForm(el('day-cal-add'), form, open);

        if (open) el('day-cal-url').focus();
    });

    el('day-cal-form').addEventListener('submit', (e) => {
        e.preventDefault();

        say('day-cal-said', T('day.calChecking'));

        act(async () => {
            const r = await post('/api/settings/calendar', {
                url: el('day-cal-url').value.trim(),
                user: el('day-cal-user').value.trim(),
                password: el('day-cal-password').value,
            });

            el('day-cal-password').value = '';
            openForm(el('day-cal-add'), el('day-cal-form'), false);
            say('day-cal-said', T('day.calSaved', { name: r.name || '' }), 'ok');
        }, 'day-cal-said');
    });

    el('day-cal-remove').addEventListener('click', () => {
        act(async () => {
            await post('/api/settings/calendar', { remove: true });
            openForm(el('day-cal-add'), el('day-cal-form'), false);
            say('day-cal-said', T('day.calRemoved'), 'ok');
        }, 'day-cal-said');
    });

    /* ---------- when it is read ---------- */

    // The column's entry; the phone's tab presses it (dashboard.js).
    document.querySelector('.nav-item[data-view="day"]')?.addEventListener('click', () => load(false));

    window.addEventListener('pn-language', draw);
    window.addEventListener('pn-decided', () => {
        if (!section.hidden) load(false);
    });

    if (narrow.addEventListener) narrow.addEventListener('change', draw);

    // For the tests in node: the screen's drawing, as it draws.
    window.pnDay = { load, draw, lineOf, timeOf, ahead, get last() { return last; } };
})();
