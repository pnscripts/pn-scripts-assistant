package speech

import (
	"strings"
	"testing"
)

/*
 * How fast it speaks is a setting (the Settings screen, interface 2.0 step
 * 9). At the voice's own pace a synthesiser is started exactly as it always
 * was; at another pace piper is told how long each sound lasts, which is
 * the inverse; and a synthesiser kept waiting at the old pace is not
 * handed the next sentence.
 */
func TestThePaceIsToldToTheSynthesiser(t *testing.T) {
	defer SetPace(1)

	SetPace(1)

	if args := paceArgs(); args != nil {
		t.Errorf("at its own pace the voice is started with %v", args)
	}

	own := key("/voices/a.onnx", false)
	if own != "/voices/a.onnx" {
		t.Errorf("at its own pace a waiting voice is known as %q", own)
	}

	machine := strings.Join(machineArgs(), " ")
	if !strings.Contains(machine, "--length_scale 1.050") {
		t.Errorf("the robot at its own pace: %s", machine)
	}

	SetPace(1.2)

	if got := strings.Join(paceArgs(), " "); got != "--length_scale 0.833" {
		t.Errorf("quicker is said as %q", got)
	}

	if key("/voices/a.onnx", false) == own {
		t.Error("a voice kept waiting at the old pace would speak the next sentence")
	}

	if got := strings.Join(machineArgs(), " "); !strings.Contains(got, "--length_scale 0.875") {
		t.Errorf("the robot, quicker: %s", got)
	}

	if got := wordsAMinute(175); got != 210 {
		t.Errorf("a system voice of 175 words a minute, quicker, speaks %d", got)
	}

	SetPace(0.9)

	if got := strings.Join(paceArgs(), " "); got != "--length_scale 1.111" {
		t.Errorf("slower is said as %q", got)
	}
}

// What nobody would understand is not spoken, and nothing set is its own pace.
func TestThePaceStaysWithinWhatIsUnderstood(t *testing.T) {
	defer SetPace(1)

	for asked, want := range map[float64]float64{0: 1, -3: 1, 0.1: SlowestPace, 9: FastestPace, 1.2: 1.2, 0.9: 0.9} {
		SetPace(asked)

		if got := Pace(); got != want {
			t.Errorf("asked for %v, speaks at %v, want %v", asked, got, want)
		}
	}
}

// Review of step 9: the pace did nothing for a system voice with no style
// of its own and for speech-dispatcher, though the screen showed it chosen.
func TestThePaceReachesTheSystemVoicesToo(t *testing.T) {
	defer SetPace(1)

	SetPace(1)

	if got := spdRate(); got != nil {
		t.Errorf("speech-dispatcher at the voice's own pace is told %v", got)
	}

	for pace, want := range map[float64]string{1.2: "-r 19", 0.9: "-r -19", 1.5: "-r 50", 0.7: "-r -60"} {
		SetPace(pace)

		got := strings.Join(spdRate(), " ")

		// One either way: the arithmetic is in floating point.
		if got != want && got != strings.Replace(want, "19", "20", 1) {
			t.Errorf("speech-dispatcher at %v is told %q, want about %q", pace, got, want)
		}
	}

	SetPace(1.2)

	if got := wordsAMinute(espeakOwnWords); got != 210 {
		t.Errorf("espeak's own voice, quicker, speaks %d words a minute", got)
	}
}
