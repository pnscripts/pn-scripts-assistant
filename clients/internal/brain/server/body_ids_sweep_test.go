package server

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/store"
)

// idFields are the names a request's body gives a thing of the assistant's
// own by. Not here: "path" and "folder", where a person names a place of
// their own, and the words of a text.
var idFields = map[string]bool{"id": true, "name": true, "key": true, "tool": true, "recipe": true, "template": true,
	"clone_of": true, "part": true, "colour": true, "seat": true, "kind": true, "source": true, "code": true, "lang": true,
	"language": true, "period": true, "state": true, "provider": true, "level": true, "sex": true, "client": true, "ref": true}

// notSwept are addresses that ask somebody over the network with what they
// are given, which a test does not.
var notSwept = map[string]string{
	"POST /api/pro/activate": "asks Freemius about the key",
}

/*
 * bodyIDs is which of those each address that changes something reads from
 * its body: read from the source, so an address added tomorrow is swept the
 * day it is registered.
 */
func bodyIDs(t *testing.T) map[string][]string { return bodyFields(t, idFields) }

// bodyFields is the same for fields of other names.
func bodyFields(t *testing.T, wanted map[string]bool) map[string][]string {
	t.Helper()

	files, _ := filepath.Glob("*.go")

	routes := map[string][]string{} // handler: patterns
	fields := map[string]map[string]bool{}

	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}

		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}

		ast.Inspect(parsed, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}

			on, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || on.Sel.Name != "HandleFunc" {
				return true
			}

			pattern, ok := call.Args[0].(*ast.BasicLit)
			handler, is := call.Args[1].(*ast.SelectorExpr)

			if ok && is {
				said, _ := strconv.Unquote(pattern.Value)
				routes[handler.Sel.Name] = append(routes[handler.Sel.Name], said)
			}

			return true
		})

		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}

			ast.Inspect(fn.Body, func(n ast.Node) bool {
				field, ok := n.(*ast.Field)
				if !ok || field.Tag == nil {
					return true
				}

				tag, _ := strconv.Unquote(field.Tag.Value)
				name, _, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ",")

				of := field.Type
				if p, ok := of.(*ast.StarExpr); ok {
					of = p.X
				}

				if text, ok := of.(*ast.Ident); ok && text.Name == "string" && wanted[name] {
					if fields[fn.Name.Name] == nil {
						fields[fn.Name.Name] = map[string]bool{}
					}

					fields[fn.Name.Name][name] = true
				}

				return true
			})
		}
	}

	out := map[string][]string{}

	for handler, names := range fields {
		for _, pattern := range routes[handler] {
			if strings.HasPrefix(pattern, "GET ") || notSwept[pattern] != "" {
				continue
			}

			for name := range names {
				out[pattern] = append(out[pattern], name)
			}

			sort.Strings(out[pattern])
		}
	}

	return out
}

/*
 * No name in the body of a request leads out of the brain's folder either
 * (review of 2.0.2, F20: the sweep of addresses covered only the ids in an
 * address). The same files with known words, the same three questions of
 * every answer, and nothing outside made, changed or removed.
 */
func TestNoIDInABodyLeadsOutOfTheBrainsFolder(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	base := t.TempDir()
	root := filepath.Join(base, "a", "b", "c", "brain")

	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}

	const words = "CANARY-9c4e-words-that-are-in-no-answer"

	var planted []string

	for dir := root; ; dir = filepath.Dir(dir) {
		for _, ending := range []string{"", ".txt", ".md", ".json", ".onnx", ".csv", ".zip"} {
			at := filepath.Join(dir, "canary"+ending)

			if err := os.WriteFile(at, []byte(words), 0o600); err != nil {
				t.Fatal(err)
			}

			planted = append(planted, at)
		}

		if dir == base {
			break
		}
	}

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	cfg := config.Default()
	cfg.Reach = config.ReachHere
	cfg.OllamaURL = "http://127.0.0.1:9"

	agreedTo(t, root)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	b := brain.New(db, cfg, root, filepath.Join(root, "brain.sqlite"), logger)

	t.Cleanup(func() {
		b.Jobs.StopAll()
		b.Jobs.Wait()
	})

	served := New(b, logger).Handler()
	before := outsideOf(t, base, root)

	ways := []string{"..", ".", "/", "\\", "~", "", "\x00", "con", "a\r\nb", "-1", strings.Repeat("../", 9) + "etc/passwd"}

	for _, name := range []string{"canary", "canary.txt"} {
		for up := 1; up <= 5; up++ {
			ways = append(ways, strings.Repeat("../", up)+name, strings.Repeat(`..\`, up)+name)
		}

		ways = append(ways, filepath.Join(base, name), filepath.Join(root, name), "x/../../"+name, "../"+name+"\x00.json")
	}

	part := regexp.MustCompile(`\{[^{}]*\}`)
	swept, refused := 0, 0
	addresses := bodyIDs(t)

	for pattern, names := range addresses {
		method, path, _ := strings.Cut(pattern, " ")
		path = part.ReplaceAllString(path, "1")

		for _, name := range names {
			for _, way := range ways {
				given := map[string]string{}
				for _, other := range names {
					given[other] = "1"
				}

				given[name] = way

				body, _ := json.Marshal(given)

				r := httptest.NewRequest(method, "http://127.0.0.1:8896"+path, strings.NewReader(string(body)))
				r.RemoteAddr = "127.0.0.1:5555"
				r.Header.Set(DeskHeader, testDeskKey)
				r.Header.Set("Content-Type", "application/json")

				w := httptest.NewRecorder()
				served.ServeHTTP(w, r)

				swept++

				// Refused for who asks, the name was never looked at.
				if w.Code == http.StatusForbidden || w.Code == http.StatusUnauthorized {
					refused++
				}

				answer := w.Body.String()

				// What was asked for said back is not a folder named.
				quoted, _ := json.Marshal(way)
				added := strings.ReplaceAll(answer, strings.Trim(string(quoted), `"`), "")

				switch {
				case strings.Contains(answer, words):
					t.Errorf("%s, %s %q: answered with a file from outside its place (%d)", pattern, name, way, w.Code)
				case w.Code == http.StatusInternalServerError:
					t.Errorf("%s, %s %q: a fault of the server: %s", pattern, name, way, cut(answer))
				case way != "" && strings.Contains(added, base):
					t.Errorf("%s, %s %q: named a folder of this computer (%d): %s", pattern, name, way, w.Code, cut(answer))
				}
			}
		}
	}

	if len(addresses) < 35 || swept < 1500 || refused > swept/10 {
		t.Errorf("%d addresses, %d requests, %d refused for who asked: the sweep no longer finds them", len(addresses), swept, refused)
	}

	for _, at := range planted {
		if got, err := os.ReadFile(at); err != nil || string(got) != words {
			t.Errorf("%s was changed or removed: %q %v", at, got, err)
		}
	}

	if after := outsideOf(t, base, root); after != before {
		t.Errorf("something was made or removed outside the brain's folder:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	t.Logf("%d addresses, %d requests, %d refused for who asked", len(addresses), swept, refused)
}
