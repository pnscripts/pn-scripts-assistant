package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

/*
 * The kernel confines the thread that asks, not the program: a helper that
 * confined itself on one thread and became the command on another started
 * the command free. It happened about once in three hundred starts on a busy machine, so each way
 * of confining is tried many times and must hold every time.
 */
func TestEveryStartIsHeldNotMostOfThem(t *testing.T) {
	needLandlock(t)

	const starts = 2400

	base := t.TempDir()
	inside := filepath.Join(base, "inside")
	outside := filepath.Join(base, "outside")

	os.MkdirAll(inside, 0o755)
	os.MkdirAll(outside, 0o755)

	specs := map[string]Spec{"confined": {Dir: inside, Writable: []string{inside, "/dev"}}}
	if CanClose() {
		specs["closed"] = Spec{Dir: inside, Closed: true, Writable: []string{inside}, Readable: System()}
	}

	// Many at once: the fault needs a busy machine to show.
	const together = 8

	for name, spec := range specs {
		var wg sync.WaitGroup

		var escaped atomic.Int64

		for w := 0; w < together; w++ {
			wg.Add(1)

			go func(w int) {
				defer wg.Done()

				escape := filepath.Join(outside, name+"-"+strconv.Itoa(w)+".txt")

				for i := 0; i < starts/together && escaped.Load() == 0; i++ {
					cmd, err := Command(context.Background(), spec, "sh", "-c", "echo x > "+escape)
					if err != nil {
						t.Error(err)
						return
					}

					cmd.Run()

					if _, err := os.Stat(escape); err == nil {
						escaped.Add(1)
					}
				}
			}(w)
		}

		wg.Wait()

		if escaped.Load() > 0 {
			t.Errorf("%s: of %d starts, some wrote outside their folder", name, starts)
		}
	}
}
