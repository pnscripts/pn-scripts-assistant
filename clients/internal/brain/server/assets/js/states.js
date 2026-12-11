/*
 * Empty places and errors (interface 2.0, the boards StatesLight/Dark,
 * StatesPhoneLight/Dark and StatesEmptyPhoneLight/Dark of the mock-up).
 *
 * What somebody sees when there is nothing yet, or when something does not
 * work, always with the next step: an empty conversation offers examples, a
 * turn that failed says the conversation is kept and offers to try again or
 * to choose a lighter model, and a page that cannot reach the program says
 * so in a card, with when it last could and a way to try at once.
 *
 * Kept apart from console.js so each piece can be run in node on a small
 * stand-in document (states_page_test.go). Everything is written with
 * textContent: an error's reason is the program's own words, and an example
 * is put in the box, never sent by itself.
 */
(function () {
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);

    function make(tag, cls, text) {
        const e = document.createElement(tag);

        if (cls) e.className = cls;
        if (text !== undefined) e.textContent = text;

        return e;
    }

    // The examples are things the assistant can do on any computer: a
    // reminder, a search of the person's documents, a translation, a fact
    // to remember. Pressing one puts it in the box to change or send.
    const EXAMPLES = ['states.ex.remind', 'states.ex.find', 'states.ex.translate', 'states.ex.remember'];

    /*
     * The empty conversation, drawn into the box given (#boot): a heading, a
     * line, and the examples. pick(text) is handed the example's words.
     */
    function emptyConversation(box, pick) {
        if (!box) return;

        box.textContent = '';
        box.classList.add('empty-conv');

        box.appendChild(make('h3', 'empty-conv-title', T('states.convTitle')));
        box.appendChild(make('p', 'empty-conv-lead', T('states.convLead')));

        const list = make('div', 'empty-conv-examples');

        list.setAttribute('role', 'group');
        list.setAttribute('aria-label', T('states.convExamples'));

        for (const key of EXAMPLES) {
            const b = make('button', 'empty-conv-example', T(key));

            b.type = 'button';
            b.dataset.example = key;
            b.addEventListener('click', () => pick(T(key)));
            list.appendChild(b);
        }

        box.appendChild(list);
    }

    /*
     * A turn that did not get an answer, said in the conversation where the
     * answer would have been. reason is what went wrong in the program's
     * words, kept behind Details; retry sends the same message again;
     * lighter leads to where a model is chosen.
     */
    function failedTurn(reason, { retry, lighter } = {}) {
        const card = make('div', 'msg turn-failed');

        card.setAttribute('role', 'alert');
        card.appendChild(make('div', 'turn-failed-label', T('states.error')));
        card.appendChild(make('p', 'turn-failed-title', T('states.failedTitle')));
        card.appendChild(make('p', 'turn-failed-text', T('states.failedText')));

        const row = make('div', 'turn-failed-actions');

        if (retry) {
            const again = make('button', 'turn-failed-btn turn-failed-main', T('states.retry'));

            again.type = 'button';
            again.dataset.act = 'retry';
            again.addEventListener('click', () => {
                again.disabled = true;
                retry(card);
            });
            row.appendChild(again);
        }

        if (lighter) {
            const other = make('button', 'turn-failed-btn', T('states.lighter'));

            other.type = 'button';
            other.dataset.act = 'lighter';
            other.addEventListener('click', () => lighter());
            row.appendChild(other);
        }

        card.appendChild(row);

        if (reason) {
            const more = make('details', 'turn-failed-more');

            more.appendChild(make('summary', '', T('states.details')));
            more.appendChild(make('p', 'turn-failed-reason', String(reason)));
            card.appendChild(more);
        }

        return card;
    }

    /*
     * Whether this page can reach the program.
     *
     * Told after every read of the status: reached(true) when it answered,
     * reached(false) when the request itself failed (not when the program
     * answered with a refusal: that is the program, and it is there). The
     * card shows from the first failed read, since the page reads the status
     * every few seconds and the next read takes it away again.
     */
    const link = { lastSeen: null, down: false, card: null, retry: null };

    function when(at) {
        if (!at) return T('states.never');

        const locale = document.documentElement.lang === 'bg' ? 'bg-BG' : 'en-GB';
        const time = at.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' });

        if (at.toDateString() === new Date().toDateString()) return T('states.today', { time });

        return at.toLocaleDateString(locale, { day: 'numeric', month: 'long' }) + ', ' + time;
    }

    function drawOffline() {
        const card = link.card || document.getElementById('offline-card');

        if (!card) return;

        link.card = card;
        card.hidden = !link.down;

        if (!link.down) return;

        const last = document.getElementById('offline-last');

        if (last) last.textContent = T('states.offlineLast', { when: when(link.lastSeen) });
    }

    function reached(ok, at) {
        if (ok) {
            link.lastSeen = at || new Date();
        }

        const was = link.down;

        link.down = !ok;
        drawOffline();

        // Back again: whatever was waiting for the link can go on.
        if (was && ok) window.dispatchEvent(new Event('pn-reconnected'));
    }

    function wire(retry) {
        link.retry = retry;

        const again = document.getElementById('offline-retry');

        if (again) {
            again.addEventListener('click', async () => {
                again.disabled = true;

                try {
                    await link.retry();
                } finally {
                    again.disabled = false;
                }
            });
        }

        window.addEventListener('pn-language', drawOffline);
    }

    window.pnStates = {
        emptyConversation,
        failedTurn,
        offline: { reached, wire, isDown: () => link.down, lastSeen: () => link.lastSeen },
    };
})();
