package brain

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

/*
 * TestOnlyChangeConfigWritesTheSettings holds the rule of 1.6.0's
 * "Route unlocked config saves through ChangeConfig": while the program
 * runs, the brain's settings are changed and saved in one place,
 * changeConfigLocked, under b.mu. A new handler that writes b.Cfg.X and
 * saves, takes &b.Cfg, calls a changing method on it, or saves any settings
 * value it copied, fails here with the file and the function, and is
 * written as b.ChangeConfig(func(cfg *config.Config) { ... }) instead.
 *
 * The few saves that are not the running brain's settings are listed below
 * by file, function and what they save; a listed one that is gone fails too,
 * so the list cannot hold an exception nobody needs any more.
 */
func TestOnlyChangeConfigWritesTheSettings(t *testing.T) {
	module := moduleRoot(t)

	allowed := map[string]string{
		// The one place.
		"internal/brain/brain/profiles.go changeConfigLocked: saves cfg":     "the locked write itself",
		"internal/brain/brain/profiles.go changeConfigLocked: assigns b.Cfg": "the locked write itself",
		"cmd/pn-scripts-assistant/main.go runApp: saves cfg":                 "setup finished, before any brain exists",
		"internal/brain/server/paired.go handleUnpair: saves t":              "the tunnel's own file, not the settings",
		"internal/brain/server/tunnel.go handleTunnelSetup: saves t":         "the tunnel's own file, not the settings",
		"internal/brain/server/tunnel.go handleTunnelAdd: saves t":           "the tunnel's own file, not the settings",
		"internal/brain/server/tunnel.go handleTunnelConfig: saves t":        "the tunnel's own file, not the settings",
		"internal/brain/server/tunnel.go handleTunnelRemove: saves t":        "the tunnel's own file, not the settings",
	}

	found := settingsWrites(t, module)

	seen := map[string]bool{}

	var wrong []string

	for _, f := range found {
		key := f.file + " " + f.fn + ": " + f.what
		seen[key] = true

		if _, ok := allowed[key]; !ok {
			wrong = append(wrong, f.file+":"+strconv.Itoa(f.line)+" in "+f.fn+": "+f.what)
		}
	}

	sort.Strings(wrong)

	for _, w := range wrong {
		t.Errorf("%s: change the settings with b.ChangeConfig (or ChangeConfigChecked), "+
			"never by writing or saving them in place", w)
	}

	for key, why := range allowed {
		if !seen[key] {
			t.Errorf("the exception %q (%s) is not in the code any more: take it off the list", key, why)
		}
	}
}

// The scan finds every kind of write it is there to find, so a rule that
// stopped matching cannot pass the test above by finding nothing.
func TestTheSettingsScanFindsEveryKindOfWrite(t *testing.T) {
	dir := t.TempDir()

	src := `package x

import "pn-scripts-assistant/internal/brain/config"

type brainish struct{ Cfg config.Config; Root string }

type server struct{ brain *brainish }

func fieldThenSave(b *brainish) {
	b.Cfg.Name = "x"
	_ = b.Cfg.Save(b.Root)
}

func copyThenSave(s *server) {
	cfg := s.brain.Cfg
	cfg.Owner = "y"
	_ = cfg.Save(s.brain.Root)
}

func pointer(s *server) {
	c := &s.brain.Cfg
	_ = c
}

func secret(b *brainish) { b.Cfg.TypeSecret("MAIL_PASSWORD", "z") }

func whole(b *brainish, c config.Config) { b.Cfg = c }

func packageSave() { _ = config.Save("root") }
`

	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}

	got := map[string]bool{}
	for _, f := range settingsWrites(t, dir) {
		got[f.fn+": "+f.what] = true
	}

	for _, want := range []string{
		"fieldThenSave: assigns b.Cfg.Name",
		"fieldThenSave: saves b.Cfg",
		"copyThenSave: saves cfg",
		"pointer: takes &s.brain.Cfg",
		"secret: changes b.Cfg.TypeSecret",
		"whole: assigns b.Cfg",
	} {
		if !got[want] {
			t.Errorf("the scan missed %q; it found %v", want, got)
		}
	}

	if got["packageSave: saves config"] {
		t.Error("a package's own Save function was taken for saving a settings value")
	}
}

