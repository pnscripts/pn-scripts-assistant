package seat

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"pn-scripts-assistant/internal/business/audit"
	"pn-scripts-assistant/internal/business/licence"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * Starting an office, joining one, and what the computer that started it
 * may change. Every change is one new manifest: made from the last one,
 * signed with the office's key, written whole into the folder, and only
 * then kept here as believed.
 */

// free is a keeper with no office, ready for one. Called with mu held.
func (k *Keeper) free() error {
	k.load()

	if k.broken != "" {
		return refuse(k.broken, "the office's file in the assistant's folder cannot be used: leave the office first")
	}

	if k.st != nil {
		return refuse(HasOffice, "this computer is in an office already")
	}

	return nil
}

/*
 * Start starts an office in folder, under the licence key keyText, with
 * the person at this computer as its admin. The folder must be there and
 * hold no office yet. This computer makes the office's key and keeps it.
 */
func (k *Keeper) Start(folder, name, keyText, myName string) (Status, error) {
	k.mu.Lock()

	if err := k.free(); err != nil {
		k.mu.Unlock()

		return k.Status(), err
	}

	now := k.now()
	k.mu.Unlock()

	folder, err := k.cleanFolder(folder)
	if err != nil {
		return k.Status(), err
	}

	// Where the folder really is, as the rule just looked at it.
	checked := k.realOf(folder)

	if k.Secret != nil {
		k.Secret(licence.Clean(keyText))
	}

	adminPub, adminPriv, err := office.NewKey()
	if err != nil {
		return k.Status(), err
	}

	seatPub, seatPriv, err := office.NewKey()
	if err != nil {
		return k.Status(), err
	}

	m, err := office.Start(name, keyText, myName, adminPub, seatPub, now)
	if err != nil {
		return k.Status(), err
	}

	if m, err = office.Seal(m, adminPriv); err != nil {
		return k.Status(), err
	}

	// id is which folder that was on its disk, read in the step that
	// wrote the manifest (before what it gave is handed on).
	var id string

	// adopt makes the office this computer's: it holds the office's key.
	// real is where the folder really was when the office was written.
	adopt := func(real string) (Status, error) {
		k.mu.Lock()
		defer k.mu.Unlock()

		if err := k.free(); err != nil {
			return k.status(), err
		}

		k.st = &state{
			V: 1, Seat: m.Roster[0].Seat, Name: m.Roster[0].Name, SeatKey: office.PrivateText(seatPriv),
			AdminKey: office.PrivateText(adminPriv), Pinned: adminPub, Folder: folder, Real: real, RealID: id, Asked: office.Stamp(now), Seen: now,
		}
		k.real(folder, real, id)
		k.held, k.heldLic, k.away, k.awayWhy, k.checked = "", "", false, "", now

		if err := k.keep(m); err != nil {
			k.st, k.manifest = nil, nil
			k.has.Store(false)

			return k.status(), err
		}

		k.note(audit.Office, "started", "done", "Started the office "+m.Name, now)
		_ = k.save()

		return k.status(), nil
	}

	real, err := stepIn(k, k.wait(), func() (string, error) {
		// Where the rule above looked is where the office is written.
		if err := k.reachAt(folder, checked); err != nil {
			return "", err
		}

		if _, err := office.ReadManifest(folder); !errors.Is(err, fs.ErrNotExist) {
			return "", refuse(FolderTaken, "there is an office in that folder already")
		}

		// An office is started in an empty folder: never beside
		// somebody's files, where office.json and the office's folders
		// would be written among them.
		if err := emptyEnough(folder); err != nil {
			return "", err
		}

		id = folderID(checked)

		return checked, office.WriteManifest(folder, m)
	}, func(real string, err error) {
		/*
		 * It came back after "away" was said. When the manifest landed,
		 * the only key that can ever change that office is the one made
		 * above: the office is taken up as this computer's, or, when
		 * this computer is in an office by now, taken back out of the
		 * folder. Never left there with its key thrown away.
		 */
		if err != nil {
			return
		}

		if _, err := adopt(real); err != nil {
			if found, rerr := office.ReadManifest(folder); rerr == nil && found.Sig == m.Sig {
				_ = office.RemoveFile(folder, office.ManifestFile)
			}
		}
	})
	if err != nil {
		return k.Status(), err
	}

	return adopt(real)
}

