// Command pn-scripts-assistant is PN Scripts Assistant itself.
//
// One binary, one file on disk for the data, and nothing else running. There is
// no database server to install, no container runtime and no queue daemon. That
// is the point of it: an assistant that cannot start until somebody has stood a
// stack of services up first is not one anybody keeps.
package main

//go:generate go run manifest_gen.go

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/latest"
	"sort"

	"context"
	"log/slog"
	"net"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"pn-scripts-assistant/internal/away"
	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/browse"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/copies"
	"pn-scripts-assistant/internal/brain/desktop"
	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/logs"
	"pn-scripts-assistant/internal/brain/machinecare"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/release"
	"pn-scripts-assistant/internal/brain/sandbox"
	"pn-scripts-assistant/internal/brain/server"
	"pn-scripts-assistant/internal/brain/speech"
	"pn-scripts-assistant/internal/brain/storage"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/terms"
	"pn-scripts-assistant/internal/brain/vault"
	"pn-scripts-assistant/internal/brain/vouch"
	"pn-scripts-assistant/internal/brain/window"
	"pn-scripts-assistant/internal/preflight"
	"pn-scripts-assistant/internal/setup"
)

func main() {
	// A copy of this program started to confine a command: it restricts
	// itself and becomes that command, before anything else happens.
	if sandbox.Main() {
		return
	}

	sandbox.Enable()

	// The copy from the Microsoft Store and the ordinary one keep their
	// settings apart; the second of them begins with those of the first. A
	// portable copy has a brain of its own and nothing to begin with.
	if _, portable := paths.PortableRoot(); !portable {
		if err := account.BringSettings(paths.Name); err != nil {
			fmt.Fprintf(os.Stderr, "the settings of the other copy could not be brought over: %v\n", err)
		}
	}

	// What setup installed for this person (Ollama) is found by this
	// program even where their desktop's PATH does not have its folder.
	preflight.PutOwnProgramsOnPath()

	// No arguments means "run the app". Double-clicking an icon passes none,
	// and that is the path most people will take.
	if len(os.Args) < 2 {
		err := runApp(nil)

		// An Ollama this program started itself ends with it.
		preflight.StopOllama()

		// An update waiting for this program to be gone starts now, as the
		// last thing it does. See latest.RunPending.
		latest.RunPending()

		if err != nil {
			report(err)
		}

		return
	}

	var err error

	switch os.Args[1] {
	case "app":
		err = runApp(os.Args[2:])
	case "serve":
		err = runServe(os.Args[2:])
	case "rewrite-paths":
		err = runRewritePaths(os.Args[2:])
	case "ingest":
		err = runIngest(os.Args[2:])
	case "mic-test":
		err = runMicTest(os.Args[2:])
	case "drives":
		err = runDrives(os.Args[2:])
	case "move":
		err = runMove(os.Args[2:])
	case "tidy":
		err = runTidy(os.Args[2:])
	case "start-over":
		err = runStartOver(os.Args[2:])
	case "promote":
		err = runPromote(os.Args[2:])
	case "copies":
		err = runCopies(os.Args[2:])
	case "places":
		err = runPlaces(os.Args[2:])
	case "status":
		err = runStatus(os.Args[2:])
	case "menu":
		err = runMenu(os.Args[2:])
	case "setup":
		err = runSetup(os.Args[2:])
	case "render":
		/*
		 * Not for people. This is the child process that opens a page.
		 *
		 * A subcommand of the same binary rather than a second program: there
		 * is nothing to install, nothing to keep in step, and it is still a
		 * separate process — which is the whole point, because WebKit wants
		 * the main thread and a page that crashes it should crash something
		 * disposable rather than somebody's assistant.
		 */
		err = runRender(os.Args[2:])
	case "snapshot":
		// Not for people either: the child that runs a built web game for a
		// few seconds and photographs it. See browse.Snapshot.
		err = runSnapshot(os.Args[2:])
	case "start-again":
		err = runStartAgain(os.Args[2:])
	case "where":
		err = runWhere(os.Args[2:])
	// The daily look for brains and skills, in a process of its own at the
	// lowest priority, and a start of the program after another has
	// ended: both started by the program itself, not for people.
	case "find-sweep":
		err = runFindSweep(os.Args[2:])
	case "relaunch-after":
		err = runRelaunchAfter(os.Args[2:])
	// A brain carried to a machine that has never seen it, unlocked from a
	// terminal with its recovery key; the app asks in a window instead.
	case "unlock":
		err = runUnlock(os.Args[2:])
	case "read-log":
		err = runReadLog(os.Args[2:])
	// Not for people: opens a window on a page of its own and says whether it
	// loaded. The release runs it on a real Windows (window_check.go).
	case "window-check":
		err = runWindowCheck(os.Args[2:])
	// Not typed by people: another program (Claude Code, Claude Desktop,
	// Cursor) starts this and talks to it over its standard streams. Nothing
	// else may be written to standard output on this path (mcp.go).
	case "mcp":
		if err := runMCP(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "pn-scripts-assistant mcp: %v\n", err)
			os.Exit(1)
		}

		return

	// Which copy is this. The first question anybody is asked when they
	// report something, and until now there was no way to answer it.
	case "update":
		if err := runUpdate(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		return

	case "version", "-v", "--version":
		fmt.Println(release.Full(config.Product))

		return

	case "help", "-h", "--help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}

	// An Ollama this program started itself ends with it.
	preflight.StopOllama()

	latest.RunPending()

	if err != nil {
		report(err)
	}
}

/*
 * keepOllama starts the assistant's own Ollama where nothing else does, and
 * goes on seeing that there is one while the program runs.
 *
 * Before anything asks whether a model is here: on a machine without user
 * services nothing started Ollama after the day it was installed, and the
 * program read that as "no model" and opened setup instead of answering.
 * One the person already runs is used as it is and never touched; see
 * preflight.KeepOllamaRunning for the whole rule.
 */
func keepOllama(ctx context.Context, address string, logger *slog.Logger) {
	said := saidTo(logger)

	preflight.KeepOllamaRunning(address, said)

	go preflight.WatchOllama(ctx, func() string { return address }, said)
}

// saidTo writes what a step says, a line at a time, to the log.
func saidTo(logger *slog.Logger) io.Writer {
	return lineWriter(func(line string) { logger.Info(line) })
}

type lineWriter func(string)

func (w lineWriter) Write(p []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			w(line)
		}
	}

	return len(p), nil
}

/*
 * report ends the program, saying why in the place somebody is looking.
 *
 * The data root being away is the one failure that has to be explained in a
 * window rather than on a stream: it happens when a drive is not plugged in,
 * it happens to somebody who started the program by clicking an icon, and the
 * message that used to explain it went to a terminal that person never opened.
 * What they saw was a program that did not start.
 *
 * Handled here rather than at each caller because every command reaches the
 * data root through openDB, and ten call sites meant the window appeared for
 * two of them — including neither of the two somebody double-clicking an icon
 * would ever reach.
 */
func report(err error) {
	var elsewhere *paths.AwayError

	if errors.As(err, &elsewhere) {
		// brainAway prints its own explanation and opens the window.
		_ = brainAway(elsewhere)
		os.Exit(1)
	}

	var asked *paths.AskError

	if errors.As(err, &asked) {
		// brainAsk lists the brains and opens the window to choose.
		if brainAsk(asked) != nil {
			os.Exit(1)
		}

		os.Exit(0)
	}

	fmt.Fprintf(os.Stderr, "\n  %v\n\n", err)
	os.Exit(1)
}

/*
 * runMenu puts the brain in the applications menu.
 *
 * The same thing the System tab does, for somebody who would rather type it —
 * and for the very first launch, where a person who has just downloaded one
 * file has nothing to click yet.
 */
func runMenu(args []string) error {
	fs := flag.NewFlagSet("menu", flag.ExitOnError)
	remove := fs.Bool("remove", false, "take the entry out of the menu again")
	fs.Parse(args)

	if *remove {
		if entry := desktop.SystemWide(); entry != "" {
			return fmt.Errorf("this entry was installed with the package (%s)\n"+
				"  remove it with: sudo apt remove %s", entry, paths.Name)
		}

		if err := desktop.Remove(); err != nil {
			return err
		}

		fmt.Print("\n  Taken out of the applications menu.\n\n")

		return nil
	}

	cfg := config.Config{Name: config.Product}

	if root, err := paths.Find(); err == nil {
		if loaded, err := config.Load(root.Path); err == nil {
			cfg = loaded
		}
	}

	packaged := desktop.SystemWide() != ""

	entry, err := desktop.Install(cfg.Name)
	if err != nil {
		return err
	}

	if packaged {
		fmt.Printf("\n  %s is already in the applications menu, installed with the package.\n"+
			"  %s\n  Nothing was written.\n\n", cfg.Name, entry)

		return nil
	}

	fmt.Printf("\n  %s is in the applications menu.\n  %s\n\n", cfg.Name, entry)

	return nil
}

func usage() { usageTo(os.Stderr) }

// usageTo writes the help: every line a command a person can type, under the
// program's own name.
func usageTo(w io.Writer) {
	fmt.Fprint(w, `PN Scripts Assistant

  pn-scripts-assistant                    run the app: serve, and open the window
  pn-scripts-assistant serve              serve only, without a window
  pn-scripts-assistant status             where the data lives and what is in it
  pn-scripts-assistant ingest <dir>...    learn about the projects and documents in a folder
  pn-scripts-assistant ingest --browser   learn which websites you use (domains only, never URLs)
  pn-scripts-assistant promote            turn validated lessons into durable knowledge
  pn-scripts-assistant mic-test           listen once and report what the microphone heard
  pn-scripts-assistant drives             where the brain could live, and how much room is left
  pn-scripts-assistant copies             where copies of the brain are kept  (--now to copy)
  pn-scripts-assistant places             the drives and folders it learns from  (--read to read some)
  pn-scripts-assistant move <dir>         move the brain to another drive, verifying every byte
  pn-scripts-assistant tidy               clear self-descriptions out of the review queue
  pn-scripts-assistant start-over         empty the review queue and let those files be read again
  pn-scripts-assistant start-over --facts forget memories of files in folders it no longer reads
  pn-scripts-assistant start-over --all   forget everything learned and read every folder again
  pn-scripts-assistant setup              choose the drive, the model and the keys again
  pn-scripts-assistant start-again        stop waiting for a drive that is gone for good
  pn-scripts-assistant where              which brain opens and why, and every brain found  (--undo, --history, --open <dir>)
  pn-scripts-assistant menu               put PN Scripts Assistant in the applications menu
  pn-scripts-assistant menu --remove      take it out again
  pn-scripts-assistant rewrite-paths      repair stored paths after a move, then re-embed
  pn-scripts-assistant unlock             open an encrypted brain on a new machine with its recovery key
  pn-scripts-assistant read-log           this program's log, its sealed lines opened
  pn-scripts-assistant version            which copy of the program this is
  pn-scripts-assistant update [--check]   look for a newer version and install it the way this copy was installed
  pn-scripts-assistant mcp                for Claude Code, Claude Desktop or Cursor to start: lets them ask the running assistant

`)
}

