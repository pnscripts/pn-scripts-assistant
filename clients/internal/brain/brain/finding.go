package brain

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/brain/paths"
	"pn-scripts-assistant/internal/brain/progress"

	"pn-scripts-assistant/internal/brain/capability"
	"pn-scripts-assistant/internal/brain/inroot"
	"pn-scripts-assistant/internal/brain/mcp"
	"pn-scripts-assistant/internal/brain/org"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/skills"
	"pn-scripts-assistant/internal/brain/team"
	"pn-scripts-assistant/internal/brain/undo"
	"pn-scripts-assistant/internal/brain/voiceprint"
	"pn-scripts-assistant/internal/business/seat"
)

/*
 * Finding: what the running program does about where its brain, its skills
 * and the note of where the brain is are (ASSISTANT-FIND-ANY-BRAIN-1214).
 *
 * While the person uses the program, nothing is looked into but one stat:
 * the daily look waits (the pause file), questions wait, and a brain that
 * moved is reopened between answers, never in one. What the person must
 * know is one line, said once, with a way to undo what was changed by
 * itself.
 */

// Finding is set by the program before Start; the zero value watches
// nothing (tests, one-off commands).
type Finding struct {
	// On starts the watch.
	On bool

	// ID is the open brain's id; Borrowed is a brain opened for this run
	// only (PN_SCRIPTS_ASSISTANT_DATA_ROOT, a portable copy), whose place
	// is never written down.
	ID       string
	Borrowed bool

	// Sweep runs the daily look in a process of its own; nil looks in
	// this one.
	Sweep func(ctx context.Context) error

	// Relaunch starts the program again on the brain the note now names,
	// and ends this one; nil only says so.
	Relaunch func() error
}

// Notice is one line the person is told about where things are.
type Notice struct {
	// "left" (a folder where the brain was holds what the program did
	// not write there, and is left as it is).
	// What: "moved" (the brain was found elsewhere and is reopened there),
	// "gone" (its folder is gone and it was not found), "note" (the note
	// of where the brain is was rewritten), "skills" (a skills folder
	// moved and is read from where it went), "journal" (what was said is
	// kept on this computer until the brain can be written).
	What string    `json:"what"`
	Was  string    `json:"was,omitempty"`
	Now  string    `json:"now,omitempty"`
	At   time.Time `json:"at"`

	// Undo is true when the change can be taken back (the note).
	Undo bool `json:"undo,omitempty"`
}

// answerCheck is how often a reopen waiting for the answer looks again.
var answerCheck = 2 * time.Second

type finding struct {
	mu       sync.Mutex
	notices  []Notice
	lastSaid atomic.Int64

	// notedGeneration is the generation last noted on this computer.
	notedGeneration atomic.Int64
	reopen          string
}

// Said is called when the person says something: the program is in use.
func (b *Brain) Said() { b.found.lastSaid.Store(time.Now().UnixNano()) }

// InUse reports whether the person is using the program: a question being
// answered,
// or something said in the last three minutes.
func (b *Brain) InUse() bool {
	if progress.InATurn() || progress.Answering() {
		return true
	}

	last := b.found.lastSaid.Load()

	return last != 0 && time.Since(time.Unix(0, last)) < 3*time.Minute
}

// Notices is what the person is told about where things are, newest last.
func (b *Brain) Notices() []Notice {
	b.found.mu.Lock()
	defer b.found.mu.Unlock()

	out := append([]Notice{}, b.found.notices...)

	if s := b.DB.Journaled(); s.NotWritten > 0 {
		out = append(out, Notice{What: "journal", At: time.Now()})
	}

	return out
}

// SeenNotices takes the lines away once the person has read them.
func (b *Brain) SeenNotices() {
	b.found.mu.Lock()
	b.found.notices = nil
	b.found.mu.Unlock()
}

