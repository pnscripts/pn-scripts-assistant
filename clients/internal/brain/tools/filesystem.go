package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"pn-scripts-assistant/internal/brain/undo"
)

// MaxReadBytes caps what one read returns.
//
// A model's context is finite and a large file would fill it, pushing out the
// conversation that gives the file meaning. Truncation is reported rather than
// silent, so the model knows it saw part of something.
const MaxReadBytes = 200 << 10 // 200KB

// ReadFile reads a file from disk.
//
// Safe: reading changes nothing. The exfiltration risk that pairs reading with
// fetching is handled by GuardSensitive, not by making this need approval —
// asking permission for every read would train the user to click yes.
type ReadFile struct {
	// Documents reads a file whose text is not its bytes (a Word file, a
	// PDF): this tool used to hand over the bytes, and the first of a .docx
	// are "PK" and a compressed table of its parts.
	Documents *ReadDocument
}

func (t ReadFile) documents() ReadDocument {
	if t.Documents == nil {
		return ReadDocument{}
	}

	return *t.Documents
}

func (ReadFile) Name() string { return "read_file" }

func (ReadFile) Description() string {
	return "Read a text file from the computer. Give an absolute path."
}

func (ReadFile) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "Absolute path to the file"}
		},
		"required": ["path"]
	}`)
}

func (ReadFile) Risk() Risk { return Safe }

func (x ReadFile) Summarize(raw json.RawMessage) string { return x.SummarizeIn(raw, "en") }

func (ReadFile) SummarizeIn(raw json.RawMessage, lang string) string {
	var a struct {
		Path string `json:"path"`
	}
	argsOf(raw, &a)

	return Say(lang, "Read ", "Прочитане на ") + a.Path
}

func (t ReadFile) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct {
		Path string `json:"path"`
	}

	if err := argsOf(raw, &a); err != nil {
		return "", err
	}

	if strings.TrimSpace(a.Path) == "" {
		return "", fmt.Errorf("give the path of a file. %s", nextReading)
	}

	a.Path = t.documents().tidied(ctx, readingArgs{Path: a.Path}).Path

	if err := GuardSensitive(ctx, a.Path); err != nil {
		return "", err
	}

	if err := t.documents().notAPath(ctx, a.Path); err != nil {
		return "", err
	}

	info, err := os.Stat(a.Path)
	if err != nil {
		return "", fmt.Errorf("cannot open %s: %w", a.Path, err)
	}

	if info.IsDir() {
		return "", fmt.Errorf("%s is a directory; use list_directory", a.Path)
	}

	f, err := os.Open(a.Path)
	if err != nil {
		return "", fmt.Errorf("cannot open %s: %w", a.Path, err)
	}
	defer f.Close()

	buf := make([]byte, MaxReadBytes)
	n, _ := f.Read(buf)

	// Plain text under a document's ending is still plain text.
	if notText := !readsAsText(buf[:n]); readsAsDocument(a.Path) && (notText || strings.EqualFold(filepath.Ext(a.Path), ".rtf")) {
		doc, err := t.documents().textOf(ctx, a.Path)
		if err != nil {
			return "", err
		}

		return cut(doc.whole()), nil
	} else if notText {
		return "", fmt.Errorf("%s is not a text file, so there is nothing in it to read as words", a.Path)
	}

	text := strings.ReplaceAll(string(buf[:n]), "\x00", "")

	if info.Size() > int64(n) {
		text += fmt.Sprintf("\n\n[truncated: showing %d of %d bytes]", n, info.Size())
	}

	return text, nil
}

/*
 * readsAsText reports bytes that are writing. A picture, an archive or a
 * program is full of NULs, or says what it is in how it begins; a log cut
 * short by a power failure has a run of them in the middle of good lines.
 * So it is text when what is left without the NULs reads as characters and
 * is not next to nothing. Text of two bytes a letter says so in its first
 * two.
 */
func readsAsText(b []byte) bool {
	if bytes.HasPrefix(b, []byte{0xff, 0xfe}) || bytes.HasPrefix(b, []byte{0xfe, 0xff}) {
		return true
	}

	for _, begins := range []string{"%PDF-", "PK\x03\x04", "\x89PNG", "\xff\xd8\xff", "GIF8", "\x7fELF", "MZ\x90", "\xd0\xcf\x11\xe0", "\x1f\x8b", "SQLite format 3\x00"} {
		if bytes.HasPrefix(b, []byte(begins)) {
			return false
		}
	}

	words := bytes.ReplaceAll(b, []byte{0}, nil)
	if len(words) == len(b) {
		return true
	}

	odd := 0

	for rest := words; len(rest) > 0; {
		r, size := utf8.DecodeRune(rest)
		if r == utf8.RuneError && size == 1 || r < ' ' && r != '\n' && r != '\r' && r != '\t' && r != 0x1b {
			odd++
		}

		rest = rest[size:]
	}

	return len(words)*64 >= len(b) && odd*50 <= len(words)
}

// ListDirectory lists what is in a directory.
type ListDirectory struct{}

func (ListDirectory) Name() string { return "list_directory" }

func (ListDirectory) Description() string {
	return "List the files and folders in a directory. Give an absolute path."
}

func (ListDirectory) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "Absolute path to the directory"}
		},
		"required": ["path"]
	}`)
}

