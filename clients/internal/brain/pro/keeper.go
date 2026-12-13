package pro

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/redact"
	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * The Keeper holds the licence of one brain: the state on disk, what it
 * means now, and the three things a person does with a key (activate, check,
 * remove).
 *
 * The state is a file in the brain's folder, sealed with the brain's key
 * like everything personal there (vault.WriteFile). When the brain is
 * sealed, a plain file in its place was not written by this program: it is
 * read, but nothing it says unlocks Pro before a check confirms it. A file
 * that cannot be read at all is the same as no key, said as damaged.
 *
 * The state names the computer it was activated on (the UID): a brain folder
 * copied or carried to another computer reads as "activated elsewhere", and
 * Pro is activated there with the key, on that computer's own place.
 */

// FileName is the state's file in the brain's folder.
const FileName = "pro-licence.json"

// ErrNoKey is a check or removal asked for with no key on this computer.
var ErrNoKey = errors.New("there is no licence key on this computer")

// ErrHasKey is a new key typed while another is active here.
var ErrHasKey = errors.New("another licence key is active on this computer: remove it first")

// Keeper is the licence of one brain.
type Keeper struct {
	// Path is the state's file; empty keeps nothing (a brain with no folder).
	Path string

	// Client speaks to Freemius.
	Client *Client

	// Now is the clock, time.Now unless a test says.
	Now func() time.Time

	// Machine is this computer's id (ThisMachine unless a test says); empty
	// when the system has none, and a random id is kept with the licence.
	Machine string

	mu       sync.Mutex
	loaded   bool
	state    *State
	damaged  bool // a file was there and could not be read
	unproven bool // a plain file where a sealed one belongs
	checking bool
}

// NewKeeper is the keeper of the licence in the brain folder root.
func NewKeeper(root, version string) *Keeper {
	k := &Keeper{Client: &Client{Version: version}, Now: time.Now, Machine: ThisMachine()}

	if root != "" {
		k.Path = filepath.Join(root, FileName)
	}

	return k
}

func (k *Keeper) now() time.Time {
	if k.Now != nil {
		return k.Now()
	}

	return time.Now()
}

// uid is the id this computer is known by: the machine's, or the random one
// kept with the licence, or a new random one.
func (k *Keeper) uid() string {
	if k.Machine != "" {
		return k.Machine
	}

	if k.state != nil && ValidUID(k.state.UID) {
		return k.state.UID
	}

	return RandomUID()
}

// load reads the state once. Called with mu held.
func (k *Keeper) load() {
	if k.loaded {
		return
	}

	k.loaded = true

	if k.Path == "" {
		return
	}

	raw, err := os.ReadFile(k.Path)
	if os.IsNotExist(err) {
		return
	}

	if err != nil {
		k.damaged = true

		return
	}

	plain := raw
	if vault.IsSealed(raw) {
		if plain, err = vault.ReadFile(k.Path); err != nil {
			k.damaged = true

			return
		}
	} else if vault.Active() != nil {
		k.unproven = true
	}

	var s State
	if err := json.Unmarshal(plain, &s); err != nil || s.LicenseKey == "" {
		k.damaged, k.unproven = true, false

		return
	}

	redact.Add(s.LicenseKey)
	k.state = &s
}

// save writes the state, sealed when the brain is. Called with mu held.
func (k *Keeper) save() error {
	if k.Path == "" || k.state == nil {
		return nil
	}

	b, err := json.MarshalIndent(k.state, "", "  ")
	if err != nil {
		return err
	}

	if err := vault.WriteFile(k.Path, b, 0o600); err != nil {
		return err
	}

	k.damaged, k.unproven = false, false

	return nil
}

// forget removes the state. Called with mu held.
func (k *Keeper) forget() error {
	k.state, k.damaged, k.unproven = nil, false, false

	if k.Path == "" {
		return nil
	}

	if err := os.Remove(k.Path); err != nil && !os.IsNotExist(err) {
		return err
	}

	return nil
}

