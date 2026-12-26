package preflight

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/sandbox"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/ollamachild"
)

/*
 * The three things a new machine has no package for.
 *
 * Ollama, a neural voice and a recogniser. Each is a download from its own
 * project into the user's own home directory: no password, nothing outside
 * ~/.local, and no remote script run unread.
 *
 * They exist because of who this is for. Somebody who has never heard of a
 * language model, on a machine they bought last week, cannot be told to build
 * whisper.cpp from source — and an assistant that requires that of them is not
 * an assistant, it is a project.
 */

// localBin is where a program installed for one person goes.
func localBin() string {
	home, err := account.Home()
	if err != nil {
		return "/tmp"
	}

	return filepath.Join(home, ".local", "bin")
}

func localShare(name string) string {
	home, err := account.Home()
	if err != nil {
		return filepath.Join("/tmp", name)
	}

	return filepath.Join(home, ".local", "share", name)
}

/*
 * installOllama fetches the official build and unpacks it into the home
 * directory.
 *
 * The published instruction is to pipe a shell script from the internet into
 * root, which is the pattern this program should least of all teach. The same
 * release is available as an archive; this takes that, and puts it somewhere
 * that needs no password.
 */
func installOllama(w io.Writer) error {
	program, err := OllamaProgram()
	if err != nil {
		return fmt.Errorf("this installs Ollama only on 64-bit Linux and Windows (x86 or ARM); " +
			"get it from ollama.com/download")
	}

	/*
	 * One already here that is as new as the pinned release, or newer, is
	 * used as it is.
	 *
	 * The pinned release is chosen to be a little behind the newest, so
	 * somebody who keeps their own Ollama current would otherwise have it
	 * replaced by an older one the moment they pressed install: a downgrade
	 * nobody asked for, of the program their models run in. An older one is
	 * replaced, and only after the new archive has been checked.
	 */
	if have := ollamaAtHand(); have.version != "" && !IsNewer(OllamaVersion, have.version) {
		fmt.Fprintf(w, "Ollama %s is already here (%s), as new as the %s this installs or newer, so it is used as it is.\n",
			have.version, have.where, strings.TrimPrefix(OllamaVersion, "v"))

		if have.answering || have.binary == "" || have.binary != ourOllama() {
			return nil
		}

		// Ours, in ~/.local, and not running: start it as installing it would.
		return ollamaStart(have.binary, w)
	}

	// Windows has its own archive and its own place (installOllamaZip).
	if runtime.GOOS == "windows" {
		return installOllamaZip(program, w)
	}

	/*
	 * A tar compressed with zstd, which is what the project publishes now,
	 * unpacked by the program itself (unpackTarZst): no other program is
	 * needed and no password is asked for. The tar inside goes through the
	 * extractor here, which checks every entry's path.
	 */
	// A file of its own in the temporary folder, never a fixed name: on a
	// shared machine a fixed name in /tmp is one somebody else can create
	// first. The prefix is what ClearHalfFinished sweeps after a crash.
	tmp, err := tempFile("pn-scripts-assistant-ollama-*.tar.zst")
	if err != nil {
		return err
	}

	defer os.Remove(tmp)

	// The pinned release, its size bounded and its SHA-256 checked before
	// anything is unpacked: nothing in ~/.local changes for an archive that
	// is not the published one.
	if err := ollamaFetch(program, tmp, w); err != nil {
		return err
	}

	fmt.Fprintln(w, "Unpacking.")

	home, err := account.Home()
	if err != nil {
		return err
	}

	into := filepath.Join(home, ".local")

	// One of ours that this program keeps running itself is stopped first:
	// its files are about to be replaced, and the new one is started below.
	// The watch starts nothing until this is done.
	defer whileChanged()()

	ollamachild.Default.Stop()

	stopped := letGoOfOllama(w)

	// The archive holds bin/ and lib/ already, so nothing is stripped.
	if err := unpackAside(tmp, into, w); err != nil {
		// The service that was stopped for this is not left stopped.
		if stopped {
			_, _ = userService("start", "ollama.service")
		}

		return err
	}

	binary := filepath.Join(into, "bin", "ollama")

	if err := os.Chmod(binary, 0o755); err != nil {
		return fmt.Errorf("installed Ollama but could not make it runnable: %w", err)
	}

	fmt.Fprintf(w, "Installed %s\n", binary)

	return ollamaStart(binary, w)
}

