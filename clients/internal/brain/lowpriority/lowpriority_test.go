//go:build linux

package lowpriority

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// The child really runs at the lower priority, and its output comes back.
func TestABackgroundChildRunsNiced(t *testing.T) {
	out, err := Output(exec.Command("sh", "-c", "sleep 0.3; cut -d' ' -f19 /proc/$$/stat; echo done"))
	if err != nil {
		t.Fatal(err)
	}

	/*
	 * 10, or what the test itself runs at when that is more: a program
	 * cannot ask for more of the processor than it was started with, so
	 * under "nice -n 15" (a busy build machine) the child stays at 15. The
	 * test said 10 flatly and failed there for a reason that was not the
	 * program's.
	 */
	want := 10

	if raw, err := os.ReadFile("/proc/self/stat"); err == nil {
		// After the name in brackets, which may hold spaces.
		rest := string(raw[strings.LastIndex(string(raw), ")")+1:])

		if fields := strings.Fields(rest); len(fields) > 16 {
			if own, err := strconv.Atoi(fields[16]); err == nil && own > want {
				want = own
			}
		}
	}

	lines := strings.Fields(string(out))
	if len(lines) != 2 || lines[0] != strconv.Itoa(want) || lines[1] != "done" {
		t.Fatalf("got %q, want the nice value %d and the output", out, want)
	}
}

// A failing child is reported like exec.Cmd.Output reports it.
func TestAFailingChildSaysSo(t *testing.T) {
	if _, err := Output(exec.Command("sh", "-c", "exit 3")); err == nil {
		t.Fatal("exit 3 was not an error")
	}
}
