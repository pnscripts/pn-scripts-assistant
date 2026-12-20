package seat

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"time"

	"pn-scripts-assistant/internal/business/licence"
	"pn-scripts-assistant/internal/business/office"
)

/*
 * The marker: that this brain is a seat of an office, kept a second time
 * in the brain's own store (its database), beside the state's file.
 *
 * The state is one file in the brain's folder. Its person can delete it,
 * cut it or write over it while the program is stopped, with no key and
 * no trace, and a program that then found "no office" would have shed
 * every rule of the office: the groups it switched off, "private only",
 * the approvals. So a seat that was taken into an office writes down, in
 * the store, the office it is a seat of: its own seat and key, the
 * office's key it pinned, the folder, and the last manifest it believed
 * (its rules among them). The store is the brain itself: to lose it is to
 * lose the assistant's memory, not one file.
 *
 * When the state's file is missing, damaged, or plain where a sealed one
 * belongs, and the marker is there, the keeper FAILS CLOSED:
 *
 *   - the rules of the manifest in the marker keep applying: its text,
 *     the groups it switched off, "private only";
 *   - a call under one of its approval rules waits, and cannot be sent
 *     for approval: nothing here signs while the state is not whole;
 *   - nothing is taken from the folder and nothing is written to it;
 *   - the page says so, and offers the two ways on: leave the office
 *     (said out loud: one last line "left" in the seat's log, signed with
 *     the key from the marker, where the administrator reads it), or
 *     leave and ask to join again.
 *
 * The marker is written when a manifest that names this seat is believed
 * and removed when the seat leaves, or when the office's own manifest no
 * longer names it (it was removed). A seat that only asked to join has
 * none: no rule applies to it yet. A state written before there was a
 * marker makes one the first time it is read.
 *
 * A state that is there and reads well is held against the marker too
 * (agrees): one written over the office's file by hand, naming another
 * seat, another key, another folder, or holding no manifest of the office
 * that names this seat, is not the state this program wrote, and is
 * treated as a damaged one. Without that, a well-formed state written
 * over the file (sealed with the brain's key by somebody who has it, or
 * plain where the store has no key) sheds every rule.
 *
 * How strong this is, said exactly: as strong as the brain's seal. The
 * row can be neither read nor written without the brain's key, and the
 * running program always has one (ADR 0008). That key is in the keyring
 * of the same user account: somebody who takes it there and edits the
 * store with other tools can take the row out, and with it the hold. In
 * a store with no key the row is an ordinary one.
 *
 * The same row carries what a seat that left still owes its log (owed.go).
 */

// Marker keeps a few bytes in the brain's own store, sealed with the rest
// of it. A marker that is not there reads as nil.
type Marker interface {
	Load() ([]byte, error)
	Put(raw []byte) error
}

type marked struct {
	V        int             `json:"v"`
	Seat     string          `json:"seat,omitempty"`
	Name     string          `json:"name,omitempty"`
	SeatKey  string          `json:"seat_key,omitempty"`
	Pinned   office.Key      `json:"pinned,omitempty"`
	Folder   string          `json:"folder,omitempty"`
	Real     string          `json:"real,omitempty"`
	RealID   string          `json:"real_id,omitempty"`
	Manifest json.RawMessage `json:"manifest,omitempty"`

	// Seen is the latest time this seat had seen when the marker was
	// written: the licence in it is judged by a clock that never goes
	// back before that, as with a whole state (licence.Clock). A clock
	// set back to before the licence began sheds nothing either.
	Seen time.Time `json:"seen,omitempty"`

	// EndSaid is whether the line "ended" was written from the marker's
	// data, for a seat whose state is not whole (owed.go).
	EndSaid bool `json:"end_said,omitempty"`

	// Owed is what is still to be written into the log of an office this
	// computer left: not part of the office above, and kept through
	// joining another.
	Owed []owed `json:"owed,omitempty"`
}

// core is what the marker says of the office, as one text: it is written
// again when this changed, not at every tick of the clock.
func (m marked) core() []byte {
	m.Seen, m.EndSaid, m.Owed = time.Time{}, false, nil

	raw, _ := json.Marshal(m)

	return raw
}

// fallen is what a keeper whose state is not whole goes by.
type fallen struct {
	seat, name, folder, real string
	realID                   string
	key                      ed25519.PrivateKey
	pinned                   office.Key
	manifest                 office.Manifest
	lic                      licence.Licence
	seen                     time.Time
	endSaid                  bool
}

// clock is the time the licence in the marker is judged by.
func (f *fallen) clock(now time.Time) time.Time {
	use, _ := licence.Clock(now, f.seen)

	return use
}

