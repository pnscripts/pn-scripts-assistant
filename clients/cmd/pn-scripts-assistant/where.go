package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"pn-scripts-assistant/internal/away"
	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/vault"
	"pn-scripts-assistant/internal/brain/window"
)

/*
 * brainAsk lists the brains a start could not choose between, and opens
 * the window to choose: one of them, or a new brain. The choice is written
 * down (the note it replaces is kept, paths.Undo) and the program starts
 * again on it. Closing the window chooses nothing and changes nothing.
 */
func brainAsk(asked *paths.AskError) error {
	fmt.Fprint(os.Stderr, askText(asked))

	if !window.Available() {
		return errNothingMore
	}

	srv, err := away.NewAsk(asked.Brains, asked.Why)
	if err != nil {
		return errNothingMore
	}

	showAway(srv, 720, 560)

	return afterAsk(asked.Why, srv.Chosen(), srv.StartAgain())
}

/*
 * afterAsk does what the person answered. With the brain's drive away and
 * the same brain elsewhere, "the place is gone, begin again" is the
 * waiting window's answer (review 20.2): only the note of the drive is let
 * go of, and nothing is made or noted at once, so the drive plugged in
 * before the next start is still found by being there.
 */
func afterAsk(why, chosen string, fresh bool) error {
	if fresh && chosen == "" && why == finder.WhyDriveAwayCopyElsewhere {
		paths.Forget()

		fmt.Fprint(os.Stderr, "  Starting again. Run PN Scripts Assistant once more.\n\n")

		return errNothingMore
	}

	return startOn(chosen, fresh)
}

// startAgainSelf starts the program again, as it was started; replaceable
// so a test does not start itself.
var startAgainSelf = func() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}

	again := exec.Command(self, os.Args[1:]...)
	if err := again.Start(); err != nil {
		return err
	}

	go func() { _ = again.Wait() }()

	return nil
}

// startOn writes down the brain chosen in the window (or a new folder for
// a new brain) and starts the program again on it.
func startOn(chosen string, fresh bool) error {
	switch {
	case chosen != "":
		if _, err := paths.Choose(chosen); err != nil {
			return err
		}

	case fresh:
		if _, err := paths.Choose(newBrainFolder()); err != nil {
			return err
		}

	default:
		return errNothingMore
	}

	return startAgainSelf()
}

/*
 * newBrainFolder is where a new brain goes when somebody chose not to open
 * any of those found: the home folder's usual place, or, when a brain is
 * already there (one of those listed), a folder beside it named by the
 * day, so that nothing found is ever written over.
 */
func newBrainFolder() string {
	home := paths.HomeRoot()
	if _, err := os.Stat(filepath.Join(home, paths.Marker)); err != nil {
		return home
	}

	return home + "-" + time.Now().Format("2006-01-02-150405")
}

func askText(asked *paths.AskError) string {
	var b strings.Builder

	b.WriteString("\n  More than one brain could be the one PN Scripts Assistant uses (" + asked.Why + ").\n")
	b.WriteString("  Nothing was opened, changed or made. These were found:\n\n")

	for _, br := range asked.Brains {
		b.WriteString("    " + describe(br) + "\n")
	}

	b.WriteString("\n  Choose one with:  pn-scripts-assistant where --open <folder>\n")

	// Review 20.2: the drive away, the waiting window's ways out.
	if asked.Why == finder.WhyDriveAwayCopyElsewhere {
		b.WriteString("  or plug the drive in and start PN Scripts Assistant again,\n")
		b.WriteString("  or, if it is gone for good:  pn-scripts-assistant start-again\n\n")

		return b.String()
	}

	b.WriteString("  or begin a new brain with:  pn-scripts-assistant where --new\n\n")

	return b.String()
}

// describe is one brain on one line.
func describe(br finder.Brain) string {
	var parts []string

	if br.Name != "" {
		parts = append(parts, br.Name)
	}

	parts = append(parts, br.Path, fmt.Sprintf("%d memories, %d messages", br.Facts, br.Messages))

	if !br.LastChange.IsZero() {
		parts = append(parts, "changed "+br.LastChange.Local().Format("02.01.2006 15:04"))
	}

	if br.ID != "" {
		parts = append(parts, "id "+br.ID)
	}

	for _, n := range []struct {
		on   bool
		word string
	}{{br.Temporary, "temporary folder"}, {br.Trash, "in the trash"}, {br.Copy, "a copy"}, {br.Backup, "backup folder"}, {br.Trouble != "", "unreadable: " + br.Trouble}} {
		if n.on {
			parts = append(parts, n.word)
		}
	}

	if br.Meaning != "" {
		parts = append(parts, "meaning "+br.Meaning[:12])
	}

	return strings.Join(parts, " · ")
}

