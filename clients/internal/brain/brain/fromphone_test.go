package brain

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A real, small JPEG beginning and a PNG beginning: what the first bytes
// of a camera's photo say.
var (
	jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{0x11}, 600)...)
	pngBytes  = append([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}, bytes.Repeat([]byte{0x22}, 600)...)
)

func phoneBrain(t *testing.T) *Brain {
	t.Helper()

	return &Brain{Root: t.TempDir()}
}

func TestAPhotoFromAPhoneIsKeptInTheBrain(t *testing.T) {
	b := phoneBrain(t)
	at := time.Date(2026, 12, 19, 10, 45, 12, 0, time.UTC)

	path, err := b.AddFromPhone("image.jpg", bytes.NewReader(jpegBytes), at)
	if err != nil {
		t.Fatal(err)
	}

	if want := filepath.Join(b.Root, FromPhoneFolder, "photo-2026-12-19-104512.jpg"); path != want {
		t.Errorf("kept at %s, want %s", path, want)
	}

	kept, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(kept, jpegBytes) {
		t.Errorf("what was kept is not what was handed over: %v", err)
	}

	if info, _ := os.Stat(path); info != nil && info.Mode().Perm() != 0o600 && os.PathSeparator == '/' {
		t.Errorf("kept readable by others: %v", info.Mode())
	}

	// A second photo in the same second is a second file, never the first
	// written over.
	second, err := b.AddFromPhone("image.jpg", bytes.NewReader(jpegBytes), at)
	if err != nil {
		t.Fatal(err)
	}

	if second == path || !strings.HasSuffix(second, "photo-2026-12-19-104512 (2).jpg") {
		t.Errorf("the second photo was kept at %s", second)
	}

	// A name the person gave is kept.
	named, err := b.AddFromPhone("Receipt March.PNG", bytes.NewReader(pngBytes), at)
	if err != nil {
		t.Fatal(err)
	}

	if filepath.Base(named) != "Receipt March.png" {
		t.Errorf("kept as %q", filepath.Base(named))
	}
}

func TestWhatAPhoneMayNotHandOver(t *testing.T) {
	at := time.Now()

	for name, body := range map[string][]byte{
		"../../outside.jpg":       jpegBytes,
		"..":                      jpegBytes,
		".hidden.jpg":             jpegBytes,
		"run.sh":                  []byte("#!/bin/sh\necho hello\n"),
		"program.exe":             []byte("MZ\x90\x00"),
		"page.html":               []byte("<html><script>alert(1)</script></html>"),
		"photo.jpg":               []byte("<html><script>alert(1)</script></html>"),
		"photo.png":               jpegBytes,
		"empty.jpg":               {},
		"a:b.jpg":                 jpegBytes,
		"CON.jpg":                 jpegBytes,
		"picture.svg":             []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"),
		"/etc/cron.d/job.jpg/..":  jpegBytes,
		"C:\\Windows\\thing.dll":  []byte("MZ"),
		"no-extension":            jpegBytes,
		"archive.zip":             []byte("PK\x03\x04"),
		"macro.docm":              []byte("PK\x03\x04"),
		"double.jpg.exe":          jpegBytes,
		"trailing-space.exe ":     []byte("MZ"),
		"script.JS":               []byte("alert(1)"),
		"\x00.jpg":                jpegBytes,
		"photo.jpg\x00.exe":       jpegBytes,
		"sub/dir/../../../up.png": pngBytes,
	} {
		b := phoneBrain(t)

		path, err := b.AddFromPhone(name, bytes.NewReader(body), at)

		// A path with folders is cut to its last name, and that name may be
		// a fine one: then it is kept inside the folder, which is the point.
		if err == nil {
			inside := filepath.Join(b.Root, FromPhoneFolder)

			if filepath.Dir(path) != inside {
				t.Errorf("%q was kept outside the folder, at %s", name, path)
			}

			base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
			if _, picture := phonePictures[strings.ToLower(filepath.Ext(base))]; !picture {
				t.Errorf("%q was taken, at %s", name, path)
			}

			continue
		}

		if !errors.Is(err, ErrNotTaken) {
			t.Errorf("%q: refused with %v, which the page cannot say", name, err)
		}

		entries, _ := os.ReadDir(filepath.Join(b.Root, FromPhoneFolder))
		if len(entries) != 0 {
			t.Errorf("%q was refused and still left %d file(s)", name, len(entries))
		}
	}
}

func TestAFileFromAPhoneHasALimit(t *testing.T) {
	b := phoneBrain(t)

	big := append(append([]byte{}, jpegBytes...), make([]byte, MostFromPhoneBytes)...)

	_, err := b.AddFromPhone("holiday.jpg", bytes.NewReader(big), time.Now())
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("a file over the limit: %v", err)
	}

	entries, _ := os.ReadDir(filepath.Join(b.Root, FromPhoneFolder))
	if len(entries) != 0 {
		t.Error("the part that was read was left behind")
	}
}

// The folder is one the program makes: a brain that moved is followed,
// and a ghost of it holding only this folder is folded in, not left.
func TestTheFolderFromThePhoneIsTheProgramsOwn(t *testing.T) {
	for _, name := range madeInABrain() {
		if name == FromPhoneFolder {
			return
		}
	}

	t.Error("from-phone is not among the names the program makes in a brain")
}