/*
 * installOllamaZip is installOllama on Windows: the release's standalone
 * zip, for one person, with no installer and no administrator.
 *
 * The zip holds ollama.exe and a lib folder. It is unpacked into a new
 * folder beside the place it will live and moved there whole, so an archive
 * that turns out wrong half-way leaves the Ollama that was here exactly as
 * it was. Its SHA-256 and size were checked by the download before this
 * reads a byte of it.
 */
func installOllamaZip(program Pinned, w io.Writer) error {
	tmp, err := tempFile("pn-scripts-assistant-ollama-*.zip")
	if err != nil {
		return err
	}

	defer os.Remove(tmp)

	if err := ollamaFetch(program, tmp, w); err != nil {
		return err
	}

	fmt.Fprintln(w, "Unpacking.")

	into := ownOllamaFolder()
	if into == "" {
		return errors.New("could not find your local application data folder to put Ollama in")
	}

	if err := placeOllamaFolder(tmp, into, "ollama.exe", w, func() { letGoOfOllama(w) }); err != nil {
		return err
	}

	binary := filepath.Join(into, "ollama.exe")

	fmt.Fprintf(w, "Installed %s\n", binary)

	return ollamaStart(binary, w)
}

/*
 * placeOllamaFolder unpacks a zip into a new folder and puts it where the
 * old one was, whole or not at all.
 *
 * Every entry's path is checked by the same extractor as every other zip
 * here. The archive must hold the program at its top; one that does not is
 * refused before anything of the old install is touched.
 */
func placeOllamaFolder(archive, into, program string, w io.Writer, letGo func()) error {
	parent := filepath.Dir(into)

	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}

	// The watch starts nothing while the folder is being mended.
	mended := whileChanged()

	mendOllamaFolder(into)
	mended()

	fresh, err := os.MkdirTemp(parent, filepath.Base(into)+".new-"+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		return err
	}

	// Gone unless the rename below has taken it.
	defer os.RemoveAll(fresh)

	if err := unpackZip(archive, fresh, 0, w); err != nil {
		return err
	}

	if info, err := os.Stat(filepath.Join(fresh, program)); err != nil || info.IsDir() {
		return fmt.Errorf("the archive does not hold %s, so nothing was installed", program)
	}

	/*
	 * Only now, with the new folder whole and checked, is the Ollama that
	 * runs asked to let go: marked before the long unpacking, a running
	 * assistant stopped its working Ollama for all of it, also for an
	 * archive that was then refused. One of ours that this program keeps
	 * is stopped first: Windows does not let a running program's folder
	 * be moved.
	 */
	defer whileChanged()()

	ollamachild.Default.Stop()

	if letGo != nil {
		letGo()
	}

	old := ""

	if _, err := os.Stat(into); err == nil {
		old, err = os.MkdirTemp(parent, filepath.Base(into)+".old-")
		if err != nil {
			return err
		}

		// MkdirTemp made the name; the folder itself must not be there for
		// the rename.
		if err := os.Remove(old); err != nil {
			return err
		}

		if err := renameSoon(into, old); err != nil {
			return fmt.Errorf("the Ollama that is here could not be moved aside (is it running?): %w", err)
		}
	}

	if err := renameSoon(fresh, into); err != nil {
		// Put back what was there.
		if old != "" {
			if back := renameSoon(old, into); back != nil {
				return fmt.Errorf("could not put Ollama in place (%w), and the one that was here is now in %s: %v", err, old, back)
			}
		}

		return fmt.Errorf("could not put Ollama in place: %w", err)
	}

	if old != "" {
		_ = os.RemoveAll(old)
	}

	return nil
}

/*
 * mendOllamaFolder clears what an install that was cut short left beside
 * the folder: a half-unpacked new one is removed, and an Ollama that had
 * been moved aside when the run ended is put back if nothing took its
 * place. Only folders with the names this program gives them, beside its
 * own folder.
 */
func mendOllamaFolder(into string) {
	aside, _ := filepath.Glob(into + ".old-*")

	if _, err := os.Stat(into); os.IsNotExist(err) && len(aside) > 0 {
		// The newest is the one the last run moved.
		newest, when := "", time.Time{}

		for _, dir := range aside {
			if info, err := os.Stat(dir); err == nil && info.IsDir() && (newest == "" || info.ModTime().After(when)) {
				newest, when = dir, info.ModTime()
			}
		}

		if newest != "" {
			_ = renameSoon(newest, into)
		}
	}

	aside, _ = filepath.Glob(into + ".old-*")
	half, _ := filepath.Glob(into + ".new-*")

	for _, dir := range append(aside, half...) {
		_ = os.RemoveAll(dir)
	}
}