// openDB resolves the data root and opens the database inside it.
func openDB() (*store.DB, paths.Root, error) {
	root, err := paths.FindOrCreate()
	if err != nil {
		return nil, paths.Root{}, fmt.Errorf("locating the data root: %w", err)
	}

	/*
	 * Sealed (ADR 0008): the key from this machine's keyring, or a new one
	 * for a brain that has none, or the recovery key on a machine that has
	 * never seen this brain. Then whatever is still in the clear is sealed —
	 * once, with a proved copy first, resumably — and only then is anything
	 * read.
	 */
	// Said before anything makes the database: see sayWhenTheBrainIsFrom.
	existed, err := sayANewBrainIsNew(root.Path, root.DatabasePath())
	if err != nil {
		return nil, root, err
	}

	u, err := unlockBrain(root)
	if err != nil {
		return nil, root, err
	}

	db, err := store.OpenSealed(root.DatabasePath(), u.Key)
	if err != nil {
		return nil, root, err
	}

	if existed {
		sayWhenTheBrainIsFrom(db, root.Path)
	}

	if done, err := db.SealInPlace(context.Background()); err != nil {
		db.Close()

		return nil, root, fmt.Errorf("sealing the brain: %w", err)
	} else if done.Rows > 0 {
		fmt.Fprintf(os.Stderr, "  sealed %d records in place; a sealed copy of the brain as it was is in %s\n",
			done.Rows, store.BackupBeforeSealing(root.DatabasePath()))
	} else {
		if done.PutRight > 0 {
			fmt.Fprintf(os.Stderr, "  %d records an older version could not read back can be read again\n", done.PutRight)
		}

		for _, left := range done.LeftAsFound {
			fmt.Fprintf(os.Stderr, "  a table could not be looked through for text an older version left unreadable (%s); it is tried again at the next start\n", left)
		}
	}

	if err := sealTheRest(root.Path, u.Key); err != nil {
		db.Close()

		return nil, root, err
	}

	// Its numbers on the storage it is on, as this computer knows them
	// from now on (a clone the person kept gets a copy number of its own).
	paths.NoteOpened(root, db.Identity, db.NewCopy)

	return db, root, nil
}

/*
 * sayANewBrainIsNew writes, before a new brain's database is made, that the
 * brain is made by a release whose default is private (1.6.0, ADR 0011), and
 * says whether the database was already there.
 *
 * Before, and not after: a start that ends between the two leaves a word
 * and no database, which is still a new brain. The other order left a
 * database with no word, which the next start took for a brain from before
 * and read as open. A new brain whose word cannot be written is not made.
 */
func sayANewBrainIsNew(root, database string) (existed bool, err error) {
	if _, err := os.Stat(database); err == nil {
		return true, nil
	}

	if err := config.WriteBornAnew(root); err != nil {
		return false, fmt.Errorf("starting a new brain: %w", err)
	}

	return false, nil
}

/*
 * sayWhenTheBrainIsFrom writes, on the first start of an older brain under
 * this release, whether a release from before had left a one-time mark of
 * its own in the database. Every release since 1.0 has, and all of those
 * read settings as opened; the settings need that for a file none of them
 * could write to (config.Born). Asked before anything of this release
 * leaves a mark of its own, and written once.
 */
func sayWhenTheBrainIsFrom(db *store.DB, root string) {
	if _, err := os.Stat(filepath.Join(root, config.BornFile)); err == nil {
		return
	}

	ran, err := db.AnyChore()
	if err != nil {
		return
	}

	word := config.BornBefore
	if ran {
		word = config.BornBeforeOpened
	}

	_ = config.WriteBorn(root, word)
}

func runStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	fs.Parse(args)

	db, root, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	fmt.Printf("\n  data root : %s\n", root.Path)
	fmt.Printf("  database  : %s\n", root.DatabasePath())

	// Where to look when it did not start. Printed whether or not the file
	// exists yet: somebody reading this needs the path either way, and "there
	// is nothing there" is itself an answer.
	fmt.Printf("  log       : %s\n", logs.File())
	fmt.Printf("  encrypted : %s\n", keyringSummary())

	if info, err := os.Stat(root.DatabasePath()); err == nil {
		fmt.Printf("  size      : %.1f MB\n", float64(info.Size())/(1<<20))
	}

	// How it was found, what the journal on this computer still holds, and
	// a fingerprint of what the brain means (equal for two brains that mean
	// the same, whatever their bytes; where --compare says the difference).
	if root.Chosen != "" {
		fmt.Printf("  found     : by looking (%s)\n", root.Chosen)
	}

	if entries, _, err := store.ParseJournalFile(journalPath(root)); err == nil {
		fmt.Printf("  journal   : %d entries not yet settled into the brain\n", entries)
	}

	if meaning, err := finder.ReadMeaning(db); err == nil {
		fmt.Printf("  meaning   : %s (%d facts, %d lessons, %d messages)\n",
			meaning.Print(), len(meaning.Facts), len(meaning.Lessons), len(meaning.Messages))
	}

	total, err := db.CountFacts()
	if err != nil {
		return err
	}

	byCat, err := db.FactsByCategory()
	if err != nil {
		return err
	}

	fmt.Printf("\n  facts     : %d\n", total)

	for k, n := range byCat {
		fmt.Printf("    %-14s %d\n", k, n)
	}

	m, err := db.BuildMap()
	if err != nil {
		return err
	}

	fmt.Printf("\n  map       : %d nodes, %d links\n", len(m.Nodes), len(m.Links))

	// The strongest link is a cheap check that the similarity maths is doing
	// anything at all: a database with facts in it and a correct cosine must
	// produce a strongest pair, and a score that is neither 0 nor 1.
	var best store.MapLink
	for _, l := range m.Links {
		if l.Strength > best.Strength {
			best = l
		}
	}

	if best.Strength > 0 {
		fmt.Printf("  strongest : %d <-> %d at %.3f\n", best.Source, best.Target, best.Strength)
	}

	fmt.Println()

	return nil
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "", "address to listen on (loopback only)")
	deskLink := fs.Bool("desk-link", false,
		"print the one-time link that lets a browser answer cards (printed anyway when this is a terminal)")
	fs.Parse(args)

	askForRecovery = func(root paths.Root) (vault.Unlocked, error) { return recoveryWindow(root, true) }

	db, root, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	cfg, err := config.Load(root.Path)
	if err != nil {
		return err
	}

	if *addr != "" {
		cfg.Addr = *addr
	}

	/*
	 * One brain, one copy — whichever way it was started.
	 *
	 * The window has claimed this since it existed; serving did not, so two
	 * `serve` processes on different ports opened the same data root: two sets
	 * of tasks, two learning workers, two of everything writing one database.
	 * There is no window to bring to the front here, so this says where the
	 * other one is and stops.
	 */
	lock, err := server.Claim(root.Path)
	if err != nil {
		if !errors.Is(err, server.ErrAlreadyRunning) {
			return err
		}

		where := "but it did not say where"

		if addr := server.AnsweringOn(root.Path); addr != "" {
			where = "but it is not answering on " + addr

			if server.InUse(addr) {
				where = "and answering on http://" + addr
			}
		}

		return fmt.Errorf("%s is already running on this brain (%s) %s.\n"+
			"  Stop it first, or serve another brain with PN_SCRIPTS_ASSISTANT_DATA_ROOT=<folder>",
			cfg.Name, root.Path, where)
	}

	defer lock.Release()

	// So a second copy can say where this one is, rather than guess.
	lock.Answering(cfg.Addr)

	logger, logFile := logs.Open(slog.LevelInfo)
	if logFile != "" {
		logger.Info("writing what happens to a file as well", "log", logFile)
	}

	// Ctrl-C and a service stop both arrive as signals; either should close the
	// listener and let in-flight replies and learning finish rather than
	// cutting them off.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	preflight.AskOllamaAt(cfg.OllamaURL)
	keepOllama(ctx, cfg.OllamaURL, logger)

	/*
	 * Close off anything the last run was in the middle of.
	 *
	 * A reply is written when a turn finishes, and a turn that was killed
	 * never did — leaving the question in the transcript with nothing after
	 * it, which reads as having been asked and ignored. Nothing running could
	 * have fixed it, because nothing was running; this is the first moment
	 * anything can.
	 */
	cutShort, err := db.FinishAbandonedTurns()
	if err != nil {
		logger.Warn("could not close off unfinished conversations", "error", err)
	} else if cutShort > 0 {
		logger.Info("closed conversations that were cut short", "count", cutShort)
	}

	/*
	 * A task that was running when this closed is parked, not resumed.
	 *
	 * Deliberately not picked up automatically. Something that was halfway
	 * through changing files should not carry on the moment somebody opens
	 * their assistant, before they have seen that it exists — and a task
	 * interrupted by a shutdown is exactly as likely to have been interrupted
	 * because it was going wrong. It says so in its own view, with a button.
	 */
	if err := db.InterruptRunningImports(); err != nil {
		logger.Warn("could not close off imports that were cut short", "error", err)
	}

	/*
	 * How the last session ended: closed, or cut off by a power cut or a
	 * crash. A task it was running is parked either way; the reason says
	 * which, and the System page says when it was last seen working.
	 */
	lastStop, endSession := beginSession(root.Path, logger)
	defer endSession()

	interrupted, err := db.InterruptWorkingTasks(parkedBecause(lastStop))
	if err != nil {
		logger.Warn("could not park tasks left running", "error", err)
	} else if interrupted > 0 {
		logger.Info("parked tasks that were left running", "count", interrupted)
	}

	/*
	 * And the record of what happened is kept to a size.
	 *
	 * It exists so a client that was away can be told what it missed, which
	 * is a question about the last while rather than about last year. Trimmed
	 * on the way up rather than on a timer: it is the moment nothing is
	 * reading it, and a machine that is never restarted is not this one.
	 */
	if dropped, err := db.TrimHappenings(store.KeepHappenings); err != nil {
		logger.Warn("could not trim the record of what happened", "error", err)
	} else if dropped > 0 {
		logger.Info("trimmed the record of what happened", "dropped", dropped)
	}

	b := brain.New(db, cfg, root.Path, root.DatabasePath(), logger)
	b.LastStop = lastStop

	// A sign-in page of an integration elsewhere opens in the person's own
	// browser, after their yes on its card.
	if b.Integrations != nil {
		b.Integrations.Open = window.OpenInBrowser
	}

	// Read in, looked at and phrased before anybody asks, once the terms are
	// accepted. Only here, where the program actually runs, and not in the
	// one-off commands that also open a brain.
	b.WhenAgreed(readyBeforeAsked(b))
	srv := server.New(b, logger)
	sealAnswers(srv, logger)

	// The rest of a download that was pressed for and cut short.
	b.WhenAgreed(srv.GoOnDownloading)

	// Served without a window, an update still has to get this copy out of
	// the installer's way: it stops serving, as on Ctrl+C.
	srv.OnQuit(stop)

	// The same two things the windowed start records: what the last run left
	// unfinished, and whether the drive has been carried here from another
	// machine, where it sat at a different path.
	b.NoteCutShort(cutShort)
	// And a ghost of it left where it was, by a run that saved while it was
	// being moved, folded in (review 7.1).
	b.FoldInWhereItWas(root.MovedFrom)
	b.NoteJourney(root.MovedFrom)

	keepFinding(b, db, root, logger, stop)

	b.Start(ctx)
	defer b.Stop()

	/*
	 * And the icon in the menu, if it has come to point at nothing.
	 *
	 * The program can be moved — a folder renamed, a drive remounted somewhere
	 * else, a new build put in a different place — and the entry written when
	 * it was installed still names where it used to be. It stays in the menu
	 * looking exactly as it should, and does nothing when pressed.
	 */
	if fixed, err := desktop.RepairIfStale(cfg.Name); err != nil {
		logger.Warn("the menu entry points somewhere else and could not be rewritten", "error", err)
	} else if fixed {
		logger.Info("the menu entry pointed at an older location and was rewritten")
	}

	listeners, err := listenAs(cfg, root.Path, logger)
	if err != nil {
		return err
	}

	ln := listeners[0]

	facts, _ := db.CountFacts()

	fmt.Printf("\n  %s\n", cfg.Name)
	printBanner(facts, b)
	// https when it is answering on the network, because it is: saying http
	// would be telling somebody to type an address that does not work.
	fmt.Printf("  %s\n\n", whereToOpen(cfg, ln))

	if *deskLink || saidToAPerson(os.Stdout) {
		sayDeskLink(os.Stdout, srv.DeskLink("http://"+ln.Addr().String()))
	}

	return srv.Serve(ctx, listeners...)
}

