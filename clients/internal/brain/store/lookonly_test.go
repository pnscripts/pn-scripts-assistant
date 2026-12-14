package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Review 11: a brain in use is copied to be looked at in the program's
// own cache folder, never the system's temporary one, and the copy goes.
func TestALookCopiesIntoTheProgramsOwnFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brain")
	os.MkdirAll(dir, 0o700)

	live, err := Open(filepath.Join(dir, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()

	conv, _ := live.NewConversation("x")
	live.AddMessage(conv, "user", "", "", "in the write-ahead file")

	look, err := OpenToLook(filepath.Join(dir, "brain.sqlite"), nil)
	if err != nil {
		t.Fatal(err)
	}

	if look.scratch == "" || !strings.HasPrefix(look.scratch, LookFolder()) {
		t.Errorf("copied to %q, want under %q", look.scratch, LookFolder())
	}

	var n int
	look.SQL().QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&n)

	if n != 1 {
		t.Errorf("the copy holds %d messages", n)
	}

	look.Close()

	if left, _ := filepath.Glob(filepath.Join(LookFolder(), "pn-look-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}
