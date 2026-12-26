/*
 * What can be done with a finished answer (interface 2.0, the boards Main
 * and PhoneLight of the mock-up): copy it, ask the same question again, have
 * it read aloud. Three words on a wide window, three icons of 44 px on a
 * phone, each with its name for a screen reader.
 *
 * Nothing here gives the page a new power: copying is the browser's own,
 * asking again is the box's own send (refused while a turn runs, as the
 * failed turn's "Try again" is), and reading aloud is the program's voice
 * through the route the conversation already speaks by. When nothing will
 * be heard, the line under the buttons says why: a silent press would read
 * as a broken button.
 *
 * Kept apart from console.js so it runs in node on a small stand-in
 * document (conversation_page_test.go). Everything is written with
 * textContent; the icons are drawn here, shape by shape.
 */
(function () {
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const SVG = 'http://www.w3.org/2000/svg';

    // The icons of the phone board, drawn in the manner of the column's.
    const ICONS = {
        copy: [['rect', { x: 9, y: 9, width: 11, height: 11, rx: 2 }], ['path', { d: 'M5 15V5a1 1 0 0 1 1-1h10' }]],
        repeat: [['path', { d: 'M20 12a8 8 0 1 1-2.3-5.7M20 4v5h-5' }]],
        read: [['path', { d: 'M4 10v4h4l5 4V6L8 10zM16 9a4 4 0 0 1 0 6' }]],
        report: [['path', { d: 'M6 21V4h12l-3 4 3 4H6' }]],
        stop: [['rect', { x: 6, y: 6, width: 12, height: 12, rx: 2 }]],
    };

    function icon(name) {
        const svg = document.createElementNS(SVG, 'svg');

        svg.setAttribute('viewBox', '0 0 24 24');
        svg.setAttribute('width', '18');
        svg.setAttribute('height', '18');
        svg.setAttribute('fill', 'none');
        svg.setAttribute('stroke', 'currentColor');
        svg.setAttribute('stroke-width', '1.8');
        svg.setAttribute('stroke-linecap', 'round');
        svg.setAttribute('stroke-linejoin', 'round');
        svg.setAttribute('aria-hidden', 'true');
        svg.setAttribute('class', 'answer-act-icon');

        for (const [tag, attrs] of ICONS[name]) {
            const shape = document.createElementNS(SVG, tag);

            for (const [k, v] of Object.entries(attrs)) shape.setAttribute(k, String(v));

            svg.appendChild(shape);
        }

        return svg;
    }

    /*
     * Putting words on the clipboard. The browser's own way first; where a
     * page has none (a phone reaching the computer by its address in the
     * home network is not a "secure" page), the older way through a field
     * that is selected and copied. False when neither worked.
     */
    async function copyText(text) {
        const clip = window.navigator && window.navigator.clipboard;

        if (clip && typeof clip.writeText === 'function') {
            try {
                await clip.writeText(text);

                return true;
            } catch {
                // Refused here: the older way below.
            }
        }

        if (!document.body || typeof document.execCommand !== 'function') return false;

        const field = document.createElement('textarea');

        field.value = text;
        field.setAttribute('readonly', '');
        field.setAttribute('aria-hidden', 'true');
        field.className = 'answer-copy-field';
        document.body.appendChild(field);

        let done = false;

        try {
            field.select();
            done = document.execCommand('copy') === true;
        } catch {
            done = false;
        }

        field.remove();

        return done;
    }

    // One answer is read at a time: the row whose reading is under way.
    let readingNow = null;

    // Every row on the page, so a change of language says its line again.
    let rows = [];

    /*
     * The row under one answer.
     *
     *   text      what the assistant said, as it was given
     *   question  what was asked, or empty when nothing was (a greeting)
     *   ask       sends the question again; false when a turn is running
     *   post      posts to the program and gives back its answer
     *   canSpeak  true or false once the program said whether it has a
     *             voice, undefined before that
     *   here      whether this page is on the computer that will speak
     *   mayRead   empty when an answer may be read aloud now, otherwise
     *             the key of the line that says why not (conversation mode
     *             reads every answer itself, and stopping a reading there
     *             would cut the answer being given)
     */
    function actions({ text, question = '', ask, post, canSpeak, here, mayRead } = {}) {
        const row = document.createElement('div');

        row.className = 'answer-actions';

        const group = document.createElement('div');

        group.className = 'answer-acts';
        group.setAttribute('role', 'group');
        group.dataset.i18nLabel = 'ans.label';
        group.setAttribute('aria-label', T('ans.label'));

        const said = document.createElement('p');

        said.className = 'answer-said';
        said.setAttribute('role', 'status');
        said.setAttribute('aria-live', 'polite');
        said.hidden = true;

        const line = { key: '', vars: null };

        function say(key, vars) {
            line.key = key || '';
            line.vars = vars || null;
            said.textContent = key ? T(key, vars) : '';
            said.hidden = !key;
        }

        function button(act, key, name) {
            const b = document.createElement('button');

            b.type = 'button';
            b.className = 'answer-act';
            b.dataset.act = act;
            b.appendChild(icon(name));

            const word = document.createElement('span');

            word.className = 'answer-act-word';
            b.appendChild(word);
            name_(b, key);
            group.appendChild(b);

            return b;
        }

        // A button's word and its name for a screen reader, in the page's
        // language now and whenever that changes (i18n.js fills both).
        function name_(b, key) {
            const word = b.querySelector('.answer-act-word');

            b.dataset.i18nLabel = key;
            b.setAttribute('aria-label', T(key));
            word.dataset.i18n = key;
            word.textContent = T(key);
        }

        const copy = button('copy', 'ans.copy', 'copy');

        copy.addEventListener('click', async () => {
            const done = await copyText(String(text || ''));

            say(done ? 'ans.copied' : 'ans.copyFailed');

            // The older way of copying takes the focus into its field.
            if (document.activeElement !== copy) copy.focus();
        });

        if (question && ask) {
            const again = button('repeat', 'ans.repeat', 'repeat');

            again.addEventListener('click', () => {
                // Refused while another turn runs: said, and nothing sent.
                say(ask(question) === false ? 'ans.busy' : '');
            });
        }

        const read = button('read', 'ans.read', 'read');
        let reading = false;

        function showReading(on) {
            reading = on;
            read.classList.toggle('is-reading', on);
            read.querySelector('.answer-act-icon').replaceWith(icon(on ? 'stop' : 'read'));
            name_(read, on ? 'ans.stop' : 'ans.read');
        }

        read.addEventListener('click', async () => {
            if (!post) return;

            // A second press while it reads stops the voice.
            if (reading) {
                try {
                    await post('/api/interrupt', {});
                } catch {
                    // The voice ends by itself; the line below follows it.
                }

                return;
            }

            // Nothing here can speak: said, and the program is not asked.
            if (canSpeak && canSpeak() === false) {
                say('ans.noVoice');

                return;
            }

            // Not now: the page says why (conversation mode).
            const whyNot = mayRead ? mayRead() : '';

            if (whyNot) {
                say(whyNot);

                return;
            }

            // Another answer is being read: one voice, one answer at a
            // time. A second reading would wait behind the first, and its
            // Stop would stop the wrong one.
            if (readingNow && readingNow.isConnected !== false) {
                say('ans.oneAtATime');

                return;
            }

            // The answer being read is no longer on the page (a new
            // conversation, another one opened): nothing there can be
            // pressed to stop it, so this press does, and reads its own.
            if (readingNow) {
                try {
                    await post('/api/interrupt', {});
                } catch {
                    // Not stopped: this one waits its turn behind it.
                }
            }

            const atTheComputer = !here || here();

            readingNow = row;
            showReading(true);
            say(atTheComputer ? 'ans.reading' : 'ans.readingThere');

            try {
                const answer = (await post('/api/speak', { text: String(text || ''), wait: true })) || {};

                // Every way in which it was not heard to the end has its
                // line: the program was started to make no sound (a
                // preview, a check), there was nothing in it a voice can
                // say, or it is longer than the voice reads at once.
                // Stopped on purpose needs no line.
                if (answer.silent) say('ans.silent');
                else if (answer.nothing) say('ans.nothing');
                else if (answer.stopped) say('');
                else if (answer.cut) say('ans.readPart');
                else say('');
            } catch (err) {
                say('ans.readFailed', { why: (err && err.message) || String(err) });
            } finally {
                // Unless another row took over meanwhile (this one left
                // the page while it was read).
                if (readingNow === row) readingNow = null;

                showReading(false);
            }
        });

        // A message to the maker opens in the mail program, for the person
        // to send. Away from the computer only the address is said.
        button('report', 'ans.report', 'report').addEventListener('click', async () => {
            try {
                if (!post || (here && !here())) throw new Error('away');

                await post('/api/answers/report', { text: String(text || '') });
                say('ans.reportOpen');
            } catch {
                say('ans.reportWrite');
            }
        });

        row.appendChild(group);
        row.appendChild(said);

        rows = rows.filter((r) => r.row.isConnected !== false);
        rows.push({ row, again: () => { if (line.key) said.textContent = T(line.key, line.vars); } });

        return row;
    }

    window.addEventListener('pn-language', () => {
        rows = rows.filter((r) => r.row.isConnected !== false);
        rows.forEach((r) => r.again());
    });

    window.pnAnswer = { actions, copyText };
})();
