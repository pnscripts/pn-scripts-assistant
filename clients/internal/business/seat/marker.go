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
 * and removed when the seat leaves. A seat that only asked to join has
 * none: no rule applies to it yet. A state written before there was a
 * marker makes one the first time it is read.
 */

// Marker keeps a few bytes in the brain's own store, sealed with the rest
// of it. A marker that is not there reads as nil.
type Marker interface {
	Load() ([]byte, error)
	Put(raw []byte) error
}

type marked struct {
	V        int             `json:"v"`
	Seat     string          `json:"seat"`
	Name     string          `json:"name"`
	SeatKey  string          `json:"seat_key"`
	Pinned   office.Key      `json:"pinned"`
	Folder   string          `json:"folder"`
	Manifest json.RawMessage `json:"manifest"`

	// Seen is the latest time this seat had seen when the marker was
	// written: the licence in it is judged by a clock that never goes
	// back before that, as with a whole state (licence.Clock). A clock
	// set back to before the licence began sheds nothing either.
	Seen time.Time `json:"seen,omitempty"`
}

// fallen is what a keeper whose state is not whole goes by.
type fallen struct {
	seat, name, folder string
	key                ed25519.PrivateKey
	pinned             office.Key
	manifest           office.Manifest
	lic                licence.Licence
	seen               time.Time
}

// clock is the time the licence in the marker is judged by.
func (f *fallen) clock(now time.Time) time.Time {
	use, _ := licence.Clock(now, f.seen)

	return use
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
		V: 1, Seat: k.st.Seat, Name: k.st.Name, SeatKey: k.st.SeatKey, Pinned: k.st.Pinned, Folder: k.st.Folder, Manifest: k.st.Manifest,
	}

	// Written when what it says changed, not at every tick of the clock.
	core, err := json.Marshal(m)
	if err != nil || bytes.Equal(core, k.markerRaw) {
		return
	}

	if m.Seen = k.st.Seen; m.Seen.IsZero() {
		m.Seen = k.now()
	}

	raw, err := json.Marshal(m)
	if err != nil {
		return
	}

	if k.Marker.Put(raw) == nil {
		k.markerRaw = core
	}
}

// forget removes the marker. Called with mu held.
func (k *Keeper) forget() {
	k.markerRaw, k.fall = nil, nil

	if k.Marker != nil {
		_ = k.Marker.Put(nil)
	}
}

// recall reads the marker: nil when there is none or it cannot be used.
func (k *Keeper) recall() *fallen {
	if k.Marker == nil {
		return nil
	}

	raw, err := k.Marker.Load()
	if err != nil || len(raw) == 0 {
		return nil
	}

	var m marked
	if json.Unmarshal(raw, &m) != nil || m.V != 1 || !office.ValidID(m.Seat) || !m.Pinned.Valid() || m.Folder == "" {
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

	f := &fallen{seat: m.Seat, name: m.Name, folder: m.Folder, key: key, pinned: m.Pinned, manifest: manifest, seen: m.Seen}
	f.lic, _ = licence.Read(manifest.Licence)

	m.Seen = time.Time{}
	k.markerRaw, _ = json.Marshal(m)

	if k.Secret != nil {
		k.Secret(manifest.Licence)
	}

	return f
}
