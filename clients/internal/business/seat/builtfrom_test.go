package seat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

/*
 * notReadHere is what is wrong with a file beside the Go files: the guard
 * above reads imports, and the go tool also builds in assembly, objects and C
 * that have none (G11 of the review of 2.0.2). Only what it does not build is
 * let by, so a kind nobody thought of is a fault too.
 */
func notReadHere(path string) string {
	name := filepath.Base(path)

	if strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".md") || name == "LICENSE" {
		return ""
	}

	return path + " is no Go file and no document: what it reaches cannot be read from its imports"
}

// Business, and the one package of the core it may use, are built from Go
// files alone, and each of those says what it reaches.
func TestBusinessIsBuiltOnlyFromFilesTheGuardReads(t *testing.T) {
	account := filepath.Join("..", "..", "account")

	for _, root := range []string{"..", account} {
		read := 0

		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}

			if fault := notReadHere(path); fault != "" {
				t.Error(fault)
			}

			if root != account || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}

			read++

			faults, err := importFaults(path, nil)
			for _, fault := range faults {
				// It reads the account's own files line by line.
				if !strings.HasSuffix(fault, `imports "bufio"`) {
					t.Error(fault)
				}
			}

			return err
		})
		if err != nil {
			t.Fatal(err)
		}

		if root == account && read < 4 {
			t.Errorf("only %d files of the account package were read", read)
		}
	}

	for _, planted := range []string{"socket_amd64.s", "blob_linux_amd64.syso", "net.c", "net.h", "lib.a", "x.S", "payload"} {
		if notReadHere(filepath.Join("..", "office", planted)) == "" {
			t.Errorf("a planted %s is let by", planted)
		}
	}
}
