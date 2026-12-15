package setup

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

/*
 * Setup wears the program's Interface 2.0 colours (owner 15.12.2026: the
 * first window looked like another program). Read from console.css itself,
 * so a change of colour there fails here until setup follows.
 */
func TestSetupWearsTheInterface20Colours(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "brain", "server", "assets", "css", "console.css"))
	if err != nil {
		t.Fatal(err)
	}

	css := string(raw)

	block := func(text, head string) string {
		i := strings.Index(text, head)
		if i < 0 {
			t.Fatalf("no block %q", head)
		}

		j := strings.Index(text[i:], "}")

		return text[i : i+j]
	}

	program := map[string]string{
		"dark":  block(css, ":root,\n:root[data-theme=\"dark\"] {"),
		"light": block(css, ":root[data-theme=\"light\"] {\n    color-scheme: light;"),
	}
	setup := map[string]string{
		"dark":  block(setupPage, `:root,:root[data-theme="dark"]{`),
		"light": block(setupPage, `:root[data-theme="light"]{`),
	}

	value := func(text, name string) string {
		m := regexp.MustCompile(`--` + name + `:\s*([^;]+);`).FindStringSubmatch(text)
		if m == nil {
			return ""
		}

		return strings.ToLower(strings.TrimSpace(m[1]))
	}

	for _, theme := range []string{"dark", "light"} {
		for _, name := range []string{"bg", "panel", "line", "line-strong", "text", "text-dim", "text-faint",
			"accent", "on-accent", "ok", "warn", "danger"} {
			want := value(program[theme], name)
			if want == "" {
				t.Fatalf("console.css %s has no --%s", theme, name)
			}

			if got := value(setup[theme], name); got != want {
				t.Errorf("%s --%s is %q in setup and %q in the program", theme, name, got, want)
			}
		}
	}
}
