package preflight

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"runtime"
	"slices"
	"strings"

	"pn-scripts-assistant/internal/ollamachild"
)

/*
 * Taking back off the machine what this program put on it.
 *
 * Installing was reversible only by knowing where nine directories are and
 * deleting them by hand in a terminal — which is the wall the whole setup
 * screen exists to remove, standing again at the other end. Somebody who is
 * allowed to install five gigabytes with one press should be allowed to take
 * it off the same way.
 *
 * Each of these removes exactly what its installer created and nothing near
 * it. That is why they are written out rather than driven from a list of
 * paths: "delete ~/.local/bin/ollama" is a fact about installOllama, and the
 * place to keep it is beside installOllama, where the next person changing
 * one will see the other.
 *
 * Models are not touched here. They are gigabytes, they are shared by
 * everything that uses ollama, and somebody removing "the voice" has not asked
 * to lose the model they spent an hour downloading. Removing those is its own
 * deliberate act.
 */

// removeAll deletes a path and says so, treating "already gone" as success —
// which it is: the point is that the thing is not there afterwards.
func removeAll(w io.Writer, path string) error {
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return nil
	}

	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("could not remove %s: %w", path, err)
	}

	fmt.Fprintf(w, "Removed %s\n", path)

	return nil
}

/*
 * What each piece occupies, named once.
 *
 * The remover and the "how much would this free" measurement have to agree
 * about what a piece consists of, and the only way to guarantee that is for
 * them to read the same list. A second list written beside the first is a
 * second list that goes stale — the failure this program has already had
 * twice, in the requirement checks and in the provider table.
 */
func ollamaPaths() []string {
	// On Windows it is one folder of the program's own.
	if runtime.GOOS == "windows" {
		if dir := ownOllamaFolder(); dir != "" {
			return []string{dir}
		}

		return nil
	}

	home, err := account.Home()
	if err != nil {
		return nil
	}

	return []string{
		filepath.Join(home, ".local", "bin", "ollama"),
		filepath.Join(home, ".local", "lib", "ollama"),
		filepath.Join(home, ".config", "systemd", "user", "ollama.service"),
	}
}

func voicePaths() []string {
	home, err := account.Home()
	if err != nil {
		return nil
	}

	into := filepath.Join(home, ".local", "share", "piper")

	return append([]string{into}, linksInto(into, "piper")...)
}

func listeningPaths() []string {
	home, err := account.Home()
	if err != nil {
		return nil
	}

	into := filepath.Join(home, ".local", "src", "whisper.cpp")
	if !whisperIsOurs(into) {
		return nil
	}

	return append(linksInto(into, "whisper-cli", "whisper-server"), into)
}

// whisperIsOurs is whether a copy of whisper.cpp is one fetchWhisperSource
// made: cut to one commit, which is checked out by itself and on no branch.
func whisperIsOurs(src string) bool {
	head, err := os.ReadFile(filepath.Join(src, ".git", "HEAD"))

	return err == nil && isShallow(src) && !strings.HasPrefix(string(head), "ref:")
}

// isShallow is whether a checkout was cut short, as every one this program
// made was, from its first release on. A whole one is somebody's own.
func isShallow(src string) bool {
	_, err := os.Stat(filepath.Join(src, ".git", "shallow"))

	return err == nil
}

// linksInto is those of the names in ~/.local/bin that lead into a folder of
// this program's. A program of somebody's own by the same name is not one.
func linksInto(folder string, names ...string) []string {
	var links []string

	for _, name := range names {
		link := filepath.Join(localBin(), name)

		if to, err := os.Readlink(link); err == nil && strings.HasPrefix(to, folder+string(filepath.Separator)) {
			links = append(links, link)
		}
	}

	return links
}

// The places the installers write to, whoever has something there: a part is
// only taken back by setup when all of these were empty (Requirement.Here).
func voicePlaces() []string { return []string{localShare("piper"), filepath.Join(localBin(), "piper")} }

func listeningPlaces() []string {
	home, err := account.Home()
	if err != nil {
		return nil
	}

	return []string{filepath.Join(home, ".local", "src", "whisper.cpp"), filepath.Join(localBin(), "whisper-cli")}
}

func godotPlaces() []string { return []string{filepath.Join(localBin(), "godot4")} }

/*
 * godotPaths is the engines this program put there, the link to one of them,
 * and the export templates of their releases. A godot4 of somebody's own is
 * left alone by the installer and is here too; templates of other releases
 * came from Godot itself; and app_userdata beside them holds the saved games
 * of every project.
 */
