package brain

import (
	"context"
	"fmt"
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
 * by construction and by TestOnlyChangeConfigWritesTheSettings instead; so
 * are the two corrections made while the brain opens, before anything else
 * can run. Quiet hours are written by the settings page (server test).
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
		write func(b *Brain, round int) error
	}{
		{"SetWakeWord", func(b *Brain, round int) error { return b.SetWakeWord("ariel" + strconv.Itoa(round)) }},
		{"ChooseAutomatically", func(b *Brain, _ int) error { return b.ChooseAutomatically() }},
		{"UseModel", func(b *Brain, round int) error { return b.UseModel("model" + strconv.Itoa(round)) }},
		{"UsePrivacy", func(b *Brain, round int) error {
			mode := "private"
			if round%2 == 1 {
				mode = "research"
			}
			_, err := b.UsePrivacy(mode)

			return err
		}},
		{"UseFreedom", func(b *Brain, round int) error {
			level := "ask"
			if round%2 == 1 {
				level = "granted"
			}
			_, err := b.UseFreedom(level)

			return err
		}},
		{"SetSkillFolders", func(b *Brain, round int) error {
			_, err := b.SetSkillFolders([]string{"mine" + strconv.Itoa(round)})

			return err
		}},
		{"changeLoudness", func(b *Brain, round int) error {
			step := "louder"
			if round%2 == 1 {
				step = "quieter"
			}
			_, err := b.changeLoudness(ctx, step)

			return err
		}},
		{"changeSetting speak_aloud", func(b *Brain, round int) error {
			_, err := b.changeSetting(ctx, "speak_aloud", round%2 == 0)

			return err
		}},
		{"changeSetting name_every", func(b *Brain, round int) error {
			_, err := b.changeSetting(ctx, "name_every", round%2 == 0)

			return err
		}},
		{"changeSetting only_me", func(b *Brain, _ int) error {
			_, err := b.changeSetting(ctx, "only_me", false)

			return err
		}},
		{"learnFromFirstMeeting", func(b *Brain, _ int) error {
			if got := b.learnFromFirstMeeting("Call me Bob"); got.Owner != "Bob" {
				return fmt.Errorf("learned %+v, not the owner's name", got)
			}

			return nil
		}},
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

				var (
					wg              sync.WaitGroup
					wrote, switched error
				)

				wg.Add(2)

				go func() { defer wg.Done(); wrote = p.write(b, round) }()
				go func() { defer wg.Done(); switched = b.SetExtra("computer", false) }()

				wg.Wait()

				// Each side really saved: a path that returned early would
				// race nothing and prove nothing.
				if wrote != nil || switched != nil {
					t.Fatalf("round %d: %s said %v, the switch said %v", round, p.name, wrote, switched)
				}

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
