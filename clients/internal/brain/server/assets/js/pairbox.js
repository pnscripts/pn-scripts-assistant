/*
 * Connecting a phone, as the window draws it (interface 2.0 step 12): the
 * address a phone opens with the pairing code in it, as a QR code, and
 * under it the same code to type. Drawn in two places from the one answer
 * of /api/paired: Reaching it, and the last step of the first run.
 *
 * The picture is the server's (package qr), a line of "1" and "0" a row;
 * here it becomes an SVG with the empty border the standard asks for.
 * Always dark on white, in the dark theme too: a phone's camera reads
 * contrast, not a colour scheme.
 *
 * The code is after the "#" of the link. A browser keeps that part to
 * itself, so the code is in no request the phone makes. Whoever can see
 * the picture can use it, exactly as whoever can see the code can type
 * it: it is on the screen for a few minutes and works once.
 *
 * Drawn with textContent and DOM calls only.
 */
(function () {
    'use strict';

    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const SVG = 'http://www.w3.org/2000/svg';

    // The empty border around a code, in modules (the standard's four).
    const QUIET = 4;

    function make(tag, cls, text) {
        const e = document.createElement(tag);

        if (cls) e.className = cls;
        if (text !== undefined) e.textContent = text;

        return e;
    }

    // The dark modules as one path: a run of them in a row is one box.
    function pathOf(rows) {
        let d = '';

        rows.forEach((row, y) => {
            let x = 0;

            while (x < row.length) {
                if (row[x] !== '1') {
                    x += 1;
                    continue;
                }

                let end = x;

                while (end < row.length && row[end] === '1') end += 1;

                d += `M${x + QUIET} ${y + QUIET}h${end - x}v1h${x - end}z`;
                x = end;
            }
        });

        return d;
    }

    function picture(rows) {
        const side = rows.length + 2 * QUIET;
        const svg = document.createElementNS(SVG, 'svg');

        svg.setAttribute('viewBox', `0 0 ${side} ${side}`);
        svg.setAttribute('class', 'pair-qr');
        svg.setAttribute('role', 'img');
        svg.setAttribute('aria-label', T('pairq.picture'));
        svg.setAttribute('shape-rendering', 'crispEdges');

        const back = document.createElementNS(SVG, 'rect');

        back.setAttribute('width', String(side));
        back.setAttribute('height', String(side));
        back.setAttribute('fill', '#ffffff');

        const dark = document.createElementNS(SVG, 'path');

        dark.setAttribute('d', pathOf(rows));
        dark.setAttribute('fill', '#000000');

        svg.appendChild(back);
        svg.appendChild(dark);

        return svg;
    }

    // Spaced, because it is read across a room: three and three.
    const spaced = (code) => (code ? code.slice(0, 3) + ' ' + code.slice(3) : '');

    // How long the code still works, from when it runs out.
    function leftWords(until) {
        const at = until ? new Date(until).getTime() : NaN;

        if (Number.isNaN(at)) return '';

        const ms = at - Date.now();

        if (ms < 60000) return T('pairq.leftUnder');

        const minutes = Math.round(ms / 60000);

        return minutes <= 1 ? T('pairq.leftOne') : T('pairq.leftMany', { n: minutes });
    }

    /*
     * draw fills box from /api/paired's answer and says whether a code is
     * on the screen. keep holds which address was chosen between drawings.
     */
    function draw(box, body, keep) {
        box.textContent = '';

        const pairing = body && body.pairing;
        const code = body && body.code;

        if (!code || !pairing) return false;

        const links = pairing.links || [];
        const codeLine = [T('pairq.code', { code: spaced(code) }), leftWords(body.code_until)].filter(Boolean).join(' · ');

        // Nothing answers a phone: said, with the code, which still works
        // at this computer's own address.
        if (pairing.door === 'shut' || !links.length) {
            box.appendChild(make('p', 'pair-qr-code', codeLine));
            box.appendChild(make('p', 'pair-qr-bad', pairing.door === 'shut'
                ? T('pairq.doorShut', { why: pairing.door_why || '' })
                : T('pairq.noNetwork')));

            return true;
        }

        const chosen = links.find((l) => l.address === keep.address) || links[0];

        keep.address = chosen.address;

        const frame = make('div', 'pair-qr-frame');

        frame.dataset.link = chosen.link;
        frame.appendChild(picture(chosen.rows));

        const words = make('div', 'pair-qr-words');

        words.appendChild(make('p', 'pair-qr-how', T('pairq.how')));
        words.appendChild(make('p', 'pair-qr-code', codeLine));
        words.appendChild(make('p', 'pair-qr-type', T('pairq.orType', { address: chosen.address })));

        if (links.length > 1) {
            const set = make('fieldset', 'pair-qr-which');

            set.appendChild(make('legend', '', T('pairq.which')));

            links.forEach((l, i) => {
                const label = make('label', 'pair-qr-address');
                const radio = make('input');

                radio.type = 'radio';
                radio.name = 'pair-qr-address-' + (keep.name || 'a');
                radio.value = l.address;
                radio.checked = l.address === chosen.address;
                radio.addEventListener('change', () => {
                    keep.address = l.address;
                    draw(box, body, keep);

                    const again = box.querySelectorAll('input[type="radio"]')[i];

                    if (again) again.focus();
                });

                label.appendChild(radio);
                // With the name of the connection it belongs to, as the
                // system calls it: the Wi-Fi is told from a container's
                // network by that, not by the numbers.
                label.appendChild(make('span', '', l.via ? l.address + ' (' + l.via + ')' : l.address));
                set.appendChild(label);
            });

            words.appendChild(set);
        }

        // Nobody has vouched for the connection and nobody could: the
        // phone's browser warns once, and this is what to check it against.
        words.appendChild(make('p', 'pair-qr-warn', T('pairq.warns')));

        if (body.fingerprint) words.appendChild(make('p', 'pair-qr-print', body.fingerprint));

        box.appendChild(frame);
        box.appendChild(words);

        return true;
    }

    window.pnPairBox = { draw, picture, spaced, leftWords };
})();
