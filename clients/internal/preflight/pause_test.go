package preflight

import (
	"bytes"
	"context"
	"errors"
	"io"
	"runtime"
	"testing"
	"time"
)

/*
 * The first run's Pause (73CM, FirstRun): a running install stops when its
 * context is cancelled, at once, rather than when the download ends. ollama
 * keeps what it fetched, so pulling again goes on where it stopped.
 */
func TestAnInstallStopsWhenItsContextIsCancelled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sleep")
	}

	ctx, cancel := context.WithCancel(context.Background())
	r := Requirement{Name: "slow", InstallCmd: func() []string { return []string{"sleep", "30"} }}

	done := make(chan error, 1)
	start := time.Now()

	go func() { done <- InstallContext(ctx, r, &bytes.Buffer{}) }()

	time.Sleep(200 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a stopped install reported success")
		}

		if !errors.Is(err, ErrPaused) {
			t.Fatalf("a stopped install did not say it was paused: %v", err)
		}

		if time.Since(start) > 10*time.Second {
			t.Fatal("the install ran on after it was stopped")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the install did not stop when its context was cancelled")
	}
}

// A piece that is a download in Go is not started once the run is paused.
func TestAPausedRunStartsNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	for _, r := range []Requirement{
		{Name: "fetched", InstallFunc: func(io.Writer) error { t.Error("a paused run started a download"); return nil }},
		{Name: "cmd", InstallCmd: func() []string { t.Error("a paused run asked for a command"); return []string{"true"} }},
	} {
		if err := InstallContext(ctx, r, &bytes.Buffer{}); !errors.Is(err, ErrPaused) {
			t.Fatalf("%s: a paused run did not say so: %v", r.Name, err)
		}
	}
}