// A phone cannot fill the disk of the computer: when the folder holds as
// much as it may, the next file is refused whole, and what is there stays.
func TestTheFolderFromThePhoneHasALimit(t *testing.T) {
	b := phoneBrain(t)
	at := time.Date(2026, 12, 19, 10, 45, 12, 0, time.UTC)

	was := mostFromPhoneFolderBytes
	mostFromPhoneFolderBytes = int64(2*len(jpegBytes) + 10)

	t.Cleanup(func() { mostFromPhoneFolderBytes = was })

	for i := 0; i < 2; i++ {
		if _, err := b.AddFromPhone("image.jpg", bytes.NewReader(jpegBytes), at); err != nil {
			t.Fatalf("file %d: %v", i+1, err)
		}
	}

	if _, err := b.AddFromPhone("image.jpg", bytes.NewReader(jpegBytes), at); !errors.Is(err, ErrFromPhoneFull) {
		t.Fatalf("a third file into a full folder: %v", err)
	}

	left, err := os.ReadDir(filepath.Join(b.Root, FromPhoneFolder))
	if err != nil || len(left) != 2 {
		t.Fatalf("%d files in the folder, want the two that fitted: %v", len(left), err)
	}

	// Room made at the computer is room again.
	if err := os.Remove(filepath.Join(b.Root, FromPhoneFolder, left[0].Name())); err != nil {
		t.Fatal(err)
	}

	if _, err := b.AddFromPhone("image.jpg", bytes.NewReader(jpegBytes), at); err != nil {
		t.Errorf("after room was made: %v", err)
	}
}

// Many files at once do not get past the limit together: each is counted
// after the ones before it.
func TestManyFilesAtOnceStayWithinTheFoldersLimit(t *testing.T) {
	b := phoneBrain(t)
	at := time.Date(2026, 12, 19, 10, 45, 12, 0, time.UTC)

	was := mostFromPhoneFolderBytes
	mostFromPhoneFolderBytes = int64(3 * len(jpegBytes))

	t.Cleanup(func() { mostFromPhoneFolderBytes = was })

	var (
		wg   sync.WaitGroup
		kept atomic.Int32
	)

	for i := 0; i < 24; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			if _, err := b.AddFromPhone(fmt.Sprintf("scan-%d.jpg", i), bytes.NewReader(jpegBytes), at); err == nil {
				kept.Add(1)
			} else if !errors.Is(err, ErrFromPhoneFull) {
				t.Errorf("file %d: %v", i, err)
			}
		}()
	}

	wg.Wait()

	left, _ := os.ReadDir(filepath.Join(b.Root, FromPhoneFolder))
	if kept.Load() != 3 || len(left) != 3 {
		t.Errorf("%d files were taken and %d are in the folder, want the 3 that fit", kept.Load(), len(left))
	}
}

// slowPhone hands over its first bytes and then nothing until it is let go.
type slowPhone struct {
	first []byte
	wait  chan struct{}
	rest  []byte
}

func (s *slowPhone) Read(p []byte) (int, error) {
	if len(s.first) > 0 {
		n := copy(p, s.first)
		s.first = s.first[n:]

		return n, nil
	}

	<-s.wait

	if len(s.rest) == 0 {
		return 0, io.EOF
	}

	n := copy(p, s.rest)
	s.rest = s.rest[n:]

	return n, nil
}

// A phone that sends slowly, or walked out of reach in the middle, does
// not keep every other phone's file waiting; and what it leaves half
// sent is not in the folder as a file.
func TestASlowPhoneDoesNotHoldTheOthers(t *testing.T) {
	b := phoneBrain(t)
	at := time.Date(2026, 12, 19, 10, 45, 12, 0, time.UTC)

	slow := &slowPhone{first: jpegBytes[:600], wait: make(chan struct{}), rest: jpegBytes[600:]}
	done := make(chan error, 1)

	go func() {
		_, err := b.AddFromPhone("slow.jpg", slow, at)
		done <- err
	}()

	// Give the slow one time to be in the middle of its file.
	time.Sleep(150 * time.Millisecond)

	quick := make(chan error, 1)

	go func() {
		_, err := b.AddFromPhone("quick.jpg", bytes.NewReader(jpegBytes), at)
		quick <- err
	}()

	select {
	case err := <-quick:
		if err != nil {
			t.Fatalf("the quick file: %v", err)
		}
	case <-time.After(3 * time.Second):
		close(slow.wait)
		t.Fatal("a file from another phone waited for the slow one")
	}

	// While the slow one is still on its way, the folder shows no file of it.
	entries, _ := os.ReadDir(filepath.Join(b.Root, FromPhoneFolder))
	for _, e := range entries {
		if e.Name() == "slow.jpg" {
			t.Error("a file half sent is in the folder under its name")
		}
	}

	close(slow.wait)

	if err := <-done; err != nil {
		t.Fatalf("the slow file, once it arrived: %v", err)
	}

	kept, err := os.ReadFile(filepath.Join(b.Root, FromPhoneFolder, "slow.jpg"))
	if err != nil || !bytes.Equal(kept, jpegBytes) {
		t.Errorf("the slow file is not whole: %v", err)
	}

	entries, _ = os.ReadDir(filepath.Join(b.Root, FromPhoneFolder))
	if len(entries) != 2 {
		t.Errorf("%d entries in the folder, want the two files and nothing left over", len(entries))
	}
}