/*
 * runWhere says which brain this computer opens and why, and lists every
 * brain found; with --open it chooses one, with --new it begins a new one,
 * with --undo it puts back the note of where the brain is that was there
 * before the last change, with --history it lists those kept.
 */
func runWhere(args []string) error {
	fs := flag.NewFlagSet("where", flag.ExitOnError)
	open := fs.String("open", "", "open this brain from now on (a folder from the list)")
	fresh := fs.Bool("new", false, "begin a new, empty brain from now on (nothing found is changed)")
	undo := fs.Bool("undo", false, "put back the note of where the brain is from before the last change")
	history := fs.Bool("history", false, "list the notes kept from before each change (30 days)")
	meaning := fs.Bool("meaning", false, "also read what each brain means (asks this computer's keyring for each brain's key)")
	compare := fs.Bool("compare", false, "compare two brains (or saved meanings) by what they mean: where --compare <before> <after>")
	save := fs.String("save-meaning", "", "write what the brain in the folder given means to this file: where --save-meaning <file> <brain>")
	fs.Parse(args)

	switch {
	case *compare:
		if fs.NArg() != 2 {
			return fmt.Errorf("where --compare needs two brains or saved meanings")
		}

		return compareMeanings(fs.Arg(0), fs.Arg(1))

	case *save != "":
		if fs.NArg() != 1 {
			return fmt.Errorf("where --save-meaning needs one brain")
		}

		m, err := meaningOf(fs.Arg(0))
		if err != nil {
			return err
		}

		raw, err := json.MarshalIndent(m, "", " ")
		if err != nil {
			return err
		}

		return finder.WriteFileAtomic(*save, raw, 0o600)

	case *undo:
		k, err := paths.Undo()
		if errors.Is(err, paths.ErrNothingToUndo) {
			fmt.Print("\n  Nothing to undo: no earlier note was kept.\n\n")

			return nil
		}

		if err != nil {
			return err
		}

		fmt.Printf("\n  Put back: PN Scripts Assistant opens %s again (as before %s).\n\n", k.Path, k.At.Local().Format("02.01.2006 15:04"))

		return nil

	case *history:
		list := paths.History()
		if len(list) == 0 {
			fmt.Print("\n  No earlier notes are kept.\n\n")

			return nil
		}

		fmt.Println()

		for _, k := range list {
			fmt.Printf("  %s  %s  (%s)\n", k.At.Local().Format("02.01.2006 15:04"), k.Path, k.Why)
		}

		fmt.Println()

		return nil

	case *open != "":
		dir, err := filepath.Abs(*open)
		if err != nil {
			return err
		}

		b := finder.Inspect(dir, nil)
		if b.ID == "" {
			return fmt.Errorf("%s is not a brain (no readable %s in it)", dir, paths.Marker)
		}

		if b.Copy {
			return fmt.Errorf("%s is a copy; make it the brain from the app (Storage, copies)", dir)
		}

		if _, err := paths.Choose(dir); err != nil {
			return err
		}

		fmt.Printf("\n  From now on PN Scripts Assistant opens %s.\n  The note it replaced is kept: pn-scripts-assistant where --undo\n\n", dir)

		return nil

	case *fresh:
		dir := newBrainFolder()
		if _, err := paths.Choose(dir); err != nil {
			return err
		}

		fmt.Printf("\n  A new brain is at %s. Nothing found elsewhere was changed.\n\n", dir)

		return nil
	}

	if *meaning {
		paths.KeyFor = keyFromThisComputer
	}

	root, err := paths.Find()

	fmt.Println()

	var (
		elsewhere *paths.AwayError
		asked     *paths.AskError
	)

	switch {
	case err == nil && root.Chosen == "":
		fmt.Printf("  Opens %s, as noted.\n", root.Path)
	case err == nil:
		fmt.Printf("  Opens %s (%s).\n", root.Path, root.Chosen)
	case errors.As(err, &elsewhere):
		fmt.Printf("  Waits for %s, which is not there.\n", elsewhere.Path)
	case errors.As(err, &asked):
		fmt.Printf("  Asks which brain to open (%s).\n", asked.Why)
	case errors.Is(err, paths.ErrNotFound):
		fmt.Print("  Finds no brain: the next start makes a new one.\n")
	default:
		return err
	}

	found := paths.Look(context.Background())

	fmt.Printf("\n  Brains found (%d):\n", len(found))

	for _, b := range found {
		fmt.Printf("    %s\n", describe(b))
	}

	fmt.Println()

	return nil
}

// keyFromThisComputer is a brain's key from this computer's keyring, or
// nil: read only, never made.
func keyFromThisComputer(dir string) *vault.Key {
	u, err := vault.Unlock(dir, vault.System(), false)
	if err != nil {
		return nil
	}

	return u.Key
}

