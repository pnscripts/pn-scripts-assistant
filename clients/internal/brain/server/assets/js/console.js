/*
 * PN Scripts Assistant console.
 *
 * Vanilla, no framework and no build step: this ships inside a single
 * self-contained binary, and the whole surface is one chat plus a few polled
 * panels. A bundler would add a build stage to the static image for very
 * little.
 *
 * Everything here talks to the same JSON API the CLI and desktop app use, so
 * the interface stays one client among several rather than a privileged path.
 */

/*
 * The reason, not the number.
 *
 * Every failure here used to read "/api/turn -> 400", which names the endpoint
 * that failed and nothing about why — and the server had put a sentence in the
 * body explaining it. The owner got that string in red in the middle of his
 * conversation, twice, with no way to tell a busy microphone from a broken
 * one. The other panels in this program already read the body; the console,
 * which is the one people look at, did not.
 */
// The page's words for a key, in the language now chosen. See i18n.js.
function words(key, vars) {
    return window.pnT ? window.pnT(key, vars) : key;
}

function inBulgarian() {
    return Boolean(window.pnLang && window.pnLang() === 'bg');
}

function pageLocale() {
    return inBulgarian() ? 'bg-BG' : 'en-GB';
}

// A figure with the decimal mark of the page's language.
function decimal(value, places) {
    const figure = Number(value).toFixed(places);

    return inBulgarian() ? figure.replace('.', ',') : figure;
}

async function why(res, path) {
    let said = '';

    try {
        const data = await res.json();

        said = (data && data.error) || '';

        // Refused because this page is not the assistant's own window
        // (desk.js): said in the page's language.
        // On a device elsewhere, that this is given at the computer.
        if (window.pnDesk) said = window.pnDesk.refusedSaying(res.status, data) || said;

        // A card another program asked for, pressed on a device elsewhere
        // (a page drawn before the card was marked): where it is answered.
        if (window.pnDesk && window.pnDesk.atTheComputer && window.pnDesk.atTheComputer(res.status, data)) said = words('desk.atTheComputer');

        // "Always for <program>" pressed on a device elsewhere (a page
        // drawn before the offer was taken off): given in the window.
        if (window.pnDesk && window.pnDesk.alwaysAtTheComputer && window.pnDesk.alwaysAtTheComputer(res.status, data)) said = words('desk.alwaysHere');
    } catch {
        said = '';
    }

    return new Error(said || words('cc.failedAt', { path, status: res.status }));
}

/*
 * fetch, with a failure to reach the program told apart from an answer.
 *
 * A request that never reached it (the program stopped, the computer off or
 * on another network) is marked offline, so the page can say "no
 * connection" instead of an error; an answer, even a refusal, means the
 * program is there. Being stopped on purpose stays an AbortError.
 */
async function reach(path, init) {
    try {
        return await fetch(path, init);
    } catch (err) {
        if (err && err.name === 'AbortError') throw err;

        const lost = new Error(words('states.offlineShort'));

        lost.offline = true;
        throw lost;
    }
}

const api = {
    async get(path) {
        const res = await reach(path, { headers: { Accept: 'application/json' } });
        if (!res.ok) throw await why(res, path);
        return res.json();
    },
    async post(path, body, signal) {
        const res = await reach(path, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
            body: body === undefined ? undefined : JSON.stringify(body),
            // Passed through so a turn can be abandoned. Cancelling the request
            // cancels the context on the other side, which is what actually
            // stops the model rather than just stopping the voice.
            signal,
        });
        if (!res.ok) throw await why(res, path);
        return res.json();
    },
};

const el = (id) => document.getElementById(id);

const state = {
    conversationId: null,
    // The brain the conversation is with, as the last answer named it: sent
    // back with the conversation, so a brain opened since (another, or a
    // copy without it) begins a new conversation instead of refusing every
    // message (soak 12h-1). Null when the conversation came from elsewhere.
    keptIn: null,
    brainName: words('cc.assistant'),
    // What has to be said before it answers, or empty to answer everything.
    wakeWord: '',
    // Whether the name is needed on every sentence rather than once.
    alwaysName: true,
    /*
     * Nobody has told it what to call itself yet.
     *
     * True on a brand new brain, until the first conversation has said who
     * is who. The microphone waits for that; the opening line does not, since
     * there is no card to answer first any more (firstmeeting.go).
     */
    firstRun: false,
    busy: false,

    // Whether the program has a voice: unknown until its status is read.
    canSpeak: undefined,

    /*
     * The turn in flight, so it can be abandoned.
     *
     * Stopping used to mean stopping the voice: the model carried on
     * generating an answer nobody wanted, holding the only processor on the
     * machine, and the next thing anybody said queued behind it. On hardware
     * where an answer runs to a minute that is the difference between changing
     * your mind and waiting to be allowed to.
     */
    inFlight: null,
};

/* ---------- transcript ---------- */

function clearBoot() {
    el('boot')?.remove();
}

/*
 * renderSources lists what an answer was built from, numbered as it cites.
 *
 * Kept by the program, not reported by the model (see the cite package): a
 * number in the answer that pointed nowhere has already been taken out. What
 * the answer cites comes first and is marked so; what was read and not cited
 * follows, because an honest account includes both.
 *
 * Closed by default under a one-line count, like the steps: the answer is
 * what somebody came for, and the sources are there to check it.
 */
function renderSources(sources) {
    const T = window.pnT || ((k) => k);
    const box = document.createElement('details');
    box.className = 'sources';

    const cited = sources.filter((s) => s.cited).length;

    const head = document.createElement('summary');
    head.className = 'sources-head';
    head.textContent = `${T('sources.title')} · ${sources.length}`
        + (cited ? ` · ${cited} ${T('sources.cited')}` : '');
    box.appendChild(head);

    const list = document.createElement('ol');
    list.className = 'sources-list';

    const order = [...sources].sort((a, b) => (b.cited ? 1 : 0) - (a.cited ? 1 : 0) || a.n - b.n);

    order.forEach((s) => {
        const item = document.createElement('li');
        item.className = 'source' + (s.cited ? ' cited' : '');
        item.dataset.kind = s.kind;

        const n = document.createElement('span');
        n.className = 'source-n';
        n.textContent = `[${s.n}]`;
        item.appendChild(n);

        const text = document.createElement('span');
        text.className = 'source-text';

        const kind = document.createElement('span');
        kind.className = 'source-kind';
        kind.textContent = T('kind.' + s.kind);
        text.appendChild(kind);

        const title = document.createElement('span');
        title.className = 'source-title';
        // textContent: titles are file names and web page titles.
        title.textContent = s.title || s.where || '';
        title.title = s.where || '';
        text.appendChild(title);

        // Where in a document: its page, or the passage's number when the
        // document has no pages.
        if (s.page || s.passage) {
            const place = document.createElement('span');
            place.className = 'source-place';
            place.textContent = s.page ? T('sources.page', { n: s.page }) : T('sources.passage', { n: s.passage });
            text.appendChild(place);
        }

        if (s.excerpt && s.excerpt !== s.title) {
            const ex = document.createElement('span');
            ex.className = 'source-excerpt';
            ex.textContent = inBulgarian() && s.excerpt_bg ? s.excerpt_bg : s.excerpt;
            text.appendChild(ex);
        }

        const state = document.createElement('span');
        state.className = 'source-state';
        state.textContent = s.cited ? T('sources.cited') : T('sources.read');
        text.appendChild(state);

        const where = s.where || '';
        const web = /^https?:\/\//i.test(where);
        const file = !web && (where.startsWith('/') || /^[A-Za-z]:\\/.test(where));

        if (web || file) {
            const open = document.createElement('button');
            open.type = 'button';
            open.className = 'link-button source-open';
            open.textContent = web ? T('sources.open') : T('sources.folder');
            open.onclick = () => openSource(where, web, open);
            text.appendChild(open);
        }

        // In the text column, under the state, so a narrow card never
        // pushes the button off its edge.
        item.appendChild(text);
        list.appendChild(item);
    });

    box.appendChild(list);

    return box;
}

/*
 * "[2]" in an answer that cites, as a mark: pressing it opens the list of
 * sources under the answer and shows that one (and the one beside the
 * conversation lights up). Only numbers that are sources become marks; the
 * rest of the text stays exactly as written.
 */
function citeMarks(body, sources) {
    const known = new Set(sources.map((s) => String(s.n)));
    const text = body.textContent;
    const parts = text.split(/\[(\d{1,3})\]/);

    if (parts.length < 3) return;

    body.textContent = '';

    parts.forEach((part, i) => {
        if (i % 2 === 0) {
            if (part) body.appendChild(document.createTextNode(part));

            return;
        }

        if (!known.has(part)) {
            body.appendChild(document.createTextNode(`[${part}]`));

            return;
        }

        const mark = document.createElement('button');
        mark.type = 'button';
        mark.className = 'cite-mark';
        mark.textContent = part.padStart(2, '0');
        mark.setAttribute('aria-label', words('sources.mark', { n: part }));
        mark.addEventListener('click', () => {
            const msg = body.parentNode;
            const box = msg && msg.querySelector('details.sources');

            // An earlier answer's number means that answer's own source: its
            // list is shown where it is, never the latest answer's beside.
            if (msg && !msg.classList.contains('sources-beside')) msg.classList.add('sources-elsewhere');

            if (box) {
                box.open = true;

                const item = [...box.querySelectorAll('.source')].find((li) => li.querySelector('.source-n')?.textContent === `[${part}]`);

                if (item) item.scrollIntoView({ block: 'nearest' });
            }

            if (window.pnShell && msg && msg.classList.contains('sources-beside')) window.pnShell.lightSource(part);
        });
        body.appendChild(mark);
    });
}

/*
 * Opening a source: on this machine the program hands it to the system's own
 * browser or file manager (the window cannot follow a link itself); from
 * another device an address opens in that device's browser, and a file — which
 * is on the other machine — is not offered.
 */
function openSource(where, web, button) {
    const here = ['127.0.0.1', 'localhost', '[::1]'].includes(location.hostname);

    if (!here) {
        if (web) window.open(where, '_blank', 'noopener,noreferrer');

        return;
    }

    api.post('/api/open-source', { where }).catch(() => {
        button.textContent = (window.pnT || ((k) => k))('sources.failed');
        button.disabled = true;
    });
}

// The sources beside the conversation open the same way (shell.js).
window.pnOpenSource = openSource;

// The conversation on screen, for what it changed that can be put back
// (memory.js, the right column).
window.pnConversationId = () => state.conversationId;

/*
 * A question asked from another screen (the Documents screen, docs.js):
 * sent in the conversation like any, so it is kept there with its steps,
 * approvals and sources, and its answer handed back (null when it was not
 * sent, because the assistant is busy, or failed).
 */
window.pnAsk = (text) => send(text);
window.pnBusy = () => state.busy;