// tell says one line, once for the same thing (the index remembers what
// was told, across starts).
func (b *Brain) tell(n Notice) {
	key := n.What + "\x00" + n.Was + "\x00" + n.Now

	told := false
	_ = finder.UpdateIndex(func(ix *finder.Index) { told = ix.WasTold(key) })

	if told {
		return
	}

	n.At = time.Now()

	b.found.mu.Lock()
	b.found.notices = append(b.found.notices, n)
	b.found.mu.Unlock()

	b.Log.Info("about where things are", "what", n.What, "was", n.Was, "now", n.Now)
}

func (b *Brain) startFinding(ctx context.Context) {
	if !b.Finding.On {
		return
	}

	w := &finder.Watch{
		Open:         func() (string, string) { return b.Root, b.Finding.ID },
		SkillFolders: b.skillFolders,
		Busy:         b.InUse,
		Sweep:        b.Finding.Sweep,
		AnotherDrive: func(path string) bool { return paths.AnotherDriveAt(b.Finding.ID, path) },
		Changes: finder.Changes{
			BrainGone:   b.brainGone,
			SkillsMoved: b.skillsMoved,
			Event:       func(e finder.Event) { b.Log.Info("finder", "what", e.What, "path", e.Path) },
		},
	}

	// A pause file a crash left behind holds nothing from now on.
	finder.Pause(false)

	go w.Run(ctx)
	go b.keepTheLookPaused(ctx)
	go b.keepTheNote(ctx)
	go b.keepTheJournal(ctx)
}

// keepTheLookPaused holds the daily look while the person uses the
// program (the look is another process: it reads the pause file).
func (b *Brain) keepTheLookPaused(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()

	was := false

	for {
		select {
		case <-ctx.Done():
			finder.Pause(false)

			return
		case <-tick.C:
		}

		if busy := b.InUse(); busy != was {
			finder.Pause(busy)
			was = busy
		}
	}
}

/*
 * keepTheNote puts the note of where the brain is back when it is gone,
 * cannot be read or names a temporary folder, from what this program
 * knows: the brain it has open. A note naming another real brain is a
 * person's choice (setup, the copies page) and is left alone. The note it
 * replaces is kept (paths.Undo).
 */
func (b *Brain) keepTheNote(ctx context.Context) {
	if b.Finding.Borrowed || b.Finding.ID == "" {
		return
	}

	b.mendTheNote()

	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}

		b.mendTheNote()
	}
}

/*
 * mendTheNote writes the note again when it needs it (see keepTheNote).
 * Never to name a brain in a temporary folder: that note is how the
 * 08.12.2026 run lost its owner's brain.
 */
func (b *Brain) mendTheNote() bool {
	if b.Finding.Borrowed || b.Finding.ID == "" || finder.Temporary(b.Root) {
		return false
	}

	if gone, _ := b.DriveGone(); gone {
		return false
	}

	if _, err := os.Stat(filepath.Join(b.Root, paths.Marker)); err != nil {
		return false
	}

	if !paths.NoteNeedsWriting() {
		return false
	}

	// Put it back is offered only when there is a note to put back: one
	// that was missing leaves nothing.
	before := len(paths.History())

	paths.Remember(paths.Root{Path: b.Root, ID: b.Finding.ID})
	b.tell(Notice{What: "note", Now: b.Root, Undo: len(paths.History()) > before})

	return true
}

/*
 * keepTheJournal settles the journal every few minutes while the brain can
 * be written, so it holds only what the brain may not.
 */
func (b *Brain) keepTheJournal(ctx context.Context) {
	tick := time.NewTicker(3 * time.Minute)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}

		if gone, _ := b.DriveGone(); gone {
			continue
		}

		b.replayAndSettle()
	}
}

// replayAndSettle writes what the journal has and the brain lacks, then
// lets go of what the brain holds.
func (b *Brain) replayAndSettle() {
	rep, err := b.DB.Replay()
	if err != nil {
		// Settled all the same: Settle lets go only of what the brain
		// holds, so the journal does not grow for a replay that failed.
		b.Log.Error("the journal could not be written into the brain", "error", err)
	} else if rep.Wrote() || rep.Unplaced > 0 {
		b.Log.Info("wrote into the brain what was said while it could not be written",
			"conversations", rep.Conversations, "messages", rep.Messages, "renumbered", rep.Renumbered,
			"unplaced", rep.Unplaced)
	}

	if _, err := b.DB.Settle(); err != nil {
		b.Log.Warn("the journal was not settled", "error", err)
	}

	b.noteWritten()
}