// statusLocked is Status with mu held.
func (k *Keeper) statusLocked() Status {
	k.load()

	now := k.now()

	if k.state == nil {
		st := Decide(nil, "", now)
		if k.damaged {
			st.State, st.Why = NeedCheck, WhyDamaged
		}

		return st
	}

	st := Decide(k.state, k.uid(), now)

	// A plain file where a sealed one belongs says what it likes: nothing
	// it says counts before a check.
	if k.unproven && st.State != Elsewhere && st.State != Ended {
		st.Pro, st.State, st.Why, st.Features, st.GraceUntil = false, NeedCheck, WhyDamaged, []Feature{}, time.Time{}
	}

	// The latest time read off the clock, so a clock turned back is seen;
	// never moved back itself.
	if st.State != NeedCheck || st.Why != WhyClock {
		if now.After(k.state.Seen) {
			k.state.Seen = now
		}
	}

	return st
}

// Status is what the licence means now.
func (k *Keeper) Status() Status {
	k.mu.Lock()
	defer k.mu.Unlock()

	return k.statusLocked()
}

// Has is whether Pro unlocks f now.
func (k *Keeper) Has(f Feature) bool {
	if k == nil {
		return false
	}

	return k.Status().Has(f)
}

// Due is whether a check should be made now.
func (k *Keeper) Due() bool {
	k.mu.Lock()
	defer k.mu.Unlock()

	k.load()

	if k.state == nil {
		return false
	}

	if k.unproven {
		s := *k.state
		s.Checked = time.Time{}

		return Due(&s, k.uid(), k.now())
	}

	return Due(k.state, k.uid(), k.now())
}

// DeviceTitle is what this computer is called in the buyer's Freemius
// account: the system's name only, never the computer's own name, which is
// often its owner's.
func DeviceTitle() string {
	names := map[string]string{"linux": "Linux", "windows": "Windows", "darwin": "macOS"}

	name := names[runtime.GOOS]
	if name == "" {
		name = runtime.GOOS
	}

	return "PN Scripts Assistant on " + name
}

// Activate activates a typed key on this computer.
func (k *Keeper) Activate(ctx context.Context, typed string) (Status, error) {
	key, err := CleanKey(typed)
	if err != nil {
		return k.Status(), err
	}

	k.mu.Lock()
	k.load()

	if k.state != nil && k.state.UID == k.uid() && k.state.Refused == "" && !k.damaged {
		same := k.state.LicenseKey == key
		k.mu.Unlock()

		if same {
			return k.Check(ctx)
		}

		return k.Status(), ErrHasKey
	}

	uid := k.uid()
	k.mu.Unlock()

	redact.Add(key)

	got, err := k.Client.Activate(ctx, uid, key, DeviceTitle())
	if err != nil {
		if r, ok := IsRefusal(err); ok && r.Why == WhyRemoved {
			r.Why = WhyKey
		}

		return k.Status(), err
	}

	now := k.now()
	s := &State{
		UID: uid, LicenseKey: key, InstallID: got.InstallID,
		ProductID: ProductID, PlanID: got.PlanID, PricingID: got.PricingID, PlanName: got.PlanName,
		Activated: now, Checked: now, Tried: now, Seen: now,
	}

	// What the licence is (its end, whether it is a test one) is read
	// straight away. A check that does not get through leaves the
	// activation standing: Freemius has just said yes.
	if l, err := k.Client.Check(ctx, uid, key, got.InstallID); err == nil {
		s.LicenseID, s.PricingID, s.Expires, s.Test = l.ID, l.PricingID, l.Expires, l.Test
		answered(s, l, now)
	} else if r, ok := IsRefusal(err); ok {
		s.Refused = r.Why
	} else {
		s.Failed = err.Error()
	}

	k.mu.Lock()
	defer k.mu.Unlock()

	k.state = s
	if err := k.save(); err != nil {
		return k.statusLocked(), fmt.Errorf("the licence was activated but could not be kept on this computer: %w", err)
	}

	return k.statusLocked(), nil
}

