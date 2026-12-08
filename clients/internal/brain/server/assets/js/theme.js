/*
 * Light, dark, or as the system says (interface 2.0, 06.12.2026).
 *
 * Chosen per device and kept in that device's own storage: the computer's
 * window and a paired phone may want different ones, and nothing about a
 * colour needs the assistant to hear of it. Run in the head, before the body
 * is drawn, so the first frame already has the right colours.
 *
 * "system" follows the device's own setting, also when it changes while the
 * window is open. Both themes carry the same light effects (the glow behind
 * the page, the lit edges); only the colours change.
 */
(function () {
    const KEY = 'pn-theme';
    const CHOICES = ['light', 'dark', 'system'];
    const root = document.documentElement;
    const query = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;

    function stored() {
        try {
            const said = window.localStorage.getItem(KEY);

            return CHOICES.includes(said) ? said : 'system';
        } catch {
            return 'system';
        }
    }

    let choice = stored();

    function applied() {
        if (choice !== 'system') return choice;

        return query && query.matches ? 'dark' : 'light';
    }

    function apply() {
        root.dataset.theme = applied();
        root.dataset.themeChosen = choice;

        for (const button of document.querySelectorAll('[data-theme-choice]')) {
            button.setAttribute('aria-pressed', String(button.dataset.themeChoice === choice));
        }
    }

    function set(next) {
        if (!CHOICES.includes(next)) return false;

        choice = next;

        try {
            window.localStorage.setItem(KEY, next);
        } catch {
            // Storage refused (a private window): the choice holds until the
            // page is closed, and the page still works.
        }

        apply();
        window.dispatchEvent(new CustomEvent('pn-theme', { detail: { choice, theme: applied() } }));

        return true;
    }

    if (query) {
        // The system changed while the page is open: the page is told too,
        // so what script draws (the status colours) follows at once.
        const follow = () => {
            if (choice !== 'system') return;

            apply();
            window.dispatchEvent(new CustomEvent('pn-theme', { detail: { choice, theme: applied() } }));
        };

        if (query.addEventListener) query.addEventListener('change', follow);
        else if (query.addListener) query.addListener(follow);
    }

    // Every button that names a choice, wherever it is (Settings, the menu).
    document.addEventListener('click', (e) => {
        const button = e.target && e.target.closest ? e.target.closest('button[data-theme-choice]') : null;

        if (button) set(button.dataset.themeChoice);
    });

    apply();

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', apply);

    /*
     * How large everything is drawn, on this device (Settings, interface
     * 2.0 step 9): normal, large or very large, kept like the theme. The
     * whole page is enlarged, words and what is pressed alike (console.css,
     * :root[data-text]): the page's sizes are in pixels, so the words alone
     * cannot be.
     */
    const TEXT_KEY = 'pn-text';
    const SIZES = ['normal', 'large', 'larger'];

    let size = 'normal';

    try {
        const said = window.localStorage.getItem(TEXT_KEY);

        if (SIZES.includes(said)) size = said;
    } catch {
        // Normal stands.
    }

    function applySize() {
        root.dataset.text = size;

        for (const button of document.querySelectorAll('[data-text-choice]')) {
            button.setAttribute('aria-pressed', String(button.dataset.textChoice === size));
        }
    }

    function setSize(next) {
        if (!SIZES.includes(next)) return false;

        size = next;

        try {
            window.localStorage.setItem(TEXT_KEY, next);
        } catch {
            // Holds until the page is closed.
        }

        applySize();

        return true;
    }

    document.addEventListener('click', (e) => {
        const button = e.target && e.target.closest ? e.target.closest('button[data-text-choice]') : null;

        if (button) setSize(button.dataset.textChoice);
    });

    applySize();

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', applySize);

    window.pnTheme = { get: () => choice, applied, set, text: () => size, setText: setSize };
})();
