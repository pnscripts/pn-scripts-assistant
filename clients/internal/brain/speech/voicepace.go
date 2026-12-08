package speech

import (
	"fmt"
	"sync/atomic"
)

/*
 * How fast its own voice speaks (the Settings screen, interface 2.0 step 9).
 *
 * One is the voice's own pace. The screen offers 0.9, 1 and 1.2; whatever is
 * asked for is kept between SlowestPace and FastestPace, because outside
 * them a neural voice stops being understood before it stops being produced.
 *
 * Piper is told through --length_scale, which is how long each sound lasts:
 * the inverse of a pace. A system voice (espeak) is told in words a minute.
 * A synthesiser kept waiting was started with one pace, so the pace is part
 * of what identifies it (key): a change is heard on the next sentence, not
 * on the one after the spare is used up.
 */
const (
	SlowestPace = 0.7
	FastestPace = 1.5
)

var voicePace atomic.Uint64

func init() { SetPace(1) }

// SetPace sets how fast answers are spoken; zero or less means the voice's
// own pace.
func SetPace(p float64) {
	if p <= 0 {
		p = 1
	}

	if p < SlowestPace {
		p = SlowestPace
	}

	if p > FastestPace {
		p = FastestPace
	}

	voicePace.Store(uint64(p*1000 + 0.5))
}

// Pace is how fast answers are spoken, 1 being the voice's own pace.
func Pace() float64 { return float64(voicePace.Load()) / 1000 }

// paced is whether a pace other than the voice's own was asked for.
func paced() bool { return voicePace.Load() != 1000 }

// lengthScale is piper's --length_scale for a voice whose own is base.
func lengthScale(base float64) string {
	return fmt.Sprintf("%.3f", base/Pace())
}

// paceArgs are the piper settings for the pace, none at the voice's own:
// a voice nobody changed is started exactly as it always was.
func paceArgs() []string {
	if !paced() {
		return nil
	}

	return []string{"--length_scale", lengthScale(1)}
}

// wordsAMinute is a system voice's words a minute at the pace asked for.
func wordsAMinute(own int) int {
	return int(float64(own)*Pace() + 0.5)
}
