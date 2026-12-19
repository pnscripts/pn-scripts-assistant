/*
 * Settings, and being introduced once.
 *
 * Everything here can also be done by asking out loud — that is the point of
 * the tools behind it. This exists because a minute of a local model thinking
 * is a long way to go to rename something, and anything the brain can change
 * about this program its owner should be able to change without asking it.
 */

/*
 * Wrapped, because these are plain scripts sharing one global scope.
 *
 * Unwrapped, `const el` here collided with the same name already declared at
 * the top of console.js, which is a SyntaxError — and a SyntaxError does not
 * fail the line, it fails the file. Every panel this script fills stayed empty
 * with nothing on screen to say why.
 */
(function () {

const el = (id) => document.getElementById(id);
const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
const bg = () => window.pnLang && window.pnLang() === 'bg';

// Whether the person's office keeps this computer private (2.0.0).
let privateByOffice = false;

/*
 * Every status, in the order it happens during a turn.
 *
 * All of them, not the four the core used to know. The panel offering fewer
 * colours than the interface actually shows is how three of them ended up
 * unchangeable — and the ones left out were the ones somebody is most likely
 * to want moved, since "working out what you said" and "thinking" sit next to
 * each other in meaning and have to be far apart in colour.
 *
 * The wording under each is when it appears, because a colour picker beside
 * the word "hearing" tells nobody which moment it paints.
 */
const colourParts = () => [
    ['idle', T('sys.colour.idle'), T('sys.colour.idleWhen')],
    ['listening', T('sys.colour.listening'), T('sys.colour.listeningWhen')],
    ['hearing', T('sys.colour.hearing'), T('sys.colour.hearingWhen')],
    ['thinking_core', T('sys.colour.thinking'), T('sys.colour.thinkingWhen')],
    ['tool', T('sys.colour.tool'), T('sys.colour.toolWhen')],
    ['speaking', T('sys.colour.speaking'), T('sys.colour.speakingWhen')],
    ['waiting', T('sys.colour.waiting'), T('sys.colour.waitingWhen')],
    ['learning', T('sys.colour.learning'), T('sys.colour.learningWhen')],
    ['thinking_line', T('sys.colour.line'), T('sys.colour.lineWhen')],
];

async function load() {
    let status;

    try {
        status = await fetch('/api/status').then((r) => r.json());
    } catch {
        return;
    }

    // A first run asks nothing on a form: the first meeting is a
    // conversation, and what it needs is learned from it (firstmeeting.go).

    /*
     * Which model answers what, and whether switching between them is free.
     *
     * The failure this shows is otherwise invisible and reads as the program
     * being slow: a switch evicts the other model, the next turn reloads
     * several gigabytes, and nothing says why.
     */
    if (el('models-roles') && status.models) {
        const m = status.models;

        const jobs = [
            [T('sys.role.talk'), m.talk],
            [T('sys.role.work'), m.work],
            [T('sys.role.reason'), m.reason],
        ].filter(([, model]) => model);

        // Built from nodes: a model's name is the server's, not markup.
        const roles = el('models-roles');

        roles.textContent = '';
        jobs.forEach(([job, model], i) => {
            if (i) roles.appendChild(document.createElement('br'));

            const name = document.createElement('span');
            name.className = 'model-job';
            name.textContent = job;
            roles.append(name, ' ' + model);
        });

        const warning = el('models-warning');

        if (warning) {
            warning.hidden = !m.talk || m.talk === m.work || m.both_resident;

            el('models-fix').textContent =
                'sudo mkdir -p /etc/systemd/system/ollama.service.d && '
                + "printf '[Service]\\nEnvironment=\"OLLAMA_MAX_LOADED_MODELS=3\"\\n' "
                + '| sudo tee /etc/systemd/system/ollama.service.d/models.conf && '
                + 'sudo systemctl daemon-reload && sudo systemctl restart ollama';
        }
    }

    /*
     * The form is refilled from the server, but never while it is being filled
     * in by a person.
     *
     * This panel is refreshed every three seconds, and refreshing meant
     * overwriting every field with what the server currently holds. So
     * choosing something from the privacy dropdown and taking more than three
     * seconds to reach the Save button put the old value back underneath the
     * cursor — the setting appeared not to work, and what was actually
     * happening was that it was being un-set faster than it could be saved.
     *
     * Nothing is written back once somebody has touched the form, until they
     * save it. A stale field they are editing is not stale: it is theirs.
     */
    if (el('set-name') && !beingEdited()) {
        el('set-name').value = status.name || '';
        el('set-owner').value = status.owner || '';
        el('set-wake').value = status.wake_word || '';
        el('set-privacy').value = (status.privacy && status.privacy.mode) || 'private';
        // Kept private by the office (2.0.0): shown as the mode in force,
        // not changed here, and not saved back over the person's own
        // setting, which returns when the office no longer says so.
        privateByOffice = status.privacy_by_office === true;
        el('set-privacy').disabled = privateByOffice;
        el('set-privacy').title = privateByOffice ? T('office.private') : '';
        el('set-always').checked = status.always_name !== false;
        el('set-auto-model').checked = status.auto_model !== false;
        el('set-goal-mode').checked = status.goal_mode === true;

        // "22:00-07:00", or both empty for none.
        const [from, to] = (status.quiet_hours || '').split('-');
        el('set-quiet-from').value = from || '';
        el('set-quiet-to').value = to || '';

        // Defaults to on: an assistant you can talk to should answer out loud
        // unless somebody has said otherwise.
        el('set-always-listen').checked = status.always_listen !== false;
        el('set-always-speak').checked = status.always_speak !== false;
    }

    renderColours();

    /*
     * And the page repaints without a reload.
     *
     * The palette is read into CSS variables at load; changing a colour and
     * seeing nothing move until a restart is the kind of thing that makes
     * somebody change it twice more, wondering whether it worked.
     */
    if (window.brainRepaintStatuses) window.brainRepaintStatuses();
}

async function renderColours() {
    const host = el('colour-rows');

    if (!host) return;

    let look;

    try {
        look = await fetch('/api/appearance').then((r) => r.json());
    } catch {
        return;
    }

    host.innerHTML = '';

    for (const [key, name, when] of colourParts()) {
        const row = document.createElement('div');

        row.className = 'row';

        const swatch = document.createElement('span');
        swatch.className = 'row-icon colour-swatch';
        swatch.style.background = look[key];
        swatch.style.borderColor = look[key];

        const text = document.createElement('span');
        text.className = 'row-text';

        const title = document.createElement('span');
        title.className = 'row-name';
        title.textContent = name;

        const note = document.createElement('span');
        note.className = 'row-state';
        note.textContent = `${when} · ${look[key]}`;

        text.append(title, note);

        const pick = document.createElement('input');
        pick.type = 'color';
        pick.className = 'colour-pick';
        pick.value = look[key];
        pick.onchange = () => setColour(key, pick.value);

        row.append(swatch, text, pick);
        host.append(row);
    }
}

// The part names the brain understands, so the panel and the spoken instruction
// reach the same setting rather than two that drift apart.
const SPOKEN_PART = {
    idle: 'idle',
    listening: 'listening',
    hearing: 'hearing',
    thinking_core: 'core',
    tool: 'tool',
    speaking: 'speaking',
    waiting: 'waiting',
    learning: 'learning',
    thinking_line: 'thinking line',
};

async function setColour(key, value) {
    try {
        await fetch('/api/appearance', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ part: SPOKEN_PART[key], colour: value }),
        });
    } catch {
        /* The swatch simply does not move. */
    }

    renderColours();
}

