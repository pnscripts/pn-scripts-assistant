package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"pn-scripts-assistant/internal/brain/cite"
)

/*
 * Tidying is a tool that reads what it was handed the way it was meant,
 * before anything judges the call.
 *
 * A small model copies a path with the brackets around it, names a source by
 * its number ("[2]"), or calls with nothing at all. The loop asks for the
 * tidied arguments first, so the guard on protected places, the card, the
 * step a person sees and the source an answer names are all about the
 * document that is really opened, and never about the wrapping.
 */
type Tidying interface {
	Tidy(ctx context.Context, args json.RawMessage) json.RawMessage
}

type wordsKey struct{}

// WithWords hands a call what the person wrote in this turn.
func WithWords(ctx context.Context, words string) context.Context {
	return context.WithValue(ctx, wordsKey{}, words)
}

// WordsOf is what the person wrote in this turn, or nothing.
func WordsOf(ctx context.Context) string {
	words, _ := ctx.Value(wordsKey{}).(string)

	return words
}

// wraps are the marks a path is written between in a sentence.
var wraps = [][2]string{{"[", "]"}, {"(", ")"}, {"<", ">"}, {"`", "`"}, {`"`, `"`}, {"'", "'"},
	{"“", "”"}, {"„", "“"}, {"„", "”"}, {"„", `"`}, {"«", "»"}, {"‘", "’"}}

// bare is a path without the marks around it.
func bare(path string) string {
	path = strings.TrimSpace(path)

	for again := true; again; {
		again = false

		for _, w := range wraps {
			if len(path) > len(w[0])+len(w[1]) && strings.HasPrefix(path, w[0]) && strings.HasSuffix(path, w[1]) {
				path = strings.TrimSpace(path[len(w[0]) : len(path)-len(w[1])])
				again = true
			}
		}
	}

	return path
}

// meantPath is the path that was meant: as given when there is such a file
// (a name may hold brackets), without the marks around it otherwise.
func meantPath(path string) string {
	if path == "" {
		return path
	}

	if _, err := os.Lstat(path); err == nil || !errors.Is(err, os.ErrNotExist) {
		return path
	}

	if inside := bare(path); inside != path && filepath.IsAbs(inside) {
		return inside
	}

	return path
}

var sourceNumber = regexp.MustCompile(`^(?:[Ss]ource\s*)?\[?(\d{1,3})\]?$`)

// sourceOf is the number of a source, when that is what was given for a path.
func sourceOf(path string) (int, bool) {
	inside := strings.TrimSpace(path)

	m := sourceNumber.FindStringSubmatch(inside)
	if m == nil {
		m = sourceNumber.FindStringSubmatch(bare(inside))
	}

	if m == nil {
		return 0, false
	}

	n, err := strconv.Atoi(m[1])

	return n, err == nil && n > 0
}

// numbered is a source written as an answer lists it: [3] "Lease.docx".
var numbered = regexp.MustCompile(`^\[\d{1,3}\]\s*(\S.*)$`)

// unnumbered is a path or a name without the number of its source before it.
func unnumbered(path string) string {
	if m := numbered.FindStringSubmatch(strings.TrimSpace(path)); m != nil {
		return bare(m[1])
	}

	return path
}

// MostWordsAsQuestion is the longest message that is searched for as it is.
const MostWordsAsQuestion = 400

type readingArgs struct {
	Path     string `json:"path"`
	Question string `json:"question,omitempty"`
}

/*
 * tidied is the reading that was meant: the document behind a number or a
 * name this conversation has shown, the path without its wrapping, and, for
 * a call with nothing in it, what the person asked.
 */
