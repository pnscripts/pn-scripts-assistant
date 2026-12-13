/*
 * The commands, one key away (interface 2.0, "Команди · Ctrl+K" on the Main
 * board of the mock-up).
 *
 * Ctrl+K (Cmd+K on a Mac) or the button in the conversation's head opens a
 * list with a search box: every section of the navigation, a new
 * conversation, the search of the conversations, the theme, the language,
 * and the way to private mode in Settings. The arrows choose, Enter does it,
 * Esc closes and the focus goes back where it was.
 *
 * Everything in the list is something the page can already do with a press
 * somewhere else: a command presses that same entry or calls the same
 * function. Nothing here posts to the program, and nothing widens what the
 * assistant may do (private mode is changed on its own screen, with its own
 * question, not from here).
 *
 * Runs in node on a small stand-in document (conversation_page_test.go).
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const english = (key) => (window.pnEnglish ? window.pnEnglish(key) : key);

    const box = el('palette');
    const input = el('palette-input');
    const list = el('palette-list');

    if (!box || !input || !list) return;

    /* ---------- what can be done ---------- */

    function show(view) {
        // Through the place's own entry: the scripts that read a screen
        // listen for a press on it.
        const item = document.querySelector(`.nav-item[data-view="${view}"]`);

        if (item) item.click();
        else if (window.pnShow) window.pnShow(view);
    }

    // After going somewhere the focus is on what was gone to.
    const toTitle = () => { const t = el('view-title'); if (t) t.focus(); };

    function commands() {
        const out = [];
        const seen = new Set();

        // Every section the navigation has, by its own word there.
        for (const item of document.querySelectorAll('.nav-item[data-view]')) {
            const word = item.querySelector('span[data-i18n]');
            const view = item.dataset.view;

            if (!word || !view || seen.has(view)) continue;

            seen.add(view);
            out.push({
                id: 'go-' + view,
                kind: 'cmdk.kind.go',
                key: word.dataset.i18n,
                run: () => { show(view); toTitle(); },
            });
        }

        out.push({
            id: 'new',
            kind: 'cmdk.kind.do',
            key: 'cc.newConversation',
            run: () => {
                if (window.pnShow) window.pnShow('console');
                if (window.brainCommands) window.brainCommands.newConversation();

                const ask = el('input');

                if (ask) ask.focus();
            },
        });

        out.push({
            id: 'search',
            kind: 'cmdk.kind.do',
            key: 'nav2.searchLabel',
            run: () => {
                if (window.pnShow) window.pnShow('console');

                const search = el('conv-search');

                if (!search) return;

                // On a phone the search is on the menu screen, opened as
                // its own button opens it (its counts are read then).
                if (search.offsetParent === null) {
                    const menu = el('menu-open');

                    if (menu) menu.click();
                    else if (window.pnShell) window.pnShell.openMenu();
                }

                search.focus();
            },
        });

        const theme = window.pnTheme ? window.pnTheme.get() : '';

        for (const choice of ['light', 'dark', 'system']) {
            if (!window.pnTheme || choice === theme) continue;

            out.push({
                id: 'theme-' + choice,
                kind: 'cmdk.kind.theme',
                key: 'look.' + choice,
                back: true,
                run: () => window.pnTheme.set(choice),
            });
        }

        const lang = window.pnLang ? window.pnLang() : '';

        for (const [choice, key] of [['bg', 'cmdk.lang.bg'], ['en', 'cmdk.lang.en']]) {
            if (choice === lang) continue;

            // The page's own language buttons keep the choice on this device.
            const button = document.querySelector(`button[data-language-choice="${choice}"]`);

            if (!button && !window.pnSetLanguage) continue;

            out.push({
                id: 'lang-' + choice,
                kind: 'cmdk.kind.lang',
                key,
                back: true,
                run: () => { if (button) button.click(); else window.pnSetLanguage(choice); },
            });
        }

        // Private mode is switched on its own screen, where it asks first.
        out.push({
            id: 'private',
            kind: 'cmdk.kind.go',
            key: 'cmdk.private',
            run: () => { show('models'); toTitle(); },
        });

        return out;
    }

    /* ---------- the list ---------- */

    let all = [];
    let shownNow = [];
    let chosen = 0;
    let before = null;
    let held = [];

    const isOpen = () => !box.hidden;

    function matches(cmd, want) {
        if (!want) return true;

        // In the page's language, and by the English word as well.
        const hay = `${T(cmd.kind)} ${T(cmd.key)} ${english(cmd.key)}`.toLocaleLowerCase();

        return want.split(/\s+/).every((part) => hay.includes(part));
    }

    function draw() {
        const want = input.value.trim().toLocaleLowerCase();

        shownNow = all.filter((c) => matches(c, want));

        if (chosen >= shownNow.length) chosen = Math.max(0, shownNow.length - 1);

        list.textContent = '';

        shownNow.forEach((cmd, i) => {
            const row = document.createElement('li');

            row.className = 'palette-item';
            row.id = 'palette-opt-' + cmd.id;
            row.setAttribute('role', 'option');
            row.setAttribute('aria-selected', String(i === chosen));
            row.dataset.cmd = cmd.id;

            const kind = document.createElement('span');

            kind.className = 'palette-kind';
            kind.textContent = T(cmd.kind);
            row.appendChild(kind);

            const name = document.createElement('span');

            name.className = 'palette-name';
            name.textContent = T(cmd.key);
            row.appendChild(name);

            row.addEventListener('click', () => run(cmd));
            list.appendChild(row);
        });

        const none = el('palette-none');

        if (none) none.hidden = shownNow.length > 0;

        const now = shownNow[chosen];

        if (now) input.setAttribute('aria-activedescendant', 'palette-opt-' + now.id);
        else input.removeAttribute('aria-activedescendant');

        const row = now ? list.children[chosen] : null;

        if (row && row.scrollIntoView) row.scrollIntoView({ block: 'nearest' });
    }

    function move(by) {
        if (!shownNow.length) return;

        chosen = (chosen + by + shownNow.length) % shownNow.length;
        draw();
    }

    function run(cmd) {
        // Closed first, so what the command focuses is not behind it.
        close(Boolean(cmd.back));
        cmd.run();
    }

    /* ---------- opening and closing ---------- */

    // The program's own warnings stand above every dialog and stay reachable.
    const above = (child) => child.classList.contains('drive-lost') || child.classList.contains('boot-screen');

    // A dialog that must be answered first (the first run's question) or a
    // start that is not over: the commands wait.
    function mayOpen() {
        // The page was replaced by another (the locked screen of a device
        // not yet connected takes the body's place): there is nothing to
        // command, and making what is shown unreachable would lock it.
        if (box.isConnected === false) return false;

        if (document.body.classList.contains('first-profiles-open')) return false;

        const boot = el('boot-screen');

        return !boot || boot.classList.contains('done');
    }

    function open() {
        if (isOpen()) return true;
        if (!mayOpen()) return false;

        // Over the phone's menu it would be a dialog inside a dialog.
        if (window.pnShell) window.pnShell.closeMenu(false);

        before = document.activeElement || null;
        all = commands();
        chosen = 0;
        input.value = '';
        box.hidden = false;

        held = [];

        for (const child of document.body.children) {
            if (child === box || child.tagName === 'SCRIPT' || above(child)) continue;

            held.push([child, child.inert === true]);
            child.inert = true;
        }

        const opener = el('palette-open');

        if (opener) opener.setAttribute('aria-expanded', 'true');

        draw();
        input.focus();

        return true;
    }

    function close(giveFocusBack) {
        if (!isOpen()) return;

        box.hidden = true;

        // Each part is left as it was found (something else may hold it).
        for (const [child, was] of held) child.inert = was;

        held = [];

        const opener = el('palette-open');

        if (opener) opener.setAttribute('aria-expanded', 'false');

        if (giveFocusBack && before && typeof before.focus === 'function') before.focus();

        before = null;
    }

    el('palette-open')?.addEventListener('click', () => open());

    // On a Mac the key is Cmd, and the button says so.
    if (/Mac|iPhone|iPad/.test((window.navigator && window.navigator.platform) || '')) {
        const opener = el('palette-open');
        const keys = opener && opener.querySelector('kbd');

        if (keys) keys.textContent = 'Cmd+K';

        if (opener) {
            opener.dataset.i18nLabel = 'cmdk.openMac';
            opener.setAttribute('aria-label', T('cmdk.openMac'));
        }
    }

    input.addEventListener('input', () => { chosen = 0; draw(); });

    // A press beside the list closes it.
    box.addEventListener('click', (e) => {
        if (e.target === box) close(true);
    });

    document.addEventListener('keydown', (e) => {
        const k = (e.key || '').toLowerCase();

        // The key by its letter, and by its place where the letter is not
        // a Latin one: on a Bulgarian keyboard the K key types a Cyrillic
        // letter. A Latin layout that has another letter there (Dvorak,
        // Colemak) keeps that letter's own shortcut.
        const atK = e.code === 'KeyK' && !/^[a-z]$/.test(k);

        if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && (k === 'k' || atK)) {
            e.preventDefault();

            if (isOpen()) close(true);
            else open();

            return;
        }

        if (!isOpen()) return;

        if (k === 'escape') {
            e.preventDefault();
            e.stopPropagation();
            close(true);
        } else if (k === 'arrowdown') {
            e.preventDefault();
            move(1);
        } else if (k === 'arrowup') {
            e.preventDefault();
            move(-1);
        } else if (k === 'enter') {
            // Enter that ends a word being composed (an input method) is
            // the word's, not a command.
            if (e.isComposing) return;

            e.preventDefault();

            if (shownNow[chosen]) run(shownNow[chosen]);
        } else if (k === 'tab') {
            // One field and a list chosen with the arrows: the focus stays.
            e.preventDefault();
        }
    }, true);

    window.addEventListener('pn-language', () => { if (isOpen()) draw(); });

    window.pnPalette = { open, close, isOpen, commands };
})();
