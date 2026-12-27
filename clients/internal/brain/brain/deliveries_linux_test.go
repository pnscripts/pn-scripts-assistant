package brain

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/protect"
	"pn-scripts-assistant/internal/business/library"
	"pn-scripts-assistant/internal/business/office"
)

// A pipe by a document's name never opens: it is no document, and nothing
// waits behind it.
func TestAPipeAmongTheDocumentsHoldsUpNothing(t *testing.T) {
	b := newlyInstalled(t)

	pipe := filepath.Join(places.Knowledge(b.Root), "pipe.txt")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skip(err)
	}

	// Whatever still waits to open it is let go at the end.
	t.Cleanup(func() {
		if f, err := os.OpenFile(pipe, os.O_RDWR, 0); err == nil {
			f.Close()
		}
	})

	if err := os.Symlink(pipe, filepath.Join(places.Knowledge(b.Root), "to pipe.txt")); err != nil {
		t.Fatal(err)
	}

	path := delivered(t, b, "Цени 2027.txt", pricesText)

	// Ended and waited for: a round that goes on writes into the folder
	// while it is removed.
	round, stop := context.WithCancel(context.Background())
	over := make(chan struct{})

	go func() {
		defer close(over)
		b.readingRound(round)
	}()

	t.Cleanup(func() { stop(); <-over })

	soon(t, 8*time.Second, "the reading waits for a pipe", func() bool { return inTheIndex(t, b, path) })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := learning.WholeTextOf(ctx, pipe); err == nil {
		t.Error("a pipe was read as a document")
	}
}

// Refresh on the Business page looks at the folder and answers: documents
// that are slow to read are read beside it.
func TestARoundOfTheOfficeDoesNotWaitForSlowDocuments(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pdftotext"), []byte("#!/bin/sh\nexec sleep 4\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	w := newOfficeWorld(t)
	admin := w.start(3)
	b := w.brain()
	w.join(admin, b, "Maria", office.Member, false)
	b.ollama.BaseURL = "http://127.0.0.1:9" // no model server, whatever runs here

	protect.OwnFolder(b.Root)
	learning.SetBrainRoot(b.Root)
	t.Cleanup(func() { protect.OwnFolder(""); learning.SetBrainRoot("") })

	for _, name := range []string{"a.pdf", "b.pdf"} {
		if _, err := admin.PublishToOffice(library.Document, written(t, filepath.Join(t.TempDir(), name), "%PDF-1.4 "+name)); err != nil {
			t.Fatal(err)
		}
	}

	began := time.Now()
	b.OfficeRound(context.Background())

	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("the round took %s", took)
	}

	soon(t, 20*time.Second, "the documents were not read after it", func() bool { return b.passageIdx.arrived.Load() == 0 })

	if !inTheIndex(t, b, filepath.Join(places.Office(b.Root), "a.pdf")) {
		t.Error("the documents were not read after it")
	}
}
