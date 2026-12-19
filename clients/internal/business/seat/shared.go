package seat

import (
	"os"
	"time"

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

// retryBad is how long the file of an entry that was not what the entry
// says is left alone before it is read again: somebody may have put the
// right file back, and a 50 MB file is not read at every look to find out.
const retryBad = 10 * time.Minute

/*
 * reading is how this seat reads the library now: with what it remembers,
 * and without opening a file (the bringing over checks each file as it
 * reads it, once). Called with mu held and a state.
 */
func (k *Keeper) reading() library.Reading {
	known := library.Memory{}

	for p, e := range k.st.Shelf {
		known[p] = e
	}

	bad := map[string]bool{}

	for id, at := range k.badFiles {
		if time.Since(at) < retryBad {
			bad[id] = true
		}
	}

	return library.Reading{Unchecked: true, Known: known, Bad: func(e library.Entry) bool { return bad[e.ID] }}
}

// learned remembers the newest entries of a reading, with the state. Its
// own lock.
func (k *Keeper) learned(folder string, newest library.Memory, brought ...library.Entry) {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.st == nil || k.st.Folder != folder {
		return
	}

	if k.st.Shelf == nil {
		k.st.Shelf = library.Memory{}
	}

	moved := false

	for _, e := range newest {
		moved = k.st.Shelf.Take(e) || moved
	}

	for _, e := range brought {
		moved = k.st.Shelf.Take(e) || moved
	}

	if moved {
		_ = k.save()
	}
}

/*
 * Library is what the shared library holds now, as this seat believes it,
 * and the entry files in the folder that were not believed. When the
 * folder is away the list as it was last read is given with the error.
 *
 * The entries are read, not the files: whether a file is what its entry
 * says is checked when it is brought into this brain, and an entry whose
 * file failed then is listed among the refused.
 */
func (k *Keeper) Library() ([]Item, []library.Refused, error) {
	k.mu.Lock()
	k.load()

	m, me, err := k.ready()
	last := append([]Item{}, k.shelf...)

	var (
		folder string
		how    library.Reading
	)

	if k.st != nil {
		folder, how = k.st.Folder, k.reading()
	}

	k.mu.Unlock()

	if err != nil {
		return last, []library.Refused{}, err
	}

	shelf, err := stepIn(k, k.wait(), func() (library.Shelf, error) {
		if err := k.reach(folder); err != nil {
			return library.Shelf{}, err
		}

		return library.ReadWith(folder, m.Roster, how)
	}, nil)
	if err != nil {
		return last, []library.Refused{}, err
	}

	k.learned(folder, shelf.Newest)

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
 *
 * A name that is one place with a name already in the library under
 * another spelling (library.Fold) is refused (library.NameClash): the
 * same name again replaces what is there, as before.
 *
 * The file goes over a piece at a time in the lane of large files
 * (carry), so a document of 50 MB over a slow share is given as long as
 * it keeps going and holds up no look at the folder.
 */
func (k *Keeper) Publish(kind library.Kind, name string, data []byte) (library.Entry, error) {
	k.mu.Lock()
	k.load()

	m, me, err := k.ready()
	if err != nil {
		k.mu.Unlock()

		return library.Entry{}, err
	}

	if !me.Publishes && me.Role != office.Admin {
		k.mu.Unlock()

		return library.Entry{}, refuse(MayNotPublish, "this seat may not add to the shared library")
	}

	folder, key, now, how := k.st.Folder, k.seatKey(), k.now(), k.reading()
	k.mu.Unlock()

	clean, err := library.CleanName(name)
	if err != nil {
		return library.Entry{}, err
	}

	if _, err := stepIn(k, k.wait(), func() (struct{}, error) {
		if err := k.reach(folder); err != nil {
			return struct{}{}, err
		}

		shelf, err := library.ReadWith(folder, m.Roster, how)
		if err != nil {
			return struct{}{}, err
		}

		for _, e := range shelf.Items {
			if e.Kind == kind && e.Name != clean && library.Fold(e.Name) == library.Fold(clean) {
				return struct{}{}, &library.Refusal{Key: library.NameClash, What: "the library holds " + e.Name + ", which a disk may keep as the same file as " + clean}
			}
		}

		return struct{}{}, nil
	}, nil); err != nil {
		return library.Entry{}, err
	}

	var entry library.Entry

	got := make(chan library.Entry, 1)

	// landed is what follows a publication that is in the folder:
	// remembered here, and written in this seat's log.
	landed := func(entry library.Entry) {
		k.learned(folder, nil, entry)

		k.mu.Lock()

		if k.st != nil && k.st.Folder == folder {
			k.note(audit.Library, "published", "done", "Published the "+string(entry.Kind)+" "+entry.Name+" to the shared library", now)
			_ = k.save()
		}

		k.mu.Unlock()
	}

	if err := k.carry(clean, int64(len(data)), func(tick func(n int64)) error {
		if err := k.reach(folder); err != nil {
			return err
		}

		e, err := library.PublishIn(folder, kind, clean, data, me.Seat, key, now, tick)
		if err == nil {
			got <- e
		}

		return err
	}, func(err error) {
		// It landed after "away" was said: the entry is in the folder,
		// signed and listed, so it is taken up like every other late
		// write, and not left out of the publisher's log.
		if err == nil {
			landed(<-got)
		}
	}); err != nil {
		return library.Entry{}, err
	}

	entry = <-got

	landed(entry)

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

	folder, key, now, how := k.st.Folder, k.seatKey(), k.now(), k.reading()
	k.mu.Unlock()

	type removed struct{ was, removal library.Entry }

	got, err := stepIn(k, k.wait(), func() (removed, error) {
		if err := k.reach(folder); err != nil {
			return removed{}, err
		}

		shelf, err := library.ReadWith(folder, m.Roster, how)
		if err != nil {
			return removed{}, err
		}

		for _, e := range shelf.Items {
			if e.ID != id {
				continue
			}

			if e.By != me.Seat && me.Role != office.Admin {
				return removed{}, refuse(library.NotYours, "only its publisher or an admin takes that out of the library")
			}

			r, err := library.Remove(folder, e, me.Seat, key, now)

			return removed{e, r}, err
		}

		return removed{}, refuse(NoEntry, "nothing in the library has that id")
	}, nil)
	if err != nil {
		return err
	}

	gone := got.was

	k.learned(folder, nil, got.removal)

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
 *
 * In two parts. A short step reads the entries, works out what to do and
 * removes what left: nothing large. Then each new file comes over by
 * itself, a piece at a time, in the lane of large files (carry): read
 * ONCE, hashed as it is written beside its place, and put there only when
 * it is what its entry says. A 50 MB document over a slow share is given
 * as long as it keeps coming, and every other step in the folder goes on
 * meanwhile. One mirror at a time: a second call while one is at work
 * changes nothing and says so by changing nothing.
 */
func (k *Keeper) Mirror(into string) (Mirrored, error) {
	if !k.mirroring.TryLock() {
		return Mirrored{}, nil
	}
	defer k.mirroring.Unlock()

	k.mu.Lock()
	k.load()

	m, _, err := k.ready()

	var (
		folder string
		how    library.Reading
	)

	if k.st != nil {
		folder, how = k.st.Folder, k.reading()
	}

	mkdir := k.Mkdir
	k.mu.Unlock()

	if err != nil {
		return Mirrored{}, err
	}

	if mkdir == nil {
		mkdir = func(dir string) error { return os.MkdirAll(dir, 0o700) }
	}

	type planned struct {
		plan    library.Plan
		cleared error
	}

	got, err := stepIn(k, k.wait(), func() (planned, error) {
		if err := k.reach(folder); err != nil {
			return planned{}, err
		}

		plan, err := library.MirrorWith(folder, m.Roster, into, how)
		if err != nil || plan.Empty() {
			return planned{plan: plan}, err
		}

		return planned{plan, plan.Clear(mkdir)}, nil
	}, nil)

	plan := got.plan
	done := Mirrored{Refused: plan.Refused}

	if err != nil {
		return done, err
	}

	k.learned(folder, plan.Newest)

	failed := got.cleared

	// A removal that could not be done is tried again at the next look;
	// anything else about the mirror's own folder ends this one.
	if failed != nil && len(plan.Remove) == 0 {
		return done, failed
	}

	done.Removed = plan.Remove

	for _, c := range plan.Add {
		c := c

		err := k.carry(c.Entry.Name, c.Entry.Size, func(tick func(n int64)) error {
			if err := k.reach(folder); err != nil {
				return err
			}

			return plan.Bring(c, tick)
		}, nil)

		switch {
		case err == nil:
			done.Added = append(done.Added, c.To)
			k.learned(folder, nil, c.Entry)
		case library.Why(err) == library.BadFile:
			// Not what was published: said, and left alone for a while.
			done.Refused = append(done.Refused, library.Refused{Name: c.Entry.Name, By: c.Entry.By, Why: library.BadFile})

			k.mu.Lock()

			if k.badFiles == nil {
				k.badFiles = map[string]time.Time{}
			}

			k.badFiles[c.Entry.ID] = time.Now()
			k.mu.Unlock()

			failed = err
		case Why(err) == FolderAway:
			// The folder went away in the middle: what came over is
			// here, the rest at the next look.
			return done, err
		default:
			failed = err
		}
	}

	return done, failed
}
