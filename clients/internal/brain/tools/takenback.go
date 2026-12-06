package tools

import "encoding/json"

/*
 * Whether what a card asks for can be taken back afterwards.
 *
 * The approval card says so in a word (interface 2.0, 06.12.2026), because
 * "may I?" is a different question when the answer can be undone. Said only
 * when the program knows:
 *
 *   - "yes": a file this program writes or edits, whose previous version
 *     package undo keeps before the write ("put it back" restores it, or
 *     removes a file that did not exist before).
 *   - "no": anything that must be asked whatever has been allowed because it
 *     cannot be put back or is said in the owner's name (Consenting: a
 *     message sent, software installed or removed, a command that deletes),
 *     and anything that changes something by leaving this machine (Reaches):
 *     what reached somebody else cannot be called back from here. A read
 *     that reaches out (a page, a search) changes nothing and gets no word.
 *   - "": everything else. Nothing is claimed that the program has not made
 *     true itself.
 */

// Undone and NotUndone are the two answers of TakenBack; empty is "not known".
const (
	Undone    = "yes"
	NotUndone = "no"
)

// keptBeforeWriting are the tools that call undo.Keep before they write.
// TestEveryToolSaidToBeUndoneKeepsTheFileFirst holds the list to the code.
var keptBeforeWriting = map[string]bool{
	"write_file":     true,
	"edit_file":      true,
	"edit_document":  true,
	"write_document": true,
}

// TakenBack is whether this call can be taken back: Undone, NotUndone or "".
func TakenBack(t Tool, args json.RawMessage) string {
	if t == nil {
		return ""
	}

	// A read that reaches another machine changes nothing to take back:
	// only a call that changes something is "no" for reaching out.
	if ConsentFor(t, args) != "" || (Reaches(t, args) != "" && t.Risk() != Safe) {
		return NotUndone
	}

	if keptBeforeWriting[t.Name()] {
		return Undone
	}

	return ""
}

/*
 * KeptFile is the file a call of a tool that keeps the previous version
 * changes, as written in its arguments: the path each of them hands to
 * undo.Keep, so the record can find what was kept (the Memory screen's
 * "put it back"). Empty for every other tool.
 */
func KeptFile(t Tool, args json.RawMessage) string {
	if t == nil || !keptBeforeWriting[t.Name()] {
		return ""
	}

	var a struct {
		Path string `json:"path"`
	}

	if json.Unmarshal(args, &a) != nil {
		return ""
	}

	return a.Path
}
