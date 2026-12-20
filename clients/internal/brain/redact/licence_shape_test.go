package redact

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

/*
 * A Business licence key is taken out by its shape (2.0.0, after its
 * review): wherever text is redacted, and before the program was ever
 * told the key, so one pasted into a conversation, a note or a command
 * never reaches a log, a record or an office's folder. As it is pasted:
 * in one piece, wrapped by a mail program, or with spaces in it.
 */
func TestALicenceKeyIsTakenOutByItsShape(t *testing.T) {
	payload := strings.Repeat("eyJ2IjoxLCJpZCI6IkItMjAyNy0wMDAxIiwia2lkIjoiazEi", 4) + "fQ"
	sig := strings.Repeat("Qz7_x-", 14) + "Aw" // ends as a signature can (sigEnd)

	if len(sig) != 86 {
		t.Fatalf("the test's signature is %d characters", len(sig))
	}

	key := "PNSB1." + payload + "." + sig

	wrapped := ""
	for i := 0; i < len(key); i += 64 {
		wrapped += key[i:min(len(key), i+64)] + "\r\n"
	}

	// Quoted in a reply: every line wrapped, indented and marked.
	quoted := "PNSB1.\n> " + payload[:40] + " \n>   " + payload[40:] + "\n> .\n\t" + sig[:30] + "\r\n> " + sig[30:]

	for name, text := range map[string]string{
		"in one piece": "Here is the key: " + key + " and that is all.",
		"wrapped":      "Key:\n" + wrapped + "Thanks.",
		"quoted":       "the licence " + quoted + " (from the invoice)",
		"in json":      `{"licence":"` + key + `","name":"Example"}`,
	} {
		got := Text(text)

		for _, part := range []string{payload[:30], payload[len(payload)-30:], sig[:20], sig[len(sig)-20:]} {
			if strings.Contains(strings.Join(strings.Fields(got), ""), part) {
				t.Errorf("%s: a part of the key is still there: %q", name, got)

				break
			}
		}

		if !strings.Contains(got, Mark) {
			t.Errorf("%s: nothing was marked: %q", name, got)
		}
	}

	// What is around it stays, and what is not a key is left alone.
	if got := Text("Here is the key: " + key + " and that is all."); !strings.HasPrefix(got, "Here is the key: ") || !strings.HasSuffix(got, " and that is all.") {
		t.Errorf("the words around the key: %q", got)
	}

	for _, plain := range []string{"The form PNSB1 is the first one.", "PNSB1.short.short", "see PNSB1. It begins every key"} {
		if got := Text(plain); got != plain {
			t.Errorf("%q was changed to %q", plain, got)
		}
	}
}

/*
 * White space inside a key is a line wrap and nothing else (the second
 * review of 2.0.0): a new line with spaces or a quote mark around it.
 * A plain space between words is where a key ends, so the words after a
 * key that was cut short, or after the first letters of one in a
 * sentence, are left as they are.
 */
func TestTheWordsAfterACutKeyAreNotEaten(t *testing.T) {
	payload := strings.Repeat("eyJ2IjoxLCJpZCI6IkItMjAyNy0wMDAxIiwia2lkIjoiazEi", 4) + "fQ"
	sig := strings.Repeat("Qz7_x-", 14) + "Aw" // ends as a signature can (sigEnd)

	// A key whose signature was cut at 60 characters, then a new line and
	// a sentence.
	const sentence = "The quick brown fox jumps over the lazy dog and then walks home, slowly."

	cut := "PNSB1." + payload + "." + sig[:60]

	got := Text("Key: " + cut + "\n" + sentence)
	if !strings.HasSuffix(got, "\n"+sentence) {
		t.Errorf("the sentence after a cut key was eaten: %q", got)
	}

	if strings.Contains(got, payload[:30]) || strings.Contains(got, sig[:20]) || !strings.Contains(got, Mark) {
		t.Errorf("the cut key itself is still there: %q", got)
	}

	// The first letters of a key in a sentence, and then prose.
	prose := "The key begins with PNSB1.eyJ and then goes on for a long while with many words and no comma at all until its full stop. " +
		"After the stop come the eighty six characters of a signature which nobody should ever type by hand or read out loud to anybody else in the office at all"

	if got := Text(prose); got != prose {
		t.Errorf("prose that names the form of a key was changed:\n%q", got)
	}

	// Words on the next line after a whole key stay too.
	whole := "PNSB1." + payload + "." + sig

	if got := Text(whole + "\nThanks, Vera"); got != Mark+"\nThanks, Vera" {
		t.Errorf("after a whole key: %q", got)
	}

	// A plain space is not part of a key.
	spaced := "PNSB1." + payload[:60] + " " + payload[60:] + "." + sig

	if got := Text("see " + spaced + " and more"); !strings.HasSuffix(got, " and more") {
		t.Errorf("the words after: %q", got)
	}
}

