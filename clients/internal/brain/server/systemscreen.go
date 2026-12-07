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
	screen := s.brain.SystemNow(r.Context())

	/*
	 * A device elsewhere switches nothing here (guard.go), so it is not
	 * given what a yes or a bringing in is posted with, nor what a waiting
	 * connection would run (review of step 8): what is on, and its state.
	 */
	if !s.whoIsAsking(r).Here {
		for i := range screen.Connections {
			c := &screen.Connections[i]
			c.Transport, c.URL, c.Command, c.Network, c.Settings, c.Secrets, c.Agents = "", "", nil, false, nil, nil, nil
			c.Shown, c.Key, c.Print, c.Missing, c.Problem = "", "", "", "", ""
		}
	}

	ok(w, screen)
}