/*
 * renameSoon is a rename given a few seconds. On Windows a folder whose
 * files were written a moment ago is often still being read by the virus
 * scanner, and a program that ended a moment ago still holds its own file;
 * either makes the first try fail with "access is denied".
 */
func renameSoon(from, to string) error {
	var err error

	for try := 0; try < 8; try++ {
		if err = os.Rename(from, to); err == nil || runtime.GOOS != "windows" {
			return err
		}

		time.Sleep(500 * time.Millisecond)
	}

	return err
}

/*
 * startOllama leaves it running.
 *
 * Installing something that has to be started by hand before the program
 * works is not installing it. On a Linux desktop the person's own systemd
 * keeps it: a user service needs no password and starts with the session.
 * Where there is none (a container, a desktop without user services, every
 * Windows) the assistant starts it itself, as a child, each time it opens,
 * and stops it when it closes (package ollamachild).
 */
func startOllama(binary string, w io.Writer) error {
	// The service listens on Ollama's usual address and no other, so it is
	// the answer only when that is the address in use.
	if hostPort, here := ollamachild.HostPort(OllamaURL()); runtime.GOOS == "linux" && here &&
		usualOllamaAddress(hostPort) && keptByUserService(binary, w) {
		return nil
	}

	return keptByTheAssistant(binary, w)
}

// userService runs systemctl for the person's own services; a test puts a
// recorder here.
var userService = func(args ...string) ([]byte, error) {
	return exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
}

func ollamaUnit() string {
	home, err := account.Home()
	if err != nil {
		return ""
	}

	return filepath.Join(home, ".config", "systemd", "user", "ollama.service")
}

// keptByUserService writes the service and starts it, and says whether the
// person's systemd took it.
func keptByUserService(binary string, w io.Writer) bool {
	unit := ollamaUnit()
	if unit == "" {
		return false
	}

	if err := os.MkdirAll(filepath.Dir(unit), 0o755); err != nil {
		return false
	}

	// A service file already here is put back as it was if systemd does
	// not take this one: it may be the person's own.
	before, hadOne := []byte(nil), false
	mode := os.FileMode(0o644)

	if info, err := os.Stat(unit); err == nil && info.Mode().IsRegular() {
		if before, err = os.ReadFile(unit); err == nil {
			hadOne, mode = true, info.Mode().Perm()
		}
	}

	body := "[Unit]\nDescription=Ollama\nAfter=network-online.target\n\n" +
		"[Service]\nExecStart=" + binary + " serve\nRestart=always\n" +
		"Environment=\"OLLAMA_MAX_LOADED_MODELS=3\"\n\n" +
		"[Install]\nWantedBy=default.target\n"

	if err := os.WriteFile(unit, []byte(body), 0o644); err != nil {
		return false
	}

	for _, args := range [][]string{
		{"daemon-reload"},
		{"enable", "ollama.service"},

		// Restart rather than start: after an older Ollama was replaced, the
		// one still running is the old program, and it would stay so until
		// the next login.
		{"restart", "ollama.service"},
	} {
		if out, err := userService(args...); err != nil {
			/*
			 * No user services here. The unit that was just written is
			 * taken away again: nothing keeps it, and left behind it would
			 * say on a later day that systemd does. One that was here
			 * before is put back as it was.
			 */
			_ = os.Remove(unit)

			if hadOne {
				_ = os.WriteFile(unit, before, mode)
			}

			if said := strings.TrimSpace(string(out)); said != "" {
				fmt.Fprintf(w, "This computer's own services did not take it (%s).\n", firstLineOf(said))
			}

			return false
		}
	}

	fmt.Fprintln(w, "Ollama is running, and will start with your session.")

	// It takes a moment to open its port, and whatever asked for this will
	// check immediately.
	for began := time.Now(); time.Since(began) < serviceSettles; time.Sleep(200 * time.Millisecond) {
		if _, onThisComputer := ollamachild.HostPort(OllamaURL()); !onThisComputer || ollamachild.Answering(OllamaURL()) {
			break
		}
	}

	return true
}

// serviceSettles is how long at most a service is given to open its port.
var serviceSettles = 30 * time.Second

