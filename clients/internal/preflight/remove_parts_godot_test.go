package preflight

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	_ "pn-scripts-assistant/internal/account"
)

// Removing Godot takes the engine and its templates, and not what was saved
// while playing the games made with it, which Godot keeps beside them.
func TestRemovingGodotLeavesSavedGames(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	saved := filepath.Join(home, ".local", "share", "godot", "app_userdata", "My game", "save.dat")
	engine := filepath.Join(GodotFolder("4.7.2"), "godot")
	template := filepath.Join(home, ".local", "share", "godot", "export_templates", "4.7.2.stable", "linux")

	for _, path := range []string{saved, engine, template} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := removeGodot(io.Discard); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(saved); err != nil {
		t.Errorf("the saved game is gone: %v", err)
	}

	for _, path := range []string{engine, template} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s is still there", path)
		}
	}
}

// A Godot of somebody's own, which the installer leaves alone, stays too, and
// so do its sources and the templates of another release.
func TestRemovingGodotLeavesSomebodysOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	own := []string{
		filepath.Join(home, ".local", "bin", "godot4"),
		filepath.Join(home, ".local", "src", "godot", "SConstruct"),
		filepath.Join(home, ".local", "share", "godot", "export_templates", "4.3.stable", "linux"),
	}

	for _, path := range own {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := removeGodot(io.Discard); err != nil {
		t.Fatal(err)
	}

	for _, path := range own {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("gone: %v", err)
		}
	}
}

// The same for the voice and the recogniser: what the installers never made,
// or leave alone, stays when the part is removed, and what they made goes.
func TestRemovingAVoiceOrARecogniserLeavesSomebodysOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	put := func(parts ...string) string {
		path := filepath.Join(append([]string{home, ".local"}, parts...)...)

		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}

		return path
	}

	remove := func() {
		for _, remove := range []func(io.Writer) error{removeVoice, removeListening} {
			if err := remove(io.Discard); err != nil {
				t.Fatal(err)
			}
		}
	}

	own := []string{put("src", "piper", "CMakeLists.txt"), put("bin", "piper"),
		put("src", "whisper.cpp", "models", "mine.bin"), put("bin", "whisper-cli")}

	remove()

	for _, path := range own {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("gone: %v", err)
		}
	}

	for _, path := range own {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}

	ours := []string{put("share", "piper", "piper"), put("src", "whisper.cpp", ".git", "HEAD"),
		put("src", "whisper.cpp", "build", "whisper-cli"), put("src", "whisper.cpp", ".git", "shallow")}

	for name, to := range map[string]string{"piper": ours[0], "whisper-cli": ours[2]} {
		link := filepath.Join(home, ".local", "bin", name)
		if err := os.Symlink(to, link); err != nil {
			t.Skip("no links here: ", err)
		}

		ours = append(ours, link)
	}

	remove()

	for _, path := range ours {
		if _, err := os.Lstat(path); err == nil {
			t.Errorf("%s is still there", path)
		}
	}
}

// A whole clone of whisper.cpp, as somebody makes it, is not this program's:
// neither it nor the link into it is removed, and it is moved to no release.
func TestAWholeCloneOfWhisperIsSomebodysOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	src := filepath.Join(home, ".local", "src", "whisper.cpp")
	link := filepath.Join(home, ".local", "bin", "whisper-cli")

	for _, dir := range []string{filepath.Join(src, ".git"), filepath.Dir(link)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// HEAD at a commit, as after "git checkout v1.8.0".
	if err := os.WriteFile(filepath.Join(src, ".git", "HEAD"), []byte("0123456789012345678901234567890123456789\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(filepath.Join(src, "build", "bin", "whisper-cli"), link); err != nil {
		t.Skip("no links here: ", err)
	}

	for _, part := range Requirements() {
		if part.Name == "Voice (listening)" && !part.Here() {
			t.Error("setup would take it for its own")
		}
	}

	if err := removeListening(io.Discard); err != nil {
		t.Fatal(err)
	}

	if err := fetchWhisperSource(io.Discard, src); err == nil || !strings.Contains(err.Error(), "left as it is") {
		t.Errorf("installing over it: %v", err)
	}

	for _, path := range []string{src, link} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("gone: %v", err)
		}
	}
}

