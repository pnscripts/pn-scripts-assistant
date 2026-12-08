package server

import (
	"net/http"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/tunnel"
)

/*
 * handlePreferences is the Settings screen (interface 2.0, step 9;
 * brain/settingsscreen.go, assets/js/prefs.js): the model cards, privacy and
 * how much it asks, the voice, and the paired devices with how far it is
 * reached. Reading only. Every change goes to the route that already guards
 * it: what widens (privacy opened, asking less) is the window's own there,
 * narrowing stays open (ADR 0009, decisions 7, 10 and 11).
 *
 * Read by the window, by a program here (no more than /api/status,
 * /api/models, /api/paired and /api/permissions already say; the pairing
 * code is not here) and by a paired device. A device elsewhere is told
 * which device it is and is not given the others.
 *
 * Not under /api/settings: that prefix is a decision (atTheDeskOnly), so a
 * device that only talks and watches could not read its own screen.
 */
func (s *Server) handlePreferences(w http.ResponseWriter, r *http.Request) {
	screen := s.brain.SettingsNow(r.Context())
	cfg := s.brain.Settings()
	who := s.whoIsAsking(r)

	phone := brain.PhoneWords{Devices: []brain.PhoneDevice{}, Reach: config.ReachHere}

	if cfg.OpenToNetwork() {
		phone.Reach = config.ReachNetwork
	}

	if t, err := tunnel.Load(s.brain.Root); err == nil && t.Started() {
		phone.Outside = true
	}

	if s.paired != nil {
		for _, d := range s.paired.List() {
			if !who.Here && d.ID != who.Device.ID {
				continue
			}

			phone.Devices = append(phone.Devices, brain.PhoneDevice{
				ID: d.ID, Name: d.Name, Full: d.Can == pair.Full, Paired: stamp(d.Paired), Seen: stamp(d.LastSeen),
			})
		}
	}

	screen.Phone = &phone

	for i := range screen.Models {
		c := &screen.Models[i]

		if !c.Installed {
			c.Pulling, c.PullFailed = s.pulls.state(c.Name)
		}
	}

	if who.Known {
		screen.Me = &brain.ThisDevice{ID: who.Device.ID, Name: who.Device.Name, Full: who.Device.Can == pair.Full}
	}

	ok(w, screen)
}

// stamp is a moment as the page reads it, empty for one that never was.
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}

	return t.UTC().Format(time.RFC3339)
}

/*
 * pulls are the model downloads this server started: which are under way
 * and which did not finish. Before this a download that failed was only
 * written to the log, and a screen that had shown it as coming had no way
 * to learn otherwise (review of step 9).
 */
type pulls struct {
	mu     sync.Mutex
	coming map[string]bool
	failed map[string]bool
}

// begin marks a download as under way; false when it already is.
func (p *pulls) begin(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.coming[name] {
		return false
	}

	if p.coming == nil {
		p.coming, p.failed = map[string]bool{}, map[string]bool{}
	}

	p.coming[name] = true
	delete(p.failed, name)

	return true
}

func (p *pulls) end(name string, failed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	delete(p.coming, name)

	if failed {
		p.failed[name] = true
	}
}

func (p *pulls) state(name string) (coming, failed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.coming[name], p.failed[name]
}