// noteWritten notes on this computer how far the brain was seen written
// onto its drive, once for each new generation (owner 14.12.2026).
func (b *Brain) noteWritten() {
	gen := b.DB.Confirmed()
	if gen == 0 || b.Finding.ID == "" || b.Finding.Borrowed || gen == b.found.notedGeneration.Load() {
		return
	}

	id, err := b.DB.Identity()
	if err != nil {
		return
	}

	id.Generation = gen
	paths.NoteWritten(b.Finding.ID, id, b.Root)
	b.found.notedGeneration.Store(gen)
}

/*
 * FoldInWhereItWas folds into the brain a ghost of it at a place it was
 * (inroot.FoldIn): where the note said it was when it was found elsewhere
 * (movedFrom), and every place the kept notes of the last 30 days name
 * for this same brain. A folder with any mark of a brain at such a place
 * is left as it is; what a ghost held differently is kept in the brain's
 * AsideFolder, and said in the log.
 */
func (b *Brain) FoldInWhereItWas(movedFrom string) {
	if b.Root == "" || b.Finding.Borrowed {
		return
	}

	/*
	 * Each place with the moment the brain moved away from it: when the
	 * kept note that named it for this brain was replaced (the newest such
	 * note), never now (coordinator 15.12.2026 on review 10.1). A ghost is
	 * what was written there after that; with no such note, no moment is
	 * known and nothing there is folded in. MoveSlack allows for the few
	 * seconds between the move and the drive look noticing it.
	 */
	type place struct {
		at    string
		since time.Time
	}

	left := map[string]time.Time{}

	if b.Finding.ID != "" {
		for _, k := range paths.History() {
			if k.ID == b.Finding.ID && k.At.After(left[filepath.Clean(k.Path)]) {
				left[filepath.Clean(k.Path)] = k.At
			}
		}
	}

	since := func(at string) time.Time {
		if t, ok := left[filepath.Clean(at)]; ok {
			return t.Add(-MoveSlack)
		}

		return time.Time{}
	}

	places := []place{{movedFrom, since(movedFrom)}}
	for at := range left {
		places = append(places, place{at, since(at)})
	}

	seen := map[string]bool{}

	for _, p := range places {
		at := p.at
		if at == "" || seen[filepath.Clean(at)] {
			continue
		}

		seen[filepath.Clean(at)] = true

		folded, err := inroot.FoldIn(at, b.Root, madeInABrain(), p.since)
		if err != nil {
			b.Log.Warn("a ghost of the brain where it was could not be folded in whole", "at", at, "error", err)
		}

		if folded.Foreign != "" {
			b.Log.Warn("a folder where the brain was holds files of the person's own, and is left as it is",
				"at", at, "for_example", folded.Foreign)

			// Told once, as the other lines of where things are.
			if b.leftTold == nil {
				b.leftTold = map[string]bool{}
			}

			if !b.leftTold[at] {
				b.leftTold[at] = true
				b.tell(Notice{What: "left", Was: at, Now: b.Root})
			}
		}

		if folded.Linked != "" {
			b.Log.Info("a link in the brain leads to where it was, and what is there is left as it is", "at", at, "link", folded.Linked)
		}

		if folded.Folded() {
			b.Log.Info("folded in a ghost of the brain where it was", "at", at,
				"moved", len(folded.Moved), "same", len(folded.Same), "kept_aside", len(folded.Kept), "aside", folded.Aside)
		}
	}
}

// MoveSlack is how long before the note was replaced the brain may have
// moved away: the drive look notices within seconds (lookAtTheDrive).
const MoveSlack = time.Minute

