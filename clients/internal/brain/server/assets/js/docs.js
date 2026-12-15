/*
 * Documents (interface 2.0, step 2; server/documents.go): the documents it
 * learns from, each with its state in plain words; files dropped or chosen
 * are kept in its knowledge folder and read at once; a folder is added by
 * its path; Pause holds all the reading and Read again tries again what
 * would not open. A document opens beside the list with the places an
 * answer cited lit, and a question about it goes into the conversation
 * (console.js pnAsk), where it is kept with its steps and sources.
 *
 * Every route is the window's: reads go through pnDesk.read, posts carry
 * the key through desk.js. Drawn with textContent only: names and words
 * are a person's files and a model's answer.
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : document.documentElement.lang === 'bg');

    const section = document.querySelector('.view[data-view="documents"]');

    if (!section) return;

    // How many rows are drawn at first, and how many more each press adds.
    const PAGE = 100;

    let view = null;
    let shownRows = PAGE;
    let selected = '';
    let text = null; // the selected document's passages
    let cited = []; // sources of the last answer about it
    let wholeShown = false;
    let found = null; // a search's hits
    let failed = false;
    let asking = false;

    const narrow = window.matchMedia ? window.matchMedia('(max-width: 760px)') : { matches: false };

    async function read(path) {
        const res = await fetch(path, window.pnDesk ? window.pnDesk.read(path) : undefined);
        const body = await res.json().catch(() => ({}));

        if (!res.ok) throw refusal(res.status, body);

        return body;
    }

    // A refusal in words: "decided in the window" when it is that one.
    function refusal(status, body) {
        const refused = window.pnDesk && window.pnDesk.refused && window.pnDesk.refused(status, body);
        const err = new Error(refused ? T('desk.notHere') : (body.error || String(status)));
        err.status = status;

        return err;
    }

    async function post(path, body, isForm) {
        const res = await fetch(path, isForm ? { method: 'POST', body } : {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body || {}),
        });
        const out = await res.json().catch(() => ({}));

        if (!res.ok) throw refusal(res.status, out);

        return out;
    }

    function say(id, words, kind) {
        const p = el(id);

        if (!p) return;

        p.textContent = words || '';
        p.hidden = !words;
        p.dataset.kind = kind || '';
    }

    // "1 документ", "2 документа"; "1 document", "2 documents".
    function documents(n) {
        return T(n === 1 ? 'docs.one' : 'docs.many', { n });
    }

    /* ---------- the list ---------- */

    async function refresh() {
        try {
            view = await read('/api/documents');
            failed = false;
        } catch (err) {
            failed = true;
            say('docs-drop-said', String(err.message || err), 'bad');
        }

        draw();
    }

    function stateWords(row) {
        // Paused is the reading in the background; one read at its
        // person's request is read now all the same.
        if (row.state === 'reading' && view && view.paused && !row.now) return T('docs.s.paused');

        return T('docs.s.' + row.state);
    }

    function metaOf(row) {
        const parts = [];

        if (row.folder) parts.push(row.folder);
        if (row.pages) parts.push(T('docs.pages', { n: row.pages }));
        if (row.recognised) parts.push(T('docs.recognised'));

        return parts.join(' · ');
    }

    // The line under a document that needs something, and its one action.
    function needOf(row) {
        switch (row.state) {
        case 'scan':
            if (row.said === 'noReader') return { line: T('docs.n.noReader') };
            if (row.said === 'failed') return { line: T('docs.n.failed'), act: T('docs.recognise') };

            return { line: T('docs.n.scan'), act: T('docs.recognise') };
        case 'recognising': return { line: T('docs.n.recognising') };
        case 'locked': return { line: T('docs.n.locked') };
        case 'unreadable': return { line: T('docs.n.unreadable') };
        case 'empty': return { line: T('docs.n.empty') };
        default: return null;
        }
    }

    function rowItem(row) {
        const li = document.createElement('li');
        li.className = 'docs-row';
        li.dataset.state = row.state;

        if (row.path === selected) li.classList.add('is-selected');

        const open = document.createElement('button');
        open.type = 'button';
        open.className = 'docs-open';
        open.dataset.path = row.path;

        if (row.path === selected) open.setAttribute('aria-current', 'true');

        const name = document.createElement('span');
        name.className = 'docs-row-name';
        name.textContent = row.name;

        const state = document.createElement('span');
        state.className = 'docs-row-state';
        state.textContent = '● ' + stateWords(row);

        open.append(name, state);

        const meta = metaOf(row);

        if (row.state === 'reading' && (row.now || !(view && view.paused))) {
            const progress = document.createElement('span');
            progress.className = 'docs-row-progress';

            const line = document.createElement('span');
            line.className = 'docs-row-meta';
            line.textContent = [meta, row.percent + '%'].filter(Boolean).join(' · ');

            const bar = document.createElement('span');
            bar.className = 'docs-bar-track';
            bar.setAttribute('aria-hidden', 'true');

            const fill = document.createElement('span');
            fill.className = 'docs-bar-fill';
            fill.style.width = Math.max(0, Math.min(100, row.percent)) + '%';
            bar.appendChild(fill);

            progress.append(line, bar);
            open.appendChild(progress);
        } else if (meta) {
            const line = document.createElement('span');
            line.className = 'docs-row-meta';
            line.textContent = meta;
            open.appendChild(line);
        }

        open.addEventListener('click', () => select(row.path));
        li.appendChild(open);

        const need = needOf(row);

        if (need) {
            const line = document.createElement('span');
            line.className = 'docs-row-need';
            line.textContent = need.line;
            li.appendChild(line);

            if (need.act) {
                const act = document.createElement('button');
                act.type = 'button';
                act.className = 'docs-btn docs-row-act';
                act.textContent = need.act;
                act.setAttribute('aria-label', T('docs.recogniseThis', { name: row.name }));
                act.addEventListener('click', () => recognise(row.path, act));
                li.appendChild(act);
            }
        }

        return li;
    }

    function filtered() {
        const rows = view ? view.documents : [];
        const q = (el('docs-search').value || '').trim().toLowerCase();

        if (!q) return rows;

        return rows.filter((r) => r.name.toLowerCase().includes(q) || (r.folder || '').toLowerCase().includes(q));
    }

    function draw() {
        const list = el('docs-list');

        if (!list) return;

        list.textContent = '';

        const rows = filtered();

        rows.slice(0, shownRows).forEach((row) => list.appendChild(rowItem(row)));

        const more = el('docs-more');
        const left = rows.length - Math.min(rows.length, shownRows);

        more.hidden = left <= 0;
        more.textContent = left > 0 ? T('docs.more', { n: Math.min(left, PAGE) }) : '';

        el('docs-count').textContent = view ? documents(view.total) : '';

        const empty = el('docs-empty');
        const searching = (el('docs-search').value || '').trim() !== '';

        // Nothing to pause or read again before there is a document.
        el('docs-bar-btns').hidden = !!view && !view.total;

        if (view && !view.total) {
            empty.textContent = T(narrow.matches ? 'docs.emptyNarrow' : 'docs.empty');
            empty.hidden = false;
        } else if (view && searching && !rows.length && !found) {
            empty.textContent = T('docs.noName');
            empty.hidden = false;
        } else {
            empty.hidden = true;
        }

        drawState();
        drawFound();

        if (selected) drawSelected();
    }

    // What the reading is doing, in one line above the list.
    function drawState() {
        const pause = el('docs-pause');

        if (!view) {
            el('docs-state').textContent = failed ? '' : T('docs.loading');

            return;
        }

        pause.textContent = view.paused ? T('docs.resume') : T('docs.pause');
        pause.setAttribute('aria-pressed', String(!!view.paused));

        const words = [];

        if (view.paused) words.push(T('docs.st.paused'));
        else if (view.reading) words.push(T(view.reading === 1 ? 'docs.st.readingOne' : 'docs.st.reading', { n: view.reading }));
        else if (view.quiet && view.waiting) words.push(T('docs.st.quiet'));

        if (!view.paused && view.waiting) words.push(T('docs.st.waiting', { n: view.waiting }));
        if (view.meaning === 'no' && view.total) words.push(T('docs.st.words'));

        el('docs-state').textContent = words.join(' ');
    }

    /* ---------- searching ---------- */

    async function search() {
        const q = (el('docs-search').value || '').trim();

        if (!q) {
            found = null;
            draw();

            return;
        }

        say('docs-drop-said', T('docs.searching'));

        try {
            found = await read('/api/documents/search?q=' + encodeURIComponent(q));
            say('docs-drop-said', found.hits.length
                ? T(found.meaning ? 'docs.foundMeaning' : 'docs.foundWords', { n: found.hits.length })
                : T('docs.foundNone'));
        } catch (err) {
            found = null;
            say('docs-drop-said', String(err.message || err), 'bad');
        }

        draw();
    }

    function drawFound() {
        const box = el('docs-found');

        box.textContent = '';
        box.hidden = !found || !found.hits.length;

        if (box.hidden) return;

        for (const hit of found.hits) {
            const li = document.createElement('li');
            li.className = 'docs-row docs-hit';

            const open = document.createElement('button');
            open.type = 'button';
            open.className = 'docs-open';

            const name = document.createElement('span');
            name.className = 'docs-row-name';
            name.textContent = hit.name;

            const where = document.createElement('span');
            where.className = 'docs-row-state';
            where.textContent = hit.page ? T('sources.page', { n: hit.page }) : '';

            const line = document.createElement('span');
            line.className = 'docs-row-meta docs-hit-text';
            line.textContent = hit.text;

            open.append(name, where, line);
            open.addEventListener('click', () => select(hit.path, [{ where: hit.path, page: hit.page, passage: hit.passage, n: 0, cited: true }]));
            li.appendChild(open);
            box.appendChild(li);
        }
    }

    /* ---------- one document ---------- */

    async function select(path, lit) {
        if (path !== selected) {
            el('docs-asked').hidden = true;
            el('docs-answer').hidden = true;
            el('docs-answer-label').hidden = true;
            say('docs-ask-said', '');
        }

        selected = path;
        cited = lit || [];
        wholeShown = false;
        text = null;

        draw();
        drawSelected();

        const row = rowOf(path);

        if (row && (row.state === 'ready' || row.state === 'reading')) {
            try {
                text = await read('/api/documents/text?path=' + encodeURIComponent(path));
            } catch (err) {
                text = { passages: [], failed: String(err.message || err) };
            }
        }

        if (selected === path) drawSelected();

        // On a phone the document is under the list: brought into view.
        if (narrow.matches) el('docs-view').scrollIntoView({ block: 'start' });
    }

    function rowOf(path) {
        return view ? view.documents.find((r) => r.path === path) : null;
    }

    // The passages an answer cited in this document: by number, or every
    // passage of a cited page when the source named only the page.
    function litPassages() {
        const lit = new Set();

        if (!text || !text.passages) return lit;

        // Only what the answer names: the others were read, not cited.
        for (const s of cited) {
            if (s.where !== selected || !s.cited) continue;

            for (const p of text.passages) {
                if ((s.passage && p.n === s.passage) || (!s.passage && s.page && p.page === s.page)) lit.add(p.n);
            }
        }

        return lit;
    }

    function drawSelected() {
        const row = rowOf(selected);
        const body = el('docs-view-body');

        el('docs-pick').hidden = !!row;
        body.hidden = !row;
        el('docs-view-btns').hidden = !row;

        if (!row) {
            el('docs-name').textContent = '';
            el('docs-where').textContent = '';

            return;
        }

        el('docs-name').textContent = row.name;

        // Nothing to ask about a file that holds nothing yet: the one thing
        // to do is the one its problem offers.
        const readable = row.state === 'ready' || row.state === 'reading';

        el('docs-ask-open').hidden = !readable;
        el('docs-qa').hidden = !readable;
        body.classList.toggle('is-alone', !readable);

        const lit = litPassages();
        const where = [];

        if (lit.size && text) {
            const first = text.passages.find((p) => lit.has(p.n));

            if (first && first.page && row.pages) where.push(T('docs.pageOf', { n: first.page, of: row.pages }));
            where.push(T('docs.litSaid'));
        } else if (row.pages) {
            where.push(T('docs.pages', { n: row.pages }));
        }

        el('docs-where').textContent = where.join(' · ');

        drawProblem(row);
        drawText(row, lit);
    }

    // A document that holds nothing to show says why, and the one thing to
    // do about it.
    function drawProblem(row) {
        const box = el('docs-problem');
        const need = needOf(row);

        box.textContent = '';
        box.hidden = !need;

        if (!need) return;

        box.dataset.state = row.state;

        const line = document.createElement('p');
        line.textContent = T('docs.p.' + (row.state === 'scan' && row.said ? row.said : row.state));
        box.appendChild(line);

        if (need.act) {
            const act = document.createElement('button');
            act.type = 'button';
            act.className = 'docs-btn docs-btn-main';
            act.textContent = need.act;
            act.addEventListener('click', () => recognise(row.path, act));
            box.appendChild(act);
        }

        // The technical part, for whoever wants it.
        const more = T('docs.d.' + (row.state === 'scan' && row.said ? row.said : row.state));

        if (more && !more.startsWith('docs.')) {
            const details = document.createElement('details');
            details.className = 'docs-details';

            const summary = document.createElement('summary');
            summary.textContent = T('nav2.details');

            const p = document.createElement('p');
            p.textContent = more;

            details.append(summary, p);
            box.appendChild(details);
        }
    }

    function drawText(row, lit) {
        const article = el('docs-text');
        const whole = el('docs-whole');

        article.textContent = '';

        if (!text || !text.passages) {
            whole.hidden = true;

            if (row.state === 'ready' || row.state === 'reading') {
                const p = document.createElement('p');
                p.className = 'docs-wait';
                p.textContent = T('docs.opening');
                article.appendChild(p);
            }

            return;
        }

        if (text.failed) {
            const p = document.createElement('p');
            p.className = 'docs-wait';
            p.textContent = text.failed;
            article.appendChild(p);

            return;
        }

        // On a phone an answer's places are shown on their own, the whole
        // document one press away.
        const onlyLit = narrow.matches && lit.size > 0 && !wholeShown;

        whole.hidden = !onlyLit;

        let page = -1;
        let firstLit = null;

        for (const p of text.passages) {
            if (onlyLit && !lit.has(p.n)) continue;

            if (p.page && p.page !== page && !onlyLit) {
                page = p.page;

                const head = document.createElement('h3');
                head.className = 'docs-page-head';
                head.textContent = T('docs.pageHead', { n: p.page });
                article.appendChild(head);
            }

            const para = document.createElement('div');
            para.className = 'docs-passage';
            para.dataset.n = String(p.n);

            // The lines as the reader laid them out, joined again into
            // paragraphs: a PDF breaks a sentence at the end of each line.
            for (const block of paragraphs(p.text)) {
                const line = document.createElement('p');
                line.textContent = block;
                para.appendChild(line);
            }

            if (lit.has(p.n)) {
                para.classList.add('is-lit');

                if (onlyLit && p.page) {
                    const where = document.createElement('span');
                    where.className = 'docs-lit-where';
                    where.textContent = T('sources.page', { n: p.page });
                    article.appendChild(where);
                }

                if (!firstLit) firstLit = para;
            }

            article.appendChild(para);
        }

        if (!text.passages.length) {
            const p = document.createElement('p');
            p.className = 'docs-wait';
            p.textContent = T('docs.n.empty');
            article.appendChild(p);
        }

        if (firstLit && !onlyLit) requestAnimationFrame(() => firstLit.scrollIntoView({ block: 'center' }));
    }

    function paragraphs(raw) {
        return String(raw || '').replace(/\f/g, '\n').split(/\n\s*\n/)
            .map((b) => b.split('\n').map((l) => l.trim()).filter(Boolean).join(' ').replace(/\s{2,}/g, ' '))
            .filter(Boolean);
    }

    async function recognise(path, button) {
        if (button) button.disabled = true;

        try {
            await post('/api/documents/recognise', { path });
            say('docs-drop-said', '');
        } catch (err) {
            say('docs-drop-said', err.status === 409 ? T('docs.oneAtATime') : String(err.message || err), 'bad');
        }

        refresh();
    }

    /* ---------- asking about it ---------- */

    // The answer, its numbers as marks that light their place in the text.
    function drawAnswer(data) {
        const box = el('docs-answer');
        const sources = data.sources || [];
        const known = new Map(sources.map((s) => [String(s.n), s]));
        const parts = String(data.reply || '').split(/\[(\d{1,3})\]/);

        box.textContent = '';

        parts.forEach((part, i) => {
            if (i % 2 === 0) {
                if (part) box.appendChild(document.createTextNode(part));

                return;
            }

            const s = known.get(part);

            if (!s) {
                box.appendChild(document.createTextNode(`[${part}]`));

                return;
            }

            const mark = document.createElement('button');
            mark.type = 'button';
            mark.className = 'docs-mark';
            mark.textContent = s.where === selected && s.page ? T('sources.page', { n: s.page }) : part.padStart(2, '0');
            mark.setAttribute('aria-label', T('sources.mark', { n: part }));
            mark.addEventListener('click', () => {
                if (s.where !== selected && s.where) {
                    select(s.where, sources);

                    return;
                }

                const para = el('docs-text').querySelector(`.docs-passage[data-n="${s.passage}"]`)
                    || el('docs-text').querySelector('.docs-passage.is-lit');

                if (para) para.scrollIntoView({ block: 'center' });
            });
            box.appendChild(mark);
        });

        box.hidden = false;
        el('docs-answer-label').hidden = false;
    }

    async function ask(event) {
        event.preventDefault();

        const box = el('docs-question');
        const question = (box.value || '').trim();

        if (!question || !selected || asking) return;

        if (!window.pnAsk || (window.pnBusy && window.pnBusy())) {
            say('docs-ask-said', T('docs.busy'), 'bad');

            return;
        }

        asking = true;
        el('docs-send').disabled = true;

        const asked = el('docs-asked');
        asked.textContent = question;
        asked.hidden = false;
        el('docs-answer').hidden = true;
        el('docs-answer-label').hidden = true;
        say('docs-ask-said', T('docs.thinking'));

        const path = selected;

        try {
            // The question first, so the conversation is named by it.
            const data = await window.pnAsk(question + '\n' + T('att.line', { path }));

            if (selected !== path) return;

            if (!data) {
                say('docs-ask-said', T('docs.notAnswered'), 'bad');

                return;
            }

            box.value = '';
            cited = data.sources || [];
            say('docs-ask-said', T('docs.kept'));
            drawAnswer(data);
            drawSelected();
        } finally {
            asking = false;
            el('docs-send').disabled = false;
        }
    }

    /* ---------- adding ---------- */

    async function addFiles(files) {
        const list = Array.from(files || []);

        if (!list.length) return;

        const form = new FormData();

        for (const f of list) form.append('file', f, f.name);

        say('docs-drop-said', T('docs.adding', { n: list.length }));

        try {
            const out = await post('/api/documents/add', form, true);
            const words = [];

            if (out.added && out.added.length) words.push(T('docs.added', { what: out.added.length === 1 ? out.added[0] : documents(out.added.length) }));
            if (out.refused && out.refused.length) words.push(T('docs.refused', { names: out.refused.map((r) => r.name).join(', ') }));

            say('docs-drop-said', words.join(' '), out.refused && out.refused.length ? 'bad' : 'ok');
        } catch (err) {
            say('docs-drop-said', String(err.message || err), 'bad');
        }

        refresh();
    }

    // A folder dropped from a file manager comes with its address: watched
    // as a place. Files come as files.
    function droppedFolders(event) {
        const items = Array.from((event.dataTransfer && event.dataTransfer.items) || []);
        const folders = [];

        for (const item of items) {
            const entry = item.webkitGetAsEntry ? item.webkitGetAsEntry() : null;

            if (entry && entry.isDirectory) folders.push(entry.name);
        }

        if (!folders.length) return null;

        const uris = (event.dataTransfer.getData('text/uri-list') || '').split(/\r?\n/)
            .filter((u) => u.startsWith('file://'))
            .map((u) => { try { return decodeURIComponent(new URL(u).pathname); } catch { return ''; } })
            .filter(Boolean);

        return { folders, uris };
    }

    async function addFolder(path) {
        say('docs-folder-said', T('sys.looking'));

        try {
            const done = await post('/api/places', { path, kind: 'documents' });

            say('docs-folder-said', done.counted && done.waiting
                ? T('docs.folderCounted', { name: done.name, n: done.waiting })
                : T('docs.folderAdded', { name: done.name }), 'ok');

            el('docs-folder-path').value = '';
            folderRow(false);
        } catch (err) {
            say('docs-folder-said', String(err.message || err), 'bad');
        }

        refresh();
    }

    function folderRow(open) {
        el('docs-folder-row').hidden = !open;
        el('docs-add-folder').setAttribute('aria-expanded', String(open));

        if (open) el('docs-folder-path').focus();
    }

    /* ---------- wiring ---------- */

    el('docs-add-folder').addEventListener('click', () => folderRow(el('docs-folder-row').hidden));
    el('docs-folder-cancel').addEventListener('click', () => { folderRow(false); el('docs-add-folder').focus(); });
    el('docs-folder-add').addEventListener('click', () => {
        const path = (el('docs-folder-path').value || '').trim().replace(/^"(.*)"$/, '$1');

        if (!path) {
            say('docs-folder-said', T('sys.typeFolder'), 'bad');

            return;
        }

        addFolder(path);
    });
    el('docs-folder-path').addEventListener('keydown', (e) => {
        if (e.key === 'Enter') { e.preventDefault(); el('docs-folder-add').click(); }
        if (e.key === 'Escape') { e.preventDefault(); folderRow(false); el('docs-add-folder').focus(); }
    });

    const drop = el('docs-drop');

    drop.addEventListener('click', () => el('docs-file').click());
    el('docs-file').addEventListener('change', (e) => {
        addFiles(e.target.files);
        e.target.value = '';
    });

    for (const name of ['dragenter', 'dragover']) {
        drop.addEventListener(name, (e) => {
            e.preventDefault();
            drop.classList.add('is-over');
        });
    }

    drop.addEventListener('dragleave', () => drop.classList.remove('is-over'));
    drop.addEventListener('drop', (e) => {
        e.preventDefault();
        drop.classList.remove('is-over');

        const folders = droppedFolders(e);

        if (folders) {
            if (folders.uris.length === 1) addFolder(folders.uris[0]);
            else say('docs-drop-said', T('docs.folderByPath'), 'bad');

            return;
        }

        addFiles(e.dataTransfer && e.dataTransfer.files);
    });

    el('docs-pause').addEventListener('click', async () => {
        const paused = !(view && view.paused);

        try {
            await post('/api/documents/pause', { paused });
            say('docs-drop-said', T(paused ? 'docs.pausedSaid' : 'docs.resumedSaid'), 'ok');
        } catch (err) {
            say('docs-drop-said', String(err.message || err), 'bad');
        }

        refresh();
    });

    el('docs-again').addEventListener('click', async () => {
        try {
            const wasPaused = !!(view && view.paused);
            const out = await post('/api/documents/again', {});
            const words = [out.again ? T('docs.againSome', { n: out.again }) : T('docs.againNone')];

            // Reading again lifts a pause: said, not done quietly.
            if (wasPaused) words.push(T('docs.resumedSaid'));

            say('docs-drop-said', words.join(' '), 'ok');
        } catch (err) {
            say('docs-drop-said', String(err.message || err), 'bad');
        }

        refresh();
    });

    el('docs-search').addEventListener('input', () => {
        shownRows = PAGE;

        if (!(el('docs-search').value || '').trim()) {
            found = null;
            say('docs-drop-said', '');
        }

        draw();
    });
    el('docs-search').addEventListener('keydown', (e) => {
        if (e.key === 'Enter') {
            e.preventDefault();
            search();
        }
    });

    el('docs-more').addEventListener('click', () => {
        shownRows += PAGE;
        draw();
    });

    el('docs-show').addEventListener('click', () => {
        if (selected && window.pnOpenSource) window.pnOpenSource(selected, false, el('docs-show'));
    });
    el('docs-ask-open').addEventListener('click', () => el('docs-question').focus());
    el('docs-ask').addEventListener('submit', ask);
    el('docs-question').addEventListener('keydown', (e) => {
        if (e.key === 'Enter' && !e.shiftKey) {
            e.preventDefault();
            el('docs-ask').requestSubmit();
        }
    });
    el('docs-whole').addEventListener('click', () => {
        wholeShown = true;
        drawSelected();
    });

    // Read when shown, and every few seconds while it is (pace.js slows
    // the interval when nobody touches the page, and holds it at rest).
    let timer = null;

    function watch() {
        const open = !section.hidden;

        if (open && !timer) {
            refresh();
            timer = setInterval(() => { if (!section.hidden && !document.hidden) refresh(); }, 5000);
        } else if (!open && timer) {
            clearInterval(timer);
            timer = null;
        }
    }

    if (window.MutationObserver) {
        new MutationObserver(watch).observe(section, { attributes: true, attributeFilter: ['hidden'] });
    }

    watch();

    window.addEventListener('pn-language', () => {
        draw();
        drawSelected();
    });

    // For the walk and tests.
    window.pnDocs = { refresh, select, state: () => ({ view, selected, cited }) };
})();
