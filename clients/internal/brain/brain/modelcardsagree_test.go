package brain

import (
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/models"
	"pn-scripts-assistant/internal/modeldefaults"
)

/*
 * The Settings page recommends the model setup installed.
 *
 * A computer without a graphics card was set up with one model and then
 * shown another as "recommended" to download, because setup and the
 * running program each had a list of their own. With the table's models
 * installed and in use, the card of the model in use is the recommended
 * one, and no other card says it.
 */
func TestTheSettingsPageRecommendsWhatSetupInstalled(t *testing.T) {
	for _, power := range []models.Power{
		{Cores: 4, RAMBytes: 7*gib + gib/2},
		{Cores: 4, RAMBytes: 8 * gib},
		{Cores: 8, RAMBytes: 15*gib + gib/2},
		{Cores: 4, RAMBytes: 31 * gib},
	} {
		want := modeldefaults.For(power.Class())

		tier, _, _ := llm.ForMachine(string(power.Tier()))
		order := orderFor(config.BornNew, power, tier)

		installed := []models.Model{
			{Name: want.Chat, Bytes: int64(want.ChatGB * 1e9)},
			{Name: want.Embedder + ":latest", Bytes: 1_200_000_000},
		}

		cards := ModelCards(installed, want.Chat, order, power)

		if len(cards) == 0 || cards[0].Name != want.Chat || !cards[0].InUse {
			t.Fatalf("%s: the first card is not the model in use: %+v", power.Describe(), cards)
		}

		for i, c := range cards {
			if c.Recommended != (i == 0) {
				t.Errorf("%s: %s is shown recommended=%v; setup installed %s",
					power.Describe(), c.Name, c.Recommended, want.Chat)
			}

			if c.Name == want.Embedder || c.Name == want.Embedder+":latest" {
				t.Errorf("%s: the model that remembers is offered for conversation", power.Describe())
			}
		}

		if cards[0].Fit == FitsNot {
			t.Errorf("%s: the default model is said not to fit: %+v", power.Describe(), cards[0])
		}
	}
}

/*
 * An upgrade does not change which installed model answers.
 *
 * The table leads the order of a brain made under 1.6. A brain from before
 * has its models installed already, often several, and answered with the
 * first of the older order that was there: led by the table, a computer
 * with 32 GB and no card that had llama3.2:3b and a larger model beside it
 * would have gone over to the larger one the day it was upgraded.
 */
func TestAnUpgradeKeepsTheOrderItsModelsWerePickedIn(t *testing.T) {
	installed := []string{"qwen3:8b", "qwen2.5-coder:7b", "llama3.2:3b", "llama3.2:1b", "qwen2.5:7b"}

	for _, power := range []models.Power{
		{Cores: 4, RAMBytes: 7*gib + gib/2},
		{Cores: 4, RAMBytes: 8 * gib},
		{Cores: 4, RAMBytes: 31 * gib},
		{Cores: 8, RAMBytes: 32 * gib, VRAMBytes: 8 * gib, Accelerated: true},
		{Cores: 8}, // memory not read
	} {
		tier, _, _ := llm.ForMachine(string(power.Tier()))
		before := llm.PickFor(tier, installed)

		for _, born := range []string{config.BornBefore, config.BornBeforeOpened} {
			if got := llm.PickFor(orderFor(born, power, tier), installed); got != before {
				t.Errorf("%s, a brain from before (%s): answers with %s after the upgrade, %s before it",
					power.Describe(), born, got, before)
			}
		}

		got := llm.PickFor(orderFor(config.BornNew, power, tier), installed)

		switch {
		case power.Accelerated || power.RAMBytes == 0:
			// Not measured, or not known: the tier's own order stands.
			if got != before {
				t.Errorf("%s, a new brain: answers with %s; the tier's order says %s", power.Describe(), got, before)
			}

		default:
			if want := modeldefaults.For(power.Class()).Chat; got != want {
				t.Errorf("%s, a new brain: answers with %s; the table says %s", power.Describe(), got, want)
			}
		}
	}
}
