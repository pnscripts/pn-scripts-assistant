package pro

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/redact"
	"pn-scripts-assistant/internal/brain/vault"
)

// clock is a clock a test moves by hand.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.at }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// keeperOn is a keeper with a scratch folder, talking to the stand-in.
func keeperOn(t *testing.T, f *fakeFreemius, base string) (*Keeper, *clock) {
	t.Helper()

	c := &clock{at: time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)}
	f.set(func(f *fakeFreemius) { f.date = c.at })

	k := &Keeper{
		Path:    filepath.Join(t.TempDir(), FileName),
		Client:  &Client{Base: base, Version: "9.9.9", HTTP: &http.Client{Timeout: 5 * time.Second}},
		Now:     c.now,
		Machine: machine,
	}

	return k, c
}

// sealed runs the test with a brain key in force, as the program does.
func sealed(t *testing.T) *vault.Key {
	t.Helper()

	key, err := vault.Generate()
	if err != nil {
		t.Fatal(err)
	}

	vault.Use(key)
	t.Cleanup(func() { vault.Use(nil) })

	return key
}

func activated(t *testing.T) (*Keeper, *clock, *fakeFreemius) {
	t.Helper()

	f, srv := newFake(t, testKey)
	k, c := keeperOn(t, f, srv.URL)

	st, err := k.Activate(context.Background(), "  "+testKey+"\n")
	if err != nil {
		t.Fatal(err)
	}

	if !st.Pro || st.State != Active || !st.Has(Templates) {
		t.Fatalf("after activation: %+v", st)
	}

	return k, c, f
}

func TestActivatingAKeyUnlocksProAndKeepsItSealed(t *testing.T) {
	sealed(t)

	k, _, f := activated(t)

	info, err := os.Stat(k.Path)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm() != 0o600 {
		t.Errorf("the licence file is %v", info.Mode().Perm())
	}

	raw, _ := os.ReadFile(k.Path)
	if bytes.Contains(raw, []byte(testKey)) || !vault.IsSealed(raw) {
		t.Error("the key is readable on disk")
	}

	if st := k.Status(); st.KeyEnd != "ghij" || st.Plan != "pro" || st.Lifetime || st.Expires == nil {
		t.Errorf("status %+v", st)
	}

	if a, c, _ := f.counts(); a != 1 || c != 1 {
		t.Errorf("activations %d, checks %d", a, c)
	}

	if strings.Contains(redact.Text("key "+testKey), testKey) {
		t.Error("the key is not taken out of what is logged")
	}

	// A new start reads the same licence.
	again := &Keeper{Path: k.Path, Client: k.Client, Now: k.Now, Machine: machine}
	if st := again.Status(); !st.Pro {
		t.Errorf("after a new start: %+v", st)
	}
}

func TestTheSameKeyTypedAgainIsCheckedNotActivatedTwice(t *testing.T) {
	k, _, f := activated(t)

	if st, err := k.Activate(context.Background(), testKey); err != nil || !st.Pro {
		t.Fatal(st, err)
	}

	if a, c, _ := f.counts(); a != 1 || c != 2 {
		t.Errorf("activations %d, checks %d", a, c)
	}

	if _, err := k.Activate(context.Background(), "sk_AnotherKey000000000000000000"); !errors.Is(err, ErrHasKey) {
		t.Errorf("a second key over an active one: %v", err)
	}
}

func TestARefusedActivationKeepsNothing(t *testing.T) {
	for code, why := range map[string]string{"license_utilized": WhyUsed, "invalid_license_key": WhyKey, "license_expired": WhyExpired} {
		f, srv := newFake(t, testKey)
		f.set(func(f *fakeFreemius) { f.activateErr = code })
		k, _ := keeperOn(t, f, srv.URL)

		st, err := k.Activate(context.Background(), testKey)
		if r, ok := IsRefusal(err); !ok || r.Why != why {
			t.Errorf("%s: %v", code, err)
		}

		if st.Pro || st.State != Free {
			t.Errorf("%s: %+v", code, st)
		}

		if _, err := os.Stat(k.Path); !os.IsNotExist(err) {
			t.Errorf("%s: a file was kept", code)
		}
	}

	k := &Keeper{Path: filepath.Join(t.TempDir(), FileName), Client: &Client{}, Machine: machine}
	if _, err := k.Activate(context.Background(), "nope"); err == nil {
		t.Error("a typed word was sent as a key")
	}
}

