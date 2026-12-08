package protect

import (
	"errors"
	"testing"
	"time"
)

/*
 * Change looks at what is in force and writes what replaces it under one
 * lock: a second change waits for the first, and is handed what the first
 * left, never what was in force before it.
 */
func TestAChangeWaitsForTheOneBeforeItAndSeesWhatItLeft(t *testing.T) {
	root := t.TempDir()

	Use(Choices{})
	t.Cleanup(func() { Use(Choices{}) })

	if err := Save(root, Choices{Allowed: []string{"/home/you/keys.txt"}}); err != nil {
		t.Fatal(err)
	}

	inside, release := make(chan struct{}), make(chan struct{})
	first, second := make(chan struct{}), make(chan []string, 1)

	// The first takes the exception back, and is held before it is saved.
	go func() {
		defer close(first)

		Change(root, func(now Choices) (Choices, error) {
			close(inside)
			<-release

			now.Allowed = nil

			return now, nil
		})
	}()

	select {
	case <-inside:
	case <-time.After(10 * time.Second):
		t.Fatal("the first change never began")
	}

	// The second sends the exceptions back as it believes they stand.
	secondDone := make(chan struct{})

	go func() {
		defer close(secondDone)

		Change(root, func(now Choices) (Choices, error) {
			second <- now.Allowed

			return now, nil
		})
	}()

	select {
	case saw := <-second:
		t.Fatalf("the second change looked while the first was not yet saved, and saw %v", saw)
	case <-time.After(200 * time.Millisecond):
	}

	close(release)

	select {
	case saw := <-second:
		if len(saw) != 0 {
			t.Errorf("the second change was handed %v, not what the first left", saw)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the second change never ran")
	}

	<-first

	// And the second has saved: it was only waited for until it looked,
	// so its save could land in the test after this one and put what is
	// in force there back to nothing (seen once in CI, 08.12.2026).
	select {
	case <-secondDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the second change never ended")
	}

	if now := InForce().Allowed; len(now) != 0 {
		t.Errorf("in force after both: %v", now)
	}

	if kept := Load(root).Allowed; len(kept) != 0 {
		t.Errorf("written after both: %v", kept)
	}
}

func TestAChangeRefusedWritesNothing(t *testing.T) {
	root := t.TempDir()

	Use(Choices{})
	t.Cleanup(func() { Use(Choices{}) })

	if err := Save(root, Choices{Extra: []string{"/home/you/private"}}); err != nil {
		t.Fatal(err)
	}

	no := errors.New("no")

	got, err := Change(root, func(now Choices) (Choices, error) {
		now.Extra = nil

		return now, no
	})

	if !errors.Is(err, no) || len(got.Extra) != 1 || len(InForce().Extra) != 1 || len(Load(root).Extra) != 1 {
		t.Errorf("a refused change: %v, given %+v, in force %+v, written %+v", err, got, InForce(), Load(root))
	}
}
