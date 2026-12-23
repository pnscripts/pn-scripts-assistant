/*
 * The instrument panel around the conversation.
 *
 * Separate from console.js, which owns the chat, and from brainmap.js, which
 * owns the reactor. This file owns everything that reports state: the clock,
 * the navigation between views, the core strip, the ring gauges, and the audio
 * traces either side of the message box.
 *
 * One rule runs through all of it. Every value displayed here is measured — the
 * processor and memory from the kernel, the disk from the filesystem, the audio
 * from the samples, the counts from the database. Where a figure cannot be
 * obtained the panel says so instead of showing a number. The genre this is
 * drawn from is full of readouts attached to nothing, and they are the one
 * thing worth refusing: a display with invented figures on it teaches the
 * person reading it to ignore all of them, including the true ones.
 */

(function () {
    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => window.pnLang && window.pnLang() === 'bg';
    const count = (n) => Number(n || 0).toLocaleString(bg() ? 'bg-BG' : 'en-GB');

    const get = async (path) => {
        const res = await fetch(path, { headers: { Accept: 'application/json' } });

        if (!res.ok) throw new Error(`${path} -> ${res.status}`);

        return res.json();
    };

    /* ---------- the clock ---------- */

    /*
     * What it is getting through, where the clock used to be.
     *
     * The machine has a clock of its own at the top of the same screen, so
     * this one was a second copy of something nobody was short of. What is
     * genuinely not visible anywhere else is the work nobody asked for: a
     * drive read a bite at a time over hours, and how much of it is left.
     *
     * Read every ten seconds. It changes at the speed of an embedding, so
     * anything faster would be work spent watching work.
     */
    async function tickHeadline() {
        let places = [];
        let remembered = 0;
        let waitingOnYou = 0;

        try {
            const answer = await fetch('/api/places').then((r) => r.json());

            places = answer.places || [];
        } catch (err) {
            return;
        }

        try {
            const status = await fetch('/api/status').then((r) => r.json());

            remembered = (status.memory && status.memory.facts) || status.facts || 0;
            waitingOnYou = (status.memory && status.memory.pending_lessons) || 0;
        } catch (err) {
            remembered = 0;
        }

        // The one being worked through: whatever is attached and has most left.
        let busiest = null;

        for (const p of places) {
            if (!p.reachable || !p.waiting) continue;

            if (!busiest || p.waiting > busiest.waiting) busiest = p;
        }

        if (busiest) {
            const done = busiest.learned || 0;
            const left = busiest.waiting;

            el('headline-what').textContent = T('cc.head.reading', { name: busiest.name });
            el('headline-count').textContent =
                T('cc.head.learned', { done: count(done), left: count(left) });

            return;
        }

        /*
         * Anything waiting on a person comes before anything else.
         *
         * A queue nobody looks at is the brain waiting on somebody who does
         * not know they are being waited on, and that is worth the middle of
         * the screen more than a count of what it already holds.
         */
        if (waitingOnYou > 0) {
            el('headline-what').textContent = T('cc.head.waiting');
            el('headline-count').textContent = waitingOnYou === 1
                ? T('cc.head.oneToKeep')
                : T('cc.head.toKeep', { n: count(waitingOnYou) });

            return;
        }

        /*
         * Nothing being read: what it holds, and anything waiting on a person.
         *
         * The second half is the one that matters — a queue nobody looks at is
         * the brain waiting on somebody who does not know they are being
         * waited on.
         */
        el('headline-what').textContent = places.length
            ? T('cc.head.nothingLeft')
            : T('cc.head.nothingListed');

        el('headline-count').textContent = T('cc.head.remembered', { n: count(remembered) });
    }

    setInterval(tickHeadline, 10000);
    tickHeadline();

    /* ---------- navigation ---------- */

    const views = Array.from(document.querySelectorAll('.view'));
    const navItems = Array.from(document.querySelectorAll('.nav-item'));

    /*
     * Memory is its own screen (interface 2.0, step 3). The memory map card
     * stays where it is on the command centre; asking for "memory" no
     * longer grows it in place.
     */
    const dash = document.querySelector('.dash');

    function show(name) {
        // "See the memory map" grows the map in place, as it always did;
        // Memory itself is a screen of its own (memory.js).
        const focusMap = name === 'memory-map';
        const view = focusMap ? 'console' : name;

        if (dash) {
            dash.classList.toggle('focus-map', focusMap);

            // Going anywhere leaves focus mode, or the destination would be
            // hidden behind it.
            if (!focusMap) dash.classList.remove('focus-talk');
        }

        for (const item of views) item.hidden = item.dataset.view !== view;

        for (const item of navItems) {
            item.classList.toggle('is-active', item.dataset.view === name);

            if (item.dataset.view === name) item.setAttribute('aria-current', 'page');
            else item.removeAttribute('aria-current');
        }

        // The phone's tabs, the title and the shell (shell.js).
        if (window.pnShell) window.pnShell.shown(name, view);

        // A canvas in a hidden card has no size, and gets none back on its own
        // when the card returns. Measuring it again here is what stops the
        // reactor coming back blank.
        if (view === 'console' && window.brainMapResize) {
            requestAnimationFrame(() => window.brainMapResize());
        }
    }

    // Attaching these is what makes the navigation work, and it went missing
    // for a while: an edit that rewrote show() above swallowed the loop that
    // used to follow it, so every entry in the column became inert while
    // continuing to look exactly as before.
    for (const item of navItems) {
        item.addEventListener('click', () => show(item.dataset.view));
    }

    /* ---------- quick commands ---------- */

    /*
     * Every one of these does something. A dashboard full of buttons that only
     * look like buttons is the same failure as a dashboard full of numbers that
     * only look like numbers.
     */
    const commands = {
        new: () => window.brainCommands && window.brainCommands.newConversation(),
        talk: () => window.brainCommands && window.brainCommands.talk(),
        memory: () => show('memory'),
        system: () => show('system'),
    };

    for (const button of document.querySelectorAll('[data-command]')) {
        button.addEventListener('click', () => {
            const run = commands[button.dataset.command];

            if (run) run();
        });
    }

    const newButton = el('new-conversation');

    if (newButton) newButton.addEventListener('click', commands.new);

    /* ---------- the buttons in the status bar ---------- */

    /*
     * Any button that names a view, not only the ones in the status bar.
     *
     * A panel is often the place a question starts — three dials say the
     * processor is busy, and the next question is which core — so the way
     * through to the answer belongs on the panel that raised it, and not only
     * in the rail down the side.
     */
    for (const button of document.querySelectorAll('button[data-view]:not(.nav-item)')) {
        button.addEventListener('click', () => {
            // Through the place's own entry when it has one (the phone's
            // tabs, the profiles chip): the scripts that load a view listen
            // for a press on its entry.
            const item = document.querySelector(`.nav-item[data-view="${button.dataset.view}"]`);

            if (item) item.click();
            else show(button.dataset.view);
        });
    }

    window.pnShow = show;

    const bell = el('bell');

    if (bell) {
        bell.addEventListener('click', () => {
            const card = document.querySelector('[data-area="waiting"]');

            if (!card) return;

            show('console');
            card.classList.add('flash');
            setTimeout(() => card.classList.remove('flash'), 1400);
            card.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
        });
    }

    const focusButton = el('focus-button');

    // The button's words follow whether the conversation has the screen.
    function sayFocus() {
        if (!focusButton || !dash) return;

        focusButton.querySelector('span').textContent = dash.classList.contains('focus-talk')
            ? T('cc.unfocus')
            : T('cc.focus');
    }

    if (focusButton) {
        focusButton.addEventListener('click', () => {
            if (!dash) return;

            const on = !dash.classList.contains('focus-talk');

            dash.classList.remove('focus-map');
            dash.classList.toggle('focus-talk', on);
            sayFocus();

            show('console');
        });
    }

    /* ---------- what the brain is doing ---------- */

    /*
     * The voice state text, taken from the same signal the reactor uses.
     *
     * brainMapState is wrapped rather than duplicated so there is exactly one
     * place the conversation reports its state from. Two independent copies of
     * "what is happening now" is how they end up disagreeing.
     */
    const stateWords = {
        // Waiting is the microphone being open and the room being discarded.
        // It reads differently from Listening on purpose: the two look the
        // same from outside, and only one of them means the brain is paying
        // attention to you.
        waiting: 'cc.state.waiting',
        listening: 'cc.state.listening',
        thinking: 'cc.state.thinking',
        speaking: 'cc.state.speaking',
        idle: 'cc.state.idle',

        /*
         * The states this panel used to have no word for.
         *
         * Reading a file and learning a folder both arrived here as "Idle",
         * so the one panel somebody looks at to find out whether the brain is
         * doing anything said it was doing nothing — during the two kinds of
         * work that take the longest.
         */
        tool: 'cc.state.tool',
        hearing: 'cc.state.hearing',
        learning: 'cc.state.learning',
    };

    let talkState = 'idle';

    const passThrough = window.brainMapState;

    window.brainMapState = function (state) {
        talkState = state || 'idle';

        if (passThrough) passThrough(state);

        const label = el('voice-state');

        if (label) {
            label.textContent = T(stateWords[talkState] || 'cc.state.idle');
            label.className = 'voice-state';

            /*
             * Coloured from the shared palette rather than from three classes
             * of its own, so the word agrees with the light under it and with
             * the same moment drawn anywhere else on the page.
             */
            label.dataset.status = window.brainStatusOf
                ? window.brainStatusOf(talkState)
                : 'idle';
        }
    };

    /* ---------- audio traces ---------- */

    /*
     * Bars showing the sound that is actually present.
     *
     * The history comes from brainmap.js, which is already polling the level;
     * a second poller would double the requests to show the same number twice.
     *
     * Flat means silence. That is worth stating because the easy version of
     * this — bars driven by a random walk while the state is "listening" —
     * looks better and tells you nothing, and you would never know which one
     * you had.
     */
    /*
     * Sizes are measured on resize, not on every frame.
     *
     * getBoundingClientRect forces the browser to settle pending layout before
     * it can answer. Calling it on three canvases fourteen times a second, in
     * the middle of drawing, made the page recompute its layout twenty-eight
     * times a second to find out three numbers that only change when the window
     * does.
     */
    const traceSize = new WeakMap();

    function measureTrace(canvas) {
        const rect = canvas.getBoundingClientRect();

        if (rect.width < 2 || rect.height < 2) return null;

        const dpr = Math.min(window.devicePixelRatio || 1, 2);
        const size = { w: rect.width, h: rect.height };

        canvas.width = Math.floor(rect.width * dpr);
        canvas.height = Math.floor(rect.height * dpr);
        canvas.getContext('2d').setTransform(dpr, 0, 0, dpr, 0, 0);

        traceSize.set(canvas, size);

        return size;
    }

    function drawTrace(canvas, reading) {
        let rect = traceSize.get(canvas);

        // Re-measure when the element is no longer the size it was cached at.
        //
        // The cache exists so layout is not forced on every frame, but a size
        // taken once is wrong the moment the stylesheet moves the element —
        // which is how these ended up drawing into a box of the wrong shape
        // after the bar was rebuilt, and looking simply absent.
        if (!rect || Math.abs(canvas.clientWidth - rect.w) > 1) {
            rect = measureTrace(canvas);
        }

        // Not on the screen yet: nothing was drawn, and the caller is told.
        if (!rect) return false;

        const ctx = canvas.getContext('2d');

        ctx.clearRect(0, 0, rect.w, rect.h);

        // A quiet room is a flat line, and a flat line has to be visible or the
        // instrument reads as broken rather than as still. The colour says
        // which of you is making the sound; the baseline says it is listening.
        const colour = reading.source === 'voice' ? '#7bffa8'
            : reading.source === 'mic' ? '#5fe3f5'
                : '#3d6b80';

        const bars = Math.max(8, Math.floor(rect.w / 4));
        const gap = rect.w / bars;
        const middle = rect.h / 2;

        ctx.fillStyle = colour;

        // The pair either side of the message box are mirrored, so the newest
        // sound is nearest the box on both sides and they read as one
        // instrument rather than as the same picture printed twice.
        const mirrored = canvas.id === 'wave-left';

        for (let i = 0; i < bars; i++) {
            const age = mirrored ? i : bars - 1 - i;
            const index = (reading.pos - 1 - age + reading.points * 2) % reading.points;
            const sample = reading.wave[index] || 0;

            // A floor of two pixels, so a silent room is a line rather than an
            // empty box that looks broken.
            const h = Math.max(2, sample * (rect.h - 4));

            ctx.fillRect(i * gap, middle - h / 2, Math.max(1, gap - 1.5), h);
        }

        return true;
    }

    const traces = [el('voicewave'), el('wave-left'), el('wave-right')].filter(Boolean);

    const pill = el('talk-pill');

    /*
     * Redrawn at the rate the readings arrive, not at the rate the screen
     * refreshes.
     *
     * The level is polled every ninety milliseconds, so drawing three canvases
     * sixty times a second redrew the same numbers five times over. It also
     * carried a canvas shadow on every bar, which is the most expensive thing
     * a canvas can be asked for and was being spent on a strip forty pixels
     * high. Both are gone.
     */
    const TRACE_EVERY = 70;
    let lastTrace = 0;

    /*
     * Woken when a reading is due, not at every frame of the screen to turn
     * four in five of them down (pace.js, frameIn). Without pace.js, as
     * before.
     */
    const traceIn = window.pnPace && window.pnPace.frameIn
        ? window.pnPace.frameIn
        : (wait, fn) => requestAnimationFrame(fn);

    /*
     * A quiet room is a flat line, and a flat line is drawn once.
     *
     * The readings move on through the trace whether or not there is sound
     * in them, so the same line used to be cleared and drawn again fourteen
     * times a second, each time a frame for the page, the compositor, the
     * program and the display. What is kept per canvas is the picture it
     * shows and the width it was drawn at; nothing is kept while there is
     * anything but noughts in the trace.
     */
    const STILL_EVERY = 250;
    const still = new Map();

    function stillPicture(reading) {
        for (const sample of reading.wave) {
            if (sample) return '';
        }

        return 'still:' + (reading.source || '');
    }

    // Measured again when the window changes size, which empties the
    // canvas, so its flat line is owed again. Listened for once: this used
    // to be added inside the loop, by every frame it turned down.
    window.addEventListener('resize', () => {
        for (const canvas of traces) {
            measureTrace(canvas);
            still.delete(canvas);
        }
    });

    function drawTraces(now) {
        if (now - lastTrace < TRACE_EVERY) {
            traceIn(TRACE_EVERY - (now - lastTrace), drawTraces);

            return;
        }

        lastTrace = now;

        const reading = window.brainLevel ? window.brainLevel() : null;

        const picture = reading ? stillPicture(reading) : '';

        if (reading) {
            for (const canvas of traces) {
                const shown = picture + '@' + canvas.clientWidth;

                if (picture && still.get(canvas) === shown) continue;

                // Kept only when it was really drawn: a canvas that has no
                // size yet is tried again until it has one.
                if (drawTrace(canvas, reading) && picture) still.set(canvas, shown);
                else still.delete(canvas);
            }

            // Lit by sound that is really there, and in the colour of whoever
            // is making it.
            if (pill) {
                const want = 'talk-pill'
                    + (reading.source === 'voice' ? ' voice'
                        : reading.source && reading.level > 0.02 ? ' live' : '');

                // Only when it changes. Assigning the same string still costs a
                // style recalculation, and it restarts the glow transition, so
                // the pill was permanently mid-fade.
                if (pill.className !== want) pill.className = want;
            }
        }

        // With nothing to draw it looks four times a second whether there
        // is sound again; the readings themselves come once a second then.
        traceIn(picture ? STILL_EVERY : TRACE_EVERY, drawTraces);
    }

    requestAnimationFrame(drawTraces);

    /* ---------- the core rows ---------- */

    /*
     * Six subsystems, each showing what it is actually doing.
     *
     * Built from the capability list the running program reports rather than
     * from configuration, so a voice that is configured but not installed reads
     * as unavailable instead of as ready.
     */
    function renderRows(host, rows) {
        if (!host) return;

        host.innerHTML = '';

        for (const r of rows) {
            const row = document.createElement('div');
            row.className = `row ${r.tone || ''}`;

            const icon = document.createElement('span');
            icon.className = 'row-icon';
            icon.textContent = r.mark;

            const text = document.createElement('span');
            text.className = 'row-text';

            const name = document.createElement('span');
            name.className = 'row-name';
            name.textContent = r.name;

            const state = document.createElement('span');
            state.className = 'row-state';
            state.textContent = r.state;

            text.append(name, state);
            row.append(icon, text);
            host.append(row);
        }
    }

    const COLOURS = {
        project: '#4dd0e1',
        document: '#7bc47f',
        conversation: '#f0b26b',
        website: '#b39ddb',
        unknown: '#7d8b9c',
    };

    function gigabytes(bytes) {
        const figure = (bytes / 1e9).toFixed(1);

        // A unit, the same in both languages; only the decimal mark differs.
        return bg() ? `${figure.replace('.', ',')} GB` : `${figure}GB`;
    }

    // Where a memory was learned, as the bars and the legend name it.
    const CATEGORIES = ['project', 'document', 'conversation', 'website', 'unknown'];

    function categoryName(name) {
        return CATEGORIES.includes(name) ? T(`cc.category.${name}`) : name;
    }

    /*
     * The count beside "Waiting for you" and on the bell.
     *
     * Counted again whenever the cards are drawn (console.js calls it after
     * every redraw of the list), not only when the status is polled: after
     * the last card was answered the count stayed 1 for up to five seconds
     * while the list under it was already empty (seen in a walk, 20.11.2026).
     */
    let lessonsWaiting = 0;

    function countWaiting() {
        // The lessons waiting, for the phone's Memory tab and its menu
        // (phone.js): the same number, from the same read of the status.
        if (window.pnCount) window.pnCount('memory', lessonsWaiting);

        const waitingCount = el('waiting-count');
        const waitingEmpty = el('waiting-empty');

        if (waitingCount) {
            const approvals = el('approvals');
            const lessons = el('lessons');

            /*
             * The badge counts what is waiting; the list shows the first
             * hundred of it.
             *
             * It used to count the cards on screen, which made it a report on
             * the fetch rather than on the queue: /api/lessons returns a
             * hundred at a time, so the badge read exactly 100 while the
             * figure opposite read 9197. Both were describing the same list.
             *
             * Approvals are not paged — there are never many — so those can be
             * counted where they are drawn. Lessons come from the status
             * count, which is the whole queue.
             */
            const onScreen = (approvals ? approvals.children.length : 0)
                + (lessons ? lessons.children.length : 0);

            /*
             * A card that waits for the office after its person's yes
             * (2.0.0) waits for somebody else: it stays in the list, with
             * its own heading, and is not counted as waiting for this
             * person. What of the office does wait for them is counted
             * beside "Business" on the rail.
             */
            const forMe = approvals
                ? Array.from(approvals.children).filter((c) => !(c && c.dataset && c.dataset.office === 'waiting')).length : 0;
            const total = forMe + lessonsWaiting;

            waitingCount.textContent = total;
            waitingCount.hidden = total === 0;

            const badge = el('bell-count');

            if (badge) {
                badge.textContent = total;
                badge.hidden = total === 0;
            }

            /*
             * Say plainly that there is more behind the list, so a queue that
             * does not shrink when you clear the visible cards is explained
             * before it is noticed.
             */
            const more = el('waiting-more');

            if (more) {
                const behind = total - onScreen;

                more.textContent = behind > 0
                    ? T('cc.more', { shown: onScreen, behind: count(behind) })
                    : '';
                more.hidden = behind <= 0 || onScreen === 0;
            }

            // Keyed to the cards, not the count: "nothing needs a decision"
            // has to agree with an empty panel underneath it.
            if (waitingEmpty) waitingEmpty.hidden = onScreen > 0;
        }
    }

    // Counted again from the cards on screen; given a number, that is the
    // lessons waiting, from a status console.js just read.
    window.pnCountWaiting = (lessons) => {
        if (typeof lessons === 'number') lessonsWaiting = lessons;

        countWaiting();
    };

    function renderStatus(status) {
        // The shell's own lines read the same answer (shell.js): no second poll.
        window.dispatchEvent(new CustomEvent('pn-status', { detail: status }));

        const memory = status.memory || {};
        const storage = status.storage || {};
        const waiting = memory.pending_lessons ?? 0;

        const text = (id, value) => {
            const node = el(id);

            if (node) node.textContent = value;
        };

        // Providers, with whether they can actually be reached.
        renderRows(el('provider-rows'), (status.providers || []).map((p) => ({
            mark: (p.name || '?').slice(0, 2).toUpperCase(),
            name: p.name,
            state: !p.permitted ? T('cc.provider.notPermitted')
                : p.reachable ? (p.default ? T('cc.provider.inUse') : T('cc.provider.reachable'))
                    : T('cc.provider.unreachable'),
            tone: !p.permitted ? 'off' : p.reachable ? 'ok' : 'warn',
        })));

        // One place each. The three stat-* readouts were the same numbers
        // again in a panel that has gone; writing to elements that no longer
        // exist is how a removed panel comes back looking half-alive.
        text('fig-facts', memory.facts ?? '…');
        text('fig-convos', memory.conversations ?? '…');

        /*
         * The loading screen is told, rather than left to guess.
         *
         * These are the two things it waits on from here: that the brain
         * answered at all, and that its name is on the screen. See boot.js —
         * a loading screen that polls for signs of life is one that is wrong
         * about them.
         */
        if (window.brainBooted) {
            window.brainBooted('answered');

            if (status.name) {
                if (window.brainBootName) window.brainBootName(status.name);

                window.brainBooted('named');
            }
        }

        text('core-title', status.name || T('cc.assistant'));
        text('core-sub', status.model ? `${status.provider} · ${status.model}` : T('cc.noModel'));

        text('owner-name', status.owner || status.name || '…');

        // The lessons waiting, from the whole queue; the cards are counted
        // where they are drawn (countWaiting).
        lessonsWaiting = waiting;
        countWaiting();

        // Counts beside the places they belong to, as a nav should have.
        const badge = (view, count) => {
            const item = document.querySelector(`.nav-item[data-view="${view}"]`);

            if (!item) return;

            let tag = item.querySelector('.nav-count');

            if (!count) {
                if (tag) tag.remove();

                return;
            }

            if (!tag) {
                tag = document.createElement('span');
                tag.className = 'nav-count';
                item.append(tag);
            }

            tag.textContent = count;
        };

        badge('memory', memory.facts || 0);

        renderPrivacyFacts(status);
        renderCategories(memory.categories || {});
        renderCapabilities(status.capabilities || []);
        renderLegend(memory.categories || {});
        renderDiskGauge(storage);
    }

    function renderPrivacyFacts(status) {
        const facts = el('privacy-facts');

        if (!facts) return;

        const mode = status.privacy?.mode;
        const rows = [
            [T('cc.fact.mode'), ['open', 'research', 'private'].includes(mode) ? T(`cc.mode.${mode}`) : (mode || T('cc.unknown'))],
            [T('cc.fact.provider'), status.provider || T('cc.none')],
            [T('cc.fact.model'), status.model || T('cc.none')],
            [T('cc.fact.folder'), status.storage?.path || T('cc.unknown')],
        ];

        facts.innerHTML = '';

        for (const [k, v] of rows) {
            const key = document.createElement('div');
            key.className = 'k';
            key.textContent = k;

            const val = document.createElement('div');
            val.className = 'v';
            val.textContent = v;

            facts.append(key, val);
        }
    }

    function renderCategories(categories) {
        const host = el('category-breakdown');

        if (!host) return;

        const entries = Object.entries(categories).sort((a, b) => b[1] - a[1]);
        const most = entries.length ? entries[0][1] : 1;

        host.innerHTML = '';

        for (const [name, count] of entries) {
            const row = document.createElement('div');
            row.className = 'bar-row';

            const head = document.createElement('div');
            head.className = 'bar-head';
            head.innerHTML = `<span></span><b></b>`;
            head.firstChild.textContent = categoryName(name);
            head.lastChild.textContent = count;

            const track = document.createElement('div');
            track.className = 'bar-track';

            const fill = document.createElement('div');
            fill.className = 'bar-fill';
            fill.style.width = `${(count / most) * 100}%`;
            fill.style.background = COLOURS[name] || COLOURS.unknown;

            track.append(fill);
            row.append(head, track);
            host.append(row);
        }
    }

    /*
     * What the brain can actually do, one tile each.
     *
     * The names come from the running program, which reports a capability only
     * when the thing behind it is present and working — so a voice that is
     * configured but not installed does not appear here at all.
     */
    const capabilityNames = {
        memory: ['cc.cap.memory', 'cc.cap.memoryWhat'],
        recall: ['cc.cap.recall', 'cc.cap.recallWhat'],
        'memory-map': ['nav.memory', 'cc.cap.mapWhat'],
        speech: ['cc.cap.voice', 'cc.cap.voiceWhat'],
        listening: ['cc.cap.listening', 'cc.cap.listeningWhat'],
    };

    function renderCapabilities(capabilities) {
        const host = el('capabilities');

        if (!host) return;

        host.innerHTML = '';

        for (const name of capabilities) {
            const named = capabilityNames[name];
            const known = named
                ? [T(named[0]), T(named[1])]
                : name.startsWith('model:')
                    ? [T('cc.fact.model'), T('cc.cap.modelWhat', { model: name.slice(6) })]
                    : [name, T('cc.cap.available')];

            const tile = document.createElement('div');
            tile.className = 'tile-card ok';

            const icon = document.createElement('span');
            icon.className = 'row-icon';
            icon.textContent = known[0].slice(0, 1).toUpperCase();

            const text = document.createElement('span');
            text.className = 'row-text';

            const title = document.createElement('span');
            title.className = 'row-name';
            title.textContent = known[0];

            const state = document.createElement('span');
            state.className = 'row-state';
            state.textContent = known[1];

            text.append(title, state);
            tile.append(icon, text);
            host.append(tile);
        }
    }

    function renderLegend(categories) {
        const host = el('legend');

        if (!host) return;

        host.innerHTML = '';

        for (const name of Object.keys(categories)) {
            const item = document.createElement('div');
            item.className = 'legend-item';

            const swatch = document.createElement('span');
            swatch.className = 'legend-swatch';
            swatch.style.background = COLOURS[name] || COLOURS.unknown;

            const label = document.createElement('span');
            label.textContent = `${categoryName(name)} · ${categories[name]}`;

            item.append(swatch, label);
            host.append(item);
        }
    }

    /* ---------- ring gauges ---------- */

    // The circumference of the arc in the markup, 2 * pi * 18.
    const RING = 113.1;

    function setGauge(id, valueId, percent, text) {
        const ring = el(id);
        const label = el(valueId);

        if (!ring || !label) return;

        if (percent === null || percent === undefined || percent < 0) {
            // Not measurable on this machine. The ring is left empty and the
            // reading says so, rather than resting at zero — which would be a
            // figure, and a wrong one.
            ring.style.strokeDashoffset = RING;
            ring.className.baseVal = 'gauge-fill unknown';
            label.textContent = '…';

            return;
        }

        const clamped = Math.max(0, Math.min(100, percent));

        ring.style.strokeDashoffset = RING * (1 - clamped / 100);
        ring.className.baseVal = `gauge-fill${clamped >= 90 ? ' hot' : clamped >= 70 ? ' warm' : ''}`;
        label.textContent = text ?? `${Math.round(clamped)}%`;
    }

    function renderDiskGauge(storage) {
        if (!storage || !storage.total_bytes) {
            setGauge('gauge-disk', 'disk-value', -1);

            return;
        }

        setGauge('gauge-disk', 'disk-value',
            (storage.used_bytes / storage.total_bytes) * 100);
    }

    // machine words: begin
    // What the note under the dials says: why answers take the time they
    // do where the load is read, and otherwise exactly what is missing. A
    // system that reports its memory and not its load (Windows) is not told
    // that no figure is shown.
    function machineNoteKey(load) {
        if (load.available) return 'cc.machine.why';

        return load.memory_total_bytes ? 'cc.machine.memoryOnly' : 'cc.machine.noLoad';
    }

    // Memory in words. Used memory of 0 is a system that says only how much
    // there is, never a computer using none.
    function memoryWords(load) {
        if (!load.memory_total_bytes) return T('cc.machine.notMeasurable');

        if (!load.memory_used_bytes) return T('cc.machine.total', { total: gigabytes(load.memory_total_bytes) });

        return T('cc.machine.of', { used: gigabytes(load.memory_used_bytes), total: gigabytes(load.memory_total_bytes) });
    }
    // machine words: end

    async function pollMachine() {
        try {
            const load = await get('/api/machine');

            setGauge('gauge-cpu', 'cpu-value', load.cpu_percent);
            setGauge('gauge-ram', 'ram-value', load.memory_percent);

            // Negative means the card could not be asked, which the gauge shows
            // as unknown rather than as nought — a card reporting zero and a
            // card that cannot be read look identical on a dial and are not.
            setGauge('gauge-gpu', 'gpu-value', load.gpu_known ? load.gpu_percent : -1);

            renderDrives(load.drives || []);

            const detail = el('machine-detail');

            if (detail) {
                const rows = [
                    [T('cc.machine.processors'), load.cores ? T('cc.machine.cores', { n: load.cores }) : T('cc.unknown')],
                    [T('cc.machine.load'), load.cpu_percent >= 0
                        ? `${load.cpu_percent.toFixed(0)}%` : T('cc.machine.notMeasurable')],
                    [T('cc.machine.memory'), memoryWords(load)],
                    [T('cc.machine.graphics'), load.gpu_known
                        ? T('cc.machine.clock', { n: load.gpu_percent.toFixed(0) })
                        : T('cc.machine.noGraphics')],
                ];

                detail.innerHTML = '';

                for (const [k, v] of rows) {
                    const key = document.createElement('div');
                    key.className = 'k';
                    key.textContent = k;

                    const val = document.createElement('div');
                    val.className = 'v';
                    val.textContent = v;

                    detail.append(key, val);
                }
            }

            const note = el('machine-note');

            if (note) {
                note.textContent = T(machineNoteKey(load));

                // One line in the panel, the whole sentence on hover: the
                // panel is as tall as the dials, and a second line was cut
                // in half at the panel's edge. Where even one line has no
                // room (1440 by 900 and smaller) it is not drawn half
                // visible: the sentence is the dials' tooltip instead.
                note.title = note.textContent;

                const card = note.closest('.card');
                const dials = card && card.querySelector('.gauges');

                if (dials) dials.title = note.textContent;

                note.hidden = false;
                note.hidden = Boolean(card) && note.offsetTop + note.offsetHeight > card.clientHeight - 6;
            }
        } catch {
            setGauge('gauge-cpu', 'cpu-value', -1);
            setGauge('gauge-ram', 'ram-value', -1);
        }
    }

    /*
     * Every drive, not only the one the brain lives on.
     *
     * An external disk filling up is the same kind of fact as memory filling
     * up, and on this machine the brain's own data is on one — so leaving them
     * out of the monitor meant the most likely thing to run out was the one
     * thing not being watched.
     */
    function renderDrives(drives) {
        const host = el('monitor-drives');

        if (!host) return;

        host.innerHTML = '';

        for (const drive of drives) {
            const row = document.createElement('div');

            row.className = 'drive' + (drive.current ? ' current' : '');

            const path = document.createElement('span');
            path.className = 'drive-path';
            path.textContent = drive.mount_point + (drive.removable ? `  ·  ${T('cc.drive.removable')}` : '');

            const free = document.createElement('span');
            free.className = 'drive-free';

            const used = drive.total_bytes
                ? Math.round(((drive.total_bytes - drive.free_bytes) / drive.total_bytes) * 100)
                : 0;

            free.textContent = T('cc.drive.freeUsed', { free: gigabytes(drive.free_bytes), used });

            row.append(path, free);
            host.append(row);
        }
    }

    async function pollStatus() {
        try {
            renderStatus(await get('/api/status'));
        } catch {
            /* console.js reports the connection; this panel just goes stale. */
        }
    }

    // The load moves second by second; everything else does not.
    setInterval(pollMachine, 2000);
    setInterval(pollStatus, 5000);

    pollMachine();
    pollStatus();

    // Everything drawn here is drawn again in the language just chosen.
    window.addEventListener('pn-language', () => {
        tickHeadline();
        pollMachine();
        pollStatus();
        sayFocus();
        window.brainMapState(talkState);
    });
})();
