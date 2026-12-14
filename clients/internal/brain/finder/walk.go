package finder

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Kind is what a found thing is.
type Kind string

const (
	// KindBrain is a folder with a brain's marker.
	KindBrain Kind = "brain"
	// KindCopy is a folder with a copy's marker (package copies).
	KindCopy Kind = "copy"
	// KindSkills is a folder whose sub-folders hold SKILL.md files: Claude
	// Code's skills, a project's .claude/skills, a knowledge repository.
	KindSkills Kind = "skills"
)

// SkillFile is the file that makes a folder an agent skill.
const SkillFile = "SKILL.md"

// Hit is one thing a walk found.
type Hit struct {
	Kind Kind   `json:"kind"`
	Path string `json:"path"`
}

// Pending is a folder still to look into, and how deep it is below the
// place the walk began.
type Pending struct {
	Path  string `json:"path"`
	Depth int    `json:"depth"`
}

// Limits bound a walk. A zero field is no bound of that kind.
type Limits struct {
	// Depth is how many folders below a starting place are looked into.
	Depth int

	// Most is how many folders are read at most.
	Most int

	// Until is when the walk stops, wherever it is.
	Until time.Time

	/*
	 * Pace is asked after every PaceEvery folders, and may wait: the
	 * daily look waits for the computer to be idle and keeps its share of
	 * the processor and the disk there. An error stops the walk where it
	 * is, and what was left is in Progress.Left for the next time.
	 */
	Pace func(ctx context.Context, looked int) error
}

// PaceEvery is how many folders a walk reads between two questions to Pace.
const PaceEvery = 64

// MostEntries is how many names of one folder are read. A folder with more
// (a mail spool, a cache of thumbnails) is not where a brain is kept.
const MostEntries = 20000

// Progress is where a walk got to.
type Progress struct {
	// Left is what was not looked into, in order, when the walk stopped
	// before the end. Empty when it finished.
	Left []Pending `json:"left,omitempty"`

	// Looked is how many folders were read.
	Looked int `json:"looked"`

	// Stopped says why it ended early: "time", "most", "paused", "cancelled".
	Stopped string `json:"stopped,omitempty"`
}

// Done reports whether the walk got to the end.
func (p Progress) Done() bool { return len(p.Left) == 0 && p.Stopped == "" }

/*
 * Walk looks for brains, copies and skills below the given places, one
 * folder at a time, breadth first so the shallow places (where people
 * keep things) are seen before the deep ones.
 *
 * It never follows a link to a folder, never reads the same folder twice
 * (a bind mount or a loop of mounts is the same folder under two names),
 * never goes into a brain, a copy or a skill (what is inside is theirs),
 * and leaves out what is never where a person keeps a brain: version
 * control, package caches, the system's own trees. It reads names and
 * nothing else.
 */
func Walk(ctx context.Context, start []Pending, lim Limits, hit func(Hit)) Progress {
	queue := append([]Pending{}, start...)
	seen := map[fileKey]bool{}

	var p Progress

	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			p.Stopped = "cancelled"
			p.Left = queue

			return p
		}

		if !lim.Until.IsZero() && time.Now().After(lim.Until) {
			p.Stopped = "time"
			p.Left = queue

			return p
		}

		if lim.Most > 0 && p.Looked >= lim.Most {
			p.Stopped = "most"
			p.Left = queue

			return p
		}

		if lim.Pace != nil && p.Looked > 0 && p.Looked%PaceEvery == 0 {
			if err := lim.Pace(ctx, p.Looked); err != nil {
				p.Stopped = "paused"
				if errors.Is(err, context.Canceled) {
					p.Stopped = "cancelled"
				}

				p.Left = queue

				return p
			}
		}

		at := queue[0]
		queue = queue[1:]

		info, err := os.Lstat(at.Path)
		if err != nil || !info.IsDir() {
			continue
		}

		if key, ok := keyOf(at.Path, info); ok {
			if seen[key] {
				continue
			}

			seen[key] = true
		}

		names, err := readNames(at.Path)

		p.Looked++

		if err != nil {
			continue
		}

		switch {
		case names[Marker]:
			hit(Hit{Kind: KindBrain, Path: at.Path})

			continue

		case names[CopyMarker]:
			hit(Hit{Kind: KindCopy, Path: at.Path})

			continue

		case names[SkillFile]:
			hit(Hit{Kind: KindSkills, Path: filepath.Dir(at.Path)})

			continue
		}

		if lim.Depth > 0 && at.Depth >= lim.Depth {
			continue
		}

		for name := range names {
			if leftOut(name) {
				continue
			}

			queue = append(queue, Pending{Path: filepath.Join(at.Path, name), Depth: at.Depth + 1})
		}

		// Names come from a map: put this folder's children in a fixed
		// order, so two walks of the same tree go the same way.
		sortTail(queue, len(queue)-countNew(names))
	}

	return p
}

// readNames reads up to MostEntries names of a folder.
func readNames(dir string) (map[string]bool, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	names := map[string]bool{}

	for len(names) < MostEntries {
		batch, err := f.Readdirnames(512)
		for _, n := range batch {
			names[n] = true
		}

		if errors.Is(err, io.EOF) || len(batch) == 0 {
			break
		}

		if err != nil {
			return names, nil
		}
	}

	return names, nil
}

/*
 * leftOut is every name the walk does not go into: version control and
 * package trees, caches, and hidden folders other than the few where an
 * agent's skills or a desktop's own data are kept.
 */
func leftOut(name string) bool {
	switch name {
	case ".git", ".hg", ".svn", "node_modules", "vendor", "__pycache__", "site-packages",
		".venv", "venv", ".cache", ".npm", ".cargo", ".rustup", ".gradle", ".m2", ".nuget",
		"proc", "sys", "dev", "snap", "$Recycle.Bin", "System Volume Information", "lost+found":
		return true
	}

	if strings.HasPrefix(name, ".") {
		switch {
		case name == ".claude", name == ".local", name == ".config", name == ".codex",
			name == ".cursor", name == ".agents", name == ".share", strings.HasPrefix(name, ".Trash"):
			return false
		}

		return true
	}

	return false
}

// countNew is how many children leftOut lets through, which is how many
// were just put on the end of the queue.
func countNew(names map[string]bool) int {
	n := 0

	for name := range names {
		if !leftOut(name) {
			n++
		}
	}

	return n
}

func sortTail(q []Pending, from int) {
	if from < 0 {
		from = 0
	}

	tail := q[from:]

	sort.Slice(tail, func(i, j int) bool { return tail[i].Path < tail[j].Path })
}
