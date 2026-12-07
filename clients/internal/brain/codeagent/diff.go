package codeagent

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// What happened to a file.
const (
	Added   = "added"
	Changed = "changed"
	Removed = "removed"
)

// Line is one line of a difference: Op is ' ', '+' or '-'.
type Line struct {
	Op   string `json:"op"`
	Text string `json:"text"`
}

// Hunk is a run of changed lines with up to three unchanged ones round it.
type Hunk struct {
	Lines []Line `json:"lines"`
}

// FileChange is one file the agent changed in the copy.
type FileChange struct {
	Path   string `json:"path"`
	Status string `json:"status"`

	AddedLines   int `json:"added"`
	RemovedLines int `json:"removed"`

	Hunks []Hunk `json:"hunks,omitempty"`

	// Binary is a file that is not text: its lines are not shown.
	Binary bool `json:"binary,omitempty"`

	// Cut is a difference too long to show whole: the first lines are.
	Cut bool `json:"cut,omitempty"`

	// Moved is a file changed in the person's folder since the copy was
	// made: accepting would write over that, so it is refused.
	Moved bool `json:"moved,omitempty"`

	// Hash is what the copy's file held when the change was read (empty
	// for a removed file): Accept writes it only while it still does.
	Hash string `json:"hash,omitempty"`
}

// MostShown is how many lines of one file's difference are shown.
const MostShown = 400

// mostCompared is how big a file may be to be compared line by line.
const mostCompared = 2 << 20

/*
 * Changes is what differs between the base and the copy, among the paths
 * the agent touched (its own writes, and what a command it was allowed
 * changed). Files written only by the tests the program ran are not the
 * agent's work and are not among them.
 */
func Changes(b Base, touched []string) []FileChange {
	var out []FileChange

	seen := map[string]bool{}

	sort.Strings(touched)

	for _, rel := range touched {
		if seen[rel] {
			continue
		}

		seen[rel] = true

		now, nowErr := readRegular(filepath.Join(b.Work, filepath.FromSlash(rel)))
		was, existed := b.Files[rel]

		switch {
		case nowErr != nil && !existed:
			continue
		case nowErr == nil && existed && Hash(now) == was:
			continue
		}

		c := FileChange{Path: rel}

		if nowErr == nil {
			c.Hash = Hash(now)
		}

		before, beforeErr := readRegular(filepath.Join(b.Folder, filepath.FromSlash(rel)))

		switch {
		case !existed:
			c.Status = Added
			before = nil
			c.Moved = beforeErr == nil
		case nowErr != nil:
			c.Status = Removed
			now = nil
		default:
			c.Status = Changed
		}

		if existed {
			if beforeErr != nil || Hash(before) != was {
				c.Moved = true
			}
		}

		describe(&c, before, now)

		out = append(out, c)
	}

	return out
}

// readRegular is a regular file's bytes; a folder, link or nothing is an
// error.
func readRegular(p string) ([]byte, error) {
	info, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}

	if !info.Mode().IsRegular() {
		return nil, fs.ErrNotExist
	}

	return os.ReadFile(p)
}

func text(b []byte) bool {
	head := b
	if len(head) > 8000 {
		head = head[:8000]
	}

	return !bytes.Contains(head, []byte{0}) && utf8.Valid(b)
}

func lines(b []byte) []string {
	if len(b) == 0 {
		return nil
	}

	s := strings.TrimSuffix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")

	return strings.Split(s, "\n")
}

func describe(c *FileChange, before, now []byte) {
	if !text(before) || !text(now) || len(before) > mostCompared || len(now) > mostCompared {
		c.Binary = true

		return
	}

	ops := diffLines(lines(before), lines(now))

	for _, op := range ops {
		switch op.Op {
		case "+":
			c.AddedLines++
		case "-":
			c.RemovedLines++
		}
	}

	c.Hunks, c.Cut = hunks(ops, 3, MostShown)
}

// diffLines is the shortest edit from a to b, line by line: common ends
// first, then the longest common subsequence of what is left (bounded, or
// the middle is shown as removed and added whole).
func diffLines(a, b []string) []Line {
	var head, tail []Line

	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		head = append(head, Line{" ", a[0]})
		a, b = a[1:], b[1:]
	}

	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		tail = append([]Line{{" ", a[len(a)-1]}}, tail...)
		a, b = a[:len(a)-1], b[:len(b)-1]
	}

	var mid []Line

	if len(a)*len(b) > 4_000_000 {
		for _, l := range a {
			mid = append(mid, Line{"-", l})
		}

		for _, l := range b {
			mid = append(mid, Line{"+", l})
		}
	} else {
		mid = lcs(a, b)
	}

	return append(append(head, mid...), tail...)
}

func lcs(a, b []string) []Line {
	n, m := len(a), len(b)

	// table[i][j] is the longest common run of a[i:] and b[j:].
	table := make([][]int32, n+1)
	for i := range table {
		table[i] = make([]int32, m+1)
	}

	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				table[i][j] = table[i+1][j+1] + 1
			} else {
				table[i][j] = max(table[i+1][j], table[i][j+1])
			}
		}
	}

	var out []Line

	i, j := 0, 0

	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out = append(out, Line{" ", a[i]})
			i++
			j++
		case table[i+1][j] >= table[i][j+1]:
			out = append(out, Line{"-", a[i]})
			i++
		default:
			out = append(out, Line{"+", b[j]})
			j++
		}
	}

	for ; i < n; i++ {
		out = append(out, Line{"-", a[i]})
	}

	for ; j < m; j++ {
		out = append(out, Line{"+", b[j]})
	}

	return out
}

// hunks groups the changed lines with context lines round them, at most
// most lines in all.
func hunks(ops []Line, context, most int) ([]Hunk, bool) {
	var out []Hunk

	shown := 0
	i := 0

	for i < len(ops) {
		if ops[i].Op == " " {
			i++

			continue
		}

		start := max(0, i-context)

		// The end: past the last change that has no more than 2*context
		// unchanged lines before the next one.
		end := i

		for end < len(ops) {
			if ops[end].Op != " " {
				end++

				continue
			}

			run := end
			for run < len(ops) && ops[run].Op == " " {
				run++
			}

			if run == len(ops) || run-end > 2*context {
				end = min(len(ops), end+context)

				break
			}

			end = run
		}

		h := Hunk{Lines: append([]Line{}, ops[start:end]...)}

		if shown+len(h.Lines) > most {
			h.Lines = h.Lines[:max(0, most-shown)]

			if len(h.Lines) > 0 {
				out = append(out, h)
			}

			return out, true
		}

		shown += len(h.Lines)
		out = append(out, h)
		i = end
	}

	return out, false
}
