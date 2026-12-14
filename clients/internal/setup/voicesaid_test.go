package setup

import "testing"

// "It can speak · robot" said nothing a person could use (owner 15.12.2026):
// the note names the voice in plain words.
func TestTheSpeakingNoteSaysWhichVoiceInPlainWords(t *testing.T) {
	for kind, want := range map[string]string{
		"robot": "with the built-in synthetic voice",
		"man":   "with a man's voice",
		"woman": "with a woman's voice",
		"Irina": "with the Irina voice",
		"":      "with the built-in synthetic voice",
	} {
		if got := voiceSaid(kind); got != want {
			t.Errorf("%q: %q, want %q", kind, got, want)
		}
	}
}
