/*
 * A model being downloaded, as a card (interface 2.0 step 12): how far it
 * is, how long it still takes when that was measured, Pause and Continue,
 * and the numbers behind Details. Shown on the first run's screen and in
 * Settings, and only while a download really exists (/api/pulls): one
 * under way, one paused, or one that did not finish.
 *
 * A pause stops the asking; what has arrived is kept by Ollama, and
 * Continue asks for the same model again, which carries on from there
 * (server/pulls.go). Nothing here estimates: the time left is the server's,
 * from bytes it counted, or it is not said.
 *
 * Read only while a place that shows it is on the screen. Drawn with
 * textContent only.
 */
(function () {
    'use strict';

    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : false);

    const places = [];
    const opened = {};

    let pulls = [];
    let timer = null;
    let said = '';

    function make(tag, cls, text) {
        const e = document.createElement(tag);

        if (cls) e.className = cls;
        if (text !== undefined) e.textContent = text;

        return e;
    }

    // Bytes as a person reads them, with the decimal sign of the language.
    function size(bytes) {
        const units = [['GB', 1e9], ['MB', 1e6], ['kB', 1e3]];

        for (const [unit, by] of units) {
            if (bytes >= by) {
                const n = (bytes / by).toFixed(1);

                return (bg() ? n.replace('.', ',') : n) + ' ' + unit;
            }
        }

        return bytes + ' B';
    }

    function leftWords(seconds) {
        if (seconds < 60) return T('dl.leftUnder');

        const minutes = Math.round(seconds / 60);

        if (minutes < 60) return minutes === 1 ? T('dl.leftOne') : T('dl.leftMany', { n: minutes });

        const hours = Math.round(minutes / 60);

        return hours === 1 ? T('dl.leftHour') : T('dl.leftHours', { n: hours });
    }

    function stateWords(p) {
        if (p.failed) return T('dl.failed', { n: p.percent });
        if (p.paused) return T('dl.paused', { n: p.percent });

        // A percent is written the same in both languages.
        const percent = p.percent + ' %';

        return typeof p.seconds_left === 'number' ? percent + ', ' + leftWords(p.seconds_left) : percent;
    }

    function card(p) {
        const box = make('section', 'dl-card');

        box.dataset.model = p.name;
        box.setAttribute('aria-label', T('dl.label', { name: p.name }));

        const main = make('div', 'dl-main');
        const head = make('div', 'dl-head');

        head.appendChild(make('span', 'dl-title', T('dl.title', { name: p.name })));
        head.appendChild(make('span', 'dl-state', stateWords(p)));
        main.appendChild(head);

        const bar = make('div', 'dl-bar');

        bar.setAttribute('role', 'progressbar');
        bar.setAttribute('aria-label', T('dl.label', { name: p.name }));
        bar.setAttribute('aria-valuemin', '0');
        bar.setAttribute('aria-valuemax', '100');
        bar.setAttribute('aria-valuenow', String(p.percent));

        const fill = make('div', 'dl-fill' + (p.paused || p.failed ? ' is-still' : ''));

        fill.style.width = p.percent + '%';
        bar.appendChild(fill);
        main.appendChild(bar);
        main.appendChild(make('span', 'dl-note', T('dl.once')));

        const acts = make('div', 'dl-acts');
        const still = p.paused || p.failed;
        const toggle = make('button', 'day-btn', T(still ? 'dl.continue' : 'dl.pause'));

        toggle.type = 'button';
        toggle.dataset.act = still ? 'continue' : 'pause';
        toggle.addEventListener('click', () => change(p.name, still));
        acts.appendChild(toggle);

        const more = make('button', 'day-btn', T('dl.details'));

        more.type = 'button';
        more.dataset.act = 'details';
        more.setAttribute('aria-expanded', opened[p.name] ? 'true' : 'false');
        more.addEventListener('click', () => {
            opened[p.name] = !opened[p.name];
            draw();
        });
        acts.appendChild(more);

        // One that stopped can be put away. What has arrived stays with
        // Ollama, so a download asked for later carries on from it.
        if (still) {
            const hide = make('button', 'day-btn', T('dl.hide'));

            hide.type = 'button';
            hide.dataset.act = 'hide';
            hide.addEventListener('click', () => change(p.name, 'forget'));
            acts.appendChild(hide);
        }

        box.appendChild(main);
        box.appendChild(acts);

        if (opened[p.name]) {
            const details = make('p', 'dl-details');

            details.textContent = [
                T('dl.model', { name: p.name }),
                p.total > 0 ? T('dl.bytes', { done: size(p.done), total: size(p.total) }) : T('dl.noSize'),
                T(p.failed ? 'dl.whyFailed' : (p.paused ? 'dl.whyPaused' : (typeof p.seconds_left === 'number' ? 'dl.whyMeasured' : 'dl.whyNoTime'))),
                p.failed || p.paused ? T('dl.whyHide') : '',
            ].filter(Boolean).join(' ');
            box.appendChild(details);
        }

        return box;
    }

    /*
     * Built again only when what a place shows has changed, and then
     * whoever was on one of a card's buttons with the keyboard is put back
     * on the same button: the cards are read every two seconds, and a
     * button that is replaced under somebody is a button they lose.
     */
    function draw() {
        const mark = JSON.stringify([pulls, opened, said, window.pnLang ? window.pnLang() : '']);

        for (const place of places) {
            const box = place.box();

            if (!box) continue;
            if (box.dataset.drawn === mark && (box.children.length > 0) === (pulls.length > 0)) continue;

            const at = document.activeElement;
            const held = at && at.closest ? at.closest('.dl-card') : null;
            const back = held && held.parentNode === box ? [held.dataset.model, at.dataset.act] : null;

            box.dataset.drawn = mark;
            box.textContent = '';
            box.hidden = pulls.length === 0;

            for (const p of pulls) box.appendChild(card(p));

            if (said && pulls.length) {
                const line = make('p', 'dl-said', said);

                line.setAttribute('role', 'alert');
                box.appendChild(line);
            }

            if (back) {
                const again = Array.from(box.querySelectorAll('.dl-card')).find((c) => c.dataset.model === back[0]);
                const acts = again ? Array.from(again.querySelectorAll('button')) : [];

                // The same button, or the one that took its place (Pause
                // becomes Continue).
                (acts.find((b) => b.dataset.act === back[1]) || acts[0])?.focus();
            }
        }
    }

    // Pause, continue (the same request that starts a download), or put
    // away a card of one that stopped.
    async function change(name, go) {
        said = '';

        try {
            const res = await fetch(go === 'forget' ? '/api/models/pull/forget' : (go ? '/api/models/pull' : '/api/models/pull/pause'), {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
                body: JSON.stringify({ name }),
            });
            const out = await res.json().catch(() => null);

            if (!res.ok) {
                said = window.pnDesk && window.pnDesk.refused(res.status, out)
                    ? T('desk.notHere')
                    : T('dl.notChanged', { why: (out && out.error) || String(res.status) });
            }
        } catch (err) {
            said = T('dl.notChanged', { why: err.message });
        }

        await read();
    }

    const shown = () => places.some((place) => {
        const box = place.box();

        return !!box && place.shown();
    });

    async function read() {
        try {
            const res = await fetch('/api/pulls', { headers: { Accept: 'application/json' } });

            if (res.ok) pulls = ((await res.json()) || {}).pulls || [];
        } catch (err) {
            // What was last read stays; the next look says more.
        }

        draw();
    }

    /*
     * Looked at while a place that shows it is on the screen: every two
     * seconds while something is coming, otherwise every ten, so a download
     * started elsewhere (a goal, another page) still appears.
     */
    function tick() {
        timer = null;

        const next = () => {
            const coming = pulls.some((p) => !p.paused && !p.failed);

            timer = setTimeout(tick, shown() && coming ? 2000 : 10000);
        };

        if (!shown()) {
            next();
            return;
        }

        read().then(next);
    }

    /*
     * watch(box, shown) adds a place the cards are drawn in: box() is its
     * element, shown() whether it is on the screen now.
     */
    function watch(box, isShown) {
        places.push({ box, shown: isShown });

        if (!timer) tick();
    }

    window.addEventListener('pn-language', draw);

    // Settings, where a model is asked for: its card stands over the list
    // while that screen is the one shown.
    function start() {
        if (!document.getElementById('prefs-downloads')) return;

        watch(() => document.getElementById('prefs-downloads'), () => {
            const view = document.querySelector('section.view[data-view="models"]');

            return !!view && !view.hidden && !document.hidden;
        });
    }

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
    else start();

    window.pnDownloads = { watch, look: read, card };
})();
