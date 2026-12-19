/*
 * The phone companion: what the page of a paired phone has that a page in
 * a browser tab does not (companion.go).
 *
 *   - the page kept as an app: the worker (sw.js) is asked for, and the
 *     block "As an app" in the menu says what is left to do: the computer
 *     vouches for itself first (Settings at the computer), the phone is
 *     told to trust it (three steps, once), then the button that installs;
 *   - the phone's microphone: what is said is recorded here, turned into
 *     text on the computer and put in the box. The person sends it;
 *   - the phone's camera and files: what is chosen is kept on the computer
 *     and attached from there;
 *   - notices: while the page is not looked at, it asks the computer now
 *     and then whether something waits for a yes or an answer came, and
 *     says so with the phone's own notice. Nothing is pushed through
 *     anybody's server, so a phone that has stopped the app shows none.
 *
 * In the assistant's own window none of this is shown; there the only
 * piece is the row "The phone as an app" of the Settings screen.
 *
 * The parts that only reckon (the recording made into a file, which
 * notices to show) are plain functions on window.pnCompanion, so a test
 * runs them without a phone (companion_page_test.go).
 */
(function () {
    'use strict';

    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const lang = () => (window.pnLang ? window.pnLang() : 'en');

    /* ---------- reckoning ---------- */

    // What the recogniser on the computer is given: one channel, 16 kHz.
    const RATE = 16000;

    /*
     * Many pieces of sound at the microphone's own rate, as one piece at
     * 16 kHz. Each sample out is the mean of the samples in it stands for,
     * which is enough filtering for speech and needs no library.
     */
    function resample(pieces, from) {
        let length = 0;

        for (const piece of pieces) length += piece.length;

        const all = new Float32Array(length);
        let at = 0;

        for (const piece of pieces) {
            all.set(piece, at);
            at += piece.length;
        }

        if (!(from > 0) || from === RATE) return all;

        const step = from / RATE;
        const out = new Float32Array(Math.floor(length / step));

        for (let i = 0; i < out.length; i++) {
            const begin = Math.floor(i * step);
            const end = Math.min(length, Math.max(begin + 1, Math.floor((i + 1) * step)));
            let sum = 0;

            for (let j = begin; j < end; j++) sum += all[j];

            out[i] = sum / (end - begin);
        }

        return out;
    }

    // Samples between -1 and 1 as a WAV file: 16 bits, one channel.
    function wav(samples, rate) {
        const buffer = new ArrayBuffer(44 + samples.length * 2);
        const view = new DataView(buffer);
        const word = (offset, text) => { for (let i = 0; i < text.length; i++) view.setUint8(offset + i, text.charCodeAt(i)); };

        word(0, 'RIFF');
        view.setUint32(4, 36 + samples.length * 2, true);
        word(8, 'WAVE');
        word(12, 'fmt ');
        view.setUint32(16, 16, true);
        view.setUint16(20, 1, true); // PCM
        view.setUint16(22, 1, true); // one channel
        view.setUint32(24, rate, true);
        view.setUint32(28, rate * 2, true);
        view.setUint16(32, 2, true);
        view.setUint16(34, 16, true);
        word(36, 'data');
        view.setUint32(40, samples.length * 2, true);

        for (let i = 0; i < samples.length; i++) {
            const s = Math.max(-1, Math.min(1, samples[i]));

            view.setInt16(44 + i * 2, s < 0 ? Math.round(s * 0x8000) : Math.round(s * 0x7FFF), true);
        }

        return buffer;
    }

    /*
     * The notices to show for what the computer said, given what was
     * already told: one for each thing that waits and was not told, and
     * one when a newer answer came. The first look only notes what is
     * there: nothing is news about the moment before the page was left.
     */
    function notices(news, told, language) {
        const out = [];
        const waiting = Array.isArray(news && news.waiting) ? news.waiting : [];
        const first = !told.started;

        for (const card of waiting) {
            if (told.waiting[card.id]) continue;

            told.waiting[card.id] = true;

            if (first) continue;

            out.push({
                tag: 'waiting-' + card.id,
                title: T('app.n.waitTitle'),
                body: String((language === 'bg' && card.summary_bg) || card.summary || '').slice(0, 200),
            });
        }

        const answer = Number(news && news.answer) || 0;

        if (!first && answer > told.answer) {
            out.push({ tag: 'answer', title: T('app.n.answerTitle'), body: T('app.n.answerBody') });
        }

        if (answer > told.answer) told.answer = answer;

        told.started = true;

        return out;
    }

    window.pnCompanion = { resample, wav, notices, RATE };

    if (typeof document === 'undefined' || !el('composer')) return;

    /* ---------- who this page is ---------- */

    let hello = null; // GET /api/phone
    let onDevice = false;

    function say(id, text, tone) {
        const node = el(id);

        if (!node) return;

        node.textContent = text || '';
        node.hidden = !text;
        node.classList.toggle('is-ok', tone === 'ok');
        node.classList.toggle('is-bad', tone === 'bad');
    }

    async function json(path, init) {
        const res = await fetch(path, { headers: { Accept: 'application/json' }, ...init });
        let body = null;

        try { body = await res.json(); } catch { body = null; }

        return { ok: res.ok, status: res.status, body: body || {} };
    }

    /* ---------- the computer's side: the row in Settings ---------- */

    function drawPrefs() {
        const row = el('prefs-app-row');

        if (!row) return;

        // The window's own decision: a device reads its part in the menu.
        row.hidden = !hello || !hello.here;

        if (row.hidden) return;

        const ready = Boolean(hello.app && hello.app.ready);

        // There, and its key cannot be read: said, and started over only
        // when the person presses the button that says so.
        const unreadable = !ready && Boolean(hello.app && hello.app.unreadable);

        el('prefs-app-go').hidden = ready;
        // The words are named on the nodes too: the page says every
        // named string again whenever its language is set (i18n.js), and
        // would put the first words back over these.
        const words = (node, key) => {
            node.dataset.i18n = key;
            node.textContent = T(key);
        };

        words(el('prefs-app-go'), unreadable ? 'app.prefsAgain' : 'app.prefsGo');
        words(el('prefs-app-sub'), ready ? 'app.prefsReady' : unreadable ? 'app.prefsUnreadable' : 'app.prefsSub');

        const print = el('prefs-app-print');

        print.hidden = !ready;
        print.textContent = ready ? T('app.prefsPrint', { print: hello.app.fingerprint }) : '';
    }

    el('prefs-app-go')?.addEventListener('click', async () => {
        const button = el('prefs-app-go');

        button.disabled = true;

        try {
            // Starting over is asked for only by the button that says it.
            const again = Boolean(hello.app && hello.app.unreadable);
            const res = await json('/api/pair/app', again
                ? { method: 'POST', headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, body: JSON.stringify({ again: true }) }
                : { method: 'POST' });

            if (!res.ok) {
                if (window.pnDesk && window.pnDesk.refused && window.pnDesk.refused(res.status, res.body)) {
                    say('prefs-phone-said', T('desk.notHere'), 'bad');
                } else if (res.body.why === 'unreadable') {
                    // It became unreadable since the page was told: shown, not replaced.
                    hello.app = { ...(hello.app || {}), ready: false, unreadable: true };
                    say('prefs-phone-said', '');
                    drawPrefs();
                } else {
                    say('prefs-phone-said', T('app.prefsFailed'), 'bad');
                }

                return;
            }

            hello.app = res.body;
            say('prefs-phone-said', '');
            drawPrefs();
        } catch {
            say('prefs-phone-said', T('app.prefsFailed'), 'bad');
        } finally {
            button.disabled = false;
        }
    });

    /* ---------- as an app ---------- */

    let worker = null; // the registration of sw.js, when the phone trusts the computer
    let trusted = null; // null: not known yet
    let offer = null; // the browser's own offer to install

    const standalone = () => Boolean(
        (window.matchMedia && window.matchMedia('(display-mode: standalone)').matches) || window.navigator.standalone,
    );

    const NOTICES = 'pn-notices';

    function noticesWanted() {
        try { return window.localStorage.getItem(NOTICES) === 'on'; } catch { return false; }
    }

    function noticesOn() {
        return Boolean(worker && 'Notification' in window && Notification.permission === 'granted' && noticesWanted());
    }

    function drawApp() {
        const box = el('menu-app');

        if (!box) return;

        box.hidden = !onDevice || trusted === null;

        if (box.hidden) return;

        const ready = Boolean(hello.app && hello.app.ready);
        const steps = !trusted && ready;

        el('menu-app-steps').hidden = !steps;
        el('menu-app-cert').hidden = !steps;

        const print = el('menu-app-print');

        print.hidden = !steps;
        // Not the fingerprint itself: this page came over a connection the
        // phone does not trust yet, so what it shows proves nothing. The
        // person compares what the phone's own settings show with the
        // computer's window.
        print.textContent = steps ? T('app.print') : '';

        const install = el('menu-app-install');
        const state = el('menu-app-state');

        install.hidden = true;

        if (!trusted) {
            state.textContent = T(ready ? 'app.needTrust' : 'app.needComputer');
        } else if (standalone()) {
            state.textContent = T('app.installed');
        } else if (offer) {
            state.textContent = T('app.canInstall');
            install.hidden = false;
        } else {
            state.textContent = T('app.addHome');
        }

        const notes = el('menu-app-notices');
        const notify = el('menu-app-notify');
        const can = Boolean(trusted && 'Notification' in window);

        notes.hidden = !can;
        notify.hidden = !can || Notification.permission === 'denied';

        if (!can) return;

        if (Notification.permission === 'denied') {
            notes.textContent = T('app.noticesBlocked');
        } else if (noticesOn()) {
            notes.textContent = T('app.noticesOn');
            notify.textContent = T('app.notifyOff');
        } else {
            notes.textContent = T('app.noticesOff');
            notify.textContent = T('app.notifyOn');
        }
    }

    window.addEventListener('beforeinstallprompt', (event) => {
        // Kept for the button: the browser's own strip would come at a
        // moment of its choosing.
        event.preventDefault();
        offer = event;
        drawApp();
    });

    window.addEventListener('appinstalled', () => {
        offer = null;
        drawApp();
    });

    el('menu-app-install')?.addEventListener('click', async () => {
        if (!offer) return;

        const asked = offer;

        offer = null;
        asked.prompt();

        try {
            const choice = await asked.userChoice;

            say('menu-app-said', choice && choice.outcome === 'accepted' ? '' : T('app.installNo'));
        } catch {
            say('menu-app-said', T('app.installNo'));
        }

        drawApp();
    });

    el('menu-app-notify')?.addEventListener('click', async () => {
        if (noticesOn()) {
            try { window.localStorage.setItem(NOTICES, 'off'); } catch { /* stays as it was */ }

            watch();
            drawApp();

            return;
        }

        let allowed = Notification.permission;

        if (allowed === 'default') {
            try { allowed = await Notification.requestPermission(); } catch { allowed = 'denied'; }
        }

        if (allowed === 'granted') {
            try { window.localStorage.setItem(NOTICES, 'on'); } catch { /* not kept: off again next time */ }
        }

        watch();
        drawApp();
    });

    async function becomeAnApp() {
        if (!('serviceWorker' in navigator)) {
            trusted = false;
            drawApp();

            return;
        }

        try {
            // A browser refuses this for a certificate it was only told to
            // go on past, which is how the page knows whether it is trusted.
            worker = await navigator.serviceWorker.register('/sw.js', { scope: '/' });
            trusted = true;
        } catch {
            worker = null;
            trusted = false;
        }

        drawApp();
        watch();
    }

    /* ---------- notices ---------- */

    const told = { started: false, waiting: {}, answer: 0 };
    const LOOK_EVERY = 30000;
    let ticker = null;

    async function look() {
        if (!noticesOn()) return;

        // Looked at: the page itself shows what there is. What is there
        // now is noted, so that leaving the page is not news.
        const seen = !document.hidden;

        try {
            const res = await json('/api/phone/news');

            if (!res.ok) return;

            const show = notices(res.body, told, lang());

            if (seen) return;

            for (const notice of show) {
                worker.showNotification(notice.title, {
                    body: notice.body, tag: notice.tag, icon: '/icons/app-192.png', badge: '/icons/app-192.png',
                });
            }
        } catch {
            // Out of reach: nothing to say, and the next look tries again.
        }
    }

    /*
     * The page's own timers rest while it is not looked at (pace.js),
     * which is exactly when a notice is wanted. So the looks are timed by
     * a worker of their own, started only on a phone with notices on.
     */
    function watch() {
        const wanted = onDevice && noticesOn();

        if (wanted && !ticker && typeof Worker !== 'undefined') {
            try {
                ticker = new Worker('/js/companion-tick.js');
                ticker.onmessage = look;
                ticker.postMessage(LOOK_EVERY);
                look();
            } catch {
                ticker = null;
            }
        }

        if (!wanted && ticker) {
            ticker.terminate();
            ticker = null;
        }
    }

    document.addEventListener('visibilitychange', () => { if (ticker) look(); });

    /* ---------- the phone's camera and files ---------- */

    function wireFiles() {
        const attach = el('attach');
        const picker = el('phone-file');

        if (!attach || !picker) return;

        attach.setAttribute('aria-label', T('app.photo'));
        attach.setAttribute('data-i18n-label', 'app.photo');
        attach.removeAttribute('aria-expanded');
        attach.removeAttribute('aria-controls');

        // Before the row that asks for a path on the computer (shell.js):
        // a path there is not something a phone can name.
        attach.addEventListener('click', (event) => {
            event.stopImmediatePropagation();
            event.preventDefault();
            picker.click();
        }, true);

        picker.addEventListener('change', async () => {
            const file = picker.files && picker.files[0];

            picker.value = '';

            if (!file) return;

            const most = (hello.file && hello.file.most_mb) || 25;

            if (file.size > most * 1024 * 1024) {
                say('phone-said', T('app.fileLarge', { mb: most }), 'bad');

                return;
            }

            say('phone-said', T('app.fileSending', { name: file.name }));

            const form = new FormData();

            form.append('file', file, file.name);

            try {
                const res = await json('/api/phone/file', { method: 'POST', body: form });

                if (!res.ok) {
                    const why = res.body.why;

                    say('phone-said', why === 'large' ? T('app.fileLarge', { mb: most })
                        : why === 'kind' ? T('app.fileKind') : why === 'full' ? T('app.fileFull') : T('app.fileFailed'), 'bad');

                    return;
                }

                if (window.pnShell && window.pnShell.attach) window.pnShell.attach(res.body.path);

                say('phone-said', T('app.fileKept', { name: res.body.name }), 'ok');
                el('input')?.focus();
            } catch {
                say('phone-said', T('app.fileFailed'), 'bad');
            }
        });
    }

    /* ---------- the phone's microphone ---------- */

    let recording = null; // { stream, context, node, source, pieces, rate, began, timer, clock }
    let writing = false;

    function drawTalk() {
        const button = el('phone-talk');

        if (!button) return;

        button.hidden = !onDevice;
        button.setAttribute('aria-pressed', String(Boolean(recording)));
        button.setAttribute('aria-label', T(recording ? 'app.talkStop' : 'app.talk'));
        button.classList.toggle('is-on', Boolean(recording));
        button.disabled = writing;

        const time = el('phone-talk-time');

        time.hidden = !recording;
        time.textContent = recording ? String(Math.floor((Date.now() - recording.began) / 1000)) : '';
    }

    function endRecording() {
        const done = recording;

        recording = null;

        if (!done) return null;

        window.clearTimeout(done.timer);
        window.clearInterval(done.clock);

        try { done.node.disconnect(); } catch { /* already gone */ }
        try { done.source.disconnect(); } catch { /* already gone */ }

        for (const track of done.stream.getTracks()) track.stop();

        if (done.context.close) done.context.close().catch(() => {});

        return done;
    }

    async function startTalking() {
        if (hello.speech && !hello.speech.ready) {
            say('phone-said', T('app.talkNoRecogniser'), 'bad');

            return;
        }

        const media = navigator.mediaDevices;
        const Context = window.AudioContext || window.webkitAudioContext;

        if (!media || !media.getUserMedia || !Context) {
            say('phone-said', T('app.talkNoSecure'), 'bad');

            return;
        }

        let stream = null;

        try {
            stream = await media.getUserMedia({ audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true } });
        } catch {
            say('phone-said', T('app.talkNoMic'), 'bad');

            return;
        }

        const context = new Context();
        const source = context.createMediaStreamSource(stream);
        const node = context.createScriptProcessor(4096, 1, 1);
        const pieces = [];

        node.onaudioprocess = (event) => { pieces.push(new Float32Array(event.inputBuffer.getChannelData(0))); };
        source.connect(node);
        // A processor runs only while it leads somewhere; what it hands on
        // is silence, so nothing is played.
        node.connect(context.destination);

        const most = ((hello.speech && hello.speech.seconds) || 60) * 1000;

        recording = {
            stream, context, source, node, pieces, rate: context.sampleRate, began: Date.now(),
            timer: window.setTimeout(() => stopTalking(true), most),
            clock: window.setInterval(drawTalk, 1000),
        };

        say('phone-said', T('app.talking'));
        drawTalk();
    }

    async function stopTalking(byItself) {
        const done = endRecording();

        if (!done) return;

        writing = true;
        drawTalk();
        say('phone-said', T('app.talkWorking'));

        try {
            const file = wav(resample(done.pieces, done.rate), RATE);
            const res = await json('/api/phone/heard', {
                method: 'POST', headers: { Accept: 'application/json', 'Content-Type': 'audio/wav' }, body: file,
            });

            if (!res.ok) {
                const why = res.body.why;

                say('phone-said', why === 'recogniser' ? T('app.talkNoRecogniser')
                    : why === 'busy' ? T('app.talkBusy') : T('app.talkFailed'), 'bad');

                return;
            }

            const text = String(res.body.text || '').trim();

            if (!text) {
                say('phone-said', T('app.talkNothing'), 'bad');

                return;
            }

            const input = el('input');

            input.value = input.value.trim() ? input.value.replace(/\s+$/, '') + ' ' + text : text;
            input.dispatchEvent(new Event('input', { bubbles: true }));
            input.focus();
            say('phone-said', byItself ? T('app.talkMinute') : '');
        } catch {
            say('phone-said', T('app.talkFailed'), 'bad');
        } finally {
            writing = false;
            drawTalk();
        }
    }

    el('phone-talk')?.addEventListener('click', () => {
        if (writing) return;

        if (recording) stopTalking(false);
        else startTalking();
    });

    // Leaving the page ends a recording: a microphone is not left open
    // behind another app.
    document.addEventListener('visibilitychange', () => {
        if (document.hidden && recording) stopTalking(false);
    });

    /* ---------- notes written away from home (Pro) ---------- */

    /*
     * The out-of-reach page (offline.js) keeps what was written on this
     * phone while the computer could not be reached, when the computer
     * said Pro is active. Here they are handed over: the computer puts
     * each on the list and names the ones it has, and only those leave
     * the phone. If Pro ended in between, nothing is lost: the notes go
     * into the message box for the person to send or keep.
     */
    const NOTES = 'pn-phone-notes';

    function keptNotes() {
        try {
            const list = JSON.parse(window.localStorage.getItem(NOTES) || '[]');

            return Array.isArray(list) ? list.filter((n) => n && typeof n.id === 'string' && typeof n.text === 'string') : [];
        } catch {
            return [];
        }
    }

    /*
     * A note that went into the message box leaves the phone when a
     * message with its words was taken for sending (console.js says so),
     * and not before: a message the page did not take (it was busy), or
     * one without the note's words (the person took them out), sends
     * nothing of the note away, and it is offered again.
     */
    let watching = false;

    function watchForSent() {
        if (watching) return;

        watching = true;

        window.addEventListener('pn-message-taken', (event) => {
            const words = String((event.detail && event.detail.text) || '');
            const left = keptNotes().filter((n) => !words.includes(n.text));

            try {
                window.localStorage.setItem(NOTES, JSON.stringify(left));
            } catch {
                // They stay and are offered again.
            }
        });
    }

    async function handOverNotes() {
        try {
            window.localStorage.setItem('pn-phone-pro', hello.pro && hello.pro.phone ? '1' : '0');
        } catch {
            return; // no storage on this phone: no notes either
        }

        const notes = keptNotes();

        if (!notes.length) return;

        let res;

        try {
            res = await json('/api/phone/notes', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
                body: JSON.stringify({ notes: notes.map((n) => ({ id: n.id, text: n.text })) }),
            });
        } catch {
            return; // out of reach again: they wait
        }

        if (res.ok) {
            const has = new Set(Array.isArray(res.body.kept) ? res.body.kept : []);

            // From what is kept now, not from what was read before asking:
            // a note written meanwhile in another window stays.
            window.localStorage.setItem(NOTES, JSON.stringify(keptNotes().filter((n) => !has.has(n.id))));

            if (has.size) say('phone-said', has.size === 1 ? T('app.notes.one') : T('app.notes.many', { n: has.size }), 'ok');

            return;
        }

        if (res.body.why === 'pro') {
            const input = el('input');

            if (!input) return;

            // Into the message box, once, and still on the phone until the
            // message is sent: a page closed before that loses nothing.
            const missing = notes.filter((n) => !input.value.includes(n.text));

            if (missing.length) {
                input.value = [input.value.trim(), ...missing.map((n) => n.text)].filter(Boolean).join('\n');
                input.dispatchEvent(new Event('input', { bubbles: true }));
            }

            say('phone-said', T('app.notes.noPro'), 'ok');

            watchForSent();
        }

        // Too many in an hour, or anything else: they wait on the phone.
    }

    /* ---------- start ---------- */

    let asked = 0;

    async function start() {
        asked += 1;

        try {
            const res = await json('/api/phone');

            if (!res.ok) throw new Error('not told');

            hello = res.body;
        } catch {
            // The program may still be starting: asked a few more times,
            // then left as it is until the page is opened again.
            if (asked < 4) window.setTimeout(start, 3000);

            return;
        }

        onDevice = Boolean(hello.device);
        document.documentElement.classList.toggle('on-device', onDevice);

        drawPrefs();

        if (!onDevice) return;

        wireFiles();
        drawTalk();
        becomeAnApp();
        handOverNotes();
    }

    window.addEventListener('pn-language', () => {
        drawPrefs();
        drawApp();
        drawTalk();
    });

    el('menu-open')?.addEventListener('click', drawApp);

    start();
})();