func firstLineOf(s string) string {
	line, _, _ := strings.Cut(s, "\n")

	return strings.TrimSpace(line)
}

// keptByTheAssistant starts it as the program's own child. A failure is
// said and is not fatal: the program is installed.
func keptByTheAssistant(binary string, w io.Writer) error {
	started, err := ollamachild.Default.Start(binary, OllamaURL())

	switch {
	case err != nil:
		fmt.Fprintf(w, "Installed, but it could not be started: %v\n", err)
	case started:
		fmt.Fprintln(w, "Ollama is running. Nothing on this computer starts it by itself, so "+
			"the assistant starts it when it opens and stops it when it closes.")
	default:
		fmt.Fprintf(w, "An Ollama already answers at %s, so that one is used as it is.\n", OllamaURL())
	}

	return nil
}

/*
 * installPiper fetches the neural voice and one voice to speak with.
 *
 * espeak-ng is a package and is already offered, but it is formant synthesis
 * and sounds like a machine from 1985. The difference between the two is the
 * difference between a person using the voice and a person turning it off.
 */
func installPiper(w io.Writer) error {
	program, err := PiperProgram()
	if err != nil {
		return err
	}

	into := localShare("piper")

	// A file of its own, not a fixed name in /tmp that somebody else could
	// have made first; the program in it is run.
	tmp, err := tempFile("pn-scripts-assistant-piper-*.tgz")
	if err != nil {
		return err
	}

	defer os.Remove(tmp)

	if err := Fetch(program, tmp, w); err != nil {
		return err
	}

	if err := unpackTarGz(tmp, into, 1, w); err != nil {
		return err
	}

	if err := os.Chmod(filepath.Join(into, "piper"), 0o755); err != nil {
		return err
	}

	/*
	 * A voice of each kind, without which the program is installed and silent.
	 *
	 * Two, because the choice offered is a robot, a woman or a man, and one
	 * downloaded voice makes two of those three do nothing. The robot needs no
	 * download — it is the system engine — so what has to arrive here is one
	 * woman, one man, and the one the robot is made of. The two human voices
	 * are American to match each other rather than to have the assistant change
	 * accent when somebody changes its sex; the robot, the default, is Cori, a
	 * British woman. All three were trained from scratch on recordings in the
	 * public domain (see PiperVoices).
	 *
	 * About 60MB each. Left out for a long time on the grounds that one
	 * voice is enough to prove speech works, which is true and is not what the
	 * setting in front of somebody promises.
	 */
	voices := filepath.Join(into, "voices")

	// One fetch of the voices at a time: the refresh at start and this
	// button can meet, and the second then finds the files already here.
	voicesMu.Lock()
	defer voicesMu.Unlock()

	// The voices are the three in PiperVoices: cori (the robot is made of
	// her voice), ljspeech and norman, each a model and its settings file.
	for _, voice := range PiperVoices() {
		if err := voiceFetch(voice, filepath.Join(voices, voice.Name), w); err != nil {
			return err
		}
	}

	if err := link(filepath.Join(into, "piper"), filepath.Join(localBin(), "piper"), into, w); err != nil {
		return err
	}

	fmt.Fprintln(w, "The voice is installed.")

	return nil
}

// voiceFetch is fetchUnlessHere for the voices; a variable so a test can
// stand in for the download.
var voiceFetch = fetchUnlessHere

// voicesMu is held while voices are fetched into the voices folder.
var voicesMu sync.Mutex

/*
 * RefreshVoices brings the voices of a copy installed by an older release up
 * to the ones this release installs.
 *
 * Run when the program starts, like the voice recognition runtime's refresh:
 * somebody who installed the voice agreed to its download once, and an update
 * that withdrew its voices would otherwise leave them with the system voice
 * and an Update button they have no reason to look for. Only a copy that has
 * one of the withdrawn voices is touched; a machine without the voice, or
 * with only voices somebody added, is left alone. Only the voices are
 * fetched, not the program. The old files stay; nothing speaks with them.
 *
 * Reports whether anything was fetched.
 */