// runRewritePaths repairs memories that record a path which no longer exists.
//
// Every fact this brain learned was recorded while it ran inside a container,
// where the owner's disk appeared under /mnt/scan. Outside the container those
// paths point nowhere, so the knowledge was accurate and unusable at once.
//
// Rewriting the text is only half the job: the vector beside it was computed
// from the old wording, and leaving the two out of step degrades recall in a
// way nothing would ever surface. So anything changed here is embedded again.
func runRewritePaths(args []string) error {
	fs := flag.NewFlagSet("rewrite-paths", flag.ExitOnError)
	dry := fs.Bool("dry-run", false, "show what would change without writing")
	var rules multiFlag
	fs.Var(&rules, "map", "a substitution, from=to (repeatable)")
	fs.Parse(args)

	if len(rules) == 0 {
		return errors.New("give at least one -map from=to")
	}

	var parsed []store.PathRewrite

	for _, r := range rules {
		from, to, found := strings.Cut(r, "=")
		if !found || from == "" {
			return fmt.Errorf("%q is not from=to", r)
		}

		parsed = append(parsed, store.PathRewrite{From: from, To: to})
	}

	db, root, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	if *dry {
		return previewRewrite(db, parsed)
	}

	// Before anything is rewritten: the text is changed only together with
	// its vector, and the vector is a model's work.
	if err := agreedFirst(root.Path); err != nil {
		return err
	}

	changed, err := db.RewritePaths(parsed)
	if err != nil {
		return err
	}

	fmt.Printf("  rewrote %d rows\n", len(changed))

	if len(changed) == 0 {
		return nil
	}

	cfg, err := config.Load(root.Path)
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	b := brain.New(db, cfg, root.Path, root.DatabasePath(), logger)

	embedder, err := b.Router.Embedder()
	if err != nil {
		return fmt.Errorf("rows were rewritten but cannot be re-embedded: %w", err)
	}

	ctx := context.Background()
	done, failed := 0, 0

	for _, r := range changed {
		vec, err := embedder.Embed(ctx, r.New)
		if err != nil {
			failed++
			fmt.Printf("  ! %s %d could not be re-embedded: %v\n", r.Table, r.ID, err)

			continue
		}

		if err := db.SetEmbedding(r.Table, r.ID, vec); err != nil {
			failed++
			fmt.Printf("  ! %s %d: %v\n", r.Table, r.ID, err)

			continue
		}

		done++

		if done%20 == 0 {
			fmt.Printf("  re-embedded %d/%d\n", done, len(changed))
		}
	}

	fmt.Printf("  re-embedded %d of %d", done, len(changed))

	if failed > 0 {
		fmt.Printf(" (%d failed: their text is new but their vector is stale)", failed)
	}

	fmt.Println()

	return nil
}

func previewRewrite(db *store.DB, rules []store.PathRewrite) error {
	facts, err := db.RecentFacts(500)
	if err != nil {
		return err
	}

	n := 0

	for _, f := range facts {
		after := f.Content

		for _, r := range rules {
			after = strings.ReplaceAll(after, r.From, r.To)
		}

		if after == f.Content {
			continue
		}

		n++

		if n <= 3 {
			fmt.Printf("  %d:\n    - %s\n    + %s\n", f.ID, trim(f.Content, 110), trim(after, 110))
		}
	}

	fmt.Printf("\n  %d of %d facts would change (nothing written)\n", n, len(facts))

	return nil
}

func trim(s string, n int) string {
	r := []rune(s)

	if len(r) <= n {
		return s
	}

	return string(r[:n]) + "…"
}

// multiFlag collects a repeatable flag.
type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ", ") }

func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)

	return nil
}

func runPromote(args []string) error {
	fs := flag.NewFlagSet("promote", flag.ExitOnError)
	limit := fs.Int("limit", 100, "how many lessons to consider")
	fs.Parse(args)

	db, root, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	cfg, err := config.Load(root.Path)
	if err != nil {
		return err
	}

	if err := agreedFirst(root.Path); err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	b := brain.New(db, cfg, root.Path, root.DatabasePath(), logger)

	counts, err := db.CountLessonsByStatus()
	if err != nil {
		return err
	}

	fmt.Printf("\n  lessons: %v\n\n", counts)

	promoted, duplicates, err := b.Learner.PromoteValidated(context.Background(), *limit)
	if err != nil {
		return err
	}

	fmt.Printf("  promoted   %d\n", promoted)
	fmt.Printf("  duplicates %d  (already known, rejected)\n\n", duplicates)

	return nil
}