/*
 * beingEdited reports that the settings form is somebody's to change.
 *
 * True while any of its fields has focus, and true from the first keystroke or
 * choice until it is saved — because a change made and then clicked away from
 * is still a change waiting to be saved, and putting the old value back under
 * it would be the same fault a moment later.
 */
let touched = false;

function beingEdited() {
    const form = el('settings-form');

    if (!form) return false;

    return touched || form.contains(document.activeElement);
}

const settingsForm = el('settings-form');

if (settingsForm) {
    for (const event of ['input', 'change']) {
        settingsForm.addEventListener(event, () => { touched = true; });
    }
}

async function save(values, note) {
    try {
        const res = await fetch('/api/settings', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(values),
        });
        const saved = await res.json();

        // Goal mode, privacy opened and the quiet hours are the window's own
        // (ADR 0009): said in the page's language when this is not it.
        if (window.pnDesk && window.pnDesk.refused(res.status, saved)) {
            if (note) note.textContent = window.pnDesk.refusedSaying(res.status, saved) || T('desk.notHere');

            return false;
        }

        if (saved.error) {
            if (note) note.textContent = saved.error;

            return false;
        }

        if (note) note.textContent = T('sys.saved');

        // Saved, so the server's answer is the truth again and the form may be
        // refilled from it.
        touched = false;

        // The Settings screen above shows some of the same settings.
        window.dispatchEvent(new CustomEvent('pn-settings-saved'));

        return true;
    } catch {
        if (note) note.textContent = T('sys.notSaved');

        return false;
    }
}

