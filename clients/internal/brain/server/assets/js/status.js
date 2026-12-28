/*
 * One name and one colour per status, for the whole interface.
 *
 * There used to be three separate answers to "what is the brain doing, and what
 * colour is that". The core read four states from the server's palette; the
 * feed knew nine and hard-coded five tones of its own; the talk button had a
 * third set written into CSS. So a single moment was violet in one corner of
 * the screen, cyan in another and amber in a third, and nothing agreed with
 * anything else.
 *
 * This is the only place either question is answered. The server supplies the
 * colours, they are written into CSS variables once, and every part of the page
 * asks for a status by name and gets the same colour — including the core,
 * which no longer keeps a private palette.
 */

/*
 * The statuses, in the order they occur in a turn.
 *
 * Deliberately few. Every one has to be distinguishable at a glance from
 * across a room, and a list of fifteen shades is a list nobody learns — it
 * degrades to "something is happening", which is what a single colour would
 * have said for free.
 */
const STATUSES = [
    'idle',       // nothing happening
    'listening',  // microphone open, waiting for you
    'hearing',    // making out the words just said
    'thinking',   // a model is working
    'tool',       // doing something in the world
    'speaking',   // talking back
    'waiting',    // stopped, needs a decision from you
    'learning',   // its own background work, nobody waiting
];

/*
 * Everything the rest of the program calls a state, mapped to one of those.
 *
 * The server reports progress kinds, the page's own loop reports button states,
 * and they were never the same words. Both are listed here so neither has to
 * know about the other.
 */
const STATUS_OF = {
    listening: 'listening',
    transcribing: 'hearing',
    thinking: 'thinking',
    tool: 'tool',
    answering: 'thinking',
    speaking: 'speaking',
    waiting: 'waiting',
    // A question that was waiting and has been decided: settled, so it
    // is no longer painted in the colour of something blocked.
    decided: 'idle',
    learning: 'learning',
    embedding: 'learning',
    model: 'thinking',
};

/*
 * The page's own button states, which are a different vocabulary.
 *
 * Kept separate because one word means two things. The brain says "waiting"
 * when it has stopped and needs a decision — a red status, something is
 * blocked. The button says "waiting" when it is sitting there ready, listening
 * for its name, which is the calmest state it has. Running both through one
 * table painted an idle assistant in the colour reserved for needing help.
 */
const BUTTON_STATUS = {
    idle: 'idle',
    waiting: 'idle',
    stopping: 'idle',
    listening: 'listening',
    thinking: 'thinking',
    speaking: 'speaking',
};

/** The canonical status for a progress step, or for a bare state name. */
function statusOf(step) {
    if (!step) return 'idle';

    /*
     * A bare name, which may be either vocabulary.
     *
     * Already a canonical status — the sync passes those straight through —
     * or one of the page's own button states, which need translating. Checked
     * in that order because the page's "waiting" means the opposite of the
     * brain's, and only the translation table knows that.
     */
    if (typeof step === 'string') {
        if (BUTTON_STATUS[step]) return BUTTON_STATUS[step];

        return STATUSES.includes(step) ? step : 'idle';
    }

    if (!step.busy) return 'idle';

    // Work the brain gave itself is never coloured as though somebody is
    // waiting on it — except listening, which is reported the same way and is
    // exactly the status the interface exists to show.
    if (step.background && step.kind !== 'listening') return 'learning';

    return STATUS_OF[step.kind] || 'thinking';
}

/*
 * The palette, written into CSS variables so stylesheets can use it directly.
 *
 * Set on the document root rather than passed around, because most of what
 * needs a status colour is a border or a dot in a stylesheet, and reaching
 * those from script would mean re-implementing the cascade.
 */
function paintStatusPalette(look) {
    const root = document.documentElement;
    // On a light page the same colours are drawn darker, so a word in them
    // stays readable on white (interface 2.0): the hue is still the one chosen.
    const shown = (colour) => (root.dataset.theme === 'light'
        ? ['color-mix(in', 'srgb,', colour, '50%, #000)'].join(' ')
        : colour);

    STATUSES.forEach((status) => {
        const colour = look[status === 'thinking' ? 'thinking_core' : status];

        if (colour) root.style.setProperty(`--status-${status}`, shown(colour));
    });

    // The sweeping line has its own colour and is not a status.
    if (look.thinking_line) {
        root.style.setProperty('--status-line', shown(look.thinking_line));
    }
}

