package brain

import (
	"sync"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
)

/*
 * What may leave this computer is read by every turn, by the page and by
 * the tools, while a person (or the office, 2.0.0) changes it. Run under
 * -race: a read beside a change must be no data race, whoever reads.
 */
func TestThePrivacyInForceIsReadWhileItChanges(t *testing.T) {
	b := testBrain(t)

	var wg sync.WaitGroup

	stop := make(chan struct{})

	for i := 0; i < 4; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for {
				select {
				case <-stop:
					return
				default:
				}

				_ = b.Mode().AllowsWeb()
				_ = b.OfficeKeepsPrivate()
			}
		}()
	}

	for i := 0; i < 50; i++ {
		mode := llm.ModeResearch
		if i%2 == 1 {
			mode = llm.ModePrivate
		}

		if _, err := b.UsePrivacy(string(mode)); err != nil {
			t.Fatal(err)
		}

		b.applyOffice()
	}

	close(stop)
	wg.Wait()

	if b.Mode() != llm.ModePrivate || b.Router.Mode() != llm.ModePrivate {
		t.Errorf("after the last change: %q, router %q", b.Mode(), b.Router.Mode())
	}
}