const form = el('settings-form');

if (form) {
    form.addEventListener('submit', async (e) => {
        e.preventDefault();

        // Both times or neither, and two different ones: said here, in the
        // page's language, rather than half saved.
        const from = el('set-quiet-from').value;
        const to = el('set-quiet-to').value;

        if (!!from !== !!to) {
            el('set-note').textContent = T('sys.quietBoth');

            return;
        }

        if (from && from === to) {
            el('set-note').textContent = T('sys.quietSame');

            return;
        }

        await save({
            quiet_hours: from ? from + '-' + to : '',
            name: el('set-name').value,
            owner: el('set-owner').value,
            wake_word: el('set-wake').value,
            privacy: privateByOffice ? undefined : el('set-privacy').value,
            always_name: el('set-always').checked,
            auto_model: el('set-auto-model').checked,
            goal_mode: el('set-goal-mode').checked,
            always_listen: el('set-always-listen').checked,
            always_speak: el('set-always-speak').checked,
        }, el('set-note'));
    });
}



/*
 * What the microphone made of the room, and what became of it.
 *
 * This panel exists because of a specific afternoon: the brain stopped
 * answering to its name and there was no way, from inside the program, to find
 * out why. Four different faults look identical from a chair — the room never
 * crossed the threshold, it crossed and no words came back, words came back
 * without the name in them, or the name was there under a spelling nobody
 * expected. The transcript and three numbers tell them apart immediately.
 *
 * It was the fourth: a microphone that writes "PN Brain" down as "Piembring".
 * Which is why each line offers to add what it heard to the list of names —
 * the fix for that is a word, and it should not require knowing where the
 * settings file lives.
 */
/*
 * Opening setup from a brain that is already running.
 *
 * The wizard used to appear only when the machine was missing something, so
 * every choice it asks about — the drive, the model, the keys — could be made
 * once and never again without a terminal. The promise is that everything
 * works from inside the program, and "everything" has to include changing your
 * mind.
 */
function wireSetup() {
    const open = el('setup-open');
    const note = el('setup-note');

    if (!open) return;

    open.onclick = async () => {
        open.disabled = true;

        if (note) note.textContent = T('sys.setupOpening');

        try {
            await api.post('/api/setup', {});

            if (note) note.textContent = T('sys.setupOpened');
        } catch (err) {
            // Named, not swallowed: a button that does nothing and says nothing
            // is indistinguishable from a broken program.
            if (note) note.textContent = T('sys.setupFailed', { why: err.message });
        }

        open.disabled = false;
    };
}

wireSetup();

/*
 * Being in the applications menu.
 *
 * A single file that runs when double-clicked is the right shape for this
 * program and the wrong shape for launching it a second time: nobody goes
 * looking for the file again, they press the Ubuntu key and type a few
 * letters. Offered here rather than only as a command, because the promise is
 * that everything works from inside the program.
 */
async function loadMenu() {
    const note = el('menu-note');
    const add = el('menu-add');
    const remove = el('menu-remove');

    if (!note || !add || !remove) return;

    let status;

    try {
        status = await api.get('/api/desktop');
    } catch {
        return;
    }

    if (status.packaged) {
        // Installed with the package: it is in the menu already, and that
        // entry belongs to apt rather than to this program.
        note.textContent = T('sys.menuPackaged', { entry: status.entry });
    } else {
        note.textContent = status.installed
            ? T('sys.menuIn', { entry: status.entry })
            : T('sys.menuOut');
    }

    add.hidden = status.installed;
    remove.hidden = !status.installed || status.packaged;
}