func (ListDirectory) Risk() Risk { return Safe }

func (x ListDirectory) Summarize(raw json.RawMessage) string { return x.SummarizeIn(raw, "en") }

func (ListDirectory) SummarizeIn(raw json.RawMessage, lang string) string {
	var a struct {
		Path string `json:"path"`
	}
	argsOf(raw, &a)

	return Say(lang, "List ", "Списък на съдържанието на ") + a.Path
}

// MaxEntries caps a listing. A home directory or node_modules can hold tens of
// thousands of entries, which is context exhausted for no benefit.
const MaxEntries = 300

func (ListDirectory) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct {
		Path string `json:"path"`
	}

	if err := argsOf(raw, &a); err != nil {
		return "", err
	}

	a.Path = meantPath(a.Path)

	entries, err := os.ReadDir(a.Path)
	if err != nil {
		return "", fmt.Errorf("cannot list %s: %w", a.Path, err)
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir() != entries[j].IsDir() {
			return entries[i].IsDir()
		}

		return entries[i].Name() < entries[j].Name()
	})

	total := len(entries)

	if len(entries) > MaxEntries {
		entries = entries[:MaxEntries]
	}

	var b strings.Builder

	for _, e := range entries {
		if e.IsDir() {
			fmt.Fprintf(&b, "%s/\n", e.Name())

			continue
		}

		// Names are listed even when sensitive; knowing a .env exists is not
		// the same as reading it, and hiding it would make the brain describe
		// a directory that does not match what the user sees.
		size := int64(0)
		if info, err := e.Info(); err == nil {
			size = info.Size()
		}

		fmt.Fprintf(&b, "%s  (%d bytes)\n", e.Name(), size)
	}

	if total > MaxEntries {
		fmt.Fprintf(&b, "\n[%d of %d entries shown]", MaxEntries, total)
	}

	if total == 0 {
		return "(empty directory)", nil
	}

	return b.String(), nil
}

// WriteFile writes a file.
//
// Mutating: this changes the machine, so it always stops for approval, and the
// summary shows the path and size so the person approving knows the scale of
// what they are allowing.
type WriteFile struct{}

func (WriteFile) Name() string { return "write_file" }

func (WriteFile) Description() string {
	return "Write text to a file, creating or replacing it. Requires the owner's approval."
}

func (WriteFile) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "Absolute path to write"},
			"content": {"type": "string", "description": "The full contents of the file"}
		},
		"required": ["path", "content"]
	}`)
}

func (WriteFile) Risk() Risk { return Mutating }

func (x WriteFile) Summarize(raw json.RawMessage) string { return x.SummarizeIn(raw, "en") }

func (WriteFile) SummarizeIn(raw json.RawMessage, lang string) string {
	var a struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	argsOf(raw, &a)

	action := Say(lang, "Create", "Създаване на")
	if _, err := os.Stat(a.Path); err == nil {
		// Overwriting is a different decision from creating, and the person
		// approving needs to know which one they are agreeing to.
		action = Say(lang, "OVERWRITE", "ПРЕЗАПИСВАНЕ на")
	}

	return fmt.Sprintf(Say(lang, "%s %s (%d bytes)", "%s %s (%d байта)"), action, a.Path, len(a.Content))
}

func (WriteFile) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var a struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}

	if err := argsOf(raw, &a); err != nil {
		return "", err
	}

	// Writing to a credentials path is as bad as reading one: it could replace
	// an ssh key or a .env with content the model chose.
	if err := GuardSensitive(ctx, a.Path); err != nil {
		return "", err
	}

	if !filepath.IsAbs(a.Path) {
		return "", fmt.Errorf("give an absolute path, not %q", a.Path)
	}

	if err := os.MkdirAll(filepath.Dir(a.Path), 0o755); err != nil {
		return "", fmt.Errorf("cannot create the folder for %s: %w", a.Path, err)
	}

	// What was there before, so "put it back" has something to put back.
	undo.Keep(Root, a.Path, "written")

	if err := os.WriteFile(a.Path, []byte(a.Content), 0o644); err != nil {
		return "", fmt.Errorf("cannot write %s: %w", a.Path, err)
	}

	return fmt.Sprintf("Wrote %d bytes to %s", len(a.Content), a.Path), nil
}
