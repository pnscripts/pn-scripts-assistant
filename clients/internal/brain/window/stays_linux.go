//go:build linux && cgo

package window

import "C"

import "sync"

/*
 * The window stays on the addresses the program opened (Linux).
 *
 * WebKit asks before every move of the page: a link, a form, a script
 * setting location, a refresh, a new window. Until 2.0.2 nothing answered,
 * so the default did, and the default is yes: anything the page showed
 * could take the window to another site, where, with no address bar above
 * it, a page looks like the program. Windows had the rule since the 1.0
 * security review (NavigationStarting); this is the same rule here, found
 * missing by the advisory sweep.
 *
 * An address of the program's own goes on as before. Anything else is
 * refused, and a web address that a person pressed goes to the system's
 * browser, where it has an address bar. One that no one pressed (a script,
 * a refresh) goes nowhere: opening a browser on an address chosen by what
 * the page happened to show is the same fault one step along.
 */
var (
	ownMu sync.Mutex
	own   []string
)

// noteOwn records an address the program itself is about to show.
func noteOwn(url string) {
	ownMu.Lock()
	defer ownMu.Unlock()

	for _, known := range own {
		if known == url {
			return
		}
	}

	own = append(own, url)
}

//export pnassistantStays
func pnassistantStays(uri *C.char, pressed C.int) C.int {
	target := C.GoString(uri)

	ownMu.Lock()
	mine := append([]string(nil), own...)
	ownMu.Unlock()

	if staysHere(mine, target) {
		return 1
	}

	if pressed != 0 && isWeb(target) {
		go openOutside(target)
	}

	return 0
}
