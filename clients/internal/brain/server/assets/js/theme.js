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

    window.pnTheme = { get: () => choice, applied, set };
})();
