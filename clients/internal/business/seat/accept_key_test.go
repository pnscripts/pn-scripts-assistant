package seat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"pn-scripts-assistant/internal/business/office"
)

/*
 * The review's finding 1: the admin compared one key by voice, and the
 * request to join in the folder was another one by the time of the click.
 * Accepting names the key the page showed, and a seat is in the office
 * only when the roster holds ITS key under its id.
 */

// swappedJoin puts a request to join under seat's id and name into the
// folder, signed by a key of somebody who only writes to the folder.
func swappedJoin(t *testing.T, folder, seat, name string, w *world) office.Key {
	t.Helper()

	_, priv, err := office.NewKey()
	if err != nil {
		t.Fatal(err)
	}

	j, err := office.NewJoin(name, priv, w.now)
	if err != nil {
		t.Fatal(err)
	}

	j.Seat, j.Sig = seat, ""

	raw, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}

	if j.Sig, err = office.Sign(priv, office.PurposeJoin, raw); err != nil {
		t.Fatal(err)
	}

	out, _ := json.Marshal(j)

	if err := os.WriteFile(filepath.Join(folder, "joins", seat+".json"), append(out, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}

	return office.KeyOf(priv)
}

func TestAcceptingNamesTheKeyThePageShowed(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	ann := w.keeper()

	seen := must[Seen](t)(ann.Look(w.folder))
	must[Status](t)(ann.Join(w.folder, "Ann", seen.Fingerprint))

	joiners, _, err := admin.Joiners()
	if err != nil || len(joiners) != 1 {
		t.Fatal(err, joiners)
	}

	shown := joiners[0]
	theirs := swappedJoin(t, w.folder, shown.Seat, "Ann", w)

	st, err := admin.Accept(shown.Seat, shown.Key, office.Approver, true)
	if Why(err) != office.JoinSwapped {
		t.Errorf("a request swapped after the look was accepted: %v", err)
	}

	if st.Seats != 1 {
		t.Errorf("the office has %d seats after a refused accept", st.Seats)
	}

	m := must[office.Manifest](t)(office.ReadManifest(w.folder))
	if in, named := m.SeatByID(shown.Seat); named {
		t.Errorf("the manifest in the folder names the seat (with the key of whoever wrote into the folder: %v)", in.Key == theirs)
	}

	// The admin looks again, sees another key than the one compared by
	// voice, and declines; Ann asks again and is taken in under her own.
	again, _, err := admin.Joiners()
	if err != nil || len(again) != 1 || again[0].Key == shown.Key || again[0].Key != office.Fingerprint(theirs) {
		t.Fatalf("the second look: %+v, %v", again, err)
	}

	// Accepting with no key named, or with nothing, is no way round.
	if _, err := admin.Accept(shown.Seat, "", office.Member, false); Why(err) != office.JoinSwapped {
		t.Errorf("accepted with no key named: %v", err)
	}

	// The request that is really hers, back in its place, is accepted
	// against the key she read out.
	ann.mu.Lock()
	hers := office.KeyOf(ann.seatKey())
	ann.mu.Unlock()

	// Her own page shows her the same groups, to read out.
	if mine := ann.Status().MyKey; mine != office.Fingerprint(hers) || mine == again[0].Key {
		t.Errorf("Ann's page shows her key as %q", mine)
	}

	if shown.Key != office.Fingerprint(hers) {
		t.Fatalf("the admin was shown %s, her key is %s", shown.Key, office.Fingerprint(hers))
	}
}

// A seat whose id the roster gives to another key is not in the office:
// it says so, nothing of the office is its own to sign, and it does not
// call itself a member.
func TestASeatIsInTheOfficeOnlyUnderItsOwnKey(t *testing.T) {
	w := newWorld(t)
	admin := w.started(5)
	ann := w.keeper()

	seen := must[Seen](t)(ann.Look(w.folder))
	asked := must[Status](t)(ann.Join(w.folder, "Ann", seen.Fingerprint))

	// The office's own key signs a manifest that names Ann's seat with
	// somebody else's key (an admin program before this fix accepted the
	// swapped request).
	_, theirs, err := office.NewKey()
	if err != nil {
		t.Fatal(err)
	}

	j := must[office.Join](t)(office.NewJoin("Ann", theirs, w.now))
	j.Seat, j.Sig = asked.MySeat, ""

	raw, _ := json.Marshal(j)
	j.Sig = must[string](t)(office.Sign(theirs, office.PurposeJoin, raw))

	admin.mu.Lock()
	key, _ := office.PrivateFromText(admin.st.AdminKey)
	base := *admin.manifest
	admin.mu.Unlock()

	next := must[office.Manifest](t)(acceptAnyway(base, j, w))
	next = must[office.Manifest](t)(office.Seal(next, key))

	if err := office.WriteManifest(w.folder, next); err != nil {
		t.Fatal(err)
	}

	ann.Refresh()

	st := ann.Status()
	if st.State == StateMember || st.Applies || st.Me != nil {
		t.Errorf("a seat held by another key calls itself a member: state %s, applies %v", st.State, st.Applies)
	}

	if st.Held != office.HeldSeatKey {
		t.Errorf("the page is not told that somebody else holds the seat: held %q", st.Held)
	}

	if ann.Applied() != nil || ann.MayPublish() {
		t.Error("the office applies to, or takes from, a seat it does not hold")
	}

	if _, _, err := ann.Library(); Why(err) != OfficeHeld || HeldWhy(err) != office.HeldSeatKey {
		t.Errorf("the library was read by a seat that is not in the office: %v", err)
	}

	// And after a restart, from what was kept.
	again := w.keeperAt(ann.Root)
	if st := again.Status(); st.State == StateMember || st.Applies {
		t.Errorf("after a restart: state %s, applies %v", st.State, st.Applies)
	}
}

// acceptAnyway is what an admin program does that was shown this very
// request: the manifest that names it.
func acceptAnyway(base office.Manifest, j office.Join, w *world) (office.Manifest, error) {
	return base.Accept(j, office.Fingerprint(j.Key), office.Member, false, w.now)
}