/*
 * emptyEnough is whether an office may be started in folder: it holds
 * nothing, or only what a file manager leaves by itself in every folder
 * it showed.
 */
func emptyEnough(folder string) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}

	for _, e := range entries {
		switch e.Name() {
		case ".DS_Store", "Thumbs.db", "desktop.ini":
			continue
		}

		return refuse(FolderNotEmpty, "an office is started in an empty folder, and %s holds something already", filepath.Base(folder))
	}

	return nil
}

// Seen is an office as somebody sees it before joining.
type Seen struct {
	Folder      string `json:"folder"`
	OfficeID    string `json:"office_id"`
	Office      string `json:"office"`
	Company     string `json:"company"`
	LicenceID   string `json:"licence_id"`
	Seats       int    `json:"seats"`
	SeatsOf     int    `json:"seats_of"`
	Fingerprint string `json:"fingerprint"`

	// The notice: what joining means for this computer.
	Audit       bool              `json:"audit"`
	Rules       []office.RuleText `json:"rules"`
	GroupsOff   []string          `json:"groups_off"`
	PrivateOnly bool              `json:"private_only"`
	Approvals   []office.Approval `json:"approvals"`

	// OK is whether this office can be joined now; Why the office's own
	// reason when it cannot (office.Held...).
	OK         bool           `json:"ok"`
	Why        string         `json:"why,omitempty"`
	LicenceWhy string         `json:"licence_why,omitempty"`
	Status     licence.Status `json:"status"`
}

func (k *Keeper) look(folder string, now time.Time) (office.Manifest, Seen, error) {
	m, err := stepIn(k, k.wait(), func() (office.Manifest, error) {
		if err := k.reach(folder); err != nil {
			return office.Manifest{}, err
		}

		found, err := office.ReadManifest(folder)
		if errors.Is(err, fs.ErrNotExist) {
			return found, refuse(FolderEmpty, "there is no office in that folder")
		}

		return found, err
	}, nil)
	if err != nil {
		return m, Seen{}, err
	}

	// Nothing is pinned yet: what is believed here is only that the
	// manifest is whole and signed by the key it names. The person
	// compares the fingerprint with the admin's before saying yes.
	b := office.Believe(m, m.AdminKey, 0, now)

	seen := Seen{
		Folder: folder, OfficeID: m.OfficeID, Office: m.Name, Company: b.Licence.Company, LicenceID: b.Licence.ID,
		Seats: len(m.Roster), SeatsOf: b.Licence.Seats, Fingerprint: office.Fingerprint(m.AdminKey),
		Audit: m.Rules.Audit, Rules: m.Rules.Text, GroupsOff: m.Rules.GroupsOff, PrivateOnly: m.Rules.PrivateOnly,
		Approvals: m.Approvals, OK: b.OK, Why: b.Why, LicenceWhy: b.LicenceWhy, Status: b.Status,
	}

	if seen.Rules == nil {
		seen.Rules = []office.RuleText{}
	}

	if seen.GroupsOff == nil {
		seen.GroupsOff = []string{}
	}

	if seen.Approvals == nil {
		seen.Approvals = []office.Approval{}
	}

	if !b.OK && b.Why == office.HeldSignature {
		// Not an office at all: nothing in it is shown as one.
		return m, Seen{Folder: folder, Why: b.Why}, nil
	}

	return m, seen, nil
}

/*
 * Look is the first step of joining: the office in folder, as it would be
 * joined. Nothing is written and nothing is kept.
 */
