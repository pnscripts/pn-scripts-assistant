package preflight

import (
	"strings"
	"testing"

	"pn-scripts-assistant/internal/modeldefaults"
	"pn-scripts-assistant/internal/sysmem"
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

// Memory that could not be read is said so and is not taken for none: the
// computer is not called too small, no model is called too large, and the
// model suggested says why it is the one.
func TestMemoryThatCouldNotBeReadIsNotTakenForNone(t *testing.T) {
	was := readMemory
	readMemory = func() (uint64, error) { return 0, sysmem.ErrNoReader }
	t.Cleanup(func() { readMemory = was })

	hw := DetectHardware()

	if !hw.RAMUnread || hw.RAMGB != 0 {
		t.Fatalf("unread memory came back as %d GB, unread %v", hw.RAMGB, hw.RAMUnread)
	}

	if !CanRunLocalModels(hw) {
		t.Error("a computer whose memory could not be read is called too small for a local model")
	}

	// The model the program itself names when it knows nothing of the
	// computer (modeldefaults.Unknown), with the reason said.
	choice := RecommendModel(hw)
	if choice.Model != modeldefaults.Unknown().Chat {
		t.Errorf("with the memory unread %s is suggested, not %s", choice.Model, modeldefaults.Unknown().Chat)
	}

	if !strings.Contains(choice.SpeedNote, "memory could not be read") {
		t.Errorf("the suggestion does not say why: %q", choice.SpeedNote)
	}

	if model, _ := RecommendMemoryModel(hw); model != modeldefaults.Unknown().Embedder {
		t.Errorf("with the memory unread %s is the model for memory, not %s", model, modeldefaults.Unknown().Embedder)
	}

	// No model is said not to fit a memory nobody read, and one is still
	// the suggested one.
	suggested := 0

	for _, o := range ModelOptions(hw) {
		if !o.Fits {
			t.Errorf("%s is said not to fit a computer whose memory was not read", o.Model)
		}

		if o.Recommended {
			suggested++
		}
	}

	if suggested != 1 {
		t.Errorf("%d models are suggested with the memory unread", suggested)
	}

	// Memory that was read still decides what fits.
	for _, o := range ModelOptions(Hardware{RAMGB: 8}) {
		if o.Fits != (o.NeedsGB <= 8) {
			t.Errorf("%s (wants %d GB) fits 8 GB: %v", o.Model, o.NeedsGB, o.Fits)
		}
	}

	// Read memory keeps its own words.
	if note := RecommendModel(Hardware{RAMGB: 4}).SpeedNote; strings.Contains(note, "could not be read") {
		t.Errorf("a computer with 4 GB read is told its memory was not read: %q", note)
	}

	if CanRunLocalModels(Hardware{RAMGB: 4}) {
		t.Error("4 GB read is called enough for a local model")
	}
}
