/*
 * The page a paired phone shows when the computer cannot be reached
 * (sw.js): in the language the person chose in the assistant, with one
 * button that tries again.
 *
 * With Pro (the computer said so the last time it was reached), a note
 * can be written here. It is kept on this phone, in the browser's own
 * storage, as the person typed it: not in the assistant's memory and not
 * sealed as that is. The assistant's page hands it to the computer the
 * next time it opens, and takes it off the phone when the computer says
 * it has it (companion.js).
 */
(function () {
    const NOTES = 'pn-phone-notes';
    const PRO = 'pn-phone-pro';
    const MOST = 50;
    const LONGEST = 2000;

    /*
     * A list with one more note, or the list as it was when there is
     * nothing to add or no room: the oldest note is never pushed out to
     * make room for a new one.
     */
    function add(list, text, now, id) {
        const clean = String(text || '').trim().slice(0, LONGEST);

        if (!clean || list.length >= MOST) return list;

        return [...list, { id: String(id), text: clean, at: now }];
    }

    // What is kept, whatever state the storage is in.
    function read(storage) {
        try {
            const list = JSON.parse(storage.getItem(NOTES) || '[]');

            return Array.isArray(list) ? list.filter((n) => n && typeof n.id === 'string' && typeof n.text === 'string') : [];
        } catch {
            return [];
        }
    }

    const api = { add, read, NOTES, PRO, MOST, LONGEST };

    if (typeof window !== 'undefined') window.pnAway = api;
    if (typeof document === 'undefined' || !document.getElementById('again')) return;

    const BG = {
        title: 'Компютърът не може да бъде достигнат',
        why: 'Асистентът работи на вашия компютър. Този телефон стига до него в домашната мрежа, а извън дома, когато на компютъра е настроен достъп отвън.',
        then: 'Проверете дали компютърът е включен и дали телефонът е в същата мрежа, след това опитайте отново.',
        again: 'Опитай отново',
        'notes-title': 'Бележка за после',
        'notes-why': 'Пази се на този телефон и отива в списъка ви, когато компютърът отново е достъпен.',
        keep: 'Запази бележката',
    };

    const SAID = {
        one: ['1 note waits on this phone.', '1 бележка чака на този телефон.'],
        many: ['{n} notes wait on this phone.', '{n} бележки чакат на този телефон.'],
        full: ['This phone keeps {n} notes at most. Open the assistant in reach of the computer to hand them over.', 'Този телефон пази най-много {n} бележки. Отворете асистента, когато компютърът е достъпен, за да ги предадете.'],
        failed: ['The note could not be kept on this phone.', 'Бележката не можа да се запази на този телефон.'],
        leave: ['Press “Try again” once more to leave without this note.', 'Натиснете „Опитай отново“ още веднъж, за да продължите без тази бележка.'],
    };

    let lang = 'en';
    let pro = false;

    try {
        lang = window.localStorage.getItem('pn-language') || ((navigator.language || '').toLowerCase().startsWith('bg') ? 'bg' : 'en');
        pro = window.localStorage.getItem(PRO) === '1';
    } catch {
        // No storage: English, and no notes.
    }

    const said = (key, n) => SAID[key][lang === 'bg' ? 1 : 0].replace('{n}', String(n));

    if (lang === 'bg') {
        document.documentElement.lang = 'bg';

        for (const id of Object.keys(BG)) {
            const node = document.getElementById(id);

            if (node) node.textContent = BG[id];
        }
    }

    const note = document.getElementById('note');
    const count = document.getElementById('notes-count');

    // What is typed and not kept yet. Leaving this page throws it away.
    const typing = () => pro && note.value.trim() !== '';

    let warned = false;

    document.getElementById('again').addEventListener('click', () => {
        // A note being written is kept first: the button must not cost it.
        // When it cannot be kept (the phone is full of notes), the person
        // is told once, and the second press leaves.
        if (typing() && !keep() && !warned) {
            warned = true;
            count.textContent = `${count.textContent} ${said('leave', 0)}`.trim();

            return;
        }

        window.location.replace('/');
    });

    // A network is there again, which is not yet the computer: the app
    // opens by itself, unless a note is being written.
    window.addEventListener('online', () => {
        if (!typing()) window.location.replace('/');
    });

    if (!pro) return;

    function tell(list) {
        count.textContent = list.length === 0 ? '' : (list.length === 1 ? said('one', 1) : said('many', list.length));
    }

    document.getElementById('notes').hidden = false;
    tell(read(window.localStorage));

    // Keeps what is in the box; false when it could not.
    function keep() {
        const list = read(window.localStorage);

        if (!note.value.trim()) { note.focus(); return false; }

        if (list.length >= MOST) { count.textContent = said('full', MOST); return false; }

        const next = add(list, note.value, new Date().toISOString(), `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`);

        try {
            window.localStorage.setItem(NOTES, JSON.stringify(next));
        } catch {
            count.textContent = said('failed', 0);

            return false;
        }

        note.value = '';
        tell(next);

        return true;
    }

    document.getElementById('keep').addEventListener('click', keep);
})();