func (k *Keeper) Look(folder string) (Seen, error) {
	k.mu.Lock()
	err := k.free()
	now := k.now()
	k.mu.Unlock()

	if err != nil {
		return Seen{}, err
	}

	if folder, err = k.cleanFolder(folder); err != nil {
		return Seen{}, err
	}

	_, seen, err := k.look(folder, now)

	return seen, err
}

/*
 * Join is the second step: the person saw the office (Look) and said yes.
 * fingerprint is the one they were shown: when the office in the folder
 * is another one by now, nothing is joined. The office's key is pinned,
 * this computer makes its seat key, and the request to join is written
 * into the folder for the admin to accept.
 */
func (k *Keeper) Join(folder, myName, fingerprint string) (Status, error) {
	k.mu.Lock()
	err := k.free()
	now := k.now()
	k.mu.Unlock()

	if err != nil {
		return k.Status(), err
	}

	if folder, err = k.cleanFolder(folder); err != nil {
		return k.Status(), err
	}

	m, seen, err := k.look(folder, now)
	if err != nil {
		return k.Status(), err
	}

	if !seen.OK {
		return k.Status(), &Refusal{Key: OfficeHeld, What: "that office cannot be joined now (" + seen.Why + ")", Held: seen.Why}
	}

	if fingerprint == "" || seen.Fingerprint != fingerprint {
		return k.Status(), refuse(JoinChanged, "the office in that folder is not the one that was shown")
	}

	_, seatPriv, err := office.NewKey()
	if err != nil {
		return k.Status(), err
	}

	join, err := office.NewJoin(myName, seatPriv, now)
	if err != nil {
		return k.Status(), err
	}

	checked := k.realOf(folder)

	// id is which folder that was on its disk, read in the step that
	// wrote the request.
	var id string

	adopt := func() (Status, error) {
		k.mu.Lock()
		defer k.mu.Unlock()

		if err := k.free(); err != nil {
			return k.status(), err
		}

		k.st = &state{
			V: 1, Seat: join.Seat, Name: join.Name, SeatKey: office.PrivateText(seatPriv),
			Pinned: m.AdminKey, Folder: folder, Real: checked, RealID: id, Asked: join.Asked, Seen: now,
		}
		k.real(folder, checked, id)
		k.held, k.heldLic, k.away, k.awayWhy, k.checked = "", "", false, "", now

		if err := k.keep(m); err != nil {
			k.st, k.manifest = nil, nil
			k.has.Store(false)

			return k.status(), err
		}

		return k.status(), nil
	}

	if err := k.within2(func() error {
		// Where the rule looked is where the request is written.
		if err := k.reachAt(folder, checked); err != nil {
			return err
		}

		id = folderID(checked)

		return office.WriteJoin(folder, join)
	}, func(err error) {
		// The request landed after "away" was said, and its key is here
		// and nowhere else: the request is this computer's, or it is
		// taken back out of the folder.
		if err != nil {
			return
		}

		if _, err := adopt(); err != nil {
			_ = office.RemoveJoin(folder, join.Seat)
		}
	}); err != nil {
		return k.Status(), err
	}

	return adopt()
}

// Joiner is somebody who asked to join, as the admin's page lists them.
type Joiner struct {
	Seat  string    `json:"seat"`
	Name  string    `json:"name"`
	Asked time.Time `json:"asked"`

	// Key is the short form of the seat's key, to compare by voice.
	Key string `json:"key"`
}

// admin is the state of the computer that holds the office's key. Called
// with mu held.
func (k *Keeper) admin() error {
	k.load()

	switch {
	case k.broken != "":
		return refuse(k.broken, "the office's file in the assistant's folder cannot be used")
	case k.st == nil:
		return refuse(NoOffice, "this computer is in no office")
	case k.st.AdminKey == "" || k.manifest == nil:
		return refuse(NotAdmin, "only the computer that started the office changes it")
	}

	return nil
}

