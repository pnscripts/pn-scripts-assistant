/*
 * The clock of a phone's notices (companion.js). A worker of its own,
 * because the page's timers rest while the page is not looked at
 * (pace.js), and that is when a notice is wanted. Started only on a
 * paired phone with notices turned on; it reads nothing and knows nothing.
 */
let timer = 0;

self.onmessage = (event) => {
    const every = Number(event.data) || 0;

    if (timer) clearInterval(timer);

    timer = every > 0 ? setInterval(() => self.postMessage(0), every) : 0;
};
