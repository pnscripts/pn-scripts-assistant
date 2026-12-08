package brain

import (
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/models"
)

/*
 * The Settings screen's model cards (interface 2.0, step 9): the model in
 * use first, the one this computer is best served by, then what else is
 * here; each said to fit or not as the list of models judges it for this
 * machine, and never a word about a size nobody knows.
 */

const gib = 1 << 30

func cardNamed(cards []ModelCard, name string) (ModelCard, bool) {
	for _, c := range cards {
		if c.Name == name {
			return c, true
		}
	}

	return ModelCard{}, false
}

func TestTheModelCardsOnAComputerWithoutAGraphicsCard(t *testing.T) {
	power := models.Power{Cores: 8, RAMBytes: 16 * gib}
	order, _, _ := llm.ForMachine(string(power.Tier()))

	installed := []models.Model{
		{Name: "llama3.2:3b", Bytes: 2_000_000_000},
		{Name: "qwen2.5:3b", Bytes: 1_900_000_000},
		{Name: "nomic-embed-text:latest", Bytes: 270_000_000},
	}

	cards := ModelCards(installed, "llama3.2:3b", order, power)

	if len(cards) != 3 {
		t.Fatalf("%d cards: %+v", len(cards), cards)
	}

	first := cards[0]
	if first.Name != "llama3.2:3b" || !first.InUse || !first.Recommended || first.Kind != CardInUse ||
		first.Fit != FitsWell || first.Speed != "quick" || first.DiskGB != 2 || !first.Installed {
		t.Errorf("the model in use: %+v", first)
	}

	second := cards[1]
	if second.Name != "qwen2.5:3b" || second.InUse || second.Recommended || second.Kind != CardLight || second.Fit != FitsWell || !second.Installed {
		t.Errorf("the other light model: %+v", second)
	}

	// Nothing larger is here: one that fits the memory is offered, as slow.
	third := cards[2]
	if third.Installed || third.Kind != CardLarge || third.Fit != FitsSlow || third.Speed != "slow" || third.DiskGB != 0 || third.NeedsGB <= 6 {
		t.Errorf("the larger model on offer: %+v", third)
	}

	if _, shown := cardNamed(cards, "nomic-embed-text:latest"); shown {
		t.Error("the model that remembers is offered for conversation")
	}
}

func TestTheRecommendedModelIsOfferedWhenAnotherIsInUse(t *testing.T) {
	power := models.Power{Cores: 8, RAMBytes: 16 * gib}
	order, _, _ := llm.ForMachine(string(power.Tier()))

	// Only a large one is here, and it is the one in use.
	cards := ModelCards([]models.Model{{Name: "qwen3:14b", Bytes: 9_000_000_000}}, "qwen3:14b", order, power)

	if len(cards) != 2 {
		t.Fatalf("%d cards: %+v", len(cards), cards)
	}

	if c := cards[0]; c.Name != "qwen3:14b" || !c.InUse || c.Recommended || c.Fit != FitsSlow || c.Speed != "slow" {
		t.Errorf("the model in use: %+v", c)
	}

	// The first of this machine's order, not here: to download.
	if c := cards[1]; c.Name != order[0] || c.Installed || !c.Recommended || c.Kind != CardRecommended || c.Fit != FitsWell {
		t.Errorf("the recommended model: %+v (order begins with %s)", c, order[0])
	}
}

func TestAModelLargerThanTheMemoryIsSaidNotToFit(t *testing.T) {
	power := models.Power{Cores: 4, RAMBytes: 8 * gib}
	order, _, _ := llm.ForMachine(string(power.Tier()))

	cards := ModelCards([]models.Model{{Name: "llama3.2:3b", Bytes: 2_000_000_000}, {Name: "qwen3:32b", Bytes: 20_000_000_000}}, "llama3.2:3b", order, power)

	big, shown := cardNamed(cards, "qwen3:32b")
	if !shown || big.Fit != FitsNot || big.Speed != "" || big.Kind != CardLarge {
		t.Errorf("a 32b model on 8 GB: %+v (shown %v)", big, shown)
	}

	// And nothing that does not fit is offered to download.
	for _, c := range cards {
		if !c.Installed && c.Fit == FitsNot {
			t.Errorf("offered to download though it does not fit: %+v", c)
		}
	}
}