/*
 * Joiners are the requests to join waiting in the folder, oldest first,
 * without the seats already in the office, and the files there that are
 * not a request. For the admin.
 */
func (k *Keeper) Joiners() ([]Joiner, []office.RefusedFile, error) {
	k.mu.Lock()

	if err := k.admin(); err != nil {
		k.mu.Unlock()

		return nil, nil, err
	}

	folder, m := k.st.Folder, *k.manifest
	k.mu.Unlock()

	type asked struct {
		joins   []office.Join
		refused []office.RefusedFile
	}

	got, err := stepIn(k, k.wait(), func() (asked, error) {
		if err := k.reach(folder); err != nil {
			return asked{}, err
		}

		joins, refused, err := office.ReadJoins(folder)

		return asked{joins, refused}, err
	}, nil)
	if err != nil {
		return nil, nil, err
	}

	refused := got.refused
	out := []Joiner{}

	for _, j := range got.joins {
		if _, in := m.SeatByID(j.Seat); !in {
			out = append(out, Joiner{Seat: j.Seat, Name: j.Name, Asked: j.Asked, Key: office.Fingerprint(j.Key)})
		}
	}

	if refused == nil {
		refused = []office.RefusedFile{}
	}

	return out, refused, nil
}

/*
 * change makes the next manifest: edit is given the last one (the newer of
 * the one kept here and one of this office's own found in the folder) and
 * the time, and its result is signed, written and kept. after, when not
 * nil, tidies the folder inside the same step. For the admin.
 */
func (k *Keeper) change(edit func(m office.Manifest, now time.Time) (office.Manifest, error), after func(folder string, was, is office.Manifest)) (was, is office.Manifest, err error) {
	k.mu.Lock()

	if err := k.admin(); err != nil {
		k.mu.Unlock()

		return was, is, err
	}

	folder, pinned := k.st.Folder, k.st.Pinned
	base := *k.manifest
	now := k.clock()

	key, kerr := office.PrivateFromText(k.st.AdminKey)
	k.mu.Unlock()

	if kerr != nil {
		return was, is, refuse(FileDamaged, "the office's key cannot be read")
	}

	type changed struct{ was, is office.Manifest }

	// kept takes the manifest that was written as the one believed here.
	kept := func(was, next office.Manifest) error {
		k.mu.Lock()
		defer k.mu.Unlock()

		if k.st == nil || k.st.Folder != folder || k.st.Pinned != pinned {
			return refuse(NoOffice, "this computer is in no office")
		}

		// Whatever is believed by now, a seat this change removed is
		// remembered as removed.
		k.formerFrom(was, next)

		// A later change of this computer's own is already believed.
		if k.manifest != nil && k.manifest.Version >= next.Version {
			return k.save()
		}

		if err := k.keep(next); err != nil {
			return err
		}

		k.away, k.awayWhy, k.checked = false, "", now
		k.held, k.heldLic = "", ""

		if b := office.Believe(next, pinned, next.Version, now); !b.OK {
			k.held, k.heldLic = b.Why, b.LicenceWhy
		}

		return nil
	}

	got, err := stepIn(k, k.wait(), func() (changed, error) {
		if err := k.reach(folder); err != nil {
			return changed{}, err
		}

		from := base

		// A newer one of this office's own in the folder (this brain
		// was put back from a copy made earlier): go on from that one.
		if found, err := office.ReadManifest(folder); err == nil && office.Signed(found, pinned) && found.Version > from.Version {
			from = found
		}

		edited, err := edit(from, now)
		if err != nil {
			return changed{}, err
		}

		if edited, err = office.Seal(edited, key); err != nil {
			return changed{}, err
		}

		if err := office.WriteManifest(folder, edited); err != nil {
			return changed{}, err
		}

		if after != nil {
			after(folder, from, edited)
		}

		return changed{from, edited}, nil
	}, func(got changed, err error) {
		// Written after "away" was said: it is the office's manifest
		// now, so it is believed here without waiting for the next look.
		if err == nil {
			_ = kept(got.was, got.is)
		}
	})
	if err != nil {
		return was, is, err
	}

	if err := kept(got.was, got.is); err != nil {
		return was, is, err
	}

	return got.was, got.is, nil
}

