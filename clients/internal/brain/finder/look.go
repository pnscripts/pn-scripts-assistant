package finder

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"pn-scripts-assistant/internal/account"
)

/*
 * Where to look. Two depths: the look at a start whose note cannot be
 * believed (a few seconds at most, the places a brain is kept), and the
 * daily look (everything a person could have put one in, slowly).
 */
const (
	// QuickDepth and QuickTime bound the look at a start.
	QuickDepth = 4
	QuickTime  = 3 * time.Second
	QuickMost  = 6000

	// SweepDepth bounds the daily look; it has no time limit, only a
	// pace (Budget).
	SweepDepth = 8
)

/*
 * Places is where a look begins: the account's home folder, every drive
 * plugged in (/media, /run/media, /mnt, /Volumes, drive letters), and the
 * folders named in PN_SCRIPTS_ASSISTANT_SEARCH_PATHS. In a test, no drive
 * of the computer: only the scratch home and what the test names (its
 * drives folders too, DrivesSaid, so a test follows a brain onto a drive
 * the way the program does).
 */
func Places() []Pending {
	var out []Pending

	for _, extra := range filepath.SplitList(os.Getenv("PN_SCRIPTS_ASSISTANT_SEARCH_PATHS") + string(filepath.ListSeparator) + os.Getenv("PN_BRAIN_SEARCH_PATHS")) {
		if extra = strings.TrimSpace(extra); extra != "" && filepath.IsAbs(extra) {
			out = append(out, Pending{Path: filepath.Clean(extra)})
		}
	}

	if home, err := account.Home(); err == nil && home != "" {
		out = append(out, Pending{Path: home})
	}

	_, said := DrivesSaid()

	if _, test := account.InATest(); !test || said {
		for _, d := range Drives() {
			out = append(out, Pending{Path: d})
		}
	}

	return out
}

// Drives is where this system shows drives that are plugged in.
func Drives() []string {
	if bases, said := DrivesSaid(); said {
		return bases
	}

	var out []string

	switch runtime.GOOS {
	case "darwin":
		out, _ = filepath.Glob("/Volumes/*")
	case "windows":
		for letter := 'A'; letter <= 'Z'; letter++ {
			root := string(letter) + `:\`
			if _, err := os.Stat(root); err == nil {
				out = append(out, root)
			}
		}
	default:
		for _, base := range []string{"/media", "/run/media", "/mnt"} {
			out = append(out, base)
		}
	}

	return out
}

// Found is what one look found.
type Found struct {
	Brains   []Brain
	Skills   []Skills
	Progress Progress
}

/*
 * Look walks the places within the limits, and reads every brain it
 * finds (Inspect) and every skills folder (by which skills it holds).
 */
func Look(ctx context.Context, start []Pending, lim Limits, keys Keys) Found {
	var hits []Hit

	f := Found{}
	f.Progress = Walk(ctx, start, lim, func(h Hit) { hits = append(hits, h) })

	seenSkills := map[string]bool{}

	for _, h := range hits {
		switch h.Kind {
		case KindBrain, KindCopy:
			f.Brains = append(f.Brains, Inspect(h.Path, keys))

		case KindSkills:
			if !seenSkills[h.Path] {
				seenSkills[h.Path] = true

				f.Skills = append(f.Skills, ReadSkills(h.Path))
			}
		}
	}

	return f
}

/*
 * ReadSkills fingerprints a skills folder by its skills: each sub-folder
 * with a SKILL.md, by name and by the size and contents of that file. The
 * same skills moved to another folder have the same fingerprint.
 */
func ReadSkills(dir string) Skills {
	s := Skills{Path: dir, LastThere: time.Now()}

	entries, err := os.ReadDir(dir)
	if err != nil {
		s.Gone = true

		return s
	}

	h := sha256.New()

	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(dir, e.Name(), SkillFile))
		if err != nil || len(raw) > 4<<20 {
			continue
		}

		s.Names = append(s.Names, e.Name())
		sum := sha256.Sum256(raw)
		fmt.Fprintf(h, "%s\t%x\n", e.Name(), sum)
	}

	sort.Strings(s.Names)

	if len(s.Names) > 0 {
		s.Print = hex.EncodeToString(h.Sum(nil))[:32]
	}

	return s
}

/*
 * Quick looks in the places a brain is kept, for a start whose note cannot
 * be believed: QuickDepth folders down, QuickTime at most. What it does not
 * reach is the daily look's.
 */
func Quick(ctx context.Context, keys Keys) Found {
	return Look(ctx, Places(), Limits{Depth: QuickDepth, Most: QuickMost, Until: time.Now().Add(QuickTime)}, keys)
}

/*
 * DrivesSaid is the folders where drives appear when they are named in
 * PN_SCRIPTS_ASSISTANT_DRIVES (or PN_BRAIN_DRIVES): a list of folders,
 * each holding one folder per drive, or "none". Named, they replace the
 * system's own (/media, /run/media, /mnt, /Volumes, drive letters): for a
 * run on a scratch account that must not see, read or open a brain on a
 * drive of the computer it runs on, and for the soak's own drives.
 */
func DrivesSaid() ([]string, bool) {
	v, ok := os.LookupEnv("PN_SCRIPTS_ASSISTANT_DRIVES")
	if !ok {
		v, ok = os.LookupEnv("PN_BRAIN_DRIVES")
	}

	if !ok {
		return nil, false
	}

	var out []string

	for _, d := range filepath.SplitList(v) {
		if d = strings.TrimSpace(d); d != "" && d != "none" && filepath.IsAbs(d) {
			out = append(out, filepath.Clean(d))
		}
	}

	return out, true
}