function addMessage(who, text, { cssClass = '', meta = '', actions = [], steps = [], answers = true, sources = [], answered = null } = {}) {
    clearBoot();

    const wrap = document.createElement('div');
    wrap.className = `msg ${cssClass}`;

    const label = document.createElement('div');
    label.className = 'who';
    label.textContent = window.pnTranscript.who(who);
    wrap.appendChild(label);

    const body = document.createElement('div');
    body.className = 'body';
    // textContent, never innerHTML: replies can contain fetched web content,
    // and rendering that as markup would turn a page the model read into
    // script running in this console.
    body.textContent = text;
    wrap.appendChild(body);

    // The numbers an answer cites, as marks that lead to their source
    // (interface 2.0): still text nodes and spans, never markup.
    if (sources && sources.length && cssClass.includes('brain')) citeMarks(body, sources);

    /*
     * Steps when there are any, chips otherwise.
     *
     * Not both: they describe the same work, and showing a summary chip above
     * an openable line saying the same words reads as two things having
     * happened. The chips stay for the paths that have no step detail —
     * an answer replayed from history, or one that came back from a place
     * that only ever recorded the summary.
     */
    let stepsBox = null;

    if (steps.length) {
        stepsBox = window.pnTranscript.steps(steps);
        wrap.appendChild(stepsBox);
    } else if (actions.length) {
        const row = document.createElement('div');
        row.className = 'actions';
        actions.forEach((a) => {
            const chip = document.createElement('span');
            chip.className = 'action-chip';
            chip.textContent = a;
            row.appendChild(chip);
        });
        wrap.appendChild(row);
    }

    let sourcesBox = null;

    if (sources && sources.length) {
        sourcesBox = renderSources(sources);
        wrap.appendChild(sourcesBox);

        // And beside the conversation, the last answer's (shell.js): that
        // answer's own list makes way for it on a wide window.
        if (window.pnShell) {
            document.querySelectorAll('#transcript .msg.sources-beside').forEach((m) => m.classList.remove('sources-beside'));
            wrap.classList.add('sources-beside');
            window.pnShell.sources(sources);
        }
    }

    /*
     * Said again when the page's language changes (transcript.js): who said
     * it and what was done under it there, and here the list of sources,
     * left open if somebody had opened it. What was said is never touched.
     */
    window.pnTranscript.keep(wrap, {
        label,
        who,
        steps,
        box: stepsBox,
        also: () => {
            if (!sourcesBox) return;

            const fresh = renderSources(sources);

            fresh.open = sourcesBox.open;
            sourcesBox.replaceWith(fresh);
            sourcesBox = fresh;
        },
    });

    // A question asked the one way (ask.Show): its answers become buttons.
    if (answers && cssClass.includes('brain')) {
        const row = shownAnswers(text);
        if (row) wrap.appendChild(row);
    }

    if (meta) {
        const m = document.createElement('div');
        m.className = 'meta';
        m.textContent = meta;
        wrap.appendChild(m);
    }

    // A finished answer: copy it, ask the same again, have it read aloud
    // (answer.js). answered is the question it answers, empty when the
    // question is not known.
    if (answered !== null && window.pnAnswer && cssClass.includes('brain') && who !== 'system') {
        wrap.appendChild(answerActions(text, answered));
    }

    const transcript = el('transcript');
    transcript.appendChild(wrap);
    transcript.scrollTop = transcript.scrollHeight;
    return wrap;
}

/*
 * The row under a finished answer (answer.js). Asking again is the box's own
 * send, refused while a turn runs, as the failed turn's Try again is;
 * reading aloud goes to the program's voice, which is on the computer
 * whatever device the page is on.
 */
function answerActions(text, question) {
    return window.pnAnswer.actions({
        text,
        question,
        ask: (again) => {
            if (state.busy) return false;

            send(again);

            return true;
        },
        post: (path, body) => api.post(path, body),
        canSpeak: () => state.canSpeak,
        here: () => ['127.0.0.1', 'localhost', '[::1]'].includes(location.hostname),
        // Conversation mode reads every answer itself, and stopping a
        // reading there would cut the answer being given (the program
        // drops the rest of a spoken turn when its voice is stopped).
        // That lasts until its last answer has been given, which can be
        // after the microphone was switched off (talking.running).
        mayRead: () => (talking.on || talking.running ? 'ans.talkOn' : ''),
    });
}

// Whether a question with choices is open: the latest message has buttons
// still to press. Only the latest: an older question's buttons may never
// have been closed (a conversation shown again, a spoken turn).
function answersAQuestion() {
    const last = [...document.querySelectorAll('#transcript .msg')].pop();

    return Boolean(last) && [...last.querySelectorAll('.answer')].some((b) => !b.disabled);
}

/*
 * What the program keeps in a conversation in place of an answer that never
 * came (brain.NoteTurnLost, brain.NoteTurnStopped): its own words and not an
 * answer. Known by their English, which i18n.js holds word for word, and
 * shown in the page's language.
 */
const NOT_ANSWERS = ['cc.note.lost', 'cc.note.stopped'];

function noteFor(content) {
    const kept = (content || '').trim();

    return NOT_ANSWERS.find((key) => window.pnEnglish && window.pnEnglish(key) === kept) || '';
}

/*
 * A kept conversation as it is shown again: each message with the question
 * it answers. null for what gets no row under it (what the person said, and
 * the program's note where an answer never came), the question for an
 * answer that follows one, and empty for an answer with no question before
 * it (the assistant spoke first, or twice in a row). text is what to show:
 * the message's own words, or the program's note in the page's language.
 */
function answeredBy(messages) {
    let asked = '';

    return messages.map((m) => {
        const yours = m.role === 'user';
        const note = yours ? '' : noteFor(m.content);
        const answered = yours || note ? null : asked;

        asked = yours ? m.content : '';

        return { message: m, yours, answered, text: note ? words(note) : m.content };
    });
}

/*
 * The answers of a question shown as ask.Show writes it — numbered lines, the
 * first marked as recommended, "Other" last — as buttons. A click sends the
 * number, which the brain reads as that answer; Other puts the cursor in the
 * box for an answer in your own words. Anything else gets no buttons.
 */
function shownAnswers(text) {
    const lines = text.split('\n');
    const options = [];
    for (const line of lines) {
        const m = line.trim().match(/^(\d+)\. (.+)$/);
        if (m && Number(m[1]) === options.length + 1) options.push(m[2]);
        else if (options.length) return null;
    }
    if (options.length < 3 || !/ \((Препоръчително|Recommended)\)$/.test(options[0])) return null;

    const row = document.createElement('div');
    row.className = 'answers';
    options.forEach((label, i) => {
        const b = document.createElement('button');
        b.type = 'button';
        b.className = i === 0 ? 'answer recommended' : 'answer';
        b.textContent = label;
        b.addEventListener('click', () => {
            row.querySelectorAll('button').forEach((x) => { x.disabled = true; });
            if (i === options.length - 1) {
                el('input').focus();
                row.querySelectorAll('button').forEach((x) => { x.disabled = false; });
                return;
            }
            send(String(i + 1), { asChoice: true });
        });
        row.appendChild(b);
    });
    return row;
}

function showThinking() {
    clearBoot();
    const wrap = document.createElement('div');
    wrap.className = 'msg brain thinking';
    wrap.innerHTML = '<div class="who"></div><div class="thinking-line"></div>';
    wrap.querySelector('.who').textContent = state.brainName;
    wrap.querySelector('.thinking-line').textContent = words('cc.thinkingLine');
    el('transcript').appendChild(wrap);
    el('transcript').scrollTop = el('transcript').scrollHeight;
    el('orb').classList.add('thinking');
    return wrap;
}

/*
 * Which conversation this is, said on the screen.
 *
 * Opening the program dropped you back into the last conversation whatever its
 * age, and said nothing about it — so a sentence typed this morning joined a
 * thread from Friday night, and the only way to find out was to go looking in
 * the history afterwards.
 *
 * A marker rather than a message: it is not something the brain said, it is a
 * note about where you are, and dressing it up as speech would put words in
 * its mouth that it never uttered.
 */
function markThread(text) {
    if (!text) return;

    clearBoot();

    const mark = document.createElement('div');
    mark.className = 'thread-mark';
    mark.textContent = text;

    el('transcript').appendChild(mark);
}

// When something happened, in the words somebody would use out loud.
function whenSaid(iso) {
    const at = new Date(iso);

    if (Number.isNaN(at.getTime())) return '';

    const minutes = (Date.now() - at.getTime()) / 60000;

    if (minutes < 60) {
        const n = Math.max(1, Math.round(minutes));

        return words(n === 1 ? 'cc.minuteAgo' : 'cc.minutesAgo', { n });
    }

    const sameDay = at.toDateString() === new Date().toDateString();

    return sameDay
        ? words('cc.atTime', { time: at.toLocaleTimeString(pageLocale(), { hour: '2-digit', minute: '2-digit' }) })
        : at.toLocaleString(pageLocale(), {
            day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit',
        });
}

/* ---------- sending ---------- */

