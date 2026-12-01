package carryout

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/recipes"
)

/*
 * Found by an independent review of the first carrying out, each seen
 * working against it before the fix: a helper the program left behind
 * went on after the program had ended with success.
 */

// The result was handed over by a link, so it was one file with the one
// in the scratch folder, and a helper that kept it open wrote into the
// person's folder afterwards.
func TestWhatWasTakenIsNotWrittenAfterwards(t *testing.T) {
	needClosing(t)

	for name, start := range map[string]string{
		"in its group":      `sh -c 'exec 3>>"$0"; sleep 2; echo REWRITTEN-LATER >&3' "$2" >/dev/null 2>&1 &`,
		"leaving its group": `setsid sh -c 'exec 3>>"$0"; sleep 2; echo REWRITTEN-LATER >&3' "$2" >/dev/null 2>&1 &`,

		// This one also holds on to what the program prints: the program
		// has ended all the same, and that is not a failure to start.
		"holding its output": `sh -c 'exec 3>>"$0"; sleep 6; echo REWRITTEN-LATER >&3' "$2" &`,
	} {
		p := stage(t, `cp "$1" "$2"; `+start+`
sleep 0.3`)
		to := filepath.Join(p.home, "copy.txt")

		began := time.Now()

		res, err := Out(context.Background(), p.plan(to), p.program, p.scratch)
		if err != nil {
			t.Fatalf("%s: %v (%s)", name, err, res.Output)
		}

		if took := time.Since(began); took > 8*time.Second {
			t.Errorf("%s: a helper left behind held the result back for %s", name, took)
		}

		wait := 2500 * time.Millisecond
		if name == "holding its output" {
			wait = 4 * time.Second
		}

		time.Sleep(wait)

		if b, _ := os.ReadFile(to); string(b) != "the photo" {
			t.Errorf("%s: the person's new file was written after it was handed over: %q", name, b)
		}

		p.nothingLeft(t, "copy.txt", "diary.txt", "photo.txt")
	}
}

// A helper swapping the result for a link while it is taken: a link, or
// what it points at, must never arrive.
func TestALinkSwappedInIsNeverTaken(t *testing.T) {
	needClosing(t)

	p := stage(t, "true")
	os.WriteFile(p.program, []byte("#!/bin/sh\n"+swapper(p.diary, 30)+"\n"), 0o755)

	for i := 0; i < 15; i++ {
		to := filepath.Join(p.home, "copy.txt")

		_, err := Out(context.Background(), p.plan(to), p.program, p.scratch)

		info, lerr := os.Lstat(to)
		if lerr == nil {
			b, _ := os.ReadFile(to)

			if !info.Mode().IsRegular() || string(b) != "the photo" {
				t.Fatalf("try %d: the person was handed %s holding %q", i, info.Mode(), b)
			}

			os.Remove(to)
		} else if err == nil {
			t.Fatalf("try %d: success, and nothing was handed over", i)
		}
	}

	p.nothingLeft(t, "diary.txt", "photo.txt")
}

/*
 * swapper is a stand-in that makes its result and leaves a helper behind
 * that swaps it, over and over, for a link to diary and back.
 *
 * The helper ends by itself: when its folder is removed (keep.txt is then
 * gone, also if a folder of the same name is made again) and after its
 * own seconds. On 30.11.2026 it had neither, was run against a carrying
 * out that did not yet stop it, and fifteen of it looped for three hours
 * after their test had gone (leftovers_linux_test.go).
 */
func swapper(diary string, seconds int) string {
	return `cp "$1" "$2"; cp "$1" keep.txt
( end=$(( $(date +%s) + ` + strconv.Itoa(seconds) + ` ))
  while [ -e keep.txt ] && [ "$(date +%s)" -lt "$end" ]; do
    ln -sf '` + diary + `' swap; mv -f swap "$2"; cp keep.txt real; mv -f real "$2"
  done ) >/dev/null 2>&1 &
sleep 0.2`
}

