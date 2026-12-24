/*
 * The Settings screen (interface 2.0, step 9; GET /api/preferences,
 * brain/settingsscreen.go): the few settings most people change, in plain
 * words.
 *
 *   - the model that answers a conversation, as cards: whether it fits this
 *     computer, how quick it will be, how large it is; the names behind
 *     Details, with the older lists of models;
 *   - privacy as two switches over the program's three modes, and how much
 *     it asks;
 *   - its voice: what it answers to, who it sounds like, how fast it speaks;
 *   - the phone: the paired devices, and the way to connecting one.
 *
 * Every change is posted with fetch to the route that already guards it, so
 * desk.js adds the window's key. What lets the assistant do more (privacy
 * opened, asking less) is refused by the server to anything but the window;
 * a page that is not the window (a device elsewhere, a browser) is shown
 * what is set on the computer and no switch for it, and a paired device may
 * take itself away. Drawn with textContent only: the names of models and
 * devices are not this page's.
 */
(function () {
    'use strict';

    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : document.documentElement.lang === 'bg');
    const here = () => !!(window.pnDesk && window.pnDesk.here());

    let data = null;
    let failed = false;
    let pullTimer = null;

    // What is open on the page, kept while it is drawn again.
    const open = { names: false, more: false, wake: false, cloud: false, me: false, off: '' };

    // The line it says to be heard, in the voice's own language.
    const SAMPLE = { bg: 'Здравейте. Така звучи гласът ми.', en: window.pnEnglish ? window.pnEnglish('prefs.sample') : '' };

    // The bars of the picture beside "Try the voice": a picture, not a meter.
    const BARS = [6, 12, 20, 30, 18, 26, 40, 22, 14, 34, 28, 16, 10, 24, 36, 20, 12, 8, 16, 26, 18, 10, 6, 4];

    function node(tag, className, text) {
        const n = document.createElement(tag);

        if (className) n.className = className;
        if (text !== undefined) n.textContent = text;

        return n;
    }

    function button(label, className, run) {
        const b = node('button', 'day-btn ' + (className || ''), label);

        b.type = 'button';
        b.addEventListener('click', run);

        return b;
    }

    function say(id, text, bad) {
        const n = el(id);
        if (!n) return;

        n.textContent = text || '';
        n.hidden = !text;
        n.classList.toggle('is-bad', !!bad);
    }

    function number(n, digits) {
        return Number(n || 0).toLocaleString(bg() ? 'bg-BG' : 'en-GB', { minimumFractionDigits: digits, maximumFractionDigits: digits });
    }

    function goTo(view) {
        const item = document.querySelector(`.nav-item[data-view="${view}"]`);
        if (item) item.click();
    }

    function pressed(group, attr, value) {
        for (const b of group.querySelectorAll('button')) {
            b.setAttribute('aria-pressed', String(b.getAttribute(attr) === value));
        }
    }

    async function send(path, body, method) {
        const res = await fetch(path, {
            method: method || 'POST',
            headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
            body: method === 'DELETE' ? undefined : JSON.stringify(body || {}),
        });
        const out = await res.json().catch(() => null);

        if (!res.ok) {
            const refusal = window.pnDesk && window.pnDesk.refusedSaying ? window.pnDesk.refusedSaying(res.status, out) : '';

            // The server's own sentence is English: said as it is on an
            // English page, and in the page's words otherwise (a voice of a
            // kind that is not installed has its own; the rest "not done").
            let own = !bg() && out && out.error ? out.error : T('prefs.notDone');

            if (res.status === 404 && path === '/api/voice/sex') own = T('prefs.noKind');
            const err = new Error(refusal || (res.status === 403 ? T('prefs.atComputer') : own));

            err.status = res.status;

            throw err;
        }

        return out && out.data !== undefined ? out.data : out;
    }

    // One change: said while it is made, the screen read again after it.
    // shared: the older form under Details holds the same setting.
    async function change(saidAt, path, body, method, shared) {
        say(saidAt, '');

        try {
            const out = await send(path, body, method);

            await load();

            // The older form under Details holds privacy and the wake word
            // too: it is told of those, so it does not save back what it
            // showed before. Told of nothing else, so that what somebody
            // began to type there is not taken away by a press up here.
            if (shared) window.dispatchEvent(new CustomEvent('pn-prefs-changed'));

            return out;
        } catch (err) {
            await load();
            say(saidAt, err.message, true);

            return null;
        }
    }

    /* ---------- the model ---------- */

    function machineWords(m) {
        if (m.memory_unread) return m.accelerated && m.card_gb > 0
            ? T('prefs.machineUnreadCard', { card: T('prefs.machineCard', { n: m.card_gb }) }) : T('prefs.machineUnread');

        if (m.accelerated && m.card_gb > 0) return T('prefs.machine', { n: m.memory_gb, card: T('prefs.machineCard', { n: m.card_gb }) });

        return T('prefs.machineNoCard', { n: m.memory_gb });
    }

    function cardTitle(c) {
        if (c.recommended) return T('prefs.m.recommended');

        return T({ inuse: 'prefs.m.current', light: 'prefs.m.light', large: 'prefs.m.large' }[c.kind] || 'prefs.m.other');
    }

    function cardLine(c) {
        const parts = [];

        if (c.speed) parts.push(T('prefs.m.speed', { speed: T('prefs.m.' + c.speed) }));
        if (c.installed && c.disk_gb) parts.push(T('prefs.m.disk', { n: number(c.disk_gb, 1) }));
        else if (c.needs_gb) parts.push(T('prefs.m.needs', { n: number(c.needs_gb, 1) }));

        return parts.join(' · ');
    }

    function drawModels() {
        const list = el('prefs-models');
        const window_ = here();

        el('prefs-machine').textContent = machineWords(data.machine || {});
        list.replaceChildren();

        const talk = data.talk || {};
        let note = '';

        if (talk.where === 'key') note = T('prefs.m.byService', { service: talk.service || '' });
        else if (talk.where === 'blocked') note = T('prefs.m.blocked', { service: talk.service || '' });
        if (data.models_stopped) note = T('prefs.m.stopped');

        if (!note && (data.machine || {}).memory_unread) note = T('prefs.m.unread');

        // A graphics card is known only by what was seen on it so far.
        if (!note && !(data.machine || {}).accelerated && (data.models || []).some((c) => c.fit === 'slow')) note = T('prefs.m.cardNote');
        if (!note && (data.models || []).some((c) => c.unsure)) note = T('prefs.m.cardSeen', { n: (data.machine || {}).card_gb || 0 });

        const noteAt = el('prefs-model-note');

        noteAt.textContent = note;
        noteAt.hidden = !note;
        noteAt.classList.toggle('is-warn', !!data.models_stopped || talk.where === 'blocked');

        for (const c of data.models || []) {
            const li = node('li', 'prefs-mcard' + (c.in_use ? ' is-on' : ''));
            const top = node('div', 'prefs-mcard-top');
            const words = node('span', 'prefs-text');

            words.appendChild(node('span', 'prefs-mcard-name', cardTitle(c)));
            if (c.fit) words.appendChild(node('span', 'prefs-fit is-' + c.fit, T('prefs.m.fit.' + c.fit)));
            else if (c.unsure) words.appendChild(node('span', 'prefs-fit is-unsure', T('prefs.m.unsure')));
            top.appendChild(words);

            if (c.in_use) {
                top.appendChild(node('span', 'prefs-inuse', T('prefs.m.inUse')));
            } else if (c.pulling) {
                top.appendChild(node('span', 'prefs-pulling', T('prefs.m.pulling')));
            } else if (window_ && c.installed) {
                top.appendChild(button(T('prefs.m.use'), '', () => change('prefs-model-said', '/api/models/use', { name: c.name })));
            } else if (window_ && c.fit !== 'toobig') {
                const get = button(T('prefs.m.get'), 'day-btn-main', () => { get.disabled = true; pull(c); });

                top.appendChild(get);
            }

            li.appendChild(top);

            const line = cardLine(c);
            if (line) li.appendChild(node('span', 'prefs-mcard-line', line));
            if (c.pull_failed && !c.pulling) li.appendChild(node('span', 'prefs-mcard-line is-bad', T('prefs.m.pullFailed')));

            list.appendChild(li);
        }

        // The names, for whoever wants them.
        const names = el('prefs-model-names');

        names.replaceChildren();

        for (const c of data.models || []) {
            names.appendChild(node('li', '', T('prefs.m.name', { title: cardTitle(c), name: c.name })));
        }

        el('prefs-model-more').hidden = !open.names;
        el('prefs-model-toggle').setAttribute('aria-expanded', String(open.names));
        el('prefs-model-toggle').textContent = T(open.names ? 'prefs.detailsHide' : 'prefs.details');
    }

    // A download is long: it is looked for again while this screen is open,
    // and the server says when it is here or did not finish.
    async function pull(c) {
        say('prefs-model-said', '');

        try {
            await send('/api/models/pull', { name: c.name });
        } catch (err) {
            say('prefs-model-said', err.message, true);
            draw();

            return;
        }

        await load();

        // And its card with how far it is, at once (downloads.js).
        if (window.pnDownloads) window.pnDownloads.look();

        // Said only while it comes: one that failed at once says so on its card.
        if (coming()) say('prefs-model-said', T('prefs.m.pullSaid'));
    }

    function coming() {
        return ((data && data.models) || []).some((c) => c.pulling);
    }

    function watchPull() {
        if (pullTimer || !coming()) return;

        pullTimer = setTimeout(async () => {
            pullTimer = null;

            const view = el('prefs') && el('prefs').closest('section.view');

            // Not looked for while nobody looks: opening the screen reads it.
            if (!view || view.hidden || document.hidden) return;

            await load();

            if (!coming()) say('prefs-model-said', '');
        }, 5000);
    }

    /* ---------- privacy ---------- */

    function drawPrivacy() {
        const p = data.privacy || {};

        el('prefs-private').setAttribute('aria-pressed', String(!!p.private));
        el('prefs-private-name').classList.toggle('is-on', !!p.private);
        el('prefs-private-sub').textContent = p.by_office
            ? T('office.private')
            : T(p.private ? 'prefs.privateOn' : (p.cloud ? 'prefs.privateOffCloud' : 'prefs.privateOff'));
        // Kept private by the office (2.0.0): the switches stay and say why
        // they change nothing.
        el('prefs-private').setAttribute('aria-disabled', String(!!p.by_office));
        el('prefs-cloud').setAttribute('aria-disabled', String(!!p.by_office));

        el('prefs-cloud').setAttribute('aria-pressed', String(!!p.cloud));
        el('prefs-cloud-sub').textContent = p.services > 0
            ? (p.services === 1 ? T('prefs.cloudOne') : T('prefs.cloudMany', { n: p.services }))
            : T('prefs.cloudNone');

        el('prefs-cloud-ask').hidden = !open.cloud;
        el('prefs-cloud-ask-text').textContent = T('prefs.cloudAsk');
        el('prefs-cloud-yes').textContent = T('prefs.cloudYes');

        pressed(el('prefs-asking'), 'data-asking', data.asking);
        el('prefs-asking-sub').textContent = data.asking === 'everything' ? T('prefs.askNever') : T('means.' + data.asking);
    }

    /* ---------- the voice ---------- */

    function languageWords(code) {
        if (!code) return '';

        if (code.startsWith('bg')) return T('prefs.langBg');
        if (code.startsWith('en')) return T('prefs.langEn');

        return code;
    }

    function drawVoice() {
        const v = data.voice || {};

        el('prefs-wake').textContent = v.wake_word ? T('extras.quoted', { name: v.wake_word }) : T('prefs.wakeNone');
        el('prefs-wake-form').hidden = !open.wake;
        el('prefs-wake-change').setAttribute('aria-expanded', String(open.wake));

        pressed(el('prefs-kind'), 'data-kind', v.kind || '');
        el('prefs-kind-sub').textContent = v.installed ? languageWords(v.language || '') : T('prefs.noVoice');

        const paces = el('prefs-pace');

        paces.replaceChildren();

        for (const pace of [0.9, 1, 1.2]) {
            const b = node('button', '', T('prefs.paceTimes', { n: number(pace, 1) }));

            b.type = 'button';
            b.setAttribute('aria-pressed', String(Math.abs((v.pace || 1) - pace) < 0.01));
            b.addEventListener('click', () => change('prefs-voice-said', '/api/settings', { voice_pace: pace }));
            paces.appendChild(b);
        }

        el('prefs-try').disabled = !v.installed;
    }

    function drawWave() {
        const wave = el('prefs-wave');

        if (!wave || wave.children.length) return;

        BARS.forEach((h, i) => {
            const bar = document.createElementNS ? document.createElementNS('http://www.w3.org/2000/svg', 'rect') : node('rect');

            bar.setAttribute('x', String(i * 8));
            bar.setAttribute('y', String((48 - h) / 2));
            bar.setAttribute('width', '4');
            bar.setAttribute('height', String(h));
            bar.setAttribute('rx', '2');
            wave.appendChild(bar);
        });
    }

    async function tryVoice() {
        const v = (data && data.voice) || {};
        const text = String(v.language || '').startsWith('bg') ? SAMPLE.bg : (SAMPLE.en || T('prefs.sample'));

        say('prefs-voice-said', T('prefs.speaking'));

        try {
            await send('/api/speak', { text, wait: true });
            say('prefs-voice-said', '');
        } catch (err) {
            say('prefs-voice-said', err.message, true);
        }
    }

    /* ---------- the phone ---------- */

    function when(stamp) {
        if (!stamp) return '';

        const d = new Date(stamp);
        if (Number.isNaN(d.getTime())) return '';

        const locale = bg() ? 'bg-BG' : 'en-GB';
        const time = d.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' });

        if (d.toDateString() === new Date().toDateString()) return T('prefs.today', { time });

        return T('prefs.onDay', { day: d.toLocaleDateString(locale, { day: 'numeric', month: 'long' }), time });
    }

    function reachWords(p) {
        if (p.reach !== 'network') return T('prefs.reachHere');

        return T(p.outside ? 'prefs.reachOutside' : 'prefs.reachNetwork');
    }

    function drawPhone() {
        const p = data.phone || { devices: [] };
        const list = el('prefs-devices');

        list.replaceChildren();

        for (const d of p.devices || []) {
            const li = node('li', 'prefs-device');
            const words = node('span', 'prefs-text');
            const seen = when(d.seen);

            words.appendChild(node('span', 'prefs-name prefs-lit is-on', d.name || T('prefs.unnamed')));
            words.appendChild(node('span', 'prefs-sub', [T(d.full ? 'prefs.devFull' : 'prefs.devLimited'), seen ? T('prefs.seen', { when: seen }) : T('prefs.notSeen')].join(' · ')));
            li.appendChild(words);

            if (open.off === d.id) {
                li.appendChild(button(T('prefs.devYes'), 'day-btn-danger', async () => {
                    open.off = '';
                    await change('prefs-phone-said', '/api/paired/' + encodeURIComponent(d.id), null, 'DELETE');
                }));
            } else {
                li.appendChild(button(T('prefs.devOff'), 'day-btn-danger', () => { open.off = d.id; draw(); }));
            }

            list.appendChild(li);
        }

        el('prefs-devices-none').hidden = (p.devices || []).length > 0;
        el('prefs-reach').textContent = reachWords(p);
    }

    /* ---------- a page that is not the window ---------- */

    function drawComputer() {
        const dl = el('prefs-read');
        const p = data.privacy || {};
        const talk = data.talk || {};
        const inUse = (data.models || []).find((c) => c.in_use);

        let model = T('sys2.m.missing');

        if (talk.where === 'key' || talk.where === 'blocked') model = T('sys2.m.key', { service: talk.service || '' });
        else if (data.models_stopped) model = T('sys2.m.stopped');
        else if (inUse) model = cardTitle(inUse);

        const names = (data.profiles || []).map((x) => (x.key === 'all' ? T('prefs.profilesAll') : (bg() ? x.bg : x.en)));

        const rows = [
            [T('prefs.modelLabel'), model],
            [T('prefs.private'), T(p.private ? 'prefs.on' : 'prefs.off')],
            [T('prefs.cloud'), T(p.cloud ? 'prefs.allowed' : 'prefs.notAllowed')],
            [T('prefs.asking'), T('freedom.' + (data.asking || 'ask'))],
            [T('prefs.profiles'), names.length ? names.join(', ') : T('prefs.profilesNone')],
            [T('prefs.reach'), reachWords(data.phone || {})],
        ];

        dl.replaceChildren();

        for (const [name, value] of rows) {
            const row = node('div', 'prefs-read-row');

            row.appendChild(node('dt', '', name));
            row.appendChild(node('dd', '', value));
            dl.appendChild(row);
        }
    }

    function drawMe() {
        const me = data.me;

        el('prefs-me').hidden = !me;
        if (!me) return;

        el('prefs-me-name').textContent = me.name || T('prefs.unnamed');
        el('prefs-me-sub').textContent = T(me.full ? 'prefs.meFull' : 'prefs.meLimited');
        el('prefs-me-off').hidden = open.me;
        el('prefs-me-ask').hidden = !open.me;
    }

    async function leave() {
        say('prefs-me-said', '');

        try {
            await send('/api/paired/me', null, 'DELETE');
        } catch (err) {
            say('prefs-me-said', err.message, true);

            return;
        }

        // The door is closed behind it: the page shows the locked screen.
        if (window.location && window.location.reload) window.location.reload();
    }

    /* ---------- the whole ---------- */

    function draw() {
        const window_ = here();

        el('prefs').classList.toggle('is-away', !window_);
        el('prefs-away').hidden = window_;
        el('prefs-lead').hidden = !window_;
        el('prefs-look-label').textContent = T(window_ ? 'look.title' : 'look.titleDevice');

        el('prefs-more').hidden = !open.more;
        el('prefs-more-toggle').setAttribute('aria-expanded', String(open.more));
        el('prefs-more-toggle').textContent = T(open.more ? 'sys2.moreHide' : 'prefs.moreShow');

        for (const id of ['prefs-model', 'prefs-privacy', 'prefs-voice', 'prefs-phone']) {
            el(id).hidden = !window_ || !data;
        }

        el('prefs-computer').hidden = window_ || !data;
        el('prefs-me').hidden = true;

        // What could not be read is said, also over what was read before.
        el('prefs-failed').hidden = !failed;

        if (!data) return;

        drawModels();

        if (window_) {
            drawPrivacy();
            drawVoice();
            drawWave();
            drawPhone();
        } else {
            drawComputer();
            drawMe();
        }
    }

    // One look at a time: a press while one is under way asks for one more.
    let loading = null;
    let again = false;

    async function load() {
        if (loading) {
            again = true;

            return loading;
        }

        // Whatever a look meets, the next one is not kept waiting on it.
        try {
            loading = look();
            await loading;
        } finally {
            loading = null;
        }

        if (again) {
            again = false;
            await load();
        }
    }

    async function look() {
        // A server that does not answer is given up on, not waited for.
        const stop = typeof AbortController === 'function' ? new AbortController() : null;
        const giveUp = stop ? setTimeout(() => stop.abort(), 15000) : null;

        try {
            const res = await fetch('/api/preferences', { headers: { Accept: 'application/json' }, signal: stop ? stop.signal : undefined });

            if (!res.ok) throw new Error(String(res.status));

            const body = await res.json();

            data = body && body.data !== undefined ? body.data : body;
            failed = false;
        } catch (err) {
            failed = true;
        } finally {
            if (giveUp) clearTimeout(giveUp);
        }

        try {
            draw();
        } catch (err) {
            failed = true;
        }

        watchPull();
    }

    function setPrivacy(mode) {
        open.cloud = false;

        return change('prefs-privacy-said', '/api/settings', { privacy: mode }, 'POST', true);
    }

    function wire() {
        if (!el('prefs')) return;

        /*
         * Read when the screen is opened, however it is opened, and not
         * before: at the start of the program nothing here is asked for
         * (reading it asks the program that runs models, which can be
         * slow to answer or to refuse, and the first things on screen must
         * not wait behind that).
         */
        const view = el('prefs').closest('section.view');
        const opened = () => { open.off = ''; open.cloud = false; open.me = false; load(); };

        if (view && typeof MutationObserver === 'function') {
            new MutationObserver(() => { if (!view.hidden) opened(); }).observe(view, { attributes: true, attributeFilter: ['hidden'] });
        } else {
            for (const item of document.querySelectorAll('[data-view="models"]')) {
                if (item.tagName === 'BUTTON') item.addEventListener('click', opened);
            }
        }

        el('prefs-model-toggle').addEventListener('click', () => {
            open.names = !open.names;
            draw();
            if (open.names) window.dispatchEvent(new CustomEvent('pn-prefs-models'));
        });

        el('prefs-more-toggle').addEventListener('click', () => {
            open.more = !open.more;
            draw();
            if (open.more) window.dispatchEvent(new CustomEvent('pn-prefs-more'));
        });

        // While the office keeps this computer private, neither switch
        // asks the server: the reason is said, and the setting is as it was.
        const byOffice = () => {
            if (!data || !(data.privacy || {}).by_office) return false;

            open.cloud = false;
            say('prefs-privacy-said', T('office.private'), true);

            return true;
        };

        el('prefs-private').addEventListener('click', () => { if (data && !byOffice()) setPrivacy((data.privacy || {}).private ? 'research' : 'private'); });

        // A company's model: asked once more before the conversation may leave.
        el('prefs-cloud').addEventListener('click', () => {
            if (!data || byOffice()) return;

            if ((data.privacy || {}).cloud) {
                setPrivacy('research');

                return;
            }

            open.cloud = !open.cloud;
            draw();
        });
        el('prefs-cloud-yes').addEventListener('click', () => setPrivacy('open'));
        el('prefs-cloud-no').addEventListener('click', () => { open.cloud = false; draw(); });

        for (const b of el('prefs-asking').querySelectorAll('button')) {
            b.addEventListener('click', () => change('prefs-privacy-said', '/api/permissions/freedom', { level: b.getAttribute('data-asking') }));
        }

        el('prefs-permissions').addEventListener('click', () => goTo('permissions'));

        el('prefs-wake-change').addEventListener('click', () => {
            open.wake = !open.wake;
            el('prefs-wake-input').value = (data && (data.voice || {}).wake_word) || '';
            draw();
            if (open.wake && el('prefs-wake-input').focus) el('prefs-wake-input').focus();
        });
        el('prefs-wake-cancel').addEventListener('click', () => { open.wake = false; draw(); });
        el('prefs-wake-form').addEventListener('submit', async (e) => {
            e.preventDefault();
            open.wake = false;
            await change('prefs-voice-said', '/api/settings', { wake_word: el('prefs-wake-input').value.trim() }, 'POST', true);
        });

        for (const b of el('prefs-kind').querySelectorAll('button')) {
            b.addEventListener('click', () => change('prefs-voice-said', '/api/voice/sex', { sex: b.getAttribute('data-kind') }));
        }

        el('prefs-try').addEventListener('click', tryVoice);
        el('prefs-connect').addEventListener('click', () => goTo('reach'));
        el('prefs-reach-go').addEventListener('click', () => goTo('reach'));

        el('prefs-me-off').addEventListener('click', () => { open.me = true; draw(); });
        el('prefs-me-no').addEventListener('click', () => { open.me = false; draw(); });
        el('prefs-me-yes').addEventListener('click', leave);

        window.addEventListener('pn-language', draw);
        window.addEventListener('pn-profiles', () => { if (data && view && !view.hidden) load(); });

        // Shown again after being hidden or minimised: read again, which
        // also takes up watching a download.
        if (typeof document.addEventListener === 'function') {
            document.addEventListener('visibilitychange', () => {
                if (!document.hidden && view && !view.hidden) load();
            });
        }

        // The older form under Details saved: what it changed is read again.
        window.addEventListener('pn-settings-saved', () => load());

        // Already showing when the script starts (never so in the program's
        // own page, where every screen but the conversation starts hidden).
        if (view && !view.hidden) load();
    }

    // For the page test (prefs_page_test.go).
    window.pnPrefs = { load };

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', wire);
    else wire();
}());
