package seat

import (
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"
)

// oldState is a state as the tree before the review's fixes wrote it:
// only the fields that tree had.
func oldState(t *testing.T, raw []byte) []byte {
	t.Helper()

	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}

	had := map[string]bool{
		"v": true, "seat": true, "name": true, "seat_key": true, "admin_key": true, "pinned": true, "folder": true,
		"office_id": true, "office_name": true, "asked": true, "member": true, "manifest": true, "version": true,
		"seen": true, "deeds": true, "lines": true, "requests": true, "former": true,
	}

	for name := range all {
		if !had[name] {
			delete(all, name)
		}
	}

	out, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// resting is whether no step of k is in the folder now.
func (k *Keeper) resting() bool {
	k.once.Do(func() { k.gate = make(chan struct{}, 1) })

	return len(k.gate) == 0
}

// slowPieces makes every piece of a large file take a while, as over a
// slow share, and counts them.
func slowPieces(k *Keeper, each time.Duration, count *atomic.Int64) {
	hook := func() {
		count.Add(1)
		time.Sleep(each)
	}

	k.inPiece.Store(&hook)
}

// slowSteps makes every step in the folder begin late.
func slowSteps(k *Keeper, each time.Duration) {
	hook := func() { time.Sleep(each) }

	k.inStep.Store(&hook)
}
