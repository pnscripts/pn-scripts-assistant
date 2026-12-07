package brain

import (
	"fmt"
	"strings"
)

/*
 * The morning mail summary's words.
 *
 * Once an automatic task of its own (routines.go, kind mail, the template
 * "mail-summary"): new mail counted the way the Mail page sorts it, and the
 * drafts waiting for a yes, one line in the conversation, said aloud if they
 * are listening. Only numbers and senders' names: nothing is opened, nothing
 * is answered. When it comes round, and that a restart does not say it a
 * second time, is the engine's (a run is claimed once).
 */

func uiLanguageOf(spoken string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(spoken)), "bg") {
		return "bg"
	}

	return "en"
}

// morningWords is the summary in the owner's language.
func morningWords(lang string, reply, suspicious, people, bulk, drafts, total int) string {
	if lang == "bg" {
		if total == 0 && drafts == 0 {
			return "Пощата от последното денонощие: нищо ново."
		}

		parts := []string{fmt.Sprintf("Пощата от последното денонощие: %d писма", total)}

		if reply > 0 {
			parts = append(parts, fmt.Sprintf("чакат отговор: %d", reply))
		}

		if people > 0 {
			parts = append(parts, fmt.Sprintf("от хора: %d", people))
		}

		if suspicious > 0 {
			parts = append(parts, fmt.Sprintf("подозрителни: %d (не действайте по тях без проверка)", suspicious))
		}

		if bulk > 0 {
			parts = append(parts, fmt.Sprintf("бюлетини и известия: %d", bulk))
		}

		line := strings.Join(parts, "; ") + "."

		if drafts > 0 {
			line += fmt.Sprintf(" Подготвени отговори, които чакат вашето „да“: %d (на страницата „Поща“).", drafts)
		}

		return line
	}

	if total == 0 && drafts == 0 {
		return "Mail from the last day: nothing new."
	}

	parts := []string{fmt.Sprintf("Mail from the last day: %d messages", total)}

	if reply > 0 {
		parts = append(parts, fmt.Sprintf("%d need a reply", reply))
	}

	if people > 0 {
		parts = append(parts, fmt.Sprintf("%d from people", people))
	}

	if suspicious > 0 {
		parts = append(parts, fmt.Sprintf("%d look suspicious (do not act on them without checking)", suspicious))
	}

	if bulk > 0 {
		parts = append(parts, fmt.Sprintf("%d newsletters and notifications", bulk))
	}

	line := strings.Join(parts, "; ") + "."

	if drafts > 0 {
		line += fmt.Sprintf(" %d drafted replies wait for your yes on the Mail page.", drafts)
	}

	return line
}