type settingsWrite struct {
	file, fn, what string
	line           int
}

// settingsWrites reads every Go file under root that is not a test, the
// settings package itself or the git-excluded UI harness.
func settingsWrites(t *testing.T, root string) []settingsWrite {
	t.Helper()

	changing := pointerMethodsOfConfig(t)

	var out []settingsWrite

	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)

		if d.IsDir() {
			switch d.Name() {
			case "testdata", "vendor", "node_modules", "zzui", ".git":
				return filepath.SkipDir
			}

			if rel == "internal/brain/config" {
				return filepath.SkipDir
			}

			return nil
		}

		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}

		fset := token.NewFileSet()

		file, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}

		imported := map[string]bool{}

		for _, imp := range file.Imports {
			name := path.Base(strings.Trim(imp.Path.Value, `"`))
			if imp.Name != nil {
				name = imp.Name.Name
			}

			imported[name] = true
		}

		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}

			note := func(n ast.Node, what string) {
				out = append(out, settingsWrite{file: rel, fn: fn.Name.Name, what: what,
					line: fset.Position(n.Pos()).Line})
			}

			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.AssignStmt:
					for _, lhs := range n.Lhs {
						if throughCfg(lhs) {
							note(n, "assigns "+types.ExprString(lhs))
						}
					}

				case *ast.IncDecStmt:
					if throughCfg(n.X) {
						note(n, "assigns "+types.ExprString(n.X))
					}

				case *ast.UnaryExpr:
					if n.Op == token.AND && throughCfg(n.X) {
						note(n, "takes &"+types.ExprString(n.X))
					}

				case *ast.CallExpr:
					sel, ok := n.Fun.(*ast.SelectorExpr)
					if !ok {
						break
					}

					if id, isIdent := sel.X.(*ast.Ident); isIdent && imported[id.Name] {
						break
					}

					switch {
					case sel.Sel.Name == "Save":
						note(n, "saves "+types.ExprString(sel.X))
					case changing[sel.Sel.Name] && throughCfg(sel.X):
						note(n, "changes "+types.ExprString(sel))
					}
				}

				return true
			})
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// throughCfg is whether an expression reaches a field named Cfg: b.Cfg,
// s.brain.Cfg.Name, b.Cfg.Extras[0].
func throughCfg(e ast.Expr) bool {
	for {
		switch x := e.(type) {
		case *ast.SelectorExpr:
			if x.Sel.Name == "Cfg" {
				return true
			}

			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		default:
			return false
		}
	}
}

// pointerMethodsOfConfig names the methods that change a config.Config
// (pointer receivers), read from the settings package, so a new one is
// covered without changing this test.
func pointerMethodsOfConfig(t *testing.T) map[string]bool {
	t.Helper()

	out := map[string]bool{"TypeSecret": true}

	dir := filepath.Join(moduleRoot(t), "internal", "brain", "config")

	fset := token.NewFileSet()

	pkgs, err := parser.ParseDir(fset, dir, func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv == nil || len(fn.Recv.List) != 1 {
					continue
				}

				if star, ok := fn.Recv.List[0].Type.(*ast.StarExpr); ok {
					if id, ok := star.X.(*ast.Ident); ok && id.Name == "Config" {
						out[fn.Name.Name] = true
					}
				}
			}
		}
	}

	if len(out) < 2 {
		t.Fatalf("no changing methods of config.Config found in %s", dir)
	}

	return out
}

// moduleRoot is the folder with go.mod above this package.
func moduleRoot(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}

		up := filepath.Dir(dir)
		if up == dir {
			t.Fatal("no go.mod above this package")
		}

		dir = up
	}
}