func RefreshVoices(w io.Writer) (bool, error) {
	voicesMu.Lock()
	defer voicesMu.Unlock()

	dir := filepath.Join(localShare("piper"), "voices")

	if !hasWithdrawnVoice(dir) {
		return false, nil
	}

	fetched := false

	for _, voice := range PiperVoices() {
		to := filepath.Join(dir, voice.Name)

		if _, err := os.Stat(to); err == nil {
			continue
		}

		if !fetched {
			fmt.Fprintln(w, "Fetching the new voices; the ones an older version installed are no longer used.")
		}

		fetched = true

		if err := voiceFetch(voice, to, w); err != nil {
			return false, err
		}
	}

	return fetched, nil
}

// hasWithdrawnVoice reports whether a voices folder holds one of the voices
// an older release installed.
func hasWithdrawnVoice(dir string) bool {
	models, _ := filepath.Glob(filepath.Join(dir, "*.onnx"))

	for _, m := range models {
		if Withdrawn(m) {
			return true
		}
	}

	return false
}

// hasCurrentVoices reports whether a voices folder holds every voice this
// release installs.
func hasCurrentVoices(dir string) bool {
	for _, voice := range PiperVoices() {
		if _, err := os.Stat(filepath.Join(dir, voice.Name)); err != nil {
			return false
		}
	}

	return true
}

/*
 * installWhisper builds the recogniser, because there is no binary release for
 * Linux to download.
 *
 * This is the largest thing behind a button here, and it is behind one anyway.
 * The alternative for somebody who has never used a terminal is "clone this
 * repository and run cmake", which is not an instruction, it is a wall.
 *
 * The build tools come from the system's own package manager, which is the one
 * step that needs a password; everything after it happens in the home
 * directory.
 */
func installWhisper(w io.Writer) error {
	home, err := account.Home()
	if err != nil {
		return err
	}

	if _, err := exec.LookPath("cmake"); err != nil {
		fmt.Fprintln(w, "Installing the build tools first.")

		// The one step that needs the administrator password. Where
		// nobody can be asked, that is the answer, in words.
		argv, err := forRoot(aptInstall("build-essential", "cmake", "git"), true)
		if err != nil {
			return fmt.Errorf("could not install the build tools: %w", err)
		}

		if err := run(w, argv); err != nil {
			return fmt.Errorf("could not install the build tools: %w", err)
		}
	}

	src := filepath.Join(home, ".local", "src", "whisper.cpp")

	if err := fetchWhisperSource(w, src); err != nil {
		return err
	}

	fmt.Fprintln(w, "Building it. This takes a few minutes.")

	build := filepath.Join(src, "build")

	if err := runIn(w, src, []string{"cmake", "-B", "build", "-DCMAKE_BUILD_TYPE=Release"}); err != nil {
		return err
	}

	if err := runIn(w, src, []string{"cmake", "--build", "build", "--config", "Release", "-j"}); err != nil {
		return err
	}

	built := filepath.Join(build, "bin", "whisper-cli")

	if _, err := os.Stat(built); err != nil {
		return fmt.Errorf("the build finished but whisper-cli is not where it was expected")
	}

	if err := link(built, filepath.Join(localBin(), "whisper-cli"), src, w); err != nil {
		return err
	}

	/*
	 * And a model, without which it starts, prints an error and exits.
	 *
	 * The multilingual one, and this is the whole of the decision.
	 *
	 * It used to install ggml-base.en.bin: a third the size, faster, and
	 * unable to understand any language but English. Given Bulgarian it does
	 * not fail — it invents English, confidently, and the words come back
	 * fluent and wrong. The owner has been talking to a brain that could not
	 * understand him and neither of us knew, because nothing anywhere said so.
	 *
	 * An English-only default is defensible only if everybody who will ever
	 * run this speaks English. They do not. So the one that works for
	 * everybody is the one that is installed, and English speakers pay for it
	 * in seconds rather than everybody else paying for it in being
	 * misunderstood.
	 */
	model := filepath.Join(src, "models", SpeechModel)

	if Matches(model, "sha256", SpeechModelSHA256) != nil {
		fmt.Fprintln(w, "Downloading the speech model. It understands 99 languages, "+
			"which is why it is 488MB rather than 148.")
	}

	if err := fetchUnlessHere(SpeechModelPinned(), model, w); err != nil {
		return err
	}

	fmt.Fprintln(w, "Listening is installed.")

	return nil
}

/*
 * fetchUnlessHere makes to be the pinned file p.
 *
 * A file already there is hashed first and kept when it is the pinned one:
 * somebody pressing install again, or a copy from before 1.0 whose download
 * came from a branch and happens to be the same bytes, is not sent hundreds of
 * megabytes again. A file that is not the pinned one is replaced, and only by
 * a download that is.
 */
