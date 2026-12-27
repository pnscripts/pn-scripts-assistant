/*
 * The house: Home Assistant's address and key, and what it has.
 *
 * Put back after the audit of 15.12.2026: the script went with the pairing
 * rework of 13.09.2026 (24b49f3) and the card said "Looking…" for ever.
 * Words through window.pnT, drawn again on pn-language; posts through fetch
 * to the page's own address, which desk.js gives the window's key.
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    let last = null;

    // Home Assistant's own words for what a thing is and what state it is
    // in, said in the page's language (review 15.12.2026: "light", "on" and
    // "unavailable" on a Bulgarian page). A kind with no words here goes
    // under Other; a state with none (a number, a name HA made up) is shown
    // as it is, a number with the page's decimal mark.
    const KINDS = ['light', 'switch', 'climate', 'lock', 'cover', 'media_player', 'fan', 'sensor', 'binary_sensor',
        'input_boolean', 'camera', 'vacuum', 'person'];
    const STATES = ['on', 'off', 'unavailable', 'unknown', 'open', 'closed', 'opening', 'closing', 'locked', 'unlocked',
        'locking', 'unlocking', 'jammed', 'home', 'not_home', 'playing', 'paused', 'idle', 'standby', 'heat', 'cool',
        'auto', 'heat_cool', 'dry', 'fan_only', 'cleaning', 'docked', 'returning', 'error', 'recording', 'streaming',
        'sunny', 'cloudy', 'partlycloudy', 'rainy', 'pouring', 'snowy', 'snowy_rainy', 'fog', 'windy', 'windy_variant',
        'clear_night', 'hail', 'lightning', 'lightning_rainy', 'exceptional'];

    const kindOf = (domain) => (KINDS.includes(domain) ? domain : 'other');

    function stateWords(d) {
        const raw = String(d.state == null ? '' : d.state);
        const known = raw.replace(/-/g, '_');
        let text = STATES.includes(known) ? T('house.state.' + known) : raw;

        if (/^-?\d+(\.\d+)?$/.test(raw) && window.pnLang && window.pnLang() === 'bg') text = raw.replace('.', ',');

        return d.unit ? text + ' ' + d.unit : text;
    }

    async function call(path, payload) {
        const res = await fetch(path, {
            method: payload ? 'POST' : 'GET',
            headers: payload ? { 'Content-Type': 'application/json', Accept: 'application/json' } : { Accept: 'application/json' },
            body: payload ? JSON.stringify(payload) : undefined,
        });
        const body = await res.json().catch(() => ({}));

        if (!res.ok) {
            // A refusal for not being the window is said as one.
            if (window.pnDesk && window.pnDesk.refused(res.status, body)) {
                throw new Error(window.pnDesk.refusedSaying(res.status, body) || T('desk.notHere'));
            }

            throw new Error((window.pnDesk && window.pnDesk.refusedSaying(res.status, body)) || body.error || String(res.status));
        }

        return body.data !== undefined ? body.data : body;
    }

    function said(data) {
        if (data.why_key === 'house.unreachable') return T('house.unreachable', { why: data.why_detail || '' });
        if (data.why_key) return T(data.why_key);
        if (data.why) return data.why;

        const n = (data.devices || []).length;

        return T(n === 1 ? 'house.connectedOne' : 'house.connected', { n });
    }

    // The words house.js writes carry no data-i18n: the page's own pass
    // would put "Looking…" back over the answer. draw says them instead.
    function draw() {
        const data = last;

        if (!data) {
            el('devices-why').textContent = T('prg.looking');
            el('ha-save').textContent = T('house.connect');
            el('ha-token').placeholder = T('house.tokenWanted');

            return;
        }

        const url = el('ha-url');
        const token = el('ha-token');
        if (url && document.activeElement !== url) url.value = data.url || '';
        if (token) token.placeholder = data.has_token ? T('house.tokenSet', { tail: data.token_tail || '' }) : T('house.tokenWanted');

        el('devices-why').textContent = said(data);
        el('ha-forget').hidden = !data.has_token && !data.url;
        el('ha-save').textContent = T(data.connected ? 'house.save' : 'house.connect');

        const card = el('devices-card');
        const host = el('devices-list');
        const devices = data.devices || [];
        card.hidden = !data.connected;
        host.textContent = '';

        const count = el('devices-count');
        count.textContent = devices.length;
        count.hidden = devices.length === 0;

        const kinds = {};
        for (const d of devices) (kinds[kindOf(d.domain)] = kinds[kindOf(d.domain)] || []).push(d);

        const order = ['light', 'switch', 'climate', 'lock', 'cover', 'media_player'];
        const rank = (k) => (k === 'other' ? 100 : order.indexOf(k) < 0 ? 99 : order.indexOf(k));

        for (const kind of Object.keys(kinds).sort((a, b) => rank(a) - rank(b) || a.localeCompare(b))) {
            const title = document.createElement('p');
            title.className = 'insight-note';
            title.textContent = T('house.kind.' + kind);
            host.appendChild(title);

            for (const d of kinds[kind]) host.appendChild(row(d, d.domain));
        }
    }

    function row(d, kind) {
        const item = document.createElement('div');
        item.className = 'permit';

        const text = document.createElement('span');
        text.className = 'permit-text';

        const name = document.createElement('span');
        name.className = 'permit-name';
        name.textContent = d.name || d.id;

        const state = document.createElement('span');
        state.className = 'permit-what';
        state.textContent = stateWords(d);

        text.append(name, state);
        item.appendChild(text);

        if (!['light', 'switch', 'fan', 'input_boolean'].includes(kind)) {
            const reading = document.createElement('span');
            reading.className = 'permit-reading';
            reading.textContent = T('house.readingOnly');
            item.appendChild(reading);

            return item;
        }

        const button = document.createElement('button');
        button.type = 'button';
        button.className = 'model-action';
        button.textContent = T(d.state === 'on' ? 'house.turnOff' : 'house.turnOn');
        button.onclick = async () => {
            const wanted = d.state === 'on' ? 'off' : 'on';
            button.disabled = true;
            button.textContent = T('house.moment');

            try {
                await call('/api/devices/set', { id: d.id, state: wanted });
            } catch (err) {
                state.textContent = String(err.message || err);
                button.textContent = T(d.state === 'on' ? 'house.turnOff' : 'house.turnOn');
                button.disabled = false;

                return;
            }

            // Once, after the switch: what the house says now, not what was
            // asked for, drawn over the whole list. When that read fails the
            // list is not drawn again, so the button comes back as it was.
            await load();

            if (button.isConnected !== false) {
                button.textContent = T(d.state === 'on' ? 'house.turnOff' : 'house.turnOn');
                button.disabled = false;
            }
        };
        item.appendChild(button);

        return item;
    }

    async function load() {
        try {
            last = await call('/api/devices');
        } catch {
            return;
        }

        draw();
    }

    el('ha-save').onclick = async () => {
        const save = el('ha-save');
        const payload = { url: el('ha-url').value.trim() };
        const token = el('ha-token').value.trim();
        if (token !== '') payload.token = token;

        save.disabled = true;

        try {
            await call('/api/devices/connect', payload);
            el('ha-token').value = '';
            await load();
        } catch (err) {
            el('devices-why').textContent = String(err.message || err);
        }

        save.disabled = false;
    };

    el('ha-forget').onclick = async () => {
        try {
            await call('/api/devices/connect', { forget: true });
            await load();
        } catch (err) {
            el('devices-why').textContent = String(err.message || err);
        }
    };

    // The ways into the view, never the view itself: bound to the section,
    // every press inside it asked again, and an answer from before a switch
    // could land after it with the old state.
    for (const item of document.querySelectorAll('button[data-view="devices"]')) item.addEventListener('click', load);
    window.addEventListener('pn-language', () => setTimeout(draw, 0));

    draw();
    load();
}());