func TestAModelOfUnknownSizeIsNotJudged(t *testing.T) {
	power := models.Power{Cores: 8, RAMBytes: 16 * gib}

	// No size in the name and no file: nothing is claimed.
	cards := ModelCards([]models.Model{{Name: "mystery:latest"}}, "mystery:latest", nil, power)

	if len(cards) == 0 || cards[0].Fit != "" || cards[0].Speed != "" || cards[0].NeedsGB != 0 {
		t.Errorf("a model of unknown size: %+v", cards)
	}

	// With its file, it is judged by that.
	cards = ModelCards([]models.Model{{Name: "mystery:latest", Bytes: 2 * gib}}, "mystery:latest", nil, power)

	if cards[0].Fit != FitsWell || cards[0].NeedsGB != 3.2 {
		t.Errorf("judged by its file: %+v", cards[0])
	}
}

func TestOnAGraphicsCardALargerModelIsQuick(t *testing.T) {
	power := models.Power{Cores: 8, RAMBytes: 32 * gib, Accelerated: true, VRAMBytes: 12 * gib}
	order, _, _ := llm.ForMachine(string(power.Tier()))

	cards := ModelCards([]models.Model{{Name: "qwen3:14b", Bytes: 9_000_000_000}}, "qwen3:14b", order, power)

	if c := cards[0]; c.Fit != FitsWell || c.Speed != "quick" || !c.Recommended {
		t.Errorf("14b on a 12 GB card: %+v", c)
	}
}

// Privacy's three modes as the screen's two switches, and the keys counted.
func TestPrivacyAsTwoSwitches(t *testing.T) {
	for mode, want := range map[string][2]bool{"private": {true, false}, "research": {false, false}, "open": {false, true}, "nonsense": {true, false}} {
		cfg := config.Default()
		cfg.Privacy = mode

		got := privacyWords(cfg)

		if got.Private != want[0] || got.Cloud != want[1] {
			t.Errorf("%s: private %v, cloud %v", mode, got.Private, got.Cloud)
		}
	}

	cfg := config.Default()
	cfg.AnthropicKey, cfg.OpenAIKey, cfg.OpenRouterKey = "", "", ""
	cfg.ProviderKeys = nil

	if n := privacyWords(cfg).Services; n != 0 {
		t.Errorf("no key, %d services", n)
	}

	cfg.AnthropicKey = "k"
	cfg.ProviderKeys = map[string]string{"mistral": "k2", "empty": " "}

	if n := privacyWords(cfg).Services; n != 2 {
		t.Errorf("two keys, %d services", n)
	}
}

// Review of step 9: an installed model of unknown size was titled "a large
// model", which claims what nobody knows.
func TestAnotherModelOfUnknownSizeIsNotCalledLarge(t *testing.T) {
	power := models.Power{Cores: 8, RAMBytes: 16 * gib}

	cards := ModelCards([]models.Model{{Name: "llama3.2:3b", Bytes: 2_000_000_000}, {Name: "mystery:latest"}}, "llama3.2:3b", nil, power)

	c, shown := cardNamed(cards, "mystery:latest")
	if !shown || c.Kind != CardOther || c.Fit != "" {
		t.Errorf("another model of unknown size: %+v (shown %v)", c, shown)
	}
}

