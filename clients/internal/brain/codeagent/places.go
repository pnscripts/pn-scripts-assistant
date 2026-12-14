package codeagent

import (
	"os"
	"os/exec"
	"path/filepath"
	"pn-scripts-assistant/internal/account"
	"strings"
)

/*
 * ToolPlaces is what closed tests may read besides the system's folders:
 * where the tools a project is built and tested with live when they are
 * not under /usr (a Go or Node installed in the home folder, Go's module
 * cache, Rust's toolchains, Python's user packages). Never the home folder
 * itself, and never a folder that holds one of protect (the assistant's
 * own data).
 */
func ToolPlaces(protect []string) []string {
	home, _ := account.Home()
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}

	var out []string

	add := func(dir string) {
		if dir == "" {
			return
		}

		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return
		}

		if real == "/" || (home != "" && (real == home || strings.HasPrefix(home, real+string(filepath.Separator)))) {
			return
		}

		for _, p := range protect {
			if p == "" {
				continue
			}

			if rp, err := filepath.EvalSymlinks(p); err == nil {
				p = rp
			}

			if real == p || strings.HasPrefix(p, real+string(filepath.Separator)) {
				return
			}
		}

		for _, have := range out {
			if have == real {
				return
			}
		}

		out = append(out, real)
	}

	// The tools a test runner starts, wherever PATH finds them: the folder
	// above their bin folder (a toolchain's own), or the bin folder alone
	// when the one above is the home folder.
	for _, tool := range []string{"go", "node", "npm", "npx", "python3", "python", "pytest", "cargo", "rustc", "php", "make", "sh", "bash"} {
		found, err := exec.LookPath(tool)
		if err != nil {
			continue
		}

		if real, err := filepath.EvalSymlinks(found); err == nil {
			found = real
		}

		bin := filepath.Dir(found)
		top := filepath.Dir(bin)

		// A toolchain's own folder (~/sdk/go, ~/.nvm/versions/node/v22),
		// but only the bin folder of a folder straight in the home folder
		// (~/.cargo, ~/.local): those also keep their owner's tokens.
		if top == "/" || top == home || (home != "" && filepath.Dir(top) == home) {
			add(bin)
		} else {
			add(top)
		}
	}

	// Named narrowly: the code and toolchains, never a folder that also
	// keeps a login (~/.cargo/credentials.toml, ~/.config/composer/auth.json).
	if home != "" {
		for _, rel := range []string{"go/pkg/mod", ".cargo/bin", ".cargo/registry", ".cargo/git", ".rustup/toolchains",
			".nvm/versions", ".volta/tools", ".bun/bin", ".deno/bin", ".pyenv/versions", ".local/bin", ".local/lib",
			".composer/vendor", ".config/composer/vendor"} {
			add(filepath.Join(home, rel))
		}
	}

	if d := os.Getenv("GOMODCACHE"); d != "" {
		add(d)
	}

	if d := os.Getenv("GOROOT"); d != "" {
		add(d)
	}

	return out
}
