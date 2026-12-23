package preflight

import (
	"strings"
	"testing"
)

// Setup chooses a model by the memory of the computer, so on every system it
// is built for it has to read that memory. On Windows it read nothing: the
// number stayed 0, a computer with 32 GB and no graphics card was offered the
// smallest model, and the page said "this machine has 0GB of RAM".
func TestThisComputersMemoryIsRead(t *testing.T) {
	hw := DetectHardware()

	if hw.RAMUnread || hw.RAMGB < 1 {
		t.Fatalf("the memory of this computer was read as %d GB (unread: %v)", hw.RAMGB, hw.RAMUnread)
	}
}

// What the system says is counted in whole gigabytes, as it always was on
// Linux: a computer sold as 32 GB says a little less and is 31.
func TestMemoryIsCountedInWholeGigabytes(t *testing.T) {
	for bytes, want := range map[uint64]int{
		34_252_517_376: 31, // sold as 32 GB
		16_978_542_592: 15, // sold as 16 GB
		8 << 30:        8,
		(8 << 30) - 1:  7,
	} {
		if got := wholeGB(bytes); got != want {
			t.Errorf("%d bytes counted as %d GB, want %d", bytes, got, want)
		}
	}
}

// Linux says it in /proc/meminfo, in kB.
func TestTheMemoryLinuxReportsIsRead(t *testing.T) {
	got, err := memoryInMeminfo("MemFree:  1024 kB\nMemTotal:       32859116 kB\nSwapTotal: 2 kB\n")
	if err != nil || got != 32859116*1024 {
		t.Errorf("read %d bytes (%v), want %d", got, err, uint64(32859116)*1024)
	}

	for _, broken := range []string{"", "MemFree: 12 kB\n", "MemTotal:\n", "MemTotal: many kB\n", "MemTotal: 0 kB\n"} {
		if got, err := memoryInMeminfo(broken); err == nil {
			t.Errorf("%q was read as %d bytes with no error", broken, got)
		}
	}
}

// Memory that could not be read is said so and is not taken for none: the
// computer is not called too small, and the model suggested says why it is
// the smallest.
func TestMemoryThatCouldNotBeReadIsNotTakenForNone(t *testing.T) {
	was := readMemory
	readMemory = func() (uint64, error) { return 0, errNoMemoryReader }
	t.Cleanup(func() { readMemory = was })

	hw := DetectHardware()

	if !hw.RAMUnread || hw.RAMGB != 0 {
		t.Fatalf("unread memory came back as %d GB, unread %v", hw.RAMGB, hw.RAMUnread)
	}

	if !CanRunLocalModels(hw) {
		t.Error("a computer whose memory could not be read is called too small for a local model")
	}

	choice := RecommendModel(hw)
	if choice.Model != RecommendModel(Hardware{RAMGB: 4}).Model {
		t.Errorf("with the memory unread %s is suggested, not the smallest", choice.Model)
	}

	if !strings.Contains(choice.SpeedNote, "memory could not be read") {
		t.Errorf("the suggestion does not say why it is the smallest: %q", choice.SpeedNote)
	}

	// Read memory keeps its own words.
	if note := RecommendModel(Hardware{RAMGB: 4}).SpeedNote; strings.Contains(note, "could not be read") {
		t.Errorf("a computer with 4 GB read is told its memory was not read: %q", note)
	}

	if CanRunLocalModels(Hardware{RAMGB: 4}) {
		t.Error("4 GB read is called enough for a local model")
	}
}