// What a graphics card was seen to hold is kept when it is emptied, and
// replaced when it is seen to hold more.
func TestTheMostAGraphicsCardWasSeenToHold(t *testing.T) {
	none := models.Power{Cores: 8, RAMBytes: 32 * gib}
	some := models.Power{Cores: 8, RAMBytes: 32 * gib, Accelerated: true, VRAMBytes: 6 * gib}
	more := models.Power{Cores: 8, RAMBytes: 32 * gib, Accelerated: true, VRAMBytes: 12 * gib}

	if got := MostSeen(none, none); got.Accelerated || got.VRAMBytes != 0 {
		t.Errorf("never seen: %+v", got)
	}

	if got := MostSeen(some, none); !got.Accelerated || got.VRAMBytes != 6*gib {
		t.Errorf("emptied: %+v", got)
	}

	if got := MostSeen(some, more); got.VRAMBytes != 12*gib {
		t.Errorf("seen to hold more: %+v", got)
	}

	if got := MostSeen(more, some); got.VRAMBytes != 12*gib {
		t.Errorf("holding less now: %+v", got)
	}

	// The memory is as it is now, not as it was.
	if got := MostSeen(models.Power{RAMBytes: 8 * gib, Accelerated: true, VRAMBytes: gib}, none); got.RAMBytes != 32*gib {
		t.Errorf("memory: %+v", got)
	}
}

/*
 * Review of step 9, second pass. What a graphics card was seen to hold is
 * a lower bound on the card: a model larger than that is not known to be
 * slow, so nothing is said about its speed; and what is recommended is
 * never something said not to fit or to be slow.
 */
func TestALargerModelThanTheCardWasSeenToHoldIsNotCalledSlow(t *testing.T) {
	// A 3b model was seen on the card (3 GB); the card itself may be 24 GB.
	power := models.Power{Cores: 8, RAMBytes: 32 * gib, Accelerated: true, VRAMBytes: 3 * gib}
	order, _, _ := llm.ForMachine(string(power.Tier()))

	cards := ModelCards([]models.Model{{Name: "qwen3:14b", Bytes: 9_000_000_000}, {Name: "llama3.2:3b", Bytes: 2_000_000_000}}, "qwen3:14b", order, power)

	big, _ := cardNamed(cards, "qwen3:14b")
	if big.Fit != "" || big.Speed != "" || !big.Unsure || !big.InUse {
		t.Errorf("the model in use, larger than what the card was seen to hold: %+v", big)
	}

	// It is what the program itself chose here, and nothing says it is slow.
	if !big.Recommended {
		t.Errorf("the program's own choice is not the recommended one: %+v", cards)
	}

	small, _ := cardNamed(cards, "llama3.2:3b")
	if small.Fit != FitsWell || small.Unsure {
		t.Errorf("the small model: %+v", small)
	}
}

func TestNothingIsRecommendedThatIsSaidNotToFitOrToBeSlow(t *testing.T) {
	for name, power := range map[string]models.Power{
		"a large card seen full, little memory": {Cores: 8, RAMBytes: 16 * gib, Accelerated: true, VRAMBytes: 16 * gib},
		"a small card":                          {Cores: 8, RAMBytes: 16 * gib, Accelerated: true, VRAMBytes: 2 * gib},
		"no card, little memory":                {Cores: 4, RAMBytes: 4 * gib},
		"no card":                               {Cores: 8, RAMBytes: 16 * gib},
	} {
		order, _, _ := llm.ForMachine(string(power.Tier()))

		for _, installed := range [][]models.Model{nil, {{Name: "qwen3:32b", Bytes: 20_000_000_000}}, {{Name: "llama3.2:3b", Bytes: 2_000_000_000}}} {
			for _, c := range ModelCards(installed, "", order, power) {
				if c.Recommended && (c.Fit == FitsNot || c.Fit == FitsSlow) {
					t.Errorf("%s, %d installed: recommended and %s: %+v", name, len(installed), c.Fit, c)
				}

				if c.Recommended && !c.Installed && c.Fit != FitsWell {
					t.Errorf("%s: recommended to download without being known to fit: %+v", name, c)
				}
			}
		}
	}
}
