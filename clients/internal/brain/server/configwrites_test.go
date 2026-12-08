package server

import (
	"fmt"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * Every page that writes a setting keeps a group switched off by hand at
 * the same moment (1.6.0, "Route unlocked config saves through
 * ChangeConfig"). These handlers changed one field of the brain's settings
 * and saved the whole of them outside the lock, so a save that began a
 * moment before the switch wrote the group back on in the file, and the
 * next start offered it again. The voice by sex needs a voice installed
 * and is held by construction and by the brain's source scan.
 */
func TestEverySettingsPageKeepsAGroupSwitchedOffByHand(t *testing.T) {
	ts, _, b := newServer(t)

	if err := b.SetProfiles(nil); err != nil {
		t.Fatal(err)
	}

	rounds := 120
	if n, err := strconv.Atoi(os.Getenv("PN_LOCKED_ROUNDS")); err == nil && n > 0 {
		rounds = n
	} else if testing.Short() {
		rounds = 20
	}

	pages := []struct {
		path string
		body func(round int) string
		// part of the rounds, for a page that reads the machine each time
		part int
	}{
		{"/api/settings", func(r int) string { return fmt.Sprintf(`{"always_speak":%v,"goal_mode":%v}`, r%2 == 0, r%2 == 1) }, 0},
		{"/api/settings/cite-sources", func(r int) string { return fmt.Sprintf(`{"on":%v}`, r%2 == 0) }, 0},
		{"/api/settings/mail-morning", func(r int) string { return fmt.Sprintf(`{"on":%v}`, r%2 == 0) }, 0},
		{"/api/settings/calendar", func(int) string { return `{"remove":true}` }, 0},
		{"/api/mail", func(r int) string {
			return fmt.Sprintf(`{"user":"me%d@example.invalid","password":"pw","host":"imap.example.invalid","smtp":"smtp.example.invalid"}`, r)
		}, 0},
		{"/api/environment/off", func(r int) string { return fmt.Sprintf(`{"id":"thing%d","off":true}`, r) }, 3},
		{"/api/models/use", func(int) string { return `{"name":"auto"}` }, 0},
	}

	for _, p := range pages {
		t.Run(p.path, func(t *testing.T) {
			n := rounds
			if p.part > 0 {
				n = rounds / p.part
			}

			for round := 0; round < n; round++ {
				if err := b.SetExtra("computer", true); err != nil {
					t.Fatal(err)
				}

				var (
					wg     sync.WaitGroup
					status int
				)

				wg.Add(2)

				go func() { defer wg.Done(); status = windowPost(t, ts.URL+p.path, p.body(round), nil) }()
				// The post goes through the network first: the switch is
				// pressed a little later each round, so some rounds press it
				// while the handler is between reading and writing.
				go func() {
					defer wg.Done()
					time.Sleep(time.Duration(round%25) * 80 * time.Microsecond)
					_ = b.SetExtra("computer", false)
				}()

				wg.Wait()

				saved, err := config.Load(b.Root)
				if err != nil {
					t.Fatal(err)
				}

				if !tools.Listed(saved.ExtrasOff, "computer") || tools.Listed(saved.Extras, "computer") {
					t.Fatalf("round %d: %s wrote back a group switched off by hand at the same moment: "+
						"the file says on %v, off %v", round, p.path, saved.Extras, saved.ExtrasOff)
				}

				// Two writers at once also share the file's temporary name,
				// and one of them then fails to save at all.
				if status != 200 {
					t.Fatalf("round %d: %s answered %d beside the switch", round, p.path, status)
				}
			}
		})
	}
}
