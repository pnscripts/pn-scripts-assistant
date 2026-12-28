/*
 * The shell of interface 2.0 (06.12.2026): the column of nine sections and
 * the rest one press away, the title of what is on screen with the profiles
 * in use, the phone's menu and its four tabs, the sources beside the
 * conversation, attaching a file by its path, and Details.
 *
 * Nothing here polls: it draws from what the other scripts already read
 * (dashboard.js says the status, profiles.js the profiles, console.js the
 * sources of each answer) and from what a person presses.
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => (window.pnLang ? window.pnLang() === 'bg' : false);

    const shell = document.querySelector('.shell');
    const nav = el('nav');

    /* ---------- what is on screen ---------- */

    // The title of each place: its own word in the column, or the view's.
    function titleOf(name) {
        if (name === 'memory-map') return T('nav.memory');

        const item = document.querySelector(`.nav-item[data-view="${name}"] span[data-i18n]`);

        return item ? T(item.dataset.i18n) : name;
    }

    let current = 'console';

    function shown(name, view) {
        current = name;

        if (shell) {
            shell.dataset.view = view;
            shell.classList.toggle('on-conversation', view === 'console' && name !== 'memory-map');
        }

        const title = el('view-title');

        if (title) {
            title.removeAttribute('data-i18n');
            title.textContent = titleOf(name);
        }

        if (name === 'business') business();

        // Automatic tasks are a tab of the Day screen on a phone.
        const tabbed = name === 'routines' ? 'day' : name;

        for (const tab of document.querySelectorAll('.tab-item')) {
            if (tab.dataset.view === tabbed) tab.setAttribute('aria-current', 'page');
            else tab.removeAttribute('aria-current');
        }

        // A place inside "More sections" opens the list, so where you are is
        // never hidden.
        const more = el('nav-more');
        const inMore = more && more.querySelector(`.nav-item[data-view="${name}"]`);

        if (inMore) openMore(true);

        // Chosen from the phone's menu: the focus goes to what was chosen,
        // not to an entry of a menu that is no longer shown.
        const wasOpen = shell && shell.classList.contains('menu-open');

        closeMenu(false);

        if (wasOpen && title) title.focus();
    }

    /* ---------- the Business page ---------- */

    /*
     * Its styles, words and script are asked for when the page is first
     * opened (2.0.0), in that order: a computer in no office pays nothing
     * for them at the start. A file that did not arrive is asked for
     * again at the next opening.
     */
    let businessAsked = false;

    function business() {
        if (businessAsked) {
            if (window.pnBusiness) window.pnBusiness.shown();

            return;
        }

        businessAsked = true;

        const again = () => { businessAsked = false; };
        const css = document.createElement('link');

        css.rel = 'stylesheet';
        css.href = '/css/business.css';
        css.onerror = again;
        document.head.appendChild(css);

        const script = (src, then) => {
            const s = document.createElement('script');

            s.src = src;
            s.onload = then || null;
            s.onerror = again;
            document.body.appendChild(s);
        };

        script('/js/business-words.js', () => script('/js/business.js'));
    }

    /* ---------- more sections ---------- */

    function openMore(open) {
        const toggle = el('nav-more-toggle');
        const more = el('nav-more');

        if (!toggle || !more) return;

        more.hidden = !open;
        toggle.setAttribute('aria-expanded', String(open));
    }

    el('nav-more-toggle')?.addEventListener('click', () => {
        openMore(el('nav-more').hidden);
    });

    /* ---------- the phone's menu ---------- */

    // Everything but the menu itself, while it is open.
    const behind = () => [...document.querySelectorAll('.shell > .topbar, .shell > .main, .shell > .talkbar, .shell > .tabbar, .shell > .conv-aside')];

    function openMenu() {
        if (!shell) return;

        shell.classList.add('menu-open');
        el('menu-open')?.setAttribute('aria-expanded', 'true');
        nav?.setAttribute('role', 'dialog');
        nav?.setAttribute('aria-modal', 'true');

        for (const part of behind()) part.inert = true;

        el('menu-close')?.focus();
    }

    function closeMenu(giveFocusBack) {
        if (!shell || !shell.classList.contains('menu-open')) return;

        shell.classList.remove('menu-open');
        el('menu-open')?.setAttribute('aria-expanded', 'false');
        nav?.removeAttribute('role');
        nav?.removeAttribute('aria-modal');

        for (const part of behind()) part.inert = false;

        if (giveFocusBack) el('menu-open')?.focus();
    }

    el('menu-open')?.addEventListener('click', openMenu);
    el('menu-close')?.addEventListener('click', () => closeMenu(true));

    document.addEventListener('keydown', (e) => {
        if (e.key === 'Escape' && shell && shell.classList.contains('menu-open')) {
            e.stopPropagation();
            closeMenu(true);
        }
    }, true);

    // A new conversation from the menu closes it too.
    nav?.querySelector('.nav-new')?.addEventListener('click', () => {
        closeMenu(false);
        if (window.pnShow) window.pnShow('console');
    });

    // The phone menu is a screen of its own: wider than a phone, it is gone.
    const wide = window.matchMedia ? window.matchMedia('(min-width: 761px)') : null;

    if (wide) {
        const leave = () => { if (wide.matches) closeMenu(false); };

        if (wide.addEventListener) wide.addEventListener('change', leave);
        else if (wide.addListener) wide.addListener(leave);
    }

    /* ---------- Details ---------- */

    el('details-toggle')?.addEventListener('click', () => {
        const panel = el('details-panel');
        const open = panel.hidden;

        panel.hidden = !open;
        el('details-toggle').setAttribute('aria-expanded', String(open));
    });

    // The model, the words read and the like under each step: off unless
    // asked for, and kept on this device.
    function technical(on) {
        if (shell) shell.classList.toggle('show-details', on);
        el('details-steps')?.setAttribute('aria-pressed', String(on));

        try {
            window.localStorage.setItem('pn-details', on ? 'on' : 'off');
        } catch {
            // Not kept: it holds until the page is closed.
        }
    }

    el('details-steps')?.addEventListener('click', () => {
        technical(!(shell && shell.classList.contains('show-details')));
    });

    try {
        if (window.localStorage.getItem('pn-details') === 'on') technical(true);
    } catch {
        // Off, as by default.
    }

    document.addEventListener('click', (e) => {
        const panel = el('details-panel');

        if (!panel || panel.hidden) return;
        if (e.target.closest && e.target.closest('.details')) return;

        panel.hidden = true;
        el('details-toggle')?.setAttribute('aria-expanded', 'false');
    });

    /* ---------- the status, as the shell says it ---------- */

    let lastStatus = null;

    function sayStatus() {
        const status = lastStatus;

        if (!status) return;

        const mode = (status.privacy && status.privacy.mode) || '';
        const line = el('nav-privacy');

        if (line) line.textContent = mode ? T('nav2.mode.' + mode) : '…';

        const dot = el('nav-privacy-dot');

        if (dot) dot.dataset.mode = mode;

        const note = el('nav-privacy-note');

        if (note) note.textContent = mode ? T('nav2.note.' + mode) : '';

        // Where it works, in plain words, in the head (interface 2.0).
        const net = el('net-line');

        if (net) {
            net.hidden = !mode;
            el('net-text').textContent = mode ? T('nav2.net.' + mode) : '';
            el('net-dot').dataset.mode = mode;
        }

        // The model in use is technical: said under Details only.
        const providers = status.providers || [];
        const inUse = providers.find((p) => p.default) || providers.find((p) => p.name === status.provider);
        const model = el('details-model');

        if (model) model.textContent = inUse ? T('nav2.model', { name: inUse.name }) : '';
    }

    window.addEventListener('pn-status', (e) => {
        lastStatus = e.detail || null;
        sayStatus();

        // In an office: what of others waits for this person (2.0.0).
        window.pnCountOffice(lastStatus && lastStatus.office ? lastStatus.office.waiting_for_me : 0);
    });

    /*
     * The number beside "Business" on the rail: the requests of other
     * people in the office that wait for this person's yes or no. Never
     * this computer's own calls that wait for somebody else. Told by the
     * status every page reads, and again by the Business page where it
     * draws the list (business.js), as "Waiting for you" is counted.
     */
    window.pnCountOffice = (n) => {
        const badge = el('nav-business');
        const count = Math.max(0, Math.floor(Number(n) || 0));

        if (!badge) return;

        badge.textContent = count > 99 ? '99+' : String(count);
        badge.hidden = count === 0;
    };

    /* ---------- the profiles in use ---------- */

    let lastProfiles = null;

    function sayProfiles() {
        const line = el('profiles-line');
        const data = lastProfiles;

        if (!line) return;

        if (!data || !data.catalogue) {
            line.hidden = true;

            return;
        }

        const chosen = data.chosen || [];
        const every = (data.catalogue.groups || []).flatMap((g) => g.profiles || []);
        let names;

        if (chosen.length === 1 && chosen[0] === 'all') {
            names = T('prof.all');
        } else {
            names = chosen
                .map((k) => every.find((p) => p.key === k))
                .filter(Boolean)
                .map((p) => (bg() ? p.bg : p.en))
                .join(', ');
        }

        line.textContent = T('nav2.profiles', { names: names || T('nav2.noProfiles') });
        line.hidden = false;

        // The way to them, beside the message box: how many are chosen.
        const chip = el('profiles-chip');

        if (chip) {
            const all = chosen.length === 1 && chosen[0] === 'all';

            chip.textContent = all ? T('nav2.profiles', { names: T('prof.all') })
                : chosen.length ? T('nav2.profilesChip', { n: chosen.length }) : T('nav2.chooseProfiles');
            chip.hidden = false;
        }
    }

    window.addEventListener('pn-profiles', (e) => {
        lastProfiles = e.detail || null;
        sayProfiles();
    });

    /* ---------- searching the conversations ---------- */

    function filterConversations() {
        const box = el('conv-search');
        const rows = el('history-rows');

        if (!box || !rows) return;

        const want = box.value.trim().toLocaleLowerCase();

        for (const row of rows.children) {
            row.hidden = Boolean(want) && !row.textContent.toLocaleLowerCase().includes(want);
        }
    }

    el('conv-search')?.addEventListener('input', filterConversations);

    // The list is drawn again now and then (history.js): the search holds.
    if (el('history-rows') && window.MutationObserver) {
        new MutationObserver(filterConversations).observe(el('history-rows'), { childList: true });
    }

    /* ---------- the sources beside the conversation ---------- */

    let lastSources = [];

    function drawSources() {
        const box = el('aside-sources');
        const empty = el('aside-sources-empty');

        if (!box) return;

        box.textContent = '';

        const list = [...lastSources].sort((a, b) => a.n - b.n);

        if (empty) empty.hidden = list.length > 0;

        for (const s of list) {
            const where = s.where || '';
            const web = /^https?:\/\//i.test(where);
            const file = !web && (where.startsWith('/') || /^[A-Za-z]:\\/.test(where));

            const item = document.createElement(web || file ? 'button' : 'div');

            if (web || file) {
                item.type = 'button';
                item.title = web ? T('sources.open') : T('sources.folder');
                item.addEventListener('click', () => {
                    if (window.pnOpenSource) window.pnOpenSource(where, web, item);
                });
            }

            item.className = 'aside-source' + (s.cited ? ' cited' : '');
            item.dataset.n = String(s.n);

            const n = document.createElement('span');
            n.className = 'aside-n';
            n.textContent = String(s.n).padStart(2, '0');

            const text = document.createElement('span');
            text.className = 'aside-text';

            const title = document.createElement('span');
            title.className = 'aside-title';
            title.textContent = s.title || where;
            text.appendChild(title);

            const line = document.createElement('span');
            line.className = 'aside-where';
            line.textContent = (s.excerpt && s.excerpt !== s.title) ? (bg() && s.excerpt_bg ? s.excerpt_bg : s.excerpt) : T('kind.' + s.kind);
            text.appendChild(line);

            item.append(n, text);
            box.appendChild(item);
        }
    }

    function lightSource(n) {
        for (const item of document.querySelectorAll('.aside-source')) {
            item.classList.toggle('lit', item.dataset.n === String(n));
        }
    }

    /* ---------- attaching a file by its path ---------- */

    const attached = [];

    function drawAttached() {
        const box = el('attached');

        if (!box) return;

        box.textContent = '';
        box.hidden = attached.length === 0;

        attached.forEach((path, i) => {
            const chip = document.createElement('span');
            chip.className = 'attached-chip';

            const name = document.createElement('span');
            name.textContent = path.split(/[\\/]/).pop() || path;
            name.title = path;

            const remove = document.createElement('button');
            remove.type = 'button';
            remove.className = 'attached-remove';
            remove.setAttribute('aria-label', T('att.remove', { name: name.textContent }));
            remove.textContent = '×';
            remove.addEventListener('click', () => {
                attached.splice(i, 1);
                drawAttached();
                el('input')?.focus();
            });

            chip.append(name, remove);
            box.appendChild(chip);
        });
    }

    function attachRow(open) {
        const row = el('attach-row');

        if (!row) return;

        row.hidden = !open;
        el('attach')?.setAttribute('aria-expanded', String(open));
        el('attach-said').hidden = true;

        if (open) el('attach-path')?.focus();
        else el('attach')?.focus();
    }

    // A full path, from the top of the disk: the assistant reads the file
    // where it is, so a bare name would not say which one.
    function fullPath(text) {
        return text.startsWith('/') || /^[A-Za-z]:[\\/]/.test(text) || text.startsWith('\\\\');
    }

    function addAttached() {
        const box = el('attach-path');
        // A path copied with its quotes (Windows' "Copy as path") is taken
        // without them.
        const path = (box.value || '').trim().replace(/^"(.*)"$/, '$1').replace(/^'(.*)'$/, '$1');
        const said = el('attach-said');

        if (!fullPath(path)) {
            said.textContent = T('att.needFull');
            said.hidden = false;
            box.focus();

            return;
        }

        if (!attached.includes(path)) attached.push(path);

        box.value = '';
        drawAttached();
        attachRow(false);
        el('input')?.focus();
    }

    el('attach')?.addEventListener('click', () => attachRow(el('attach-row').hidden));
    el('attach-cancel')?.addEventListener('click', () => attachRow(false));
    el('attach-add')?.addEventListener('click', addAttached);
    el('attach-path')?.addEventListener('keydown', (e) => {
        if (e.key === 'Enter') {
            e.preventDefault();
            addAttached();
        } else if (e.key === 'Escape') {
            e.preventDefault();
            attachRow(false);
        }
    });

    // The message as it will be sent: one line per attached file first, then
    // the words. The files stay attached until sent() says it went: a
    // message refused while the assistant is busy keeps them.
    function attachedLines(text) {
        if (!attached.length) return text;

        const lines = attached.map((path) => T('att.line', { path }));

        return lines.join('\n') + (text.trim() ? '\n' + text : '');
    }

    function sent() {
        if (!attached.length) return;

        attached.length = 0;
        drawAttached();
    }

    /* ---------- the message box's words ---------- */

    // The microphone is named only while there is one to press; a phone
    // has room for two words.
    const narrow = window.matchMedia ? window.matchMedia('(max-width: 760px)') : null;

    function sayPlaceholder() {
        const input = el('input');
        const talk = el('talk');

        if (!input) return;

        let key = talk && !talk.hidden ? 'cc.inputPlaceholderMic' : 'cc.inputPlaceholder';

        if (narrow && narrow.matches) key = 'cc.inputPlaceholderShort';

        input.dataset.i18nPlaceholder = key;
        input.placeholder = T(key);
    }

    if (el('talk') && window.MutationObserver) {
        new MutationObserver(sayPlaceholder).observe(el('talk'), { attributes: true, attributeFilter: ['hidden'] });
    }

    if (narrow) {
        if (narrow.addEventListener) narrow.addEventListener('change', sayPlaceholder);
        else if (narrow.addListener) narrow.addListener(sayPlaceholder);
    }

    /* ---------- the language ---------- */

    window.addEventListener('pn-language', () => {
        const title = el('view-title');

        if (title) title.textContent = titleOf(current);

        sayStatus();
        sayProfiles();
        sayPlaceholder();
        drawSources();
        drawAttached();
    });

    window.pnShell = {
        shown,
        sources(list) {
            lastSources = Array.isArray(list) ? list : [];
            drawSources();

            // The latest answer's recalled facts, for From memory (memory.js).
            window.dispatchEvent(new CustomEvent('pn-sources', { detail: lastSources }));
        },
        lightSource,
        attachedLines,
        sent,
        // A file a paired phone handed over, kept on this computer
        // (companion.js): attached by where it was kept.
        attach(path) {
            if (path && !attached.includes(path)) attached.push(path);

            drawAttached();
        },
        openMenu,
        closeMenu,
    };

    shown('console', 'console');
    drawSources();
    sayPlaceholder();
})();
