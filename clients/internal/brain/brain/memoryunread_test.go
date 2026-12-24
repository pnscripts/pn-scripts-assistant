package brain

import (
	"encoding/json"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/modeldefaults"
)

/*
 * A computer whose memory the running program could not read. Settings said
 * "0 GB of memory" and called every model too large for it, as if that were
 * the computer (known limit of 2.0.2). Unread memory is its own state: no
 * model is said to fit or not to fit by it, and the one setup would suggest
 * blind is still recommended.
 */
func TestUnreadMemoryIsNotZeroMemory(t *testing.T) {
	for name, power := range map[string]models.Power{
		"no card": {Cores: 8},
		"a card":  {Cores: 8, Accelerated: true, VRAMBytes: 3 * gib},
	} {
		raw, _ := json.Marshal(machineWords(power))
		if !strings.Contains(string(raw), `"memory_unread":true`) {
			t.Errorf("%s: Settings is not told the memory was not read: %s", name, raw)
		}

		if said := power.Describe(); strings.Contains(said, " 0GB") || !strings.Contains(said, "memory could not be read") {
			t.Errorf("%s: described as %q", name, said)
		}

		for _, gb := range []float64{2, 5, 40} {
			fits, _, verdict, _ := power.Judge(gb, false)
			if !fits || strings.Contains(verdict, "larger than") {
				t.Errorf("%s: a model that wants %.0f GB is called %q (fits %v)", name, gb, verdict, fits)
			}
		}

		order, _, _ := llm.ForMachine(string(power.Tier()))
		order = power.WorkOrder(order)

		cards := ModelCards([]models.Model{{Name: "qwen3:32b", Bytes: 20_000_000_000}}, "qwen3:32b", order, power)

		recommended := ""

		for _, c := range cards {
			if c.Fit == FitsNot {
				t.Errorf("%s: %s is called too large by a memory nobody read", name, c.Name)
			}

			if c.Recommended {
				recommended = c.Name
			}
		}

		if want := modeldefaults.Unknown().Chat; !power.Accelerated && recommended != want {
			t.Errorf("%s: recommended %q, setup suggests %s blind", name, recommended, want)
		}
	}

	raw, _ := json.Marshal(machineWords(models.Power{Cores: 8, RAMBytes: 16 * gib}))
	if strings.Contains(string(raw), "unread") {
		t.Errorf("a memory that was read is said not to be: %s", raw)
	}
}

// And a goal that needs a model may still fetch one that runs on most
// computers, instead of being told that nothing fits.
func TestAGoalHasRoomForASmallModelWhereTheMemoryIsNotRead(t *testing.T) {
	if got := roomOf(models.Power{Cores: 8}); got.Memory < 3<<30 || got.Memory > 6<<30 || !got.Processor {
		t.Errorf("room with the memory unread: %+v", got)
	}

	if got := roomOf(models.Power{Cores: 8, RAMBytes: 16 << 30}); got.Memory != 12<<30 {
		t.Errorf("room with 16 GB: %+v", got)
	}

	if got := roomOf(models.Power{Cores: 8, RAMBytes: 3 << 30}); got.Memory != 0 {
		t.Errorf("room with 3 GB: %+v", got)
	}
}
