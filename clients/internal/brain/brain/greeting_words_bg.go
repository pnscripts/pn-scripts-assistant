package brain

import (
	"fmt"
	"pn-scripts-assistant/internal/syslang"
	"strings"
	"time"
)

/*
 * The plain greeting in Bulgarian (interface 2.0 audit, 15.12.2026).
 *
 * The greeting is the model's when a model answers, told the language; when
 * none does it is these sentences, and on a Bulgarian install the
 * conversation opened in English ("This drive is filling up."). Written to
 * be said by the assistant without a grammatical gender, as the rest of its
 * Bulgarian is.
 */

// inBulgarian is whether the owner chose Bulgarian for the assistant.
// With none chosen, the desktop's language decides, as it does for setup.
func (b *Brain) inBulgarian() bool {
	if lang := strings.TrimSpace(b.Cfg.Language); lang != "" {
		return strings.EqualFold(lang, "bg") || strings.HasPrefix(strings.ToLower(lang), "bg-") || strings.HasPrefix(strings.ToLower(lang), "bg_")
	}

	return syslang.Language() == "bg"
}

func greetingsInBulgarian(hour int) []string {
	switch {
	case hour < 5:
		return []string{"Още ли сте будни?", "Късно е."}
	case hour < 12:
		return []string{"Добро утро.", "Здравейте, добро утро."}
	case hour < 18:
		return []string{"Добър ден.", "Здравейте."}
	default:
		return []string{"Добър вечер.", "Здравейте, добър вечер."}
	}
}

// topicLine is lastTopicLine in the owner's language.
func (b *Brain) topicLine(last *LastTalk, carryOn bool, bg bool) string {
	line := lastTopicLine(last, carryOn)

	if line == "" || !bg {
		return line
	}

	// The same checks decided that something is said; only the words differ.
	age := time.Since(last.When)
	topic := strings.TrimSpace(last.Topic)

	const mostOfIt = 70

	if runes := []rune(topic); len(runes) > mostOfIt {
		topic = strings.TrimSpace(string(runes[:mostOfIt])) + "…"
	}

	if carryOn {
		return fmt.Sprintf("Продължаваме оттам, докъдето стигнахме %s: %s.", agoInBulgarian(age), topic)
	}

	return fmt.Sprintf("Това е нов разговор. Предишният беше %s: %s.", agoInBulgarian(age), topic)
}

func agoInBulgarian(age time.Duration) string {
	switch {
	case age < time.Hour:
		return fmt.Sprintf("преди %d минути", int(age.Minutes()))
	case age < 2*time.Hour:
		return "преди час"
	case age < 24*time.Hour:
		return fmt.Sprintf("преди %d часа", int(age.Hours()))
	case age < 48*time.Hour:
		return "вчера"
	}

	return fmt.Sprintf("преди %d дни", int(age.Hours()/24))
}

// waitingWords is waitingLine's sentence; bg in Bulgarian.
func waitingWords(pending, approvals int, bg bool) string {
	if !bg {
		switch {
		case approvals > 0 && pending > 0:
			return fmt.Sprintf("%s and %s are waiting for you.",
				count(pending, "thing I want to remember", "things I want to remember"),
				count(approvals, "action", "actions"))
		case pending == 1:
			return "There is one thing I would like to remember, when you have a moment."
		default:
			return fmt.Sprintf("There are %d things I would like to remember, when you have a moment.", pending)
		}
	}

	remember := "едно нещо за запомняне"
	if pending != 1 {
		remember = fmt.Sprintf("%d неща за запомняне", pending)
	}

	switch {
	case approvals > 0 && pending > 0:
		actions := "едно действие"
		if approvals != 1 {
			actions = fmt.Sprintf("%d действия", approvals)
		}

		return fmt.Sprintf("Чакат ви %s и %s.", remember, actions)
	case pending == 1:
		return "Има едно нещо за запомняне, което чака одобрението ви."
	default:
		return fmt.Sprintf("Има %s, които чакат одобрението ви.", remember)
	}
}