// runApp is the whole program for someone who just wants their assistant: the
// brain starts, and a window opens onto it.
//
// Both live in this one process, so there is no launcher script, no backend to
// wait for and no window polling for something that may never answer — and none
// of the ways those could half-start.
func runApp(args []string) error {
	fs := flag.NewFlagSet("app", flag.ExitOnError)
	addr := fs.String("addr", "", "address to listen on (loopback only)")
	skipSetup := fs.Bool("skip-setup", false, "start even if the machine is missing something")
	deskLink := fs.Bool("desk-link", false,
		"where there is no window: print the one-time link that lets a browser answer cards")
	fs.Parse(args)

	askForRecovery = func(root paths.Root) (vault.Unlocked, error) { return recoveryWindow(root, false) }

	db, root, err := openDB()
	if err != nil {
		return err
	}

	// The one open at the end: a folder chosen in setup opens it again there.
	defer func() {
		if db != nil {
			db.Close()
		}
	}()

	cfg, err := config.Load(root.Path)
	if err != nil {
		return err
	}

	if *addr != "" {
		cfg.Addr = *addr
	}

	/*
	 * One at a time.
	 *
	 * Two copies on one data root are two processes writing the same database,
	 * two learning workers, and two microphone loops both recording the room
	 * and both answering it. Somebody clicking the icon a second time wants the
	 * window they already have, so that is what they get.
	 */
	lock, err := server.Claim(root.Path)
	if err != nil {
		if !errors.Is(err, server.ErrAlreadyRunning) {
			return err
		}

		if server.Raise(cfg.Addr) {
			fmt.Fprintf(os.Stderr, "\n  %s is already running, so it was brought to the front.\n\n",
				cfg.Name)

			return nil
		}

		/*
		 * Holding the root and not answering: almost always a copy on its way
		 * out, which still holds it while the learning worker stops, the
		 * database closes and the microphone is let go. Waiting a few seconds
		 * costs nothing and covers a restart, or somebody closing the window
		 * and pressing the icon again straight away.
		 */
		if lock, err = server.ClaimWaiting(root.Path, 8*time.Second); err != nil {
			return fmt.Errorf(
				"%s is already running on this data root but is not answering on %s. "+
					"Close it and try again", cfg.Name, cfg.Addr)
		}
	}

	// The one held at the end, as with the database. A nil one releases nothing.
	defer func() { lock.Release() }()

	lock.Answering(cfg.Addr)

	logger, logFile := logs.Open(slog.LevelInfo)
	if logFile != "" {
		logger.Info("writing what happens to a file as well", "log", logFile)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	/*
	 * A signal has to close the window, not just cancel everything behind it.
	 *
	 * The main loop owns the process: gtk_main() does not return because a
	 * context was cancelled, so without this the program stops serving and goes
	 * on existing. It then still holds the lock on its data root, which stops
	 * the next copy from starting — so "close it and open it again" becomes
	 * impossible, which is the one thing it must never be. Seen once at eleven
	 * minutes after a signal, asleep in a graphics wait.
	 */
	go func() {
		<-ctx.Done()
		window.Close()
	}()

	// A machine with no model cannot answer anything, and the brain cannot
	// serve its own setup page while it is the thing that is missing. So setup
	// runs first, in its own window, and only hands over once the machine can
	// actually run an assistant.
	/*
	 * Setup runs when something is missing, and on a brand new brain.
	 *
	 * It used to run only when something essential was absent, so somebody who
	 * already had Ollama and a model — or who had just reset a working machine
	 * — was dropped straight at "what shall I call you" with every other
	 * decision already made for them. Where the brain is kept, which model it
	 * thinks with, what it asks permission for: all chosen silently, by this
	 * program, on their behalf.
	 *
	 * Those are the decisions setup exists to put in front of a person, and
	 * the first run is the one moment they are all still open. A machine that
	 * happens to have the pieces already is not a machine whose owner has
	 * agreed to anything.
	 */
	/*
	 * Anything an interrupted install left half-written, cleared first.
	 *
	 * Closing the window during a download is the ordinary way these end —
	 * somebody changes their mind, or the machine is needed for something else
	 * — and it used to leave a truncated file wearing the real name, which
	 * every check in this program then agreed was installed. Cleaned up before
	 * the requirements are read, so what setup is told is the truth.
	 */
	if removed, freed := preflight.ClearHalfFinished(); removed > 0 {
		logger.Info("cleared downloads that were interrupted",
			"files", removed, "megabytes", freed/(1<<20))
	}

	// Its own Ollama first, where nothing else starts it: what follows asks
	// whether a model is here.
	keepOllama(ctx, cfg.OllamaURL, logger)

	// Setup asks for the model this brain remembers with, by name: the
	// one its settings name (for a brain from before 1.6, the model of then).
	preflight.RememberWith(cfg.EmbedModel)
	preflight.AskOllamaAt(cfg.OllamaURL)
	holdLooksUntilAgreed(root.Path)

	if !*skipSetup && opensSetup(cfg) {
		finished, later, chosen, err := runFirstRunSetup(ctx, config.Path(root.Path), cfg.Name, false)
		if err != nil {
			return err
		}

		// "If you do not accept, close the window": closed, so it ends.
		if notAccepted(finished, root.Path) {
			return nil
		}

		// Where setup was told to keep it, before anything is read from it
		// again. Setup closed and not finished chose nothing.
		if finished {
			if db, root, lock, err = openWhereChosen(db, root, lock, chosen); err != nil {
				return err
			}

			holdLooksUntilAgreed(root.Path)
		}

		// Settings may have changed during setup — an API key, a model.
		if cfg, err = config.Load(root.Path); err != nil {
			return err
		}

		if *addr != "" {
			cfg.Addr = *addr
		}

		lock.Answering(cfg.Addr)
		preflight.RememberWith(cfg.EmbedModel)
		preflight.AskOllamaAt(cfg.OllamaURL)

		/*
		 * Written down only when somebody actually reached the end.
		 *
		 * Marked on the way past, at first, which meant closing the window
		 * counted as finishing: shut it to go and read something, and setup
		 * never offered itself again — the drive, the model and the privacy
		 * rules all silently settled by their defaults. Closing a wizard is
		 * how people leave a wizard they have not finished, so it is the one
		 * case that must not be read as agreement.
		 *
		 * Once it is set, setup runs when it is asked for — the button under
		 * System, or "pn-scripts-assistant setup" — and on its own only when something
		 * essential has gone missing, which is a repair rather than a setup
		 * and is worth interrupting somebody for.
		 */
		if finished && !cfg.SetupDone {
			cfg.SetupDone = true

			if err := setupIsDone(root.Path); err != nil {
				logger.Warn("could not record that setup is finished", "error", err)
			}
		}

		/*
		 * Without the essentials there is no program, so it says so and stops.
		 *
		 * It used to carry on: setup closed with Ollama or a model still
		 * missing, the console opened, and every question came back as an
		 * error from a layer four deep that named a port. An assistant that
		 * cannot think is not a degraded assistant, it is a window — and
		 * opening it anyway spends somebody's evening looking for a fault in
		 * the wrong place.
		 *
		 * Named rather than counted, and with the way back in the same breath.
		 * "Requirements not met" is a sentence that helps nobody.
		 *
		 * Unless the person chose exactly that: "Continue without downloading"
		 * opens the program, whose window says there is no model and keeps the
		 * same button (localmodel.js).
		 */
		/*
		 * Judged against how it was told to think.
		 *
		 * Ollama and a local model are not missing from somebody who chose a
		 * paid service — they are irrelevant to them. Checking regardless
		 * refused to start the program for anybody who took the first choice
		 * the wizard offers, which is as complete a dead end as this has.
		 */
		afterSetup, _ := config.Load(root.Path)

		if still := preflight.BlockingFor(preflight.Check(),
			afterSetup.HasPaidProvider()); len(still) > 0 && !later {
			names := make([]string, 0, len(still))

			for _, req := range still {
				names = append(names, req.Requirement.Name)
			}

			return fmt.Errorf(
				"%s cannot run without %s.\n  Open setup again to install "+
					"%s: run \"%s setup\", or start the program and it will "+
					"offer setup for as long as anything essential is missing",
				config.Product, strings.Join(names, " and "),
				map[bool]string{true: "it", false: "them"}[len(names) == 1],
				filepath.Base(os.Args[0]))
		}
	}

	/*
	 * Close off anything the last run was in the middle of.
	 *
	 * A reply is written when a turn finishes, and a turn that was killed
	 * never did — leaving the question in the transcript with nothing after
	 * it, which reads as having been asked and ignored. Nothing running could
	 * have fixed it, because nothing was running; this is the first moment
	 * anything can.
	 */
	cutShort, err := db.FinishAbandonedTurns()
	if err != nil {
		logger.Warn("could not close off unfinished conversations", "error", err)
	} else if cutShort > 0 {
		logger.Info("closed conversations that were cut short", "count", cutShort)
	}

	/*
	 * A task that was running when this closed is parked, not resumed.
	 *
	 * Deliberately not picked up automatically. Something that was halfway
	 * through changing files should not carry on the moment somebody opens
	 * their assistant, before they have seen that it exists — and a task
	 * interrupted by a shutdown is exactly as likely to have been interrupted
	 * because it was going wrong. It says so in its own view, with a button.
	 */
	if err := db.InterruptRunningImports(); err != nil {
		logger.Warn("could not close off imports that were cut short", "error", err)
	}

	// How the last session ended (see runServe). Only when this copy holds
	// the data root: another copy's session is not this one's to judge.
	var lastStop machinecare.LastStop

	if lock != nil {
		var endSession func()

		lastStop, endSession = beginSession(root.Path, logger)
		defer endSession()
	}

	interrupted, err := db.InterruptWorkingTasks(parkedBecause(lastStop))
	if err != nil {
		logger.Warn("could not park tasks left running", "error", err)
	} else if interrupted > 0 {
		logger.Info("parked tasks that were left running", "count", interrupted)
	}

	if dropped, err := db.TrimHappenings(store.KeepHappenings); err != nil {
		logger.Warn("could not trim the record of what happened", "error", err)
	} else if dropped > 0 {
		logger.Info("trimmed the record of what happened", "dropped", dropped)
	}

	b := brain.New(db, cfg, root.Path, root.DatabasePath(), logger)
	b.LastStop = lastStop

	// Read in, looked at and phrased before anybody asks, once the terms are
	// accepted. Only here, where the program actually runs, and not in the
	// one-off commands that also open a brain.
	b.WhenAgreed(readyBeforeAsked(b))

	// So the greeting can say the last run stopped in the middle of something,
	// which is the first thing worth knowing on opening it again.
	b.NoteCutShort(cutShort)

	// And whether the drive has been carried here from another machine, where
	// it sat at a different path — which quietly breaks every memory that
	// names a file.
	// And a ghost of it left where it was, by a run that saved while it was
	// being moved, folded in (review 7.1).
	b.FoldInWhereItWas(root.MovedFrom)
	b.NoteJourney(root.MovedFrom)

	// And what the last run validated is promoted, once the terms are
	// accepted.
	b.WhenAgreed(finishPromoting(b, logger))

	keepFinding(b, db, root, logger, func() { window.Close(); stop() })

	b.Start(ctx)
	defer b.Stop()

	listeners, err := listenAs(cfg, root.Path, logger)
	if err != nil {
		return err
	}

	ln := listeners[0]

	srv := server.New(b, logger)
	sealAnswers(srv, logger)

	// So a second copy can ask this one to show itself rather than opening
	// another window onto the same brain.
	srv.OnPresent(window.Present)

	// And so an update can close it: the Windows installer cannot replace a
	// program that is still running, and opens the new one when it is done.
	srv.OnQuit(func() {
		window.Close()
		stop()
	})

	// Which model answers, and the rest of a download that was pressed for
	// and cut short, once the terms are accepted.
	b.WhenAgreed(makeSureOfTheModels(b, cfg, logger))
	b.WhenAgreed(srv.GoOnDownloading)

	serveErr := make(chan error, 1)

	go func() { serveErr <- srv.Serve(ctx, listeners...) }()

	url := "http://" + ln.Addr().String()

	facts, _ := db.CountFacts()
	fmt.Printf("\n  %s\n", cfg.Name)
	printBanner(facts, b)
	fmt.Printf("  %s\n\n", url)

	if !window.Available() {
		// Without a window the brain is a reduced program, not a broken one:
		// it is serving, and any browser can reach it. Say so and keep running
		// rather than exiting on a missing build dependency.
		fmt.Fprintf(os.Stderr, "  %v\n\n", window.Open(url, cfg.Name, 1280, 860))

		if *deskLink || saidToAPerson(os.Stdout) {
			sayDeskLink(os.Stdout, srv.DeskLink(url))
		}

		return <-serveErr
	}

	// The window owns the main thread from here; closing it ends the program,
	// which is what closing an application's window should do. Its first
	// address is the one that gives it its key (server/desk.go): handed to
	// it here, inside the program, and to nothing else.
	if err := window.Open(srv.DeskLink(url), cfg.Name, 1280, 860); err != nil {
		return err
	}

	stop()

	return nil
}

// runIngest is how the brain learns about a machine.
//
// Read-only: it looks at somebody's entire working life, and the one guarantee
// worth making about that is that looking changes nothing.
func runIngest(args []string) error {
	fs := flag.NewFlagSet("ingest", flag.ExitOnError)
	docs := fs.Bool("documents", false, "scan for documents instead of projects")
	browser := fs.Bool("browser", false, "scan browser history for the sites you use")
	dry := fs.Bool("dry-run", false, "list what would be learned, without storing it")
	fs.Parse(args)

	if fs.NArg() == 0 && !*browser {
		return errors.New("give at least one directory to scan")
	}

	db, root, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	cfg, err := config.Load(root.Path)
	if err != nil {
		return err
	}

	if err := agreedFirst(root.Path); err != nil {
		return err
	}

	var observations learning.Observations

	if *browser {
		home, err := account.Home()
		if err != nil {
			return err
		}

		sites, err := learning.ScanBrowsers(home)
		if err != nil {
			return err
		}

		fmt.Printf("  browser history: %d sites you use regularly\n", len(sites))
		fmt.Printf("  (domains and visit counts only; no URLs are read or stored)\n")

		observations = append(observations, learning.FromSites(sites, cfg.Owner)...)
	}

	for _, dir := range fs.Args() {
		if *docs {
			found, err := learning.ScanDocuments(dir)
			if err != nil {
				return err
			}

			fmt.Printf("  %s: %d documents\n", dir, len(found))
			observations = append(observations, learning.FromDocuments(found, cfg.Owner)...)

			continue
		}

		found, err := learning.ScanProjects(dir)
		if err != nil {
			return err
		}

		fmt.Printf("  %s: %d projects\n", dir, len(found))
		observations = append(observations, learning.FromProjects(found, cfg.Owner)...)
	}

	if *dry {
		fmt.Printf("\n  %d observations (nothing stored)\n\n", len(observations))

		for i, o := range observations {
			if i >= 10 {
				fmt.Printf("  … and %d more\n", len(observations)-10)

				break
			}

			fmt.Printf("  - %s\n", firstLine(o.Content))
		}

		fmt.Println()

		return nil
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	b := brain.New(db, cfg, root.Path, root.DatabasePath(), logger)

	fmt.Printf("\n  embedding %d observations…\n", len(observations))

	rep, err := b.Learner.Ingest(context.Background(), observations, func(r learning.IngestReport) {
		if r.Promoted%25 == 0 {
			fmt.Printf("    %d learned, %d already known\n", r.Promoted, r.Duplicates)
		}
	})
	if err != nil {
		return err
	}

	fmt.Printf("\n  seen       %d\n", rep.Seen)
	fmt.Printf("  learned    %d\n", rep.Promoted)
	fmt.Printf("  known      %d  (duplicates, not stored twice)\n", rep.Duplicates)

	if rep.Waiting > 0 {
		fmt.Printf("  waiting    %d  (needs your judgement in the app)\n", rep.Waiting)
	}

	fmt.Printf("  vanished   %d  (path no longer exists)\n", rep.Rejected)

	if rep.Failed > 0 {
		fmt.Printf("  failed     %d\n", rep.Failed)
	}

	fmt.Println()

	return nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}

	return trim(s, 110)
}

// runTidy clears self-description out of the review queue.
//
// Extraction now refuses to record the assistant describing itself, but lessons
// captured before that guard existed are still sitting there — six of the
// twelve in this brain. Rejecting them by hand is busywork a person should not
// have to do, and leaving them buries the ones that genuinely need judgement.
//
// It shows what it would do before doing it, because this deletes nothing a
// person asked for and everything it touches was somebody's data.
func runTidy(args []string) error {
	fs := flag.NewFlagSet("tidy", flag.ExitOnError)
	apply := fs.Bool("apply", false, "actually reject them (otherwise only lists)")
	fs.Parse(args)

	db, root, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	cfg, err := config.Load(root.Path)
	if err != nil {
		return err
	}

	lessons, err := db.LessonsByStatus(learning.StatusProposed, 500)
	if err != nil {
		return err
	}

	var doomed, kept []store.Lesson
	reason := map[int64]string{}

	for _, l := range lessons {
		switch {
		case learning.IsAboutTheAssistant(l.Content, cfg.Name, cfg.Owner):
			reason[l.ID] = "describes the assistant"
			doomed = append(doomed, l)
		case learning.IsNotAFact(l.Content):
			// A bare path or filename: the model handing back the answer it
			// just gave rather than learning anything.
			reason[l.ID] = "not a fact, just a fragment"
			doomed = append(doomed, l)
		default:
			kept = append(kept, l)
		}
	}

	fmt.Printf("\n  %d waiting for review\n\n", len(lessons))

	if len(doomed) > 0 {
		fmt.Println("  not worth remembering:")

		for _, l := range doomed {
			fmt.Printf("    %4d  %-70s  (%s)\n",
				l.ID, trim(oneLine(l.Content), 70), reason[l.ID])
		}

		fmt.Println()
	}

	if len(kept) > 0 {
		fmt.Println("  genuinely needs your judgement:")

		for _, l := range kept {
			fmt.Printf("    %4d  %s\n", l.ID, trim(oneLine(l.Content), 96))
		}

		fmt.Println()
	}

	if !*apply {
		if len(doomed) > 0 {
			fmt.Printf("  nothing changed. Run with --apply to reject those %d.\n\n", len(doomed))
		}

		return nil
	}

	for _, l := range doomed {
		if err := db.SetLessonStatus(l.ID, learning.StatusRejected); err != nil {
			return err
		}
	}

	fmt.Printf("  rejected %d; %d left for you.\n\n", len(doomed), len(kept))

	return nil
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// opensSetup is whether a start opens setup by itself: on a new brain, and
// when something essential is missing that its person did not leave for later.
func opensSetup(cfg config.Config) bool {
	return !cfg.SetupDone || (!cfg.ModelLater && missingEssentials(cfg))
}

// missingEssentials reports whether anything the brain cannot work without is
// absent.
//
// Optional requirements — the WebKit headers, for instance — do not count. A
// brain without a native window still answers questions, and stopping to demand
// a build dependency from somebody who only wants to ask it something would be
// the program serving itself.
func missingEssentials(cfg config.Config) bool {
	// Against the chosen path, like every other place that asks. Without this
	// a machine set up with a paid service reopened setup on every launch,
	// for ever, over pieces it had been told were not wanted.
	return preflight.BlockingCountFor(preflight.Check(), cfg.HasPaidProvider()) > 0
}

// runFirstRunSetup shows the setup page and waits for it to finish.
//
// It carries its own tiny web server because of an ordering problem: the brain
// cannot serve a page explaining that Ollama is missing while Ollama being
// missing is what stops the brain from starting.
//
// beside: the assistant runs on this brain at the same time.
//
// chosen is the folder the brain is to be kept in, empty for where it is.
// Setup only records it and nothing is made there, so changing one's mind
// twice leaves nothing behind; the caller moves the brain (whereitlives.go).
func runFirstRunSetup(ctx context.Context, settingsPath, name string, beside bool) (finished, later bool, chosen string, err error) {
	setupRemembersWith(settingsPath)

	srv, err := setup.New(settingsPath)
	if err != nil {
		return false, false, "", fmt.Errorf("could not start setup: %w", err)
	}

	if beside {
		srv.Beside()
	}

	// A brain named for this run or kept beside a portable copy is found by
	// that alone, so it cannot be kept anywhere else.
	if r, err := paths.Find(); err == nil {
		if r.Borrowed {
			srv.StaysHere()
		}

		srv.AskOf(func(folder string) error { return canKeepIn(r, folder) })
	}

	done := make(chan struct{})
	go srv.Serve(func() { close(done) })

	/*
	 * Why setup is on the screen, which is not always the same reason.
	 *
	 * Opened deliberately to change a drive, it announced that the machine was
	 * missing something PN Scripts Assistant needs — which is alarming, wrong, and sends
	 * somebody looking for a fault that is not there.
	 */
	if blocking := preflight.Blocking(preflight.Check()); len(blocking) > 0 {
		names := make([]string, 0, len(blocking))
		for _, req := range blocking {
			names = append(names, req.Requirement.Name)
		}

		fmt.Printf("\n  Still needed: %s\n", strings.Join(names, ", "))
	} else {
		fmt.Printf("\n  Everything needed is already here.\n")
	}

	fmt.Printf("  Setup: %s\n\n", srv.URL())

	if !window.Available() {
		/*
		 * No native window, so the system's browser is asked instead.
		 *
		 * This is the macOS and Windows path, where printing an address and
		 * waiting means setup only happens for somebody who was watching a
		 * terminal. The address is still printed, because opening a browser
		 * can fail and a visible URL is the fallback that always works.
		 */
		if !window.OpenInBrowser(srv.URL()) {
			fmt.Fprintf(os.Stderr, "  Open this in a browser to continue:\n    %s\n\n",
				srv.URL())

			/*
			 * And said somewhere it can be seen.
			 *
			 * The Windows build is a GUI program with no console attached, so
			 * the line above goes nowhere. Failing to open the browser there
			 * would otherwise be a program that starts, shows nothing, and
			 * exits — indistinguishable from one that does not work.
			 */
			window.Alert(setup.NoBrowser(srv.URL()))
		}

		select {
		case <-done:
		case <-ctx.Done():
		}

		if !srv.Finished() && ctx.Err() != nil {
			srv.EndNow(2 * time.Second)

			return false, false, "", errNothingMore
		}

		return srv.Finished(), srv.Later(), srv.ChosenRoot(), stillMissing(srv)
	}

	/*
	 * Pressing Continue has to close the window, or nothing happens at all.
	 *
	 * window.Open sits in the GTK main loop until the window goes away, and
	 * the /done handler closed a channel that only the browser path was
	 * listening to. So the button set a flag, the window stayed exactly where
	 * it was, and setup looked frozen at the moment somebody had finished it —
	 * the last screen of the first thing they ever did with this program.
	 */
	go func() {
		<-done
		window.Close()
	}()

	if err := window.Open(srv.URL(), setup.WindowTitle(name), 900, 700); err != nil {
		return false, false, "", err
	}

	/*
	 * Closed rather than finished: put the machine back.
	 *
	 * Setup is the one screen that writes gigabytes to somebody's computer
	 * before they have decided to keep the program, and abandoning it used to
	 * leave every byte — an Ollama and its service, four gigabytes of model, a
	 * compiled recogniser, an entry in the applications menu — with nothing
	 * afterwards offering to remove any of it.
	 *
	 * Only what this run installed, and only what was not there before it
	 * started. See RollBack.
	 */
	if !srv.Finished() && !putBack(ctx, srv, os.Stderr) {
		return false, false, "", errNothingMore
	}

	return srv.Finished(), srv.Later(), srv.ChosenRoot(), stillMissing(srv)
}

/*
 * putBack is what a closed setup window means: its person changed their mind,
 * and what this run installed is taken away. Not when the program was told to
 * end by a signal, as a computer that is shutting down does: nobody decided
 * anything, so what arrived stays and what was pressed for goes on at the
 * next start.
 */
func putBack(ctx context.Context, srv *setup.Server, w io.Writer) bool {
	if ctx.Err() != nil {
		srv.EndNow(2 * time.Second)

		return false
	}

	srv.RollBack(w)

	return true
}

/*
 * stillMissing stops a half-set-up brain from starting as though it were ready.
 *
 * Closing the setup window is not the same as finishing setup, and treating it
 * as the same started a brain with nothing to think with — which presents as a
 * window that opens, accepts what you say, and answers nothing. The missing
 * piece is named here instead,
 * because "it does not work" is the least useful thing a program can tell you
 * about itself when it knows exactly what is wrong.
 *
 * Only blocking requirements count. Setup closed on a machine that is merely
 * missing something optional is a machine that is ready.
 */
func stillMissing(srv *setup.Server) error {
	if srv.Finished() {
		return nil
	}

	missing := preflight.Blocking(preflight.Check())
	if len(missing) == 0 {
		return nil
	}

	names := make([]string, 0, len(missing))
	for _, req := range missing {
		names = append(names, req.Requirement.Name)
	}

	return fmt.Errorf("setup was closed before it finished.\n"+
		"  Still needed: %s\n"+
		"  Run it again with: pn-scripts-assistant setup",
		strings.Join(names, ", "))
}

/*
 * runSetup opens setup on a machine that does not need it.
 *
 * The first-run path only appears when something is missing, which left no way
 * back in afterwards — so the drive, the model and the API key were all
 * decisions you could make exactly once, and only on a machine that happened
 * to be broken at the time.
 */
func runSetup(args []string) error {
	fs := flag.NewFlagSet("setup", flag.ExitOnError)
	fs.Parse(args)

	root, err := paths.FindOrCreate()
	if err != nil {
		return err
	}

	// So a key typed in it is sealed as it is written.
	unlockForSetup(root)

	cfg, err := config.Load(root.Path)
	if err != nil {
		return err
	}

	beside := assistantRuns(root.Path)

	holdLooksUntilAgreed(root.Path)

	// The assistant's own Ollama runs only while the assistant does.
	if !beside {
		preflight.KeepOllamaRunning(cfg.OllamaURL, io.Discard)
	}

	// Ctrl+C in the terminal ends it as it ends the assistant's own setup.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		window.Close()
	}()

	finished, _, chosen, err := runFirstRunSetup(ctx, config.Path(root.Path), cfg.Name, beside)
	if err != nil {
		return err
	}

	/*
	 * And then actually continue to PN Scripts Assistant, which is what the button says.
	 *
	 * This path is reached by "pn-scripts-assistant setup" and by the button in the running
	 * program's settings. Pressing Continue closed setup and stopped, so the
	 * button promised the assistant and delivered an empty screen.
	 *
	 * Started unconditionally when somebody pressed it: if a brain is already
	 * running — which it is when this was opened from its own settings — the
	 * one-at-a-time guard brings that window to the front instead of starting
	 * a second one, which is the right answer to "continue to PN Scripts Assistant" in
	 * both cases.
	 */
	if !finished {
		return nil
	}

	// Seen through is seen through, whichever way setup was opened: the
	// program that starts now would open it again. Beside a running assistant
	// the settings are that one's to write.
	if !beside {
		if err := setupIsDone(root.Path); err != nil {
			fmt.Fprintf(os.Stderr, "  could not record that setup is finished: %v\n", err)
		}

		moveWhereChosen(root, chosen)
	}

	// The assistant that starts now starts its own.
	preflight.StopOllama()

	self, err := os.Executable()
	if err != nil {
		return err
	}

	brain := exec.Command(self)
	if err := brain.Start(); err != nil {
		return fmt.Errorf("could not start PN Scripts Assistant: %w", err)
	}

	// Released rather than waited on: the assistant outlives the setup process
	// that opened it, and holding this one alive would leave a stray parent
	// around for the whole session.
	go func() { _ = brain.Wait() }()

	return nil
}

// holdLooksUntilAgreed keeps the looks for newer versions back until the
// terms are accepted in this brain.
func holdLooksUntilAgreed(root string) {
	preflight.HoldLooksWhile(func() bool { return !terms.Accepted(root) })
}

// notAccepted is whether setup was closed with the terms not accepted: the
// assistant would only ask for the same once more.
func notAccepted(finished bool, root string) bool { return !finished && !terms.Accepted(root) }

// setupIsDone records in the settings that setup was seen through, before the
// brain is built or, for the setup command, while no assistant runs.
func setupIsDone(root string) error {
	cfg, err := config.Load(root)
	if err != nil || cfg.SetupDone {
		return err
	}

	cfg.SetupDone = true

	return cfg.Save(root)
}

// assistantRuns is whether a copy holds this brain now. Asked by taking its
// lock for a moment.
func assistantRuns(root string) bool {
	lock, err := server.Claim(root)
	if err != nil {
		return errors.Is(err, server.ErrAlreadyRunning)
	}

	lock.Release()

	return false
}

/*
 * brainAway explains a brain that is somewhere else, and offers the two ways
 * out — without taking either on somebody's behalf.
 *
 * In the window when there is one, because "everything works from inside the
 * program" matters most in exactly this case: the person reading this has just
 * been told their assistant cannot find what it knows, and answering that with
 * a line of terminal output they may never see is the worst available moment
 * to fall back on a terminal.
 */
func brainAway(elsewhere *paths.AwayError) error {
	fmt.Fprint(os.Stderr, awayText(elsewhere.Path))

	if !window.Available() {
		return errNothingMore
	}

	srv, err := away.New(elsewhere.Path)
	if err != nil {
		return errNothingMore
	}

	showAway(srv, 640, 460)

	if srv.StartAgain() {
		paths.Forget()

		fmt.Fprint(os.Stderr, "  Starting again. Run PN Scripts Assistant once more.\n\n")
	}

	return errNothingMore
}

// awayText is what the terminal says when the knowledge is somewhere that is
// not there, ending with the command that stops waiting for it.
func awayText(path string) string {
	return fmt.Sprintf("\n  PN Scripts Assistant keeps everything it knows at:\n    %s\n\n", path) +
		"  That place is not available right now. If it is on a drive,\n" +
		"  plug the drive in and start PN Scripts Assistant again. Nothing is lost.\n\n" +
		"  If it is gone for good and you want to begin again:\n" +
		"    pn-scripts-assistant start-again\n\n"
}

// errNothingMore ends the program without printing a second explanation on top
// of the one that was just given.
var errNothingMore = errors.New("")

func runStartAgain(args []string) error {
	fs := flag.NewFlagSet("start-again", flag.ExitOnError)
	fs.Parse(args)

	away, ok := paths.LastKnown()
	if !ok {
		fmt.Print("\n  Nothing to forget: PN Scripts Assistant is not waiting on anywhere.\n\n")

		return nil
	}

	paths.Forget()

	fmt.Printf("\n  PN Scripts Assistant will no longer wait for %s.\n", away)
	fmt.Print("  The next start makes a new, empty brain. Anything at that\n")
	fmt.Print("  place is untouched, and plugging it back in still works:\n")
	fmt.Print("  it is found again by being there, not by being remembered.\n\n")

	return nil
}

/*
 * runCopies says where the copies are, and makes them on request.
 *
 * The panel in the app does this too, and that is the one people use. This is
 * for the moment somebody is at a terminal with the drive in their hand and
 * wants an answer without opening a window — and for scripting a copy before
 * unplugging.
 */
/*
 * runPlaces lists the drives and folders the brain looks after.
 *
 * The panel in the app does this too, and that is the one people use. This is
 * for the moment somebody is at a terminal with a drive in their hand, and for
 * scripting a read before unplugging it.
 */
func runPlaces(args []string) error {
	fs := flag.NewFlagSet("places", flag.ExitOnError)
	read := fs.String("read", "", "read some more from this place now, by name or path")
	fs.Parse(args)

	db, root, err := openDB()
	if err != nil {
		var elsewhere *paths.AwayError
		if errors.As(err, &elsewhere) {
			return brainAway(elsewhere)
		}

		var asked *paths.AskError
		if errors.As(err, &asked) {
			return brainAsk(asked)
		}

		return err
	}
	defer db.Close()

	cfg, err := config.Load(root.Path)
	if err != nil {
		return err
	}

	if strings.TrimSpace(*read) != "" {
		if err := agreedFirst(root.Path); err != nil {
			return err
		}
	}

	list, err := places.Status(root.Path)
	if err != nil {
		return err
	}

	if len(list) == 0 {
		fmt.Print("\n  Nowhere yet. It only knows what it has been shown.\n\n" +
			"  Add a drive or folder in the app, under Storage.\n\n")

		return nil
	}

	if want := strings.TrimSpace(*read); want != "" {
		if err := readSomeNow(db, cfg.Owner, root.Path, list, want); err != nil {
			return err
		}

		list, _ = places.Status(root.Path)
	}

	fmt.Println()

	for _, p := range list {
		fmt.Printf("  %s:  %s\n", p.Name, places.Short(p.Path))

		switch {
		case !p.Reachable:
			fmt.Printf("      %s, %d learned from it so far", p.Trouble, p.Learned)

		case p.Never() && p.Learned == 0:
			fmt.Print("      attached, nothing read yet")

		default:
			fmt.Printf("      attached, %d learned", p.Learned)
		}

		if p.Waiting > 0 {
			fmt.Printf(", %d still to read (about %d minutes)",
				p.Waiting, p.Waiting*places.SecondsEach/60)
		} else if p.Reachable && !p.Never() {
			fmt.Print(", all of it read")
		}

		fmt.Print("\n\n")
	}

	return nil
}

// readSomeNow takes one bite out of a named place, the same size the
// background pass takes — a whole drive is hours and belongs to the background.
func readSomeNow(db *store.DB, owner, root string, list []places.Place, want string) error {
	for _, p := range list {
		if !strings.EqualFold(p.Name, want) && p.Path != filepath.Clean(want) {
			continue
		}

		if !p.Reachable {
			return fmt.Errorf("%s is %s", p.Name, p.Trouble)
		}

		// The same brain the app builds, for the same learner. Quietly: this
		// is a command whose output is the report, not a log.
		quiet := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
		cfg, err := config.Load(root)
		if err != nil {
			return err
		}

		b := brain.New(db, cfg, root, filepath.Join(root, "brain.sqlite"), quiet)

		fmt.Printf("\n  reading %s…\n", p.Name)

		pass, err := places.Look(context.Background(), b.Learner, db, owner, p)

		places.Note(root, pass.Place)

		if err != nil {
			return err
		}

		fmt.Printf("\n  read %d from %s: %d new, %d already known\n",
			pass.Took, p.Name, pass.Learned, pass.Known)

		return nil
	}

	return fmt.Errorf("%q is not one of the places", want)
}

func runCopies(args []string) error {
	fs := flag.NewFlagSet("copies", flag.ExitOnError)
	now := fs.Bool("now", false, "refresh every copy that can be reached, then report")
	fs.Parse(args)

	db, root, err := openDB()
	if err != nil {
		var elsewhere *paths.AwayError
		if errors.As(err, &elsewhere) {
			return brainAway(elsewhere)
		}

		var asked *paths.AskError
		if errors.As(err, &asked) {
			return brainAsk(asked)
		}

		return err
	}
	defer db.Close()

	fmt.Printf("\n  the brain is at %s\n\n", root.Path)

	var held []copies.Copy

	if *now {
		held = copies.WriteAll(context.Background(), db, root.Path)
	} else if held, err = copies.Status(root.Path); err != nil {
		return err
	}

	if len(held) == 0 {
		fmt.Print("  No copies. Everything it knows is in one place.\n\n" +
			"  Add one in the app, under Storage, or on any drive or folder you like.\n\n")

		return nil
	}

	for _, c := range held {
		fmt.Printf("  %s\n", c.Path)

		switch {
		case c.Never():
			fmt.Print("      nothing copied here yet")

		default:
			fmt.Printf("      %d things, %s, copied %s",
				c.Facts, roughSize(c.Bytes), c.At.Local().Format("2 Jan 15:04"))
		}

		if c.Trouble != "" {
			fmt.Printf("  (%s)", c.Trouble)
		}

		fmt.Print("\n\n")
	}

	return nil
}

// roughSize is a byte count in the unit somebody would say it in. A new brain
// is tens of kilobytes, and printing that as "0MB" reads as a failed copy.
func roughSize(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1fGB", float64(bytes)/(1<<30))

	case bytes >= 1<<20:
		return fmt.Sprintf("%dMB", bytes>>20)
	}

	return fmt.Sprintf("%dKB", bytes>>10)
}

