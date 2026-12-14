/*
 * The screen a device sees before it has been let in.
 *
 * Without this, an unpaired phone loads the whole interface and every single
 * request in it fails quietly: nine panels of dashes and spinners, which
 * reads as a broken program rather than as a locked door. A locked door should
 * look like a locked door.
 *
 * Loaded before everything else and checks once. On this computer the check
 * passes immediately and nothing here ever runs again.
 *
 * Since interface 2.0 step 12 the phone usually arrives by the QR code on
 * the computer's screen: the link in it carries the pairing code after
 * "#pair=". That part of an address is sent to nobody. It is read here,
 * put in the code field, and taken out of the address bar at once; the
 * person still presses "Pair it" (nothing is claimed by itself). After
 * pairing the page says what the phone is connected to and what is left to
 * do, and only what is true today: notifications, approval from the lock
 * screen, the microphone on the phone and scanning inside this page come
 * with the phone app, and the page says so.
 */
(function () {
    'use strict';

    /*
     * In the language of the page, which on a device not yet let in is the
     * browser's own: the assistant cannot be asked before the code is typed.
     */
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);

    /*
     * The code from the link, taken before anything else runs and out of
     * the address bar with it: whatever happens next, the code is not left
     * where the next person to hold the phone reads it, and not in a
     * bookmark or a shared link.
     */
    const fromLink = (function () {
        let code = '';

        try {
            const m = /^#pair=([A-Za-z0-9]{4,12})$/.exec(window.location.hash || '');

            if (!m) return '';

            code = m[1].toUpperCase();
            window.history.replaceState(null, '', window.location.pathname + window.location.search);
        } catch (err) {
            // An address that cannot be rewritten: the code is still used once.
        }

        return code;
    })();

    /*
     * What the assistant says to this device: '' when it is let in (or
     * cannot be reached, which the rest of the page says better),
     * 'stranger' when it is not paired, 'waiting' when it is paired and the
     * computer does not answer on the network yet.
     */
    async function standing() {
        try {
            const res = await fetch('/api/status');

            if (res.status === 401) return 'stranger';

            if (res.status === 403) {
                const body = await res.json().catch(() => ({}));

                if (body && body.reach === 'here') return 'waiting';
            }

            return '';
        } catch (err) {
            return '';
        }
    }

    function make(tag, cls, key, vars) {
        const e = document.createElement(tag);

        if (cls) e.className = cls;

        if (key) {
            e.textContent = T(key, vars);

            // Said again in the other language when it is switched, where
            // the words take nothing from the device.
            if (!vars) e.dataset.i18n = key;
        }

        return e;
    }

    function field(label, id, placeholder) {
        const wrap = document.createElement('label');
        wrap.className = 'field';
        wrap.htmlFor = id;

        wrap.appendChild(make('span', '', label));

        const input = document.createElement('input');
        input.type = 'text';
        input.id = id;
        input.autocomplete = 'off';
        input.placeholder = placeholder.includes('.') ? T(placeholder) : placeholder;
        if (placeholder.includes('.')) input.dataset.i18nPlaceholder = placeholder;
        wrap.appendChild(input);

        return wrap;
    }

    // The frame both screens stand in: the name, the language, a card.
    function screen() {
        const page = document.createElement('div');
        page.className = 'pairing';

        const top = make('div', 'pairing-top');
        const brand = make('span', 'pairing-brand');

        const mark = make('span', 'pairing-mark');
        mark.textContent = 'PN';
        mark.setAttribute('aria-hidden', 'true');

        brand.appendChild(mark);
        brand.appendChild(make('span', '', 'pairp.brand'));

        const lang = make('div', 'fp-lang');
        lang.setAttribute('role', 'group');
        lang.dataset.i18nLabel = 'first.language';
        lang.setAttribute('aria-label', T('first.language'));

        for (const [code, label] of [['bg', 'БГ'], ['en', 'EN']]) {
            const b = document.createElement('button');
            b.type = 'button';
            b.lang = code;
            b.textContent = label;

            // i18n.js listens for these wherever they are.
            b.dataset.languageChoice = code;
            b.setAttribute('aria-pressed', String((window.pnLang ? window.pnLang() : 'en') === code));
            lang.appendChild(b);
        }

        top.appendChild(brand);
        top.appendChild(lang);

        const card = make('div', 'card pairing-card');

        page.appendChild(top);
        page.appendChild(card);

        document.body.textContent = '';
        document.body.appendChild(page);

        return card;
    }

    /* ---------- step 2: the code ---------- */

    function show() {
        const card = screen();

        card.appendChild(make('p', 'pairing-step', 'pairp.step2'));

        const title = make('h2', '', 'pairp.title');
        title.id = 'pairing-title';
        card.appendChild(title);

        card.appendChild(make('p', 'note', 'pairp.how'));
        card.appendChild(make('p', 'note', fromLink ? 'pairp.filled' : 'pairp.type'));

        card.appendChild(field('reach.deviceName', 'claim-name', 'reach.deviceNameHint'));
        card.appendChild(field('reach.codeHere', 'claim-code', 'ABC 234'));

        const code = document.getElementById('claim-code');

        if (fromLink) code.value = fromLink.slice(0, 3) + ' ' + fromLink.slice(3);

        const go = make('button', 'task-button pairing-go', 'reach.pairIt');
        go.type = 'button';
        card.appendChild(go);

        const said = make('p', 'note pairing-said');
        said.setAttribute('role', 'status');
        said.setAttribute('aria-live', 'polite');
        card.appendChild(said);

        // Not here, and said so: a page opened by an address in the home
        // network may not use the camera, the phone's own camera app may.
        card.appendChild(make('p', 'note pairing-quiet', 'pairp.camera'));

        let busy = false;

        async function claim() {
            if (busy) return;

            const typed = code.value.trim();

            if (!typed) {
                said.textContent = T('reach.typeCode');
                return;
            }

            busy = true;
            said.textContent = T('reach.pairing');

            try {
                const res = await fetch('/api/pair/claim', {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({
                        code: typed,
                        name: document.getElementById('claim-name').value.trim()
                    })
                });

                const body = await res.json().catch(() => ({}));

                if (!res.ok) {
                    said.textContent = body.error ? T('reach.failedWhy', { why: body.error }) : T('reach.failed');
                    return;
                }

                connected(body);
            } catch (err) {
                said.textContent = T('reach.failedWhy', { why: err.message });
            } finally {
                busy = false;
            }
        }

        go.addEventListener('click', claim);

        code.addEventListener('keydown', (e) => {
            if (e.key === 'Enter') { e.preventDefault(); claim(); }
        });

        (fromLink ? document.getElementById('claim-name') : code).focus();
    }

    /* ---------- step 3: this phone ---------- */

    function row(card, name, sub, vars, cls) {
        const r = make('div', 'pairing-row' + (cls ? ' ' + cls : ''));

        r.appendChild(make('strong', 'pairing-row-name', name, vars));
        r.appendChild(make('span', 'pairing-row-sub', sub));
        card.appendChild(r);

        return r;
    }

    /*
     * Connected. told is the answer to the claim ({ computer, open, can }),
     * or nothing when the page was opened later by a phone already paired
     * that the computer does not answer yet.
     */
    function connected(told) {
        const card = screen();
        const info = told || {};
        let open = !!info.open;

        // The rows that name the computer are written here, so they are
        // written again in the other language.
        redraw = () => connected(Object.assign({}, info, { open }));

        card.appendChild(make('p', 'pairing-step', 'pairp.step3'));

        const title = make('h2', '', 'pairp.doneTitle');
        title.id = 'pairing-title';
        title.tabIndex = -1;
        card.appendChild(title);

        card.appendChild(make('p', 'note', info.can === 'full' ? 'pairp.doneLeadFull' : 'pairp.doneLead'));

        // Encrypted is said only when it is: a device paired through the
        // computer's own plain address (a forwarded port) is not told so.
        const how = window.location.protocol === 'https:' ? 'pairp.connectedSub' : 'pairp.connectedSubPlain';
        const first = info.computer
            ? row(card, 'pairp.connectedTo', how, { computer: info.computer }, 'is-done')
            : row(card, 'pairp.connected', how, null, 'is-done');

        first.appendChild(make('span', 'pairing-done', 'pairp.done'));

        const left = row(card, 'pairp.leftName', 'pairp.leftSub', null, 'is-left');

        left.hidden = open;

        row(card, 'pairp.homeName', 'pairp.homeSub');
        row(card, 'pairp.netName', 'pairp.netSub');
        row(card, 'pairp.memoryName', 'pairp.memorySub');

        // What a phone app would bring and this page does not have.
        card.appendChild(make('p', 'note pairing-quiet', 'pairp.notYet'));

        const go = make('button', 'task-button pairing-go', 'pairp.go');
        go.type = 'button';
        card.appendChild(go);

        const said = make('p', 'note pairing-said');
        said.setAttribute('role', 'status');
        said.setAttribute('aria-live', 'polite');
        card.appendChild(said);

        go.addEventListener('click', async () => {
            said.textContent = T('pairp.asking');

            let res = null;

            try {
                res = await fetch('/api/status');
            } catch (err) {
                res = null;
            }

            if (res && res.ok) {
                window.location.reload();
                return;
            }

            open = false;
            left.hidden = false;
            said.textContent = T('pairp.notOpenYet');
        });

        title.focus();
    }

    let redraw = null;

    window.addEventListener('pn-language', () => { if (redraw) redraw(); });

    async function check() {
        const how = await standing();

        if (how === 'stranger') show();
        if (how === 'waiting') connected(null);
    }

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', check);
    } else {
        check();
    }
})();