// The folder the result lies in turned into a link to a folder of the
// person's: the file of that name there is not the program's work.
func TestAResultIsTakenFromTheScratchFolderItself(t *testing.T) {
	needClosing(t)

	for name, script := range map[string]string{
		"a folder turned into a link": `rmdir made; ln -s "@DIR@" made`,
		"a pipe nobody writes":        `mkfifo made/diary.txt`,
		"a link to the folder above":  `rmdir made; ln -s .. made; cp "$1" diary.txt`,
	} {
		p := stage(t, "true")
		os.WriteFile(p.program, []byte("#!/bin/sh\n"+strings.ReplaceAll(script, "@DIR@", p.home)+"\n"), 0o755)

		to := filepath.Join(p.home, "new.txt")

		plan := p.plan(to)
		plan.Folders = []string{filepath.Join(p.scratch, "made")}
		plan.Takes = []recipes.Take{{Made: filepath.Join(p.scratch, "made", "diary.txt"), To: to}}

		done := make(chan error, 1)

		go func() {
			_, err := Out(context.Background(), plan, p.program, p.scratch)
			done <- err
		}()

		select {
		case err := <-done:
			if keyOf(err) != "nothing" {
				t.Errorf("%s: %v", name, err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s: taking the result never ended", name)
		}

		if b, err := os.ReadFile(to); err == nil {
			t.Errorf("%s: the person was handed %q as the program's work", name, b)
		}

		p.nothingLeft(t, "diary.txt", "photo.txt")
	}
}

// What is handed over is the person's file, with the permissions any new
// file of theirs has, whatever the program gave its own.
func TestTheNewFileIsAnOrdinaryFileOfThePersons(t *testing.T) {
	needClosing(t)

	p := stage(t, `cp "$1" "$2"; chmod 0777 "$2" 2>/dev/null; exec 3>"$2.tmp"; chmod 4777 /proc/self/fd/3 2>/dev/null; true`)
	to := filepath.Join(p.home, "copy.txt")

	if _, err := Out(context.Background(), p.plan(to), p.program, p.scratch); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(to)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode()&0o7133 != 0 {
		t.Errorf("the new file can be run or written by others: %s", info.Mode())
	}
}

/*
 * The result is copied to the person, so its size is theirs to pay for.
 * A hole costs a program nothing to make (three gigabytes with one
 * command), and copied out as written data it would fill the person's
 * disk. So a hole is copied as a hole; a result that says it is larger
 * than there is room for where it goes, or larger than MostResult, is not
 * taken at all.
 */
func TestAResultThatIsMostlyAHoleDoesNotFillTheDisk(t *testing.T) {
	needClosing(t)

	const claimed = 3 << 30

	p := stage(t, `cp "$1" "$2"; truncate -s 3G "$2"; printf end >> "$2"`)
	to := filepath.Join(p.home, "new.txt")

	began := time.Now()

	if _, err := Out(context.Background(), p.plan(to), p.program, p.scratch); err != nil {
		t.Fatalf("a result with a hole in it: %v", err)
	}

	if took := time.Since(began); took > 30*time.Second {
		t.Errorf("copying a hole took %s", took)
	}

	info, err := os.Stat(to)
	if err != nil || info.Size() != claimed+3 {
		t.Fatalf("the new file: %v, %v", info, err)
	}

	// What was written is there, at both ends, and the hole is a hole
	// where the disk can keep one (everywhere these tests run).
	f, _ := os.Open(to)
	defer f.Close()

	head, tail := make([]byte, 9), make([]byte, 3)
	f.ReadAt(head, 0)
	f.ReadAt(tail, claimed)

	if string(head) != "the photo" || string(tail) != "end" {
		t.Errorf("the new file begins %q and ends %q", head, tail)
	}

	if onDisk := written(info); onDisk > 64<<20 {
		t.Errorf("a hole of three gigabytes took %d bytes of the person's disk", onDisk)
	}

	os.Remove(to)

	// Larger than there is room for where it goes: not taken.
	wasRoom := roomAt
	roomAt = func(string) int64 { return 1 << 30 }

	defer func() { roomAt = wasRoom }()

	if _, err := Out(context.Background(), p.plan(to), p.program, p.scratch); keyOf(err) != "large" {
		t.Errorf("a result larger than the room for it: %v", err)
	}

	roomAt = wasRoom

	// Larger than any result may be: not taken.
	wasMost := mostResult
	mostResult = 1 << 30

	defer func() { mostResult = wasMost }()

	if _, err := Out(context.Background(), p.plan(to), p.program, p.scratch); keyOf(err) != "large" {
		t.Errorf("a result larger than any may be: %v", err)
	}

	p.nothingLeft(t, "diary.txt", "photo.txt")
}

// Asked to stop while a large result is copied, the copying stops and
// leaves no half of a file.
func TestTheCopyingOutStopsWhenAsked(t *testing.T) {
	needClosing(t)

	p := stage(t, `head -c 300000000 /dev/urandom > "$2"`)
	to := filepath.Join(p.home, "new.bin")

	ctx, cancel := context.WithCancel(context.Background())

	beforeTaking = cancel
	defer func() { beforeTaking = func() {} }()

	if _, err := Out(ctx, p.plan(to), p.program, p.scratch); keyOf(err) != "stopped" {
		t.Errorf("stopped while copying: %v", err)
	}

	p.nothingLeft(t, "diary.txt", "photo.txt")
}