func TestProSurvivesTwoWeeksWithoutTheInternetAndNoMore(t *testing.T) {
	k, c, f := activated(t)

	f.set(func(f *fakeFreemius) { f.down = true })
	c.add(CheckEvery)

	if !k.Due() {
		t.Fatal("no check due after a day")
	}

	st, err := k.Check(context.Background())
	if err == nil {
		t.Fatal("a check against a server that is down went through")
	}

	if !st.Pro || st.State != Offline || st.GraceUntil.IsZero() {
		t.Errorf("a day later, offline: %+v", st)
	}

	if k.Due() {
		t.Error("checked again straight after a failure")
	}

	c.add(GraceOffline - CheckEvery - time.Minute)

	if st := k.Status(); !st.Pro {
		t.Errorf("on the last day of grace: %+v", st)
	}

	c.add(2 * time.Minute)

	if st := k.Status(); st.Pro || st.State != NeedCheck || st.Why != WhyStale {
		t.Errorf("past the grace: %+v", st)
	}

	f.set(func(f *fakeFreemius) { f.down = false; f.date = c.now() })

	if st, err := k.Check(context.Background()); err != nil || !st.Pro || st.State != Active {
		t.Errorf("back online: %+v %v", st, err)
	}
}

func TestARefundOrCancellationEndsPro(t *testing.T) {
	for name, change := range map[string]func(*fakeFreemius){
		"cancelled":           func(f *fakeFreemius) { f.cancelled = true },
		"removed in account":  func(f *fakeFreemius) { f.installs = map[int64]string{} },
		"answered by another": func(f *fakeFreemius) { f.plugin = 4 },
	} {
		k, c, f := activated(t)
		f.set(change)
		c.add(CheckEvery)

		st, err := k.Check(context.Background())
		if _, ok := IsRefusal(err); !ok {
			t.Errorf("%s: %v", name, err)
		}

		if st.Pro || st.State != Ended {
			t.Errorf("%s: %+v", name, st)
		}

		c.add(40 * 24 * time.Hour)

		if k.Due() {
			t.Errorf("%s: a refused key is asked about again", name)
		}

		// A new key may be activated over a refused one.
		f.set(func(f *fakeFreemius) { f.cancelled, f.plugin = false, ProductID; f.date = c.now() })

		if st, err := k.Activate(context.Background(), testKey); err != nil || !st.Pro {
			t.Errorf("%s: activating again: %+v %v", name, st, err)
		}
	}
}

func TestARenewalIsLearnedByTheNextCheck(t *testing.T) {
	k, c, f := activated(t)

	// The end date passes with the computer off the internet.
	c.add(334*24*time.Hour + GraceExpired + time.Hour)
	f.set(func(f *fakeFreemius) { f.down = true })

	if st := k.Status(); st.Pro || st.Why != WhyExpired && st.Why != WhyStale {
		t.Errorf("past the end: %+v", st)
	}

	f.set(func(f *fakeFreemius) { f.down = false; f.expires = "2028-12-10 12:00:00"; f.date = c.now() })

	st, err := k.Check(context.Background())
	if err != nil || !st.Pro || st.Expires.Year() != 2028 {
		t.Errorf("renewed: %+v %v", st, err)
	}
}

func TestATurnedBackClockNeedsACheck(t *testing.T) {
	k, c, f := activated(t)

	c.add(-3 * 24 * time.Hour)

	if st := k.Status(); st.Pro || st.Why != WhyClock {
		t.Errorf("clock turned back three days: %+v", st)
	}

	if !k.Due() {
		t.Error("no check is due")
	}

	// Freemius's clock says it is still three days later: the check does
	// not make a turned-back clock good.
	_, _ = k.Check(context.Background())

	if st := k.Status(); st.Pro {
		t.Errorf("a check from a turned-back clock unlocked Pro: %+v", st)
	}

	// The clock set right again.
	c.add(3 * 24 * time.Hour)
	f.set(func(f *fakeFreemius) { f.date = c.now() })

	if st, err := k.Check(context.Background()); err != nil || !st.Pro {
		t.Errorf("clock right again: %+v %v", st, err)
	}
}

func TestALicenceCopiedToAnotherComputerIsNotPro(t *testing.T) {
	k, _, f := activated(t)

	other := &Keeper{Path: k.Path, Client: k.Client, Now: k.Now, Machine: "ffffffffffffffffffffffffffffffff"}

	if st := other.Status(); st.Pro || st.State != Elsewhere {
		t.Errorf("on another computer: %+v", st)
	}

	if other.Due() {
		t.Error("another computer's licence is checked")
	}

	if _, err := other.Check(context.Background()); err == nil {
		t.Error("another computer's licence was checked")
	}

	// Activated there on its own place.
	if st, err := other.Activate(context.Background(), testKey); err != nil || !st.Pro {
		t.Errorf("activated on the other computer: %+v %v", st, err)
	}

	if a, _, _ := f.counts(); a != 2 {
		t.Errorf("activations %d", a)
	}
}

