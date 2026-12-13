/*
 * The phone's own pieces of interface 2.0 (the boards PhoneLight and
 * MenuPhoneLight of the mock-up): the counts on the four tabs and beside the
 * menu's sections, and on a connected device the block "This phone" with
 * the way to disconnect it.
 *
 * It polls nothing. A count is what a screen's own script last read, told
 * here through window.pnCount (dashboard.js for the lessons waiting, from
 * the status it already reads; day.js, maildesk.js, code.js and routines.js
 * after each of their reads). On a narrow window those screens are read once
 * at the start, when the window becomes narrow, when the menu is opened, and
 * after an answer or a decision, so a count is not left as it was before
 * something changed it. Such a read is quiet: what it cannot read is not
 * said on a screen nobody opened.
 *
 * The block is drawn from what the Settings screen reads (/api/preferences
 * says which device is asking); the assistant's own window is no device and
 * asks nothing. Disconnecting is the same request as on the Settings
 * screen, after the same question. Runs in node on a small stand-in
 * document (conversation_page_test.go).
 */
(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);

    const narrow = window.matchMedia ? window.matchMedia('(max-width: 760px)') : null;
    const isNarrow = () => Boolean(narrow && narrow.matches);

    /* ---------- the counts ---------- */

    // What is counted where, and the words for one and for more.
    const WORDS = {
        day: ['phone.n.today', 'phone.n.today'],
        memory: ['phone.n.waitsOne', 'phone.n.waitsMany'],
        mail: ['phone.n.draft', 'phone.n.drafts'],
        code: ['phone.n.waitsOne', 'phone.n.waitsMany'],
        routines: ['phone.n.waitsOne', 'phone.n.waitsMany'],
    };

    const counts = {};

    function words(view) {
        const n = counts[view] || 0;

        return n > 0 ? T(WORDS[view][n === 1 ? 0 : 1], { n }) : '';
    }

    function drawCounts() {
        for (const view of Object.keys(WORDS)) {
            const said = words(view);
            const n = counts[view] || 0;

            // Beside the section on the menu screen, in words.
            const line = document.querySelector(`.nav-count-said[data-count="${view}"]`);

            if (line) {
                line.textContent = said;
                line.hidden = !said;
            }

            // On the tab, the number; the words are the tab's name for a
            // screen reader while there is something to count.
            const tab = document.querySelector(`.tab-item[data-view="${view}"]`);

            if (!tab) continue;

            const badge = tab.querySelector('.tab-count');
            const name = tab.querySelector('span[data-i18n]');

            if (badge) {
                badge.textContent = n > 99 ? '99+' : String(n);
                badge.hidden = n <= 0;
            }

            if (said && name) tab.setAttribute('aria-label', `${T(name.dataset.i18n)}, ${said}`);
            else tab.removeAttribute('aria-label');
        }
    }

    // Told by the screen that read it: how many, for which section.
    window.pnCount = (view, count) => {
        if (!(view in WORDS)) return;

        const n = Number(count);

        counts[view] = Number.isFinite(n) && n > 0 ? Math.floor(n) : 0;
        drawCounts();
    };

    // The drafts counted before this script ran (maildesk.js).
    if (typeof window.pnMailDrafts === 'number') window.pnCount('mail', window.pnMailDrafts);

    // The assistant's own window (desk.js), as against a device or a
    // browser somebody pointed at the address.
    const theWindow = () => Boolean(window.pnDesk && window.pnDesk.here && window.pnDesk.here());

    /*
     * Reading the screens that count, each by its own script. Only on a
     * narrow window, where the tabs and the menu screen are; one read at a
     * time, and a second asked meanwhile is done once after it.
     */
    let reading = false;
    let again = false;

    async function recount() {
        if (!isNarrow()) return;

        if (reading) {
            again = true;

            return;
        }

        reading = true;

        try {
            await Promise.allSettled([
                window.pnDay && window.pnDay.load ? window.pnDay.load(false, true) : null,
                window.pnRoutines && window.pnRoutines.load ? window.pnRoutines.load(true) : null,
                // The Code screen is read in the window only (the program
                // refuses it to anybody else): nobody else asks.
                theWindow() && window.pnCode && window.pnCode.load ? window.pnCode.load(true) : null,
            ]);
        } finally {
            reading = false;
        }

        if (again) {
            again = false;
            recount();
        }
    }

    /* ---------- this phone ---------- */

    let me = null;
    let reach = null;
    let name = '';
    let asking = false;

    function where() {
        if (!reach) return '';
        if (reach.reach !== 'network') return T('phone.whereHere');

        return T(reach.outside ? 'phone.whereOutside' : 'phone.whereNetwork');
    }

    function say(text) {
        const said = el('menu-device-said');

        if (!said) return;

        said.textContent = text || '';
        said.hidden = !text;
    }

    function drawDevice() {
        const block = el('menu-device');

        if (!block) return;

        // Only a connected device has it: the computer's own window is not
        // a phone, and has nothing to disconnect.
        block.hidden = !me;

        const note = el('menu-device-note');

        if (note) note.hidden = !me;

        if (!me) return;

        const device = me.name || T('prefs.unnamed');

        el('menu-device-name').textContent = name
            ? T('phone.with', { device, name })
            : device;
        el('menu-device-where').textContent = where();
        el('menu-device-off').hidden = asking;
        el('menu-device-ask').hidden = !asking;
    }

    /*
     * Which device this is. The assistant's own window is none and asks
     * nothing; a page the program once answered without naming a device is
     * none for as long as it is open (who a page is does not change). A
     * device reads again when its menu is opened, since where it works can
     * be changed at the computer meanwhile. The read is given up after 15
     * seconds: the program asks the one that runs models on the way.
     */
    let notADevice = false;

    async function readDevice() {
        if (notADevice || theWindow()) return;

        const giveUp = typeof AbortSignal === 'function' && AbortSignal.timeout ? AbortSignal.timeout(15000) : undefined;

        try {
            const res = await fetch('/api/preferences', { headers: { Accept: 'application/json' }, signal: giveUp });

            if (!res.ok) return;

            const data = await res.json();

            me = data.me || null;
            reach = data.phone || null;
            notADevice = !me;
        } catch {
            // Not read: the block stays as it was.
        }

        drawDevice();
    }

    async function leave() {
        // Only as the answer to the question shown.
        if (!asking) return;

        say('');

        let status = 0;

        try {
            const res = await fetch('/api/paired/me', { method: 'DELETE', headers: { Accept: 'application/json' } });

            status = res.status;

            // 401: no longer connected (taken away at the computer
            // meanwhile). The page is read again all the same.
            if (!res.ok && status !== 401) throw new Error(String(status));
        } catch {
            say(T('phone.offFailed'));

            return;
        }

        // The door is closed behind it: the page shows the locked screen.
        if (window.location && window.location.reload) window.location.reload();
    }

    el('menu-device-off')?.addEventListener('click', () => {
        asking = true;
        drawDevice();
        el('menu-device-no')?.focus();
    });

    el('menu-device-no')?.addEventListener('click', () => {
        asking = false;
        drawDevice();
        el('menu-device-off')?.focus();
    });

    el('menu-device-yes')?.addEventListener('click', leave);

    /* ---------- when ---------- */

    // The menu screen is opened: its counts and its block are read now.
    el('menu-open')?.addEventListener('click', () => {
        asking = false;
        say('');
        drawDevice();
        recount();
        readDevice();
    });

    let started = false;

    window.addEventListener('pn-status', (e) => {
        name = (e.detail && e.detail.name) || name;

        // The first status: the program answers, so the tabs can count.
        if (!started) {
            started = true;
            recount();
        }

        if (me) drawDevice();
    });

    window.addEventListener('pn-answered', recount);
    window.addEventListener('pn-decided', recount);

    // A window made narrow after the start has its tabs count too.
    if (narrow) {
        const became = () => { if (narrow.matches && started) recount(); };

        if (narrow.addEventListener) narrow.addEventListener('change', became);
        else if (narrow.addListener) narrow.addListener(became);
    }

    window.addEventListener('pn-language', () => {
        drawCounts();
        drawDevice();
    });

    drawCounts();
    drawDevice();

    window.pnPhone = { recount, readDevice, counts: () => ({ ...counts }) };
})();
