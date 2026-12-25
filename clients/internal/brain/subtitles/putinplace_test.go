//go:build !windows

package subtitles

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// G6 of the review of 2.0.2: a link put under the subtitle's name while the
// recogniser listens is replaced, and what it leads to is left alone.
func TestALinkPutThereWhileItListensIsNotWrittenThrough(t *testing.T) {
	bin, films := t.TempDir(), t.TempDir()
	secret := filepath.Join(t.TempDir(), "config")
	film := filepath.Join(films, "Film.mkv")

	script := func(name, body string) string {
		at := filepath.Join(bin, name)
		if err := os.WriteFile(at, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}

		return at
	}

	os.WriteFile(secret, []byte("mine"), 0o600)
	os.WriteFile(film, []byte("film"), 0o644)
	script("ffmpeg", "exit 0\n")

	// It plants the link itself, which is the moment that matters.
	listen := `while [ $# -gt 0 ]; do [ "$1" = -of ] && of=$2; shift; done
/bin/ln -s '` + secret + `' '` + Path(film) + `'
echo words > "$of.srt"
`
	whisper := script("whisper", listen)
	t.Setenv("PATH", bin)

	at, err := Make(context.Background(), film, whisper, "ggml-small.bin", "bg", nil)
	if err != nil {
		t.Fatal(err)
	}

	if raw, _ := os.ReadFile(secret); string(raw) != "mine" {
		t.Errorf("the file the link leads to now holds %q", raw)
	}

	if info, err := os.Lstat(at); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the subtitle is not a file of its own: %v", err)
	}

	if raw, _ := os.ReadFile(at); strings.TrimSpace(string(raw)) != "words" {
		t.Errorf("the subtitle holds %q", raw)
	}

	// A run that fails leaves nothing beside the film, and what was there
	// before it stays.
	failing := script("failing", `while [ $# -gt 0 ]; do [ "$1" = -of ] && of=$2; shift; done
echo half > "$of.srt"
exit 1
`)

	if _, err := Make(context.Background(), film, failing, "ggml-small.bin", "bg", nil); err == nil {
		t.Error("a failed run was said to have worked")
	}

	if raw, _ := os.ReadFile(at); strings.TrimSpace(string(raw)) != "words" {
		t.Errorf("a failed run left the earlier subtitle as %q", raw)
	}

	left, _ := os.ReadDir(films)
	if len(left) != 2 {
		t.Errorf("beside the film are now %v", left)
	}
}

// stubs puts a silent ffmpeg and a recogniser that runs body on the path, and
// gives a film beside them.
func stubs(t *testing.T, body string) (film, whisper string) {
	t.Helper()

	bin := t.TempDir()
	film, whisper = filepath.Join(t.TempDir(), "Film.mkv"), filepath.Join(bin, "whisper")

	for at, text := range map[string]string{
		film: "film", filepath.Join(bin, "ffmpeg"): "#!/bin/sh\nexit 0\n",
		whisper: "#!/bin/sh\nwhile [ $# -gt 0 ]; do [ \"$1\" = -of ] && of=$2; shift; done\n" + body,
	} {
		if err := os.WriteFile(at, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", bin)

	return film, whisper
}

// Finding 8 of review pass 11: an hour of listening is not thrown away because
// the file cannot have its name. It is kept, and the answer says where.
func TestFinishedSubtitlesAreKeptWhenTheyCannotHaveTheirName(t *testing.T) {
	film, whisper := stubs(t, "echo words > \"$of.srt\"\n")
	kept := strings.TrimSuffix(Path(film), ".srt") + " (3).srt"

	// A folder has the name, and somebody's file the next one.
	os.Mkdir(Path(film), 0o755)
	os.WriteFile(strings.TrimSuffix(Path(film), ".srt")+" (2).srt", []byte("mine"), 0o644)

	_, err := Make(context.Background(), film, whisper, "ggml-small.bin", "bg", nil)
	if err == nil || !strings.Contains(err.Error(), kept) {
		t.Fatalf("the answer does not say where they are: %v", err)
	}

	if raw, _ := os.ReadFile(kept); strings.TrimSpace(string(raw)) != "words" {
		t.Errorf("%s holds %q", kept, raw)
	}

	if left, _ := os.ReadDir(filepath.Dir(film)); len(left) != 4 {
		t.Errorf("beside the film are now %v", left)
	}
}

// And when nothing can be put beside the film any more, they stay where the
// recogniser wrote them.
func TestFinishedSubtitlesStayWhereTheyAreWhenNoNameIsFree(t *testing.T) {
	film, whisper := stubs(t, "echo words > \"$of.srt\"\n/bin/chmod 555 \"${of%/*}/..\"\n")
	t.Cleanup(func() { os.Chmod(filepath.Dir(film), 0o755) })

	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}

	_, err := Make(context.Background(), film, whisper, "ggml-small.bin", "bg", nil)
	if err == nil {
		t.Fatal("it was said to have worked")
	}

	made, _ := filepath.Glob(filepath.Join(filepath.Dir(film), ".pn-subtitles-*", "*.srt"))
	if len(made) != 1 || !strings.Contains(err.Error(), made[0]) {
		t.Fatalf("kept %v, and the answer is %v", made, err)
	}
}

// Finding 10: what the recogniser made is put in place only when it is a file.
func TestALinkInPlaceOfTheMadeSubtitlesIsNotPutBesideTheFilm(t *testing.T) {
	film, whisper := stubs(t, "/bin/ln -s /etc/hostname \"$of.srt\"\n")

	if at, err := Make(context.Background(), film, whisper, "ggml-small.bin", "bg", nil); err == nil {
		t.Errorf("a link was taken for subtitles: %s", at)
	}

	if _, err := os.Lstat(Path(film)); err == nil {
		t.Error("the link was put beside the film")
	}
}

/*
 * Finding 6 of review pass 11: in a folder nothing can be added to, subtitles
 * that may be written themselves are made again, as until 2.0.3. A link in
 * their place still takes nothing.
 */
func TestSubtitlesAreMadeAgainInAFolderThatTakesNothingNew(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}

	film, whisper := stubs(t, "echo words > \"$of.srt\"\n")
	folder := filepath.Dir(film)
	t.Setenv("TMPDIR", t.TempDir())
	t.Cleanup(func() { os.Chmod(folder, 0o755) })

	os.WriteFile(Path(film), []byte("the longer words of before"), 0o644)
	os.Chmod(folder, 0o555)

	if _, err := Make(context.Background(), film, whisper, "ggml-small.bin", "bg", nil); err != nil {
		t.Fatal(err)
	}

	if raw, _ := os.ReadFile(Path(film)); string(raw) != "words\n" {
		t.Errorf("the subtitles hold %q", raw)
	}

	if left, _ := os.ReadDir(os.Getenv("TMPDIR")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}

	// Its words cannot be replaced, or it is a link: said at once.
	secret := filepath.Join(t.TempDir(), "config")
	os.WriteFile(secret, []byte("mine"), 0o600)

	for name, put := range map[string]func(){
		"not there":   func() {},
		"not to read": func() { os.WriteFile(Path(film), []byte("x"), 0o444) },
		"a link":      func() { os.Symlink(secret, Path(film)) },
	} {
		os.Chmod(folder, 0o755)
		os.Remove(Path(film))
		put()
		os.Chmod(folder, 0o555)

		if _, err := Make(context.Background(), film, whisper, "ggml-small.bin", "bg", nil); err == nil || !strings.Contains(err.Error(), "beside the film") {
			t.Errorf("%s: %v", name, err)
		}
	}

	if raw, _ := os.ReadFile(secret); string(raw) != "mine" {
		t.Errorf("written through the link: %q", raw)
	}
}