// edit changes the licence file in place, as somebody with an editor would.
func edit(t *testing.T, path string, change func(m map[string]any)) {
	t.Helper()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}

	change(m)

	b, _ := json.Marshal(m)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAnEditedLicenceFileDoesNotUnlockPro(t *testing.T) {
	cases := map[string]struct {
		change func(m map[string]any)
		state  string
	}{
		"another plan":             {func(m map[string]any) { m["plan_id"] = PlanID + 1 }, NeedCheck},
		"another product":          {func(m map[string]any) { m["product_id"] = 1 }, NeedCheck},
		"checked in the future":    {func(m map[string]any) { m["checked"] = "2031-01-01T00:00:00Z" }, NeedCheck},
		"refusal taken out, stale": {func(m map[string]any) { m["checked"] = "2026-01-01T00:00:00Z"; m["seen"] = "2026-01-01T00:00:00Z" }, NeedCheck},
		"another computer's id":    {func(m map[string]any) { m["uid"] = "ffffffffffffffffffffffffffffffff" }, Elsewhere},
		"no id":                    {func(m map[string]any) { delete(m, "uid") }, Elsewhere},
	}

	for name, c := range cases {
		k, _, _ := activated(t)
		edit(t, k.Path, c.change)

		fresh := &Keeper{Path: k.Path, Client: k.Client, Now: k.Now, Machine: machine}

		if st := fresh.Status(); st.Pro || st.State != c.state {
			t.Errorf("%s: %+v", name, st)
		}
	}
}

func TestAPlainFileWhereASealedOneBelongsWaitsForACheck(t *testing.T) {
	sealed(t)

	f, srv := newFake(t, testKey)
	k, c := keeperOn(t, f, srv.URL)

	// What a sealed brain never writes: a plain file saying Pro, made by hand.
	end := c.now().Add(300 * 24 * time.Hour)
	forged := State{UID: machine, LicenseKey: testKey, InstallID: 4242, ProductID: ProductID, PlanID: PlanID,
		Expires: &end, Activated: c.now(), Checked: c.now(), Seen: c.now()}
	b, _ := json.Marshal(forged)

	if err := os.WriteFile(k.Path, b, 0o600); err != nil {
		t.Fatal(err)
	}

	if st := k.Status(); st.Pro || st.State != NeedCheck || st.Why != WhyDamaged {
		t.Fatalf("a forged plain file: %+v", st)
	}

	if !k.Due() {
		t.Error("no check is due for a forged file")
	}

	// Freemius does not know install 4242 on this computer.
	if st, err := k.Check(context.Background()); err == nil || st.Pro {
		t.Errorf("the forged file passed a check: %+v %v", st, err)
	}
}

func TestAPlainFileFromBeforeSealingIsProvedByACheck(t *testing.T) {
	k, c, f := activated(t) // written plain: no brain key yet

	sealed(t)

	fresh := &Keeper{Path: k.Path, Client: k.Client, Now: k.Now, Machine: machine}
	if st := fresh.Status(); st.Pro {
		t.Fatalf("a plain file unlocked a sealed brain: %+v", st)
	}

	f.set(func(f *fakeFreemius) { f.date = c.now() })

	if st, err := fresh.Check(context.Background()); err != nil || !st.Pro {
		t.Fatalf("checked: %+v %v", st, err)
	}

	raw, _ := os.ReadFile(k.Path)
	if !vault.IsSealed(raw) {
		t.Error("the proved licence was not sealed")
	}
}

func TestADamagedFileIsNoKeyAndCanBeRemoved(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)

	for _, junk := range [][]byte{[]byte("{not json"), []byte(`{"uid":"x"}`), append(vault.Seal0(), 1, 2, 3)} {
		if err := os.WriteFile(path, junk, 0o600); err != nil {
			t.Fatal(err)
		}

		k := &Keeper{Path: path, Client: &Client{}, Machine: machine}

		if st := k.Status(); st.Pro || st.Why != WhyDamaged {
			t.Errorf("%q: %+v", junk, st)
		}

		if k.Due() {
			t.Errorf("%q: a check is due with no key to check", junk)
		}

		if _, err := k.Deactivate(context.Background(), false); err != nil {
			t.Errorf("%q: %v", junk, err)
		}

		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%q: still there", junk)
		}
	}
}

func TestRemovingTheKeyFreesItsPlace(t *testing.T) {
	k, _, f := activated(t)

	st, err := k.Deactivate(context.Background(), false)
	if err != nil || st.Pro || st.State != Free {
		t.Fatalf("%+v %v", st, err)
	}

	if _, _, d := f.counts(); d != 1 {
		t.Errorf("deactivations %d", d)
	}

	if _, err := os.Stat(k.Path); !os.IsNotExist(err) {
		t.Error("the file is still there")
	}

	if _, err := k.Deactivate(context.Background(), false); !errors.Is(err, ErrNoKey) {
		t.Errorf("removing nothing: %v", err)
	}
}