// meaningOf is what a brain folder, or a meaning saved by --save-meaning,
// means.
func meaningOf(where string) (finder.Meaning, error) {
	if info, err := os.Stat(where); err == nil && !info.IsDir() {
		raw, err := os.ReadFile(where)
		if err != nil {
			return finder.Meaning{}, err
		}

		var m finder.Meaning
		if err := json.Unmarshal(raw, &m); err != nil {
			return finder.Meaning{}, fmt.Errorf("%s is not a saved meaning: %w", where, err)
		}

		return m, nil
	}

	dir, err := filepath.Abs(where)
	if err != nil {
		return finder.Meaning{}, err
	}

	return finder.MeaningOf(dir, keyFromThisComputer(dir))
}

/*
 * compareMeanings says how the second differs from the first by meaning:
 * what was lost, gained, written twice, and contradicted. It ends with an
 * error when anything differs, so a script can rely on it.
 */
func compareMeanings(before, after string) error {
	a, err := meaningOf(before)
	if err != nil {
		return err
	}

	b, err := meaningOf(after)
	if err != nil {
		return err
	}

	d := finder.Compare(a, b)

	fmt.Printf("\n  Before: %s\n  After:  %s\n\n", a.Print(), b.Print())

	if d.Same() {
		fmt.Print("  The same in meaning.\n\n")

		return nil
	}

	for _, part := range []struct {
		name string
		list []string
	}{{"Lost", d.Lost}, {"Gained", d.Gained}, {"Written twice", d.Twice}} {
		for _, l := range part.list {
			fmt.Printf("  %s: %s\n", part.name, l)
		}
	}

	for _, c := range d.Contradicted {
		fmt.Printf("  Contradicted: %s / %s\n", c[0], c[1])
	}

	fmt.Println()

	return fmt.Errorf("the two differ in meaning: %d lost, %d gained, %d written twice, %d contradicted",
		len(d.Lost), len(d.Gained), len(d.Twice), len(d.Contradicted))
}

// The window, replaceable so a test can answer it without a window.
var (
	windowOpen    = window.Open
	windowClose   = window.Close
	answeredPause = 4 * time.Second

	// windowInBrowser: the page is in the system browser, not a window
	// of the program's own. beatsLost: how long the page may be silent
	// there before its tab counts as closed (a hidden tab's timers are
	// slowed to about one a minute); beatsLooked: how often that is seen.
	windowInBrowser = window.InBrowser
	beatsLost       = 3 * time.Minute
	beatsLooked     = 5 * time.Second
)

/*
 * showAway shows the away or ask window until it closes, or until the
 * person has answered and has had a moment to read what happens next: the
 * window is then ended by the program. Waiting for the person to close it
 * left "it opens now" on the screen while nothing opened, and where the
 * page is in the system browser (Windows without a working WebView2) a
 * closed tab tells nobody, so the program waited for ever. There, a page
 * silent for beatsLost (its tab closed without an answer) ends the window
 * too, as closing it would. The window's server stops with it, so its
 * address answers nothing after.
 */
func showAway(srv *away.Server, width, height int) {
	open, end, inBrowser := windowOpen, windowClose, windowInBrowser
	pause, lost, looked := answeredPause, beatsLost, beatsLooked

	done := make(chan struct{})
	ended := make(chan struct{})

	go srv.Serve(func() { close(done) })

	go func() {
		select {
		case <-done:
			select {
			case <-time.After(pause):
			case <-ended:
				return
			}

			end()
		case <-ended:
		}
	}()

	/*
	 * In the system browser, a tab closed without an answer: the page has
	 * stopped saying it is open. Ended as if closed: nothing chosen.
	 * Silence is counted in this loop's own looks, never by the clock: a
	 * ticker does not pile up looks while the computer sleeps, so waking
	 * after a night is one look, not three minutes (review 5.2). A tab the
	 * browser itself put to sleep (Edge after two hours idle) beats no
	 * more and is taken for closed: the person starts again.
	 */
	go func() {
		tick := time.NewTicker(looked)
		defer tick.Stop()

		most := int(lost / looked)
		if most < 2 {
			most = 2
		}

		seen, silent := srv.LastBeat(), 0

		for {
			select {
			case <-ended:
				return
			case <-done:
				return
			case <-tick.C:
			}

			if beat := srv.LastBeat(); !beat.Equal(seen) {
				seen, silent = beat, 0

				continue
			}

			silent++

			if inBrowser() && silent > most {
				end()

				return
			}
		}
	}()

	_ = open(srv.URL(), "PN Scripts Assistant", width, height)

	close(ended)
	srv.Close()
}