func (t ReadDocument) tidied(ctx context.Context, a readingArgs) readingArgs {
	a.Path = strings.TrimSpace(a.Path)
	a.Question = strings.TrimSpace(a.Question)

	if a.Path == "" {
		if words := strings.TrimSpace(WordsOf(ctx)); a.Question == "" && t.Learned != nil && words != "" &&
			utf8.RuneCountInString(words) <= MostWordsAsQuestion {
			a.Question = words
		}

		return a
	}

	if n, ok := sourceOf(a.Path); ok {
		if t.Source != nil {
			if s, found := t.Source(ctx, n); found && s.Kind == cite.Document && filepath.IsAbs(s.Where) {
				a.Path = s.Where
			}
		}

		return a
	}

	if a.Path = meantPath(a.Path); !filepath.IsAbs(a.Path) {
		a.Path = unnumbered(a.Path)
	}

	if name := bare(a.Path); t.Named != nil && !filepath.IsAbs(name) && !strings.ContainsAny(name, `/\`) {
		if path := t.Named(ctx, name); path != "" {
			a.Path = path
		}
	}

	return a
}

func (t ReadDocument) Tidy(ctx context.Context, raw json.RawMessage) json.RawMessage {
	return tidyReading(raw, func(a readingArgs) readingArgs { return t.tidied(ctx, a) })
}

// Tidy is ReadDocument's, for a call that has a path and nothing to ask.
func (t ReadFile) Tidy(ctx context.Context, raw json.RawMessage) json.RawMessage {
	return tidyReading(raw, func(a readingArgs) readingArgs {
		if strings.TrimSpace(a.Path) != "" {
			a.Path = t.documents().tidied(ctx, readingArgs{Path: a.Path}).Path
		}

		return a
	})
}

func (ListDirectory) Tidy(_ context.Context, raw json.RawMessage) json.RawMessage {
	return tidyReading(raw, func(a readingArgs) readingArgs {
		a.Path = meantPath(a.Path)

		return a
	})
}

// tidyReading changes the path and the question of a call and leaves
// everything else in it, and a call that needs no change, as it came.
func tidyReading(raw json.RawMessage, tidy func(readingArgs) readingArgs) json.RawMessage {
	all := map[string]json.RawMessage{}

	if len(strings.TrimSpace(string(raw))) > 0 && json.Unmarshal(raw, &all) != nil {
		return raw
	}

	if all == nil {
		all = map[string]json.RawMessage{}
	}

	var was readingArgs

	if v, ok := all["path"]; ok && json.Unmarshal(v, &was.Path) != nil {
		return raw
	}

	if v, ok := all["question"]; ok && json.Unmarshal(v, &was.Question) != nil {
		return raw
	}

	now := tidy(was)
	if now == was {
		return raw
	}

	for name, v := range map[string][2]string{"path": {was.Path, now.Path}, "question": {was.Question, now.Question}} {
		if v[0] == v[1] {
			continue
		}

		said, err := json.Marshal(v[1])
		if err != nil {
			return raw
		}

		all[name] = said
	}

	out, err := json.Marshal(all)
	if err != nil {
		return raw
	}

	return out
}

// notAPath is why a number given for a path opened nothing, with what to do
// instead; nil when it is no number of a source.
func (t ReadDocument) notAPath(ctx context.Context, path string) error {
	n, ok := sourceOf(path)
	if !ok {
		return nil
	}

	if t.Source != nil {
		if s, found := t.Source(ctx, n); found {
			switch s.Kind {
			case cite.Page:
				return fmt.Errorf("source %d is a web page, not a document: open its address, %s", n, s.Where)
			case cite.Mail:
				return fmt.Errorf("source %d is an email, not a document: read it with the mail tools", n)
			case cite.Document:
			default:
				return fmt.Errorf("source %d is something remembered, not a document, and this is all of it: %s", n, s.Excerpt)
			}
		}
	}

	return fmt.Errorf("source %d is not a document of this conversation. %s", n, nextReading)
}

// nextReading is what a call that named nothing is told to do next.
const nextReading = "To find what the person's documents say, call read_document with question alone, in the words the person used. " +
	"If the answer is already in the passages you were given, answer from them without a tool."

/*
 * MadeGood reports whether a call that worked did what an earlier one, that
 * failed, was for: the same document read after the path was wrong, the same
 * message kept or sent after the first try. Anything less sure is not: a
 * step that failed and was left is said as failed.
 */
func MadeGood(failed string, failedArgs json.RawMessage, worked string, workedArgs json.RawMessage) bool {
	reading := func(name string) bool { return name == "read_document" || name == "read_file" }
	message := func(name string) bool { return name == "draft_reply" || name == "send_email" }

	switch {
	case reading(failed) && reading(worked):
		var a, b readingArgs

		_ = json.Unmarshal(failedArgs, &a)
		_ = json.Unmarshal(workedArgs, &b)

		if _, number := sourceOf(a.Path); number || bare(a.Path) == "" {
			// It named no document, so any that answered is what it was for.
			return true
		}

		return b.Path != "" && strings.EqualFold(filepath.Base(bare(unnumbered(a.Path))), filepath.Base(b.Path))

	case message(failed) && message(worked):
		var a, b draftArgs

		_ = json.Unmarshal(failedArgs, &a)
		_ = json.Unmarshal(workedArgs, &b)

		return strings.TrimSpace(a.To) != "" && strings.EqualFold(strings.TrimSpace(a.To), strings.TrimSpace(b.To))
	}

	return failed == worked && sameJSON(failedArgs, workedArgs)
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any

	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}

	one, _ := json.Marshal(x)
	two, _ := json.Marshal(y)

	return string(one) == string(two)
}