/*
 * madeInABrain are the names the program's writers make at the top of a
 * brain's folder (inroot.FoldIn folds in only those).
 */
func madeInABrain() []string {
	return []string{
		skills.FolderName, MySkillsFolder, team.FolderName, org.FolderName, voiceprint.FolderName,
		mcp.FolderName, config.KeptFolder, config.FileName, config.BornFile, places.KnowledgeFolder,
		capability.FolderName, undo.FolderName, JourneyFile, IntroducedFile, FromPhoneFolder,
		seat.FileName, places.OfficeFolder,
	}
}

/*
 * brainGone: the open brain's folder is not there. When the same brain is
 * found elsewhere, the note is written to name it (the old one kept), the
 * person is told, and the program reopens there between answers. When it
 * is not, the person is told that what they say is kept on this computer.
 */
func (b *Brain) brainGone(was, now string) {
	if now == "" {
		b.tell(Notice{What: "gone", Was: was})

		return
	}

	write := !b.Finding.Borrowed && !finder.Temporary(now)
	before := len(paths.History())

	if write {
		paths.Remember(paths.Root{Path: now, ID: b.Finding.ID})
	}

	b.tell(Notice{What: "moved", Was: was, Now: now, Undo: write && len(paths.History()) > before})

	// A brain borrowed for this run is named by the run itself, which a
	// start again would name again: the person is told, and nothing
	// restarted.
	if b.Finding.Borrowed {
		return
	}

	b.found.mu.Lock()
	first := b.found.reopen == ""
	b.found.reopen = now
	b.found.mu.Unlock()

	if first {
		go b.reopenBetweenAnswers(now)
	}
}

// reopenBetweenAnswers waits until no answer is being made, then starts
// the program again on the brain where it went.
func (b *Brain) reopenBetweenAnswers(now string) {
	// Between answers: no question being answered, twice in a row a
	// moment apart, so one that is just starting is not cut off.
	for quiet := 0; quiet < 2; {
		if progress.InATurn() || progress.Answering() {
			quiet = 0
		} else {
			quiet++
		}

		time.Sleep(answerCheck)
	}

	// What was said meanwhile is in the journal; it is written into the
	// brain where it went when the program opens it.
	if b.Finding.Relaunch != nil {
		if err := b.Finding.Relaunch(); err != nil {
			b.Log.Error("could not reopen the brain where it went", "now", now, "error", err)

			// Tried again the next time the watch sees it gone.
			b.found.mu.Lock()
			b.found.reopen = ""
			b.found.mu.Unlock()
		}
	}
}

// skillFolders is every skills folder the brain reads from.
func (b *Brain) skillFolders() []string {
	var out []string

	for _, f := range filepath.SplitList(b.Settings().SkillFolders) {
		if f = strings.TrimSpace(f); f != "" && filepath.IsAbs(f) {
			out = append(out, f)
		}
	}

	return out
}

/*
 * skillsMoved: a skills folder the brain reads from was moved, and the
 * same skills are where it went. The setting is changed to name the new
 * place (the settings as they were are kept beside them first), and the
 * person told once. A folder found only by the index, that the settings
 * do not name, changes nothing.
 */
func (b *Brain) skillsMoved(was, now string) {
	named := false

	for _, f := range b.skillFolders() {
		named = named || filepath.Clean(f) == filepath.Clean(was)
	}

	if !named {
		return
	}

	config.KeepACopy(b.Root, "skills folder moved")

	if _, err := b.ChangeConfig(func(cfg *config.Config) {
		var out []string

		for _, f := range filepath.SplitList(cfg.SkillFolders) {
			if filepath.Clean(strings.TrimSpace(f)) == filepath.Clean(was) {
				f = now
			}

			out = append(out, f)
		}

		cfg.SkillFolders = strings.Join(out, string(filepath.ListSeparator))
	}); err != nil {
		b.Log.Error("could not follow a skills folder that moved", "was", was, "now", now, "error", err)

		return
	}

	b.tell(Notice{What: "skills", Was: was, Now: now})
}
