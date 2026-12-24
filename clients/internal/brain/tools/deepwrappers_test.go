package tools

import (
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/rules"
)

/*
 * A command is read however many others stand in front of it, and one that is
 * deeper than anybody writes is asked about. Until 2.0.4 thirteen times "nice"
 * hid it from every question outside goal mode (review pass 4 of 2.0.3).
 */
func TestACommandDeepInOthersIsReadOrAskedAbout(t *testing.T) {
	in := func(wrapper string, times int, command string) [][]string {
		line := strings.Repeat(wrapper+" ", times) + command

		return [][]string{strings.Fields(line), {"bash", "-c", line}}
	}

	for _, wrapper := range []string{"nice", "env A=1", "timeout 5", "nohup", "nice env"} {
		for _, times := range []int{1, 12, 13, 14, 20} {
			for _, argv := range in(wrapper, times, "rm -rf x") {
				deletes(t, argv...)
			}

			for _, argv := range in(wrapper, times, "pipx install y") {
				if _, _, _, consent, installs := questions(argv); consent != "installing software" || installs != consent {
					t.Errorf("%q: consent %q, installs %q", argv, consent, installs)
				}
			}

			for _, argv := range in(wrapper, times, "git commit -m y") {
				if _, _, actions, _, _ := questions(argv); !strings.Contains(actions, rules.Commit) || strings.Contains(actions, rules.Delete) {
					t.Errorf("%q: actions %q", argv, actions)
				}
			}

			for _, argv := range in(wrapper, times, "ls") {
				if destructive, goal, actions, consent, _ := questions(argv); destructive+goal+consent != "" || strings.Contains(actions, rules.Delete) {
					t.Errorf("%q: asked about: %q, %q, %q, %q", argv, destructive, goal, actions, consent)
				}
			}
		}

		for _, command := range []string{"rm -rf x", "ls"} {
			for _, argv := range in(wrapper, 2*mostDeep, command) {
				destructive, goal, actions, consent, installs := questions(argv)

				if destructive != Unread || goal != AskDeleting || consent != Unread || installs != Unread || !strings.Contains(actions, rules.Commit) || !strings.Contains(actions, rules.Delete) {
					t.Errorf("%.80q: destructive %q, goal mode %q, actions %q, consent %q, installs %q", argv, destructive, goal, actions, consent, installs)
				}
			}
		}
	}
}
