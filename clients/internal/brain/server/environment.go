package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/environs"
)

/*
 * What is on this machine, for the page that shows it.
 *
 * The same reading the model is given, so that what the assistant says it can
 * do and what the interface shows cannot disagree — two accounts of one
 * machine is how a program starts contradicting itself.
 *
 * And the one setting in this program that takes a capability away. Everything
 * found is available; this is a list of exceptions, empty on every brain until
 * somebody writes in it. That is the whole of the permission model for
 * capabilities: not a switch per thing, a short list of the things somebody
 * would rather it left alone.
 */
func (s *Server) handleEnvironment(w http.ResponseWriter, r *http.Request) {
	ctx, stop := context.WithTimeout(r.Context(), environs.HowLongToAsk*3)
	defer stop()

	/*
	 * The reading that is already taken, unless the page asks for a new one.
	 *
	 * Reading the machine is a second or more — thirty programs, each asked
	 * what it is — and the page opens this panel every time somebody visits
	 * the System tab. Doing it on every visit made the list arrive after the
	 * panel, which is the one way a list of what is here can be worse than
	 * no list: it looks like nothing is here.
	 *
	 * "Look again" is a button, and switching something off takes a new
	 * reading anyway.
	 */
	things := s.brain.World().All(ctx)

	if r.URL.Query().Get("again") != "" {
		things = s.brain.World().Again(ctx)
	}

	off := map[string]bool{}

	for _, id := range s.brain.Cfg.TurnedOff {
		off[strings.TrimSpace(id)] = true
	}

	type shown struct {
		ID      string `json:"id"`
		Kind    string `json:"kind"`
		Title   string `json:"title"`
		State   string `json:"state"`
		Version string `json:"version,omitempty"`
		Path    string `json:"path,omitempty"`
		Why     string `json:"why,omitempty"`
		Needs   string `json:"needs,omitempty"`
		Local   bool   `json:"local"`
		Off     bool   `json:"off"`

		// The same in the page's language (i18n.js 'sys.env.*'): keys for
		// the title, what it needs and why, and the values they name.
		envSaid
	}

	out := make([]shown, 0, len(things))

	for _, thing := range things {
		out = append(out, shown{
			ID: thing.ID, Kind: string(thing.Kind), Title: thing.Title,
			State: string(thing.State), Version: thing.Version, Path: thing.Path,
			Why: thing.Why, Needs: thing.Needs, Local: thing.Local,
			Off: off[thing.ID], envSaid: envWords(thing),
		})
	}

	/*
	 * Something switched off that is no longer on the machine is still shown
	 * as switched off, so it can be switched back on.
	 *
	 * Otherwise uninstalling something would strand the decision about it:
	 * invisible in the list, still in the settings, and still taking effect
	 * the day it was installed again.
	 */
	for id := range off {
		if !known(things, id) {
			out = append(out, shown{ID: id, Title: id, State: string(environs.Unknown), Off: true})
		}
	}

	ok(w, map[string]any{"things": out, "off": s.brain.Cfg.TurnedOff})
}

/*
 * handleEnvironmentOff switches one thing off, or back on.
 *
 * By id, one at a time, because that is how somebody decides it: they are
 * looking at a list and they mean this one. Saved to the settings file, so it
 * survives a restart — which the first version of this did not, and a setting
 * that forgets is worse than none.
 */