// answered sets the times of a good check: Freemius's clock when it gave
// one, so a computer whose clock reads earlier is seen.
func answered(s *State, l Licence, now time.Time) {
	s.Checked, s.Tried, s.Seen = now, now, now

	if !l.Date.IsZero() && l.Date.After(now) {
		s.Seen = l.Date
	}
}

// Check asks Freemius about the key on this computer now.
func (k *Keeper) Check(ctx context.Context) (Status, error) {
	k.mu.Lock()
	k.load()

	if k.state == nil {
		k.mu.Unlock()

		return k.Status(), ErrNoKey
	}

	if k.checking {
		k.mu.Unlock()

		return k.Status(), nil
	}

	if k.state.UID != k.uid() {
		k.mu.Unlock()

		return k.Status(), errors.New("this licence was activated on another computer: activate the key here")
	}

	k.checking = true
	uid, key, install := k.state.UID, k.state.LicenseKey, k.state.InstallID
	k.mu.Unlock()

	l, err := k.Client.Check(ctx, uid, key, install)

	k.mu.Lock()
	defer k.mu.Unlock()

	k.checking = false

	// Removed meanwhile (the person pressed Remove while it asked).
	if k.state == nil || k.state.LicenseKey != key {
		return k.statusLocked(), err
	}

	now := k.now()
	s := k.state

	switch r, refused := IsRefusal(err); {
	case err == nil:
		s.LicenseID, s.PlanID, s.PricingID, s.Expires, s.Test = l.ID, l.PlanID, l.PricingID, l.Expires, l.Test
		s.Failed, s.Refused = "", ""
		answered(s, l, now)
	case refused:
		s.Refused, s.Tried = r.Why, now
	default:
		s.Failed, s.Tried = err.Error(), now
	}

	if serr := k.save(); serr != nil && err == nil {
		err = fmt.Errorf("the check was good but could not be kept on this computer: %w", serr)
	}

	return k.statusLocked(), err
}

// Deactivate frees this computer's place on the key and removes it here.
// When Freemius cannot be reached the key stays, unless forget says to
// remove it here anyway (its place is then freed in the Freemius account).
func (k *Keeper) Deactivate(ctx context.Context, forget bool) (Status, error) {
	k.mu.Lock()
	k.load()

	if k.state == nil {
		if k.damaged {
			err := k.forget()
			k.mu.Unlock()

			return k.Status(), err
		}

		k.mu.Unlock()

		return k.Status(), ErrNoKey
	}

	s := *k.state
	elsewhere := s.UID != k.uid()
	k.mu.Unlock()

	var err error

	// A state from another computer is not this computer's place: it is
	// only taken away here.
	if !elsewhere && s.InstallID > 0 {
		err = k.Client.Deactivate(ctx, s.UID, s.LicenseKey, s.InstallID)
		if r, ok := IsRefusal(err); ok && (r.Why == WhyRemoved || r.Why == WhyKey || r.Why == WhyCancelled || r.Why == WhyExpired) {
			err = nil // not active there any more: nothing to free
		}
	}

	if err != nil && !forget {
		return k.Status(), err
	}

	k.mu.Lock()
	defer k.mu.Unlock()

	if ferr := k.forget(); ferr != nil {
		return k.statusLocked(), ferr
	}

	return k.statusLocked(), err
}

// Keep checks the key whenever one is due, until ctx ends. Started with the
// brain; with no key it reads one small file every few minutes and asks
// nothing of anybody.
func (k *Keeper) Keep(ctx context.Context, every time.Duration, logf func(msg string, args ...any)) {
	if every <= 0 {
		every = 5 * time.Minute
	}

	for {
		if k.Due() {
			if st, err := k.Check(ctx); err != nil && logf != nil {
				logf("the Pro licence check did not get through", "state", st.State, "why", err.Error())
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}
