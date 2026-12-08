package brain

import (
	"errors"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"
)

/*
 * Widens is which settings a change lets the assistant do more with nobody
 * asked, by their names in /api/settings (1.6.0, ADR 0009 decision 7). Only
 * the window makes such a change (decision 10): a program on this computer
 * that could would switch them on for itself and then ask through the
 * door, and a device elsewhere, whatever its rights, narrows only.
 *
 *   - goal_mode switched on: the one consent to work on goals alone, which
 *     settles every question but four (tools.GoalModeAsks).
 *   - privacy opened further: more leaves this machine without asking.
 *   - quiet_hours changed at all: the window decides when held questions
 *     answer themselves and when held work starts by itself; with none,
 *     nothing is held (package quiethours). Moved to now, or cleared, it
 *     lets run what was waiting for a later hour.
 *   - mail_morning switched on: the mailbox read and its server reached once
 *     a day, nobody asked.
 *
 * Narrowing (goal mode off, privacy closed, the morning summary off) and
 * every other field stay open to programs here and to a device paired
 * with every right, as before.
 */
func Widens(before, after config.Config) []string {
	var out []string

	if after.GoalMode && !before.GoalMode {
		out = append(out, "goal_mode")
	}

	if llm.ParseMode(after.Privacy).LetsMoreLeave(llm.ParseMode(before.Privacy)) {
		out = append(out, "privacy")
	}

	if after.QuietHours != before.QuietHours {
		out = append(out, "quiet_hours")
	}

	if after.MailMorning && !before.MailMorning {
		out = append(out, "mail_morning")
	}

	return out
}

// ErrWidensFreedom is a change refused because it would let the assistant
// do more without asking and it did not come from its window.
var ErrWidensFreedom = errors.New("that setting lets the assistant do more without asking, so it is changed in its own window")

/*
 * UsePrivacyNoWider is UsePrivacy for a caller that may only keep or close
 * privacy: a mode that lets more leave than the one in use, read under the
 * same lock the change is made under, is refused with ErrWidensFreedom and
 * nothing is changed.
 */
func (b *Brain) UsePrivacyNoWider(mode string) (llm.Mode, error) {
	return b.usePrivacy(mode, false)
}