func fetchUnlessHere(p Pinned, to string, w io.Writer) error {
	if _, err := os.Stat(to); err == nil {
		if Matches(to, p.Algorithm, p.Sum) == nil {
			fmt.Fprintf(w, "%s is already here and is the published file\n", p.Name)

			return nil
		}

		fmt.Fprintf(w, "%s is here but is not the published file; fetching the published one\n", p.Name)
	}

	return Fetch(p, to, w)
}

/*
 * fetchWhisperSource puts the pinned release of whisper.cpp in src, and proves
 * it is that commit before anything is built from it.
 *
 * It used to be a shallow clone of the main branch: whatever had been pushed
 * that day, compiled and then run on every word somebody says. Now it is one
 * tag, and the commit it resolves to is compared with the one written down
 * (git rev-parse HEAD), so a tag moved upstream is refused rather than built.
 *
 * A clone left by an older copy of the program (which followed main) is
 * brought to the pinned commit in place, keeping its models folder; one that
 * is no git checkout, or a whole one, is somebody's own and is left alone.
 */
var whisperSource = struct{ repo, tag, commit string }{WhisperRepo, WhisperTag, WhisperCommit}

func fetchWhisperSource(w io.Writer, src string) error {
	fresh := false

	if _, err := os.Stat(src); os.IsNotExist(err) {
		fmt.Fprintf(w, "Fetching whisper.cpp %s.\n", whisperSource.tag)

		if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
			return err
		}

		// Beside its place until it is whole: a clone that a power cut ended
		// says nothing of whose it is.
		clearAside(src + halfName)

		half := src + halfName + strconv.Itoa(os.Getpid())
		_ = os.RemoveAll(half)

		if err := run(w, []string{
			"git", "-c", "advice.detachedHead=false", "clone", "--depth", "1",
			"--branch", whisperSource.tag, whisperSource.repo, half,
		}); err != nil {
			os.RemoveAll(half)

			return fmt.Errorf("could not fetch whisper.cpp %s: %w", whisperSource.tag, err)
		}

		// Setup may have been closed, and have said that all is gone.
		if askedToEnd(w) {
			os.RemoveAll(half)

			return ErrPaused
		}

		if err := os.Rename(half, src); err != nil {
			os.RemoveAll(half)

			return err
		}

		fresh = true
	} else if err != nil {
		return err
	} else if at, _ := headOf(src); at != whisperSource.commit {
		if !isShallow(src) {
			return fmt.Errorf("%s is not a copy of whisper.cpp this program fetched, so it is left as it is "+
				"and nothing was built; move it elsewhere and install again", src)
		}

		fmt.Fprintf(w, "Moving whisper.cpp to the release %s.\n", whisperSource.tag)

		// From the address written here, not from whatever the copy calls
		// its origin.
		if err := runIn(w, src, []string{
			"git", "fetch", "--depth", "1", "--no-tags", whisperSource.repo,
			"+refs/tags/" + whisperSource.tag + ":refs/tags/" + whisperSource.tag,
		}); err != nil {
			return fmt.Errorf("could not fetch whisper.cpp %s: %w", whisperSource.tag, err)
		}

		if err := runIn(w, src, []string{
			"git", "-c", "advice.detachedHead=false", "checkout", "--detach", "refs/tags/" + whisperSource.tag,
		}); err != nil {
			return fmt.Errorf("could not move %s to whisper.cpp %s (changed by hand?): %w", src, whisperSource.tag, err)
		}
	}

	at, err := headOf(src)
	if err != nil {
		return fmt.Errorf("could not tell which commit %s is: %w", src, err)
	}

	if at != whisperSource.commit {
		// A copy this call made is not left to be built by the next attempt.
		if fresh {
			os.RemoveAll(src)
		}

		return fmt.Errorf("whisper.cpp %s is commit %s, and the pinned release is %s; nothing was built",
			whisperSource.tag, at, whisperSource.commit)
	}

	if whisperIsOurs(src) {
		if err := restoreMissing(src); err != nil {
			return err
		}
	}

	fmt.Fprintf(w, "Checked: whisper.cpp is the pinned commit %s.\n", at[:12])

	return nil
}

// halfName follows the folder's name while whisper.cpp is being cloned, and
// the number of the process that clones it follows that.
const halfName = ".half-"

