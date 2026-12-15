package server

import (
	"strings"
	"testing"
)

/*
 * The question box belongs to the conversation (interface 2.0 boards):
 * every 2.0 screen but the conversation is drawn without it. Profiles still
 * kept it, on a phone a third of the screen under the list (audit
 * 15.12.2026). The older views, which have no boards, keep theirs.
 */
func TestThe20ScreensOtherThanTheConversationHaveNoQuestionBox(t *testing.T) {
	css, _ := assets.ReadFile("assets/css/console.css")

	for _, view := range []string{"documents", "memory", "day", "mail", "code", "routines", "system", "models", "profiles"} {
		if !strings.Contains(string(css), `[data-theme] .shell[data-view="`+view+`"] .talkbar { display: none; }`) {
			t.Errorf("%s is drawn with the conversation's question box", view)
		}
	}
}

// On a phone the head names the screen; Profiles named itself twice, in the
// head and again in a heading under it (audit 15.12.2026), as Documents
// did before its own title was hidden there.
func TestProfilesIsNamedOnceOnAPhone(t *testing.T) {
	css, _ := assets.ReadFile("assets/css/console.css")

	if !strings.Contains(string(css), "@media (max-width: 760px) { [data-theme] .prof-title { display: none; } }") {
		t.Error("on a phone Profiles is named in the head and again under it")
	}
}