/*
 * The third review of 2.0.0: a key cut short and then wrapped words. A
 * wrapped piece of a key is a whole run of key characters ending at a
 * line end or at the key's end, never the first letters of a word on the
 * next line.
 */
func TestACutKeyDoesNotEatTheNextLinesWords(t *testing.T) {
	payload := strings.Repeat("eyJ2IjoxLCJpZCI6IkItMjAyNy0wMDAxIiwia2lkIjoiazEi", 4) + "fQ"
	sig := strings.Repeat("Qz7_x-", 14) + "Aw" // ends as a signature can (sigEnd)
	head := "PNSB1." + payload + "."

	// The reviewer's example: cut at 80, then a greeting and a name.
	if got := Text(head + sig[:80] + "\nRegards,\nAnn"); got != Mark+"\nRegards,\nAnn" {
		t.Errorf("cut at 80: %q", got)
	}

	// Cut at 10, then one word on each line.
	words := "\nRegards\nfrom\nthe\noffice\nof\nExample\nLtd\nand\nall\nof\nus\nhere\ntoday"
	if got := Text(head + sig[:10] + words); got != Mark+words {
		t.Errorf("cut at 10: %q", got)
	}

	// Whole and wrapped at a line end, then words: the key, and the words.
	if got := Text(head + sig[:40] + "\n" + sig[40:] + "\nRegards, Ann"); got != Mark+"\nRegards, Ann" {
		t.Errorf("wrapped whole: %q", got)
	}
}

/*
 * The fourth review of 2.0.0: a key cut short, then on the next line a
 * word of exactly the missing length and a comma. The word stays, as the
 * comment on licences says: it cannot end a signature (an ed25519
 * signature in base64url ends in A, Q, g or w).
 */
func TestACutKeyLeavesAWordOfTheMissingLength(t *testing.T) {
	payload := strings.Repeat("eyJ2IjoxLCJpZCI6IkItMjAyNy0wMDAxIiwia2lkIjoiazEi", 4) + "fQ"
	sig := strings.Repeat("Qz7_x-", 14) + "Aw"
	head := "PNSB1." + payload + "."

	// Cut at 80: "Thanks" is the six characters missing.
	if got := Text(head + sig[:80] + "\nThanks,\nAnn"); got != Mark+"\nThanks,\nAnn" {
		t.Errorf("cut at 80, then a word of six: %q", got)
	}

	// Cut at 81, then "Hello." on a reply's quoted line.
	if got := Text(head + sig[:81] + "\n> Hello.\n> Ann"); got != Mark+"\n> Hello.\n> Ann" {
		t.Errorf("cut at 81, then a quoted word of five: %q", got)
	}

	// The same lengths, the real end of the key: still taken whole.
	for _, at := range []int{80, 81} {
		if got := Text(head + sig[:at] + "\n" + sig[at:] + ",\nAnn"); got != Mark+",\nAnn" {
			t.Errorf("wrapped at %d, then a comma: %q", at, got)
		}
	}
}

// Every signature a key is issued with ends in one of the four letters
// sigEnd names, and taken out wrapped at any place.
func TestEverySignatureEndsAsSigEndSays(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	head := "PNSB1." + strings.Repeat("eyJ2IjoxLCJpZCI6IkItMjAyNy0wMDAxIiwia2lkIjoiazEi", 4) + "fQ."

	for i := 0; i < 300; i++ {
		sig := base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte{byte(i), byte(i >> 8)}))
		if len(sig) != 86 || !sigEnd(sig[85]) {
			t.Fatalf("a signature %q (%d characters)", sig, len(sig))
		}

		at := 1 + i%85
		if got := Text(head + sig[:at] + "\n" + sig[at:] + ",\nAnn"); got != Mark+",\nAnn" {
			t.Fatalf("wrapped at %d: %q", at, got)
		}
	}
}