// restoreMissing brings back the files of a checkout that are not there, as
// after a removal that was cut short. One that is there is never written.
func restoreMissing(src string) error {
	git := func(argv ...string) (string, error) {
		cmd := exec.Command("git", argv...)
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(src))

		out, err := cmd.Output()

		return strings.TrimSpace(string(out)), err
	}

	// Without its list of files git finds none missing.
	if _, err := os.Stat(filepath.Join(src, ".git", "index")); os.IsNotExist(err) {
		_, _ = git("read-tree", "HEAD")
	}

	listed := filepath.Join(src, "CMakeLists.txt")

	if missing, err := git("ls-files", "--deleted"); err != nil {
		return err
	} else if _, err := os.Stat(listed); err == nil && missing == "" {
		return nil
	}

	// It ends with an error for the files it left as they are.
	_, _ = git("checkout-index", "--all", "--quiet")

	missing, err := git("ls-files", "--deleted")
	if _, gone := os.Stat(listed); err != nil || gone != nil || missing != "" {
		return fmt.Errorf("files of whisper.cpp are missing in %s and could not be restored; "+
			"delete that folder and install again", src)
	}

	return nil
}

// headOf is the commit a checkout is at. Only src itself is asked: git would
// otherwise look upwards and answer for a repository src merely sits inside.
func headOf(src string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(src))

	out, err := cmd.Output()
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(string(out)), nil
}

// tempFile makes an empty file of its own in the temporary folder and returns
// its name.
func tempFile(pattern string) (string, error) {
	file, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}

	name := file.Name()

	if err := file.Close(); err != nil {
		os.Remove(name)

		return "", err
	}

	return name, nil
}

// link points a name in ~/.local/bin at something in a folder of this
// program's, in place of a link that led there before or leads nowhere any
// more. Anything else by that name is somebody's own and is left alone, as a
// godot4 is.
func link(from, to, within string, w io.Writer) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}

	// Stat follows a link, so one that leads nowhere is not there.
	if _, err := os.Stat(to); err == nil && len(linksInto(within, filepath.Base(to))) == 0 {
		fmt.Fprintf(w, "%s is not from this program, and is left alone; the one installed now is at %s\n", to, from)

		return nil
	}

	_ = os.Remove(to)

	return os.Symlink(from, to)
}

func run(w io.Writer, argv []string) error {
	return runIn(w, "", argv)
}

func runIn(w io.Writer, dir string, argv []string) error {
	if len(argv) == 0 {
		return errors.New("there is no command to run")
	}

	if askedToEnd(w) {
		return ErrPaused
	}

	fmt.Fprintf(w, "$ %s\n", strings.Join(argv, " "))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stdout = w
	cmd.Stderr = w

	// A clone or a compile takes minutes: setup that is closed meanwhile ends
	// it, with what it started. Never the system's own installer, which is
	// not to be cut in the middle.
	if _, stops := w.(Stopper); stops && (argv[0] == "git" || argv[0] == "cmake") {
		sandbox.OwnGroup(cmd)

		cmd.Cancel = func() error { return sandbox.StopGroup(cmd.Process.Pid) }
		cmd.WaitDelay = 5 * time.Second

		go endWhenAsked(ctx, cancel, w)
	}

	err := cmd.Run()
	if err != nil && ctx.Err() != nil {
		return ErrPaused
	}

	return err
}

/*
 * Which speech model is installed, and where it comes from.
 *
 * Named here rather than written into the installer so that the interface can
 * say what it is about to download before it starts, and so the two cannot
 * drift apart — a setup screen promising one model and fetching another is a
 * small lie that costs somebody 488MB of surprise.
 */
const (
	// SpeechModel understands ninety-nine languages. See installWhisper for
	// why that rather than the English-only one, which is a third the size.
	SpeechModel = "ggml-small.bin"

	// SpeechModelFrom is one commit of the model's repository, never its
	// main branch; the digest is SpeechModelSHA256 (pinned.go).
	SpeechModelFrom = "https://huggingface.co/ggerganov/whisper.cpp/resolve/" +
		SpeechModelRevision + "/" + SpeechModel

	// SpeechModelSize is what it costs, for saying so before asking.
	SpeechModelSize = "488MB"
)