// noted writes an office event down after a change. Its own lock.
func (k *Keeper) noted(what, summary string) {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.st != nil {
		k.note(audit.Office, what, "done", summary, k.now())
		_ = k.save()
	}
}

func nameOf(roster []office.Seat, seat string) string {
	if s, ok := office.SeatIn(roster, seat); ok {
		return s.Name
	}

	return seat
}

/*
 * Accept adds the seat that asked to join, with a role. shown is the key
 * the admin's page showed for that request (Joiner.Key): the request in
 * the folder is read again at this moment, and when it carries another
 * key by now (somebody wrote their own request over it), nothing is
 * accepted (office.JoinSwapped) and the admin looks again. Refused with
 * office.SeatsFull when the licence has no free seat.
 */
func (k *Keeper) Accept(seat, shown string, role office.Role, publishes bool) (Status, error) {
	k.mu.Lock()
	k.load()

	folder, former := "", false
	if k.st != nil {
		folder = k.st.Folder

		for _, gone := range k.st.Former {
			former = former || gone.Seat == seat
		}
	}

	k.mu.Unlock()

	/*
	 * A seat that was removed keeps its id for good: its log is in the
	 * folder under that id, written by the key it had, and the computer
	 * it was on may still hold that id. Given out again, one log would be
	 * written by two keys and the removed computer would find "its" seat
	 * in the office under somebody else's key. Whoever asks under that id
	 * asks again from their own computer, which makes a new one.
	 */
	if former {
		return k.Status(), refuse(SeatFormer, "seat %s was removed from this office: its id is not given out again", seat)
	}

	_, is, err := k.change(func(m office.Manifest, now time.Time) (office.Manifest, error) {
		joins, _, err := office.ReadJoins(folder)
		if err != nil {
			return m, err
		}

		for _, j := range joins {
			if j.Seat == seat {
				return m.Accept(j, shown, role, publishes, now)
			}
		}

		return m, refuse(JoinNone, "nobody with seat %s asked to join", seat)
	}, func(folder string, _, _ office.Manifest) {
		_ = office.RemoveJoin(folder, seat)
	})
	if err != nil {
		return k.Status(), err
	}

	k.noted("accepted", "Accepted "+nameOf(is.Roster, seat)+" into the office as "+string(role))

	return k.Status(), nil
}

/*
 * waiting is what leaving says of the deeds not written yet: the first
 * MostWaiting after the cursor (from), and how many more there are. It is
 * read with k's lock held only for the cursor.
 */
type waiting struct {
	read  bool
	from  int64
	deeds []Deed
	more  int
}

// waitingDeeds reads what waits after the cursor, outside the lock.
func (k *Keeper) waitingDeeds(src Deeds) waiting {
	k.mu.Lock()
	k.load()

	st := k.st
	from := int64(0)

	if st != nil {
		from = st.Deeds
	}
	k.mu.Unlock()

	if st == nil {
		return waiting{}
	}

	deeds, err := src.After(from, MostWaiting)
	if err != nil {
		return waiting{}
	}

	return waiting{read: true, from: from, deeds: deeds, more: moreThan(src, deeds)}
}

/*
 * fits is whether what was read says what waits after cursor: read at
 * that cursor, or at an earlier one that the log has since moved past
 * by fewer deeds than were read (those are left out, since).
 */
func (w waiting) fits(cursor int64) bool {
	if !w.read || cursor < w.from {
		return false
	}

	if cursor == w.from {
		return true
	}

	return len(w.deeds) > 0 && cursor < w.deeds[len(w.deeds)-1].ID
}

