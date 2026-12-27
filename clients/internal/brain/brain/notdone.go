package brain

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/docindex"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/notdone"
	"pn-scripts-assistant/internal/brain/rules"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * notDone is the sentence of the program's own that goes above an answer
 * when something was asked for, or is said to be done, and was not
 * (package notdone). What happened is read here, from the steps of the turn
 * and from the record; the words are read there.
 */
func (b *Brain) notDone(conversationID int64, asked string, history []store.Message, result agent.Result) string {
	if result.WaitingForApproval() || result.Asked {
		return ""
	}

	turn := notdone.Turn{Asked: asked, Reply: result.Reply}

	for _, s := range append(append([]agent.Step{}, result.Steps...), result.Stopped...) {
		turn.Steps = append(turn.Steps, b.stepDid(s.Tool, s.Args, s.Failed, s.Result))
	}

	// The exchange before this one: the history ends with what was asked now.
	for i := len(history) - 2; i >= 0 && turn.Before == ""; i-- {
		switch {
		case history[i].Role == llm.RoleAssistant && turn.Offered == "":
			turn.Offered = history[i].Content
		case history[i].Role == llm.RoleUser:
			turn.Before = history[i].Content
		}
	}

	if notdone.Say(turn) == "" {
		return ""
	}

	// Only now, when there is something to say, is the record asked.
	turn.Done, turn.Ever = b.doneBefore(conversationID, history)
	turn.Waits = b.waitsIn(conversationID)

	return notdone.Say(turn)
}

// unseenTools do something the program cannot see the end of.
var unseenTools = map[string]bool{
	"run_command": true, "run_as_admin": true, "drive_browser": true, "click": true, "type_text": true,
	"use_program": true, "ask_claude": true, "ask_coding_agent": true, "do_in_background": true,
	"open_app": true, "set_device": true, "decide_waiting": true, "start_project": true,
}

// lookingTools change nothing at all, and draft_reply only its own list.
var lookingTools = map[string]bool{
	"read_document": true, "read_file": true, "list_directory": true, "search_files": true, "read_email": true,
	"read_mailbox": true, "mail_digest": true, "what_is_on": true, "read_calendar": true, "list_reminders": true,
	"list_todos": true, "what_is_next": true, "web_search": true, "fetch_url": true, "read_a_page": true,
	"research": true, "what_you_know": true, "vat_summary": true, "business_answers": true, "list_programs": true,
	"what_can_you_do": true, "polish_text": true, "proofread": true, "list_waiting": true, "my_rules": true,
	"table_summary": true, "draft_reply": true, "customer_reply": true, "send_email": true, "send_draft": true, "ask_first": true,
}

// stepDid is one call as package notdone weighs it.
func (b *Brain) stepDid(name string, args json.RawMessage, failed bool, said string) notdone.Step {
	step := notdone.Step{Failed: failed, Drafts: name == "draft_reply" ||
		name == "customer_reply" && strings.Contains(said, "Kept as draft")}
	if failed {
		step.Why = said
	}

	switch name {
	case "put_in_the_diary", "change_the_diary", "write_calendar", "remind_me":
		step.Does = append(step.Does, notdone.Calendar)
	}

	tool, known := b.Agent.Registry.Get(name)
	if !known {
		step.Unseen = true

		return step
	}

	for _, a := range tools.ActionsOf(tool, args) {
		switch a {
		case rules.Send, rules.Post:
			step.Does = append(step.Does, notdone.Sent)
		case rules.Delete:
			step.Does = append(step.Does, notdone.Deleted)
		case rules.Purchase:
			step.Does = append(step.Does, notdone.Paid)
		}
	}

	_, added := tool.(tools.Replaceable)
	_, skill := tool.(interface{ ASkill() bool })

	step.Unseen = unseenTools[name] || added && !skill
	step.Changes = !lookingTools[name] && !skill

	return step
}

// doneBefore is what this conversation has done, and what the record holds
// at all. A draft sent from the Mail page counts for both: its person
// pressed Send while this conversation was open, or at another time.
func (b *Brain) doneBefore(conversationID int64, history []store.Message) (here, ever map[notdone.Kind]bool) {
	here, ever = map[notdone.Kind]bool{}, map[notdone.Kind]bool{}

	deeds, err := b.DB.Deeds(store.DeedFilter{Limit: 1000})
	if err != nil {
		b.Log.Debug("the record could not be read", "error", err)
	}

	mine, err := b.DB.Deeds(store.DeedFilter{Conversation: conversationID, Limit: 1000})
	if err != nil {
		b.Log.Debug("the record could not be read", "error", err)
	}

	for _, d := range append(deeds, mine...) {
		if d.Outcome != agent.DeedDone {
			continue
		}

		// Its arguments are not kept whole, so what a command did is not
		// told apart: it is unseen, whatever it was.
		step := b.stepDid(d.Tool, nil, false, "")

		for _, k := range notdone.Kinds {
			if !step.May(k) {
				continue
			}

			ever[k] = true

			if d.ConversationID == conversationID {
				here[k] = true
			}
		}
	}

	var began time.Time
	if len(history) > 0 {
		began = history[0].CreatedAt
	}

	if sent, err := b.DB.Drafts(store.DraftSent, 50); err == nil {
		for _, d := range sent {
			ever[notdone.Sent] = true

			if !began.IsZero() && d.SentAt != nil && d.SentAt.After(began) {
				here[notdone.Sent] = true
			}
		}
	}

	return here, ever
}

// waitsIn is what waits for a yes on a card of this conversation.
func (b *Brain) waitsIn(conversationID int64) map[notdone.Kind]bool {
	out := map[notdone.Kind]bool{}

	list, err := b.DB.PendingInvocations()
	if err != nil {
		return out
	}

	for _, i := range list {
		if i.ConversationID != conversationID {
			continue
		}

		for _, k := range b.stepDid(i.Tool, json.RawMessage(i.Arguments), false, "").Does {
			out[k] = true
		}
	}

	return out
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

		if len(history[i].Sources) == 0 || json.Unmarshal(history[i].Sources, &list) != nil {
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