func runDrives(args []string) error {
	fs := flag.NewFlagSet("drives", flag.ExitOnError)
	fs.Parse(args)

	root, err := paths.FindOrCreate()
	if err != nil {
		return err
	}

	drives, err := storage.Drives(root.Path)
	if err != nil {
		return err
	}

	report := storage.Check(root.Path, root.DatabasePath())

	fmt.Printf("\n  the brain is on %s, %.0fGB free of %.0fGB (%s)\n\n",
		root.Path,
		float64(report.FreeBytes)/(1<<30), float64(report.TotalBytes)/(1<<30),
		report.Level)

	if report.Advice != "" {
		fmt.Printf("  %s\n\n", report.Advice)
	}

	fmt.Printf("  %-42s %8s %8s  %s\n", "MOUNTED AT", "SIZE", "FREE", "")

	for _, d := range drives {
		marks := []string{}

		if d.Current {
			marks = append(marks, "in use")
		}

		if d.Removable {
			marks = append(marks, "removable")
		}

		if !d.Writable {
			marks = append(marks, "not writable")
		}

		fmt.Printf("  %-42s %7.0fG %7.0fG  %s\n",
			trim(d.MountPoint, 42),
			float64(d.TotalBytes)/(1<<30),
			float64(d.FreeBytes)/(1<<30),
			strings.Join(marks, ", "))
	}

	fmt.Printf("\n  Move it with:  pn-scripts-assistant move <folder on another drive>\n\n")

	return nil
}

