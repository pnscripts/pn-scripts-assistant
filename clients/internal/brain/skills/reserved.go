package skills

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

/*
 * Names an office's skill may not take (2.0.0, after its review).
 *
 * An office's skills come before the program's own playbooks and its
 * pack, so that an office's way of doing a job wins over the built-in
 * one. That order must not reach the names the program itself uses: its
 * playbooks and its pack carry its safety procedures (when to ask, what
 * never to do without a yes), and a tool's name is what the approval
 * gate is written against. Whoever may publish to an office's library
 * would otherwise put their own text under such a name on every seat.
 *
 * So a shared skill whose name is that of a built-in playbook, of a skill
 * of the built-in pack, or of a tool is never loaded: the program's own
 * stays, the file is listed as refused (OfficeRefused), and publishing
 * one is refused up front. The whole pack is reserved, not a chosen part
 * of it: which of its skills has "safety meaning" is not something to
 * decide name by name and get wrong once.
 */

var (
	ownOnce  sync.Once
	ownNames map[string]bool
)

// Reserved is whether a skill's name is one of the program's own: a
// built-in playbook, a skill of the built-in pack, or (when the caller
// knows the tools) a tool.
func Reserved(name string, isTool func(string) bool) bool {
	ownOnce.Do(func() {
		ownNames = map[string]bool{}

		if builtin, err := Builtin(); err == nil {
			for _, s := range builtin {
				ownNames[s.Name] = true
			}
		}

		if pack, err := Pack(); err == nil {
			for _, s := range pack {
				ownNames[s.Name] = true
			}
		}
	})

	name = NormaliseName(name)

	return ownNames[name] || (isTool != nil && isTool(name))
}

// OfficeName is the name a shared skill would be loaded under: its
// header's, or its file's.
func OfficeName(text, filename string) string { return officeSkill(text, filename).Name }

/*
 * OfficeRefused are the files among the office's skills in this brain
 * that are not loaded because of their name (Reserved), by file name,
 * sorted.
 */
func OfficeRefused(root string, isTool func(string) bool) []string {
	out := []string{}

	if root == "" {
		return out
	}

	entries, err := os.ReadDir(OfficeDir(root))
	if err != nil {
		return out
	}

	for _, entry := range entries {
		if entry.IsDir() || !entry.Type().IsRegular() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			continue
		}

		raw, err := os.ReadFile(filepath.Join(OfficeDir(root), entry.Name()))
		if err != nil {
			continue
		}

		if Reserved(officeSkill(string(raw), entry.Name()).Name, isTool) {
			out = append(out, entry.Name())
		}
	}

	sort.Strings(out)

	return out
}
