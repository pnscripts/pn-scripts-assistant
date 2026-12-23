package askclaude

import (
	"strings"
	"testing"
)

/*
 * Claude Code installed with npm is a batch file on Windows (claude.cmd),
 * and a batch file is started only with words cmd.exe reads as written
 * (sandbox, batch.go; advisory sweep, 2.0.2). The fixed words Claude Code
 * is asked with must stay such words, or asking Claude would be refused
 * there: the question itself goes in on standard input, never as a word.
 */
func TestClaudeCodesFixedWordsAreOnesABatchFileMayBeGiven(t *testing.T) {
	for _, model := range []string{"", "claude-opus-4-5", "sonnet"} {
		for i, word := range ClaudeCodeArgv(`C:\Users\Alex\AppData\Roaming\npm\claude.cmd`, model)[1:] {
			if strings.ContainsAny(word, "\"%!&|<>^\r\n\x00") {
				t.Errorf("word %d given to Claude Code has a mark cmd.exe acts on: %q", i+1, word)
			}
		}
	}
}
