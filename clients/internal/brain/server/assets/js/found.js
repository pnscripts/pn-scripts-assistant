/*
 * Where things are.
 *
 * The program follows a brain or a skills folder that was moved, puts back
 * the record of where the brain is when something broke it, and keeps what
 * is said on this computer while the brain cannot be written. Each of these
 * is said in one line, once, never while an answer is being written into
 * the middle of the screen: the line sits at the top, like the drive's.
 */
(function () {

const FOUND_INTERVAL = 15000;

const el = (id) => document.getElementById(id);
const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);

let last = null;

// What each line says, by what happened.
const SAYS = {
    moved: 'sys.found.moved',
    gone: 'sys.found.gone',
    note: 'sys.found.note',
    skills: 'sys.found.skills',
    journal: 'sys.found.journal',
    ask: 'sys.found.ask',
    left: 'sys.found.left',
};

function draw() {
    const banner = el('found');
    const note = el('found-note');
    const undo = el('found-undo');

    if (!banner || !note) return;

    const notices = (last && last.notices) || [];

    if (!notices.length) {
        if (!note.dataset.undone) banner.hidden = true;

        return;
    }

    // The newest says what is true now; older ones are in the record.
    const n = notices[notices.length - 1];

    if (!SAYS[n.what]) return;

    note.textContent = T(SAYS[n.what], { was: n.was || '', now: n.now || '' });
    note.title = [n.was, n.now].filter(Boolean).join('\n');
    undo.hidden = !n.undo;
    banner.hidden = false;
}

async function look() {
    try {
        last = await fetch('/api/found').then((r) => r.json());
    } catch {
        return;
    }

    draw();
}

async function post(where) {
    const res = await fetch(where, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });

    if (!res.ok && window.pnDesk) window.pnDesk.refused(res.status, await res.text());

    return res.ok;
}

function wire() {
    const ok = el('found-ok');
    const undo = el('found-undo');

    if (ok) {
        ok.onclick = async () => {
            await post('/api/found/seen').catch(() => {});
            el('found-note').dataset.undone = '';
            el('found').hidden = true;
        };
    }

    if (undo) {
        undo.onclick = async () => {
            undo.disabled = true;

            if (await post('/api/found/undo').catch(() => false)) {
                const note = el('found-note');

                note.textContent = T('sys.found.undone');
                note.dataset.undone = '1';
                undo.hidden = true;
            } else {
                // Nothing to put back (it was put back already): no button
                // that does nothing.
                undo.hidden = true;
            }

            undo.disabled = false;
        };
    }
}

wire();
look();
setInterval(look, FOUND_INTERVAL);
window.addEventListener('pn-language', draw);

})();