func godotPaths() []string {
	home, err := account.Home()
	if err != nil {
		return nil
	}

	paths := append([]string{GodotFolders()}, linksInto(GodotFolders(), "godot4")...)

	releases := []string{strings.TrimSuffix(GodotVersion, "-stable")}

	engines, _ := os.ReadDir(GodotFolders())
	for _, engine := range engines {
		if version, ok := strings.CutPrefix(engine.Name(), "godot-"); ok && !slices.Contains(releases, version) {
			releases = append(releases, version)
		}
	}

	for _, version := range releases {
		paths = append(paths, filepath.Join(home, ".local", "share", "godot", "export_templates", version+".stable"))
	}

	return paths
}

func removeOllama(w io.Writer) error {
	home, err := account.Home()
	if err != nil {
		return err
	}

	// The watch starts nothing while the files are being removed.
	defer whileChanged()()

	/*
	 * The service first, and stopped before it is deleted.
	 *
	 * Deleting the unit under a running service leaves ollama running with no
	 * unit describing it — a process holding port 11434 that nothing on the
	 * machine claims, which then makes the next install look broken.
	 */
	unit := filepath.Join(home, ".config", "systemd", "user", "ollama.service")

	if _, err := os.Stat(unit); err == nil && runtime.GOOS == "linux" {
		for _, args := range [][]string{
			{"stop", "ollama"},
			{"disable", "ollama"},
		} {
			// Best effort: a machine with no systemd session still gets the
			// files removed, which is the part that matters.
			_, _ = userService(args...)
		}

		if err := removeAll(w, unit); err != nil {
			return err
		}

		_, _ = userService("daemon-reload")
	}

	// And the one the assistant keeps running itself, where it does: the
	// same reason, and on Windows a running program's files cannot be
	// removed at all.
	ollamachild.Default.Stop()

	for _, path := range ollamaPaths() {
		if err := removeAll(w, path); err != nil {
			return err
		}
	}

	fmt.Fprintln(w, "Ollama is removed. The models it downloaded are still in "+
		filepath.Join(home, ".ollama")+". Remove those separately if you want the space back.")

	return nil
}

func removeVoice(w io.Writer) error {
	for _, path := range voicePaths() {
		if err := removeAll(w, path); err != nil {
			return err
		}
	}

	fmt.Fprintln(w, "The neural voice is removed. It will fall back to the "+
		"system robot voice, which came with the system and is still there.")

	return nil
}

func removeListening(w io.Writer) error {
	// The speech model lives inside the source tree, so this takes it too —
	// which is what somebody removing "the recogniser" means.
	for _, path := range listeningPaths() {
		// What says whose it is goes last: cut short, the rest can still be
		// removed.
		// Not through a link: what it leads to is elsewhere.
		var inside []os.DirEntry
		if info, err := os.Lstat(path); err == nil && info.IsDir() {
			inside, _ = os.ReadDir(path)
		}

		for _, entry := range inside {
			if entry.Name() == ".git" {
				continue
			}

			if err := os.RemoveAll(filepath.Join(path, entry.Name())); err != nil {
				return fmt.Errorf("could not remove %s: %w", path, err)
			}
		}

		if err := removeAll(w, path); err != nil {
			return err
		}
	}

	fmt.Fprintln(w, "Listening is removed. The Talk button will not appear.")

	return nil
}

func removeGodot(w io.Writer) error {
	/*
	 * The program, not the projects.
	 *
	 * The engine and its export templates, which this installed. Anybody's
	 * games live wherever they made them, and what was saved while playing
	 * them in ~/.local/share/godot/app_userdata; neither is touched.
	 */
	for _, path := range godotPaths() {
		if err := removeAll(w, path); err != nil {
			return err
		}
	}

	fmt.Fprintln(w, "Godot is removed. Any games you made are untouched.")

	return nil
}

/*
 * removeOllamaModel takes one model back off, by name.
 *
 * The models arrive as requirements — "Embedding model" is a requirement whose
 * installer is an ollama pull — and requirements are undone by a RemoveFunc.
 * Without one, closing setup half way removed the Ollama it had installed and
 * left the model it had downloaded sitting in a store nothing could read: the
 * rollback said "the machine is as it was" while leaving 274MB of orphan
 * behind it.
 *
 * Order saves this: the rollback undoes newest first, models were installed
 * after Ollama, so ollama is still there to run when this is called.
 */
func removeOllamaModel(name string) func(io.Writer) error {
	return func(w io.Writer) error {
		if !ollamaHere() {
			// Nothing to do, and not a failure: with ollama gone the store is
			// unreadable anyway, and removing Ollama says where it is.
			fmt.Fprintf(w, "Ollama is not here, so %s cannot be removed through it.\n", name)

			return nil
		}

		if err := RemoveModel(name); err != nil {
			return fmt.Errorf("removing %s: %w", name, err)
		}

		fmt.Fprintf(w, "Removed the model %s\n", name)

		return nil
	}
}
