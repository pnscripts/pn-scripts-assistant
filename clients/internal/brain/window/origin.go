package window

import (
	"net/url"
	"strings"
)

/*
 * sameOrigin says whether two addresses are the same scheme, host and port.
 *
 * The window shows the assistant's own pages and nothing else: it has no
 * address bar, so a page that moved it to another site — a link without a
 * handler, a dropped file, "location = …" written by something it displayed —
 * would look exactly like the assistant. Navigation to anything but the
 * address the program itself opened is cancelled (Windows: NavigationStarting;
 * found by the 1.0 security review), and web addresses go to the browser.
 */
func sameOrigin(a, b string) bool {
	ua, err := url.Parse(a)
	if err != nil || ua.Host == "" {
		return false
	}

	ub, err := url.Parse(b)
	if err != nil || ub.Host == "" {
		return false
	}

	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

/*
 * staysHere says whether target is an address of the program's own: the
 * same scheme, host and port as one the program itself opened.
 *
 * More than one, because the program can move its own window
 * (OpenWithNavigation) and opens several one after another: setup, the unlock
 * page and the brain each have a port of their own. A blob: address made by a page of the program's (a file it offers to
 * save) carries that page's address inside it and counts as that page's.
 * Nothing else does: not about:blank, not a file, not data:, not another
 * port of this computer.
 */
func staysHere(own []string, target string) bool {
	if rest, ok := strings.CutPrefix(target, "blob:"); ok {
		target = rest
	}

	for _, mine := range own {
		if sameOrigin(mine, target) {
			return true
		}
	}

	return false
}

// isWeb says whether an address is one a browser opens: http or https.
func isWeb(target string) bool {
	u, err := url.Parse(target)

	return err == nil && u.Host != "" && (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https"))
}