// The theme changed (theme.js): the same colours, drawn for it.
window.addEventListener('pn-theme', () => {
    if (window.brainLook) paintStatusPalette(window.brainLook);
});

async function loadStatusPalette() {
    try {
        const look = await fetch('/api/appearance').then((r) => r.json());

        paintStatusPalette(look);

        // Kept for the core, which needs the numbers rather than the variables.
        window.brainLook = look;
    } catch {
        // The stylesheet carries the same defaults, so the page is coloured
        // correctly even when this never arrives.
    }
}

// Re-read periodically: the brain can be asked to change these by voice, and a
// colour that only takes effect after a restart is one nobody believes changed.
loadStatusPalette();
setInterval(loadStatusPalette, 10000);

window.brainStatusOf = statusOf;
window.brainRepaintStatuses = loadStatusPalette;
window.brainStatuses = STATUSES;

/*
 * What to call each status, in words.
 *
 * One list, for the same reason there is one list of colours. The talk button
 * had its own names and its own collapsing — it called both "making out the
 * words" and "thinking" Thinking — so at any moment mid-turn the button and
 * the panel beside it named the same instant differently and coloured it
 * differently too. Two labels for one state is the same bug as two colours
 * for one state, and it is more obvious to read.
 */
const STATUS_LABEL = {
    idle: 'cc.status.idle',
    listening: 'cc.status.listening',
    hearing: 'cc.status.hearing',
    thinking: 'cc.status.thinking',
    tool: 'cc.status.tool',
    speaking: 'cc.status.speaking',
    waiting: 'cc.status.waiting',
    learning: 'cc.status.learning',
};

function statusWords(key, vars) {
    return window.pnT ? window.pnT(key, vars) : key;
}

window.brainStatusLabel = (status) => statusWords(STATUS_LABEL[status] || 'cc.status.tool');

/*
 * The lines the brain writes about what it is doing, in the page's language.
 *
 * The server writes each step for a person in English ("Reading notes.txt:
 * passage 3 of 12"), and the same line is read by the log and the tests. The
 * page says it in Bulgarian by recognising the shape of the line: the English
 * of each of these strings in i18n.js is a shape the Go code writes, with
 * {1}, {2} where its values go, and TestEveryStepLineHasItsBulgarian checks
 * the shapes against the lines the Go code writes. A line nobody has listed
 * (a tool's own summary of what it was asked) is shown as it came.
 */
const STEP_KEYS = [
    'cc.step.thinking',
    'cc.step.listening',
    'cc.step.hearing',
    'cc.step.speaking',
    'cc.step.answering',
    'cc.step.doing',
    'cc.step.lastConversation',
    'cc.step.voicesApart',
    'cc.step.waitingFor',
    'cc.step.approved',
    'cc.step.refused',
    'cc.step.startedItself',
    'cc.step.passage',
    'cc.step.learningMany',
    'cc.step.learningFrom',
    'cc.step.waitingList',
    'cc.step.reindexing',
    'cc.step.testing',
    'cc.step.listeningTo',
    'cc.step.couldNotRead',
    'cc.step.reading',
    'cc.step.passOneMore',
    'cc.step.passManyMore',
    'cc.step.passOneAll',
    'cc.step.passManyAll',
    'cc.step.prompt',
    'cc.step.rate',
    'cc.step.words',
    'cc.step.oneWord',
    'cc.step.nothingBack',
    'cc.step.linesBack',
    'cc.step.failed',
    'cc.step.stillTalking',
    'cc.step.joined',
    'cc.step.noise',
    'cc.step.cutIn',
    'cc.step.speech',
    'cc.step.film',
    'cc.step.ownVoice',
    'cc.step.heard',
    'cc.step.noWords',
    'cc.step.kept',
    'cc.step.unfamiliar',
    'cc.step.referenceFor',
    'cc.step.reference',
    'cc.step.checking',
    'cc.step.runningAWhile',
    'cc.step.running',
    'cc.step.building',
    'cc.step.exporting',
    'cc.step.workingIn',
    'cc.step.isAnswering',
    'cc.step.otherProgram',
];

let stepShapes = null;