function wireMenu() {
    const press = async (button, body, working) => {
        if (!button) return;

        button.addEventListener('click', async () => {
            const was = button.textContent;

            button.disabled = true;
            button.textContent = working();

            try {
                await api.post('/api/desktop', body);
                await loadMenu();
            } catch (err) {
                el('menu-note').textContent = String(err.message || err);
            } finally {
                button.disabled = false;
                button.textContent = was;
            }
        });
    };

    press(el('menu-add'), {}, () => T('sys.adding'));
    press(el('menu-remove'), { remove: true }, () => T('sys.removing'));
}

wireMenu();

// A woman's voice or a man's, which is the question people actually have.
document.querySelectorAll('.voice-choice [data-sex]').forEach((button) => {
    button.addEventListener('click', async () => {
        const note = el('set-note');

        button.disabled = true;

        try {
            const chosen = await api.post('/api/voice/sex', { sex: button.dataset.sex });

            if (note) note.textContent = T('sys.voiceNow', { voice: chosen.voice });
        } catch (err) {
            if (note) note.textContent = String(err.message || err);
        } finally {
            button.disabled = false;
        }
    });
});

/*
 * The mailbox.
 *
 * The password field is never filled in from the server, and a blank one means
 * "keep what is saved" rather than "clear it". A page that echoed the password
 * back would put it in the page source, in the accessibility tree, and in any
 * screenshot of this window.
 */
async function loadMail() {
    if (!el('mail-user')) return;

    let status;

    try {
        status = await api.get('/api/mail');
    } catch {
        return;
    }

    el('mail-user').value = status.user || '';
    el('mail-host').value = status.host || '';
    el('mail-smtp').value = status.smtp || '';
    // Said by the script from here on, so the page's own placeholder does
    // not put the static one back when the language changes.
    delete el('mail-password').dataset.i18nPlaceholder;
    el('mail-password').placeholder = status.has_password
        ? T('sys.mailKeep')
        : T('sys.mailPassHint');

    el('mail-note').textContent = status.configured
        ? T('sys.mailReady')
        : T('sys.mailNotSet');
}

const mailForm = el('mail-form');

if (mailForm) {
    mailForm.addEventListener('submit', async (e) => {
        e.preventDefault();

        const note = el('mail-note');

        note.textContent = T('sys.saving');

        try {
            await api.post('/api/mail', {
                user: el('mail-user').value.trim(),
                password: el('mail-password').value,
                host: el('mail-host').value.trim(),
                smtp: el('mail-smtp').value.trim(),
            });

            el('mail-password').value = '';
            await loadMail();
        } catch (err) {
            note.textContent = String(err.message || err);
        }
    });
}

// Why a turn was or was not acted on, in the page's language.
function heardWhy(turn) {
    const key = turn.why_key || '';

    if (key.startsWith('onlyme.') && window.pnOnlyMe) {
        return window.pnOnlyMe.refused({ refused: turn.why, refused_key: key, refused_vars: turn.why_vars });
    }

    if (key) {
        const said = T(key, turn.why_vars);

        if (said !== key) return said;
    }

    return turn.why || '';
}