// Finding 12: the hidden folder of a run that was killed goes with the next
// run there. One in use, and one with subtitles somebody was told of, stays.
func TestTheFolderOfAKilledRunIsClearedAway(t *testing.T) {
	film, whisper := stubs(t, "/bin/sleep 60 &\necho $! > \"$of.pid\"\nwait\n")
	folder := filepath.Dir(film)

	run := exec.Command(os.Args[0], "-test.run=^TestMakeUntilKilled$")
	run.Env = append(os.Environ(), "PN_TEST_FILM="+film, "PN_TEST_WHISPER="+whisper)
	run.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := run.Start(); err != nil {
		t.Fatal(err)
	}

	killed := false
	kill := func() {
		if !killed {
			killed = true

			syscall.Kill(-run.Process.Pid, syscall.SIGKILL)
			run.Wait()
		}
	}
	t.Cleanup(kill)

	folders := func() []string {
		found, _ := filepath.Glob(filepath.Join(folder, hiddenFolder+"*"))

		return found
	}

	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if pids, _ := filepath.Glob(filepath.Join(folder, hiddenFolder+"*", "*.pid")); len(pids) == 1 {
			os.Remove(pids[0])

			break
		}

		if time.Now().After(end) {
			t.Fatal("the run did not begin")
		}
	}

	// Subtitles kept for good, and a folder somebody else made.
	kept := filepath.Join(folder, hiddenFolder+"kept")
	os.Mkdir(kept, 0o755)
	os.WriteFile(filepath.Join(kept, madeName), []byte("words"), 0o644)

	theirs := filepath.Join(folder, hiddenFolder+"theirs")
	os.Mkdir(theirs, 0o755)
	os.WriteFile(filepath.Join(theirs, inUse), []byte("another computer"), 0o644)

	_, quick := stubs(t, "echo words > \"$of.srt\"\n")

	again := func() {
		t.Helper()

		if _, err := Make(context.Background(), film, quick, "ggml-small.bin", "bg", nil); err != nil {
			t.Fatal(err)
		}
	}

	if again(); len(folders()) != 3 {
		t.Fatalf("while the first run listens there are %v", folders())
	}

	kill()

	if again(); len(folders()) != 2 {
		t.Errorf("after it was killed there are %v", folders())
	}

	for _, stays := range []string{filepath.Join(kept, madeName), filepath.Join(theirs, inUse)} {
		if _, err := os.Stat(stays); err != nil {
			t.Errorf("cleared away: %v", err)
		}
	}
}

// TestMakeUntilKilled is the run the test above kills.
func TestMakeUntilKilled(t *testing.T) {
	film := os.Getenv("PN_TEST_FILM")
	if film == "" {
		return
	}

	Make(context.Background(), film, os.Getenv("PN_TEST_WHISPER"), "ggml-small.bin", "bg", nil)
}

// I of review pass 12: a name is taken in the step that finds it free.
func TestNoFileIsReplacedWhenSubtitlesArePutAside(t *testing.T) {
	folder := t.TempDir()
	wanted := filepath.Join(folder, "Film.srt")

	for round := range 40 {
		var all sync.WaitGroup

		start := make(chan bool)
		at := make([]string, 8)

		for n := range at {
			made := filepath.Join(t.TempDir(), "film.srt")
			os.WriteFile(made, []byte(fmt.Sprint(n)), 0o644)
			all.Add(1)

			go func() {
				defer all.Done()
				<-start
				at[n] = putAside(made, wanted)
			}()
		}

		close(start)
		all.Wait()

		for n, path := range at {
			if raw, _ := os.ReadFile(path); string(raw) != fmt.Sprint(n) {
				t.Fatalf("round %d: %s holds %q and not %d", round, path, raw, n)
			}

			os.Remove(path)
		}
	}
}