async function send(text, { withAttached = false, asChoice = false } = {}) {
    if (state.busy || !text.trim()) return null;

    // Accepted: the files attached to it went with it (shell.js).
    if (withAttached && window.pnShell) window.pnShell.sent();

    // And whoever put words into the box is told that they went
    // (companion.js lets a phone's note go only now).
    window.dispatchEvent(new CustomEvent('pn-message-taken', { detail: { text } }));

    state.busy = true;
    el('send').disabled = true;

    // A question with its choices still open is answered by this message,
    // pressed or typed ("2", or words of one's own): see where the answer
    // is added.
    const choice = asChoice || answersAQuestion();

    // Whatever was asked before has now been answered, one way or another.
    document.querySelectorAll('#transcript .answer').forEach((b) => { b.disabled = true; });
    const yours = addMessage('you', text, { cssClass: 'you' });

    const placeholder = showThinking();

    // A typed message lights the reactor too, so the picture reflects what the
    // brain is doing whether or not anybody is talking to it.
    if (window.brainMapState) window.brainMapState('thinking');

    /*
     * Held so it can be abandoned mid-answer.
     *
     * Cancelling the request cancels the context on the other side, which
     * stops the model rather than only stopping the voice — the difference
     * between changing your mind and waiting to be allowed to.
     */
    const abandon = new AbortController();

    state.inFlight = abandon;

    // And the microphone stays open on its name while it works, so cutting in
    // does not require finding the keyboard.
    watchForYou(abandon);

    /*
     * Which is worth saying, in the place that otherwise contradicts it.
     *
     * The line under the microphone read "Say “PN Brain” to start" all the way
     * through an answer — an invitation to begin, printed over a brain that
     * was already halfway through something, while the word above it said
     * Thinking. Two states at once, and neither of them the useful one: what
     * somebody wants to know mid-answer is that they can cut in.
     */
    if (talking.on) {
        setVoiceStatus(words('cc.voice.cutIn'));
    }

    try {
        const data = await api.post('/api/chat', {
            conversation_id: state.conversationId,
            kept_in: state.keptIn || undefined,
            message: text,
            provider: el('provider').value || null,
        }, abandon.signal);

        state.conversationId = data.conversation_id;
        state.keptIn = data.kept_in || null;
        if (data.new_conversation) markThread(words('cc.anotherBrain'));
        placeholder.remove();

        // What this turn changed that can be put back (memory.js).
        window.dispatchEvent(new Event('pn-answered'));

        addMessage(state.brainName, data.reply, {
            cssClass: 'brain',
            meta: `${data.provider} · ${data.model}`,
            actions: data.actions_taken || [],
            steps: data.steps || [],
            sources: data.sources || [],
            // A choice went as its number, or as a word or two that mean
            // something only under its question: asked again it would be
            // read as a choice of whatever question is the latest by then,
            // so that answer offers no Repeat.
            answered: choice ? '' : text,
        });

        // A standing instruction noticed in what was said: kept only with a
        // yes, on the card under the answer (rules.js).
        if (data.rule_proposal && window.pnRuleCard) window.pnRuleCard(data.rule_proposal);

        // A pause for approval is the interesting case, so surface it
        // immediately instead of waiting for the next poll.
        // Show which memories the brain actually reached for.
        if (data.recalled?.length && window.brainMapRecall) {
            window.brainMapRecall(data.recalled);
        }

        speak(data.reply);

        if (window.brainMapState) {
            window.brainMapState(talking.on ? 'listening' : 'idle');
        }

        if (data.pending_approvals?.length) refreshApprovals();
        refreshStatus();
        refreshActivity();

        return data;
    } catch (err) {
        placeholder.remove();

        /*
         * Being stopped is not an error, and must not read as one.
         *
         * An abandoned turn arriving in the transcript as a red failure would
         * make deliberately changing your mind look like something went wrong
         * — and the next thing in the transcript is whatever was said instead,
         * which needs a line above it saying why the answer is missing.
         */
        if (err.name === 'AbortError') {
            markThread(words('cc.stopped'));
        } else {
            failedTurn(text, yours, err);
        }

        return null;
    } finally {
        state.inFlight = null;
        state.busy = false;
        el('send').disabled = false;
        el('orb').classList.remove('thinking');
        el('talk').onclick = toggleTalking;
    el('input').focus();
    }
}

/*
 * A turn that got no answer (states.js): said in a card where the answer
 * would have been, with the program's own reason behind Details. Try again
 * takes the message and the card away and sends the same words; a lighter
 * model is chosen on the Settings screen.
 */
function failedTurn(text, yours, err) {
    if (!window.pnStates) {
        addMessage('error', String(err.message || err), { cssClass: 'error' });

        return;
    }

    clearBoot();

    const card = window.pnStates.failedTurn(err.message || String(err), {
        retry: (shown) => {
            if (state.busy) {
                shown.querySelectorAll('button').forEach((b) => { b.disabled = false; });

                return;
            }

            shown.remove();
            if (yours) yours.remove();
            send(text);
        },
        lighter: () => {
            const item = document.querySelector('.nav-item[data-view="models"]');

            if (item) item.click();
            else if (window.pnShow) window.pnShow('models');
        },
    });

    el('transcript').appendChild(card);
    el('transcript').scrollTop = el('transcript').scrollHeight;

    if (err.offline && window.pnStates) window.pnStates.offline.reached(false);
}

/*
 * The empty conversation (states.js): examples that go into the box, to be
 * changed or sent; drawn at the start and for every new conversation.
 */
function drawEmptyConversation() {
    if (!window.pnStates) return;

    window.pnStates.emptyConversation(el('boot'), (example) => {
        const input = el('input');

        input.value = example;
        input.dispatchEvent(new Event('input'));
        input.focus();
    });
}

/* ---------- panels ---------- */

async function refreshStatus() {
    try {
        const s = await api.get('/api/status');
        if (window.pnStates) window.pnStates.offline.reached(true);
        state.brainName = s.name || state.brainName;

        // The lessons waiting, for the count beside "Waiting for you"
        // (dashboard.js): read here after every decision, not five seconds on.
        if (window.pnCountWaiting && s.memory && typeof s.memory.pending_lessons === 'number') {
            window.pnCountWaiting(s.memory.pending_lessons);
        }
        state.wakeWord = s.wake_word || '';
        state.alwaysName = s.always_name !== false;
        state.firstRun = s.first_run === true;
        el('brain-name').textContent = s.name;
        el('engine-meta').textContent = `${s.provider} · ${s.model}`;
        renderPrivacy(s.privacy);
        renderStorage(s.storage);

        // The gauges around the reactor show these, so they move for a reason.
        if (window.brainMapGauges) {
            const used = s.storage && s.storage.total_bytes
                ? 1 - s.storage.free_bytes / s.storage.total_bytes
                : 0;

            window.brainMapGauges({
                storage: used,
                // A full queue is ten waiting; more than that is still full.
                queue: Math.min(1, (s.memory.pending_lessons || 0) / 10),
            });
        }
        // Online is this program; whether the model answers is shown beside
        // it, with the way to why (connection.js).
        const conn = window.pnConnection(s);

        el('conn-dot').className = `dot ${conn.tone}`;
        el('conn-text').textContent = conn.text;
        el('status-pill').title = conn.title;
        el('status-pill').classList.toggle('is-warn', conn.tone === 'warn');
        el('conn-why').hidden = !conn.why;
        el('conn-why').title = conn.title;
        // Only offer to speak when there is something that can. A control for
        // a capability the machine lacks is a promise the app cannot keep.
        // Talking needs both halves: hearing you and answering aloud.
        const canTalk = s.capabilities.includes('listening')
            && s.capabilities.includes('speech');

        el('talk').hidden = !canTalk;
        el('microphone-field').hidden = !canTalk;

        state.canSpeak = s.capabilities.includes('speech');
        el('voice-field').hidden = !s.capabilities.includes('speech');
        if (s.capabilities.includes('speech')) loadVoices();

        if (canTalk) {
            loadMicrophones();

            /*
             * On by default: somebody who has a microphone and a voice
             * installed wants to talk to it, and having to switch that on
             * every time is a small tax on the thing they came for. Started
             * once per session, and only if they have not already stopped it.
             *
             * But a default is not the same as no choice, and this was the
             * second for a long time: Stop worked until the page reloaded,
             * and then the microphone was open again. Listening is not idle —
             * it is voice detection and then transcription of whatever the
             * room said, on the same processor the answers come from, and it
             * holds the microphone so nothing else can have it. So it is a
             * setting now, and this honours it.
             *
             * Not on a brand new brain. Opening the microphone there
             * meant a brand new brain sat listening to the room, ready to
             * answer to a name its owner had not chosen yet, behind a dialog
             * covering the screen — and the first thing it would ever learn
             * would have been overheard rather than said to it.
             */
            if (!talkingStartedOnce && !state.firstRun && s.always_listen !== false) {
                talkingStartedOnce = true;
                talking.on = true;
                talkLoop();
            }
        }
        document.title = s.name;
    } catch (err) {
        if (err && err.offline && window.pnStates) window.pnStates.offline.reached(false);
        el('conn-dot').className = 'dot offline';
        el('conn-text').textContent = window.pnT ? window.pnT('conn.offline') : 'offline';
        el('conn-why').hidden = true;
    }
}

function renderPrivacy(privacy) {
    if (!privacy) return;

    const summary = el('privacy-summary');

    // The panels live in views that can be switched away from, so anything
    // that renders into one has to cope with it not being there. Throwing here
    // would abort the rest of refreshStatus and quietly stop the whole status
    // panel updating.
    if (!summary) return;

    // Said from the mode, in the page's language; the server's English is
    // the same sentences (llm.Mode.Describe).
    const known = ['open', 'research', 'private'].includes(privacy.mode);

    summary.textContent = known ? words(`cc.privacy.${privacy.mode}`) : privacy.summary;
    summary.className = 'privacy-summary ' + privacy.mode;
    el('privacy-detail').textContent = known ? words(`cc.privacy.${privacy.mode}Detail`) : privacy.detail;
}

const GB = 1024 ** 3;

function renderStorage(storage) {
    if (!storage) return;

    const usedPct = storage.total_bytes
        ? Math.round((storage.used_bytes / storage.total_bytes) * 100)
        : 0;

    const fill = el('storage-fill');
    fill.style.width = usedPct + '%';
    fill.className = storage.level === 'ok' ? '' : storage.level;

    el('storage-text').textContent = words('cc.storage', {
        free: (storage.free_bytes / GB).toFixed(0),
        used: (storage.database_bytes / (1024 ** 2)).toFixed(0),
    });

    // The advice is said from its level, in the page's language; the
    // server's English is the same sentences (storage.Check).
    const advice = { critical: 'cc.storage.critical', warn: 'cc.storage.warn', unknown: 'cc.storage.unknown' };
    const warning = el('storage-warning');
    warning.hidden = !storage.advice;
    if (storage.advice) {
        el('storage-advice').textContent = advice[storage.level]
            ? words(advice[storage.level], { root: storage.path || '' })
            : storage.advice;
    }
}

/*
 * Lessons the brain proposes to remember.
 *
 * These are inferences a model made about what the owner meant, and nothing can
 * check them — which is why they wait here instead of promoting themselves.
 * Accepting one runs the same duplicate check as an automatic promotion, so
 * the one path a person touches is not the one path that creates duplicates.
 */
/*
 * Reading a reply aloud.
 *
 * Local engines only — a cloud voice would post every reply, including whatever
 * the brain recalled from this machine, to a third party to be turned into
 * audio. Failure is deliberately quiet: not hearing an answer that is already
 * on screen is a small thing, and an error box about it would be a larger one.
 */
/*
 * Listening.
 *
 * What comes back goes into the input box, not straight to the brain. A
 * recogniser that mishears "delete the backups" should not have that reach
 * something with tools before a person has read it.
 */
/*
 * Conversation mode.
 *
 * Listen until the speaker stops, send, speak the reply, listen again. The loop
 * is what makes it a conversation rather than a series of dictations, and every
 * step of it is visible in the transcript so it is never unclear whether the
 * brain is listening, thinking, or waiting.
 *
 * Transcripts are sent without confirmation here, which the push-to-talk button
 * deliberately does not do. That is safe for the same reason it is safe to let
 * the model choose tools at all: anything that changes something still stops for
 * approval. A misheard sentence can waste a reply; it cannot delete a file.
 */
const talking = { on: false, running: false };

// Whether the loop has been started automatically this session. Without it,
// every status refresh — every five seconds — would restart a conversation the
// user had just switched off.
let talkingStartedOnce = false;

