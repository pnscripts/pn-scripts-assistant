// What is still to download: server/localmodel.go.
(function () {
    'use strict';

    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : false);

    let now = null;
    let said = '';
    let timer = 0;
    let every = 0;

    function make(tag, cls, text) {
        const e = document.createElement(tag);

        if (cls) e.className = cls;
        if (text !== undefined) e.textContent = text;

        return e;
    }

    // up: a need is never understated.
    function gb(bytes, up) {
        const n = ((up ? Math.ceil(bytes / 1e8) : Math.round(bytes / 1e8)) / 10).toFixed(1);

        return (bg() ? n.replace('.', ',') : n) + ' GB';
    }

    const missing = () => (now && now.pieces) || [];

    function act(key, cls, off, where, vars) {
        const acts = make('div', 'dl-acts');
        const go = make('button', cls, T(key, vars));

        go.type = 'button';
        go.disabled = off;
        go.addEventListener('click', () => press(go, where));
        acts.appendChild(go);

        return acts;
    }

    function card() {
        const box = make('section', 'dl-card');
        const main = make('div', 'dl-main');
        const head = make('div', 'dl-head');

        if (now.running) {
            const name = now.now || missing().map((p) => p.name)[0];
            const title = name ? T('lm.coming', { name }) : T('lm.waiting');

            head.appendChild(make('span', 'dl-title', title));

            if (now.percent >= 0) head.appendChild(make('span', 'dl-state', now.percent + ' %'));

            main.appendChild(head);
            box.setAttribute('aria-label', title);
            box.appendChild(main);
            box.appendChild(act('lm.stop', 'day-btn', !!now.stopping, '/stop'));

            return box;
        }

        const none = now.cannot_answer;
        const title = T(now.silent ? 'lm.silent' : none ? 'lm.none' : 'lm.memory');

        box.setAttribute('aria-label', title);
        head.appendChild(make('span', 'dl-title', title));
        main.appendChild(head);
        main.appendChild(make('span', 'dl-note', T(none ? 'lm.noneWhat' : 'lm.memoryWhat')));

        if (now.silent) {
            box.appendChild(main);

            return box;
        }

        const parts = make('ul', 'dl-parts');

        for (const p of missing()) {
            parts.appendChild(make('li', '', T('lm.' + p.what, { name: p.name, size: p.bytes ? gb(p.bytes) : T('lm.sizeUnknown') })));
        }

        main.appendChild(parts);

        const short = now.enough === false;

        if (short || now.free) {
            main.appendChild(make('span', 'dl-note' + (short ? ' is-bad' : ''),
                T(short ? 'lm.short' : 'lm.room', { room: gb(now.room, true), free: gb(now.free) })));
        }

        if (said || now.failed) {
            const line = make('p', 'dl-said', said || T('lm.failedShort'));

            line.setAttribute('role', 'alert');
            main.appendChild(line);
        }

        box.appendChild(main);
        box.appendChild(act(missing().some((p) => !p.bytes) ? 'lm.getAtLeast' : 'lm.get', 'day-btn day-btn-main', short, '',
            { size: gb(now.total) }));

        return box;
    }

    function draw() {
        const mark = JSON.stringify([now, said, bg()]);

        for (const [id, needed] of [['prefs-local', missing().length > 0 || !!now && now.running], ['cc-local', !!now && now.cannot_answer]]) {
            const box = document.getElementById(id);

            if (!box || box.dataset.drawn === mark) continue;

            const held = !!document.activeElement && box.querySelector('button') === document.activeElement;

            box.dataset.drawn = mark;
            box.textContent = '';
            box.hidden = !needed;

            if (!needed) continue;

            box.appendChild(card());

            if (held) box.querySelector('button')?.focus();
        }
    }

    async function press(button, where) {
        button.disabled = true;
        said = '';

        try {
            const res = await fetch('/api/models/local' + where, { method: 'POST', headers: { Accept: 'application/json' } });
            const out = await res.json().catch(() => null);

            if (res.ok) now = out;
            else {
                const refused = window.pnPrograms && window.pnPrograms.refusedSaying;

                said = refused ? refused(res.status, out, 'rt.atTheComputer', 'lm.notStarted') : T('lm.notStarted');
            }
        } catch (err) {
            said = T('lm.notStarted');
        }

        button.disabled = false;
        draw();
        tick();
    }

    async function read() {
        try {
            const res = await fetch('/api/models/local', { headers: { Accept: 'application/json' } });

            now = res.ok ? await res.json() : null;
        } catch (err) {
        }

        draw();
    }

    // pace.js holds an interval while the page rests.
    function tick() {
        return read().then(() => {
            const wanted = now && now.running ? 2000 : now && now.silent ? 5000 : (missing().length ? 15000 : 60000);

            if (wanted === every) return;

            clearInterval(timer);
            every = wanted;
            timer = setInterval(tick, every);
        });
    }

    window.addEventListener('pn-language', draw);

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', tick);
    else tick();

    window.pnLocalModel = { look: read };
})();