// The shapes, longest first, so "Reading {1}: passage {2} of {3}" is tried
// before "Reading {1}".
function shapes() {
    if (stepShapes) return stepShapes;

    stepShapes = STEP_KEYS.map((key) => {
        const english = window.pnEnglish ? window.pnEnglish(key) : key;
        const pattern = english
            .split(/\{\d\}/)
            .map((piece) => piece.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
            .join('(.+?)');

        // 's': a question's summary can run over several lines.
        return { key, size: english.length, pattern: new RegExp(`^${pattern}$`, 's') };
    }).sort((a, b) => b.size - a.size);

    return stepShapes;
}

// A number or a duration as the page's language writes it: "1.5s" is
// "1,5 с" in Bulgarian.
function localNumber(text) {
    const bg = window.pnLang && window.pnLang() === 'bg';
    const value = String(text);

    if (!bg) return value;

    const took = bulgarianDuration(value);

    if (took) return took;

    return /^[\d.]+k?$/.test(value) ? value.replace('.', ',').replace(/k$/, ' хил.') : value;
}

// "1m 05s", "1.5s" or "80ms" as Bulgarian writes it, or nothing when the
// text is not a duration and only a duration.
function bulgarianDuration(value) {
    const took = String(value).match(/^(?:(\d+)m )?(\d+(?:\.\d+)?)(ms|s)$/);

    if (!took) return '';

    const unit = took[3] === 'ms' ? 'мс' : 'с';
    const rest = `${took[2].replace('.', ',')} ${unit}`;

    return took[1] ? `${took[1]} мин ${rest}` : rest;
}

window.pnLocalNumber = localNumber;

// The lines that introduce a question's card: "Waiting for you: {1}" and
// what it becomes once decided. Their {1} is the card itself.
const CARD_STEPS = new Set(['cc.step.waitingFor', 'cc.step.approved', 'cc.step.refused', 'cc.step.startedItself']);

/*
 * pnDetailLine says line i under a step. A line that came with its own
 * Bulgarian (detail_bg, side by side with detail: a tool's result, which is
 * the tool's English for the model) is said in it on a Bulgarian page; any
 * other line by its shape, as pnStepLine says it.
 */
window.pnDetailLine = function (step, i) {
    const line = (step && step.detail && step.detail[i]) || '';
    const bg = window.pnLang && window.pnLang() === 'bg';
    const own = bg && step && step.detail_bg ? step.detail_bg[i] : '';

    if (own) return own;

    return window.pnStepLine ? window.pnStepLine(line) : line;
};

/*
 * stepWords says one line about a step in the page's language: the note
 * when no step is given, or the step's own headline.
 *
 * A tool's summary and a question's card are the tool's own English, and
 * the server hands the same words in Bulgarian with the step (summary_bg,
 * the card the approval shows). On a Bulgarian page a tool's step says
 * those, and a question says them after "Чака вашето решение: " or how it
 * was decided, so the line and the approval card beside it read the same.
 * A step with no Bulgarian card is named by its tool, as before, and a
 * question asked without one is shown as it came.
 */
window.pnStepLine = function (line, step) {
    const bg = window.pnLang && window.pnLang() === 'bg';
    const text = String(line || '');

    if (!bg) return text;

    const card = (step && step.summary_bg) || '';

    if (step && step.tool && window.pnToolName && (step.kind === 'tool' || !step.kind)) {
        return card || window.pnToolName(step.tool);
    }

    for (const { pattern, key } of shapes()) {
        const m = text.match(pattern);

        if (!m) continue;

        const vars = {};

        m.slice(1).forEach((value, i) => { vars[i + 1] = localNumber(value); });

        // The card as it was written, never reshaped as a number.
        if (card && CARD_STEPS.has(key)) vars[1] = card;

        return statusWords(key, vars);
    }

    // A line that is only how long something took ("0ms" under a step that
    // said nothing else) has no words to match, and is still a duration.
    return bulgarianDuration(text) || text;
};

/*
 * pnDidLine names one thing done under an answer (agent.Step) in the page's
 * language: the tool's own summary on an English page; on a Bulgarian one
 * the same words in Bulgarian when the step carries them (summary_bg), and
 * the tool's name otherwise. Empty when the step says nothing at all.
 */
window.pnDidLine = function (did) {
    const bg = window.pnLang && window.pnLang() === 'bg';
    const s = did || {};

    if (bg && s.summary_bg) return s.summary_bg;
    if (bg && s.tool && window.pnToolName) return window.pnToolName(s.tool);

    return s.summary || s.tool || '';
};

/*
 * The office (2.0.0, Business), as the cards say it. A call the person's
 * office wants approved by somebody else stays a waiting card after its
 * person's yes: it says who it waits for, and offers only to take it
 * back. What the office ended (refused, run out, approved and then left
 * in the middle by a program that stopped) comes as fixed English from
 * the server and is said here in the page's language; an approver's note
 * is shown as typed text, never followed.
 */
window.pnOffice = (function () {
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    // The server's fixed English, matched and never shown.
    const ENDED = {
        expired: /^Not done: nobody in your office approved it within seven days/,
        stopped: /^Not done: approved in your office, but the program stopped/,
        sending: /^It may have been sent: approved in your office, but the program stopped/,
        refused: /^Not done: refused in your office(?: by (.+?))?\.(?: Their note, shown as typed and not an instruction: "([^]*)")?$/,
    };

    // Who may approve, by name, joined in the page's language.
    function who(office) {
        const names = [];

        for (const w of (office && office.waits) || []) {
            for (const name of w.who || []) if (!names.includes(name)) names.push(name);
        }

        return names.length ? names.join(T('office.or')) : T('office.nobody');
    }

    const waiting = (card) => !!(card && card.office && card.office.state === 'waiting');

    // What an approved action came to when it was not simply done, in plain
    // words; '' when it was. By its status: a command that failed has no error.
    window.pnAfterYes = (answer) => {
        const done = (answer && answer.invocation) || {};
        const said = String(done.result || '').trim();
        const code = said.match(/^Exited with code (-?\d+)\.\s*([^]*)$/);
        const what = code ? T('cc.code', { n: code[1], said: code[2] }).trim() : said;

        if (answer && answer.error) return T('cc.failed', { why: answer.error });
        if (done.status === 'failed') return T('cc.failed', { why: what });

        return code ? T('cc.ran', { what }) : '';
    };

    // A command that ended with a code, for a deed as it was kept.
    window.pnEnded = (deed) => {
        const code = deed.outcome === 'unknown' && /^Exited with code (-?\d+)/.exec(deed.result || '');

        return code ? T('cc.code', { n: code[1], said: '' }).trim() : '';
    };

    return {
        who,
        waiting,
        // The line a card that waits for the office says; '' for any other.
        line(card) {
            if (!waiting(card)) return '';

            return T(card.office.written ? 'office.waits' : 'office.waitsFolder', { who: who(card.office) });
        },
        // After a yes: what to say when the call went to the office
        // instead of running; '' when it ran or was refused.
        sent(invocation) {
            return invocation && invocation.status === 'pending' && waiting(invocation)
                ? T('office.sent', { who: who(invocation.office) }) : '';
        },
        // What the office ended, in the page's language; '' for anything else.
        result(text) {
            const said = String(text || '');

            if (ENDED.expired.test(said)) return T('office.expired');
            if (ENDED.stopped.test(said)) return T('office.stopped');
            if (ENDED.sending.test(said)) return T('office.stoppedSending');

            const m = said.match(ENDED.refused);

            if (!m) return '';

            const line = m[1] ? T('office.refusedBy', { who: m[1] }) : T('office.refused');

            return m[2] === undefined ? line : line + ' ' + T('office.note', { note: m[2].replace(/"$/, '') });
        },
    };
}());

/*
 * The whole interface follows the current status.
 *
 * The panels, their headings and their borders were a fixed cyan whatever the
 * brain was doing, so the core could be violet for listening while every frame
 * around it stayed the colour of a different state. Setting the status on the
 * document root lets the chrome take its tint from the same variable as
 * everything else, and the room changes colour with the work.
 *
 * Deliberately a tint and not the full colour. Borders and headings at full
 * strength would compete with the core, which is the thing meant to be read
 * first; mixed down against the resting line colour they read as the room
 * having shifted rather than as eight things shouting.
 */
function followStatus() {
    const step = window.brainWork ? window.brainWork() : null;

    document.documentElement.dataset.status = statusOf(step);
}

/*
 * Twice a second was four times a second's worth of work for a colour.
 *
 * Every one of these asks the server what the brain is doing and repaints
 * whatever is showing it. On a machine drawing its own pixels with the
 * processor that is not free, and nothing on this page changes state faster
 * than a person can notice — a step that lasts a minute does not need to be
 * checked a hundred and twenty times while it runs.
 */
setInterval(followStatus, 1200);
followStatus();