// since is what waits after cursor, of what was read (fits).
func (w waiting) since(cursor int64) ([]Deed, int) {
	i := 0
	for i < len(w.deeds) && w.deeds[i].ID <= cursor {
		i++
	}

	return w.deeds[i:], w.more
}

// DeedCounter is a record of deeds that counts them in one asking.
type DeedCounter interface {
	// CountAfter is how many deeds have an id above id.
	CountAfter(id int64) (int, error)
}

/*
 * moreThan counts the deeds after the last of got, when got is a full
 * MostWaiting: those are what leaving does not keep. In one asking when
 * the record can (DeedCounter); otherwise a page at a time, and only so
 * far. Never with k's lock held, but in the rare round of LeaveWith that
 * has to.
 */
func moreThan(src Deeds, got []Deed) int {
	if len(got) < MostWaiting {
		return 0
	}

	if c, ok := src.(DeedCounter); ok {
		if n, err := c.CountAfter(got[len(got)-1].ID); err == nil {
			return max(n, 0)
		}
	}

	const page, most = 1000, 1_000_000

	n, after := 0, got[len(got)-1].ID

	for n < most {
		next, err := src.After(after, page)
		if err != nil || len(next) == 0 {
			break
		}

		n += len(next)
		after = next[len(next)-1].ID

		if len(next) < page {
			break
		}
	}

	return n
}

// Decline takes a request to join out of the folder without accepting it.
func (k *Keeper) Decline(seat string) error {
	k.mu.Lock()

	if err := k.admin(); err != nil {
		k.mu.Unlock()

		return err
	}

	folder := k.st.Folder
	k.mu.Unlock()

	if !office.ValidID(seat) {
		return refuse(JoinNone, "nobody with that seat asked to join")
	}

	if err := k.within(k.wait(), func() error {
		if err := k.reach(folder); err != nil {
			return err
		}

		return office.RemoveJoin(folder, seat)
	}); err != nil {
		return err
	}

	k.noted("declined", "Declined a request to join (seat "+seat+")")

	return nil
}

// RemoveSeat takes a seat out of the office, which frees its place. The
// key it had is kept here, so its log can still be verified.
func (k *Keeper) RemoveSeat(seat string) (Status, error) {
	k.mu.Lock()
	own := k.st != nil && k.st.Seat == seat
	k.mu.Unlock()

	if own {
		return k.Status(), refuse(OwnSeat, "the admin's own seat is not removed: leaving the office is how it goes")
	}

	was, _, err := k.change(func(m office.Manifest, now time.Time) (office.Manifest, error) {
		return m.Remove(seat, now)
	}, nil)
	if err != nil {
		return k.Status(), err
	}

	// The removed seat is in Former by now (formerFrom, in change).
	k.noted("removed", "Removed "+nameOf(was.Roster, seat)+" from the office")

	return k.Status(), nil
}

// SetRole changes a seat's role.
func (k *Keeper) SetRole(seat string, role office.Role) (Status, error) {
	was, _, err := k.change(func(m office.Manifest, now time.Time) (office.Manifest, error) {
		return m.SetRole(seat, role, now)
	}, nil)
	if err != nil {
		return k.Status(), err
	}

	k.noted("role", nameOf(was.Roster, seat)+" is now "+string(role))

	return k.Status(), nil
}

// SetPublishes changes whether a seat may add to the shared library.
func (k *Keeper) SetPublishes(seat string, publishes bool) (Status, error) {
	was, _, err := k.change(func(m office.Manifest, now time.Time) (office.Manifest, error) {
		return m.SetPublishes(seat, publishes, now)
	}, nil)
	if err != nil {
		return k.Status(), err
	}

	may := "may not"
	if publishes {
		may = "may"
	}

	k.noted("publishes", nameOf(was.Roster, seat)+" "+may+" add to the shared library")

	return k.Status(), nil
}

