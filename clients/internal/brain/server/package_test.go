package server

import (
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/storage"
)

// A brain the ordinary copy had under AppData can be moved to the home folder
// by the copy from the Store, on a computer with one drive too: "move it" is
// what the page says.
func TestTheStoresCopyOffersTheHomeFolderToABrainUnderAppData(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	one := storage.Drive{MountPoint: "/", Current: true}
	under, beside := filepath.Join(home, "AppData", "Local", "B"), filepath.Join(home, "B")

	if homeIsAMove(one, under) {
		t.Error("the ordinary copy is told to move")
	}

	defer account.PretendPackaged(true)()

	if !homeIsAMove(one, under) || homeIsAMove(one, beside) || !homeIsAMove(storage.Drive{}, beside) {
		t.Error("the home folder is offered to the wrong brain")
	}
}

// An answer that just fits is whole: the words about a cut take no room then.
func TestAReportThatFitsIsNotCut(t *testing.T) {
	room := longestLink - len(reportLink(""))

	if link := reportLink(strings.Repeat("a", room)); len(link) != longestLink || strings.HasSuffix(link, cutHere) {
		t.Errorf("%d characters, cut: %v", len(link), strings.HasSuffix(link, cutHere))
	}

	if link := reportLink(strings.Repeat("a", room+1)); len(link) > longestLink || !strings.HasSuffix(link, cutHere) {
		t.Errorf("one more: %d characters", len(link))
	}
}