/*
 * installGodot fetches the engine, which is one file and nothing else.
 *
 * No compiler, no dependencies, no package manager and no password: the Linux
 * build is a single executable in a zip. That is what makes it worth offering
 * here — everything else optional on this list either needs apt or needs
 * building, and this needs neither.
 *
 * The release is pinned, and checked against the hash the project published
 * with it. It used to ask which release was current and fetch whatever came
 * back, which meant trusting an answer from the network and a file from the
 * network at once. A newer release is still reported — see godot.Latest — but
 * moving to it is an edit to pinned.go, not something a download decides.
 */
func installGodot(w io.Writer) error {
	release, err := GodotEngine()
	if err != nil {
		return err
	}

	fmt.Fprintf(w, "Fetching %s\n", release.Name)

	temp, err := os.MkdirTemp("", "pn-scripts-assistant-godot-*")
	if err != nil {
		return err
	}

	defer os.RemoveAll(temp)

	archive := filepath.Join(temp, "godot.zip")

	if err := Fetch(release, archive, w); err != nil {
		return err
	}

	engine, err := unzipGodot(archive, temp)
	if err != nil {
		return err
	}

	/*
	 * Beside what is there, never over it.
	 *
	 * Each release goes into a folder of its own, and godot4 on the PATH is
	 * a link to the one in use — so a newer release does not destroy the one
	 * projects were made with, and going back is pointing the link back. A
	 * godot4 this program did not put there is somebody's own and is left
	 * exactly as it is; the new release is still installed beside it and
	 * said so.
	 */
	folder := GodotFolder(release.Version)

	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}

	into := filepath.Join(folder, "godot")

	if err := copyExecutable(engine, into); err != nil {
		return err
	}

	link := filepath.Join(localBin(), "godot4")

	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}

	previous, err := os.Readlink(link)

	switch {
	case err == nil && !strings.HasPrefix(previous, GodotFolders()):
		fmt.Fprintf(w, "%s is a link somebody else made, and is left alone; Godot %s is at %s\n", link, release.Version, into)

		return nil
	case err != nil && !os.IsNotExist(err):
		if _, statErr := os.Lstat(link); statErr == nil {
			fmt.Fprintf(w, "%s is a Godot this program did not install, and is left alone; Godot %s is at %s\n",
				link, release.Version, into)

			return nil
		}
	}

	staged := link + ".new"
	os.Remove(staged)

	if err := os.Symlink(into, staged); err != nil {
		return err
	}

	if err := os.Rename(staged, link); err != nil {
		return err
	}

	if previous != "" && previous != into {
		fmt.Fprintf(w, "Godot %s is in use; the one before it is kept at %s, and godot4 can be pointed back at it\n",
			release.Version, previous)
	} else {
		fmt.Fprintf(w, "Godot %s is installed at %s\n", release.Version, into)
	}

	return nil
}

// GodotFolders is where this program keeps the Godot releases it installed.
func GodotFolders() string { return filepath.Join(localShare("pn-scripts-assistant"), "engines") }

// GodotFolder is one release's folder.
func GodotFolder(version string) string {
	return filepath.Join(GodotFolders(), "godot-"+strings.TrimSuffix(version, "-stable"))
}

// unzipGodot takes the engine out of the archive and returns where it landed.
func unzipGodot(archive, into string) (string, error) {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return "", fmt.Errorf("the download is not a zip: %w", err)
	}

	defer r.Close()

	for _, f := range r.File {
		name := filepath.Base(f.Name)

		if f.FileInfo().IsDir() || !strings.HasPrefix(strings.ToLower(name), "godot") {
			continue
		}

		// The console wrapper is a shell script beside the engine; the engine
		// is the one without an extension.
		if strings.Contains(strings.ToLower(name), "console") {
			continue
		}

		inside, err := f.Open()
		if err != nil {
			return "", err
		}

		out := filepath.Join(into, name)

		written, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			inside.Close()

			return "", err
		}

		_, err = io.Copy(written, inside)

		inside.Close()
		written.Close()

		if err != nil {
			return "", err
		}

		return out, nil
	}

	return "", fmt.Errorf("there is no engine in the archive")
}

// copyExecutable puts a file where it will be run from.
//
// Copied rather than linked: the source is in a temporary folder that is about
// to be deleted, and a link to a deleted file is a Godot that vanishes the
// moment setup finishes.
func copyExecutable(from, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}

	defer source.Close()

	dest, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}

	defer dest.Close()

	if _, err := io.Copy(dest, source); err != nil {
		return err
	}

	return dest.Sync()
}