/*
 * How long the brain stays in the conversation after the last exchange.
 *
 * Long enough to ask a follow-up without saying the name again, short enough
 * that the room does not walk back in five minutes later.
 *
 * From the end of the exchange, not the start of it, and that distinction is
 * the whole feature on this machine. A reply here takes minutes: measured from
 * the moment somebody spoke, the window had always expired by the time the
 * brain stopped talking, so every single follow-up needed the name again and
 * the conversation never actually stayed open.
 */
const ENGAGED_FOR = 45000;

let spokeAt = 0;

function engaged() {
    // Set to be called every time, nothing stays open: each sentence has to
    // carry the name. In a room with a television in it that is the difference
    // between an assistant and a participant.
    if (state.alwaysName) return false;

    return Date.now() - spokeAt < ENGAGED_FOR;
}

// Called at both ends of a turn: hearing the name opens the window so a long
// think does not close it, and finishing the reply reopens it so the follow-up
// is measured from when there was actually a chance to speak.
function stayEngaged() {
    spokeAt = Date.now();
}

function disengage() {
    spokeAt = 0;
}

function toggleTalking() {
    if (talking.running) {
        // Stops after the turn in flight; cutting a reply off mid-sentence
        // would be worse than a moment's wait.
        talking.on = false;
        setTalkButton('stopping');
        setVoiceStatus(words('cc.voice.finishing'));

        return;
    }

    talking.on = true;
    talkLoop();
}

/*
 * The two things the command centre's quick commands need.
 *
 * Exposed here rather than reimplemented there: starting a conversation means
 * forgetting the current one's identity so the next message opens a new one,
 * and only this file knows that.
 */
// Whether the conversation is being held by voice.
//
// Read by the progress line, which announces steps aloud only when somebody is
// talking rather than typing: a person at the keyboard can see the screen and
// has not asked to be talked at.
window.brainIsTalking = () => talking.on === true;

window.brainCommands = {
    talk: toggleTalking,
    newConversation() {
        state.conversationId = null;

        const transcript = el('transcript');

        if (transcript) transcript.innerHTML = '';

        if (window.pnShell) window.pnShell.sources([]);

        // Not a line put in its mouth: the empty conversation, with examples.
        if (transcript && window.pnStates) {
            const boot = document.createElement('div');

            boot.className = 'boot';
            boot.id = 'boot';
            transcript.appendChild(boot);
            drawEmptyConversation();
        } else {
            addMessage(state.brainName, words('cc.newConversationSaid'),
                { cssClass: 'brain' });
        }
    },
};

function setTalkButton(state) {
    // The reactor shows this too, so the centre of the picture says what the
    // brain is doing without anybody reading the button.
    if (window.brainMapState) window.brainMapState(state);

    const button = el('talk');
    const label = el('talk-label');

    if (!button || !label) return;

    button.dataset.state = state;

    /*
     * And the shared status, which is what colours it.
     *
     * The state names here are this page's own — "waiting", "stopping" — and
     * they are not the words the brain uses. Mapping both onto one set of
     * statuses is what lets the button, the feed and the core agree.
     */
    const status = window.brainStatusOf ? window.brainStatusOf(state) : 'idle';

    button.dataset.status = status;
    label.dataset.status = status;

    button.setAttribute('aria-pressed', state === 'idle' ? 'false' : 'true');

    /*
     * The name comes from the same place as the colour.
     *
     * The two have to agree, and keeping a second list here is how they came
     * to disagree: the panel said "Making out the words" while this said
     * "Thinking" about the very same moment.
     */
    label.textContent = state === 'stopping'
        ? words('cc.stopping')
        : window.brainStatusLabel(status);
}

async function talkLoop() {
    if (talking.running) return;

    talking.running = true;

    /*
     * Consecutive failures, not failures.
     *
     * One failed listen used to put a red line in the transcript and close the
     * microphone for good, and the commonest cause is the least serious: the
     * device is held for a moment by its own voice, or by the turn already
     * running. The owner typed and spoke the same sentence at once and got
     * "/api/turn -> 400" in his conversation with listening switched off
     * behind it, so the second half of what he said went nowhere.
     *
     * It gives up only when it is really not working, and says so once.
     */
    let trouble = 0;

    try {
        while (talking.on) {
            /*
             * Two different states that both have the microphone open.
             *
             * Waiting is hearing the room and discarding it. Listening is being
             * in a conversation. Telling them apart is the difference between
             * a brain that looks like it is hanging on every word in the room
             * and one that visibly is not.
             */
            const open = engaged() || !state.wakeWord;

            setTalkButton(open ? 'listening' : 'waiting');
            setVoiceStatus(open
                ? words('cc.voice.speak')
                : words('cc.voice.sayName', { name: state.wakeWord }));

            let heard;
            try {
                heard = await api.post('/api/turn', {
                    device: el('microphone').value || '',
                    engaged: engaged(),
                });

                trouble = 0;
            } catch (err) {
                if (!talking.on) break;

                trouble += 1;

                // Five in a row is a microphone that is not coming back, and
                // worth a line in the transcript. One is a moment.
                if (trouble >= 5) {
                    addMessage('error',
                        words('cc.voice.noMicrophone', { why: String(err.message || err) }),
                        { cssClass: 'error' });

                    break;
                }

                setTalkButton('waiting');
                setVoiceStatus(words('cc.voice.busy'));

                await new Promise((again) => setTimeout(again, 1200));

                continue;
            }

            if (!talking.on) break;

            const said = (heard.transcript || '').trim();

            /*
             * A name nothing here has met is read back before it is used.
             *
             * The recogniser does not hesitate over a word it has never seen;
             * it returns the nearest thing it knows, confidently. "pnscripts
             * .com" arrived as "pncryptz.com" and a considered opinion
             * followed about a website that does not exist — and nothing in
             * the exchange marked it as a guess.
             *
             * Only for names, and only for ones nothing on this machine has
             * ever seen. Anything already in memory passes silently, or the
             * brain would query its owner about their own most-visited site.
             */
            if (said && (heard.unfamiliar || []).length) {
                addMessage(state.brainName,
                    words('cc.voice.unfamiliar', {
                        names: heard.unfamiliar.join(words('cc.voice.namesJoin')),
                    }),
                    { cssClass: 'note' });

                speak(words('cc.voice.unfamiliarSaid', {
                    names: heard.unfamiliar.join(words('cc.voice.namesJoinSaid')),
                }));
            }

            /*
             * Nothing said to the room is a turn.
             *
             * Until the brain has been addressed by name it hears everything —
             * a television, somebody else talking, its own voice off the
             * speakers — and every one of those used to become a question it
             * answered. Now they pass, and nothing about them reaches the
             * transcript.
             */
            if (heard.ends) {
                // Somebody said thank you. That is how a person leaves a
                // conversation, and staying engaged past it means answering
                // whatever they say to somebody else next.
                disengage();
                setVoiceStatus(words('cc.voice.sayName', { name: state.wakeWord }));
                continue;
            }

            if (!heard.addressed) {
                /*
                 * Shown, not merely dropped.
                 *
                 * A name the microphone writes down differently is the reason
                 * this was switched off once before, and the failure is
                 * invisible from outside: the brain never answers and nobody
                 * can see why. Putting what it heard on screen is how its owner
                 * finds out that whisper writes their brain's name as something
                 * else — and the setting takes a list, so they can add it.
                 *
                 * None of this is written down or sent anywhere. It is on
                 * screen until the next thing is said, and then it is gone.
                 */
                const ignored = (heard.heard || '').trim();

                // "Answer only me" refused it: said, because the switch shows
                // on and the brain would otherwise look deaf.
                if (heard.refused) {
                    setVoiceStatus(window.pnOnlyMe
                        ? window.pnOnlyMe.notActedOn(heard)
                        : words('onlyme.notActedOn', { why: heard.refused }));
                    continue;
                }

                setVoiceStatus(ignored
                    ? words('cc.voice.heardNot', { heard: short(ignored), name: state.wakeWord })
                    : words('cc.voice.sayName', { name: state.wakeWord || words('cc.voice.theName') }));
                continue;
            }

            // Addressed, so the conversation is open until it goes quiet.
            stayEngaged();

            if (!said) {
                // The name on its own: somebody getting its attention before
                // saying what they want.
                setVoiceStatus(words('cc.voice.listening'));
                continue;
            }

            const choice = answersAQuestion();
            addMessage('you', said);
            setTalkButton('thinking');
            setVoiceStatus(words('cc.voice.thinking'));

            let reply;
            try {
                reply = await api.post('/api/chat', {
                    conversation_id: state.conversationId,
                    kept_in: state.keptIn || undefined,
                    message: said,
                    provider: el('provider').value || '',
                    spoken: true,
                });
            } catch (err) {
                addMessage('error', String(err.message || err), { cssClass: 'error' });
                break;
            }

            state.conversationId = reply.conversation_id;
            state.keptIn = reply.kept_in || null;
            if (reply.new_conversation) markThread(words('cc.anotherBrain'));
            window.dispatchEvent(new Event('pn-answered'));

            // The draft goes as the real thing arrives, or the answer appears
            // twice — once as it was written and once finished.
            showDraft('');
            showActivity([]);
            addMessage(state.brainName, reply.reply, { cssClass: 'brain', answered: choice ? '' : said });

            if (window.brainMapRecall && reply.recalled) window.brainMapRecall(reply.recalled);
        if (window.brainMapGauges) {
            window.brainMapGauges({ recall: Math.min(1, (reply.recalled || []).length / 12) });
        }

            if (!talking.on) break;

            // Written and spoken, always — the transcript is the record and
            // the voice is how you hear it without looking.
            setTalkButton('speaking');
            setVoiceStatus(words('cc.voice.speaking'));

            try {
                /*
                 * Already said, most of the time.
                 *
                 * A spoken turn is now read out sentence by sentence while it
                 * is still being written, so by the time the reply arrives here
                 * it has usually already been heard. Saying it again would
                 * repeat the whole answer to somebody who just listened to it.
                 *
                 * The fall-back matters: a turn that used a tool cannot be
                 * streamed, so that one still arrives unsaid.
                 */
                if (!reply.already_spoken) {
                    // wait: true holds until the voice has actually stopped. On
                    // speakers the microphone hears the brain, and estimating
                    // the duration from the word count — which this replaced —
                    // was wrong in both directions: too short and it
                    // transcribed itself, too long and every exchange dragged.
                    await api.post('/api/speak', { text: reply.reply, wait: true });
                }
            } catch {
                // Not being heard is not a reason to end the conversation.
            }

            // A short settle for the tail of the audio and the room's echo.
            await new Promise((r) => setTimeout(r, ECHO_SETTLE_MS));

            // Now there is a chance to reply, so the window starts here.
            stayEngaged();
        }
    } finally {
        talking.on = false;
        talking.running = false;
        setTalkButton('idle');
        setVoiceStatus('');
    }
}

// Long enough for the tail of the audio and a room's echo to die away, short
// enough not to be felt as a pause.
const ECHO_SETTLE_MS = 350;

