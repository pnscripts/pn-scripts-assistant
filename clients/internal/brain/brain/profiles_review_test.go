package brain

import (
	"sync"
	"testing"

	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * What the independent review of 1.6.0's profiles found, each with a test.
 */

// A group switched off by hand stays off when no profile gave it at the
// time, and a profile chosen later (everything included) does not bring it
// back (review finding 1).
func TestOffByHandStaysOffWhenNoProfileGaveItThen(t *testing.T) {
	b := quietBrain(t)

	if err := b.SetProfiles(nil); err != nil {
		t.Fatal(err)
	}

	if err := b.SetExtra("computer", true); err != nil {
		t.Fatal(err)
	}

	if err := b.SetExtra("computer", false); err != nil {
		t.Fatal(err)
	}

	if err := b.SetProfiles([]string{"all"}); err != nil {
		t.Fatal(err)
	}

	if !b.Agent.OffLimits("click") || b.Agent.Registry.IsOffered("click") {
		t.Error("everything switched on a group the person had switched off by hand")
	}

	if err := b.SetProfiles([]string{"computer"}); err != nil {
		t.Fatal(err)
	}

	if !b.Agent.OffLimits("click") {
		t.Error("the computer profile switched on a group the person had switched off by hand")
	}
}

// Switches and choices made at the same moment leave the registry as the
// settings say (review finding 4).
func TestSwitchesAtTheSameMomentLeaveTheRegistryAsTheSettingsSay(t *testing.T) {
	b := quietBrain(t)

	for round := 0; round < 500; round++ {
		var wg sync.WaitGroup

		wg.Add(3)

		go func() { defer wg.Done(); _ = b.SetProfiles([]string{"computer", "developer"}) }()
		go func() { defer wg.Done(); _ = b.SetExtra("computer", round%2 == 0) }()
		go func() { defer wg.Done(); _ = b.SetProfiles([]string{"office"}) }()

		wg.Wait()

		b.mu.Lock()
		on := extrasOn(b.Cfg)
		b.mu.Unlock()

		for _, e := range tools.Extras() {
			want := tools.Listed(on, e.ID)

			for _, name := range e.Tools {
				if b.Agent.Registry.Hidden(name) == want {
					t.Fatalf("round %d: %s is hidden %v, but the settings say its group %s is on %v",
						round, name, b.Agent.Registry.Hidden(name), e.ID, want)
				}
			}
		}
	}
}

// A file that names a group both on and off by hand: it is off, and More
// tools says off by hand (review finding 6).
func TestAGroupNamedOnAndOffByHandIsSaidOff(t *testing.T) {
	b := quietBrain(t)

	b.mu.Lock()
	b.Cfg.Extras = []string{"pictures"}
	b.Cfg.ExtrasOff = []string{"pictures"}
	b.mu.Unlock()

	for _, s := range b.ExtrasNow() {
		if s.ID == "pictures" && (s.On || s.ByHand != "off") {
			t.Errorf("pictures: %+v", s)
		}
	}
}