/*
 * markerLoad reads the store's row once: the office this brain is a seat
 * of (doc), when it says one, and what is owed. Called with mu held.
 */
func (k *Keeper) markerLoad() {
	if k.Marker == nil {
		return
	}

	raw, err := k.Marker.Load()
	if err != nil || len(raw) == 0 {
		return
	}

	var m marked
	if json.Unmarshal(raw, &m) != nil || m.V != 1 {
		return
	}

	for _, o := range m.Owed {
		if o.valid() {
			k.owed = append(k.owed, o)
		}
	}

	m.Owed = nil

	if m.Seat != "" {
		k.doc = &m
	}
}

// putMarker writes the row: the office part as it stands (doc) and what
// is owed, or nothing when there is neither. Called with mu held.
func (k *Keeper) putMarker() error {
	if k.Marker == nil {
		return nil
	}

	m := marked{V: 1}
	if k.doc != nil {
		m = *k.doc
	}

	m.Owed = k.owed

	if m.Seat == "" && len(m.Owed) == 0 {
		return k.Marker.Put(nil)
	}

	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}

	return k.Marker.Put(raw)
}

// remember writes the marker when this seat is in the believed manifest
// and the marker is not that already. Called with mu held and a state.
func (k *Keeper) remember() {
	if k.Marker == nil || k.st == nil || k.manifest == nil || len(k.st.Manifest) == 0 {
		return
	}

	if _, in := k.mine(*k.manifest); !in {
		return
	}

	m := marked{
		V: 1, Seat: k.st.Seat, Name: k.st.Name, SeatKey: k.st.SeatKey, Pinned: k.st.Pinned, Folder: k.st.Folder, Real: k.st.Real, RealID: k.st.RealID, Manifest: k.st.Manifest,
	}

	// Written when what it says changed, not at every tick of the clock.
	core := m.core()
	if bytes.Equal(core, k.markerRaw) {
		return
	}

	if m.Seen = k.st.Seen; m.Seen.IsZero() {
		m.Seen = k.now()
	}

	was := k.doc
	k.doc = &m

	if k.putMarker() == nil {
		k.markerRaw = core
	} else {
		k.doc = was
	}
}

// forget removes the office from the marker; what is owed stays. Called
// with mu held.
func (k *Keeper) forget() {
	k.markerRaw, k.fall, k.doc = nil, nil, nil

	_ = k.putMarker()
}

// recall is the office the marker names: nil when there is none or it
// cannot be used. Called with mu held, after markerLoad.
func (k *Keeper) recall() *fallen {
	if k.doc == nil {
		return nil
	}

	m := *k.doc

	if !office.ValidID(m.Seat) || !m.Pinned.Valid() || m.Folder == "" {
		return nil
	}

	key, err := office.PrivateFromText(m.SeatKey)
	if err != nil {
		return nil
	}

	manifest, err := office.Decode(m.Manifest)
	if err != nil || !office.Signed(manifest, m.Pinned) {
		return nil
	}

	if in, ok := manifest.SeatByID(m.Seat); !ok || in.Key != office.KeyOf(key) {
		return nil
	}

	f := &fallen{seat: m.Seat, name: m.Name, folder: m.Folder, real: m.Real, realID: m.RealID, key: key, pinned: m.Pinned, manifest: manifest, seen: m.Seen, endSaid: m.EndSaid}
	f.lic, _ = licence.Read(manifest.Licence)

	k.markerRaw = m.core()

	if k.Secret != nil {
		k.Secret(manifest.Licence)
	}

	return f
}

/*
 * agrees is whether a state that reads well is the one the marker knows:
 * the same seat under the same key, the same office key, the same folder,
 * and a manifest of that office, no older than the marker's, that names
 * this seat under its key.
 *
 * removed is the one honest way to differ: a NEWER manifest signed by the
 * office that names this seat's id no more. Only the office's key makes
 * one, so nobody sheds the rules with it but the administrator.
 */
func (f *fallen) agrees(s *state) (ok, removed bool) {
	key, err := office.PrivateFromText(s.SeatKey)
	if err != nil || s.Seat != f.seat || office.KeyOf(key) != office.KeyOf(f.key) || s.Pinned != f.pinned || s.Folder != f.folder {
		return false, false
	}

	m, err := office.Decode(s.Manifest)
	if err != nil || !office.Signed(m, s.Pinned) || m.Version < f.manifest.Version {
		return false, false
	}

	in, named := m.SeatByID(s.Seat)

	switch {
	case named && in.Key == office.KeyOf(key):
		return true, false
	case !named && m.Version > f.manifest.Version:
		return true, true
	}

	return false, false
}
