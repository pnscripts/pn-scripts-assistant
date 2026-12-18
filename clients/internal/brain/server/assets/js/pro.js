/*
 * The Pro card under Settings (GET /api/pro, server/pro.go, package pro,
 * ADR 0010): whether PN Scripts Assistant Pro is active on this computer,
 * the ways to get it, and the licence key typed, checked and removed.
 *
 * The checkout is Freemius's page, opened in the person's own browser: in
 * the window through the server (the window cannot follow a link itself),
 * on a device elsewhere in that device's browser. A key is typed in the
 * window only; the server refuses it from anywhere else. The card shows
 * the end of a key, never a key. Drawn with textContent only.
 */
(function () {
    'use strict';

    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    // A word picked by what the server named (a state's reason, a way to
    // pay): every one of them is held by pro_page_test.go.
    const named = (group, name) => T(group + name);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : document.documentElement.lang === 'bg');
    const here = () => !!(window.pnDesk && window.pnDesk.here());

    const card = el('pro-card');
    if (!card) return;

    let data = null;
    let busy = false;

    function say(text, bad) {
        const n = el('pro-said');

        n.textContent = text || '';
        n.hidden = !text;
        n.classList.toggle('is-bad', !!bad);
    }

    function day(iso) {
        if (!iso || iso.startsWith('0001-')) return '';

        const d = new Date(iso);
        if (isNaN(d)) return '';

        return d.toLocaleDateString(bg() ? 'bg-BG' : 'en-GB', { day: 'numeric', month: 'long', year: 'numeric' });
    }

    // A sentence that ends in a date: a Bulgarian date ends in its own „г.“,
    // which is also the full stop of the sentence („до 24 януари 2027 г.“,
    // never „г..“).
    function endsInDate(key, date) {
        return T(key, { date }).replace(/\.\.$/, '.');
    }

    // The line that says where the licence stands.
    function stateLine(v) {
        switch (v.state) {
            case 'active':
                return v.lifetime ? T('pro.s.lifetime') : endsInDate('pro.s.active', day(v.expires));
            case 'offline':
                return endsInDate('pro.s.offline', day(v.grace_until));
            case 'check':
                return named('pro.why.', v.why || 'stale');
            case 'ended':
                return named('pro.ended.', v.why || 'refused');
            case 'elsewhere':
                return T('pro.s.elsewhere');
            default:
                return T('pro.s.free');
        }
    }

    function draw() {
        if (!data) return;

        const v = data;
        const hasKey = v.state !== 'free' && !(v.state === 'check' && v.why === 'damaged' && !v.key_end);
        const window_ = here();

        el('pro-badge').hidden = !v.pro;
        el('pro-state').textContent = stateLine(v) + (v.test ? ' ' + T('pro.s.test') : '');
        el('pro-state').classList.toggle('is-on', !!v.pro);

        // Which key this is, by its end: where one is in force or needs a
        // check. Never the key, which the server does not send.
        const end = hasKey && v.key_end ? T('pro.keyEnd', { end: v.key_end }) : '';

        el('pro-key-end').textContent = end;
        el('pro-key-end').hidden = !end;

        // Buying: whenever Pro is not active here.
        el('pro-buy-box').hidden = !!v.pro;
        el('pro-buy').replaceChildren(...(v.buy || []).map((b) => {
            const btn = document.createElement('button');

            btn.type = 'button';
            btn.className = 'day-btn' + (b.cycle === 'annual' ? ' day-btn-main' : '');
            btn.textContent = named('pro.cycle.', b.cycle);
            btn.addEventListener('click', () => open(b.cycle, b.link));

            return btn;
        }));

        // The key: typed when there is none in force, in the window only.
        const needsKey = !v.pro && (v.state === 'free' || v.state === 'ended' || v.state === 'elsewhere' || !hasKey);
        el('pro-key-form').hidden = !(needsKey && window_);
        el('pro-manage').hidden = !(hasKey && window_);
        el('pro-check').hidden = v.state === 'ended' || v.state === 'elsewhere';
        el('pro-away').hidden = window_;

        if (el('pro-manage').hidden) el('pro-remove-ask').hidden = true;
    }

    async function load() {
        try {
            const res = await fetch('/api/pro');
            if (!res.ok) return;

            data = await res.json();
            draw();
        } catch (_) {
            // The settings screen says when it cannot be read; the card waits.
        }
    }

    // A post of a licence step; the card is drawn from what came back.
    async function post(path, body) {
        const res = await fetch(path, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body || {}),
        });
        const out = await res.json().catch(() => ({}));

        if (res.ok) {
            data = out;
            draw();

            return { ok: true, out };
        }

        if (out && out.pro) {
            data = out.pro;
            draw();
        }

        const refusal = window.pnDesk && window.pnDesk.refusedSaying ? window.pnDesk.refusedSaying(res.status, out) : '';
        const why = out && out.why ? named('pro.err.', out.why) : '';

        return { ok: false, why: out && out.why, text: refusal || (why && why !== 'pro.err.' + out.why ? why : T('pro.err.failed')) };
    }

    async function act(work) {
        if (busy) return;

        busy = true;
        card.setAttribute('aria-busy', 'true');

        try {
            await work();
        } finally {
            busy = false;
            card.removeAttribute('aria-busy');
        }
    }

    function open(what, link) {
        if (!here()) {
            if (link) window.open(link, '_blank', 'noopener,noreferrer');

            return;
        }

        act(async () => {
            const got = await post('/api/pro/open', { what });

            say(got.ok ? T('pro.opened') : got.text, !got.ok);
            if (got.ok) load();
        });
    }

    el('pro-key-form').addEventListener('submit', (e) => {
        e.preventDefault();

        const key = el('pro-key').value.trim();
        if (!key) {
            say(T('pro.err.format'), true);

            return;
        }

        say(T('pro.activating'));

        act(async () => {
            const got = await post('/api/pro/activate', { key });

            if (got.ok) {
                el('pro-key').value = '';
                say(T('pro.activated'));
            } else {
                say(got.text, true);
            }
        });
    });

    el('pro-check').addEventListener('click', () => {
        say(T('pro.checking'));

        act(async () => {
            const got = await post('/api/pro/check');

            say(got.ok ? T('pro.checked') : got.text, !got.ok);
        });
    });

    el('pro-account').addEventListener('click', () => open('account', data && data.account));

    el('pro-remove').addEventListener('click', () => {
        el('pro-remove-ask').hidden = false;
        el('pro-forget').hidden = true;
        el('pro-remove-what').textContent = T('pro.removeWhat');
        say('');
    });

    el('pro-remove-no').addEventListener('click', () => {
        el('pro-remove-ask').hidden = true;
    });

    function remove(forget) {
        act(async () => {
            const got = await post('/api/pro/remove', { forget });

            if (got.ok) {
                el('pro-remove-ask').hidden = true;
                say(got.out.freed ? T('pro.removed') : T('pro.removedHere'));

                return;
            }

            // Freemius could not be reached: its place is not freed. Say so,
            // and offer to remove it here anyway.
            if (got.why === 'offline') {
                el('pro-remove-what').textContent = T('pro.removeOffline');
                el('pro-forget').hidden = false;
            }

            say(got.text, true);
        });
    }

    el('pro-remove-yes').addEventListener('click', () => remove(false));
    el('pro-forget').addEventListener('click', () => remove(true));

    // Read when Settings is opened, and drawn again in the other language.
    document.querySelector('.nav-item[data-view="models"]')?.addEventListener('click', () => load());
    window.addEventListener('pn-language', draw);

    load();

    // For the tests in node, and for the Automatic tasks screen to bring
    // the card into view.
    window.pnPro = {
        load,
        draw,
        stateLine,
        show() {
            const item = document.querySelector('.nav-item[data-view="models"]');
            if (item) item.click();

            load().then(() => card.scrollIntoView({ block: 'start' }));
        },
        get data() { return data; },
    };
})();
