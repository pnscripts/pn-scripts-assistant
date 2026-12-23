package sysmem

import "testing"

// On every system the program is built for, the memory is read.
func TestTheMemoryOfThisComputerIsRead(t *testing.T) {
	total, available, err := Read()
	if err != nil || total < 1<<30 {
		t.Fatalf("read %d bytes: %v", total, err)
	}

	if available > total {
		t.Errorf("%d bytes available of %d", available, total)
	}
}

// Linux says it in /proc/meminfo, in kB.
func TestTheMemoryLinuxReportsIsRead(t *testing.T) {
	total, available, err := InMeminfo("MemFree:  1024 kB\nMemTotal:       32859116 kB\nMemAvailable:   20000000 kB\nSwapTotal: 2 kB\n")
	if err != nil || total != 32859116*1024 || available != 20000000*1024 {
		t.Errorf("read %d and %d bytes (%v)", total, available, err)
	}

	// An old kernel has no MemAvailable: the total is still read.
	if total, available, err := InMeminfo("MemTotal: 2048 kB\n"); err != nil || total != 2048*1024 || available != 0 {
		t.Errorf("without MemAvailable: %d, %d, %v", total, available, err)
	}

	for _, broken := range []string{"", "MemFree: 12 kB\n", "MemTotal:\n", "MemTotal: many kB\n", "MemTotal: 0 kB\n", "MemTotal: -5 kB\n"} {
		if total, _, err := InMeminfo(broken); err == nil {
			t.Errorf("%q was read as %d bytes with no error", broken, total)
		}
	}
}