// Enough of an overheard line to recognise it, not enough to put somebody
// else's conversation on the screen.
function short(text) {
    return text.length > 38 ? `${text.slice(0, 38).trimEnd()}\u2026` : text;
}

function setVoiceStatus(text) {
    const hint = el('voice-status');
    if (hint) hint.textContent = text;
}

let voicesLoaded = false;

/*
 * Which voice reads answers aloud.
 *
 * Loaded once and remembered on the server, so a voice somebody picked is
 * still theirs after a restart. Changing it speaks a sample immediately —
 * choosing a voice from a list of names without hearing any of them is
 * choosing blind.
 */
async function loadVoices() {
    if (voicesLoaded) return;

    let data;
    try {
        data = await api.get('/api/voices');
    } catch {
        return;
    }

    const select = el('voice');
    const voices = data.voices || [];

    select.textContent = '';

    voices.forEach((v) => {
        const option = document.createElement('option');
        option.value = v.id;
        option.textContent = v.name;
        select.appendChild(option);
    });

    if (data.current) select.value = data.current;

    // Which language is being spoken, which whisper needs told. Left to guess
    // it sometimes translates instead of transcribing, so Bulgarian speech
    // comes back as English prose with no error to explain it.
    const language = el('language');
    language.value = data.language || '';
    el('language-field').hidden = false;

    language.onchange = async () => {
        try {
            await api.post('/api/language', { code: language.value });

            // The pages follow the spoken language where they can.
            if (window.pnSetLanguage) {
                window.pnSetLanguage(language.value.startsWith('bg') ? 'bg' : 'en');
            }
        } catch (err) {
            addMessage('error', String(err.message || err), { cssClass: 'error' });
        }
    };

    el('voice-field').hidden = voices.length < 2;
    voicesLoaded = true;

    select.onchange = async () => {
        try {
            await api.post('/api/voice', { id: select.value });
            await api.post('/api/speak', { text: words('cc.voice.sample') });
        } catch (err) {
            addMessage('error', String(err.message || err), { cssClass: 'error' });
        }
    };
}

/*
 * Which input to listen through.
 *
 * The list is a choice, but the entry selected by default comes from the
 * server rather than being guessed here, and that distinction cost a morning
 * of silence.
 *
 * Guessing here meant taking the first entry whose name contained "mic", which
 * is how "Microphone (echo cancelled)" won — a name that says nothing at all
 * about which physical microphone feeds it. It was being fed by an analog jack
 * with nothing plugged into it. Worse, choosing here sends that device
 * explicitly with every request and so overrides the server's own checks: it
 * had already worked out the right answer and was being told to ignore it.
 *
 * The server can see what this page cannot — which microphone the echo
 * canceller actually captures from, and whether an input carries any signal —
 * so it decides, and this asks.
 */
async function loadMicrophones() {
    let reply;
    try {
        reply = await api.get('/api/microphones');
    } catch {
        return;
    }

    const mics = reply.microphones || [];
    const select = el('microphone');

    /*
     * Rebuilt only when the devices themselves changed.
     *
     * Not cached once and left alone, which is what it used to do: microphones
     * are plugged in and unplugged while the program is running, and a list
     * fetched at startup goes on offering a headset that left an hour ago.
     * Rebuilding unconditionally is the opposite failure — it would discard a
     * choice already made on every refresh.
     */
    const signature = mics.map((m) => m.id).join('|');

    if (signature !== select.dataset.devices) {
        const had = select.value;

        select.textContent = '';

        mics.forEach((m) => {
            const option = document.createElement('option');
            option.value = m.id;
            option.textContent = m.id === reply.inUse ? words('cc.micInUse', { name: m.name }) : m.name;
            select.appendChild(option);
        });

        select.dataset.devices = signature;

        // The server's answer, unless a choice was already made and the device
        // it names is still attached.
        select.value = mics.some((m) => m.id === had) ? had : (reply.inUse || '');
    }

    el('microphone-field').hidden = mics.length === 0;
}


/*
 * Reading a reply aloud.
 *
 * Not a separate preference any more. If you are talking to it, it talks back —
 * having to switch that on separately was a setting nobody wants to think
 * about. Typed messages stay silent, which is what typing means.
 *
 * Failure is deliberately quiet: not hearing an answer that is already on
 * screen is a small thing, and an error box about it would be a larger one.
 */
function speak(text) {
    if (!talking.on || !text) return;

    api.post('/api/speak', { text }).catch(() => {});
}

// How sure the learning was, as the badge on a lesson says it.
const CONFIDENCE = {
    low: 'cc.conf.low', medium: 'cc.conf.medium', high: 'cc.conf.high', 'very-high': 'cc.conf.veryHigh',
    // Not a confidence: something another program told the assistant to
    // remember (otherprograms.Told on the server). Its text says which.
    told: 'cc.conf.told',
};

async function refreshLessons() {
    let pending = [];
    try {
        pending = await api.get('/api/lessons');
    } catch {
        return;
    }

    const panel = el('lessons-panel');
    const list = el('lessons');
    list.textContent = '';
    panel.hidden = pending.length === 0;
    el('lesson-count').textContent = pending.length;

    pending.forEach((lesson) => {
        const card = document.createElement('div');
        card.className = 'approval';

        const content = document.createElement('p');
        // textContent, never innerHTML: a language model wrote this string and
        // it may contain anything at all.
        content.textContent = inBulgarian() && lesson.content_bg ? lesson.content_bg : lesson.content;

        if (lesson.confidence) {
            const badge = document.createElement('span');
            badge.className = 'tool';
            badge.textContent = CONFIDENCE[lesson.confidence] ? words(CONFIDENCE[lesson.confidence]) : lesson.confidence;
            content.prepend(badge);
        }

        const actions = document.createElement('div');
        actions.className = 'approval-actions';

        const accept = document.createElement('button');
        accept.className = 'approve';
        accept.textContent = words('cc.remember');
        accept.onclick = () => decideLesson(lesson.id, 'accept');

        const reject = document.createElement('button');
        reject.className = 'reject';
        reject.textContent = words('cc.discard');
        reject.onclick = () => decideLesson(lesson.id, 'reject');

        actions.append(accept, reject);
        card.append(content, actions);
        list.appendChild(card);
    });

    syncWaitingEmpty();
}

/*
 * "Nothing needs a decision" agrees with the cards under it the moment they
 * are drawn. It used to be set only by the status poll, so when the cards
 * arrived after the status — and with the page resting there is no next
 * poll to correct it — the panel said nothing was waiting above a list of
 * things waiting.
 */
function syncWaitingEmpty() {
    // The count beside "Waiting for you", from the cards just drawn
    // (dashboard.js), so it never says 1 above an empty list.
    if (window.pnCountWaiting) window.pnCountWaiting();

    const empty = el('waiting-empty');

    if (!empty) return;

    const approvals = el('approvals');
    const lessons = el('lessons');

    empty.hidden = (approvals ? approvals.children.length : 0) + (lessons ? lessons.children.length : 0) > 0;
}

// What became of a lesson, from what the server decided (brain.DecideLesson).
function lessonSaid(result) {
    if (result.duplicate) return words('cc.lesson.duplicate');
    if (result.status === 'rejected') return words('cc.lesson.rejected');
    if (result.status === 'promoted') return words('cc.lesson.remembered');

    return result.message || words('cc.done');
}

async function decideLesson(id, decision) {
    try {
        const result = await api.post(`/api/lessons/${id}/${decision}`);
        addMessage('system', lessonSaid(result), { cssClass: 'brain' });
    } catch (err) {
        addMessage('error', String(err.message || err), { cssClass: 'error' });
    }

    refreshLessons();
    refreshDrives();
    refreshStatus();

    // Remembering something adds a node, so the map is no longer current.
    if (window.brainMapReload) window.brainMapReload();
}

/*
 * Where the brain could live.
 *
 * Shown always rather than only when the disk is filling: somebody deciding
 * whether to plug a drive in wants to know what it would gain them before the
 * warning appears, not after.
 */
async function refreshDrives() {
    let data;

    try {
        data = await api.get('/api/drives');
    } catch {
        return;
    }

    /*
     * The drive going away is said at the top of the screen, not in this card.
     *
     * Somebody talking to the brain is not looking at the storage panel, and
     * this is the one state where everything else carries on looking correct
     * while nothing is being kept.
     */
    const lost = el('drive-lost');

    if (lost) {
        lost.hidden = !data.drive_gone;

        const where = el('drive-lost-where');

        if (where) where.textContent = data.drive_gone ? data.current : '';
    }

    const list = el('drives');
    list.textContent = '';

    (data.drives || []).forEach((d) => {
        const row = document.createElement('div');
        row.className = 'drive' + (d.current ? ' current' : '');

        const where = document.createElement('span');
        where.className = 'drive-path';
        where.textContent = d.mount_point;

        const free = document.createElement('span');
        free.className = 'drive-free';
        free.textContent = words('cc.gbFree', { n: (d.free_bytes / GB).toFixed(0) });

        row.append(where, free);

        const marks = [];
        if (d.current) marks.push(words('cc.drive.inUse'));
        if (d.removable) marks.push(words('cc.drive.removable'));
        if (!d.writable) marks.push(words('cc.drive.readOnly'));

        if (marks.length) {
            const note = document.createElement('span');
            note.className = 'drive-note';
            note.textContent = marks.join(' · ');
            row.appendChild(note);
        }

        list.appendChild(row);
    });

    if (data.how && (data.drives || []).length > 1) {
        const how = document.createElement('p');
        how.className = 'storage-hint';
        how.textContent = words('cc.drive.how');
        list.appendChild(how);
    }
}

