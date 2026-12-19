/*
 * The worker behind the page of a paired phone kept as an app.
 *
 * It keeps nothing of the brain. Every answer of the assistant is read
 * from the computer each time (the brain is sealed on its disk, and a
 * phone's cache is not), so what this keeps is four files with no word
 * of anybody's in them: the page shown when the computer cannot be
 * reached, its script and the two pictures it uses. Scripts and styles are kept by
 * the browser itself, each under an address that carries what is in it.
 *
 * What it does: answers a page asked for while the computer is out of
 * reach with that one page (and hands that page its own kept files),
 * instead of the browser's own error; and
 * brings the app forward when a notice is pressed. The notices themselves
 * are shown by the page (companion.js), while it is open or behind
 * another app: nothing is pushed through anybody's server.
 */
// The name ends in the first letters of the hash of the kept files (a
// test says what to write here when one of them changes): a phone takes a
// new worker only when this file changes, and with the new name it keeps
// the new files and lets go of the old.
const KEPT = 'pn-assistant-shell-cc3124a4';
const SHELL = ['/offline.html', '/js/offline.js', '/favicon.svg', '/icons/app-192.png'];

self.addEventListener('install', (event) => {
    // From the computer itself, not from what the browser kept of an older version.
    const fresh = SHELL.map((path) => new Request(path, { cache: 'reload' }));

    event.waitUntil(caches.open(KEPT).then((cache) => cache.addAll(fresh)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', (event) => {
    event.waitUntil(
        caches.keys()
            .then((names) => Promise.all(names.filter((name) => name !== KEPT).map((name) => caches.delete(name))))
            .then(() => self.clients.claim()),
    );
});

self.addEventListener('fetch', (event) => {
    const request = event.request;
    const url = new URL(request.url);

    // The out-of-reach page's own files, from what was kept: they are
    // asked for exactly when the computer cannot hand them over.
    if (request.method === 'GET' && url.origin === self.location.origin && SHELL.includes(url.pathname)) {
        event.respondWith(caches.match(url.pathname).then((kept) => kept || fetch(request)));

        return;
    }

    // Besides those, only a page being opened. Everything else goes to
    // the computer as it always did, and fails as it always did when the
    // computer is away.
    if (request.mode !== 'navigate') return;

    event.respondWith(
        fetch(request).catch(() => caches.match('/offline.html').then((page) => page || Response.error())),
    );
});

self.addEventListener('notificationclick', (event) => {
    event.notification.close();

    event.waitUntil(
        self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((open) => {
            for (const client of open) {
                if ('focus' in client) return client.focus();
            }

            return self.clients.openWindow ? self.clients.openWindow('/') : undefined;
        }),
    );
});
