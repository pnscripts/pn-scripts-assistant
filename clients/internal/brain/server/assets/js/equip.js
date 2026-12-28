(function () {
    'use strict';

    /*
     * Equipping the organisation: starting a project, the capability packages,
     * what the machine has, and the integrations.
     *
     * Every button here that changes something is its owner's approval, given
     * at the computer — the server refuses these from anywhere else — and each
     * says in its label exactly what it does. Read when the Organisation view
     * is opened, like the rest of it, rather than on a timer.
     */

    const el = (id) => document.getElementById(id);
    const T = (key, vars) => (window.pnT ? window.pnT(key, vars) : key);
    const bg = () => window.pnLang && window.pnLang() === 'bg';

    // A recipe's source and cost as provision/recipes.go says them; anything
    // else it says stays as said.
    function sourceSaid(source) {
        const m = /^your distribution's package (.+)$/.exec(source || '');

        return m ? T('org.distroPackage', { pkg: m[1] }) : source;
    }

    function costSaid(cost) {
        return cost === 'free' ? T('org.costFree') : cost;
    }

    // A string of i18n.js when there is one, and the server's word when not.
    function named(key, fallback) {
        const said = T(key);

        return said === key ? fallback : said;
    }

    function toolName(name) {
        return window.pnToolName ? window.pnToolName(name) : String(name || '').replace(/_/g, ' ');
    }

    function node(tag, className, text) {
        const n = document.createElement(tag);

        if (className) n.className = className;
        if (text !== undefined) n.textContent = text;

        return n;
    }

    function button(label, run) {
        const b = node('button', 'task-button', label);

        b.type = 'button';
        b.addEventListener('click', run);

        return b;
    }

    async function get(url) {
        const res = await fetch(url);
        const body = await res.json().catch(() => ({}));

        if (!res.ok) throw new Error(body.error || T('org.failed'));

        return body;
    }

    async function post(url, body) {
        const res = await fetch(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body || {}),
        });

        const answer = await res.json().catch(() => ({}));

        if (!res.ok) {
            // The resources policy is the window's own (ADR 0009): said in
            // the page's language when this page is not that window.
            // On a device elsewhere, that it is given at the computer.
            const refused = window.pnDesk && window.pnDesk.refusedSaying(res.status, answer);
            const err = new Error(refused || answer.error || T('org.failed'));

            err.status = res.status;

            throw err;
        }

        return answer;
    }

    /* ---------- a project ---------- */

    let project = null;

    function showProject(p) {
        project = p;

        const box = el('proj-proposal');
        const options = el('proj-options');

        box.hidden = false;
        el('proj-proposal-text').textContent = projectText(p);
        options.textContent = '';

        // The engine question answered with a button per engine, each saying
        // what choosing it would take on this machine.
        for (const o of p.options || []) {
            const choice = button(o.title, () => propose(o.package));

            choice.title = o.says;
            options.appendChild(choice);
        }

        const ready = !!p.ready && p.state === 'open';

        el('proj-start').hidden = !ready;
        el('proj-decline').hidden = p.state !== 'open';
    }

    /*
     * The question "where?" is the common one and is said in the page's
     * language with its choices. A worked-out plan is the server's own text:
     * most of it is the packages' and the folder's words, which are English.
     */
    function projectText(p) {
        if (p.question_key) {
            const lines = [named('org.proj.' + p.question_key, p.question)];

            for (const o of p.options || []) lines.push('  · ' + o.title + ': ' + o.says);

            return lines.join('\n');
        }

        return p.text || '';
    }

    async function propose(pkg) {
        const request = el('proj-request').value.trim();
        const folder = el('proj-folder').value.trim();
        const said = el('proj-said');

        if (!request) {
            said.textContent = T('org.proj.sayWhat');

            return;
        }

        said.textContent = T('org.proj.working');

        try {
            const p = await post('/api/projects/propose', { request, folder, package: pkg || '' });

            said.textContent = p.question ? '' : T('org.proj.proposal', { id: p.id });
            showProject(p);
        } catch (err) {
            said.textContent = err.message;
        }
    }

    async function startProject() {
        if (!project) return;

        const said = el('proj-said');

        try {
            await post('/api/projects/' + project.id + '/start');

            said.textContent = startedWords(project);
            el('proj-start').hidden = true;
            el('proj-decline').hidden = true;
        } catch (err) {
            said.textContent = err.message;
        }
    }

    // What the server said in English, said from the proposal started.
    function startedWords(row) {
        const p = row.proposal || {};
        const vars = { name: p.name || '', dir: p.dir || '', list: (p.installs || []).join(', ') };

        return T((p.installs || []).length ? 'org.proj.startingInstalls' : 'org.proj.starting', vars);
    }

    async function declineProject() {
        if (!project) return;

        try {
            await post('/api/projects/' + project.id + '/decline');
            el('proj-said').textContent = T('org.proj.declined');
            el('proj-proposal').hidden = true;
        } catch (err) {
            el('proj-said').textContent = err.message;
        }
    }

    /* ---------- packages ---------- */

    function statusLine(need) {
        const s = need.status || {};
        let text = s.title + (s.wanted ? ' ' + s.wanted : '');

        if (s.present && s.compatible) {
            text += s.version ? T('org.need.ready', { version: s.version }) : T('org.need.here');
        } else if (s.present) {
            text += ': ' + s.problem;
        } else {
            text += T('org.need.notHere');
        }

        if (need.optional) text += ' · ' + T('org.need.isOptional');

        return text;
    }

    async function packages() {
        const list = el('pkg-list');

        if (!list) return;

        try {
            const body = await get('/api/packages');

            list.textContent = '';

            for (const p of body.packages || []) {
                const item = node('details', 'equip-item');
                const head = node('summary', 'equip-head');

                head.append(node('span', 'equip-title', p.title),
                    node('span', 'org-kind', named('org.work.' + p.work, p.work)),
                    node('span', ['org-risk', 'org-risk-' + (p.risk || 'low')].join(' '), named('org.risk.' + (p.risk || 'low'), p.risk || 'low')));

                item.appendChild(head);
                item.appendChild(node('p', 'note', p.summary));
                item.appendChild(node('p', 'note tiny', T(p.built_in ? 'org.pkgBuiltIn' : 'org.pkgYours',
                    { id: p.id, version: p.version, file: p.file })));

                const role = p.role || {};
                const vars = {
                    role: (role.title || '').toLowerCase(), title: role.title || '',
                    tools: (role.tools || []).map(toolName).join(', ') || T('org.judgementOnly'),
                    never: (role.never || []).map(toolName).join(', '),
                };

                item.appendChild(node('p', 'note', T((role.never || []).length ? 'org.pkgRoleNever' : 'org.pkgRole', vars)));

                for (const need of p.requires || []) {
                    item.appendChild(node('p', 'note tiny', T('org.pkgNeeds', { what: statusLine(need), why: need.why })));
                }

                for (const limit of p.limits || []) {
                    item.appendChild(node('p', 'note tiny equip-limit', T('org.mustNot', { what: limit })));
                }

                if (p.escalation) {
                    item.appendChild(node('p', 'note tiny equip-limit', T('org.qualified', { who: p.escalation })));
                }

                if ((p.evidence || []).length) {
                    item.appendChild(node('p', 'note tiny', T('org.finishedWhen', { list: p.evidence.join(', ') })));
                }

                list.appendChild(item);
            }

            for (const [file, why] of Object.entries(body.refused || {})) {
                list.appendChild(node('p', 'note equip-limit', T('org.pkgRefused', { file, why })));
            }
        } catch (err) {
            list.textContent = err.message;
        }
    }

    /* ---------- what the machine has ---------- */

    async function machine() {
        const list = el('prov-list');

        if (!list) return;

        try {
            const body = await get('/api/provision');

            list.textContent = '';

            for (const s of body.recipes || []) {
                const row = node('div', 'equip-row');
                let here = s.present
                    ? (s.version ? s.version : T('org.here'))
                    : T('org.notHere');

                // Installed is not usable: a licence that will not let it work
                // unattended is said, not hidden behind "here".
                if (s.present && s.licence_state === 'inactive') here += T('org.provUnlicensed');
                if (s.present && s.licence_state === 'unknown') here += T('org.provLicenceUnknown');

                row.appendChild(node('span', 'equip-title', s.title));
                row.appendChild(node('span', 'note tiny', here + ' · ' + named('org.recipe.' + s.kind, s.kind)));

                if (!s.present && s.installable) {
                    row.appendChild(button(s.size ? T('org.installSize', { size: s.size }) : T('org.install'), () => install(s)));
                }

                list.appendChild(row);

                const terms = [sourceSaid(s.source), s.licence && T('org.licence', { licence: s.licence }), costSaid(s.cost)].filter(Boolean).join(' · ');

                if (!s.present) {
                    list.appendChild(node('p', 'note tiny equip-under', s.installable ? terms : (s.manual || terms)));
                }
            }
        } catch (err) {
            list.textContent = err.message;
        }
    }

    async function install(s) {
        const said = el('prov-said');

        try {
            const body = await post('/api/provision/install', { recipe: s.id });

            // The server's English sentence, said from the recipe: in the
            // background unless goal mode installed it there and then.
            said.textContent = body.background === false
                ? T('org.installedNow', { title: s.title })
                : T(s.size ? 'org.installingSize' : 'org.installing', { title: s.title, size: s.size || '' });
        } catch (err) {
            said.textContent = err.message;
        }
    }

    /* ---------- integrations ---------- */

    // What the last thing asked of an integration came to, said on its
    // own card: the line under the whole list is a screen away from the
    // button that was pressed.
    let saidOn = null;

    async function act(id, action, body) {
        const said = el('int-said');

        saidOn = action === 'activate' ? { id, text: T('org.intStarting', { id }) } : null;
        said.textContent = '';

        if (saidOn) integrations();

        try {
            await post('/api/integrations/' + encodeURIComponent(id) + '/' + action, body);
            saidOn = null;
        } catch (err) {
            // Changed since its card was drawn: said in the page's words,
            // on the card as it is now.
            saidOn = { id, text: err.status === 409 ? T('org.int.changed') : err.message, failed: true };
        }

        integrations();
    }

    /*
     * Signing in to a server elsewhere. Starting one opens nothing: the card
     * shows the address of the sign-in page, and it goes to the person's own
     * browser only when they press to open it. While one is under way the
     * list is drawn again every few seconds, for ten minutes at most.
     */
    const REFUSED = {
        unneeded: 'org.int.refused.unneeded',
        metadata: 'org.int.refused.metadata',
        resource: 'org.int.refused.resource',
        issuer: 'org.int.refused.issuer',
        pkce: 'org.int.refused.pkce',
        address: 'org.int.refused.address',
        near: 'org.int.refused.near',
        register: 'org.int.refused.register',
        state: 'org.int.refused.state',
        denied: 'org.int.refused.denied',
        token: 'org.int.refused.token',
        elsewhere: 'org.int.refused.elsewhere',
        client: 'org.int.refused.client',
        port: 'org.int.refused.port',
        secret: 'org.int.refused.secret',
    };

    function refusedSaid(key, fallback) {
        return Object.prototype.hasOwnProperty.call(REFUSED, key) ? T(REFUSED[key]) : (fallback || T('org.failed'));
    }

    let signingSince = 0;
    let signingTimer = null;

    function watchSigning(under) {
        if (!under) {
            signingSince = 0;

            return;
        }

        if (!signingSince) signingSince = Date.now();
        if (signingTimer || Date.now() - signingSince > 11 * 60 * 1000) return;

        signingTimer = setTimeout(() => {
            signingTimer = null;

            if (!document.hidden) integrations();
            else watchSigning(true);
        }, 3000);
    }

    // The address of a sign-in under way, per integration: only the window
    // reads it (POST /api/signin/<id>/begin or show), never the list.
    const signInAt = {};

    async function signIn(id, action) {
        const said = el('int-said');

        said.textContent = '';
        saidOn = null;

        try {
            // Open names the address the card shows: a sign-in started anew
            // since has another one, and is not opened unseen.
            const init = { method: 'POST' };

            if (action === 'open') {
                init.headers = { 'Content-Type': 'application/json' };
                init.body = JSON.stringify({ address: signInAt[id] || '' });
            }

            const res = await fetch('/api/signin/' + encodeURIComponent(id) + '/' + action, init);
            const answer = await res.json().catch(() => ({}));

            if (!res.ok && action === 'show') return;

            if (!res.ok) {
                const notHere = window.pnDesk && window.pnDesk.refused(res.status, answer);

                saidOn = { id, text: notHere ? T('desk.notHere') : refusedSaid(answer.refusal, answer.error), failed: true, signIn: true };

                // Nothing else names this program there: the card offers a client made by hand.
                if (answer.refusal === 'register') clientOpen[id] = true;
            } else if (answer.address) {
                signInAt[id] = answer.address;
            }
        } catch (err) {
            saidOn = { id, text: err.message, failed: true };
        }

        if (action === 'show') return;

        integrations();
    }

    function signInPart(v, item, actions) {
        if (v.transport !== 'http' || !v.approved) return;

        if (v.signing_in) {
            const card = node('div', 'int-signin');
            const at = signInAt[v.id];

            card.appendChild(node('p', 'note', T('org.int.signin.card')));

            const address = node('p', 'int-signin-address');

            address.dir = 'ltr';
            address.appendChild(node('bdi', '', at || '…'));
            card.appendChild(address);
            card.appendChild(node('p', 'note tiny', T('org.int.signin.check')));

            // After a reload the window asks for the address again.
            if (!at) signIn(v.id, 'show').then(() => { if (signInAt[v.id]) integrations(); });

            const choices = node('div', 'org-actions');

            if (at) choices.appendChild(button(T('org.int.signin.open'), () => signIn(v.id, 'open')));
            choices.appendChild(button(T('org.int.signin.cancel'), () => signIn(v.id, 'cancel')));
            card.appendChild(choices);
            item.appendChild(card);

            return;
        }

        delete signInAt[v.id];

        if (v.sign_in_refused) item.appendChild(node('p', 'note tiny equip-limit', refusedSaid(v.sign_in_refused)));

        // Asked to sign in again (a grant the service ended, or more
        // permissions wanted) comes first, even with a grant still kept.
        if (v.needs_sign_in) {
            item.appendChild(node('p', 'note tiny equip-limit', T('org.int.needsSignIn')));
            actions.appendChild(button(T('org.int.signIn'), () => signIn(v.id, 'begin')));
        } else if (v.signed_in) {
            item.appendChild(node('p', 'note tiny', T('org.int.signedIn')));
        }

        if (v.signed_in) actions.appendChild(button(T('org.int.signOut'), () => signIn(v.id, 'out')));

        clientPart(v, item, actions);
    }

    /*
     * A client the person made by hand with the server's sign-in service
     * (pre-registration): offered by a button, and by itself when the
     * service lets programs neither register nor name themselves. What is
     * typed is kept per card while the list is drawn again; the secret is
     * sent once and never comes back.
     */
    const clientOpen = {};
    const clientDraft = {};

    function clientPart(v, item, actions) {
        const own = v.own_client;

        // Offered where a sign-in is or was at stake, not on every card.
        if (!own && !clientOpen[v.id] && !v.needs_sign_in && !v.signed_in && !v.sign_in_refused) return;

        if (own) {
            item.appendChild(node('p', 'note tiny', T(own.has_secret ? 'org.int.client.usesSecret' : 'org.int.client.uses',
                { id: own.client_id, at: own.redirect })));
        }

        if (!clientOpen[v.id]) {
            actions.appendChild(button(T(own ? 'org.int.client.change' : 'org.int.client.give'), () => {
                clientOpen[v.id] = true;
                integrations();
            }));

            if (own) actions.appendChild(button(T('org.int.client.off'), () => clientCall(v.id, 'client-off')));

            return;
        }

        const d = clientDraft[v.id] || (clientDraft[v.id] = {
            client_id: own ? own.client_id : '', client_secret: '', host: '127.0.0.1', port: '',
        });

        if (own && !d.touched) {
            const at = own.redirect.match(/^http:\/\/(127\.0\.0\.1|localhost):(\d+)\//);

            if (at) { d.host = at[1]; d.port = at[2]; }
        }

        const card = node('div', 'int-signin int-client');

        card.appendChild(node('p', 'note', T('org.int.client.intro')));

        function field(label, input, key) {
            const row = node('label', 'field');

            row.append(node('span', '', label), input);
            input.value = d[key];
            input.addEventListener('input', () => { d[key] = input.value; d.touched = true; shown(); });

            return row;
        }

        const id = node('input');

        id.type = 'text';
        id.autocomplete = 'off';
        id.spellcheck = false;
        id.maxLength = 255;

        const secret = node('input');

        secret.type = 'password';
        secret.autocomplete = 'new-password';
        secret.maxLength = 512;

        const host = node('select');

        for (const h of ['127.0.0.1', 'localhost']) {
            const o = node('option', '', h);

            o.value = h;
            host.appendChild(o);
        }

        const port = node('input');

        port.type = 'number';
        port.min = '1024';
        port.max = '65535';
        port.inputMode = 'numeric';

        const where = node('p', 'note tiny');
        const address = node('p', 'int-signin-address');

        address.dir = 'ltr';

        function shown() {
            const n = Number(d.port);
            const ok = Number.isInteger(n) && n >= 1024 && n <= 65535;

            where.textContent = T(ok ? 'org.int.client.register' : 'org.int.client.portRule');
            address.textContent = ok ? 'http://' + d.host + ':' + n + '/callback' : '';
            address.hidden = !ok;
        }

        card.append(field(T('org.int.client.id'), id, 'client_id'),
            field(T(own && own.has_secret ? 'org.int.client.secretKept' : 'org.int.client.secret'), secret, 'client_secret'),
            field(T('org.int.client.host'), host, 'host'),
            field(T('org.int.client.port'), port, 'port'), where, address);

        host.addEventListener('change', () => { d.host = host.value; d.touched = true; shown(); });
        shown();

        card.appendChild(node('p', 'note tiny', T('org.int.client.only')));

        const choices = node('div', 'org-actions');

        choices.appendChild(button(T('org.int.client.save'), () => clientCall(v.id, 'client', {
            client_id: d.client_id.trim(), client_secret: d.client_secret.trim(), host: d.host, port: Number(d.port),
        })));
        choices.appendChild(button(T('org.int.signin.cancel'), () => {
            delete clientOpen[v.id];
            delete clientDraft[v.id];
            integrations();
        }));
        card.appendChild(choices);
        item.appendChild(card);
    }

    const CLIENT_REFUSED = { preset: 'org.int.client.bad', sealed: 'org.int.client.sealed' };

    async function clientCall(id, action, body) {
        saidOn = null;

        try {
            const init = { method: 'POST' };

            if (body) {
                init.headers = { 'Content-Type': 'application/json' };
                init.body = JSON.stringify(body);
            }

            const res = await fetch('/api/signin/' + encodeURIComponent(id) + '/' + action, init);
            const answer = await res.json().catch(() => ({}));

            if (!res.ok) {
                const notHere = window.pnDesk && window.pnDesk.refused(res.status, answer);
                const key = CLIENT_REFUSED[answer.refusal];

                saidOn = { id, text: notHere ? T('desk.notHere') : (key ? T(key) : (answer.error || T('org.failed'))), failed: true };
            } else {
                delete clientOpen[id];
                delete clientDraft[id];
                saidOn = { id, text: T(action === 'client' ? 'org.int.client.kept' : 'org.int.client.gone') };
            }
        } catch (err) {
            saidOn = { id, text: err.message, failed: true };
        }

        integrations();
    }

    // A page a server waits to have opened, per integration: only the window
    // reads its address (POST /api/signin/<id>/page), never the list.
    const pageAt = {};

    async function pageAct(id, action) {
        const said = el('int-said');

        said.textContent = '';
        saidOn = null;

        try {
            const init = { method: 'POST' };

            // Visit names the address the card shows: a page asked for since
            // has another one, and is not opened unseen.
            if (action === 'visit') {
                init.headers = { 'Content-Type': 'application/json' };
                init.body = JSON.stringify({ address: (pageAt[id] && pageAt[id].address) || '' });
            }

            const res = await fetch('/api/signin/' + encodeURIComponent(id) + '/' + action, init);
            const answer = await res.json().catch(() => ({}));

            if (action === 'page') {
                if (res.ok && answer.page) pageAt[id] = answer.page;

                return;
            }

            if (!res.ok) {
                const notHere = window.pnDesk && window.pnDesk.refused(res.status, answer);

                const why = answer.refusal === 'browser' ? 'org.int.page.noBrowser' : 'org.int.page.gone';

                saidOn = { id, text: notHere ? T('desk.notHere') : T(why), failed: true };
            }
        } catch (err) {
            saidOn = { id, text: err.message, failed: true };
        }

        delete pageAt[id];
        integrations();
    }

    function pagePart(v, item) {
        if (!v.asks_to_open) {
            delete pageAt[v.id];

            return;
        }

        const at = pageAt[v.id];
        const card = node('div', 'int-signin int-page');

        card.appendChild(node('p', 'note', T('org.int.page.card')));

        if (at) {
            const host = node('p', 'int-page-host');

            host.appendChild(node('span', 'note tiny', T('org.int.page.host') + ' '));

            const name = node('bdi', 'int-page-hostname', at.host);

            name.dir = 'ltr';
            host.appendChild(name);
            card.appendChild(host);

            if (at.lookalike) card.appendChild(node('p', 'note tiny equip-limit', T('org.int.page.lookalike')));
        }

        const address = node('p', 'int-signin-address');

        address.dir = 'ltr';
        address.appendChild(node('bdi', '', at ? at.address : '…'));
        card.appendChild(address);

        if (at && at.message) {
            const why = node('p', 'note tiny');

            why.appendChild(document.createTextNode(T('org.int.page.why') + ' '));
            why.appendChild(node('q', '', at.message));
            card.appendChild(why);
        }

        card.appendChild(node('p', 'note tiny', T('org.int.page.check')));

        // After a reload, or when the page first appears, the window asks for the address.
        if (!at) pageAct(v.id, 'page').then(() => { if (pageAt[v.id]) integrations(); });

        const choices = node('div', 'org-actions');

        if (at) choices.appendChild(button(T('org.int.page.open'), () => pageAct(v.id, 'visit')));
        choices.appendChild(button(T('org.int.page.no'), () => pageAct(v.id, 'decline')));
        card.appendChild(choices);
        item.appendChild(card);
    }

    // Where an integration runs, as mcp.Server.Where says it in English.
    function whereWords(v) {
        const command = (v.command || []).join(' ');

        if (v.transport === 'http' && v.leaves_the_machine) return T('org.int.whereRemote', { url: v.url || '' });
        if (v.transport === 'http') return T('org.int.whereLocal', { url: v.url || '' });
        if (v.network && v.from) return T('org.int.whereImported', { command });
        if (v.network) return T('org.int.whereNetwork', { command });

        return T('org.int.whereProgram', { command });
    }

    // The settings a program is given beside its secrets, as NAME=value.
    function settingsOf(v) {
        const env = v.env || {};

        return Object.keys(env).sort().map((name) => name + '=' + env[name]).join(', ');
    }

    /*
     * The catalogue's own servers are named in the page's language: the Go
     * catalogue says them in English, and a Bulgarian page drew that as it
     * was. Keys written out one by one, so the key test can read them; the
     * English of each is the catalogue's own (a test holds them together).
     * Any other integration keeps the words it was given.
     */
    const CATALOGUE = {
        everything: ['org.int.cat.everything', 'org.int.catWhy.everything'],
        memory: ['org.int.cat.memory', 'org.int.catWhy.memory'],
        thinking: ['org.int.cat.thinking', 'org.int.catWhy.thinking'],
        git: ['org.int.cat.git', 'org.int.catWhy.git'],
        fetch: ['org.int.cat.fetch', 'org.int.catWhy.fetch'],
        time: ['org.int.cat.time', 'org.int.catWhy.time'],
    };

    // A catalogue licence that says more than its identifiers, in the
    // page's language; the identifiers themselves are the same everywhere.
    const LICENCES = [
        [/^Apache-2\.0, older parts MIT$/, 'org.int.lic.apacheOlderMit'],
    ];

    function licenceSaid(licence) {
        const known = LICENCES.find(([shape]) => shape.test(licence || ''));

        return known ? named(known[1], licence) : (licence || '');
    }

    // What the list says of one integration: its title, why it is there, and
    // the badge beside it, which never says more than the sentence under it.
    // A program set up in another program is not known to stay here, so it
    // "may" leave; nothing says it does.
    function integrationWords(v) {
        const known = v.from_catalogue && Object.prototype.hasOwnProperty.call(CATALOGUE, v.id) ? CATALOGUE[v.id] : null;
        const maybe = v.transport !== 'http' && v.network && v.from;

        return {
            title: known ? named(known[0], v.title) : (v.title || ''),
            why: known ? named(known[1], v.why || '') : (v.why || ''),
            badge: v.leaves_the_machine ? T(maybe ? 'org.int.mayLeave' : 'org.int.leaves') : '',
            licence: licenceSaid(v.licence),
        };
    }

    window.pnIntegrationWords = integrationWords;

    async function integrations() {
        const list = el('int-list');

        if (!list) return;

        try {
            const body = await get('/api/integrations');

            list.textContent = '';

            watchSigning((body.integrations || []).some((v) => v.signing_in || v.asks_to_open));

            for (const v of body.integrations || []) {
                const item = node('div', 'equip-item');
                const head = node('div', 'equip-head');

                let state = T('org.int.catalogue');

                if (v.from && v.from.gone_since) state = T('org.int.goneBadge');
                else if (v.running) state = T('org.int.running', { era: v.era || '', protocol: v.protocol || '' });
                else if (v.approved) state = T('org.int.stopped');
                else if (v.listed) state = T('org.int.added');

                const words = integrationWords(v);

                head.append(node('span', 'equip-title', words.title), node('span', 'org-kind', state));

                if (words.badge) head.appendChild(node('span', 'org-risk org-risk-high', words.badge));

                item.appendChild(head);
                item.appendChild(node('p', 'note', words.why));
                item.appendChild(node('p', 'note tiny', whereWords(v) + (v.version ? ' · ' + v.version : '')
                    + (words.licence ? ' · ' + T('org.licence', { licence: words.licence }) : '')));

                // Every setting it is given, with its value: a setting can
                // change what the command above runs.
                if (settingsOf(v)) item.appendChild(node('p', 'note tiny', T('org.imp.settings', { list: settingsOf(v) })));

                if (v.missing) item.appendChild(node('p', 'note tiny equip-limit', T('org.int.missing', { what: v.missing })));

                const gone = !!(v.from && v.from.gone_since);

                if (v.from) {
                    item.appendChild(node('p', 'note tiny', T('org.int.from', { client: clientTitle(v.from.client) })));
                }

                if (gone) {
                    item.appendChild(node('p', 'note tiny equip-limit',
                        T('org.int.gone', { client: clientTitle(v.from.client), when: whenSaid(v.from.gone_since) })));
                }

                if (v.approved) {
                    item.appendChild(node('p', 'note tiny', T('org.int.granted', { list: (v.agents || []).join(', ') || T('org.int.nobody') })));
                }

                for (const t of v.tools || []) {
                    item.appendChild(node('p', 'note tiny', T(t.read_only ? 'org.int.readsOnly' : 'org.int.asksFirst') + ' · ' + t.as
                        + (t.description ? ': ' + t.description : '') + (t.hint ? ' (' + t.hint + ')' : '')));
                }

                // A start refused for want of a sign-in is said by the card
                // itself, in the page's language, with its button; why a
                // sign-in itself did not start is said here.
                if (saidOn && saidOn.id === v.id && !(saidOn.failed && v.needs_sign_in && !saidOn.signIn)) {
                    item.appendChild(node('p', saidOn.failed ? 'note tiny equip-limit' : 'note tiny', saidOn.text));
                }

                const actions = node('div', 'org-actions');

                if (!gone) signInPart(v, item, actions);
                if (v.running) pagePart(v, item);

                if (!v.approved) {
                    actions.appendChild(button(T('org.int.approve'), () => act(v.id, 'approve', { agents: ['assistant'], shown: v.shown })));
                }

                if (v.approved && !v.running && !gone) actions.appendChild(button(T('org.startIt'), () => act(v.id, 'activate')));
                if (v.running) actions.appendChild(button(T('org.int.stop'), () => act(v.id, 'deactivate')));
                if (v.approved) actions.appendChild(button(T('org.int.revoke'), () => act(v.id, 'revoke')));
                if (v.listed) actions.appendChild(button(T('org.int.remove'), () => act(v.id, 'remove')));

                item.appendChild(actions);
                list.appendChild(item);
            }

            found(body);
        } catch (err) {
            list.textContent = err.message;
        }
    }

    /* ---------- found in the user's other programs ---------- */

    // A program's name, the same in every language.
    function clientTitle(client) {
        return named('org.imp.c.' + client, client);
    }

    function whenSaid(iso) {
        const d = new Date(iso);

        if (isNaN(d)) return iso;

        return d.toLocaleString(bg() ? 'bg-BG' : 'en-GB',
            { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' });
    }

    function countSaid(n) {
        return new Intl.NumberFormat(bg() ? 'bg-BG' : 'en-GB').format(n);
    }

    // Import carries the fingerprint of the card it was pressed on: an
    // entry rewritten since is not imported (409), and is drawn again.
    async function importFound(key, print) {
        const said = el('int-said');

        try {
            said.textContent = '';
            await post('/api/integrations/import', { key, print });
            integrations();
        } catch (err) {
            await integrations();
            said.textContent = err.status === 409 ? T('org.imp.changed') : err.message;
        }
    }

    // What /api/integrations found in the other programs' settings.
    function found(body) {
        const box = el('int-found');
        const files = el('int-found-files');

        if (!box || !files) return;

        box.textContent = '';

        const list = body.found || [];

        if (!list.length) box.appendChild(node('p', 'note', T('org.imp.none')));

        for (const f of list) {
            const item = node('div', 'equip-item');
            const head = node('div', 'equip-head');

            head.append(node('span', 'equip-title', f.name), node('span', 'org-kind', clientTitle(f.client)));

            if (f.leaves_the_machine) head.appendChild(node('span', 'org-risk org-risk-high', T('org.int.leaves')));

            item.appendChild(head);

            if (f.scope) item.appendChild(node('p', 'note tiny', T('org.imp.folder', { folder: f.scope })));

            const server = f.server || {};

            if (!f.problem) {
                item.appendChild(node('p', 'note tiny', whereWords({
                    transport: server.transport, url: server.url, command: server.command,
                    network: server.network, leaves_the_machine: f.leaves_the_machine, from: true,
                })));
            }

            if (!f.problem && settingsOf(server)) {
                item.appendChild(node('p', 'note tiny', T('org.imp.settings', { list: settingsOf(server) })));
            }

            // What is kept sealed, by the name the person wrote there: a
            // setting's name, or the header's.
            if (!f.problem && (server.secrets || []).length) {
                const names = server.header ? [server.header] : server.secrets;

                item.appendChild(node('p', 'note tiny', T('org.imp.secrets', { names: names.join(', ') })));
            }

            if (f.problem) {
                const why = named('org.imp.p.' + f.problem, f.problem).replace('{detail}', f.detail || '');

                item.appendChild(node('p', 'note tiny equip-limit', T('org.imp.cannot', { why })));
            }

            const actions = node('div', 'org-actions');

            if (f.imported) {
                item.appendChild(node('p', 'note tiny', T('org.imp.imported', { id: f.imported })));
            } else if (!f.problem) {
                actions.appendChild(button(T('org.imp.import'), () => importFound(f.key, f.print)));
            }

            if (actions.childNodes.length) item.appendChild(actions);

            box.appendChild(item);
        }

        const said = (body.found_files || []).map((f) => {
            const key = 'org.imp.f.' + f.state;

            return named(key, f.state).replace('{client}', clientTitle(f.client)).replace('{n}', countSaid(f.count));
        });

        files.textContent = said.length ? T('org.imp.files', { list: said.join(' · ') }) + ' ' + T('org.imp.watched') : '';
    }

    /* ---------- a task's evidence ---------- */

    // The Tasks view calls this when it opens a task.
    let evidenceOf = null;

    window.pnTaskEvidence = async function (taskID) {
        evidenceOf = taskID;

        const box = el('task-detail-evidence');

        if (!box) return;

        try {
            const body = await get('/api/tasks/' + taskID + '/evidence');
            const rows = body.evidence || [];

            box.textContent = '';
            box.hidden = rows.length === 0;

            if (!rows.length) return;

            box.appendChild(node('h3', 'equip-subhead', T('org.ev.title')));

            for (const e of rows) {
                // The settings as the task found them are for comparing, not
                // for reading: said in a line, never shown as the file.
                if (e.kind === 'settings') {
                    box.appendChild(node('p', 'note tiny', T('org.ev.settings')));
                    continue;
                }

                // Said to its owner in whole sentences already; the subject is
                // what the model was told.
                if (e.kind === 'unread') {
                    box.appendChild(node('p', 'note tiny equip-limit', e.detail || ''));
                    continue;
                }

                // How the work is being done, and every change of who does
                // it, in full: the reasons are the point.
                if (e.kind === 'decision' || e.kind === 'switch' || e.kind === 'install') {
                    const d = node('details', 'equip-decision');
                    d.open = e.kind !== 'install';
                    d.appendChild(node('summary', 'note tiny' + (e.ok || e.kind === 'decision' ? '' : ' equip-limit'),
                        named('org.ev.' + e.kind, e.kind) + ': ' + e.subject));
                    d.appendChild(node('pre', 'proposal-text', e.detail || ''));
                    box.appendChild(d);
                    continue;
                }

                const line = node('p', 'note tiny' + (e.ok ? '' : ' equip-limit'),
                    named('org.ev.' + e.kind, e.kind) + ': ' + e.subject + (e.detail ? ', ' + e.detail.split('\n')[0] : ''));

                box.appendChild(line);
            }
        } catch (err) {
            box.hidden = true;
        }
    };

    /* ---------- how work is done ---------- */

    // An integration nobody has approved is not unusable, only not yet
    // allowed: it is the one reason an integration is listed that way.
    function stateWord(r) {
        if (r.kind === 'integration' && r.state === 'not_supported') return T('org.rs.notApproved');

        return named('org.rs.' + r.state, r.state);
    }

    const gb = 1024 * 1024 * 1024;

    let policy = null;

    function capacity(r) {
        if (!r.usage) return r.kind === 'agent' ? T('org.capacityUnknown') : '';

        const left = r.usage.remaining;
        let text = (left === undefined || left === null) ? T('org.capacityUnknown') : T('org.left', { n: Math.round(left) });

        if (r.usage.resets_at && !r.usage.resets_at.startsWith('0001')) {
            text += T('org.resets', { when: new Date(r.usage.resets_at).toLocaleString(bg() ? 'bg-BG' : 'en-GB') });
        }

        return text;
    }

    function machineLine(m) {
        const ram = m.ram_bytes ? Math.round(m.ram_bytes / gb) + ' GB' : '? GB';
        const parts = [m.os, T('org.m.cores', { cpu: m.cpu, n: m.cores }), ram + ' RAM',
            (m.gpu || []).join(', ') || T('org.m.noGpu'),
            T('org.m.display', { display: m.display }), T('org.m.private', { display: m.virtual_display }),
            m.landlock_abi ? T('org.m.landlock', { abi: m.landlock_abi }) : T('org.m.noLandlock')];

        return parts.join(' · ');
    }

    function showPolicy(p) {
        policy = p;

        el('res-privacy').value = p.privacy;
        el('res-notify').value = p.notify;
        el('res-auto-models').checked = !!p.autonomy.install_local_models;
        el('res-auto-tools').checked = !!p.autonomy.install_tools;
        el('res-max-download').value = (p.budget.max_download_bytes / gb).toFixed(1);
        el('res-min-free').value = Math.round(p.budget.min_free_disk_bytes / gb);
        el('res-budget').value = p.budget.monthly_api_usd;
        el('res-warn').value = p.thresholds.warning;
        el('res-low').value = p.thresholds.low;
        el('res-critical').value = p.thresholds.critical;
    }

    async function resources(refresh) {
        const list = el('res-list');

        if (!list) return;

        el('res-said').textContent = T('org.looking');

        try {
            const body = refresh ? await post('/api/resources/refresh') : await get('/api/resources');

            el('res-machine').textContent = machineLine(body.machine);
            el('res-coding').textContent = T('org.codingNow') + '\n' + body.coding.explained;

            list.textContent = '';

            for (const r of body.resources || []) {
                const row = node('div', 'equip-row');

                row.appendChild(node('span', 'equip-title', r.title));
                row.appendChild(node('span', 'note tiny',
                    [named('org.rk.' + r.kind, r.kind), r.version && 'v' + r.version, stateWord(r), capacity(r),
                        r.plan && T('org.plan', { plan: r.plan })].filter(Boolean).join(' · ')));
                list.appendChild(row);

                if (r.why) list.appendChild(node('p', 'note tiny equip-under', r.why));
            }

            const runs = el('res-runs');
            runs.textContent = '';

            if ((body.runs || []).length) {
                runs.appendChild(node('p', 'note', T('org.recentWork')));

                for (const run of body.runs.slice(0, 10)) {
                    runs.appendChild(node('p', 'note tiny',
                        [run.resource, run.work, run.result, run.failure, run.detail].filter(Boolean).join(' · ')));
                }
            }

            showPolicy(body.policy);
            el('res-said').textContent = '';
        } catch (err) {
            el('res-said').textContent = err.message;
        }
    }

    async function savePolicy() {
        if (!policy) return;

        const p = JSON.parse(JSON.stringify(policy));

        p.privacy = el('res-privacy').value;
        p.notify = el('res-notify').value;
        p.autonomy.install_local_models = el('res-auto-models').checked;
        p.autonomy.install_tools = el('res-auto-tools').checked;
        p.budget.max_download_bytes = Math.round(parseFloat(el('res-max-download').value || '0') * gb);
        p.budget.max_model_bytes = p.budget.max_download_bytes;
        p.budget.min_free_disk_bytes = Math.round(parseFloat(el('res-min-free').value || '0') * gb);
        p.budget.monthly_api_usd = parseFloat(el('res-budget').value || '0');
        p.thresholds.warning = parseFloat(el('res-warn').value);
        p.thresholds.low = parseFloat(el('res-low').value);
        p.thresholds.critical = parseFloat(el('res-critical').value);

        try {
            await post('/api/resources/policy', p);
            el('res-said').textContent = T('org.policySaved');
            resources(false);
        } catch (err) {
            el('res-said').textContent = err.message;
        }
    }

    function load() {
        packages();
        machine();
        integrations();
        resources(false);
    }

    function wire() {
        document.querySelector('.nav-item[data-view="organisation"]')?.addEventListener('click', load);

        el('proj-go')?.addEventListener('click', () => propose(''));
        el('res-refresh')?.addEventListener('click', () => resources(true));
        el('res-save')?.addEventListener('click', savePolicy);
        el('proj-start')?.addEventListener('click', startProject);
        el('proj-decline')?.addEventListener('click', declineProject);

        for (const id of ['proj-request', 'proj-folder']) {
            el(id)?.addEventListener('keydown', (e) => {
                if (e.key === 'Enter') { e.preventDefault(); propose(''); }
            });
        }

        // Said again in the other language.
        window.addEventListener('pn-language', () => {
            load();

            if (project && !el('proj-proposal').hidden) showProject(project);
            if (evidenceOf !== null && el('task-detail-evidence') && !el('task-detail-evidence').hidden) {
                window.pnTaskEvidence(evidenceOf);
            }
        });

        load();
    }

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', wire);
    } else {
        wire();
    }
})();