// runMove relocates the brain. It refuses to run while the brain is serving,
// because copying a SQLite file that something else is writing to produces a
// file that looks fine and is not.
func runMove(args []string) error {
	fs := flag.NewFlagSet("move", flag.ExitOnError)
	keep := fs.Bool("keep-source", false, "leave the original in place as a backup")
	fs.Parse(args)

	if fs.NArg() != 1 {
		return errors.New("give the folder to move the brain to")
	}

	root, err := paths.Find()
	if err != nil {
		return fmt.Errorf("no brain found to move: %w", err)
	}

	destination := fs.Arg(0)

	/*
	 * Held for the whole copy and check: the program cannot open the brain
	 * meanwhile (it would write into what is then removed), and a copy of
	 * it serving the brain now refuses the move. Let go just before the
	 * original is removed: the lock is a file in it, and on Windows a file
	 * held open is not removed (review 17.1). A source that cannot hold a
	 * lock (a write-protected card) is only copied, never removed.
	 */
	var held func() error

	lock, err := server.Claim(root.Path)

	switch {
	case err == nil:
		var once sync.Once

		held = func() (err error) {
			once.Do(func() { err = lock.Release() })

			return err
		}

		defer held()
	case errors.Is(err, server.ErrAlreadyRunning):
		return errors.New("the assistant is running on this brain; close it first, then move the brain")
	case !*keep:
		return fmt.Errorf("the brain cannot be held while it is moved, so it is not moved (with -keep-source it is only copied): %w", err)
	}

	fmt.Printf("\n  from  %s\n  to    %s\n\n", root.Path, destination)

	last := 0

	// Noted where it went (the note, the storage, how far it is written):
	// the next start opens it there.
	rep, err := paths.Move(root, destination, *keep, func(_ string, done, total int) {
		// Percentage rather than filenames: a brain is thousands of small files
		// and scrolling all of them tells nobody anything.
		if pct := done * 100 / total; pct >= last+10 {
			last = pct
			fmt.Printf("  %d%%  (%d of %d files)\n", pct, done, total)
		}
	}, held)
	if err != nil {
		return err
	}

	fmt.Printf("\n  moved %d files, %.1fGB, all %d verified\n",
		rep.Files, float64(rep.Bytes)/(1<<30), rep.Verified)

	if rep.SourceKept {
		fmt.Printf("  the original is still at %s\n", rep.From)
	}

	fmt.Printf("\n  The assistant opens it there on the next start.\n\n")

	return nil
}

