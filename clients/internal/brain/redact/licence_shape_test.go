package redact

import (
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
	sig := strings.Repeat("Qz7_x-", 14) + "Ab"

	if len(sig) != 86 {
		t.Fatalf("the test's signature is %d characters", len(sig))
	}

	key := "PNSB1." + payload + "." + sig

	wrapped := ""
	for i := 0; i < len(key); i += 64 {
		wrapped += key[i:min(len(key), i+64)] + "\r\n"
	}

	spaced := "PNSB1 . " + payload[:40] + " " + payload[40:] + " .\n  " + sig[:30] + "\t" + sig[30:]

	for name, text := range map[string]string{
		"in one piece": "Here is the key: " + key + " and that is all.",
		"wrapped":      "Key:\n" + wrapped + "Thanks.",
		"with spaces":  "the licence " + spaced + " (from the invoice)",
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
