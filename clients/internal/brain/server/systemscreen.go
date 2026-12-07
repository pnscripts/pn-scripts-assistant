package server

import "net/http"

/*
 * handleSystem is the System screen (interface 2.0, step 8;
 * brain/systemscreen.go, assets/js/system.js): the groups of tools with the
 * profiles that switch them on, the connections with other programs in one
 * state each, and which model does which kind of work. Read by the window,
 * by a program here (no more than /api/extras, /api/profiles and
 * /api/integrations already say) and by a paired device, which switches
 * nothing (desk.go, guard.go).
 */
func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	ok(w, s.brain.SystemNow(r.Context()))
}