// runMicTest listens for one turn and reports the numbers behind it.
//
// "It cannot hear me" is unanswerable without them: the room's noise floor,
// what therefore counted as speech, and how loud the loudest moment actually
// was. Three numbers separate a muted microphone from a quiet voice from a
// recogniser that heard fine and understood nothing.
func runMicTest(args []string) error {
	fs := flag.NewFlagSet("mic-test", flag.ExitOnError)
	device := fs.String("device", "", "input to listen through (default: the app's choice)")
	fs.Parse(args)

	// It records the room and has a model write down what was said.
	if err := agreedAnywhere(); err != nil {
		return err
	}

	ctx := context.Background()

	mics, err := speech.Microphones(ctx)
	if err != nil {
		return err
	}

	target := *device

	if target == "" {
		// Prefer something plainly named a microphone over the system default,
		// which is often a jack with nothing in it.
		for _, m := range mics {
			if strings.Contains(strings.ToLower(m.Name), "mic") {
				target = m.ID

				break
			}
		}
	}

	fmt.Println("\n  inputs:")

	for _, m := range mics {
		mark := "  "
		if m.ID == target {
			mark = "->"
		}

		fmt.Printf("   %s %s%s\n", mark, m.Name, map[bool]string{true: "  (system default)"}[m.Default])
	}

	f, err := os.CreateTemp("", "pn-scripts-assistant-mictest-*.wav")
	if err != nil {
		return err
	}

	path := f.Name()
	f.Close()

	defer os.Remove(path)

	fmt.Printf("\n  Speak now. It stops when you stop.\n\n")

	turn, err := speech.RecordTurn(ctx, target, path)
	if err != nil {
		return err
	}

	level, _ := speech.MeasureWAV(path)

	fmt.Printf("  room noise floor   %d\n", turn.NoiseFloor)
	fmt.Printf("  speech needed      %d\n", turn.Threshold)
	fmt.Printf("  loudest you got    %d\n", turn.PeakRMS)
	fmt.Printf("  peak of full scale %d%%\n\n", int(level.Ratio*100))

	if !turn.HeardSpeech {
		fmt.Println("  Nothing rose above the room. Either the input is not the one you")
		fmt.Println("  are speaking into, or its gain is too low.")

		return nil
	}

	text, err := speech.TranscribeFast(ctx, path)
	if err != nil {
		return err
	}

	if text == "" {
		fmt.Println("  Heard you, but made out no words. Try speaking more clearly.")

		return nil
	}

	fmt.Printf("  Heard: %q\n\n", text)

	return nil
}

// printBanner names the model that will answer, not the one configured.
//
// They differ whenever nobody has chosen one, which is the ordinary case. The
// banner said qwen2.5-coder while llama3.2 wrote every reply.
func printBanner(facts int, b *brain.Brain) {
	work, _, _ := b.Roles()

	fmt.Printf("  %d facts  ·  privacy: %s  ·  %s\n", facts, b.Mode(), work)
}

/*
 * runStartOver empties the review queue and lets those files be read again.
 *
 * The queue is meant to be a handful of judgements. The owner's held 9,199, and
 * grouped by the folder they came from the top ten were all somebody else's —
 * a game engine's package cache, a vendored PHP library, two client sites'
 * upload folders. The rules that let those in have been tightened; this is the
 * other half, because tightening them changes nothing about what is already
 * there.
 *
 * Deleting rather than rejecting, and that is the whole point of the command.
 * A rejected lesson still records that its file was seen, so a queue emptied
 * by rejection is a queue that never refills — including for the documents
 * that should be read again under the new rules. See DeleteLessonsByStatus.
 *
 * Everything is written out first. The rows are somebody's data even when they
 * are nine thousand lines of a Unity manual, and a command that deletes
 * without leaving a copy is one nobody should run twice.
 */
func runStartOver(args []string) error {
	fs := flag.NewFlagSet("start-over", flag.ExitOnError)
	apply := fs.Bool("apply", false, "actually do it (otherwise only reports)")
	facts := fs.Bool("facts", false,
		"also forget what was already remembered from folders now skipped")
	all := fs.Bool("all", false,
		"forget everything learned and read every folder again from nothing")
	fs.Parse(args)

	db, root, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	if *all {
		return learnFromNothing(db, root, *apply)
	}

	if *facts {
		return forgetSkippedFolders(db, root, *apply)
	}

	waiting, err := db.CountPendingLessons()
	if err != nil {
		return err
	}

	if waiting == 0 {
		fmt.Println("Nothing is waiting for review.")

		return nil
	}

	// By folder, because that is the reading that makes the number mean
	// something: 9,199 is a shrug, and 3,589 of them from one package cache is
	// a diagnosis.
	byFolder := map[string]int{}

	var after int64

	for {
		batch, err := db.LessonsAfter(learning.StatusProposed, after, 1000)
		if err != nil {
			return err
		}

		if len(batch) == 0 {
			break
		}

		for _, l := range batch {
			after = l.ID
			byFolder[folderOf(l.Source)]++
		}
	}

	type row struct {
		dir string
		n   int
	}

	rows := make([]row, 0, len(byFolder))

	for dir, n := range byFolder {
		rows = append(rows, row{dir, n})
	}

	sort.Slice(rows, func(i, j int) bool { return rows[i].n > rows[j].n })

	fmt.Printf("%d waiting, from %d folders. The largest:\n\n", waiting, len(rows))

	for i, r := range rows {
		if i >= 10 {
			fmt.Printf("  and %d more folders\n", len(rows)-i)

			break
		}

		fmt.Printf("  %6d  %s\n", r.n, r.dir)
	}

	if !*apply {
		fmt.Println("\nNothing has been changed. Run with --apply to empty the queue.")
		fmt.Println("Everything removed is written to a file first, and those files")
		fmt.Println("become readable again on the next pass, under the current rules.")

		return nil
	}

	kept, err := backupLessons(db, root)
	if err != nil {
		return fmt.Errorf("writing the backup, so nothing was deleted: %w", err)
	}

	fmt.Printf("\nWritten to %s\n", kept)

	gone, err := db.DeleteLessonsByStatus(learning.StatusProposed)
	if err != nil {
		return err
	}

	fmt.Printf("Removed %d. Those documents will be read again on the next pass.\n", gone)

	return nil
}

// folderOf is the directory a lesson's source refers to, for grouping.
func folderOf(source string) string {
	if source == "" {
		return "(no source)"
	}

	if i := strings.Index(source, ":"); i >= 0 {
		source = source[i+1:]
	}

	return filepath.Dir(source)
}

// backupLessons writes every proposed lesson to a file beside the database.
func backupLessons(db *store.DB, root paths.Root) (string, error) {
	name := filepath.Join(root.Path,
		"discarded-"+time.Now().Format("2006-01-02-150405")+".json")

	f, err := os.Create(name)
	if err != nil {
		return "", err
	}
	defer f.Close()

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")

	var after int64

	for {
		batch, err := db.LessonsAfter(learning.StatusProposed, after, 1000)
		if err != nil {
			return "", err
		}

		if len(batch) == 0 {
			break
		}

		for _, l := range batch {
			after = l.ID

			if err := enc.Encode(l); err != nil {
				return "", err
			}
		}
	}

	return name, f.Sync()
}

/*
 * forgetSkippedFolders removes memories of files the walk would now refuse.
 *
 * Tightening the rules stops new rubbish arriving and does nothing about what
 * is already remembered. The owner's brain held 1,220 facts, and 746 of them were
 * listings of files inside a Unity package cache, a vendored copy of
 * HTMLPurifier, and two client sites' upload folders — "Alex has a text
 * document called Attr.AllowedFrameTargets.txt at …". Three in five of
 * everything it knew, and every search had to wade through it.
 *
 * Judged by asking the scanner, not by a list of bad words written out again
 * here: a fact is removed when the folder its file sits in is one the walk
 * would not now enter. So this stays right as the skip list grows, and it can
 * never disagree with what the scanner is actually doing.
 *
 * Facts with no file in them are never touched. A sentence about somebody's
 * preferences is not about a folder and has nothing to do with any of this.
 */
func forgetSkippedFolders(db *store.DB, root paths.Root, apply bool) error {
	all, err := db.AllFacts()
	if err != nil {
		return err
	}

	var doomed []store.Fact

	for _, f := range all {
		path := learning.PathIn(f.Content)

		if path == "" || !learning.UnderASkippedFolder(path) {
			continue
		}

		doomed = append(doomed, f)
	}

	if len(doomed) == 0 {
		fmt.Printf("All %d memories are from folders it would still read.\n", len(all))

		return nil
	}

	fmt.Printf("%d of %d memories name a file in a folder that is now skipped.\n\n",
		len(doomed), len(all))

	for i, f := range doomed {
		if i >= 5 {
			fmt.Printf("  and %d more\n", len(doomed)-i)

			break
		}

		fmt.Printf("  %s\n", truncate(f.Content, 110))
	}

	if !apply {
		fmt.Println("\nNothing has been changed. Add --apply to forget them.")

		return nil
	}

	kept, err := backupFacts(doomed, root)
	if err != nil {
		return fmt.Errorf("writing the backup, so nothing was deleted: %w", err)
	}

	fmt.Printf("\nWritten to %s\n", kept)

	var gone int

	for _, f := range doomed {
		if err := db.DeleteFact(f.ID); err != nil {
			return fmt.Errorf("after forgetting %d of them: %w", gone, err)
		}

		gone++
	}

	fmt.Printf("Forgotten %d. %d memories left.\n", gone, len(all)-gone)

	return nil
}

// backupFacts writes what is about to be forgotten to a file beside the
// database, because it was somebody's data even when it was a build directory.
func backupFacts(facts []store.Fact, root paths.Root) (string, error) {
	name := filepath.Join(root.Path,
		"forgotten-"+time.Now().Format("2006-01-02-150405")+".json")

	f, err := os.Create(name)
	if err != nil {
		return "", err
	}
	defer f.Close()

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")

	for _, fact := range facts {
		if err := enc.Encode(fact); err != nil {
			return "", err
		}
	}

	return name, f.Sync()
}

// truncate shortens a line for a listing, by runes so it cannot split a letter.
func truncate(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))

	if len(r) <= n {
		return string(r)
	}

	return string(r[:n]) + "…"
}

