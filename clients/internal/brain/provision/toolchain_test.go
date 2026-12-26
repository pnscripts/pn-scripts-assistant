package provision

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
)

// The same question from the recipes: no other Go is downloaded for it.
func TestARecipeAskingGoItsVersionDownloadsNoOther(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}

	t.Setenv("GOTOOLCHAIN", "auto")

	standIn := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(standIn, []byte("#!/bin/sh\n[ \"$GOTOOLCHAIN\" = local ] && echo go1.26.6 || echo go9.9.9\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	r := Recipe{VersionArgs: []string{"version"}, VersionPattern: regexp.MustCompile(`go(\d+\.\d+(?:\.\d+)?)`)}

	if got := r.versionOf(standIn); got != "1.26.6" {
		t.Errorf("asked its version, Go may fetch another: %s", got)
	}
}
