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

	// What may appear, why, and how many times.
	allowed := map[string]struct {
		why   string
		times int
	}{
		"internal/brain/brain/profiles.go changeConfigLocked: saves cfg":         {"the locked write itself", 1},
		"internal/brain/brain/profiles.go ChangeConfigForThisRun: saves cfg":     {"the locked write, kept for this run", 1},
		"internal/brain/brain/profiles.go takeConfig: changes b.Cfg.TakeChanges": {"the locked keep", 1},
		"cmd/pn-scripts-assistant/main.go setupIsDone: saves cfg":                {"setup finished, before the brain is built", 1},
		"cmd/pn-scripts-assistant/main.go runApp: names the settings file":       {"handed to setup before the brain is built", 1},
		"cmd/pn-scripts-assistant/main.go runSetup: names the settings file":     {"the setup command, its own process", 1},
		"cmd/pn-scripts-assistant/vault.go sealTheRest: names the settings file": {"sealed when the brain is opened, before it runs", 1},
		"internal/brain/brain/hearing.go itsOwnData: names the settings file":    {"only compares a path with it", 1},
		"internal/brain/brain/finding.go madeInABrain: names the settings file":  {"a name a ghost of the brain may hold, to fold it in; never writes it", 1},
		"internal/brain/copies/write.go Write: names the settings file":          {"copies it into a backup, never writes it", 2},
		"internal/brain/finder/inspect.go namesIn: names the settings file":      {"reads two names from a brain it found, never writes it", 1},
		"internal/brain/protect/protect.go var BuiltIn: names the settings file": {"a rule that protects it", 1},
		"internal/brain/server/paired.go handleUnpair: saves t":                  {"the tunnel's own file, not the settings", 1},
		"internal/brain/server/tunnel.go handleTunnelSetup: saves t":             {"the tunnel's own file, not the settings", 1},
		"internal/brain/server/tunnel.go handleTunnelAdd: saves t":               {"the tunnel's own file, not the settings", 1},
		"internal/brain/server/tunnel.go handleTunnelConfig: saves t":            {"the tunnel's own file, not the settings", 1},
		"internal/brain/server/tunnel.go handleTunnelRemove: saves t":            {"the tunnel's own file, not the settings", 1},
	}

	found := settingsWrites(t, module)

	seen := map[string]int{}

	var wrong []string

	for _, f := range found {
		key := f.file + " " + f.fn + ": " + f.what
		seen[key]++

		if allow, ok := allowed[key]; !ok || seen[key] > allow.times {
			wrong = append(wrong, f.file+":"+strconv.Itoa(f.line)+" in "+f.fn+": "+f.what)
		}
	}

	sort.Strings(wrong)

	for _, w := range wrong {
		t.Errorf("%s: change the settings with b.ChangeConfig (or ChangeConfigChecked), "+
			"never by writing or saving them in place", w)
	}

	for key, allow := range allowed {
		if seen[key] < allow.times {
			t.Errorf("the exception %q (%s) is in the code %d times, not %d: correct the list",
				key, allow.why, seen[key], allow.times)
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

func wholeInClosure(b *brainish, snap config.Config, change func(func(*config.Config))) {
	change(func(c *config.Config) { *c = snap })
}

func methodValue(b *brainish) func(string) error { return b.Cfg.Save }

func fileByName(root string) string { return config.Path(root) + config.FileName }

var later = func(b *brainish) { b.Cfg.Owner = "z" }

func staleKeep(snap config.Config, change func(func(*config.Config))) {
	change(func(c *config.Config) { c.TakeChanges(snap) })
}

func literal(root string) string { return root + "/" + "brain.conf" }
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
		"wholeInClosure: replaces the whole settings *c",
		"methodValue: saves b.Cfg",
		"fileByName: names the settings file",
		"var later: assigns b.Cfg.Owner",
		"staleKeep: changes c.TakeChanges",
		"literal: names the settings file",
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
			name, body := "", ast.Node(nil)

			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Body == nil {
					continue
				}

				name, body = d.Name.Name, d.Body

			case *ast.GenDecl:
				// Bodies of package-level values: var f = func() { ... }.
				for _, spec := range d.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok || len(vs.Values) == 0 {
						continue
					}

					out = append(out, scanBody(fset, rel, "var "+vs.Names[0].Name, vs, imported, changing)...)
				}

				continue
			}

			out = append(out, scanBody(fset, rel, name, body, imported, changing)...)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// scanBody notes every write of the settings inside one function or value.
func scanBody(fset *token.FileSet, file, fn string, body ast.Node, imported, changing map[string]bool) []settingsWrite {
	var out []settingsWrite

	note := func(n ast.Node, what string) {
		out = append(out, settingsWrite{file: file, fn: fn, what: what, line: fset.Position(n.Pos()).Line})
	}

	// Parameters of type *config.Config in function literals: the change
	// handed to ChangeConfig. Replacing all of it (*c = snap) brings back a
	// copy taken before the lock, the very thing the lock is there to stop.
	whole := map[string]bool{}

	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			for _, field := range n.Type.Params.List {
				if star, ok := field.Type.(*ast.StarExpr); ok && types.ExprString(star.X) == "config.Config" {
					for _, id := range field.Names {
						whole[id.Name] = true
					}
				}
			}

		case *ast.AssignStmt:
			for _, lhs := range n.Lhs {
				if throughCfg(lhs) {
					note(n, "assigns "+types.ExprString(lhs))
				}

				if star, ok := lhs.(*ast.StarExpr); ok {
					if id, ok := star.X.(*ast.Ident); ok && whole[id.Name] {
						note(n, "replaces the whole settings *"+id.Name)
					}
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

		case *ast.BasicLit:
			if n.Kind == token.STRING && strings.Trim(n.Value, "`\"") == "brain.conf" {
				note(n, "names the settings file")
			}

		case *ast.SelectorExpr:
			// The settings file by name: only setup and the seal may.
			if id, ok := n.X.(*ast.Ident); ok && id.Name == "config" && imported["config"] &&
				(n.Sel.Name == "Path" || n.Sel.Name == "FileName") {
				note(n, "names the settings file")
			}

			// A Save reached through Cfg, called or kept as a value.
			if n.Sel.Name == "Save" && throughCfg(n.X) {
				note(n, "saves "+types.ExprString(n.X))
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
			case sel.Sel.Name == "Save" && !throughCfg(sel.X):
				note(n, "saves "+types.ExprString(sel.X))
			// TakeChanges anywhere but the brain's keep: c.TakeChanges(snap)
			// in a change function writes a stale copy back like *c = snap.
			case changing[sel.Sel.Name] && (throughCfg(sel.X) || sel.Sel.Name == "TakeChanges"):
				note(n, "changes "+types.ExprString(sel))
			}
		}

		return true
	})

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
