package brain

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/jobs"
)

// The brains these tests make leave no work behind that writes into a folder
// being removed: what a test started has ended when the test has.
func TestABrainOfATestEndsWithItsWork(t *testing.T) {
	for name, made := range map[string]func(*testing.T) *Brain{
		"a goal's":      func(t *testing.T) *Brain { return goalBrain(t, "", "granted", io.Discard) },
		"a quiet one's": quietBrain,
	} {
		var b *Brain

		ended := false

		t.Run(name, func(t *testing.T) {
			b = made(t)

			if _, err := b.Jobs.Start("writes on", func(ctx context.Context) (string, error) {
				<-ctx.Done()

				// Its last writes, as a goal that is told to stop.
				for i := 0; i < 20; i++ {
					os.WriteFile(filepath.Join(b.Root, "still-writing"), nil, 0o600)
					time.Sleep(5 * time.Millisecond)
				}

				ended = true

				return "", nil
			}); err != nil {
				t.Fatal(err)
			}
		})

		for _, j := range b.Jobs.List() {
			if j.State == jobs.Running {
				t.Errorf("%s work is still going on after the test", name)
				b.Jobs.StopAll()
			}
		}

		b.Jobs.Wait()

		if !ended {
			t.Errorf("%s work did not end", name)
		}
	}
}
