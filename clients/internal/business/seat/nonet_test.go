package seat

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

/*
 * Business contacts nobody: an office is a folder, a licence is checked
 * with a key compiled in. No package of it imports anything that can
 * reach a network, and none starts another program.
 */
func TestNoBusinessPackageCanReachANetwork(t *testing.T) {
	never := []string{"net", "net/http", "net/rpc", "net/smtp", "net/url", "os/exec", "syscall", "crypto/tls", "plugin"}

	root := filepath.Join("..")

	packages := 0

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}

		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}

		packages++

		if !strings.HasSuffix(path, "_test.go") {
			faults, err := importFaults(path, nil)
			if err != nil {
				return err
			}

			for _, fault := range faults {
				if !strings.Contains(fault, "imports") {
					t.Error(fault)
				}
			}
		}

		for _, imp := range file.Imports {
			name, _ := strconv.Unquote(imp.Path.Value)

			// Three files name a few things of syscall and nothing else of
			// it (held below): the flag that makes an open refuse a link
			// and the two errors that say it did; and which folder a path
			// is on its disk (folderID), read from a stat or from a handle
			// opened for nothing but that.
			if allowed, held := syscallHeld[filepath.ToSlash(path)]; name == "syscall" && held {
				onlyThese(t, path, allowed)

				continue
			}

			// A file that is shipped imports only what is named below.
			if !strings.HasSuffix(path, "_test.go") && !businessMayImport[name] &&
				!strings.HasPrefix(name, "pn-scripts-assistant/internal/business/") {
				t.Errorf("%s imports %q, which nobody has decided a Business package may", path, name)
			}

			for _, bad := range never {
				if name == bad || strings.HasPrefix(name, bad+"/") {
					t.Errorf("%s imports %q", path, name)
				}
			}

			// And nothing of the core but the tests' own scratch account.
			if strings.HasPrefix(name, "pn-scripts-assistant/") && !strings.HasPrefix(name, "pn-scripts-assistant/internal/business/") &&
				name != "pn-scripts-assistant/internal/account" {
				t.Errorf("%s imports %q: the Business packages need nothing of the core", path, name)
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if packages < 12 {
		t.Fatalf("only %d files were looked at: the walk is in the wrong place", packages)
	}
}

// syscallHeld is every file that may import syscall, with the names of
// it each is there for.
var syscallHeld = map[string]map[string]bool{
	"../office/nofollow_unix.go": {"O_NOFOLLOW": true, "ELOOP": true, "EMLINK": true},
	"../seat/folderid_unix.go":   {"Stat_t": true},
	"../seat/folderid_windows.go": {
		"UTF16PtrFromString": true, "CreateFile": true, "CloseHandle": true, "GetFileInformationByHandle": true, "ByHandleFileInformation": true,
		"FILE_SHARE_READ": true, "FILE_SHARE_WRITE": true, "FILE_SHARE_DELETE": true, "OPEN_EXISTING": true, "FILE_FLAG_BACKUP_SEMANTICS": true,
		"FILE_ATTRIBUTE_DIRECTORY": true,
	},
}

// onlyThese holds a file that imports syscall to the names it is there
// for: nothing of syscall that opens a socket or starts a program is
// named in it.
func onlyThese(t *testing.T, path string, allowed map[string]bool) {
	t.Helper()

	faults, err := syscallFaults(path, nil, allowed)
	if err != nil {
		t.Fatal(err)
	}

	for _, fault := range faults {
		t.Error(fault)
	}
}

// syscallFaults is what is wrong with how a file that may import syscall
// uses it. src is the file's text, or nil to read it from path.
func syscallFaults(path string, src any, allowed map[string]bool) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
	if err != nil {
		return nil, err
	}

	var faults []string

	// Only under its own name: a second import with another name, a dot
	// import or a blank one would put the rest of syscall out of sight of
	// the look below, which reads names written "syscall.X".
	for _, imp := range file.Imports {
		if name, _ := strconv.Unquote(imp.Path.Value); name == "syscall" && imp.Name != nil {
			faults = append(faults, fmt.Sprintf("%s imports syscall as %q: only under its own name in a file that may use a few names of it", path, imp.Name.Name))
		}
	}

	named := 0

	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}

		if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "syscall" {
			named++

			if !allowed[sel.Sel.Name] {
				faults = append(faults, fmt.Sprintf("%s uses syscall.%s: only %v are meant to be here", path, sel.Sel.Name, allowed))
			}
		}

		return true
	})

	if named == 0 {
		faults = append(faults, fmt.Sprintf("%s imports syscall and names nothing of it", path))
	}

	return faults, nil
}

/*
 * businessMayImport is everything of the standard library a shipped
 * Business file imports today. None of it opens a socket or starts a
 * program by itself (os can, through two names importFaults refuses;
 * syscall is held file by file above). A new import fails the guard until
 * somebody reads what it can reach and adds it here.
 */
var businessMayImport = map[string]bool{
	"bytes": true, "crypto/ed25519": true, "crypto/rand": true, "crypto/sha256": true,
	"encoding/base32": true, "encoding/base64": true, "encoding/csv": true, "encoding/hex": true,
	"encoding/json": true, "errors": true, "fmt": true, "io": true, "io/fs": true, "os": true,
	"os/user": true, "path/filepath": true, "regexp": true, "runtime": true, "sort": true,
	"strconv": true, "strings": true, "sync": true, "sync/atomic": true, "syscall": true,
	"time": true, "unicode": true, "unicode/utf8": true,

	// Asked one thing only, whether this is a test binary: a key made
	// for tests is trusted nowhere else (licence).
	"testing": true,

	// The guard that keeps a test away from the real account's files,
	// and the only package of the core Business may name.
	"pn-scripts-assistant/internal/account": true,
}

/*
 * importFaults is what a shipped Business file does that nobody decided
 * it may: an import that is not in businessMayImport or of Business
 * itself, and the two names of package os that reach another program
 * (StartProcess starts one without os/exec, FindProcess takes hold of
 * one), under whatever name os was imported.
 */
func importFaults(path string, src any) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
	if err != nil {
		return nil, err
	}

	var faults []string

	for _, imp := range file.Imports {
		name, _ := strconv.Unquote(imp.Path.Value)

		if !businessMayImport[name] && !strings.HasPrefix(name, "pn-scripts-assistant/internal/business/") {
			faults = append(faults, fmt.Sprintf("%s imports %q", path, name))
		}
	}

	// By the name alone, wherever it stands: a file that has its own
	// StartProcess is asked to call it something else.
	ast.Inspect(file, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && (id.Name == "StartProcess" || id.Name == "FindProcess") {
			faults = append(faults, fmt.Sprintf("%s uses %s, which reaches another program", path, id.Name))
		}

		return true
	})

	return faults, nil
}
