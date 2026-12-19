package brain

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/inroot"
	"pn-scripts-assistant/internal/brain/learning"
)

/*
 * What a paired phone hands over: a photo it just took, or a file.
 *
 * In the conversation a file is attached by where it is on this computer,
 * and a phone's file is not on this computer. So it is kept first, in a
 * folder of the brain's own, and attached from there like any other: the
 * assistant reads it with the tools it reads every file with, and asks
 * before anything else is done with it.
 *
 * Kept, not learned. A photo of a receipt is something to ask about, not
 * something to remember for good; the person adds it to Documents when it
 * is.
 */

// FromPhoneFolder is where what a phone hands over is kept, in the brain.
const FromPhoneFolder = "from-phone"

// MostFromPhoneBytes bounds one photo or file from a phone.
const MostFromPhoneBytes = 25 << 20

// ErrNotTaken is a file from a phone that is not a kind it keeps.
var ErrNotTaken = errors.New("not a picture or a document it can read")

// ErrTooLarge is a file from a phone over MostFromPhoneBytes.
var ErrTooLarge = errors.New("larger than it takes from a phone")

// ErrFromPhoneFull is a file from a phone when the folder already holds as
// much as it may.
var ErrFromPhoneFull = errors.New("the folder for what phones hand over is full")

// mostFromPhoneFolderBytes bounds everything phones handed over that is
// still in the folder (2 GB): a paired phone, or a page open on it, cannot
// fill the computer's disk. A variable for the test.
var mostFromPhoneFolderBytes int64 = 2 << 30

// fromPhoneTurn is held while a file from a phone is counted and written.
var fromPhoneTurn sync.Mutex

// heldFromPhone is how much the folder holds now.
func heldFromPhone(folder string) int64 {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return 0
	}

	var total int64

	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
	}

	return total
}

// phonePictures are the kinds of picture taken from a phone, each with what
// its first bytes must say it is.
var phonePictures = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png",
	".webp": "image/webp", ".gif": "image/gif",
}

/*
 * AddFromPhone keeps a photo or a document a phone handed over and
 * returns where. Only the name is taken from what was given, never a
 * folder. A picture must be the picture its name says (a page is not kept
 * as "photo.jpg"); a camera's own name ("image.jpg") becomes the time it
 * was taken at, so two photos do not look like one.
 */
func (b *Brain) AddFromPhone(name string, r io.Reader, at time.Time) (string, error) {
	name = filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))

	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, ".") || name == "/" {
		return "", fmt.Errorf("that has no name to keep it under: %w", ErrNotTaken)
	}

	if strings.ContainsAny(name, ":\x00") || !filepath.IsLocal(name) || windowsDevice(name) {
		return "", fmt.Errorf("%q cannot be kept under that name: %w", name, ErrNotTaken)
	}

	ext := strings.ToLower(filepath.Ext(name))
	kind, picture := phonePictures[ext]

	if !picture && !learning.CanRead(name) {
		return "", ErrNotTaken
	}

	head := make([]byte, 512)

	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}

	head = head[:n]

	if n == 0 {
		return "", fmt.Errorf("it is empty: %w", ErrNotTaken)
	}

	if picture && http.DetectContentType(head) != kind {
		return "", fmt.Errorf("%s is not the picture its name says: %w", name, ErrNotTaken)
	}

	stem := strings.TrimSuffix(name, filepath.Ext(name))

	// What a camera calls every photo.
	if picture && cameraName(stem) {
		stem = "photo-" + at.Format("2006-01-02-150405")
	}

	folder := filepath.Join(b.Root, FromPhoneFolder)
	if err := inroot.MkdirAll(b.Root, folder, 0o700); err != nil {
		return "", err
	}

	// One file at a time: each is counted after the ones before it, so
	// many at once do not pass the folder's limit together.
	fromPhoneTurn.Lock()
	defer fromPhoneTurn.Unlock()

	// Room for the largest file it takes, or for none: a file is not
	// taken in part.
	held := heldFromPhone(folder)
	room := mostFromPhoneFolderBytes - held

	if room <= 0 {
		return "", ErrFromPhoneFull
	}

	var (
		f    *os.File
		path string
	)

	for i := 1; i <= 100; i++ {
		path = filepath.Join(folder, stem+ext)
		if i > 1 {
			path = filepath.Join(folder, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		}

		f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil || !errors.Is(err, os.ErrExist) {
			break
		}
	}

	if err != nil {
		return "", err
	}

	written, err := io.Copy(f, io.LimitReader(io.MultiReader(bytes.NewReader(head), r), MostFromPhoneBytes+1))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}

	if err == nil && written > MostFromPhoneBytes {
		err = ErrTooLarge
	}

	if err == nil && written > room {
		err = ErrFromPhoneFull
	}

	if err != nil {
		os.Remove(path)

		return "", err
	}

	return path, nil
}

// cameraName is a name that says nothing: what phones call a photo
// handed straight from the camera.
func cameraName(stem string) bool {
	switch strings.ToLower(stem) {
	case "image", "photo", "picture", "img", "blob", "file", "camera":
		return true
	}

	return false
}
