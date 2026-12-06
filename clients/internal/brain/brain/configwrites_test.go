package brain

import (
	"context"
	"os"
	"strconv"
	"sync"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * Every way the brain writes its settings keeps a group switched off by hand
 * at the same moment (1.6.0, "Route unlocked config saves through
 * ChangeConfig"). Before, about fifteen of them changed one field of b.Cfg
 * and saved the whole struct outside the lock, so a save that copied the
 * settings a moment before the switch wrote the group back on, and the next
 * start offered it again.
 *
 * Paths that touch the machine's sound (cancel_room, keep_quiet, Quieten) or
 * need a model server (ReEmbed) or a voice installed (changeVoice) are held
 * by construction and by TestOnlyChangeConfigWritesTheSettings instead.
 */

// lockedRounds is how many rounds each path races a switch-off: the gap is
// one file write wide, so a few hundred are needed to see it.
func lockedRounds() int {
	if n, err := strconv.Atoi(os.Getenv("PN_LOCKED_ROUNDS")); err == nil && n > 0 {
		return n
	}

	if testing.Short() {
		return 40
	}

	return 300
}

func TestEverySettingsWriteKeepsAGroupSwitchedOffByHand(t *testing.T) {
	ctx := context.Background()

	paths := []struct {
		name  string
		write func(b *Brain, round int)
	}{
		{"SetWakeWord", func(b *Brain, round int) { _ = b.SetWakeWord("ariel" + strconv.Itoa(round)) }},
		{"ChooseAutomatically", func(b *Brain, _ int) { _ = b.ChooseAutomatically() }},
		{"UseModel", func(b *Brain, round int) { _ = b.UseModel("model" + strconv.Itoa(round)) }},
		{"UsePrivacy", func(b *Brain, round int) {
			mode := "private"
			if round%2 == 1 {
				mode = "research"
			}
			_, _ = b.UsePrivacy(mode)
		}},
		{"UseFreedom", func(b *Brain, round int) {
			level := "ask"
			if round%2 == 1 {
				level = "granted"
			}
			_, _ = b.UseFreedom(level)
		}},
		{"SetQuietHours", func(b *Brain, round int) {
			_ = b.SetQuietHours("22:00-0" + strconv.Itoa(round%9) + ":00")
		}},
		{"SetSkillFolders", func(b *Brain, round int) { _, _ = b.SetSkillFolders([]string{"mine" + strconv.Itoa(round)}) }},
		{"changeLoudness", func(b *Brain, round int) {
			step := "louder"
			if round%2 == 1 {
				step = "quieter"
			}
			_, _ = b.changeLoudness(ctx, step)
		}},
		{"changeSetting speak_aloud", func(b *Brain, round int) { _, _ = b.changeSetting(ctx, "speak_aloud", round%2 == 0) }},
		{"changeSetting name_every", func(b *Brain, round int) { _, _ = b.changeSetting(ctx, "name_every", round%2 == 0) }},
		{"changeSetting only_me", func(b *Brain, _ int) { _, _ = b.changeSetting(ctx, "only_me", false) }},
		{"learnFromFirstMeeting", func(b *Brain, _ int) { b.learnFromFirstMeeting("Call me Bob") }},
	}

	for _, p := range paths {
		t.Run(p.name, func(t *testing.T) {
			b := quietBrain(t)

			if err := b.SetProfiles(nil); err != nil {
				t.Fatal(err)
			}

			for round := 0; round < lockedRounds(); round++ {
				if err := b.SetExtra("computer", true); err != nil {
					t.Fatal(err)
				}

				// The first meeting writes only while there is something to learn.
				if p.name == "learnFromFirstMeeting" {
					if _, err := b.ChangeConfig(func(c *config.Config) { c.Owner, c.New = "", true }); err != nil {
						t.Fatal(err)
					}
				}

				var wg sync.WaitGroup

				wg.Add(2)

				go func() { defer wg.Done(); p.write(b, round) }()
				go func() { defer wg.Done(); _ = b.SetExtra("computer", false) }()

				wg.Wait()

				saved, err := config.Load(b.Root)
				if err != nil {
					t.Fatal(err)
				}

				if !tools.Listed(saved.ExtrasOff, "computer") || tools.Listed(saved.Extras, "computer") {
					t.Fatalf("round %d: %s wrote back a group switched off by hand at the same moment: "+
						"the file says on %v, off %v", round, p.name, saved.Extras, saved.ExtrasOff)
				}
			}
		})
	}
}