// Installing a voice or the recogniser leaves a program of somebody's own by
// the same name where it is, and renews a link of its own.
func TestALinkReplacesOnlyALinkOfThisProgram(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	into := filepath.Join(home, ".local", "share", "piper")
	name := filepath.Join(home, ".local", "bin", "piper")

	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(name, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := link(filepath.Join(into, "piper"), name, into, io.Discard); err != nil {
		t.Fatal(err)
	}

	if got, _ := os.ReadFile(name); string(got) != "mine" {
		t.Errorf("somebody's own was replaced: %q", got)
	}

	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}

	// A link of somebody's own to a build that is gone helps nobody.
	if err := os.Symlink(filepath.Join(home, "deleted", "piper"), name); err != nil {
		t.Skip("no links here: ", err)
	}

	if err := link(filepath.Join(into, "piper"), name, into, io.Discard); err != nil {
		t.Fatal(err)
	}

	if to, _ := os.Readlink(name); to != filepath.Join(into, "piper") {
		t.Errorf("a dead link was left, to %q", to)
	}

	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(filepath.Join(into, "old", "piper"), name); err != nil {
		t.Skip("no links here: ", err)
	}

	if err := link(filepath.Join(into, "piper"), name, into, io.Discard); err != nil {
		t.Fatal(err)
	}

	if to, _ := os.Readlink(name); to != filepath.Join(into, "piper") {
		t.Errorf("its own link leads to %q", to)
	}
}