func TestRemovingWithoutTheInternetKeepsTheKeyUnlessToldToForget(t *testing.T) {
	k, _, f := activated(t)
	f.set(func(f *fakeFreemius) { f.down = true })

	if st, err := k.Deactivate(context.Background(), false); err == nil || !st.Pro {
		t.Fatalf("offline removal: %+v %v", st, err)
	}

	if _, err := os.Stat(k.Path); err != nil {
		t.Fatal("the key was dropped while its place was not freed")
	}

	if st, err := k.Deactivate(context.Background(), true); err == nil || st.Pro || st.State != Free {
		t.Errorf("forgotten: %+v %v", st, err)
	}

	if _, err := os.Stat(k.Path); !os.IsNotExist(err) {
		t.Error("forget left the file")
	}
}

func TestRemovingAKeyAlreadyGoneAtFreemiusSucceeds(t *testing.T) {
	k, _, f := activated(t)
	f.set(func(f *fakeFreemius) { f.installs = map[int64]string{} })

	if st, err := k.Deactivate(context.Background(), false); err != nil || st.State != Free {
		t.Errorf("%+v %v", st, err)
	}
}

func TestAKeyRemovedWhileACheckRunsStaysRemoved(t *testing.T) {
	k, c, f := activated(t)
	c.add(CheckEvery)

	f.set(func(f *fakeFreemius) { f.date = c.now() })

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(2)

		go func() { defer wg.Done(); _, _ = k.Check(context.Background()) }()
		go func() { defer wg.Done(); _ = k.Status() }()
	}

	wg.Wait()

	if _, err := k.Deactivate(context.Background(), false); err != nil {
		t.Fatal(err)
	}

	if st, _ := k.Check(context.Background()); st.Pro || st.State != Free {
		t.Errorf("after removal: %+v", st)
	}

	if _, err := os.Stat(k.Path); !os.IsNotExist(err) {
		t.Error("a check wrote the removed key back")
	}
}

func TestAnAnswerAboutAKeyReplacedMeanwhileChangesNothing(t *testing.T) {
	k, c, f := activated(t)
	c.add(CheckEvery)

	hold := make(chan struct{})
	f.set(func(f *fakeFreemius) { f.hold, f.date = hold, c.now() })

	done := make(chan error, 1)
	go func() { _, err := k.Check(context.Background()); done <- err }()

	// Wait until the check is with the stand-in.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		f.mu.Lock()
		taken := f.hold == nil
		f.mu.Unlock()

		if taken {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("the check never reached the stand-in")
		}
	}

	// Meanwhile the key is removed and another one activated.
	if _, err := k.Deactivate(context.Background(), false); err != nil {
		t.Fatal(err)
	}

	other := "sk_TheSecondKey000000000000000"
	f.set(func(f *fakeFreemius) { f.key = other })

	if st, err := k.Activate(context.Background(), other); err != nil || !st.Pro {
		t.Fatalf("second key: %+v %v", st, err)
	}

	close(hold)

	// The first check is answered for a key that is gone ("not found").
	<-done

	if st := k.Status(); !st.Pro || st.State != Active {
		t.Errorf("the answer about the old key ended the new one: %+v", st)
	}
}

func TestKeepChecksWhenDueAndStops(t *testing.T) {
	k, c, f := activated(t)
	c.add(CheckEvery + time.Minute)
	f.set(func(f *fakeFreemius) { f.date = c.now() })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() { k.Keep(ctx, 10*time.Millisecond, nil); close(done) }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, checks, _ := f.counts(); checks >= 2 {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("no check was made")
		}

		time.Sleep(10 * time.Millisecond)
	}

	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Keep did not stop")
	}

	if _, checks, _ := f.counts(); checks > 3 {
		t.Errorf("%d checks for one that was due", checks)
	}
}

func TestNoFolderKeepsNothing(t *testing.T) {
	k := NewKeeper("", "1.0.0")

	if k.Path != "" || k.Status().Pro || k.Due() {
		t.Errorf("%+v", k.Status())
	}

	var none *Keeper
	if none.Has(Templates) {
		t.Error("a nil keeper unlocked Pro")
	}

	if got := DeviceTitle(); !strings.HasPrefix(got, "PN Scripts Assistant on ") {
		t.Errorf("device title %q", got)
	}

	host, _ := os.Hostname()
	if host != "" && strings.Contains(DeviceTitle(), host) {
		t.Error("the device title names the computer")
	}
}