/*
 * learnFromNothing empties the knowledge and starts the reading again.
 *
 * The strongest of the three, and the only one that throws away things that
 * were right. It exists because the rules for what is worth reading changed
 * enough that what is stored was produced by rules nobody would choose now:
 * two in three of the owner's memories were listings of a package cache, and the
 * documents that should have been read instead are all marked as read.
 * Tidying that leaves a memory that is half one set of rules and half another.
 *
 * Three things go, and all three have to. The facts, which are what it knows.
 * The lessons, which are the record of every file it has been shown — keeping
 * those would give a brain that knows nothing and believes it has read
 * everything. And the counters beside each place, or the panel spends the next
 * week reporting a hundred things learned from a memory holding none of them.
 *
 * The conversations stay, and so do the places themselves. Somebody asking to
 * read their documents again has not asked to lose what they have said or to
 * put four folders back by hand.
 */
func learnFromNothing(db *store.DB, root paths.Root, apply bool) error {
	facts, err := db.CountFacts()
	if err != nil {
		return err
	}

	byKind, err := db.FactsByCategory()
	if err != nil {
		return err
	}

	waiting, err := db.CountPendingLessons()
	if err != nil {
		return err
	}

	fmt.Printf("This forgets everything learned and reads every folder again.\n\n")
	fmt.Printf("  %d memories", facts)

	if len(byKind) > 0 {
		kinds := make([]string, 0, len(byKind))

		for k, n := range byKind {
			kinds = append(kinds, fmt.Sprintf("%d %s", n, k))
		}

		sort.Strings(kinds)

		fmt.Printf("  (%s)", strings.Join(kinds, ", "))
	}

	fmt.Printf("\n  %d waiting for review\n", waiting)
	fmt.Printf("  every record of which files have been read\n")
	fmt.Printf("  the learned and waiting counts beside each place\n\n")
	fmt.Printf("Your conversations are not touched, and the places stay on the list.\n")

	if !apply {
		fmt.Println("\nNothing has been changed. Add --apply to do it.")

		return nil
	}

	kept, err := backupEverything(db, root)
	if err != nil {
		return fmt.Errorf("writing the backup, so nothing was deleted: %w", err)
	}

	fmt.Printf("\nWritten to %s\n", kept)

	goneFacts, goneLessons, err := db.ForgetEverythingLearned()
	if err != nil {
		return err
	}

	if err := places.StartReadingAgain(root.Path); err != nil {
		return fmt.Errorf("after emptying the memory, resetting the places: %w", err)
	}

	fmt.Printf("Forgotten %d memories and %d records of files read.\n", goneFacts, goneLessons)
	fmt.Println("It will start reading again a few minutes after the next launch.")

	return nil
}

// backupEverything writes the facts and the lessons out before they go.
func backupEverything(db *store.DB, root paths.Root) (string, error) {
	name := filepath.Join(root.Path,
		"everything-"+time.Now().Format("2006-01-02-150405")+".json")

	f, err := os.Create(name)
	if err != nil {
		return "", err
	}
	defer f.Close()

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")

	facts, err := db.AllFacts()
	if err != nil {
		return "", err
	}

	for _, fact := range facts {
		if err := enc.Encode(fact); err != nil {
			return "", err
		}
	}

	// Every status, not only the proposed ones: this is the record of what has
	// been read, and it is about to stop existing.
	for _, status := range []string{"proposed", "validated", "promoted", "rejected"} {
		var after int64

		for {
			batch, err := db.LessonsAfter(status, after, 1000)
			if err != nil {
				return "", err
			}

			if len(batch) == 0 {
				break
			}

			for _, l := range batch {
				after = l.ID

				if err := enc.Encode(l); err != nil {
					return "", err
				}
			}
		}
	}

	return name, f.Sync()
}

// runRender is the hidden subcommand that opens one page and prints what it
// says. See the case above, and internal/brain/browse.
func runRender(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: render <url> [seconds]")
	}

	seconds := int(browse.Patience.Seconds())

	if len(args) > 1 {
		if n, err := strconv.Atoi(args[1]); err == nil && n > 0 && n <= 300 {
			seconds = n
		}
	}

	return browse.RenderHere(args[0], seconds)
}

func runSnapshot(args []string) error {
	if len(args) < 3 {
		return fmt.Errorf("usage: snapshot <url> <seconds> <png>")
	}

	seconds := 3

	if n, err := strconv.Atoi(args[1]); err == nil && n > 0 && n <= 60 {
		seconds = n
	}

	return browse.SnapshotHere(args[0], seconds, args[2], 960, 720)
}

/*
 * listenAs opens the door as far as the settings say, and no further.
 *
 * The address is widened here rather than in the settings file, so that
 * somebody who turns reaching-from-the-network on does not also have to know
 * what to type in place of 127.0.0.1 — and so that turning it off puts it back
 * without them having to remember what it was.
 *
 * A certificate is made before anything binds. Sending a token in the clear
 * across a network is sending somebody else the key, and the listener refuses
 * to open without one anyway; making it here means the refusal never happens
 * for a reason the person could not have done anything about.
 */
/*
 * bindProblem says what to do about a port that is taken.
 *
 * "bind: address already in use" is accurate and useless: it does not say what
 * has the port, whether it is this program, or what to type instead. Almost
 * always it is either another copy — in which case the answer is to open it —
 * or something unrelated, in which case the answer is a different port.
 */
func bindProblem(cfg config.Config, err error) error {
	if !errors.Is(err, syscall.EADDRINUSE) {
		return err
	}

	if server.InUse(cfg.Addr) {
		return fmt.Errorf("something is already answering on %s. If it is %s, open http://%s; "+
			"otherwise start this one elsewhere with %s=127.0.0.1:<port>",
			cfg.Addr, cfg.Name, cfg.Addr, config.AddrEnv)
	}

	return fmt.Errorf("%s is taken by another program. Start this one elsewhere with "+
		"%s=127.0.0.1:<port>, or free that port", cfg.Addr, config.AddrEnv)
}

func listenAs(cfg config.Config, root string, logger *slog.Logger) ([]net.Listener, error) {
	/*
	 * Loopback first, and plain, always.
	 *
	 * A request that never leaves this computer cannot be read by anything, so
	 * there is nothing for TLS to protect — and the window has opened
	 * http://127.0.0.1 since the program was written. Wrapping this one too
	 * meant that opening the door to a phone made the assistant go blank at
	 * its owner's own desk, which is not a trade anybody would make on purpose.
	 */
	here, err := server.Listen(cfg.Addr)
	if err != nil {
		return nil, bindProblem(cfg, err)
	}

	if !cfg.OpenToNetwork() {
		return []net.Listener{here}, nil
	}

	_, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		here.Close()

		return nil, fmt.Errorf("address %q is not host:port: %w", cfg.Addr, err)
	}

	// Asked for at every greeting, so a certificate made again while the
	// program runs is the one shown (pair.Keeper).
	keeper := pair.Keep(root)

	certificate, err := keeper.Now()
	if err != nil {
		here.Close()

		return nil, fmt.Errorf("making a certificate for this machine: %w", err)
	}

	/*
	 * And the network on a port of its own, encrypted.
	 *
	 * One above the local one, so nothing has to be configured and the two
	 * cannot collide. A failure here is not fatal: being unable to answer a
	 * phone is worth saying and is not worth refusing to start over, because
	 * the thing somebody is sitting in front of still works.
	 */
	network := net.JoinHostPort("", pair.NetworkPort(port))

	out, err := server.ListenWith(network, true, keeper.Now)
	if err != nil {
		logger.Warn("could not answer on the network; this computer still can",
			"where", network, "error", err)

		return []net.Listener{here}, nil
	}

	logger.Info("answering on the network to paired devices only",
		"where", pair.Addresses(pair.NetworkPort(port)),
		"fingerprint", pair.Fingerprint(certificate))

	return []net.Listener{here, out}, nil
}

/*
 * saidToAPerson is whether what is printed there is read by somebody at a
 * terminal, rather than kept in a file or a service's log.
 *
 * The link for a browser works once and is worth as much as the window's
 * key until it is used. On a terminal it is seen by whoever started the
 * program; in a log it would wait there for any program that reads logs.
 */
func saidToAPerson(out *os.File) bool {
	info, err := out.Stat()

	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

/*
 * sealAnswers gives the server the key it seals its answers with for
 * "pn-scripts-assistant mcp" (package vouch), made on the first start and
 * kept in its user's settings folder on this computer.
 *
 * Not being able to keep one does not stop the program: its window and
 * everything in it work without. Other programs are then told that what
 * answered could not be shown to be the assistant, which is the truth.
 */
func sealAnswers(srv *server.Server, logger *slog.Logger) {
	place, err := vouch.Place()
	if err == nil {
		var key []byte

		if key, err = vouch.Keep(place); err == nil {
			srv.Vouch(key)

			return
		}
	}

	logger.Warn("the key that seals answers for other programs could not be kept; pn-scripts-assistant mcp will pass none of them on", "error", err)
}

// sayDeskLink prints the link a browser needs to answer cards.
func sayDeskLink(out io.Writer, link string) {
	fmt.Fprintf(out, "  Answers on cards and the switches for what other programs may ask are given\n"+
		"  in the assistant's own window. To give them from a browser on this computer,\n"+
		"  open this once (it stops working when used, and when this is closed):\n\n  %s\n\n", link)
}

// whereToOpen is the address to type, said correctly for how it is listening.
func whereToOpen(cfg config.Config, ln net.Listener) string {
	here := "http://" + ln.Addr().String()

	if !cfg.OpenToNetwork() {
		return here
	}

	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		return here
	}

	// This computer first, because that is where whoever is reading this is
	// sitting — then the address to type into a phone.
	if where := pair.Addresses(pair.NetworkPort(port)); len(where) > 0 {
		return here + "   ·   on your network: " + strings.Join(where, "  ")
	}

	return here
}

// beginSession starts this session's record on root and says how the last
// one ended; the function it returns marks this one closed properly.
func beginSession(root string, logger *slog.Logger) (machinecare.LastStop, func()) {
	last, err := machinecare.Begin(root, time.Now())
	if err != nil {
		logger.Warn("could not note the start of this session", "error", err)

		return last, func() {}
	}

	if last.Unclean {
		logger.Warn("the last session did not close properly", "started", last.Started, "last_seen", last.LastSeen)
	}

	return last, func() {
		if err := machinecare.End(root, time.Now()); err != nil {
			logger.Warn("could not note that this session closed", "error", err)
		}
	}
}

// parkedBecause is the reason a task left running is given when it is parked.
func parkedBecause(last machinecare.LastStop) string {
	if last.Unclean {
		return "PN Scripts Assistant stopped without being closed (a power cut or a crash) while this was running; it was last seen working at " +
			last.LastSeen.Local().Format("15:04 on 2 January")
	}

	return "PN Scripts Assistant was closed while this was running"
}

/*
 * setupRemembersWith tells setup which model this brain remembers with, as
 * its settings name it (for a brain from before 1.6 that names none, the
 * model of then). Setup asks for that one by name, in its own pages and
 * where the program asks whether anything essential is missing.
 */
func setupRemembersWith(settingsPath string) {
	cfg, err := config.LoadFrom(settingsPath)
	if err != nil {
		return
	}

	preflight.RememberWith(cfg.EmbedModel)
	preflight.AskOllamaAt(cfg.OllamaURL)
}