// A folder that is a link to a copy kept elsewhere loses the link, not the copy.
func TestRemovingTheRecogniserFollowsNoLink(t *testing.T) {
	home, elsewhere := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	kept := filepath.Join(elsewhere, "models", "mine.bin")
	head := filepath.Join(elsewhere, ".git", "HEAD")

	for path, text := range map[string]string{kept: "x", filepath.Join(elsewhere, ".git", "shallow"): "x",
		head: "0123456789012345678901234567890123456789\n"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	src := filepath.Join(home, ".local", "src", "whisper.cpp")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(elsewhere, src); err != nil {
		t.Skip("no links here: ", err)
	}

	if err := removeListening(io.Discard); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(kept); err != nil {
		t.Errorf("gone: %v", err)
	}
}

// A recogniser whose removal was cut short, so only what says whose it is was
// left, is whole again after the next install.
func TestARecogniserHalfRemovedIsWholeAgain(t *testing.T) {
	repo, tagged := gitRepo(t, "v9.9.9")
	pinWhisper(t, repo, "v9.9.9", tagged)

	src := filepath.Join(t.TempDir(), "whisper.cpp")
	if err := fetchWhisperSource(io.Discard, src); err != nil {
		t.Fatal(err)
	}

	if left, _ := filepath.Glob(src + ".*"); len(left) > 0 {
		t.Errorf("left beside its place: %v", left)
	}

	// Another file lost, and one changed by hand, which stays so.
	if err := os.WriteFile(filepath.Join(src, "README.md"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(src, "CMakeLists.txt")); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(src, ".git", "index.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := fetchWhisperSource(io.Discard, src); err != nil {
		t.Fatal(err)
	}

	if got, _ := os.ReadFile(filepath.Join(src, "CMakeLists.txt")); string(got) != "release\n" {
		t.Errorf("the tree is %q, not the release", got)
	}

	if got, _ := os.ReadFile(filepath.Join(src, "README.md")); string(got) != "mine" {
		t.Errorf("a file that was there was written: %q", got)
	}

	// Cut short later still, when git's own list of the files was gone too.
	for _, name := range []string{"CMakeLists.txt", "README.md", ".git/index", ".git/index.lock"} {
		if err := os.Remove(filepath.Join(src, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}

	if err := fetchWhisperSource(io.Discard, src); err != nil {
		t.Fatal(err)
	}

	if got, _ := os.ReadFile(filepath.Join(src, "CMakeLists.txt")); string(got) != "release\n" {
		t.Errorf("without git's list, the tree is %q", got)
	}

	// And one that git cannot bring back, as one of its files is lost there
	// too, is said and not built.
	hash := exec.Command("git", "rev-parse", "HEAD:CMakeLists.txt")
	hash.Dir = src

	raw, err := hash.Output()
	if err != nil {
		t.Fatal(err)
	}

	packs, _ := filepath.Glob(filepath.Join(src, ".git", "objects", "pack", "*.pack"))
	for _, pack := range packs {
		unpackObjects(t, src, pack)
	}

	id := strings.TrimSpace(string(raw))
	if err := os.Remove(filepath.Join(src, ".git", "objects", id[:2], id[2:])); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(src, "CMakeLists.txt")); err != nil {
		t.Fatal(err)
	}

	if err := fetchWhisperSource(io.Discard, src); err == nil || !strings.Contains(err.Error(), "could not be restored") {
		t.Errorf("a copy without its files: %v", err)
	}
}

// unpackObjects turns a pack of a repository into single files, so that one of
// them can be lost.
func unpackObjects(t *testing.T, src, pack string) {
	t.Helper()

	aside := filepath.Join(t.TempDir(), "x.pack")
	if err := os.Rename(pack, aside); err != nil {
		t.Fatal(err)
	}

	from, err := os.Open(aside)
	if err != nil {
		t.Fatal(err)
	}
	defer from.Close()

	cmd := exec.Command("git", "unpack-objects", "-q")
	cmd.Dir, cmd.Stdin = src, from

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

// A clone that a power cut ended is no copy: the next install begins anew and
// takes it away. One that ends after setup was closed is not put in place.
func TestAHalfCloneOfWhisperIsNoCopy(t *testing.T) {
	repo, tagged := gitRepo(t, "v9.9.9")
	pinWhisper(t, repo, "v9.9.9", tagged)

	ended := exec.Command("git", "--version")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}

	src := filepath.Join(t.TempDir(), "whisper.cpp")
	if err := os.MkdirAll(filepath.Join(src+halfName+strconv.Itoa(ended.Process.Pid), ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := fetchWhisperSource(io.Discard, src); err != nil {
		t.Fatal(err)
	}

	if left, _ := filepath.Glob(src + ".*"); len(left) > 0 {
		t.Errorf("the half one is still there: %v", left)
	}

	late := filepath.Join(t.TempDir(), "whisper.cpp")

	if err := fetchWhisperSource(&endsAfter{}, late); !errors.Is(err, ErrPaused) {
		t.Errorf("closed while it was cloned: %v", err)
	}

	if left, _ := filepath.Glob(late + "*"); len(left) > 0 {
		t.Errorf("put in place after setup was closed: %v", left)
	}
}

// endsAfter is asked to end once the clone has begun.
type endsAfter struct{ asked int }

func (e *endsAfter) Write(p []byte) (int, error) { return len(p), nil }

func (e *endsAfter) Stopped() bool {
	e.asked++

	return e.asked > 1
}

// A part of this program's that was removed is removed, though something of the
// system's still does the same.
func TestARemovedPartIsNotCalledStillHere(t *testing.T) {
	at := filepath.Join(t.TempDir(), "piper")

	part := Requirement{Name: "a voice", Check: func() (State, string) { return OK, "espeak-ng" },
		Occupies:   func() []string { return []string{at} },
		RemoveFunc: func(io.Writer) error { return os.RemoveAll(at) }}

	if err := os.Mkdir(at, 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := RemoveAndVerify(part); err != nil {
		t.Error(err)
	}

	// Nothing of it was there: that one is still somebody else's.
	if _, err := RemoveAndVerify(part); err == nil {
		t.Error("somebody else's was called removed")
	}
}