// Rename changes the office's name.
func (k *Keeper) Rename(name string) (Status, error) {
	_, is, err := k.change(func(m office.Manifest, now time.Time) (office.Manifest, error) {
		return m.Rename(name, now)
	}, nil)
	if err != nil {
		return k.Status(), err
	}

	k.noted("renamed", "The office is now called "+is.Name)

	return k.Status(), nil
}

// SetLicence replaces the licence key: a renewal, or a key for more seats.
func (k *Keeper) SetLicence(keyText string) (Status, error) {
	if k.Secret != nil {
		k.Secret(licence.Clean(keyText))
	}

	_, is, err := k.change(func(m office.Manifest, now time.Time) (office.Manifest, error) {
		return m.SetLicence(keyText, now)
	}, nil)
	if err != nil {
		return k.Status(), err
	}

	l, _ := licence.Read(is.Licence)

	k.noted("licence", "The office's licence was replaced: "+l.ID+", until "+l.Until)

	return k.Status(), nil
}

/*
 * ReadLicence is what a key says, for the page to show before anything is
 * done with it: the company, the seats, the days and where it stands
 * today. Nothing is kept and nothing changes. For the computer that holds
 * the office's key, which is the one that may use a new key.
 */
func (k *Keeper) ReadLicence(keyText string) (LicenceView, error) {
	if k.Secret != nil {
		k.Secret(licence.Clean(keyText))
	}

	k.mu.Lock()

	// For whoever may use it: the computer that holds the office's key.
	if err := k.admin(); err != nil {
		k.mu.Unlock()

		return LicenceView{}, err
	}

	now := k.clock()

	k.mu.Unlock()

	l, err := licence.Read(keyText)
	if err != nil {
		return LicenceView{}, &office.Refusal{Key: office.BadLicence, What: err.Error(), Licence: licence.Why(err)}
	}

	return LicenceView{
		ID: l.ID, Company: l.Company, Seats: l.Seats, From: l.From, Until: l.Until, Test: l.Test,
		End: licence.End(keyText), Status: licence.Decide(l, now),
	}, nil
}

// SetRules replaces the office's rules.
func (k *Keeper) SetRules(r office.Rules) (Status, error) {
	if _, _, err := k.change(func(m office.Manifest, now time.Time) (office.Manifest, error) {
		return m.SetRules(r, now)
	}, nil); err != nil {
		return k.Status(), err
	}

	k.noted("rules", "The office's rules were changed")

	return k.Status(), nil
}

// SetApprovals replaces the office's approval rules.
func (k *Keeper) SetApprovals(rules []office.Approval) (Status, error) {
	if _, _, err := k.change(func(m office.Manifest, now time.Time) (office.Manifest, error) {
		return m.SetApprovals(rules, now)
	}, nil); err != nil {
		return k.Status(), err
	}

	k.noted("approvals", "The office's approval rules were changed")

	return k.Status(), nil
}

/*
 * Leave takes this computer out of the office: its state here is removed,
 * and with it the seat's key. The admin removes the seat from the roster,
 * which frees its place. From that moment no rule of the office applies
 * here.
 *
 * What it tidies in the folder is done when the folder answers and left
 * when it does not: the request to join of a seat that was never
 * accepted and the requests for an approval that still wait.
 *
 * What it says in the log is never left: the lines that waited for the
 * folder and one last line "left" are written now when the folder
 * answers, and otherwise kept in the store and written at a later round
 * (owed.go). Only when the office kept a log and applied here.
 *
 * On the computer that holds the office's key, leaving ends the office
 * for everybody (nobody else can change it or renew its licence), so it
 * is refused with AdminKeyHere unless closing says that is meant.
 */
func (k *Keeper) Leave(closing bool) error { return k.LeaveWith(closing, nil) }

