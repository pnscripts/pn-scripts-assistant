package protect

import (
	"os"
	"path/filepath"
	"testing"
)

/*
 * The knowledge folder inside the brain's own folder is where its person
 * puts documents for it to read (the Documents screen keeps dropped files
 * there): reading one is not a question about the brain's own secrets.
 * Everything else in the brain's folder still is, and so is a key file
 * someone put in the knowledge folder.
 */
func TestTheKnowledgeFolderIsNotTheBrainsSecrets(t *testing.T) {
	root := fresh(t)

	if _, ask := Ask(filepath.Join(root, "knowledge", "Договори", "Договор.pdf")); ask {
		t.Error("a document in the knowledge folder was asked about")
	}

	for _, path := range []string{
		filepath.Join(root, "brain.sqlite"),
		filepath.Join(root, "brain.conf"),
		filepath.Join(root, "knowledge-old", "x.txt"),
		filepath.Join(root, "knowledge", ".env"),
		filepath.Join(root, "knowledge", ".ssh", "id_rsa"),
		// Back out of the knowledge folder (review, 06.12.2026).
		root + "/knowledge/../vault.json",
		root + "/knowledge/../brain.sqlite-wal",
		root + "/knowledge/./../appearance.json",
		root + "/knowledge/sub/../../vault.json",
	} {
		if _, ask := Ask(path); !ask {
			t.Errorf("%s was not asked about", path)
		}
	}
}

// A brain on Windows names its folder with backslashes: still its own.
func TestTheBrainsFolderWithBackslashes(t *testing.T) {
	fresh(t)
	OwnFolder(`C:\Users\Alex\PN Brain`)

	if _, ask := Ask(`C:\Users\Alex\PN Brain\brain.sqlite`); !ask {
		t.Error("the brain's database on Windows was not asked about")
	}

	if _, ask := Ask(`C:\Users\Alex\PN Brain\anything\else.txt`); !ask {
		t.Error("a file in the brain's folder on Windows was not asked about")
	}

	if _, ask := Ask(`C:\Users\Alex\PN Brain\knowledge\..\vault.json`); !ask {
		t.Error("backing out of the knowledge folder on Windows was not asked about")
	}

	if _, ask := Ask(`C:\Users\Alex\PN Brain\knowledge\offer.docx`); ask {
		t.Error("a document in the knowledge folder on Windows was asked about")
	}
}

// Cleaning a path must not take away what a rule looks for: a relative
// path keeps the folder it names (review pass 2, 06.12.2026).
func TestARelativePathIsStillAskedAbout(t *testing.T) {
	fresh(t)

	for _, path := range []string{
		"./.ssh/config",
		"a/../.ssh/config",
		"./.kube/config",
		"./.mozilla/firefox/p/places.sqlite",
		"cat x/../.aws/config",
		".ssh/id_rsa",
	} {
		if _, ask := Ask(path); !ask {
			t.Errorf("%q was not asked about", path)
		}
	}
}

// A link to the knowledge folder is asked about no more than the folder is
// (review of 2.0.2, H2); one to the brain's own folder still is.
func TestALinkToTheKnowledgeFolderIsNotAskedAbout(t *testing.T) {
	root := fresh(t)
	at := t.TempDir()

	for _, name := range []string{"knowledge", "goals", "vault"} {
		os.MkdirAll(filepath.Join(root, name), 0o755)

		if err := os.Symlink(filepath.Join(root, name), filepath.Join(at, name)); err != nil {
			t.Skip("no links here:", err)
		}

		_, folder := Ask(filepath.Join(root, name))
		_, link := Ask(filepath.Join(at, name))

		if want := name == "vault"; folder != want || link != want {
			t.Errorf("%s: the folder asked about %v, a link to it %v, want %v", name, folder, link, want)
		}
	}
}