async function refreshApprovals() {
    let pending = [];
    try {
        pending = await api.get('/api/approvals');
    } catch {
        return;
    }

    const panel = el('approvals-panel');
    const list = el('approvals');
    list.textContent = '';
    panel.hidden = pending.length === 0;
    el('approval-count').textContent = pending.length;

    pending.forEach((item) => {
        const card = document.createElement('div');
        card.className = 'approval';

        const tool = document.createElement('span');
        tool.className = 'tool';
        tool.textContent = window.pnToolName ? window.pnToolName(item.tool) : item.tool;
        tool.title = item.tool;

        const summary = document.createElement('p');
        // The summary is the whole point of the prompt: it is what a person
        // actually judges, so it is rendered as text and never as markup. In
        // the page's language: the same card, the words around what it is
        // about translated (summary_bg; empty for a question asked before).
        summary.textContent = (inBulgarian() && item.summary_bg) || item.summary;
        summary.prepend(tool);

        const actions = document.createElement('div');
        actions.className = 'approval-actions';

        const approve = document.createElement('button');
        approve.className = 'approve';
        approve.textContent = words('cc.approve');
        approve.onclick = () => decide(item.id, 'approve');

        const reject = document.createElement('button');
        reject.className = 'reject';
        reject.textContent = words('cc.reject');
        // "deny" is what the server calls it. This said "reject", so the button
        // answered 400 and rejected nothing — the action stayed in the queue.
        reject.onclick = () => decide(item.id, 'deny');

        /*
         * "Yes, and stop asking me about this one."
         *
         * The decision belongs here, at the moment somebody is actually
         * deciding, rather than only on a settings page they would have to
         * think to visit. Before this there were two answers — yes now, or no
         * — so a capability used every day was approved by hand every day
         * until somebody stopped using it.
         *
         * It approves this call as well: nobody clicking "always" means
         * "always, starting with the next one".
         */
        const toolName = window.pnToolName ? window.pnToolName(item.tool) : item.tool;

        /*
         * Which answers this question offers (programs.js, tested in node):
         * about one program, "Always for <name>" for that program and the
         * version asked about; the tool-wide "always" beside it, or alone
         * for a question about no program; nothing lasting for a question
         * that is always asked; only Reject while other programs are
         * stopped, with the reason.
         */
        const offer = window.pnPrograms && window.pnPrograms.approvalChoices
            ? window.pnPrograms.approvalChoices(item, toolName)
            : { approve: true, forProgram: null, note: '',
                anyProgram: /^Always asked/.test(item.summary || '') || item.this_once ? null
                    : { label: words('cc.always'), title: words('cc.alwaysTitle', { tool: toolName }) } };

        const buttons = [];

        // A message another program left is seen, not approved. The line
        // above it says what it is and who left it, so the card shows the
        // message itself and not the tool's name a second time.
        if (offer.seen) {
            approve.textContent = offer.seen.label;
            summary.textContent = offer.seen.text;
        }

        // Its person's yes is given and the office's is awaited (2.0.0):
        // nothing more to approve here, only to take it back.
        const atOffice = window.pnOffice ? window.pnOffice.line(item) : '';

        if (atOffice) {
            offer.approve = false;
            offer.forProgram = null;
            offer.anyProgram = null;
            reject.textContent = words('office.takeBack');
        }

        if (offer.approve) buttons.push(approve);

        if (offer.forProgram) {
            const mine = document.createElement('button');
            mine.className = 'approve-always';
            mine.classList.add('approve-program');
            mine.textContent = offer.forProgram.label;
            mine.title = offer.forProgram.title;
            mine.onclick = () => alwaysForProgram(item);
            buttons.push(mine);
        }

        /*
         * "Yes, and stop asking me about this one."
         *
         * The decision belongs here, at the moment somebody is actually
         * deciding, rather than only on a settings page they would have to
         * think to visit. It approves this call as well: nobody clicking
         * "always" means "always, starting with the next one". Beside a
         * program's own Always it is the wider grant, and looks it.
         */
        if (offer.anyProgram) {
            const always = document.createElement('button');
            always.className = 'approve-always';
            if (offer.anyProgram.secondary) always.classList.add('approve-any');
            always.textContent = offer.anyProgram.label;
            always.title = offer.anyProgram.title;
            always.onclick = async () => {
                try {
                    await api.post('/api/permissions/decide', {
                        tool: item.tool,
                        answer: 'allow',
                        why: item.summary,
                    });
                } catch (err) {
                    // Say so and do nothing else: approving the call while failing
                    // to record the permission would be the worst of both, because
                    // it looks like it worked and asks again tomorrow.
                    addMessage('error', words('cc.couldNotRecord', { why: err.message || err }),
                        { cssClass: 'error' });

                    return;
                }

                decide(item.id, 'approve');
            };
            buttons.push(always);
        }

        if (offer.reject !== false) buttons.push(reject);
        actions.append(...buttons);

        let stoppedNote = null;

        if (offer.note) {
            stoppedNote = document.createElement('p');
            stoppedNote.className = 'approval-stopped';
            // Where it is answered is not a fault: said in the plain colour.
            if (offer.reject === false) stoppedNote.classList.add('approval-elsewhere');
            stoppedNote.textContent = offer.note;
        }
        /*
         * Held for the quiet hours and nothing else: it starts by itself when
         * they begin, so the card says so under its name, in the page's
         * language, above a question long enough to scroll.
         */
        if (item.answers_itself) {
            const itself = document.createElement('span');
            itself.className = 'approval-itself';
            itself.textContent = words('cc.answersItself');
            tool.after(itself);
        }

        /*
         * Another program asked for this (through "pn-scripts-assistant
         * mcp"): the card says which, by the name it gave itself, above
         * the question. One line, so the answers stay in view. The words
         * are programs.js's (tested in node).
         */
        if (offer.askedBy) {
            const by = document.createElement('span');
            by.className = 'approval-asker';
            by.textContent = offer.askedBy.label;
            by.title = offer.askedBy.title;

            // Under the tool's name; or first on the card of a message,
            // which shows no tool's name.
            if (tool.parentNode) tool.after(by);
            else summary.prepend(by);
        }

        /*
         * The card's head (interface 2.0): that it waits for you, and in a
         * word whether what it asks for can be taken back. Said only when
         * the server knows (tools.TakenBack); otherwise nothing is claimed.
         */
        card.prepend(approvalHead(item.taken_back, !!atOffice));

        // Waits for somebody else, not for this person: not counted in
        // "Waiting for you" (dashboard.js).
        if (atOffice) card.dataset.office = 'waiting';

        card.append(summary);
        if (stoppedNote) card.append(stoppedNote);

        if (atOffice) {
            const office = document.createElement('p');
            office.className = 'approval-office';
            office.textContent = atOffice;
            card.append(office);
        }

        card.append(actions);
        list.appendChild(card);
    });

    syncWaitingEmpty();
}

// The head line of an approval card: "waiting for you" and, when known,
// whether it can be taken back ("yes" / "no" from the server).
function approvalHead(takenBack, atOffice) {
    const head = document.createElement('div');
    head.className = 'approval-head';

    const waits = document.createElement('span');
    waits.className = 'approval-waits';
    // After its person's yes it waits for the office, and says that.
    waits.textContent = words(atOffice ? 'office.cardWaits' : 'cc.approvalWaits');
    head.appendChild(waits);

    if (takenBack === 'yes' || takenBack === 'no') {
        const back = document.createElement('span');
        back.className = 'approval-back ' + (takenBack === 'yes' ? 'can' : 'cannot');
        back.textContent = words(takenBack === 'yes' ? 'cc.canUndo' : 'cc.cannotUndo');
        head.appendChild(back);
    }

    return head;
}

/*
 * "Always for <program>": the server gives that program's card Always for
 * this use and the version asked about, then approves the call (decide,
 * with "always-program"). Refused with nothing written (409) when the
 * program changed since it asked: said in the page's language, and the
 * question keeps waiting for Approve.
 */
function alwaysForProgram(item) {
    return decide(item.id, 'always-program', (item.program && item.program.name) || '');
}

async function decide(id, decision, programName) {
    const approving = decision === 'approve' || decision === 'always-program';

    try {
        const answer = await api.post(`/api/approvals/${id}/${decision}`);

        // A file written on a yes can be put back from the right column.
        window.dispatchEvent(new Event('pn-decided'));

        /*
         * What the action actually did, from where the server actually puts it.
         *
         * This read `answer.result`, and the server sends the whole invocation
         * under `invocation` — so every approved action reported "Done —
         * undefined". The one moment somebody most needs to be told what
         * happened is the moment after they have agreed to it, and it said
         * nothing at all.
         */
        const done = answer.invocation || {};
        const said = (done.result || '').trim();

        // Another program's permission question: nothing was done here,
        // so the page says what that program was told (programs.js).
        const permit = window.pnPrograms && window.pnPrograms.permitDecided
            ? window.pnPrograms.permitDecided(done, approving, answer.error)
            : '';

        // Sent to the office for a second yes, not carried out (2.0.0);
        // or ended there, said in the page's language.
        const office = window.pnOffice
            ? (approving ? window.pnOffice.sent(done) : '') || window.pnOffice.result(said) : '';

        const note = permit || office || (approving
            ? (answer.error
                ? words('cc.failed', { why: answer.error })
                : (said ? words('cc.doneWith', { said }) : words('cc.done')))
            : words('cc.rejected'));

        addMessage('system', note, { cssClass: 'brain' });
    } catch (err) {
        // Refused because this page is not the assistant's own window:
        // that reason, whichever button was pressed.
        const notHere = String(err.message || '') === words('desk.notHere')
            || String(err.message || '') === words('desk.atTheComputer')
            || String(err.message || '') === words('desk.alwaysHere');

        const why = decision === 'always-program' && !notHere
            ? words('prg.ap.failed', { name: programName || '' })
            : String(err.message || err);

        addMessage('error', why, { cssClass: 'error' });
    }
    refreshApprovals();
    refreshLessons();
    refreshDrives();
    refreshActivity();
    refreshStatus();
}

const MARKS = { executed: '✓', pending: '•', rejected: '×', failed: '!' };

async function refreshActivity() {
    let items = [];
    try {
        items = await api.get('/api/activity');
    } catch {
        return;
    }

    /*
     * Its own box, not the whole panel.
     *
     * This used to clear #activity, which feed.js also draws into — so every
     * three seconds it deleted whatever background job was running and feed.js
     * put it back a second and a half later. That flicker was visible on
     * screen, and the same collision is how a running job came to sit directly
     * above the words "Nothing yet."
     */
    const box = el('activity-items');

    if (!box) return;

    box.textContent = '';

    if (!items.length) {
        window.brainActivityChanged();

        return;
    }

    /*
     * Each entry is an icon, two lines and a tag.
     *
     * The tag is the entry's own kind and outcome — a tool that ran, a message,
     * something waiting on a decision — not a severity invented to give the
     * column some colour. When everything is ordinary, everything is the same
     * colour, and that is the useful state to be able to recognise.
     */
    const KINDS = {
        message: ['MSG', words('cc.kindSaid')],
        tool: ['RUN', words('cc.kindRan')],
        lesson: ['MEM', words('cc.kindLearned')],
        approval: ['ASK', words('cc.kindWaiting')],
    };
    const TAGS = { executed: 'cc.tag.executed', pending: 'cc.tag.pending', rejected: 'cc.tag.rejected', failed: 'cc.tag.failed' };

    items.forEach((item) => {
        const row = document.createElement('div');
        row.className = `feed-item ${item.status || ''}`;

        const icon = document.createElement('span');
        icon.className = 'row-icon';
        icon.textContent = (KINDS[item.kind] || ['·'])[0];

        const text = document.createElement('span');
        text.className = 'row-text';

        const title = document.createElement('span');
        title.className = 'row-name';
        title.textContent = item.summary
            || (item.tool && window.pnToolName ? window.pnToolName(item.tool) : item.tool)
            || '…';

        const when = document.createElement('span');
        when.className = 'row-state';
        when.textContent = [(KINDS[item.kind] || [null, item.kind])[1], ago(item.when)]
            .filter(Boolean).join(' · ');

        text.append(title, when);

        const tag = document.createElement('span');
        tag.className = `feed-tag ${item.status || ''}`;
        tag.textContent = (TAGS[item.status] ? words(TAGS[item.status]) : (item.status || item.kind || ''))
            .toLocaleUpperCase(pageLocale());

        row.append(icon, text, tag);
        box.appendChild(row);
    });

    window.brainActivityChanged();
}

