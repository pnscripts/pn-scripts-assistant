package seat

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/business/office"
)

/*
 * Notes of the fifth review (on 2.0.1), answered in 2.0.2.
 */

// pausedDeeds is a record whose first reading, once armed, is made and
// then held until a word: leaving has read what waits and has not taken
// the Keeper's lock yet.
type pausedDeeds struct {
	fakeDeeds
	armed bool
	once  sync.Once
	read  chan struct{}
	goOn  chan struct{}
}

func (p *pausedDeeds) After(id int64, limit int) ([]Deed, error) {
	out, err := p.fakeDeeds.After(id, limit)

	if p.armed {
		p.once.Do(func() {
			close(p.read)
			<-p.goOn
		})
	}

	return out, err
}

/*
 * Note 4: the log is written between leaving's reading of what waits and
 * its taking the lock. Every deed is in the log once, in order, and then
 * "left": none twice (the ones the log wrote in between), none lost (the
 * ones done after leaving read).
 */
func TestTheLogWrittenWhileLeavingReadsLosesAndDoublesNothing(t *testing.T) {
	deed := func(w *world, id int) Deed {
		return Deed{ID: int64(id), At: w.now.Add(time.Duration(id) * time.Millisecond), Tool: "read_file", Outcome: "done", Summary: fmt.Sprintf("Deed %d.", id)}
	}

	for _, c := range []struct {
		name string

		// How many deeds wait when leaving reads, how many of them the
		// log writes in between, and how many are done after that.
		waiting, written, later int
	}{
		{"the log moved on by less than leaving read", 6, 3, 0},
		{"the log moved past all that leaving read", 3, 3, 0},
		{"the log moved past it and more was done since", 3, 3, 2},
		{"more was done and the log wrote those too", 3, 5, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			admin := w.started(5)
			must[Status](t)(admin.SetRules(office.Rules{Audit: true}))
			pat := w.joined(admin, "Pat", office.Member, true)
			seat := pat.Status().MySeat

			deeds := &pausedDeeds{read: make(chan struct{}), goOn: make(chan struct{})}
			pat.SkipDeeds(deeds)
			must[int](t)(pat.FlushAudit(deeds))

			for i := 0; i < c.waiting; i++ {
				deeds.list = append(deeds.list, deed(w, 101+i))
			}

			deeds.armed = true

			left := make(chan error, 1)

			go func() { left <- pat.LeaveWith(false, deeds) }()

			select {
			case <-deeds.read:
			case <-time.After(10 * time.Second):
				t.Fatal("leaving never read what waits")
			}

			// Leaving holds what it read and waits; nothing else reads
			// the list until the word below.
			for i := 0; i < c.later; i++ {
				deeds.list = append(deeds.list, deed(w, 101+c.waiting+i))
			}

			// The log's own round, on a record that ends where it writes to.
			round := &fakeDeeds{list: append([]Deed(nil), deeds.list[:c.written]...)}

			if n := must[int](t)(pat.FlushAudit(round)); n != c.written {
				t.Fatalf("the round in between wrote %d lines, want %d", n, c.written)
			}

			close(deeds.goOn)

			select {
			case err := <-left:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("leaving never ended")
			}

			got, log := whats(t, admin, seat)
			if !log.Result.Intact {
				t.Fatalf("the log is not whole: %+v", log.Result)
			}

			var said []string

			for _, line := range log.Lines {
				if strings.HasPrefix(line.Summary, "Deed ") {
					said = append(said, line.Summary)
				}
			}

			var want []string

			for i := 0; i < c.waiting+c.later; i++ {
				want = append(want, fmt.Sprintf("Deed %d.", 101+i))
			}

			if strings.Join(said, " ") != strings.Join(want, " ") {
				t.Errorf("the log says %v, want each once and in order: %v", said, want)
			}

			if got[len(got)-1] != "left" || len(got) != 1+len(want)+1 {
				t.Errorf("the log's lines: %v", got)
			}

			if pat.Owes() {
				t.Error("something is still owed, with the folder there")
			}
		})
	}
}

/*
 * Note 2: a file that may import syscall for a few names cannot reach the
 * rest of it under another name. A second import of syscall with a name of
 * its own, a dot import or a blank one passed the guard, which looked only
 * for names written "syscall.X".
 */
func TestSyscallUnderAnotherNameIsRefusedInAHeldFile(t *testing.T) {
	allowed := map[string]bool{"Stat_t": true}

	const plain = `package seat

import "syscall"

var _ syscall.Stat_t
`

	if faults, err := syscallFaults("plain.go", plain, allowed); err != nil || len(faults) != 0 {
		t.Fatalf("a file that names only what it may: %v, %v", faults, err)
	}

	for name, src := range map[string]string{
		"a second import under a name of its own": `package seat

import (
	"syscall"
	s "syscall"
)

var _ syscall.Stat_t

func open() { _, _ = s.Socket(2, 1, 0) }
`,
		"a dot import beside the plain one": `package seat

import (
	"syscall"
	. "syscall"
)

var _ syscall.Stat_t

func open() { _, _ = Socket(2, 1, 0) }
`,
		"only under another name": `package seat

import sys "syscall"

var _ sys.Stat_t
`,
		"a blank import": `package seat

import (
	"syscall"
	_ "syscall"
)

var _ syscall.Stat_t
`,
		"a name of its own that hides the package": `package seat

import (
	"syscall"
	syscall2 "syscall"
)

var _ syscall.Stat_t
var _ = syscall2.Kill
`,
	} {
		faults, err := syscallFaults("held.go", src, allowed)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if len(faults) == 0 {
			t.Errorf("%s: passed the guard", name)
		}
	}
}

/*
 * The guard names what a Business file may import, not what it may not
 * (review of 2.0.2, pass 1). The list of refused packages let through
 * everything nobody had thought of: C, unsafe, a module from outside,
 * the system's log over a socket, and os.StartProcess, which starts a
 * program without os/exec.
 */
func TestWhatNobodyDecidedOnIsRefusedInABusinessFile(t *testing.T) {
	for what, src := range map[string]string{
		"C":                       "package x\n\nimport \"C\"\n",
		"unsafe":                  "package x\n\nimport _ \"unsafe\"\n",
		"a module from outside":   "package x\n\nimport \"golang.org/x/sys/unix\"\n\nvar _ = unix.Socket\n",
		"the system's log":        "package x\n\nimport \"log/syslog\"\n\nvar _ = syslog.Dial\n",
		"the network":             "package x\n\nimport \"net\"\n\nvar _ = net.Dial\n",
		"starting a program":      "package x\n\nimport \"os\"\n\nvar _ = os.StartProcess\n",
		"the same, os renamed":    "package x\n\nimport sys \"os\"\n\nvar _ = sys.StartProcess\n",
		"the same, os with a dot": "package x\n\nimport . \"os\"\n\nvar _ = StartProcess\n",
		"finding a process":       "package x\n\nimport \"os\"\n\nvar _ = os.FindProcess\n",
	} {
		faults, err := importFaults("x.go", src)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}

		if len(faults) == 0 {
			t.Errorf("%s was let through", what)
		}
	}

	// What the packages are made of is let through.
	plain := "package x\n\nimport (\n\t\"crypto/ed25519\"\n\t\"os\"\n\t\"path/filepath\"\n)\n\n" +
		"var _ = ed25519.Verify\nvar _ = os.Open\nvar _ = filepath.Join\n"

	if faults, err := importFaults("x.go", plain); err != nil || len(faults) != 0 {
		t.Errorf("an ordinary file was refused: %v %v", faults, err)
	}
}
