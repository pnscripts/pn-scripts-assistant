package brain

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/notdone"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * doneBefore reports a deed of a kind done earlier in a conversation, by a
 * tool or after a yes, or a draft its person sent from the Mail page while
 * it was open: "Yes, it has been sent" is then about that one.
 */
func (b *Brain) doneBefore(conversationID int64, kind notdone.Kind) bool {
	if conversationID == 0 {
		return false
	}

	mine, err := b.DB.Deeds(store.DeedFilter{Conversation: conversationID, Limit: 1000})
	if err != nil {
		b.Log.Debug("the record could not be read", "error", err)
	}

	for _, d := range mine {
		if d.Outcome != agent.DeedDone && d.Outcome != agent.DeedUnknown {
			continue
		}

		tool, _ := b.Agent.Registry.Get(d.Tool)

		deed, lasting := tools.DeedOf(d.Tool, tool, argsAgain(d), "en")
		if !lasting {
			continue
		}

		if deed.Unseen || deed.Kind == kind || slices.Contains(deed.May, kind) ||
			kind == notdone.Calendar && (deed.Kind == notdone.Moved || deed.Kind == notdone.Reminder) ||
			kind == notdone.Saved && deed.Kind == notdone.Changed {
			return true
		}
	}

	if kind != notdone.Sent {
		return false
	}

	history, err := b.DB.History(conversationID)
	if err != nil || len(history) == 0 {
		return false
	}

	sent, err := b.DB.Drafts(store.DraftSent, 50)

	for _, d := range sent {
		if err == nil && d.SentAt != nil && d.SentAt.After(history[0].CreatedAt) {
			return true
		}
	}

	return false
}

// argsAgain is a call's arguments as far as the record keeps them: the words
// of a command, and what was pressed or typed.
func argsAgain(d store.Deed) json.RawMessage {
	words := strings.Fields(strings.Trim(d.Asked, "[]"))

	if d.Tool == "run_as_admin" || d.Tool == "run_command" {
		if _, after, found := strings.Cut(d.Asked, "["); found {
			line, _, _ := strings.Cut(after, "]")
			words = strings.Fields(line)
		}

		raw, _ := json.Marshal(map[string]any{"argv": words})

		return raw
	}

	raw, _ := json.Marshal(map[string]any{"said": d.Asked})

	return raw
}

// programsNote stands before what the program wrote above an answer, when
// the model gets the conversation back.
const programsNote = "A note of the program's on an earlier answer%s, as things stood then; they may have changed since. These are not your words: never write a line like it yourself, " +
	"and do not repeat it as the state of things now. "

// aboutThat is the note's beginning. It names the question: some models are
// given every note at the top, away from the answer it is about.
func aboutThat(asked string) string {
	asked = strings.Join(strings.Fields(asked), " ")
	if r := []rune(asked); len(r) > 100 {
		asked = string(r[:100]) + "..."
	}

	if asked != "" {
		asked = " (to " + strconv.Quote(asked) + ")"
	}

	return fmt.Sprintf(programsNote, asked)
}

// notFinished says that the answer did not come, in the person's language.
func notFinished(asked string, err error, stopped bool) string {
	bg := notdone.Bulgarian(asked, "")

	switch {
	case stopped && bg:
		return "Спряхте отговора, преди да е завършен."
	case stopped:
		return "You stopped the answer before it was finished."
	case bg:
		return "Самият отговор не беше завършен: " + err.Error()
	}

	return "The answer itself was not finished: " + err.Error()
}

// sayPartOf says which of the documents an answer cites were read only in
// part, when the turn has not said it already.
func (b *Brain) sayPartOf(asked string, sources []cite.Source, result *agent.Result) {
	if len(sources) == 0 || b.DB == nil {
		return
	}

	bg, said := notdone.Bulgarian(asked, result.Reply), map[string]bool{}

	for _, s := range sources {
		if s.Kind != cite.Document || !s.Cited || said[s.Where] {
			continue
		}

		said[s.Where] = true

		why := b.passages().PartOf(s.Where)
		if why == "" {
			continue
		}

		line := agent.PartSaid(tools.Partly{Path: s.Where, Damaged: why == store.ReasonDamaged}, bg)
		if strings.Contains(result.Account, line) {
			continue
		}

		own := strings.TrimSpace(strings.TrimPrefix(result.Reply, result.Account))
		result.Account = strings.TrimSpace(result.Account + " " + line)
		result.Reply = result.Account + "\n\n" + own
	}
}

/* ---------- the sources a conversation has shown ---------- */

// sourceNumbered is a numbered source, for read_document given "[2]". The
// numbers a person sees are those of the answers before; the model's are
// this turn's. When the person wrote the number, it is theirs.
func (b *Brain) sourceNumbered(ctx context.Context, n int) (cite.Source, bool) {
	is := func(s cite.Source) bool { return s.N == n }

	now, inTurn := firstOf(cite.From(ctx).Sources(), is)
	before, earlier := b.sourceBefore(tools.ConversationOf(ctx), is)

	if earlier && (!inTurn || namesSource(tools.WordsOf(ctx), n)) {
		return before, true
	}

	return now, inTurn
}

func firstOf(list []cite.Source, is func(cite.Source) bool) (cite.Source, bool) {
	for _, s := range list {
		if is(s) {
			return s, true
		}
	}

	return cite.Source{}, false
}

var numberInWords = regexp.MustCompile(`(?i)(?:\[|source\s+|източник\s+|№\s*)(\d{1,3})`)

func namesSource(words string, n int) bool {
	for _, m := range numberInWords.FindAllStringSubmatch(words, -1) {
		if m[1] == strconv.Itoa(n) {
			return true
		}
	}

	return false
}

// sourceBefore is a source of the answers already given in a conversation,
// the newest answer that has it first.
func (b *Brain) sourceBefore(conversationID int64, is func(cite.Source) bool) (cite.Source, bool) {
	if b.DB == nil || conversationID == 0 {
		return cite.Source{}, false
	}

	history, err := b.DB.History(conversationID)
	if err != nil {
		return cite.Source{}, false
	}

	for i := len(history) - 1; i >= 0; i-- {
		var list []cite.Source

		// What a tool step keeps beside it is not what an answer cited.
		if history[i].Role != llm.RoleAssistant || len(history[i].Sources) == 0 || json.Unmarshal(history[i].Sources, &list) != nil {
			continue
		}

		if s, ok := firstOf(list, is); ok {
			return s, true
		}
	}

	return cite.Source{}, false
}

/*
 * documentNamed is the full path of a document given by its name alone: one
 * this conversation has shown, or the only one of that name among those it
 * learns from. Two of one name are not guessed between.
 */
func (b *Brain) documentNamed(ctx context.Context, name string) string {
	is := func(s cite.Source) bool {
		return s.Kind == cite.Document && strings.EqualFold(filepath.Base(s.Where), name) && filepath.IsAbs(s.Where)
	}

	if s, ok := firstOf(cite.From(ctx).Sources(), is); ok {
		return s.Where
	}

	if s, ok := b.sourceBefore(tools.ConversationOf(ctx), is); ok {
		return s.Where
	}

	if b.DB == nil {
		return ""
	}

	docs, err := b.DB.IndexedDocuments(docindex.Model)
	if err != nil {
		return ""
	}

	found := ""

	for _, d := range docs {
		if !strings.EqualFold(filepath.Base(d.Path), name) || b.hiddenPassage(d.Path) {
			continue
		}

		if found != "" {
			return ""
		}

		found = d.Path
	}

	return found
}
