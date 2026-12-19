/*
 * More tools, on the System page, and how often each tool is used, on the
 * Upkeep page (server/extras.go, 1.5.0).
 *
 * More tools: the groups that are off until switched on. A switch is posted
 * with fetch, so desk.js adds the window's key; without it the server
 * refuses, and the page says so.
 *
 * The count: a tool's name and a number, as the server keeps them on this
 * computer. Drawn with textContent only.
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => document.documentElement.lang === 'bg';
    const toolName = (name) => (window.pnToolName ? window.pnToolName(name) : String(name || '').replace(/_/g, ' '));

    let groups = null;
    let offered = 0;
    let groupsFailed = false;
    let use = null;

    function sayExtras(text, bad) {
        el('extras-said').textContent = text || '';
        el('extras-said').classList.toggle('is-bad', !!bad);
    }

    function sayUse(text, bad) {
        el('use-said').textContent = text || '';
        el('use-said').classList.toggle('is-bad', !!bad);
    }

    // A profile's name in the page's language, from what profiles.js was told.
    let profileNames = {};

    function profileName(key) {
        const p = profileNames[key];
        return p ? (bg() ? p.bg : p.en) : '';
    }

    // Every profile that switches a group on, chosen or not, as named.
    function profilesGiving(id) {
        return Object.values(profileNames)
            .filter((p) => (p.extras || []).includes(id))
            .map((p) => T('extras.quoted', { name: bg() ? p.bg : p.en }));
    }

    // A profile chosen switches groups on: draw what the server said.
    window.addEventListener('pn-profiles', (e) => {
        const out = e.detail || {};
        if (out.catalogue) {
            profileNames = {};
            for (const g of out.catalogue.groups) for (const p of g.profiles) profileNames[p.key] = p;
        }
        if (out.groups) groups = out.groups;
        if (typeof out.offered === 'number') offered = out.offered;
        drawExtras();
    });

    function drawExtras() {
        const card = el('extras-card');

        // The groups are drawn on the System screen by system.js (interface
        // 2.0, step 8); the Organisation page's note still follows them.
        if (!card) {
            orgNote();

            return;
        }

        // A device elsewhere is not shown switches it cannot press.
        card.hidden = groupsFailed;
        if (!groups) return;

        el('extras-list').replaceChildren(...groups.map((g) => {
            const li = document.createElement('li');
            li.className = 'extras-item';

            const text = document.createElement('div');
            text.className = 'extras-text';

            const name = document.createElement('strong');
            name.textContent = T(`extras.g.${g.id}.name`);

            const what = document.createElement('span');
            what.className = 'extras-what';
            what.textContent = T(`extras.g.${g.id}.what`);

            /*
             * How many tools, and which profiles switch the group on (1.6.0,
             * the System design of 06.12.2026): what a person decides by.
             * The tools by name are read out by a screen reader and shown on
             * the page What it runs on.
             */
            const tools = document.createElement('small');
            tools.className = 'extras-tools';
            const givers = profilesGiving(g.id);
            tools.textContent = givers.length
                ? T('extras.countFrom', { n: g.tools.length, names: givers.join(', ') })
                : T('extras.count', { n: g.tools.length });

            // The tools by name, for a screen reader.
            const names = document.createElement('span');
            names.className = 'sr-only';
            names.textContent = `: ${g.tools.map(toolName).join(', ')}`;
            tools.append(names);

            text.append(name, what, tools);

            const label = document.createElement('label');
            label.className = 'switch';

            const box = document.createElement('input');
            box.type = 'checkbox';
            box.checked = !!g.on;
            box.id = `extra-${g.id}`;
            box.setAttribute('aria-label', T(`extras.g.${g.id}.name`));
            box.addEventListener('change', () => change(g.id, box));

            // Off for everybody in the office (2.0.0): not this person's to switch.
            if (g.by_office) box.disabled = true;

            const state = document.createElement('span');
            state.textContent = T(g.on ? 'extras.on' : 'extras.off');

            label.append(box, state);

            // Why it is on or off (1.6.0): a profile, or the person's own switch.
            const from = (g.from || []).map(profileName).filter(Boolean).join(', ');
            let why = '';

            if (g.by_office) why = T('office.groupOffSaid');
            else if (g.by_hand === 'on') why = T('extras.byYouOn');
            else if (g.by_hand === 'off') why = from ? T('extras.byYouOffFrom', { names: from }) : T('extras.byYouOff');
            else if (g.on && from) why = T('extras.byProfile', { names: from });

            if (why) {
                const source = document.createElement('small');
                source.className = 'extras-source';
                source.textContent = why;
                text.append(source);
            }

            li.append(text, label);

            return li;
        }));

        el('extras-offered').textContent = T('extras.offered', { n: offered });
        orgNote();
    }

    // The Organisation page says so while its group is off.
    function orgNote() {
        const note = el('org-extras-note');
        if (!note || !groups) return;

        const development = groups.find((g) => g.id === 'development');
        note.hidden = !development || !!development.on;
    }

    async function change(id, box) {
        box.disabled = true;
        sayExtras('');

        try {
            const res = await fetch('/api/extras', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
                body: JSON.stringify({ id, on: box.checked }),
            });
            const out = await res.json().catch(() => null);

            if (!res.ok) {
                if (window.pnDesk && window.pnDesk.refused(res.status, out)) throw new Error(T('desk.notHere'));

                throw new Error(res.status === 403 ? T('extras.atComputer') : ((out && out.error) || `${res.status}`));
            }

            groups = out.groups;
            offered = out.offered;
            drawExtras();
            window.dispatchEvent(new CustomEvent('pn-extras'));
            sayExtras(T(box.checked ? 'extras.switchedOn' : 'extras.switchedOff', { name: T(`extras.g.${id}.name`) }));
            loadUse();
        } catch (err) {
            box.checked = !box.checked;
            box.disabled = false;
            sayExtras(err.message, true);
        }
    }

    async function loadExtras() {
        if (!el('extras-card')) return;

        try {
            const res = await fetch('/api/extras', { headers: { Accept: 'application/json' } });
            const out = await res.json().catch(() => ({}));

            if (!res.ok) throw new Error(out.error || `${res.status}`);

            groups = out.groups || [];
            offered = out.offered || 0;
            groupsFailed = false;
        } catch (err) {
            groupsFailed = true;
        }

        drawExtras();
    }

    function day(iso) {
        const d = new Date(`${iso}T12:00:00Z`);
        if (Number.isNaN(d.getTime())) return iso || '';

        return d.toLocaleDateString(bg() ? 'bg-BG' : 'en-GB', { day: 'numeric', month: 'long', year: 'numeric' });
    }

    function drawUse() {
        if (!el('use-card') || !use) return;

        const used = use.used || [];

        el('use-none').hidden = used.length > 0;
        el('use-table-wrap').hidden = used.length === 0;
        el('use-forget').hidden = used.length === 0;

        el('use-rows').replaceChildren(...used.map((u) => {
            const tr = document.createElement('tr');

            const name = document.createElement('th');
            name.scope = 'row';

            const shown = document.createElement('span');
            shown.textContent = u.state === 'other'
                ? T(u.name === '(a skill)' ? 'use.skills' : 'use.integrations')
                : toolName(u.name);
            name.append(shown);

            if (u.state !== 'other') {
                const code = document.createElement('code');
                code.className = 'use-code';
                code.textContent = u.through ? T('use.through', { name: u.name, through: u.through }) : u.name;
                name.append(code);
            }

            const times = document.createElement('td');
            times.className = 'use-num';
            times.textContent = Number(u.times).toLocaleString(bg() ? 'bg-BG' : 'en-GB');

            const last = document.createElement('td');
            last.textContent = day(u.last);

            const state = document.createElement('td');
            state.textContent = T(`use.state.${u.state}`);
            state.className = `use-state use-state-${u.state}`;

            tr.append(name, times, last, state);

            return tr;
        }));

        const never = use.never || [];
        el('use-never').hidden = never.length === 0;
        el('use-never').textContent = never.length
            ? T('use.never', { n: never.length, names: never.map(toolName).join(', ') })
            : '';
    }

    async function loadUse() {
        if (!el('use-card')) return;

        try {
            const res = await fetch('/api/upkeep/use', { headers: { Accept: 'application/json' } });
            const out = await res.json().catch(() => ({}));

            if (!res.ok) throw new Error(out.error || `${res.status}`);

            use = out;
            drawUse();
        } catch (err) {
            sayUse(T('writing.failed', { why: err.message }), true);
        }
    }

    async function forget() {
        const button = el('use-forget');

        // Asked once more on the page, like stopping a leftover.
        if (!button.dataset.sure) {
            button.dataset.sure = '1';
            button.textContent = T('use.forgetSure');

            return;
        }

        delete button.dataset.sure;
        button.textContent = T('use.forget');
        button.disabled = true;

        try {
            const res = await fetch('/api/upkeep/use/forget', { method: 'POST', headers: { Accept: 'application/json' } });
            const out = await res.json().catch(() => ({}));

            // Not the assistant's own window: said in the page's language.
            if (!res.ok && window.pnDesk && window.pnDesk.refused(res.status, out)) {
                sayUse(T('desk.notHere'), true);

                return;
            }

            if (!res.ok) throw new Error(out.error || `${res.status}`);

            await loadUse();
            sayUse(T('use.forgotten'));
        } catch (err) {
            sayUse(T('writing.failed', { why: err.message }), true);
        } finally {
            button.disabled = false;
        }
    }

    function redraw() {
        const button = el('use-forget');

        if (button) {
            delete button.dataset.sure;
            button.textContent = T('use.forget');
        }

        drawExtras();
        drawUse();
    }

    function wire() {
        if (el('use-forget')) el('use-forget').addEventListener('click', forget);

        // Whenever either page is opened, by the side list or by the arrows.
        for (const item of document.querySelectorAll('[data-view="updates"], [data-view="system"], [data-view="organisation"], #stage-next, #stage-prev')) {
            if (item.tagName === 'BUTTON') {
                item.addEventListener('click', () => {
                    loadExtras();
                    loadUse();
                });
            }
        }

        window.addEventListener('pn-language', redraw);

        loadExtras();
        loadUse();
    }

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', wire);
    } else {
        wire();
    }
}());
