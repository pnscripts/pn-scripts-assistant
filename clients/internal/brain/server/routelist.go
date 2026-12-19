package server

import "net/http"

/*
 * routeList is the server's mux, and the list of what was registered on
 * it: every pattern, in the order it was added, whichever file added it.
 *
 * The standard mux does not say what it serves. The tests that hold a
 * family of routes to a rule (every route of an office answers only the
 * window on this computer) used to read the text of one source file for
 * the registrations, so a route added from another file, or by another
 * spelling, was not seen by them. Now they read this list: there is no
 * other way to register a route on the server.
 */
type routeList struct {
	*http.ServeMux

	patterns []string
}

func newRouteList() *routeList { return &routeList{ServeMux: http.NewServeMux()} }

func (r *routeList) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	r.patterns = append(r.patterns, pattern)
	r.ServeMux.HandleFunc(pattern, handler)
}

func (r *routeList) Handle(pattern string, handler http.Handler) {
	r.patterns = append(r.patterns, pattern)
	r.ServeMux.Handle(pattern, handler)
}

// Routes is every pattern registered, in order.
func (r *routeList) Routes() []string { return append([]string{}, r.patterns...) }
