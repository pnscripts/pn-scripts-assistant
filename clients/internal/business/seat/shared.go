package seat

import (
	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * The shared library, from one seat: what is in it, adding to it, taking
 * out of it, and bringing it into the brain. All of it needs the folder
 * and a believed office: while the office is held or its licence is over
 * nothing is taken from the library and nothing is added, and what was
 * brought into the brain before stays as it is.
 */

// Item is something in the library, as a page lists it.
type Item struct {
	library.Entry

	ByName string `json:"by_name"`

	// MayRemove is whether this seat may take it out: its publisher, or
	// an admin.
	MayRemove bool `json:"may_remove"`
}

func items(shelf library.Shelf, roster []office.Seat, me office.Seat) []Item {
	out := []Item{}

	for _, e := range shelf.Items {
		out = append(out, Item{Entry: e, ByName: nameOf(roster, e.By), MayRemove: e.By == me.Seat || me.Role == office.Admin})
	}

	return out
}

/*
 * Library is what the shared library holds now, as this seat believes it,
 * and the entry files in the folder that were not believed. When the
 * folder is away the list as it was last read is given with the error.
 */
func (k *Keeper) Library() ([]Item, []library.Refused, error) {
	k.mu.Lock()
	k.load()

	m, me, err := k.ready()
	last := append([]Item{}, k.shelf...)

	var folder string
	if k.st != nil {
		folder = k.st.Folder
	}

	k.mu.Unlock()

	if err != nil {
		return last, []library.Refused{}, err
	}

	var shelf library.Shelf

	if err := k.within(k.longWait(), func() (err error) {
		shelf, err = library.Read(folder, m.Roster, nil)

		return err
	}); err != nil {
		return last, []library.Refused{}, err
	}

	list := items(shelf, m.Roster, me)

	k.mu.Lock()
	k.shelf = list
	k.mu.Unlock()

	if shelf.Refused == nil {
		shelf.Refused = []library.Refused{}
	}

	return list, shelf.Refused, nil
}

// MayPublish is whether this seat may add to the library now.
func (k *Keeper) MayPublish() bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	k.load()

	_, me, err := k.ready()

	return err == nil && (me.Publishes || me.Role == office.Admin)
}

/*
 * Publish adds one file to the library: a document, or the text of one
 * skill. For a seat that may publish (admins always may); every other
 * seat checks that again by itself when it reads the entry.
 */
func (k *Keeper) Publish(kind library.Kind, name string, data []byte) (library.Entry, error) {
	k.mu.Lock()
	k.load()

	_, me, err := k.ready()
	if err != nil {
		k.mu.Unlock()

		return library.Entry{}, err
	}

	if !me.Publishes && me.Role != office.Admin {
		k.mu.Unlock()

		return library.Entry{}, refuse(MayNotPublish, "this seat may not add to the shared library")
	}

	folder, key, now := k.st.Folder, k.seatKey(), k.now()
	k.mu.Unlock()

	var entry library.Entry

	if err := k.within(k.longWait(), func() (err error) {
		if err := office.Reachable(folder); err != nil {
			return err
		}

		entry, err = library.Publish(folder, kind, name, data, me.Seat, key, now)

		return err
	}); err != nil {
		return library.Entry{}, err
	}

	k.mu.Lock()

	if k.st != nil {
		k.note(audit.Library, "published", "done", "Published the "+string(entry.Kind)+" "+entry.Name+" to the shared library", now)
		_ = k.save()
	}

	k.mu.Unlock()

	return entry, nil
}

/*
 * RemoveEntry takes the item with this entry id out of the library, by a
 * signed removal. Believed by the others only from its publisher or an
 * admin, and refused here for anybody else.
 */
func (k *Keeper) RemoveEntry(id string) error {
	k.mu.Lock()
	k.load()

	m, me, err := k.ready()
	if err != nil {
		k.mu.Unlock()

		return err
	}

	folder, key, now := k.st.Folder, k.seatKey(), k.now()
	k.mu.Unlock()

	var gone library.Entry

	if err := k.within(k.longWait(), func() error {
		shelf, err := library.Read(folder, m.Roster, nil)
		if err != nil {
			return err
		}

		for _, e := range shelf.Items {
			if e.ID != id {
				continue
			}

			if e.By != me.Seat && me.Role != office.Admin {
				return refuse(library.NotYours, "only its publisher or an admin takes that out of the library")
			}

			gone = e

			_, err := library.Remove(folder, e, me.Seat, key, now)

			return err
		}

		return refuse(NoEntry, "nothing in the library has that id")
	}); err != nil {
		return err
	}

	k.mu.Lock()

	if k.st != nil {
		k.note(audit.Library, "removed", "done", "Removed the "+string(gone.Kind)+" "+gone.Name+" from the shared library", now)
		_ = k.save()
	}

	k.mu.Unlock()

	return nil
}

// Mirrored is what one look at the library changed in the brain.
type Mirrored struct {
	Added   []string          `json:"added"`   // inside the mirror, with forward slashes
	Removed []string          `json:"removed"` // the same
	Refused []library.Refused `json:"refused"`
}

// Changed reports whether anything was brought in or taken out.
func (m Mirrored) Changed() bool { return len(m.Added)+len(m.Removed) > 0 }

/*
 * Mirror brings the believed library into the folder into, inside the
 * brain: what joined the library is copied (each file checked against its
 * signed entry on the way), what left it is removed. Not done, and nothing
 * touched, while the office is held, over or away.
 */
func (k *Keeper) Mirror(into string) (Mirrored, error) {
	k.mu.Lock()
	k.load()

	m, _, err := k.ready()

	var folder string
	if k.st != nil {
		folder = k.st.Folder
	}

	mkdir := k.Mkdir
	k.mu.Unlock()

	if err != nil {
		return Mirrored{}, err
	}

	var (
		done Mirrored
		plan library.Plan
	)

	err = k.within(k.longWait(), func() (err error) {
		if err := office.Reachable(folder); err != nil {
			return err
		}

		if plan, err = library.Mirror(folder, m.Roster, into); err != nil || plan.Empty() {
			return err
		}

		if mkdir == nil {
			return plan.Apply()
		}

		return plan.ApplyWith(mkdir)
	})

	done.Refused = plan.Refused

	if err != nil && Why(err) != Failed {
		return done, err
	}

	// A file that could not be brought over is tried again at the next
	// look; what was done is still said.
	for _, c := range plan.Add {
		done.Added = append(done.Added, c.To)
	}

	done.Removed = plan.Remove

	return done, err
}
