/*
 * Memory (interface 2.0, step 3; server/memoryscreen.go): what it knows,
 * each fact with where it came from and how often it was used; the facts
 * waiting for a yes (the lessons' own routes); Correct, Forget with Undo,
 * and writing the whole memory out to a file. Beside it, what it did, and
 * Put back (shown before it is done) for a file whose earlier version is
 * kept.
 *
 * Also the conversation's right column: what the latest answer recalled
 * (From memory, with Correct and Forget) and what this conversation changed
 * that can be put back.
 *
 * Reads go through pnDesk.read, posts carry the window's key (desk.js).
 * Drawn with textContent only: facts are a person's words. Nothing polls.
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : document.documentElement.lang === 'bg');

    const section = document.querySelector('.view[data-view="memory"]');
    const narrow = window.matchMedia ? window.matchMedia('(max-width: 760px)') : { matches: false };

    /* ---------- talking to the server ---------- */

    function refusal(status, body) {
        const refused = window.pnDesk && window.pnDesk.refused && window.pnDesk.refused(status, body);
        const err = new Error(refused ? T('desk.notHere') : (body.error || String(status)));
        err.status = status;
        err.why = body.why || '';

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

    function date(iso) {
        const at = new Date(iso);

        if (Number.isNaN(at.getTime())) return '';

        const two = (n) => String(n).padStart(2, '0');

        return `${two(at.getDate())}.${two(at.getMonth() + 1)}.${at.getFullYear()}`;
    }

    function clock(iso) {
        const at = new Date(iso);

        if (Number.isNaN(at.getTime())) return '';

        const two = (n) => String(n).padStart(2, '0');

        return `${two(at.getHours())}:${two(at.getMinutes())}`;
    }

    // Today's actions by the hour, older ones with their day.
    function when(iso) {
        const at = new Date(iso);

        if (Number.isNaN(at.getTime())) return '';

        const today = new Date();
        const same = at.getFullYear() === today.getFullYear() && at.getMonth() === today.getMonth() && at.getDate() === today.getDate();

        if (same) return clock(iso);

        const two = (n) => String(n).padStart(2, '0');

        return `${two(at.getDate())}.${two(at.getMonth() + 1)} ${clock(iso)}`;
    }

    // Where a fact came from, when it was learned and how often it was used.
    function factLine(f) {
        const parts = [];

        switch (f.from) {
        case 'document':
            parts.push(T('mem.from.document', { name: f.name }));
            break;
        case 'project':
            parts.push(T('mem.from.project', { name: f.name }));
            break;
        case 'site':
            parts.push(f.name ? T('mem.from.site', { name: f.name }) : T('kind.site'));
            break;
        case 'you':
            parts.push(T('mem.from.you'));
            break;
        default:
            parts.push(T('mem.from.conversation'));
        }

        parts.push(date(f.created_at));

        if (f.used === 1) parts.push(T('mem.usedOne'));
        else if (f.used > 1) parts.push(T('mem.used', { n: f.used }));

        return parts.join(' · ');
    }

    // Where a fact waiting for a yes came from.
    function lessonLine(l) {
        const parts = [];
        const source = l.source || '';
        const kind = source.split(':')[0];

        if (l.confidence === 'told') {
            parts.push(T('mem.from.program'));
        } else if (l.confidence === 'unsaid') {
            // Agreed to before, and the document says something else by now.
            parts.push(T('mem.unsaid', { name: source.split(/[\\/]/).pop() }));
        } else if (kind === 'document' || kind === 'reading' || kind === 'project') {
            const name = source.slice(source.indexOf(':') + 1).split(/[\\/]/).pop();

            parts.push(T('mem.fromDoc', { name }));
        } else {
            parts.push(T('mem.from.conversation'));
        }

        parts.push(date(l.created_at));

        return parts.join(' ');
    }

    // A fact named inside a label: its first words.
    // Its own sentences have a Bulgarian form.
    const wordsOf = (f) => (bg() && f.content_bg ? f.content_bg : f.content);

    function short(text) {
        const t = String(text || '').replace(/\s+/g, ' ').trim();

        return t.length > 60 ? t.slice(0, 57) + '…' : t;
    }

    function button(label, cls, onPress, aria) {
        const b = document.createElement('button');
        b.type = 'button';
        b.className = 'mem-btn' + (cls ? ' ' + cls : '');
        b.textContent = label;

        if (aria) b.setAttribute('aria-label', aria);

        b.addEventListener('click', onPress);

        return b;
    }

    function say(node, words, kind) {
        if (!node) return;

        node.textContent = words || '';
        node.hidden = !words;
        node.dataset.kind = kind || '';
    }

    /* ---------- a fact, with Correct and Forget ---------- */

    /*
     * One fact as a row. Correct opens a field in place; Forget takes the
     * row away and says so with Undo (forgotten() is the caller's).
     */
    function factRow(f, opts) {
        const item = document.createElement('li');
        item.className = 'mem-fact';
        item.dataset.id = String(f.id);

        const text = document.createElement('span');
        text.className = 'mem-fact-text';
        text.textContent = wordsOf(f);

        const line = document.createElement('span');
        line.className = 'mem-fact-line';
        line.textContent = factLine(f);

        const btns = document.createElement('div');
        btns.className = 'mem-fact-btns';

        const said = document.createElement('p');
        said.className = 'mem-said';
        said.setAttribute('role', 'status');
        said.hidden = true;

        const correct = button(T('mem.correct'), 'mem-btn-correct', () => editing(true), T('mem.correctLabel', { text: short(wordsOf(f)) }));
        const forget = button(T('mem.forget'), 'mem-btn-forget', async () => {
            forget.disabled = true;

            try {
                await post(`/api/memory/facts/${f.id}/forget`);
                item.remove();
                if (opts && opts.forgotten) opts.forgotten(f);
            } catch (err) {
                forget.disabled = false;
                say(said, String(err.message || err), 'bad');
            }
        }, T('mem.forgetLabel', { text: short(wordsOf(f)) }));

        btns.append(correct, forget);

        // Correcting, in place.
        const form = document.createElement('form');
        form.className = 'mem-correct';
        form.hidden = true;

        const label = document.createElement('label');
        label.className = 'mem-correct-label';

        const labelText = document.createElement('span');
        labelText.textContent = T('mem.correctField');

        const field = document.createElement('textarea');
        field.rows = 2;
        field.maxLength = 1000;

        label.append(labelText, field);

        const formBtns = document.createElement('div');
        formBtns.className = 'mem-fact-btns';

        const save = document.createElement('button');
        save.type = 'submit';
        save.className = 'mem-btn mem-btn-main';
        save.textContent = T('mem.save');

        formBtns.append(save, button(T('mem.cancel'), '', () => editing(false)));
        form.append(label, formBtns);

        function editing(on) {
            form.hidden = !on;
            text.hidden = on;
            btns.hidden = on;
            say(said, '');

            if (on) {
                field.value = wordsOf(f);
                field.focus();
            } else {
                correct.focus();
            }
        }

        form.addEventListener('submit', async (e) => {
            e.preventDefault();

            // Nothing was corrected.
            if (field.value.trim() === wordsOf(f).trim()) {
                editing(false);

                return;
            }

            save.disabled = true;

            try {
                const out = await post(`/api/memory/facts/${f.id}/correct`, { text: field.value });
                if (opts && opts.corrected) opts.corrected(f, out.id);
                else editing(false);
            } catch (err) {
                save.disabled = false;
                say(said, err.status === 503 ? T('mem.noMeaning') : String(err.message || err), 'bad');
            }
        });

        field.addEventListener('keydown', (e) => {
            if (e.key === 'Escape') {
                e.preventDefault();
                editing(false);
            }
        });

        item.append(text, btns, line, form, said);

        return item;
    }

    /* ---------- an action, with Put back ---------- */

    function headline(a) {
        const line = window.pnDeedLine ? window.pnDeedLine({ summary: a.summary, summary_bg: a.summary_bg, tool: a.tool })
            : (bg() && a.summary_bg ? a.summary_bg : a.summary);

        return shortPaths(line || '', a.file);
    }

    // A file named with its whole path is named by its name:
    // the folders are on the line under it when they matter.
    function shortPaths(text, file) {
        if (!file) return text;

        const at = text.lastIndexOf(file);

        if (at < 1 || !/[\\/]/.test(text[at - 1])) return text;

        // Where the path begins: a slash or a drive, no quote after it.
        const m = text.slice(0, at - 1).match(/(^|[\s"„(])((?:\/|[A-Za-z]:\\)[^"„“\n]*)$/);

        if (!m) return text;

        const begins = m.index + m[1].length;

        return text.slice(0, begins) + text.slice(at);
    }

    // What the line under an action says: only what the record shows.
    function actionLine(a) {
        switch (a.outcome) {
        case 'waiting':
            return { text: T('mem.a.waiting') };
        case 'approved':
            return { text: T('outcome.approved') };
        case 'unknown':
            return { text: window.pnEnded(a) || T('outcome.unknown'), bad: !window.pnEnded(a) };
        case 'refused':
            return { text: a.decided_on === 'device' ? T('mem.a.phoneNo') : T('mem.a.refused') };
        case 'failed':
            return { text: T('mem.a.failed'), bad: true };
        }

        if (a.taken_back === 'yes') {
            const file = a.file ? a.file + ' · ' : '';

            if (a.undo === 'later') return { text: file + T('mem.a.later') };
            if (a.undo === 'gone') return { text: file + T('mem.a.gone') };

            return { text: file + T('mem.a.canUndo') };
        }

        if (a.taken_back === 'no') return { text: T('mem.a.cannotUndo'), bad: true };
        if (a.draft) return { text: T('mem.a.draft') };
        if (a.read_only) return { text: T('mem.a.readOnly') };

        return { text: '' };
    }

    /*
     * One action as a row: the time, what it was, the line, and at the end
     * Put back (opening what it would do first), Open for a draft, or where
     * its yes was given.
     */
    function actionRow(a, opts) {
        const item = document.createElement('li');
        item.className = 'mem-action';
        item.dataset.id = String(a.id);

        const time = document.createElement('span');
        time.className = 'mem-action-time';
        time.textContent = when(a.at);

        const what = document.createElement('span');
        what.className = 'mem-action-what';

        const head = document.createElement('span');
        head.className = 'mem-action-head';
        head.textContent = headline(a);

        const sub = actionLine(a);
        const line = document.createElement('span');
        line.className = 'mem-action-line' + (sub.bad ? ' is-bad' : '');

        const notes = [sub.text];

        if (a.program) notes.push(T('mem.a.program'));

        line.textContent = notes.filter(Boolean).join(' · ');
        line.hidden = !line.textContent;

        what.append(head, line);

        const end = document.createElement('span');
        end.className = 'mem-action-end';

        const plan = document.createElement('div');
        plan.className = 'mem-plan';
        plan.hidden = true;

        const said = document.createElement('p');
        said.className = 'mem-said';
        said.setAttribute('role', 'status');
        said.hidden = true;

        if (a.taken_back === 'yes' && a.undo === 'ready' && a.outcome === 'done') {
            const back = button(T('mem.putBack'), 'mem-btn-main', () => preview(), T('mem.putBackLabel', { text: short(headline(a)) }));

            back.setAttribute('aria-expanded', 'false');
            end.appendChild(back);

            // What Put back would do, said before it is done.
            async function preview() {
                if (!plan.hidden) {
                    plan.hidden = true;
                    back.setAttribute('aria-expanded', 'false');

                    return;
                }

                say(said, '');

                try {
                    const p = await read(`/api/memory/putback?deed=${a.id}`);

                    const words = document.createElement('p');
                    words.textContent = T(p.new ? 'mem.pb.remove' : 'mem.pb.restore', { file: p.file, time: when(p.at) });

                    plan.textContent = '';
                    plan.appendChild(words);

                    // Changed on disk since (by its person or another
                    // program): said before anything is done.
                    if (p.changed_since) {
                        const since = document.createElement('p');
                        since.className = 'mem-plan-since';
                        since.textContent = T('mem.pb.changedSince');
                        plan.appendChild(since);
                    }

                    const row = document.createElement('div');
                    row.className = 'mem-fact-btns';

                    const yes = button(T('mem.putBack'), 'mem-btn-fill', async () => {
                        yes.disabled = true;

                        try {
                            await post('/api/memory/putback', { deed: a.id });
                            plan.hidden = true;
                            say(said, T('mem.pb.done'), 'ok');
                            if (opts && opts.changed) opts.changed();
                        } catch (err) {
                            yes.disabled = false;
                            say(said, err.why === 'protected' ? T('mem.pb.protected')
                                : err.why === 'later' ? T('mem.pb.later') : String(err.message || err), 'bad');
                        }
                    });

                    row.append(yes, button(T('mem.cancel'), '', () => {
                        plan.hidden = true;
                        back.setAttribute('aria-expanded', 'false');
                        back.focus();
                    }));

                    plan.appendChild(row);
                    plan.hidden = false;
                    back.setAttribute('aria-expanded', 'true');
                    yes.focus();
                } catch (err) {
                    say(said, String(err.message || err), 'bad');
                }
            }
        } else if (a.draft) {
            const open = button(T('mem.a.open'), 'mem-btn-link', () => {
                const mail = document.querySelector('.nav-item[data-view="mail"]');

                if (mail) mail.click();
            });

            end.appendChild(open);
        }

        // Where its yes was given: at the end of the row when nothing else
        // is there, else on the line under it.
        if (a.decided_on === 'device' && a.outcome !== 'refused') {
            if (end.children.length) {
                notes.push(T('mem.a.phone'));
                line.textContent = notes.filter(Boolean).join(' · ');
                line.hidden = false;
            } else {
                const phone = document.createElement('span');
                phone.className = 'mem-action-phone';
                phone.textContent = T('mem.a.phone');
                end.appendChild(phone);
            }
        }

        item.append(time, what, end, plan, said);

        return item;
    }

    window.pnMemory = { factRow, actionRow, factLine, actionLine };

    /* ---------- the screen ---------- */

    if (!section) return;

    let from = '';
    let kind = '';
    let lastForgotten = null;
    let toastTimer = null;

    function toast(f) {
        lastForgotten = f;

        el('mem-toast-text').textContent = narrow.matches ? T('mem.forgotShort') : T('mem.forgot', { text: short(wordsOf(f)) });
        el('mem-toast').hidden = false;

        // The pressed button is gone.
        el('mem-toast-undo').focus();

        clearTimeout(toastTimer);
        toastTimer = setTimeout(() => {
            // The focus does not stay on a button that is gone.
            if (document.activeElement === el('mem-toast-undo')) el('mem-search').focus();

            el('mem-toast').hidden = true;
        }, 15000);
    }

    el('mem-toast-undo').addEventListener('click', async () => {
        const f = lastForgotten;

        if (!f) return;

        try {
            await post(`/api/memory/facts/${f.id}/back`);
            el('mem-toast').hidden = true;
            lastForgotten = null;
            say(el('mem-export-said'), T('mem.broughtBack'), 'ok');
            facts();
        } catch (err) {
            el('mem-toast-text').textContent = String(err.message || err);
        }
    });

    let asking = 0;

    async function facts() {
        const turn = ++asking;
        const q = el('mem-search').value.trim();
        const params = new URLSearchParams();

        if (from) params.set('from', from);
        if (q) params.set('q', q);

        let data;

        try {
            data = await read('/api/memory/facts' + (params.toString() ? '?' + params : ''));
        } catch (err) {
            say(el('mem-export-said'), String(err.message || err), 'bad');

            return;
        }

        // A newer search started while this one waited: it draws instead.
        if (turn !== asking) return;

        const list = el('mem-facts');
        list.textContent = '';

        for (const f of data.facts || []) {
            list.appendChild(factRow(f, {
                forgotten: (gone) => { toast(gone); count(data, -1); },
                corrected: () => { say(el('mem-export-said'), T('mem.corrected'), 'ok'); facts(); },
            }));
        }

        count(data, 0);

        const filtered = Boolean(q || from);
        const empty = el('mem-empty');

        const none = (data.facts || []).length === 0;

        // Nothing at all yet: the first-time card with the next step
        // (states boards); nothing matching a search or a filter: one line.
        empty.hidden = !none || !filtered;
        empty.textContent = T('mem.emptyFound');
        el('mem-first').hidden = !none || filtered;
    }

    function count(data, change) {
        data.matching += change;
        data.total += change;

        const shown = (data.facts || []).length + (change < 0 ? change : 0);
        const filtered = Boolean(el('mem-search').value.trim() || from);
        let words;

        if (filtered) words = T('mem.countFound', { n: data.matching });
        else if (data.total > shown && shown > 0) words = T('mem.countSome', { shown, n: data.total });
        else words = data.total === 1 ? T('mem.countOne') : T('mem.count', { n: data.total });

        el('mem-count').textContent = data.total || filtered ? words : '';

        // Nothing known: nothing to write out (audit 15.12.2026). Here, so a
        // forget that only takes its row away says it too (review 15.12.2026).
        el('mem-export').hidden = !data.total && !filtered;
    }

    /* The facts waiting for a yes: the lessons the conversation also shows. */
    async function waiting() {
        let lessons = [];

        try {
            const res = await fetch('/api/lessons', { headers: { Accept: 'application/json' } });

            if (res.ok) lessons = await res.json();
        } catch {
            lessons = [];
        }

        if (!Array.isArray(lessons)) lessons = [];

        const box = el('mem-waiting');
        const list = el('mem-waiting-list');

        list.textContent = '';
        box.hidden = lessons.length === 0;

        el('mem-waiting-title').textContent = T('mem.waiting', { n: lessons.length });

        const all = el('mem-accept-all');
        all.textContent = T('mem.acceptAll', { n: lessons.length });
        all.disabled = false;
        waitingNow = lessons;

        for (const l of lessons) {
            const item = document.createElement('li');
            item.className = 'mem-lesson';

            const text = document.createElement('span');
            text.className = 'mem-lesson-text';
            text.textContent = wordsOf(l);

            const btns = document.createElement('div');
            btns.className = 'mem-fact-btns';

            const yes = button(T('mem.remember'), 'mem-btn-main', () => decide(l, 'accept'), T('mem.rememberLabel', { text: short(wordsOf(l)) }));
            const no = button(T('mem.no'), 'mem-btn-no', () => decide(l, 'reject'), T('mem.noLabel', { text: short(wordsOf(l)) }));

            btns.append(yes, no);

            const line = document.createElement('span');
            line.className = 'mem-lesson-line';
            line.textContent = lessonLine(l);

            item.append(text, btns, line);
            list.appendChild(item);
        }
    }

    async function decide(l, decision) {
        try {
            const out = await post(`/api/lessons/${l.id}/${decision}`);

            const said = decision === 'reject' ? T('mem.rejected')
                : out.not_kept === 'no_longer_said' ? T('mem.noLongerSaid')
                : out.not_kept === 'corrected' ? T('mem.wasCorrected')
                : out.duplicate ? T('mem.knewIt') : T('mem.accepted');

            say(el('mem-waiting-said'), said, 'ok');
        } catch (err) {
            say(el('mem-waiting-said'), String(err.message || err), 'bad');
        }

        await waiting();
        await facts();
    }

    let waitingNow = [];

    el('mem-accept-all').addEventListener('click', () => acceptAll(waitingNow));

    async function acceptAll(lessons) {
        el('mem-accept-all').disabled = true;

        let done = 0;
        let problem = '';

        for (const l of lessons) {
            try {
                await post(`/api/lessons/${l.id}/accept`);
                done++;
            } catch (err) {
                problem = String(err.message || err);
            }
        }

        say(el('mem-waiting-said'), problem || T('mem.acceptedSome', { n: done }), problem ? 'bad' : 'ok');

        await waiting();
        await facts();
    }

    async function actions() {
        let data;

        try {
            data = await read('/api/memory/actions' + (kind ? '?kind=' + kind : ''));
        } catch (err) {
            el('mem-actions-first').hidden = true;
            say(el('mem-actions-empty'), String(err.message || err), 'bad');

            return;
        }

        const list = el('mem-actions');
        list.textContent = '';

        for (const a of data.actions || []) list.appendChild(actionRow(a, { changed: () => { actions(); window.pnMemoryAside && window.pnMemoryAside(); } }));

        const none = (data.actions || []).length === 0;
        const empty = el('mem-actions-empty');
        empty.hidden = !none || !kind;
        empty.textContent = T('mem.noActionsKind');
        empty.dataset.kind = '';
        el('mem-actions-first').hidden = !none || Boolean(kind);
    }

    function refresh() {
        facts();
        waiting();
        actions();
    }

    /* Filters. */
    function press(group, button) {
        for (const b of group.querySelectorAll('.mem-chip')) b.setAttribute('aria-pressed', String(b === button));
    }

    el('mem-from').addEventListener('click', (e) => {
        const b = e.target.closest('.mem-chip');

        if (!b) return;

        from = b.dataset.from || '';
        press(el('mem-from'), b);
        facts();
    });

    el('mem-kinds').addEventListener('click', (e) => {
        const b = e.target.closest('.mem-chip');

        if (!b) return;

        kind = b.dataset.kind || '';
        press(el('mem-kinds'), b);
        actions();
    });

    let typing = null;

    el('mem-search').addEventListener('input', () => {
        clearTimeout(typing);
        typing = setTimeout(facts, 250);
    });

    /* Writing the memory out. */
    let written = '';

    el('mem-export').addEventListener('click', async () => {
        const b = el('mem-export');

        b.disabled = true;
        say(el('mem-export-said'), T('mem.exporting'));
        el('mem-written').hidden = true;

        try {
            const out = await post('/api/memory/export', { lang: bg() ? 'bg' : 'en' });
            const folder = out.path.slice(0, out.path.length - out.name.length - 1);

            written = out.path;
            say(el('mem-export-said'), '');
            el('mem-written-said').textContent = T(out.facts === 1 ? 'mem.exportedOne' : 'mem.exported', { name: out.name, folder, n: out.facts });
            el('mem-written').hidden = false;
        } catch (err) {
            say(el('mem-export-said'), String(err.message || err), 'bad');
        } finally {
            b.disabled = false;
        }
    });

    el('mem-written-show').addEventListener('click', () => {
        if (written && window.pnOpenSource) window.pnOpenSource(written, false, el('mem-written-show'));
    });

    /* The phone's two tabs: one list at a time. */
    function tab(which) {
        const know = which === 'know';

        el('mem-tab-know').setAttribute('aria-selected', String(know));
        el('mem-tab-did').setAttribute('aria-selected', String(!know));
        el('mem-tab-know').tabIndex = know ? 0 : -1;
        el('mem-tab-did').tabIndex = know ? -1 : 0;
        section.querySelector('.mem').dataset.tab = which;
    }

    el('mem-tab-know').addEventListener('click', () => tab('know'));
    el('mem-tab-did').addEventListener('click', () => tab('did'));

    section.querySelector('.mem-tabs').addEventListener('keydown', (e) => {
        if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;

        e.preventDefault();

        const next = section.querySelector('.mem').dataset.tab === 'did' ? 'know' : 'did';

        tab(next);
        el(next === 'know' ? 'mem-tab-know' : 'mem-tab-did').focus();
    });

    tab('know');

    // Read when shown.
    function watch() {
        if (!section.hidden) refresh();
    }

    if (window.MutationObserver) {
        new MutationObserver(watch).observe(section, { attributes: true, attributeFilter: ['hidden'] });
    }

    window.addEventListener('pn-language', () => {
        if (!section.hidden) refresh();
    });

    // For the walk and tests.
    window.pnMemoryScreen = { refresh, tab, facts };
})();