// LeaveWith is Leave with the brain's record of what the assistant did:
// the deeds not yet written into the log are said before "left".
func (k *Keeper) LeaveWith(closing bool, src Deeds) error {
	// What waited is read and counted before the lock is taken (waitingDeeds):
	// a large record must not hold every other call while it is read.
	var pre waiting

	for try := 0; ; try++ {
		if src != nil {
			pre = k.waitingDeeds(src)
		}

		k.mu.Lock()
		k.load()

		// The cursor moved past what was read (the log was written in
		// between): read again, a few times at most.
		if src == nil || k.st == nil || pre.fits(k.st.Deeds) || try == 2 {
			break
		}

		k.mu.Unlock()
	}

	if k.st == nil && k.broken == "" {
		k.mu.Unlock()

		return refuse(NoOffice, "this computer is in no office")
	}

	if k.st != nil && k.st.AdminKey != "" && !closing {
		k.mu.Unlock()

		return refuse(AdminKeyHere, "this computer holds the office's key: leaving ends the office for everybody")
	}

	var (
		folder, seat string
		held         []Held
		member, logs bool
		say          owed
	)

	now := k.now()

	// A new place the folder was taken at is the place the lines are owed.
	k.settleMove()

	switch {
	case k.st != nil:
		folder, seat, held, member = k.st.Folder, k.st.Seat, append(held, k.st.Requests...), k.st.Member
		say = owed{
			Seat: seat, SeatKey: k.st.SeatKey, Folder: folder, Real: k.st.Real, RealID: k.st.RealID, Known: audit.Mark{N: k.st.LogN, Hash: k.st.LogHash}, Since: now,
			Pinned: k.st.Pinned, OfficeID: k.st.OfficeID, Version: k.st.Version,
		}

		if a := k.applied(); a != nil && a.Rules.Audit && k.held == "" {
			logs = true

			// What waited for the folder: the office's own events and the
			// deeds since the last one written, in the order they happened.
			var (
				deeds []Deed
				more  int
			)

			if src != nil {
				if pre.fits(k.st.Deeds) {
					deeds, more = pre.since(k.st.Deeds)
				} else {
					deeds, _ = src.After(k.st.Deeds, MostWaiting)
					more = moreThan(src, deeds)
				}
			}

			say.Lines = together(k.st.Lines, deeds)

			// More than this computer keeps: not dropped without a trace.
			if more > 0 {
				say.Lines = append(say.Lines, notKept(more, "more of what the assistant did waited for the office folder than this computer keeps", now))
			}
		}
	case k.fall != nil:
		// The state is not whole; the store knows the seat and its key.
		// Leaving is said in the log all the same.
		folder, seat, member = k.fall.folder, k.fall.seat, true
		say = owed{
			Seat: seat, SeatKey: office.PrivateText(k.fall.key), Folder: folder, Real: k.fall.real, RealID: k.fall.realID, Since: now,
			Pinned: k.fall.pinned, OfficeID: k.fall.manifest.OfficeID, Version: k.fall.manifest.Version,
		}

		if a := k.applied(); a != nil && a.Rules.Audit {
			logs = true
		}
	}

	if logs {
		say.Lines = append(say.Lines, waitingLine{At: office.Stamp(now), Kind: audit.Office, What: "left", Outcome: "done", Summary: "Left the office"})
		k.owed = append(k.owed, say)
	}

	k.st, k.manifest, k.broken, k.held, k.heldLic, k.away, k.awayWhy, k.shelf = nil, nil, "", "", "", false, "", nil
	k.forget()
	k.has.Store(false)

	var err error
	if k.Path != "" {
		if err = os.Remove(k.Path); errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	}

	k.mu.Unlock()

	if folder != "" {
		_ = k.within(k.wait(), func() error {
			if _, err := k.reachOwed(say); err != nil {
				return nil
			}

			if !member {
				_ = office.RemoveJoin(folder, seat)
			}

			for _, h := range held {
				if h.Written {
					forget(folder, h.Request.ID)
				}
			}

			return nil
		})
	}

	// Said now when the folder answers; kept for a later round otherwise.
	if logs {
		k.SayOwed()
	}

	return err
}
