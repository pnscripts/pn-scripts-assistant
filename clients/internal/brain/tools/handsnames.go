package tools

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

/*
 * fd -x and forfiles /c: programs beside find that run a command for each
 * thing they find. The command is judged as what it is, from the folder it
 * is run in, with the place that was looked through written in for the name.
 */

// hands is what such a program runs.
type hands struct {
	commands [][]string

	// folder is the one it is told to go to first, given whether it was.
	folder string
	given  bool

	// from are the places it looks through.
	from []string

	// put is a command with a place for the name of what was found.
	put func(command []string, place string) []string
}

// handsNames is what fd or forfiles runs, nil when that is nothing. text says
// the words come out of a line whose quotes are gone.
func handsNames(program string, args []string, text bool) *hands {
	var h *hands

	switch program {
	case "fd", "fdfind":
		h = fdRuns(args)
	case "forfiles":
		h = forfilesRuns(args, text)
	}

	if h == nil || len(h.commands) == 0 {
		return nil
	}

	return h
}

// asks is why goal mode asks about what it runs from dir.
func (h *hands) asks(dir string, text bool, depth int, inside func(string) bool, left *budget) string {
	if h.given {
		dir, _ = whereIs(withItsSigns(h.folder), dir)
	}

	for _, command := range h.commands {
		for _, place := range h.from {
			// Read as words with no quotes a name with a space would come apart.
			// It is the folder the command is run in; whether the name comes apart
			// in earnest is seen where the line is read whole.
			if place == inFull && text {
				place = "."
			} else if place == inFull {
				place = dir
			}

			if !left.builds((len(command) + 1) * (32 + len(place))) {
				return AskDeleting
			}

			if why := commandAsks(commandArgs{Argv: h.put(command, place), Dir: dir}, text, depth+1, inside, left); why != "" {
				return why
			}
		}
	}

	return ""
}

const (
	// fdValued are the letters of fd that take a value, -x and -X apart.
	fdValued = "dEteSocjC"

	// fdRunning are the two that take the command.
	fdRunning = "xX"
)

var (
	fdLongValued = []string{"--and", "--max-depth", "--min-depth", "--exact-depth", "--exclude", "--type", "--extension", "--size", "--changed-within", "--changed-before",
		"--change-newer-than", "--change-older-than", "--newer", "--older", "--owner", "--format", "--batch-size", "--ignore-file", "--color", "--threads", "--max-buffer-time",
		"--max-results", "--path-separator", "--gen-completions"}

	// fdNames is what stands for a name in the command of fd.
	fdNames = regexp.MustCompile(`\{(?://|/\.|/|\.)?\}`)
)

// fdRuns reads the words of fd: what it looks for, the places it looks
// through, and the commands behind -x and -X, each up to a ";".
func fdRuns(args []string) *hands {
	h := &hands{put: fdPut}

	var words []string

	whole := false

	run := func(at int, first string) int {
		end := at
		for end < len(args) && args[end] != ";" {
			end++
		}

		command := slices.Clone(args[at:end])
		if first != "" {
			command = append([]string{first}, command...)
		}

		if len(command) > 0 {
			h.commands = append(h.commands, command)
		}

		return end
	}

	for i := 0; i < len(args); i++ {
		word := args[i]

		if word == "--" {
			words = append(words, args[i+1:]...)

			break
		}

		if strings.HasPrefix(word, "--") {
			name, value, written := strings.Cut(word, "=")

			switch {
			case name == "--exec" || name == "--exec-batch":
				i = run(i+1, value)
			case name == "--absolute-path":
				whole = true
			case name == "--base-directory" || name == "--search-path":
				if !written && i+1 < len(args) {
					i++
					value = args[i]
				}

				if name == "--search-path" {
					h.from = append(h.from, value)
				} else {
					h.folder, h.given = value, true
				}
			case !written && slices.Contains(fdLongValued, name):
				i++
			}

			continue
		}

		if !strings.HasPrefix(word, "-") || word == "-" {
			words = append(words, word)

			continue
		}

		at := strings.IndexAny(word[1:], fdValued+fdRunning) + 1
		whole = whole || strings.Contains(word[:max(at, 1)], "a") || at == 0 && strings.Contains(word, "a")

		if at == 0 {
			continue
		}

		value := strings.TrimPrefix(word[at+1:], "=")

		if strings.IndexByte(fdRunning, word[at]) >= 0 {
			i = run(i+1, value)

			continue
		}

		if value == "" && i+1 < len(args) {
			i++
			value = args[i]
		}

		if word[at] == 'C' {
			h.folder, h.given = value, true
		}
	}

	// The first word is what it looks for.
	if len(words) > 1 {
		h.from = append(h.from, words[1:]...)
	}

	if len(h.from) == 0 {
		h.from = []string{"."}
	}

	// Its names are then whole paths, which a shell may take apart.
	if whole {
		h.from = append(h.from, inFull)
	}

	return h
}