/*
 * "Nothing yet." belongs to neither half of the panel.
 *
 * It is the answer to a question about both — the background jobs feed.js
 * draws and the entries this file draws — so it is settled in one place that
 * both call, rather than by whichever of them happened to run last. Owning it
 * separately is what put a running job directly above the words "Nothing yet."
 */
window.brainActivityChanged = function () {
    const empty = el('activity-empty');

    if (!empty) return;

    const jobs = el('activity-jobs');
    const items = el('activity-items');

    const anything = (jobs && !jobs.hidden && jobs.children.length > 0)
        || (items && items.children.length > 0);

    empty.hidden = anything;
};

/*
 * How long ago, in words.
 *
 * Rounded on purpose. "Four minutes ago" is what somebody wants from a feed;
 * a timestamp to the second is a thing to decode.
 */
function ago(when) {
    if (!when) return '';

    const seconds = (Date.now() - new Date(when).getTime()) / 1000;

    if (!isFinite(seconds) || seconds < 0) return '';
    if (seconds < 60) return words('cc.justNow');
    if (seconds < 3600) return words('cc.minutesShort', { n: Math.round(seconds / 60) });
    if (seconds < 86400) return words('cc.hoursShort', { n: Math.round(seconds / 3600) });

    return words('cc.daysShort', { n: Math.round(seconds / 86400) });
}

// Returns whether anything was restored, so the caller knows whether a
// greeting would be an opening or an interruption.
async function restoreConversation() {
    try {
        const convo = await api.get('/api/conversations/latest');

        /*
         * What was said, and only that.
         *
         * A stored conversation holds the raw output of every tool the brain
         * called as well as the two people in it. Replaying all of it put
         * search results in the transcript as though the brain had read them
         * out — the same fault as showing the system prompt, which this
         * already guarded against.
         */
        const said = (convo.messages || []).filter(
            (m) => (m.role === 'user' || m.role === 'assistant') &&
                (m.content || '').trim() !== ''
        );

        if (!said.length) return false;

        // Only if there is one. A conversation restored without its identity
        // still reads correctly; carrying on from it would start a new one,
        // which is a smaller fault than showing an empty screen.
        if (convo.id) {
            state.conversationId = convo.id;
            // Where it is kept, sent back with it (review 21.2).
            state.keptIn = convo.kept_in || null;
        }

        // Each answer with the question before it, so it can be asked again.
        answeredBy(said).forEach(({ message: m, yours, answered, text }) => {
            addMessage(
                yours ? 'you' : state.brainName,
                text,
                yours ? { cssClass: 'you' } : { cssClass: 'brain', sources: m.sources || [], answered }
            );
        });

        return true;
    } catch {
        /* An empty console is a fine fallback; don't block startup on history. */
        return false;
    }
}

/*
 * Opening a conversation from the history beside it.
 *
 * Replaces what is on screen rather than adding to it, and takes the
 * conversation's identity with it, so carrying on from an old exchange
 * continues that one instead of quietly starting another.
 */
window.brainOpenConversation = async function (id) {
    // Opened from the column (or the phone's menu): shown, in front.
    if (window.pnShow) window.pnShow('console');

    let convo;

    try {
        convo = await api.get(`/api/conversations/${id}`);
    } catch (err) {
        addMessage('error', String(err.message || err), { cssClass: 'error' });

        return;
    }

    const transcript = el('transcript');

    if (transcript) transcript.innerHTML = '';

    if (window.pnShell) window.pnShell.sources([]);

    state.conversationId = convo.id;
    state.keptIn = convo.kept_in || null;

    /*
     * What was said, and only that.
     *
     * A stored conversation holds more than the two people in it: the system
     * prompt that set the brain up, and the raw output of every tool it
     * called. Replaying all of it put "You are PN Brain, Alex's personal AI
     * assistant…" at the top of the transcript as though the brain had opened
     * by reciting its own instructions, and buried the actual exchange under
     * tool output nobody asked to see twice.
     */
    answeredBy((convo.messages || [])
        .filter((m) => m.role === 'user' || m.role === 'assistant')
        .filter((m) => (m.content || '').trim() !== ''))
        .forEach(({ message: m, answered, text }, i, all) => {
            addMessage(
                m.role === 'user' ? 'you' : state.brainName,
                text,
                // Only a question still waiting gets its answer buttons: the
                // last message, and only when it is the assistant's.
                m.role === 'user' ? { cssClass: 'you' } : {
                    cssClass: 'brain',
                    answers: i === all.length - 1,
                    sources: m.sources || [],
                    // The question before it, so it can be asked again.
                    answered,
                }
            );
        });
};

/* ---------- wiring ---------- */

el('composer').addEventListener('submit', (e) => {
    e.preventDefault();
    const input = el('input');
    // With any files attached (shell.js): their full paths go first. They
    // stay attached unless send() takes the message.
    const text = window.pnShell ? window.pnShell.attachedLines(input.value) : input.value;
    input.value = '';
    input.style.height = 'auto';

    /*
     * Typing while it is working interrupts it, the same as speaking over it.
     *
     * Cutting in by voice has worked for a while and typing did not, so the
     * only way to add something mid-answer was to talk — which is no use to
     * somebody at a keyboard, or in a room where they would rather not. The
     * message then queued behind a turn that might run for minutes, and by the
     * time it was read the moment had passed.
     *
     * The voice stops, what was already said is kept as what was said, and the
     * new message goes in as the next thing — so it reads as a person adding
     * to a conversation rather than as one being abandoned and restarted.
     */
    const step = window.brainWork ? window.brainWork() : null;

    if (text.trim() && step && step.busy && !step.background) {
        stopTalking();
    }

    send(text, { withAttached: true });
});

// Enter sends, Shift+Enter breaks the line — the convention everywhere else.
el('input').addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && !e.shiftKey) {
        e.preventDefault();
        el('composer').requestSubmit();
    }
});

el('input').addEventListener('input', (e) => {
    e.target.style.height = 'auto';
    e.target.style.height = `${Math.min(e.target.scrollHeight, 190)}px`;
});

/*
 * Opening the program: which conversation this is, and what it has to say.
 *
 * Both, in that order, because the second only makes sense once you know the
 * first. The greeting is composed on the server from what it already knows
 * rather than generated by the model, so it arrives immediately — a greeting
 * that takes a minute to appear is not a greeting.
 */
async function openWhereWeLeftOff(canSpeak) {
    let greeting;

    try {
        greeting = await api.get('/api/greeting?lang=' + encodeURIComponent(window.pnLang ? window.pnLang() : ''));
    } catch {
        return;
    }

    /*
     * Either the conversation you were in, or a new one — and the screen says
     * which before anything else appears on it.
     *
     * The brain decides, because the rule is one rule and it belongs in one
     * place: a restart in the middle of something is an interruption and
     * carrying on is what was meant; a day later is a different day.
     */
    if (greeting.carry_on) {
        const restored = await restoreConversation();

        if (restored && greeting.last) {
            markThread(words('cc.carryingOn', { when: whenSaid(greeting.last.when) }));
        }
    } else {
        state.conversationId = null;

        if (greeting.last) {
            const topic = (greeting.last.topic || '').trim();

            const about = topic.length > 60 ? `${topic.slice(0, 60).trimEnd()}…` : topic;

            markThread(topic
                ? words('cc.newThreadAbout', { when: whenSaid(greeting.last.when), topic: about })
                : words('cc.newThread', { when: whenSaid(greeting.last.when) }));
        }
    }

    if (!greeting.text) return;

    /*
     * Written whenever it is said.
     *
     * It used to be spoken on every start and written only onto a fresh
     * screen, on the reasoning that reintroducing itself over a transcript
     * somebody is reading is noise. That produced something worse: a voice
     * saying a sentence that appears nowhere on the page, so the record and
     * the room disagreed about what had just been said — and the transcript
     * is meant to be the record of exactly that.
     *
     * If it is worth saying it is worth showing. If it is not worth showing it
     * should not be said.
     */
    addMessage(state.brainName, greeting.text, { cssClass: 'brain' });

    /*
     * And the introduction in full, in the conversation.
     *
     * It is a list — what it can do and the words to ask for each — and a list
     * is the wrong shape for something said out loud. So the voice gets one
     * sentence and the chat gets the whole of it, where it can be read,
     * scrolled back to, and left alone until it is wanted.
     *
     * Sent once, by the brain, and never offered again.
     */
    if (greeting.shown) {
        addMessage(state.brainName, greeting.shown, { cssClass: 'brain' });
    }

    // Under the room: a greeting is something it says on its own, and nobody
    // asked for it at the level of an answer they were waiting for.
    if (canSpeak) {
        api.post('/api/speak', { text: greeting.text, unprompted: true }).catch(() => {});
    }
}

(async function start() {
    drawEmptyConversation();
    if (window.pnStates) window.pnStates.offline.wire(refreshStatus);
    await refreshStatus();

    let canSpeak = false;

    try {
        canSpeak = (await api.get('/api/status')).capabilities.includes('speech');
    } catch {
        // A greeting nobody hears is still worth showing.
    }

    /*
     * Spoken every time; written only on a fresh screen.
     *
     * Opening the program used to be silent whenever there was a conversation
     * to restore, which is nearly always — so the one moment somebody most
     * wants to be told where things stand was the one moment it said nothing
     * at all, and a restart in the middle of an hour of work looked
     * indistinguishable from nothing having happened.
     */
    /*
     * A first run is no longer special here: the naming card it waited for
     * is gone.
     */
    // A first run is opened like any other: there is no card to wait for,
    // and the opener, if any, is the assistant's own (firstmeeting.go).
    await openWhereWeLeftOff(canSpeak);

    refreshApprovals();
    refreshLessons();
    refreshDrives();
    refreshActivity();
    el('talk').onclick = toggleTalking;
    el('input').focus();

    // The status pill is written in the page's language, so a change of
    // language redraws it rather than waiting for the next poll.
    window.addEventListener('pn-language', () => {
        if (el('boot')) drawEmptyConversation();
        refreshStatus();
        refreshApprovals();
        refreshLessons();
        refreshDrives();
        refreshActivity();

        const talk = el('talk');

        if (talk && talk.dataset.state) setTalkButton(talk.dataset.state);
    });

    // Polling rather than websockets: approvals can be decided from the Filament
    // admin or another window, and a few seconds of staleness costs nothing here.
    setInterval(() => {
        refreshStatus();
        refreshApprovals();
        refreshLessons();
        refreshDrives();
        refreshActivity();
    }, 5000);
})();

