package speech

import (
	"fmt"
	"strconv"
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

// espeakOwnWords is espeak's own pace, in words a minute.
const espeakOwnWords = 175

/*
 * spdRate is speech-dispatcher's rate for the pace asked for, none at the
 * voice's own. Its scale runs from -100 to 100 around the voice's own pace
 * and is not a multiple; a hundred is taken as about twice as fast and
 * minus a hundred as half, which is how its espeak module reads it, so the
 * screen's three paces land near what they say.
 */
func spdRate() []string {
	if !paced() {
		return nil
	}

	rate := int((Pace() - 1) * 100)
	if Pace() < 1 {
		rate = int((Pace() - 1) * 200)
	}

	if rate > 100 {
		rate = 100
	}

	if rate < -100 {
		rate = -100
	}

	return []string{"-r", strconv.Itoa(rate)}
}
