package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/cite"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/notdone"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * attempts is every lasting deed a turn tried, in order, and how each ended.
 *
 * One begins with the call and is a refusal until it is said to have waited
 * or run: the loop turns a call away in a dozen places, and one more place
 * added later must not be the one that forgets to say so. Why it was turned
 * away is what the model was told.
 */
type attempts struct {
	lang string
	list []attempt

	// preface is what the program says before the answer (WithPreface).
	preface *preface

	// part is the files that were read only in part, each once.
	part []tools.Partly
}

func (a *attempts) partly(p tools.Partly) {
	if !slices.Contains(a.part, p) {
		a.part = append(a.part, p)
	}
}

// partSaid tells the person which of what was read was not read whole.
func (a *attempts) partSaid(bg bool) []string {
	var out []string

	for _, p := range a.part[:min(len(a.part), 3)] {
		out = append(out, PartSaid(p, bg))
	}

	return out
}

// PartSaid is that sentence for one file.
func PartSaid(p tools.Partly, bg bool) string {
	name := filepath.Base(p.Path)

	switch {
	case bg && p.Damaged:
		return "„" + name + "“ е прочетен само отчасти, защото файлът е повреден."
	case bg:
		return "„" + name + "“ е прочетен само отчасти, защото е много дълъг."
	case p.Damaged:
		return "“" + name + "” was read only in part, because the file is damaged."
	}

	return "“" + name + "” was read only in part, because it is very long."
}

type attempt struct {
	deed    notdone.Deed
	lasting bool
	settled bool
	name    string
}

// Unfinished is a turn that failed after it had tried something lasting:
// what was done is told all the same.
type Unfinished struct {
	Err     error
	Account string
	Steps   []Step
}

func (u *Unfinished) Error() string { return u.Err.Error() }
func (u *Unfinished) Unwrap() error { return u.Err }

func langOf(bg bool) string {
	if bg {
		return "bg"
	}

	return "en"
}

func (a *attempts) begin(name string, t tools.Tool, args json.RawMessage, messages []llm.Message) {
	a.close(messages)
	a.list = append(a.list, attempt{name: name})
	a.now(name, t, args)
}

// now reads the call again, once its arguments are the ones it will run with.
func (a *attempts) now(name string, t tools.Tool, args json.RawMessage) {
	last := &a.list[len(a.list)-1]
	last.deed, last.lasting = tools.DeedOf(name, t, args, a.lang)
	last.deed.At = time.Now()
}

// close settles a call that neither ran nor waits as refused.
func (a *attempts) close(messages []llm.Message) {
	if len(a.list) == 0 || a.list[len(a.list)-1].settled {
		return
	}

	last := &a.list[len(a.list)-1]
	last.settled = true
	last.deed.Outcome = notdone.Refused

	if n := len(messages); n > 0 && messages[n-1].Role == llm.RoleTool {
		last.deed.Why = messages[n-1].Content
	}
}

func (a *attempts) waits() {
	last := &a.list[len(a.list)-1]
	last.settled, last.deed.Outcome = true, notdone.Waiting
}

func (a *attempts) end(name, said string, evidence []store.Evidence, err error) {
	last := &a.list[len(a.list)-1]
	last.settled = true
	last.deed = tools.Ended(last.deed, name, said, evidence, err)
}

// last is the deed of the call in hand, empty for one that only looks.
func (a *attempts) last() notdone.Deed {
	if last := a.list[len(a.list)-1]; last.lasting {
		return last.deed
	}

	return notdone.Deed{}
}

func (a *attempts) ended(messages []llm.Message) []notdone.Deed {
	a.close(messages)

	var out []notdone.Deed

	for _, one := range a.list {
		if one.lasting {
			out = append(out, one.deed)
		}
	}

	return out
}

/*
 * account puts the program's own words above the answer: what was done and
 * what was not, from the records; and where there is no record, one plain
 * fact against an answer that claims a deed (package notdone).
 *
 * Here and not in the conversation, so that every turn has it: spoken,
 * kept, on the phone, for another program, and the answer of a step of an
 * automatic task or a project.
 */