/*
 * Stopping it mid-sentence.
 *
 * Cutting in by talking has worked for a while — the level detector watches for
 * it while the brain speaks — but that was the only way, and it requires being
 * somewhere you can talk. Somebody at the keyboard, or in a room where they
 * would rather not shout, had to sit through four paragraphs of an answer they
 * could already tell was wrong.
 *
 * Escape as well as the button, because Escape is what everything else on the
 * machine uses for "not that" and a hand is already on the keyboard.
 */
/*
 * Stop means stop.
 *
 * It used to mean "stop the voice", so pressing it during a minute of thinking
 * did nothing at all: the model carried on, holding the only processor on the
 * machine, and whatever was said next queued behind an answer already
 * abandoned. Three things now, which is what stopping an assistant means — the
 * voice, the work, and whatever it was about to do next.
 */
async function stopTalking() {
    try {
        await api.post('/api/interrupt', {});
    } catch {
        // Nothing to report. If the request failed the voice is still going,
        // which says so by itself.
    }

    if (state.inFlight) {
        state.inFlight.abort();
        state.inFlight = null;
    }
}

window.brainStop = stopTalking;

/*
 * Listening while it is working, and stopping for whatever is said.
 *
 * Cutting in used to work only while it was speaking, which is the smaller
 * half of the wait: on this machine most of a turn is thinking, with the
 * microphone shut. So the one moment somebody most wants to say "no, not that"
 * was the one moment nothing was listening.
 *
 * And it asked for the name. The name is what separates being spoken to from
 * being in the same room as a television, and it earns that everywhere except
 * here — this is the brain already working for the person who has just started
 * talking, so there is nothing to disambiguate. Being made to say a name
 * before you can interrupt is being made to wait your turn by the thing that
 * is supposed to be waiting for you.
 *
 * What still has to hold is that it was speech at all. The recording has
 * already passed the test that tells a voice from a fan, which is the one that
 * matters in a room with this machine in it.
 */
async function watchForYou(abandon) {
    if (!talking.on) return;

    while (!abandon.signal.aborted && state.busy) {
        let heard;

        try {
            heard = await api.post('/api/turn', {
                device: el('microphone').value || '',
                engaged: false,
                interrupting: true,
            }, abandon.signal);
        } catch (err) {
            // The turn finished and took the listen with it, which is the
            // ordinary way out of this loop.
            if (abandon.signal.aborted || !state.busy) return;

            /*
             * Otherwise the microphone was busy for a moment — its own voice
             * holds it while it speaks — so wait and ask again rather than
             * giving up. Giving up here would close the microphone for the
             * rest of the answer, which is most of the time somebody wants to
             * be able to cut in.
             */
            await new Promise((again) => setTimeout(again, 1500));

            continue;
        }

        if (!heard || !heard.addressed) continue;

        const said = (heard.transcript || '').trim();

        /*
         * Stop first, then say what was said.
         *
         * Abandoning the answer before sending the new sentence matters: the
         * two would otherwise be answered at once on a machine with one
         * processor, and the thing being interrupted would win the race.
         */
        await stopTalking();

        if (said) {
            // Given a moment for the abandoned turn to unwind, so this arrives
            // as the next thing rather than as a second thing at the same time.
            setTimeout(() => send(said), 150);
        }

        return;
    }
}

el('stop-now')?.addEventListener('click', stopTalking);

document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;

    // Not while typing: Escape in a text box means "leave this field", and
    // hijacking it would make the composer feel broken.
    const typing = document.activeElement;

    if (typing && /^(INPUT|TEXTAREA)$/.test(typing.tagName)) return;

    stopTalking();
});

/*
 * The button appears exactly while there is something to stop.
 *
 * Driven by the same reading everything else uses rather than a second poll of
 * its own; see signals.js.
 */
setInterval(() => {
    const button = el('stop-now');

    if (!button) return;

    const step = window.brainWork ? window.brainWork() : { busy: false };

    // Background work is the brain's own; nobody is waiting on it and stopping
    // it is not what this button is for.
    button.hidden = !(step.busy && !step.background);
}, 400);

/*
 * Keeping the button, the core and the feed telling the same story.
 *
 * There were two accounts of what the brain was doing and they disagreed. The
 * talk button and the core were driven by this page's own loop — which knows
 * when it asked for a turn and nothing else — while the feed came from the
 * brain itself. So the button read "Waiting" while the panel beside it showed
 * a recogniser part-way through a sentence, and the core was amber for work
 * the button said was not happening.
 *
 * The brain's account wins, because it is the one that knows. The page's loop
 * still sets the state at the moments it alone is aware of — the microphone
 * opening, a turn being sent — and anything the brain reports overrides it
 * while a turn is in flight.
 */
/*
 * No mapping of its own any more.
 *
 * This used to collapse the brain's kinds into the four the button knew —
 * transcribing and tool both became "thinking" — so mid-turn the button named
 * and coloured the same instant differently from the panel beside it. The
 * shared status is used unchanged; see status.js.
 */

setInterval(() => {
    // Only while the page is holding a voice conversation. Somebody typing has
    // not asked the button to narrate, and background work the brain gave
    // itself is not something to report as though they were waiting on it.
    if (!talking.on) return;

    const step = window.brainWork ? window.brainWork() : null;

    if (!step || !step.busy) return;

    // Listening is reported as background, since nobody waits on it, but it is
    // exactly the state the button exists to show.
    if (step.background && step.kind !== 'listening') return;

    const status = window.brainStatusOf(step);

    if (status && el('talk')?.dataset.status !== status) setTalkButton(status);
}, 500);

/*
 * The answer appearing as it is written.
 *
 * It used to arrive in one piece at the end, so a turn that takes a minute
 * showed nothing for a minute — and on a spoken turn the assistant talked the
 * whole way through while the transcript beside it stayed empty. From the
 * outside that is indistinguishable from a program that has stopped, which is
 * the doubt every other part of this interface exists to remove.
 *
 * A draft, replaced by the real message when the turn finishes. It carries a
 * class of its own so it can be told apart in the DOM and removed cleanly,
 * rather than being left behind as a duplicate of the answer beside it.
 */
function showDraft(text) {
    const transcript = el('transcript');

    if (!transcript) return;

    let draft = transcript.querySelector('.msg-draft');

    if (!text) {
        if (draft) draft.remove();

        return;
    }

    if (!draft) {
        draft = document.createElement('div');
        draft.className = 'msg brain msg-draft';

        const who = document.createElement('span');
        who.className = 'who';
        who.textContent = state.brainName;

        const body = document.createElement('div');
        body.className = 'body';

        draft.append(who, body);
        transcript.appendChild(draft);
    }

    const body = draft.querySelector('.body');

    if (body.textContent !== text) {
        body.textContent = text;

        // Only while already at the bottom, so reading back through the
        // conversation is not yanked forward every time a word arrives.
        const atBottom = transcript.scrollHeight - transcript.scrollTop
            - transcript.clientHeight < 80;

        if (atBottom) transcript.scrollTop = transcript.scrollHeight;
    }
}

setInterval(() => {
    const step = window.brainWork ? window.brainWork() : null;

    showDraft(step && step.busy ? (step.so_far || '') : '');
}, 400);

/*
 * What it is doing, inside the conversation rather than beside it.
 *
 * The panel on the left has always carried this, and it is the wrong place for
 * it during a turn: somebody reading a conversation is looking at the
 * conversation, and a tool that ran between their question and the answer is
 * part of that exchange, not a separate stream to cross-reference by
 * timestamp.
 *
 * So the steps of the turn in flight appear under the question that caused
 * them — what ran, what it was asked, what came back — and settle into a quiet
 * record once the answer arrives. The same information either way; the
 * difference is whether it reads as part of the conversation or as telemetry.
 */
const SHOWN_IN_CHAT = new Set(['tool', 'thinking', 'transcribing', 'learning']);

function showActivity(steps) {
    const transcript = el('transcript');

    if (!transcript) return;

    let box = transcript.querySelector('.turn-activity');

    if (!steps.length) {
        if (box) box.remove();

        return;
    }

    if (!box) {
        box = document.createElement('div');
        box.className = 'turn-activity';
        transcript.appendChild(box);
    }

    const signature = steps
        .map((s) => `${s.kind}|${s.note}|${(s.detail || []).join('~')}`)
        .join('\n') + (window.pnLang ? window.pnLang() : '');

    if (box.dataset.shown === signature) {
        // Only the clock on the last line moves.
        const last = box.lastElementChild?.querySelector('.act-took');
        const step = steps[steps.length - 1];

        if (last && step) last.textContent = feedTime(step.took);

        return;
    }

    box.textContent = '';
    box.dataset.shown = signature;

    steps.forEach((step, i) => {
        const row = document.createElement('div');
        row.className = 'act';
        row.dataset.status = window.brainStatusOf
            ? window.brainStatusOf({ ...step, busy: true })
            : 'thinking';
        row.dataset.running = i === steps.length - 1 ? 'yes' : 'no';

        const dot = document.createElement('span');
        dot.className = 'act-dot';

        const body = document.createElement('span');
        body.className = 'act-body';

        const what = document.createElement('span');
        what.className = 'act-what';
        what.textContent = step.note && window.pnStepLine
            ? window.pnStepLine(step.note, step)
            : step.note || step.kind;
        body.appendChild(what);

        (step.detail || []).forEach((line, i) => {
            const d = document.createElement('span');
            d.className = 'act-detail';
            d.textContent = window.pnDetailLine ? window.pnDetailLine(step, i) : line;
            body.appendChild(d);
        });

        const took = document.createElement('span');
        took.className = 'act-took';
        took.textContent = feedTime(step.took);

        row.append(dot, body, took);
        box.appendChild(row);
    });

    const atBottom = transcript.scrollHeight - transcript.scrollTop
        - transcript.clientHeight < 120;

    if (atBottom) transcript.scrollTop = transcript.scrollHeight;
}

/*
 * Only the steps of the turn being answered.
 *
 * The history holds listening and learning as well, and those belong in the
 * panel rather than in the conversation: nobody asked for them and they happen
 * whether or not anybody is talking. What goes here is the work that this
 * question caused.
 */
async function pollActivity() {
    const step = window.brainWork ? window.brainWork() : null;

    if (!step || !step.busy || step.background) {
        showActivity([]);

        return;
    }

    try {
        const reply = await api.get('/api/steps');
        const steps = (reply.steps || []).filter(
            (s) => SHOWN_IN_CHAT.has(s.kind) && !s.background
        );

        // The current turn only: everything since the last time it was idle.
        showActivity(steps.slice(-6));
    } catch {
        /* The conversation still reads without it. */
    }
}

setInterval(pollActivity, 2000);
