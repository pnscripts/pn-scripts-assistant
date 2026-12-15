//go:build darwin

package syslang

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"time"
)

// fromSystem is the user's preferred languages, in their order, which is what
// macOS draws its menus in; a program started from the Dock has no LANG.
// The locale variables only when they cannot be read.
func fromSystem() string {
	asked.Do(func() { said = askMac() })

	return said
}

// Asked once a process: `defaults` takes a moment, and the greeting asks
// several times.
var (
	asked sync.Once
	said  string
)

func askMac() string {
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()

	if out, err := exec.CommandContext(ctx, "/usr/bin/defaults", "read", "-g", "AppleLanguages").Output(); err == nil {
		if lang := fromAppleLanguages(string(out)); lang != "" {
			return lang
		}
	}

	return fromEnv(os.Getenv)
}