func (s *Server) handleEnvironmentOff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID  string `json:"id"`
		Off bool   `json:"off"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "that could not be read: "+err.Error())

		return
	}

	id := strings.TrimSpace(body.ID)

	if id == "" {
		fail(w, http.StatusBadRequest, "say which one")

		return
	}

	// A name, not a list and not lines: the settings file keeps these on
	// one line with commas between them.
	// And short: they all share one line of that file, and a line too long
	// to read back would keep the program from starting.
	if len(id) > 128 || strings.ContainsFunc(id, func(r rune) bool { return r == ',' || unicode.IsControl(r) }) {
		fail(w, http.StatusBadRequest, "that is not the name of one thing")

		return
	}

	/*
	 * Off is anybody's who reaches this: it only takes away. Back on is
	 * the window's own (ADR 0009, decision 11): what a person switched off
	 * here is a tool the assistant no longer has, or a part of the machine
	 * it no longer uses, and before this any program on this computer, and
	 * a device paired with every right, put it back with one post. Looked
	 * at under the lock the change is made under, by the name as the list
	 * is read (letters of either case, spaces around it), so no other
	 * spelling of a name that is off passes as "nothing to switch on".
	 */
	window := s.mayWiden(r)

	// A new list, made under the brain's lock (1.6.0): the old one is the
	// settings in use until the save succeeds.
	cfg, err := s.brain.ChangeConfigChecked(func(cfg *config.Config) error {
		kept := make([]string, 0, len(cfg.TurnedOff)+1)

		for _, each := range cfg.TurnedOff {
			if !strings.EqualFold(strings.TrimSpace(each), id) {
				kept = append(kept, each)
			}
		}

		if body.Off {
			kept = append(kept, id)
		} else if !window && len(kept) != len(cfg.TurnedOff) {
			return brain.ErrWidensFreedom
		}

		cfg.TurnedOff = kept

		return nil
	})
	if errors.Is(err, brain.ErrWidensFreedom) {
		s.windowWidens(w, r)

		return
	}

	if err != nil {
		fail(w, http.StatusInternalServerError, "that could not be saved: "+err.Error())

		return
	}

	// Read the machine again, so the answer already reflects the decision
	// rather than the page having to ask twice.
	ctx, stop := context.WithTimeout(r.Context(), environs.HowLongToAsk*3)
	defer stop()

	s.brain.World().Again(ctx)

	ok(w, map[string]any{"off": cfg.TurnedOff})
}

func known(things []environs.Thing, id string) bool {
	for _, thing := range things {
		if thing.ID == id {
			return true
		}
	}

	return false
}

// envSaid is a thing on the machine as the page says it in its language.
type envSaid struct {
	TitleKey string         `json:"title_key,omitempty"`
	NeedsKey string         `json:"needs_key,omitempty"`
	WhyKey   string         `json:"why_key,omitempty"`
	Vars     map[string]any `json:"vars,omitempty"`
}

// A command to type reads the same in every language.
var envCommand = regexp.MustCompile(`^(sudo apt install|npm install) [^,;]+$`)

/*
 * envWords gives a thing on the machine its keys in i18n.js, so a Bulgarian
 * page does not show what it needs and why in English.
 *
 * The English stays beside them: it is what the model is given, and what the
 * page falls back to for a reason it has no words for.
 */
func envWords(thing environs.Thing) envSaid {
	said := envSaid{Vars: map[string]any{}}
	id := envKeyID(thing.ID)

	switch {
	case strings.HasPrefix(thing.ID, "ability:"):
		said.TitleKey = "sys.env.title." + id
		if thing.Needs != "" {
			said.NeedsKey = "sys.env.needs." + id
		}

		if thing.Why != "" {
			said.WhyKey = "sys.env.why." + id
		}

	case strings.HasPrefix(thing.ID, "service:"):
		said.Vars["name"] = thing.Title

		switch {
		case strings.HasPrefix(thing.Needs, "a key for "):
			said.NeedsKey = "sys.env.needs.serviceKey"
		case strings.HasPrefix(thing.Needs, "privacy is set"):
			said.NeedsKey = "sys.env.needs.servicePrivate"
		}

	default:
		if thing.Needs != "" && !envCommand.MatchString(thing.Needs) {
			said.NeedsKey = "sys.env.needs." + id
		}
	}

	// Why something found is unusable, as programs.find says it.
	if m := envNotExecutable.FindStringSubmatch(thing.Why); m != nil {
		said.WhyKey, said.Vars["at"] = "sys.env.why.notExecutable", m[1]
	} else if m := envUnreadable.FindStringSubmatch(thing.Why); m != nil {
		said.WhyKey, said.Vars["at"] = "sys.env.why.unreadable", m[1]
	}

	if len(said.Vars) == 0 {
		said.Vars = nil
	}

	return said
}

var (
	envNotExecutable = regexp.MustCompile(`^it is at (.+) and is not executable: chmod \+x `)
	envUnreadable    = regexp.MustCompile(`^it may be at (.+), which this user may not read$`)
)

// envKeyID is an id as a part of a key: letters and digits only.
func envKeyID(id string) string {
	if _, after, found := strings.Cut(id, ":"); found {
		id = after
	}

	return regexp.MustCompile(`[^a-zA-Z0-9]+`).ReplaceAllString(id, "_")
}