// inFull stands for the folder a program is in, as a whole path.
const inFull = ""

// fdPut writes a place into a command of fd. It comes behind one that has no
// sign for it.
func fdPut(command []string, place string) []string {
	out, stands := make([]string, len(command)), false

	for i, word := range command {
		out[i] = fdNames.ReplaceAllStringFunc(word, func(sign string) string {
			stands = true

			// Without its folder it is a name where the command is run.
			if strings.HasPrefix(sign, "{/") && sign != "{//}" {
				return "x"
			}

			return place
		})
	}

	if !stands {
		out = append(out, place)
	}

	return out
}

var (
	// forfilesNames is what stands for a name in the command of forfiles, and
	// byNumber a sign written by its number there.
	forfilesNames = regexp.MustCompile(`(?i)@(path|relpath|file|fname)\b`)
	startsCmd     = regexp.MustCompile(`(?i)^\s*cmd(?:\.exe)?(?:\s+/[a-z][a-z:]*)*?\s*/c\b\s*`)
	byNumber      = regexp.MustCompile(`0x[0-9A-Fa-f]{2}`)
)

/*
 * forfilesRuns reads the words of forfiles. Its command is one word, a line
 * that is nearly always one of cmd, and is read as such. Without /c it only
 * says names.
 */
func forfilesRuns(args []string, text bool) *hands {
	h := &hands{put: forfilesPut, from: []string{inFull}}

	for i := 0; i+1 < len(args); i++ {
		switch option := strings.ToLower(args[i]); option {
		case "/p", "-p":
			i++
			h.folder, h.given = args[i], true
		case "/m", "-m", "/d", "-d":
			i++
		case "/c", "-c":
			i++
			line := args[i]

			if text && !holdsALine(line) {
				line = strings.Join(args[i:], " ")
				i = len(args)
			}

			line = byNumber.ReplaceAllStringFunc(asItStood(line), func(sign string) string {
				number, _ := strconv.ParseUint(sign[2:], 16, 8)

				return string(rune(number))
			})

			// The line of cmd itself, whole: behind "cmd /c cd x & del y" all of
			// it is cmd's.
			h.commands = [][]string{{"cmd", "/c", line[len(startsCmd.FindString(line)):]}}
		}
	}

	return h
}

// forfilesPut writes a folder into the command of forfiles, whose names come
// in quotes.
func forfilesPut(command []string, folder string) []string {
	sign := string(filepath.Separator)
	if strings.Contains(folder, `\`) {
		sign = `\`
	}

	out := slices.Clone(command)

	for i, word := range out {
		out[i] = forfilesNames.ReplaceAllStringFunc(word, func(name string) string {
			if strings.EqualFold(name, "@path") {
				return `"` + folder + sign + `x"`
			}

			return "x"
		})
	}

	return out
}

var (
	switchesOfDel = regexp.MustCompile(`(?i)^(?:/[pfsq]|/a:?(?:-?[rhsailo])*)+$`)
	switchesOfRd  = regexp.MustCompile(`(?i)^(?:/[sq])+$`)
)

/*
 * switchOfCmd is whether a word behind del, erase, rd or rmdir in a line of
 * cmd is one of its switches. The names have to be cmd's own: rmdir.exe is
 * another program, and to that /s is a place.
 */
func switchOfCmd(command, word string) bool {
	switch strings.ToLower(command) {
	case "del", "erase":
		return switchesOfDel.MatchString(word)
	case "rd", "rmdir":
		return switchesOfRd.MatchString(word)
	}

	return false
}