func (l *Loop) account(conversationID int64, brief Brief, messages []llm.Message, tried *attempts, result *Result) {
	asked := brief.Asked
	if asked == "" {
		asked = lastUserMessage(messages)
	}

	deeds := tried.ended(messages)
	bg := notdone.Bulgarian(asked, result.Reply)

	var out []string

	// Over a card too: what is to be sent may hold what the model guessed.
	// Over any other answer it is put by the caller.
	first := ""
	if tried.preface != nil && result.WaitingForApproval() {
		first = tried.preface.text()
	}

	if notdone.Denied(result.Reply, deeds) {
		out, result.Reply = append(out, notdone.Everything(deeds, bg)), ""
	} else {
		result.Reply = notdone.Own(result.Reply)

		if s := notdone.Account(deeds, result.cardAlone, bg); s != "" {
			out = append(out, s)
		}
	}

	turn := notdone.Turn{Asked: asked, Reply: result.Reply, Deeds: deeds}
	if brief.Asked == "" {
		turn.Above, turn.AboveAsked = above(messages)
	}

	if l.DoneBefore != nil {
		turn.Before = func(k notdone.Kind) bool { return l.DoneBefore(conversationID, k) }
	}

	// A question put to the person, and a card alone, claim nothing.
	if !result.Asked && !result.cardAlone {
		for _, s := range []string{notdone.Contradicted(turn), notdone.Claimed(turn)} {
			if s != "" {
				out = append(out, s)
			}
		}
	}

	out = append(out, tried.partSaid(bg)...)

	if first == "" && len(out) == 0 {
		return
	}

	result.Account = strings.TrimSpace(first + strings.Join(out, " "))
	result.Reply = strings.TrimSpace(result.Account + "\n\n" + result.Reply)
}

// above is the answer that stands before what the person said last, and what
// that answered.
func above(messages []llm.Message) (answer, asked string) {
	now := true

	for i := len(messages) - 1; i >= 0; i-- {
		switch m := messages[i]; {
		case m.Role == llm.RoleUser && now:
			now = false
		case now:
		case m.Role == llm.RoleUser:
			return answer, m.Content
		case m.Role == llm.RoleAssistant && answer == "":
			answer = m.Content
		}
	}

	return answer, ""
}

/* ---------- the mail a conversation has seen ---------- */

// handed is what a tool may ask about the conversation it is called in; seen
// collects the mail it fetches, or is nil for a call that only prepares.
func (l *Loop) handed(ctx context.Context, conversationID int64, messages []llm.Message, seen *[]tools.SeenMail, partly func(tools.Partly)) context.Context {
	ctx = tools.InConversation(ctx, conversationID)
	ctx = tools.WithWords(ctx, lastUserMessage(messages))

	shown := MailSeenIn(l.DB, conversationID)
	if seen != nil {
		shown.Saw = func(m tools.SeenMail) { *seen = append(*seen, m) }
	}

	return tools.WithPartly(tools.WithShown(ctx, shown), partly)
}

// keepAnswer keeps an answer, and beside it what the program wrote above it.
func (l *Loop) keepAnswer(conversationID int64, result Result) {
	id, err := l.DB.AddMessage(conversationID, llm.RoleAssistant, result.Provider, result.Model, result.Reply)

	if err == nil && result.Account != "" {
		err = l.DB.SetAccount(id, result.Account)
	}

	if err != nil {
		l.Log.Warn("could not keep an answer", "error", err)
	}
}

// mailSeen marks the messages a mail tool fetched, among a kept message's
// sources: they are where its text came from, and go when it goes.
const mailSeen cite.Kind = "mail seen"

func (l *Loop) keepSeen(message int64, seen []tools.SeenMail) {
	if len(seen) == 0 {
		return
	}

	list := make([]cite.Source, len(seen))
	for i, m := range seen {
		list[i] = cite.Source{Kind: mailSeen, Title: m.Account, Where: m.Ref, Excerpt: m.Key}
	}

	if err := l.DB.SetSources(message, list); err != nil {
		l.Log.Warn("could not keep which mail was read", "error", err)
	}
}

// MailSeenIn finds the mail a conversation has fetched or listed. The newest
// time a reference was seen counts: the number may have moved since.
func MailSeenIn(db *store.DB, conversationID int64) tools.Shown {
	return tools.Shown{Seen: func(ref, account string) (tools.SeenMail, bool) {
		if db == nil || conversationID == 0 {
			return tools.SeenMail{}, false
		}

		history, err := db.History(conversationID)
		if err != nil {
			return tools.SeenMail{}, false
		}

		for i := len(history) - 1; i >= 0; i-- {
			var list []cite.Source

			if history[i].Role != llm.RoleTool || len(history[i].Sources) == 0 || json.Unmarshal(history[i].Sources, &list) != nil {
				continue
			}

			for _, s := range list {
				if s.Kind == mailSeen && s.Where == ref && s.Title == account {
					return tools.SeenMail{Ref: ref, Account: account, Key: s.Excerpt}, true
				}
			}
		}

		return tools.SeenMail{}, false
	}}
}