/*
 * The conversation's right column: From memory (the facts the latest
 * answer recalled, with Correct and Forget) and Can be put back (what this
 * conversation changed that the program kept the earlier version of).
 * Read when the latest answer's sources change and after a card is
 * decided; nothing polls.
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);

    if (!el('aside-memory') || !window.pnMemory) return;

    let factIds = [];
    let reading = 0;

    async function read(path) {
        const res = await fetch(path, window.pnDesk ? window.pnDesk.read(path.split('?')[0]) : undefined);

        if (!res.ok) throw new Error(String(res.status));

        return res.json();
    }

    async function draw() {
        const turn = ++reading;
        const conversation = window.pnConversationId ? window.pnConversationId() : null;

        let facts = [];
        let actions = [];

        try {
            if (factIds.length) facts = (await read('/api/memory/facts?ids=' + factIds.slice(0, 50).join(','))).facts || [];

            // In the order the answer numbered them.
            facts.sort((a, b) => factIds.indexOf(a.id) - factIds.indexOf(b.id));
        } catch {
            facts = [];
        }

        try {
            if (conversation) {
                actions = ((await read(`/api/memory/actions?kind=files&conversation=${conversation}&limit=50`)).actions || [])
                    .filter((a) => a.taken_back === 'yes' && a.undo === 'ready' && a.outcome === 'done');
            }
        } catch {
            actions = [];
        }

        // A newer reading started while this one waited: it draws instead.
        if (turn !== reading) return;

        const memory = el('aside-memory');
        memory.textContent = '';

        for (const f of facts) {
            memory.appendChild(window.pnMemory.factRow(f, {
                forgotten: () => forgotten(f),
                corrected: (old, now) => { factIds = factIds.map((id) => (id === old.id ? now : id)); draw(); },
            }));
        }

        el('aside-memory-block').hidden = facts.length === 0;

        const undo = el('aside-undo');
        undo.textContent = '';

        for (const a of actions.slice(0, 5)) undo.appendChild(window.pnMemory.actionRow(a, { changed: draw }));

        el('aside-undo-block').hidden = actions.length === 0;
    }

    window.addEventListener('pn-sources', (e) => {
        const list = (e.detail || []).filter((s) => s.fact_id > 0).sort((a, b) => a.n - b.n);

        factIds = [...new Set(list.map((s) => s.fact_id))];

        // After the turn's own handler has set which conversation is shown.
        setTimeout(draw, 0);
    });

    // Forgotten from the column: said in its place, with the way back.
    function forgotten(f) {
        factIds = factIds.filter((id) => id !== f.id);

        const note = document.createElement('li');
        note.className = 'aside-forgot';

        const words = document.createElement('span');
        words.textContent = T('mem.forgotShort');

        const back = document.createElement('button');
        back.type = 'button';
        back.className = 'mem-btn mem-btn-main';
        back.textContent = T('mem.undo');
        back.addEventListener('click', async () => {
            back.disabled = true;

            const res = await fetch(`/api/memory/facts/${f.id}/back`, { method: 'POST' }).catch(() => null);

            if (res && res.ok) {
                factIds.push(f.id);
                draw();

                return;
            }

            // Said where it was pressed, in words.
            const body = res ? await res.json().catch(() => ({})) : {};
            const refused = res && window.pnDesk && window.pnDesk.refused && window.pnDesk.refused(res.status, body);

            words.textContent = refused ? T('desk.notHere') : (body.error || T('mem.a.failed'));
            back.disabled = false;
        });

        note.append(words, back);
        el('aside-memory').appendChild(note);
        el('aside-memory-block').hidden = false;
        back.focus();
    }

    window.addEventListener('pn-decided', () => draw());
    window.addEventListener('pn-answered', () => setTimeout(draw, 0));
    window.addEventListener('pn-language', () => draw());

    window.pnMemoryAside = draw;
})();
