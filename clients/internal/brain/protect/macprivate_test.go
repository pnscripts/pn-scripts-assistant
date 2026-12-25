package protect

import "testing"

/*
 * F4 of the review of 2.0.2: on macOS /var, /tmp and /etc are links into
 * /private, so followed to where they lead every temporary file is under a
 * folder called "private", and a person's own rule with that word asked about
 * all of them. The system's own word is left out; a person's is not.
 */
func TestTheSystemsOwnPrivateFolderIsNotAPersonsWord(t *testing.T) {
	for _, c := range []struct {
		system, path, rule string
		want               bool
	}{
		{"darwin", "/private/var/folders/a/t/x.txt", "private", false},
		{"darwin", "/private/tmp/x.txt", "private", false},
		{"darwin", "/private/etc/hosts", "private/", false},
		{"darwin", "/private/tmp", "private", false},

		// Their own folder of that name, wherever it is.
		{"darwin", "/private/tmp/private/x.txt", "private", true},
		{"darwin", "/users/ana/private/x.txt", "private", true},
		{"darwin", "/private/notes.txt", "private", true},
		{"darwin", "/private/tmpfiles/x", "private", true},

		// A rule that names the system's folder means it.
		{"darwin", "/private/tmp/x.txt", "/private/tmp", true},
		{"darwin", "/private/tmp/x.txt", "/private", true},

		// Any other word still finds what is there.
		{"darwin", "/private/tmp/offers/x.txt", "offers", true},
		{"darwin", "/private/tmp/offers/x.txt", "/tmp/offers", true},

		// Elsewhere /private is a folder somebody made.
		{"linux", "/private/tmp/x.txt", "private", true},
		{"windows", "/private/tmp/x.txt", "private", true},
	} {
		if got := holdsWord(c.system, c.path, c.rule); got != c.want {
			t.Errorf("%s: %q under the rule %q: %v, want %v", c.system, c.path, c.rule, got, c.want)
		}
	}
}
