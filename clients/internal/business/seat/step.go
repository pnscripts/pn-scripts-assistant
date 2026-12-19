package seat

import (
	"sync"
	"time"
)

/*
 * Steps in the office folder.
 *
 * The folder is on a share or a drive, and those hang. Every step in it
 * is done beside the caller, who waits a limited time and is then told
 * the folder is away. Three things hold for every such step:
 *
 *   - One at a time (the gate): a share that hangs holds one goroutine,
 *     never one more for every look, and everybody else is told "away".
 *   - What a step found is handed over on a channel, and only to a caller
 *     who is still waiting. A caller who gave up reads nothing of it, then
 *     or later: a step that comes back late has nobody to tell.
 *   - What a late step WROTE is still in the folder. A step that makes
 *     something the keeper must then hold (an office's key, a request to
 *     join, a new manifest) says what to do with it when it comes back to
 *     nobody (late): take it up, or take it back. The gate is held until
 *     that is done, so no other step meets the folder in between.
 *
 * Files large enough to take minutes go another way (carry): a lane of
 * their own beside the gate, so the looks and the small writes go on
 * while a document is on its way, and a limit on standing still instead
 * of a limit on the whole: a file is given as long as it keeps coming.
 */

func away(what string) error { return refuse(FolderAway, "%s", what) }

/*
 * stepIn does step beside the caller and waits for it at most d. late,
 * when not nil, is called with what the step gave when it came back after
 * the caller gave up, before the gate is free again.
 */
func stepIn[T any](k *Keeper, d time.Duration, step func() (T, error), late func(T, error)) (T, error) {
	var zero T

	k.once.Do(func() { k.gate = make(chan struct{}, 1) })
	k.steps.Add(1)

	if d <= 0 {
		d = 15 * time.Second
	}

	limit := time.NewTimer(d)
	defer limit.Stop()

	select {
	case k.gate <- struct{}{}:
	case <-limit.C:
		return zero, away("the office folder does not answer")
	}

	type result struct {
		v   T
		err error
	}

	var (
		mu           sync.Mutex
		gaveUp, came bool
		done         = make(chan result, 1)
	)

	go func() {
		defer func() { <-k.gate }()

		if hook := k.inStep.Load(); hook != nil {
			(*hook)()
		}

		v, err := step()

		mu.Lock()

		if gaveUp {
			mu.Unlock()

			if late != nil {
				late(v, err)
			}

			return
		}

		came = true
		done <- result{v, err}

		mu.Unlock()
	}()

	select {
	case r := <-done:
		return r.v, r.err
	case <-limit.C:
		mu.Lock()

		if came {
			mu.Unlock()

			r := <-done

			return r.v, r.err
		}

		gaveUp = true

		mu.Unlock()

		return zero, away("the office folder does not answer")
	}
}

// within is stepIn for a step that gives nothing back.
func (k *Keeper) within(d time.Duration, step func() error) error {
	_, err := stepIn(k, d, func() (struct{}, error) { return struct{}{}, step() }, nil)

	return err
}

// within2 is within for a step that wrote something the keeper must then
// hold: late is told how it ended when it came back to nobody.
func (k *Keeper) within2(step func() error, late func(err error)) error {
	_, err := stepIn(k, k.wait(), func() (struct{}, error) { return struct{}{}, step() }, func(_ struct{}, err error) { late(err) })

	return err
}

// Carry is a large file on its way to or from the office folder.
type Carry struct {
	Name string `json:"name"`
	Done int64  `json:"done"` // bytes so far
	Of   int64  `json:"of"`
}

/*
 * carry brings one file over in its own lane: work reads and writes it a
 * piece at a time and calls tick after every piece. The caller waits for
 * as long as pieces keep coming; when none came for longer than a long
 * step may take, the folder is away (and what work does after that is
 * told to late, when there is one: a file that arrived whole after all is
 * taken up). One file at a time: a second one is told "away" after
 * the wait of a short step, so a share that hangs holds one goroutine
 * here too.
 */
func (k *Keeper) carry(name string, of int64, work func(tick func(n int64)) error, late func(err error)) error {
	k.laneOnce.Do(func() { k.lane = make(chan struct{}, 1) })
	k.steps.Add(1)

	wait := time.NewTimer(k.wait())

	select {
	case k.lane <- struct{}{}:
		wait.Stop()
	case <-wait.C:
		return away("another file is still on its way to or from the office folder")
	}

	var (
		mu           sync.Mutex
		gaveUp, came bool
		moved        int64
		last         = time.Now()
		done         = make(chan error, 1)
	)

	k.carrying.Store(&Carry{Name: name, Of: of})

	go func() {
		defer func() {
			k.carrying.Store(nil)
			<-k.lane
		}()

		err := work(func(n int64) {
			if hook := k.inPiece.Load(); hook != nil {
				(*hook)()
			}

			mu.Lock()
			moved += n
			last = time.Now()
			at := moved
			mu.Unlock()

			k.carrying.Store(&Carry{Name: name, Done: at, Of: of})
		})

		mu.Lock()

		if !gaveUp {
			came = true
			done <- err
		}

		given := gaveUp

		mu.Unlock()

		// It came back to nobody: what it wrote is taken up, before the
		// lane is free for the next file.
		if given && late != nil {
			late(err)
		}
	}()

	still := k.longWait()

	every := still / 4
	if every > 250*time.Millisecond {
		every = 250 * time.Millisecond
	}

	look := time.NewTicker(every)
	defer look.Stop()

	for {
		select {
		case err := <-done:
			return err
		case <-look.C:
			mu.Lock()

			if came {
				mu.Unlock()

				return <-done
			}

			if time.Since(last) > still {
				gaveUp = true

				mu.Unlock()

				return away("the office folder stopped answering while a file was on its way")
			}

			mu.Unlock()
		}
	}
}

// Carrying is the large file on its way now, or nil.
func (k *Keeper) Carrying() *Carry { return k.carrying.Load() }