async function loadHeard() {
    const rows = el('heard-rows');

    if (!rows) return;

    let data;

    try {
        data = await api.get('/api/heard');
    } catch {
        return;
    }

    rows.innerHTML = '';

    const note = el('heard-note');

    if (!data.turns || !data.turns.length) {
        if (note) {
            note.textContent = data.wake_word
                ? T('sys.heardNothingFor', { name: data.wake_word })
                : T('sys.heardNothing');
        }

        return;
    }

    if (note) {
        note.textContent = T('sys.answersTo', { names: (data.names || []).join(', ') || T('sys.anything') });
    }

    for (const turn of data.turns) {
        const row = document.createElement('div');
        row.className = `row heard-row${turn.addressed ? ' is-addressed' : ''}`;

        const when = new Date(turn.at).toLocaleTimeString(bg() ? 'bg-BG' : 'en-GB');
        const said = (turn.text || '').trim();

        const what = document.createElement('div');
        what.className = 'heard-what';
        what.textContent = said ? (bg() ? `\u201e${said}\u201c` : `\u201c${said}\u201d`) : T('sys.noWords');

        const why = document.createElement('div');
        why.className = 'heard-why';
        why.textContent = `${when} \u00b7 ${heardWhy(turn)} \u00b7 `
            + T('sys.heardLevels', { peak: turn.peak_rms, room: turn.noise_floor, need: turn.threshold });

        const text = document.createElement('div');
        text.appendChild(what);
        text.appendChild(why);
        row.appendChild(text);

        /*
         * One word is the whole fix, when the fix is a mishearing.
         *
         * Offered only for a line that has words in it and was not acted on:
         * adding a name it already answers to would do nothing, and adding
         * silence would break it.
         */
        if (said && !turn.addressed) {
            const first = said.split(/[\s,.!?]+/)[0];

            if (first) {
                const add = document.createElement('button');
                add.type = 'button';
                add.className = 'model-action';
                add.textContent = T('sys.alsoAnswer', { word: first });
                add.addEventListener('click', async () => {
                    add.disabled = true;

                    const now = el('set-wake').value.trim();

                    try {
                        await api.post('/api/settings', {
                            wake_word: now ? `${now}, ${first}` : first,
                        });
                        await load();
                        await loadHeard();
                    } catch (err) {
                        add.disabled = false;
                        add.textContent = String(err.message || err);
                    }
                });
                row.appendChild(add);
            }
        }

        rows.appendChild(row);
    }
}

/*
 * These cards are under "Details: more settings" on the Settings screen
 * since interface 2.0 step 9 (they were on System): read when the details
 * are opened, and again while they stay open.
 */
function olderShown() {
    const more = document.getElementById('prefs-more');
    const view = more && more.closest('.view');

    return Boolean(more && !more.hidden && view && !view.hidden);
}

function loadOlder() {
    load();
    loadHeard();
    loadMenu();
    loadMail();
    loadEnvironment();
}

window.addEventListener('pn-prefs-more', loadOlder);

/*
 * A setting changed on the Settings screen above (privacy, the wake word):
 * the form here holds the same ones and sends all of them with every Save,
 * so it is refilled, also when somebody had begun to change it. Otherwise
 * a Save later would put back what the form showed before, private mode
 * switched on above among it (review of step 9).
 */
window.addEventListener('pn-prefs-changed', () => {
    touched = false;
    load();
});

document.querySelector('.nav-item[data-view="models"]')?.addEventListener('click', () => {
    if (olderShown()) loadOlder();
});

/*
 * Refreshed while the panel is open.
 *
 * All of it, not only what the microphone heard. A window left open across a
 * restart kept showing what was true when the page loaded — which is how the
 * models card came to read "—" long after the brain had chosen three of them.
 * A panel that is wrong and still is a worse failure than one that is empty,
 * because there is nothing about it that looks stale.
 */
setInterval(() => {
    if (!olderShown()) return;

    loadHeard();
    load();
    loadMenu();
}, 3000);

// The machine changes on the timescale of installing something, not of a
// panel refresh: read from what is kept, every half minute.
setInterval(() => {
    if (!olderShown()) return;

    loadEnvironment();
}, 30000);

/*
 * What is on this machine, and the one list that takes something away.
 *
 * The same reading the assistant is given when it answers, so the page and
 * the model cannot disagree about whether Godot is installed. Everything
 * found is available; a switch here adds it to a short list of exceptions,
 * which is empty on every brain until somebody writes in it.
 */
const environmentStates = () => ({
    available: T('sys.env.state.available'),
    needs_configuration: T('sys.env.state.configuration'),
    needs_sign_in: T('sys.env.state.signIn'),
    needs_licence: T('sys.env.state.licence'),
    not_installed: T('sys.env.state.notInstalled'),
    blocked: T('sys.env.state.blocked'),
    no_capacity: T('sys.env.state.noCapacity'),
    unknown: T('sys.env.state.unknown'),
});

