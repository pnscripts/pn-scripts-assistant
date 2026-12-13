/*
 * Profiles (server/profiles.go, 1.6.0): what the assistant is used for,
 * several at once. Three places draw the same choice:
 *
 *   - the first run's question, every profile as a chip under its group,
 *     or everything, shown once until it is answered ("later" too);
 *   - the System page, the popular ones and those chosen;
 *   - the Profiles page, every profile with a search.
 *
 * Every profile is a real button saying whether it is chosen (aria-pressed).
 * A choice is posted with fetch, so desk.js adds the window's key; without
 * it the server refuses, and the page says so. A device elsewhere cannot
 * read the choice at all, and is shown none of it. Drawn with textContent
 * only.
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : document.documentElement.lang === 'bg');
    const ALL = 'all';

    let state = null;
    let failed = false;
    let busy = false;

    // The first run's choice, kept on the page until Continue.
    let draft = null;

    // The first run's question put aside for now, to look at the Profiles
    // page first: asked again at the next start until it is answered.
    let aside = false;

    const every = () => (state ? state.catalogue.groups.flatMap((g) => g.profiles) : []);
    const nameOf = (p) => (bg() ? p.bg : p.en);
    const whatOf = (p) => (bg() ? p.what_bg : p.what_en);
    const chosenAll = (list) => list.length === 1 && list[0] === ALL;

    function profile(key) {
        return every().find((p) => p.key === key);
    }

    /*
     * Pressing a profile in a list: everything is one choice on its own,
     * and pressing any one profile while everything is chosen starts again
     * from that one.
     */
    function toggled(list, key) {
        if (key === ALL) return chosenAll(list) ? [] : [ALL];

        const now = chosenAll(list) ? [] : list.slice();
        const at = now.indexOf(key);

        if (at >= 0) now.splice(at, 1);
        else now.push(key);

        return now;
    }

    function chip(key, label, pressed, onPress, extra) {
        const b = document.createElement('button');
        b.type = 'button';
        b.className = 'prof-chip' + (extra ? ' ' + extra : '');
        b.dataset.profile = key;
        b.setAttribute('aria-pressed', pressed ? 'true' : 'false');

        const mark = document.createElement('span');
        mark.className = 'prof-check';
        mark.setAttribute('aria-hidden', 'true');
        mark.textContent = pressed ? '✓' : '';

        const text = document.createElement('span');
        text.textContent = label;

        b.append(mark, text);
        b.addEventListener('click', () => onPress(key));

        return b;
    }

    /* ---------- the first run ---------- */

    function drawFirst() {
        const box = el('first-profiles');
        if (!box) return;

        const show = !!state && !failed && !state.answered && !aside;
        const was = !box.hidden;
        box.hidden = !show;
        document.body.classList.toggle('first-profiles-open', show);

        // A dialog that must be answered: what is behind it cannot be
        // reached with the keyboard or a screen reader until it is. The
        // program's own warnings (a drive lost, the recovery key, starting)
        // stand above it and stay reachable.
        // The commands (palette.js) make way for a question that must be
        // answered; while they are open and no question is, what is behind
        // them stays as they hold it.
        const commands = window.pnPalette;

        if (show && commands) commands.close(false);

        const heldByCommands = !show && commands && commands.isOpen();

        for (const child of document.body.children) {
            if (child === box || child.tagName === 'SCRIPT' || heldByCommands) continue;
            if (child.classList.contains('drive-lost') || child.classList.contains('boot-screen')) continue;
            child.inert = show;
        }

        if (!show) return;

        if (!draft) draft = (state.chosen || []).slice();

        el('fp-lang-bg').setAttribute('aria-pressed', bg() ? 'true' : 'false');
        el('fp-lang-en').setAttribute('aria-pressed', bg() ? 'false' : 'true');

        const press = (key) => {
            draft = toggled(draft, key);
            drawFirst();
            const again = box.querySelector(`.prof-chip[data-profile="${key}"]`);
            if (again) again.focus();
        };

        const rows = state.catalogue.groups.map((g) => {
            const row = document.createElement('div');
            row.className = 'fp-row';
            row.setAttribute('role', 'group');
            row.setAttribute('aria-label', bg() ? g.bg : g.en);

            const label = document.createElement('span');
            label.className = 'fp-label';
            label.textContent = bg() ? g.bg : g.en;

            const chips = document.createElement('div');
            chips.className = 'fp-chips';
            chips.append(...g.profiles.map((p) => chip(p.key, nameOf(p), draft.includes(p.key), press)));

            row.append(label, chips);

            return row;
        });

        const or = document.createElement('div');
        or.className = 'fp-row fp-or';

        const orLabel = document.createElement('span');
        orLabel.className = 'fp-label';
        orLabel.textContent = T('prof.or');

        const orChips = document.createElement('div');
        orChips.className = 'fp-chips';

        const note = document.createElement('span');
        note.className = 'fp-note';
        note.append(document.createTextNode(T('first.notePre')));

        const link = document.createElement('a');
        link.href = '#';
        link.textContent = T('first.noteLink');
        // Looking, not answering: nothing is saved until a profile is
        // pressed there (a note of the review of 1.6.0).
        link.addEventListener('click', (e) => {
            e.preventDefault();
            aside = true;
            drawFirst();
            openProfiles();
        });

        note.append(link, document.createTextNode(T('first.notePost')));
        orChips.append(chip(ALL, T('prof.all'), chosenAll(draft), press), note);
        or.append(orLabel, orChips);

        el('fp-groups').replaceChildren(...rows, or);
        el('fp-gives').textContent = givesLine(draft);

        if (!was) box.querySelector('.prof-chip')?.focus();
    }

    async function answer(list) {
        if (busy) return;

        const said = el('fp-said');
        said.hidden = true;

        const ok = await post(list, (msg) => {
            said.textContent = msg;
            said.hidden = false;
        });

        if (!ok) return;

        draft = null;
        drawAll();
    }

    /*
     * What a choice switches on, said where it is made (a note of the review
     * of 1.6.0): "everything" and "Computer and security" switch on control
     * of the screen, which in 1.5.0 only its own switch did.
     */
    function givesLine(list) {
        if (!state) return '';

        const keys = chosenAll(list) ? every().map((p) => p.key) : list;
        const ids = [];

        // A group switched off by hand stays off whatever is chosen.
        const offByHand = (state.groups || []).filter((g) => g.by_hand === 'off').map((g) => g.id);

        for (const k of keys) {
            for (const id of (profile(k) || {}).extras || []) {
                if (!ids.includes(id) && !offByHand.includes(id)) ids.push(id);
            }
        }

        if (!ids.length) return T('prof.givesNothing');

        return T('prof.givesNow', { names: ids.map((id) => T(`extras.g.${id}.name`)).join(', ') });
    }

    /* ---------- System ---------- */

    function drawSystem() {
        const card = el('profiles-card');
        if (!card) return;

        card.hidden = failed;
        if (!state) return;

        const chosen = state.chosen || [];
        const keys = (state.catalogue.popular || []).slice();

        // Whatever is chosen is shown, popular or not.
        for (const k of chosen) if (k !== ALL && !keys.includes(k)) keys.push(k);

        const buttons = keys.filter(profile).map((k) =>
            chip(k, nameOf(profile(k)), !chosenAll(chosen) && chosen.includes(k), (key) => choose(key, sayIn('prof-sys-said')), 'prof-tile'));

        buttons.push(chip(ALL, T('prof.all'), chosenAll(chosen), (key) => choose(key, sayIn('prof-sys-said')), 'prof-tile'));

        el('prof-popular').replaceChildren(...buttons);
        el('prof-sys-gives').textContent = givesLine(chosen);
        el('prof-see-all').textContent = T('prof.seeAll', { n: every().length });
    }

    /* ---------- the Profiles page ---------- */

    function drawPage() {
        if (!el('prof-groups') || !state) return;

        const chosen = state.chosen || [];
        const all = chosenAll(chosen);
        const query = (el('prof-search').value || '').trim().toLowerCase();
        const n = all ? every().length : chosen.length;

        el('prof-lead').textContent = T('prof.lead', { n: every().length });
        el('prof-count').textContent = all ? T('prof.chosenAll') : T('prof.chosenN', { n });

        const matches = (p) => !query || [p.en, p.bg, p.what_en, p.what_bg].some((w) => w.toLowerCase().includes(query));

        let shown = 0;

        const groups = state.catalogue.groups.map((g) => {
            const found = g.profiles.filter(matches);
            shown += found.length;

            const section = document.createElement('section');
            section.className = 'prof-group';
            section.hidden = found.length === 0;

            const h = document.createElement('h3');
            h.className = 'prof-group-title';
            h.textContent = `${bg() ? g.bg : g.en} · ${g.profiles.length}`;

            const list = document.createElement('div');
            list.className = 'prof-cards';

            list.append(...found.map((p) => {
                const pressed = all || chosen.includes(p.key);

                const b = document.createElement('button');
                b.type = 'button';
                b.className = 'prof-card';
                b.dataset.profile = p.key;
                b.setAttribute('aria-pressed', pressed ? 'true' : 'false');

                const top = document.createElement('span');
                top.className = 'prof-card-top';

                const name = document.createElement('strong');
                name.textContent = nameOf(p);

                const count = document.createElement('span');
                count.className = 'prof-card-count';
                count.textContent = pressed ? `✓ ${T('prof.picked')}` : T('prof.skills', { n: p.skills.length });

                top.append(name, count);

                const what = document.createElement('span');
                what.className = 'prof-card-what';
                what.textContent = whatOf(p);

                b.append(top, what);

                if (p.extras && p.extras.length) {
                    const gives = document.createElement('span');
                    gives.className = 'prof-card-gives';
                    gives.textContent = T('prof.gives', { names: p.extras.map((id) => T(`extras.g.${id}.name`)).join(', ') });
                    b.append(gives);
                }

                b.addEventListener('click', () => choose(p.key, sayIn('prof-said')));

                return b;
            }));

            section.append(h, list);

            return section;
        });

        el('prof-groups').replaceChildren(...groups);
        el('prof-none').hidden = shown > 0;
    }

    /* ---------- choosing ---------- */

    function sayIn(id) {
        return (text, bad) => {
            const node = el(id);
            if (!node) return;
            node.textContent = text || '';
            node.classList.toggle('is-bad', !!bad);
        };
    }

    async function choose(key, say) {
        if (busy || !state) return;

        const next = toggled(state.chosen || [], key);

        say('');

        if (await post(next, (msg) => say(msg, true))) say(T('prof.saved'));
    }

    async function post(list, fail) {
        busy = true;

        try {
            const res = await fetch('/api/profiles', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
                body: JSON.stringify({ chosen: list }),
            });
            const out = await res.json().catch(() => null);

            if (!res.ok) {
                if (window.pnDesk && window.pnDesk.refused(res.status, out)) throw new Error(T('desk.notHere'));

                throw new Error(res.status === 403 ? T('prof.atComputer') : ((out && out.error) || `${res.status}`));
            }

            state = out;
            drawAll();

            // More tools shows which groups a profile switched on.
            window.dispatchEvent(new CustomEvent('pn-profiles', { detail: out }));

            return true;
        } catch (err) {
            fail(err.message);

            return false;
        } finally {
            busy = false;
        }
    }

    function openProfiles() {
        const item = document.querySelector('.nav-item[data-view="profiles"]');
        if (item) item.click();
    }

    function drawAll() {
        drawFirst();
        drawSystem();
        drawPage();
    }

    async function load() {
        try {
            const res = await fetch('/api/profiles', { headers: { Accept: 'application/json' } });
            const out = await res.json().catch(() => ({}));

            if (!res.ok) throw new Error(out.error || `${res.status}`);

            state = out;
            failed = false;
            window.dispatchEvent(new CustomEvent('pn-profiles', { detail: out }));
        } catch (err) {
            failed = true;
        }

        drawAll();
    }

    function start() {
        if (!el('profiles-card') && !el('first-profiles')) return;

        el('prof-see-all')?.addEventListener('click', (e) => {
            e.preventDefault();
            openProfiles();
        });

        el('prof-search')?.addEventListener('input', drawPage);
        el('fp-go')?.addEventListener('click', () => answer(draft || []));
        el('fp-later')?.addEventListener('click', () => answer([]));
        el('fp-lang-bg')?.addEventListener('click', () => window.pnSetLanguage && window.pnSetLanguage('bg'));
        el('fp-lang-en')?.addEventListener('click', () => window.pnSetLanguage && window.pnSetLanguage('en'));

        document.querySelector('.nav-item[data-view="profiles"]')?.addEventListener('click', load);
        document.querySelector('.nav-item[data-view="system"]')?.addEventListener('click', load);
        window.addEventListener('pn-language', drawAll);

        // More tools changed by hand: the counts on this page stay right.
        window.addEventListener('pn-extras', load);

        load();
    }

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
    else start();
})();
