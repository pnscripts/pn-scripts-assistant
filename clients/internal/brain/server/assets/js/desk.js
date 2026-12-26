/*
 * desk.js: what this page posts carries the window's key.
 *
 * The assistant's own window is given a key when it opens (the server's
 * desk.go says why): answers on cards and the switches for what other
 * programs may ask are refused from this computer without it, because a
 * program can post to this address as easily as the page can. The key lives
 * in this tab's session storage, which belongs to this address and this tab
 * and is gone when the window closes.
 *
 * Loaded before every other script, so that nothing on the page has to know:
 * each request the page makes to its own address that changes something gets
 * the header. Never a request that only reads (apart from the one that asks
 * for it by name, pnDesk.read), and never one to anywhere else.
 */
(function () {
    'use strict';

    const NAME = 'pn-desk';
    const HEADER = 'X-PN-Desk';

    function kept(storage) {
        try {
            return (storage && storage.getItem(NAME)) || '';
        } catch (err) {
            return '';
        }
    }

    function methodOf(input, init) {
        const named = (init && init.method) || (input && typeof input === 'object' && input.method) || 'GET';

        return String(named).toUpperCase();
    }

    function addressOf(input) {
        if (typeof input === 'string') return input;
        if (input && typeof input === 'object' && typeof input.url === 'string') return input.url;

        return String(input);
    }

    // carry is the whole rule, apart from the page so it can be tested: the
    // options to send with, the key added where it belongs, or `init` as it
    // was given.
    function carry(key, here, input, init) {
        const method = methodOf(input, init);
        if (method === 'GET' || method === 'HEAD') return init;

        return withKey(key, here, input, init);
    }

    // withKey adds the key to a request to this page's own address, whatever
    // its method, and leaves every other request as it was given.
    function withKey(key, here, input, init) {
        if (!key) return init;

        let where;

        try {
            where = new URL(addressOf(input), here);
        } catch (err) {
            return init;
        }

        if (where.origin !== new URL(here).origin) return init;

        const headers = new Headers((init && init.headers) || (input && typeof input === 'object' && input.headers) || undefined);
        headers.set(HEADER, key);

        return Object.assign({}, init, { headers });
    }

    const key = kept(window.sessionStorage);
    const plain = window.fetch.bind(window);

    window.fetch = function (input, init) {
        return plain(input, carry(key, window.location.href, input, init));
    };

    window.pnDesk = {
        carry,
        withKey,
        /*
         * The one reading that carries the key: the devices page, whose
         * pairing code on offer the server shows only to the window (a
         * program that read it could claim it before the phone does).
         */
        read: (input, init) => withKey(key, window.location.href, input, init),
        // Whether this page was opened by the assistant as its own window.
        here: () => key !== '',
        // Whether an answer is the server saying "not from the window".
        refused: (status, body) => status === 403 && Boolean(body) && body.desk === 'not the window',
        // Whether that refusal was given to a device elsewhere: it may stop,
        // take back and lower, and what lets the assistant do more is
        // given in the window (the owner's rule „Само от прозореца“).
        elsewhere: (status, body) => status === 403 && Boolean(body) && body.desk === 'not the window' && body.from === 'elsewhere',
        /*
         * The window's refusal in the page's language, or '' when the
         * answer is not that refusal: on a device elsewhere, that this is
         * given at the computer and what is still the device's to do; on
         * this computer, that this page is not the assistant's own window.
         */
        refusedSaying: (status, body) => {
            if (status === 403 && body && body.desk === 'for every right' && window.pnT) return window.pnT('rt.atTheComputer');

            if (!(status === 403 && Boolean(body) && body.desk === 'not the window')) return '';

            const key = body.from === 'elsewhere' ? 'desk.fromAway' : 'desk.notHere';

            return window.pnT ? window.pnT(key) : (body.error || key);
        },
        // That sentence under the button it was the answer to, for a while.
        sayUnder: (button, why) => {
            const line = document.createElement('p');

            line.setAttribute('role', 'alert');
            line.textContent = why;
            button.after(line);
            setTimeout(() => line.remove(), 9000);
        },
        // Whether an answer is the server saying a card another program
        // asked for is answered at the computer, not on this device.
        atTheComputer: (status, body) => status === 403 && Boolean(body) && body.desk === 'at the computer',
        // Whether an answer is the server saying that a standing yes for a
        // program ("Always for <program>") is not given from a device.
        alwaysAtTheComputer: (status, body) => status === 403 && Boolean(body) && body.desk === 'always at the computer',
    };
})();