const environmentKinds = () => ({
    runtime: T('sys.env.kind.runtime'),
    tool: T('sys.env.kind.tool'),
    engine: T('sys.env.kind.engine'),
    editor: T('sys.env.kind.editor'),
    coder: T('sys.env.kind.coder'),
    model: T('sys.env.kind.model'),
    integration: T('sys.env.kind.integration'),
    service: T('sys.env.kind.service'),
    ability: T('sys.env.kind.ability'),
    browser: T('sys.env.kind.browser'),
});

// A key the server sent, said in the page's language, or the English it
// sent beside it when this page has no words for it.
function envSaid(key, vars, english) {
    if (!key) return english || '';

    const said = T(key, vars);

    return said === key ? (english || '') : said;
}

async function loadEnvironment(again) {
    const holder = el('environment-list');

    if (!holder) return;

    let state;

    try {
        state = await api.get('/api/environment' + (again ? '?again=1' : ''));
    } catch {
        return;
    }

    const things = state.things || [];

    if (things.length === 0) {
        holder.textContent = T('sys.env.stillLooking');

        return;
    }

    holder.textContent = '';

    /*
     * A way to ask again, for the minute after installing something.
     *
     * The list is a reading kept for ten minutes, because taking it costs a
     * second of the machine and the panel is opened often. Somebody who has
     * just installed Godot should not have to wait out the ten.
     */
    const lookAgain = document.createElement('button');
    lookAgain.type = 'button';
    lookAgain.classList.add('model-action', 'environment-again');
    lookAgain.textContent = T('mcare.look');

    lookAgain.addEventListener('click', async () => {
        lookAgain.disabled = true;
        lookAgain.textContent = T('sys.looking');

        try {
            await loadEnvironment(true);
        } finally {
            lookAgain.disabled = false;
        }
    });

    holder.appendChild(lookAgain);

    // Grouped by kind, in the order the brain reports them, so this page and
    // the sentence the model is given put things in the same order.
    let kind = null;

    for (const thing of things) {
        if (thing.kind !== kind) {
            kind = thing.kind;

            const heading = document.createElement('div');
            heading.className = 'environment-kind';
            heading.textContent = environmentKinds()[kind] || kind.replace(/_/g, ' ');
            holder.appendChild(heading);
        }

        const row = document.createElement('div');
        row.className = 'environment-row' + (thing.off ? ' is-off' : '');

        const name = document.createElement('span');
        name.className = 'environment-name';
        name.textContent = envSaid(thing.title_key, thing.vars, thing.title)
            + (thing.version ? ' ' + thing.version : '');
        row.appendChild(name);

        const said = document.createElement('span');
        said.className = 'environment-state';
        said.textContent = thing.off
            ? T('sys.env.off')
            : (environmentStates()[thing.state] || thing.state);
        row.appendChild(said);

        // Always the same four columns, even when there is nothing to say
        // here: an empty cell keeps the button where the eye expects it.
        const needs = document.createElement('span');
        needs.className = 'environment-needs';
        needs.textContent = thing.state === 'available'
            ? ''
            : (envSaid(thing.needs_key, thing.vars, thing.needs) || envSaid(thing.why_key, thing.vars, thing.why));
        row.appendChild(needs);

        const button = document.createElement('button');
        button.type = 'button';
        button.className = 'model-action environment-switch';
        button.textContent = thing.off ? T('sys.env.useAgain') : T('sys.env.doNotUse');

        button.addEventListener('click', async () => {
            button.disabled = true;

            try {
                await api.post('/api/environment/off', { id: thing.id, off: !thing.off });
                await loadEnvironment();
            } catch (err) {
                said.textContent = String(err.message || err);
            } finally {
                button.disabled = false;
            }
        });

        row.appendChild(button);
        holder.appendChild(row);
    }
}

load();
loadHeard();
loadMenu();
loadMail();
loadEnvironment();

// Everything this draws, drawn again in the language just chosen.
window.addEventListener('pn-language', () => {
    load();
    loadHeard();
    loadMenu();
    loadMail();
    loadEnvironment();
});

})();
