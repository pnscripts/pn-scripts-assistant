package environs

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Asking Go which version it is must not make it download another one, which
// it does in a folder whose go.mod names a newer toolchain.
func TestAskingGoItsVersionDownloadsNoOther(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}

	t.Setenv("GOTOOLCHAIN", "auto")

	standIn := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(standIn, []byte("#!/bin/sh\n[ \"$GOTOOLCHAIN\" = local ] && echo go1.26.6 || echo go9.9.9\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	if got := versionOf(context.Background(), standIn, []string{"version"}); got != "1.26.6" {
		t.Errorf("asked its version, Go may fetch another: %s", got)
	}
}
