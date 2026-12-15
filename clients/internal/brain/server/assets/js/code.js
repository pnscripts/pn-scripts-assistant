/*
 * Code (interface 2.0, step 6; server/codescreen.go, brain/codescreen.go):
 * the assistant's own coding agent. A task, a folder, a model (on this
 * computer, or the person's own key) and how far it may reach; the steps it
 * took, the tests the program ran, the command it wants to run (asked every
 * time), what it changed as a difference with Accept, Ask for a fix and
 * Cancel; the accepted changes with Undo; and the same task handed to
 * another coding agent on this computer.
 *
 * Only what the server says is shown: whether the kernel holds the agent to
 * the folder, whether the tests passed after the last change, which files
 * changed in the folder meanwhile. File names, code and the agent's words
 * came from elsewhere: drawn with textContent only. It reads when shown,
 * after each press, and every second and a half while the agent works.
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : document.documentElement.lang === 'bg');

    const section = document.querySelector('.view[data-view="code"]');
    const narrow = window.matchMedia ? window.matchMedia('(max-width: 760px)') : { matches: false };

    if (!section) return;

    /* ---------- talking to the server ---------- */

    function refusal(status, body) {
        const refused = window.pnDesk && window.pnDesk.refused && window.pnDesk.refused(status, body);
        const known = body.key && T('code.e.' + body.key) !== 'code.e.' + body.key;
        let words = refused ? T('desk.notHere') : (known ? T('code.e.' + body.key) : (body.error || String(status)));

        if (body.key === 'moved' && body.files) words = T('code.e.moved', { files: body.files.join(', ') });

        const err = new Error(words);
        err.status = status;
        err.key = body.key || '';

        return err;
    }

    async function read() {
        const res = await fetch('/api/code', window.pnDesk ? window.pnDesk.read('/api/code') : undefined);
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

    /* ---------- what the person chose ---------- */

    const choice = { folder: '', model: '', access: 'folder', anyway: false, agents: false };

    try {
        choice.access = localStorage.getItem('pn-code-access') || 'folder';
        choice.folder = localStorage.getItem('pn-code-folder') || '';
    } catch (e) { /* storage refused: the defaults stand */ }

    function keep(name, value) {
        try { localStorage.setItem(name, value); } catch (e) { /* not kept */ }
    }

    let last = null;
    let timer = 0;

    /* ---------- words ---------- */

    const two = (n) => String(n).padStart(2, '0');

    function took(ns) {
        const s = (ns || 0) / 1e9;

        if (s < 0.05) return '';
        if (s < 10) return `${s.toFixed(1).replace('.', bg() ? ',' : '.')} s`;
        if (s < 120) return `${Math.round(s)} s`;

        return T('code.min', { n: Math.round(s / 60) });
    }

    function when(iso) {
        const d = new Date(iso);

        if (Number.isNaN(d.getTime())) return '';

        const day = new Date(d); day.setHours(0, 0, 0, 0);
        const today = new Date(); today.setHours(0, 0, 0, 0);
        const clock = `${two(d.getHours())}:${two(d.getMinutes())}`;
        const days = Math.round((today - day) / 86400000);

        if (days === 0) return T('code.today', { time: clock });
        if (days === 1) return T('code.yesterday', { time: clock });

        return `${two(d.getDate())}.${two(d.getMonth() + 1)} ${clock}`;
    }

    // "~/Projects/reports" for a folder in the home folder.
    function short(path) {
        const home = last && last.home;

        if (home && (path === home || path.startsWith(home + '/'))) return '~' + path.slice(home.length);

        return path;
    }

    function files(n) { return T(n === 1 ? 'code.oneFile' : 'code.files', { n }); }

    function modelOf(m) {
        if (!m) return '';

        return m.local ? T('code.local', { name: m.label }) : T('code.keyed', { name: m.label, service: m.service || '' });
    }

    function stepText(st, run) {
        const r = st.tests;

        switch (st.kind) {
        case 'read':
            return st.n ? T(st.n === 1 ? 'code.s.readOne' : 'code.s.read', { n: st.n }) : T('code.s.looked');
        case 'wrote':
            return T(st.n === 1 ? 'code.s.wroteOne' : 'code.s.wrote', { n: st.n });
        case 'tests':
            if (st.state === 'waiting') return T('code.s.testsAsk', { cmd: st.text });
            if (st.state === 'refused') return T('code.s.testsRefused', { cmd: st.text });
            if (st.state === 'working') return T('code.s.testing', { cmd: st.text });
            if (!r) return T('code.s.testing', { cmd: st.text });
            if (r.error) return T('code.s.testsError', { error: r.error });
            if (r.ok && r.known) return T('code.s.passed', { p: r.passed, t: r.passed + r.failed });
            if (r.ok) return T('code.s.passedCmd', { cmd: r.command });
            if (r.known) return T('code.s.failed', { f: r.failed, t: r.passed + r.failed });

            return T('code.s.failedCmd', { cmd: r.command });
        case 'notests':
            return T('code.s.noTests');
        case 'command':
            return T(st.state === 'refused' ? 'code.s.refused' : 'code.s.command', { cmd: st.text });
        case 'fix':
            return T('code.s.fix', { words: st.text });
        case 'waits':
            return T(st.state === 'waiting' ? 'code.s.waits' : 'code.s.waited');
        case 'agent':
            return T(st.state === 'working' ? 'code.s.agentWorking' : 'code.s.agentDone', { agent: st.text });
        case 'failed':
            return T('code.s.stopped', { why: st.text });
        default:
            return st.kind;
        }
    }

    const MARK = { done: '✓', working: '…', waiting: '○', failed: '✕', refused: '✕' };

    /* ---------- drawing ---------- */

    function node(tag, cls, text) {
        const n = document.createElement(tag);

        if (cls) n.className = cls;
        if (text !== undefined) n.textContent = text;

        return n;
    }

    function button(cls, text, onClick) {
        const b = node('button', cls, text);

        b.type = 'button';
        b.addEventListener('click', onClick);

        return b;
    }

    function say(text, kind) {
        const p = el('code-said');

        p.textContent = text || '';
        p.hidden = !text;
        p.dataset.kind = kind || '';
    }

    function drawControls(s) {
        const run = s.run;

        if (!choice.folder && s.recent && s.recent.length) choice.folder = s.recent[0];

        // What is chosen here is for the next task; the one at work says
        // its own in its steps and in the line at the top on a phone.
        el('code-folder').textContent = choice.folder ? T('code.folderIs', { path: short(choice.folder) }) : T('code.chooseFolder');

        // Models: the one on this computer and the person's key, as two
        // buttons; a list when there are more of either.
        const models = s.models || [];

        if (!models.some((m) => m.id === choice.model)) choice.model = s.chosen || (models[0] && models[0].id) || '';

        const group = el('code-models');
        group.replaceChildren();

        const chosen = models.find((m) => m.id === choice.model);
        const local = (chosen && chosen.local) ? chosen : models.find((m) => m.local);
        const keyed = (chosen && !chosen.local) ? chosen : models.find((m) => !m.local);

        if (!models.length) {
            group.append(node('span', 'code-none', T('code.noModel')));
        }

        [local, keyed].forEach((m, i) => {
            if (!m) return;

            const b = button('', i === 0 ? T('code.local', { name: m.label }) : T('code.yourKey'), () => {
                choice.model = m.id;
                draw();
            });

            b.setAttribute('aria-pressed', String(m.id === choice.model));

            if (i === 1) b.title = T('code.keyed', { name: m.label, service: m.service || '' });

            group.append(b);
        });

        // No key it may use: the button says why when pressed.
        if (!keyed) {
            const held = s.keys_held || [];
            const b = button('', T('code.yourKey'), () => {
                say(held.length ? T('code.keyPrivacy', { services: held.join(', ') }) : T('code.noKey'), 'bad');
            });

            b.setAttribute('aria-pressed', 'false');
            group.append(b);
        }

        const pick = el('code-model-pick');
        pick.hidden = models.length <= 2;
        pick.replaceChildren();

        models.forEach((m) => {
            const o = node('option', '', modelOf(m));
            o.value = m.id;
            o.selected = m.id === choice.model;
            pick.append(o);
        });

        section.querySelectorAll('#code-access button').forEach((b) => {
            b.setAttribute('aria-pressed', String(b.dataset.access === choice.access));
        });

        // The phone's one line: where, and with which model.
        const where = run ? run.folder : choice.folder;
        const with_ = run ? (run.agent || modelOf(run.model)) : modelOf(chosen);
        el('code-where').textContent = T('code.where', { path: where ? short(where) : T('code.noFolder'), model: with_ || T('code.noModelShort') });

        const recent = el('code-recent');
        recent.replaceChildren();

        (s.recent || []).forEach((path) => {
            const li = node('li');
            li.append(button('code-recent-item', short(path), () => {
                el('code-folder-path').value = path;
                useFolder(path);
            }));
            recent.append(li);
        });
    }

    function drawRun(s) {
        const run = s.run;

        const asks = el('code-asks');
        asks.replaceChildren();

        el('code-steps').hidden = !run && !s.starting;
        el('code-stop').hidden = !(s.starting || (run && (run.state === 'working' || run.state === 'asking')));

        const list = el('code-step-list');
        list.replaceChildren();

        if (s.starting && !run) {
            const li = node('li', 'code-step');
            li.dataset.state = 'working';
            li.append(node('span', 'code-mark', MARK.working), node('span', 'code-step-text', T('code.copying')), node('span', 'code-took', ''));
            list.append(li);
        }

        if (!run) {
            el('code-pending').hidden = true;
            el('code-answer').hidden = true;
            el('code-changes').hidden = true;

            return;
        }

        asks.append(node('p', 'code-bubble', run.task));
        (run.fixes || []).forEach((f) => asks.append(node('p', 'code-bubble', f)));

        (run.steps || []).forEach((st) => {
            const li = node('li', 'code-step');
            li.dataset.state = st.state;
            li.dataset.kind = st.kind;

            const mark = node('span', 'code-mark', MARK[st.state] || '·');
            mark.setAttribute('aria-hidden', 'true');

            const time = st.state === 'waiting' ? T('code.waiting') : (st.state === 'working' ? '' : took(st.took));

            li.append(mark, node('span', 'code-step-text', stepText(st, run)), node('span', 'code-took', time));
            list.append(li);
        });

        if ((run.state === 'working') && !(run.steps || []).some((st) => st.state === 'working')) {
            const li = node('li', 'code-step');
            li.dataset.state = 'working';
            li.append(node('span', 'code-mark', MARK.working), node('span', 'code-step-text', T('code.thinking')), node('span', 'code-took', ''));
            list.append(li);
        }

        el('code-pending').hidden = !run.pending;

        if (run.pending) {
            el('code-command').textContent = run.pending.command;
            el('code-pending-lead').textContent = T(run.pending.tests ? 'code.testsAsk' : 'code.commandAsk');
            el('code-pending-note').textContent = T(run.pending.tests ? 'code.testsEvery' : 'code.commandEvery');
        }

        el('code-answer').hidden = !run.summary;
        el('code-answer-label').textContent = run.agent ? T('code.agentNamed', { agent: run.agent }) : T('code.agentSaid');
        el('code-answer-text').textContent = run.summary || '';

        drawChanges(run);
    }

    function drawChanges(run) {
        const changes = run.changes || [];
        const box = el('code-changes');

        box.hidden = run.state !== 'ready' || !changes.length;

        if (box.hidden) return;

        el('code-changes-label').textContent = narrow.matches ? T('code.changesShort') : T('code.changes', { files: files(changes.length) });

        const moved = changes.filter((c) => c.moved).map((c) => c.path);
        el('code-moved').hidden = !moved.length;
        el('code-moved').textContent = moved.length ? T('code.moved', { files: moved.join(', ') }) : '';

        const holder = el('code-files');
        holder.replaceChildren();

        changes.forEach((c) => {
            const file = node('div', 'code-file');
            const head = node('div', 'code-file-head');

            let counts = `+${c.added} −${c.removed}`;
            if (c.status === 'added') counts = T('code.added', { n: c.added });
            if (c.status === 'removed') counts = T('code.removed');
            if (c.binary) counts = T('code.binary');

            head.append(node('span', 'code-file-name', c.path), node('span', 'code-file-count', counts));
            file.append(head);

            if (!c.binary && c.hunks && c.hunks.length) {
                const body = node('div', 'code-diff');

                c.hunks.forEach((h, i) => {
                    if (i > 0) body.append(node('div', 'code-gap', '…'));

                    h.lines.forEach((l) => {
                        const line = node('div', 'code-line');
                        line.dataset.op = l.op === '+' ? 'add' : (l.op === '-' ? 'del' : 'ctx');

                        const op = node('span', 'code-op', l.op === ' ' ? '' : l.op);
                        op.setAttribute('aria-hidden', 'true');

                        line.append(op, node('span', 'code-text', l.text));
                        body.append(line);
                    });
                });

                if (c.cut) body.append(node('div', 'code-gap', T('code.cut')));

                file.append(body);
            }

            holder.append(file);
        });

        const untried = !run.fresh && !run.no_tests;
        const accept = el('code-accept');

        accept.textContent = choice.anyway ? T('code.acceptAnyway') : (narrow.matches ? T('code.acceptShort') : T('code.accept'));
        accept.classList.toggle('is-armed', choice.anyway);
        accept.disabled = moved.length > 0;

        const note = el('code-untried');
        let why = 'code.untriedNote';

        if (run.runner_changed) why = 'code.runnerNote';
        else if (run.none_ran) why = 'code.noneRanNote';

        note.hidden = !(untried || run.no_tests);
        note.textContent = run.no_tests ? T('code.noTestsNote') : (choice.anyway ? T('code.anywayNote', { why: T(why) }) : T(why));
    }

    function drawSide(s) {
        const kept = el('code-kept');
        kept.replaceChildren();

        (s.accepted || []).forEach((k) => {
            const li = node('li', 'code-kept-item');
            const words = node('span', 'code-kept-words');
            const title = (k.summary || k.task || '').split(/(?<=[.!?])\s/)[0];

            words.append(node('span', 'code-kept-title', title),
                node('span', 'code-kept-meta', `${when(k.at)} · ${files(k.files.length)}`));
            words.title = k.folder;

            const undo = button('code-btn code-btn-main', T('code.undo'), () => act(async () => {
                await post('/api/code/undo/' + encodeURIComponent(k.id));
                say(T('code.undone', { files: k.files.join(', ') }), 'ok');
            }));

            undo.setAttribute('aria-label', T('code.undoLabel', { what: title }));
            li.append(words, undo);
            kept.append(li);
        });

        el('code-kept-none').hidden = (s.accepted || []).length > 0;

        // How it works: what this computer does, said as it is.
        const how = el('code-how');
        how.replaceChildren();

        const run = s.run;
        const model = run ? run.model : (s.models || []).find((m) => m.id === choice.model);

        how.append(node('p', '', T(!s.kernel ? 'code.how.noKernel' : (s.closed ? 'code.how.kernel' : 'code.how.kernelOpen'))));
        how.append(node('p', '', T('code.how.copy')));
        how.append(node('p', '', T('code.how.tests')));

        if (run && run.agent) how.append(node('p', '', T('code.how.agent', { agent: run.agent })));
        else if (model && model.label) how.append(node('p', '', model.local ? T('code.how.local') : T('code.how.key', { service: model.service || model.label })));

        // Other agents.
        const agents = s.agents || [];
        const ready = agents.filter((a) => a.ready);
        const box = el('code-agents');

        // Another agent sends what it reads to its own service: only when
        // privacy lets the folder leave this computer.
        const open = s.privacy === 'open';

        el('code-others-lead').textContent = !agents.length ? T('code.noOthers') : (open ? T('code.othersLead') : T('code.othersPrivacy'));
        el('code-handoff').hidden = !ready.length || !open;

        box.replaceChildren();
        box.hidden = !choice.agents || !ready.length || !open;
        el('code-handoff').setAttribute('aria-expanded', String(!box.hidden));

        if (!box.hidden) {
            box.append(node('p', 'code-hint', T('code.handoffNote')));

            agents.forEach((a) => {
                if (a.ready) {
                    box.append(button('code-btn code-btn-main', a.title, () => start(a.id)));
                } else {
                    box.append(node('p', 'code-hint', T('code.notReady', { agent: a.title, why: a.why || '' })));
                }
            });
        }
    }

    function draw() {
        // Before the first read, the phone's line already says what it
        // knows (nothing chosen yet): never an empty button with no name.
        if (!last) {
            el('code-where').textContent = T('code.where', { path: T('code.noFolder'), model: T('code.noModelShort') });

            return;
        }

        drawControls(last);
        drawRun(last);
        drawSide(last);

        const run = last.run;
        const busy = !!(last.starting || (run && ['working', 'asking', 'ready'].includes(run.state)));

        el('code-task').hidden = busy;

        if (!busy) el('code-fix-form').hidden = true;
    }

    /* ---------- reading ---------- */

    // quiet (true, never the press that opens the screen): a read for the
    // count alone (phone.js), whose failure is not said on a screen nobody
    // opened.
    async function load(quiet) {
        clearTimeout(timer);

        try {
            last = await read();
        } catch (err) {
            if (quiet !== true) say(err.message, 'bad');

            return;
        }

        draw();

        // A command waiting for a yes, for the phone's menu.
        if (window.pnCount) window.pnCount('code', last.run && last.run.pending ? 1 : 0);

        // A task whose copy could not be made says why.
        if (quiet !== true && last.problem) say(last.problem_key ? T('code.e.' + last.problem_key) : last.problem, 'bad');

        // While it works, again in a moment (pace.js holds it when nobody
        // is looking).
        const run = last.run;

        if (last.starting || (run && (run.state === 'working' || run.state === 'asking'))) {
            timer = setTimeout(() => {
                if (!section.hidden) load();
            }, 1500);
        }
    }

    async function act(fn) {
        say('');

        try {
            await fn();
        } catch (err) {
            say(err.message, 'bad');
        }

        await load();
    }

    /* ---------- presses ---------- */

    function useFolder(path) {
        path = path.trim();

        if (!path) return;

        choice.folder = path;
        keep('pn-code-folder', path);
        el('code-folder-form').hidden = true;
        el('code-folder').setAttribute('aria-expanded', 'false');
        draw();
        el('code-folder').focus();
    }

    function start(agent) {
        const words = el('code-task-words').value.trim() || (last && last.run ? last.run.task : '');

        if (!choice.folder) {
            say(T('code.e.folder'), 'bad');
            el('code-folder').click();

            return;
        }

        if (!words) {
            say(T('code.e.task'), 'bad');
            el('code-task-words').focus();

            return;
        }

        choice.agents = false;
        choice.anyway = false;

        // On a phone the controls fold back into their line.
        section.classList.remove('code-open');
        el('code-where').setAttribute('aria-expanded', 'false');

        act(async () => {
            await post('/api/code/start', {
                folder: choice.folder, task: words, model: choice.model, access: choice.access,
                lang: bg() ? 'bg' : 'en', agent: agent || '',
            });

            el('code-task-words').value = '';
        });
    }

    el('code-folder').addEventListener('click', () => {
        const form = el('code-folder-form');

        form.hidden = !form.hidden;
        el('code-folder').setAttribute('aria-expanded', String(!form.hidden));

        if (!form.hidden) {
            el('code-folder-path').value = choice.folder;
            el('code-folder-path').focus();
        }
    });

    el('code-folder-cancel').addEventListener('click', () => {
        el('code-folder-form').hidden = true;
        el('code-folder').setAttribute('aria-expanded', 'false');
        el('code-folder').focus();
    });

    el('code-folder-form').addEventListener('submit', (e) => {
        e.preventDefault();
        useFolder(el('code-folder-path').value);
    });

    el('code-where').addEventListener('click', () => {
        const open = section.classList.toggle('code-open');

        el('code-where').setAttribute('aria-expanded', String(open));
    });

    el('code-model-pick').addEventListener('change', (e) => {
        choice.model = e.target.value;
        draw();
    });

    section.querySelectorAll('#code-access button').forEach((b) => b.addEventListener('click', () => {
        choice.access = b.dataset.access;
        keep('pn-code-access', choice.access);
        draw();
    }));

    el('code-task').addEventListener('submit', (e) => {
        e.preventDefault();
        start('');
    });

    el('code-stop').addEventListener('click', () => act(() => post('/api/code/cancel')));

    el('code-allow').addEventListener('click', () => act(() => post('/api/code/answer', { id: last.run.pending.id, yes: true })));
    el('code-refuse').addEventListener('click', () => act(() => post('/api/code/answer', { id: last.run.pending.id, yes: false })));

    el('code-accept').addEventListener('click', () => {
        const run = last && last.run;
        const untried = run && !run.fresh && !run.no_tests;

        // Tests that have not passed since the last change: a second press.
        if (untried && !choice.anyway) {
            choice.anyway = true;
            draw();

            return;
        }

        const anyway = choice.anyway;
        choice.anyway = false;

        act(async () => {
            const a = await post('/api/code/accept', { seen: run.seen || '', anyway });
            say(T('code.acceptedSaid', { files: (a.files || []).join(', '), folder: short(a.folder || '') }), 'ok');
        });
    });

    el('code-fix').addEventListener('click', () => {
        const form = el('code-fix-form');

        form.hidden = !form.hidden;
        el('code-fix').setAttribute('aria-expanded', String(!form.hidden));

        if (!form.hidden) el('code-fix-words').focus();
    });

    el('code-fix-cancel').addEventListener('click', () => {
        el('code-fix-form').hidden = true;
        el('code-fix').setAttribute('aria-expanded', 'false');
    });

    el('code-fix-form').addEventListener('submit', (e) => {
        e.preventDefault();

        const words = el('code-fix-words').value.trim();

        if (!words) return;

        choice.anyway = false;

        act(async () => {
            await post('/api/code/fix', { words });
            el('code-fix-words').value = '';
            el('code-fix-form').hidden = true;
        });
    });

    el('code-cancel').addEventListener('click', () => {
        choice.anyway = false;
        act(async () => {
            await post('/api/code/cancel');
            say(T('code.rejectedSaid'), 'ok');
        });
    });

    el('code-handoff').addEventListener('click', () => {
        choice.agents = !choice.agents;
        draw();
    });

    /* ---------- when it is read ---------- */

    document.querySelector('.nav-item[data-view="code"]')?.addEventListener('click', load);

    window.addEventListener('pn-language', draw);

    draw();

    if (narrow.addEventListener) narrow.addEventListener('change', draw);

    // For the tests in node: the screen's drawing, as it draws.
    window.pnCode = { load, draw, stepText, took, get last() { return last; }, set last(v) { last = v; } };
})();
