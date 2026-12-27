package tools

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"pn-scripts-assistant/internal/brain/notdone"
	"pn-scripts-assistant/internal/brain/rules"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * Deeding is a tool that says itself which lasting deed a call is, when its
 * arguments alone do not (a draft is named by its number only).
 */
type Deeding interface {
	DeedOf(args json.RawMessage) notdone.Deed
}

/*
 * DeedOf is the lasting deed a call is, as package notdone tells it to the
 * person: what kind, to whom or to what. ok is false for a call that only
 * looks. t is nil for a tool that does not exist, which a small model may
 * well have named: it is then judged by its name.
 *
 * Read from the call alone, before it runs, so a call that is refused, that
 * fails and that works are named the same.
 */
func DeedOf(name string, t Tool, args json.RawMessage, lang string) (d notdone.Deed, ok bool) {
	a := map[string]any{}
	_ = json.Unmarshal(args, &a)

	text := func(key string) string {
		switch v := a[key].(type) {
		case nil:
			return ""
		case string:
			return strings.TrimSpace(v)
		case []any:
			var out []string
			for _, x := range v {
				out = append(out, fmt.Sprint(x))
			}

			return strings.Join(out, ", ")
		default:
			return fmt.Sprint(v)
		}
	}

	named := func(kind notdone.Kind, what, about string) notdone.Deed {
		d := notdone.Deed{Kind: kind, What: what, About: about}
		if what != "" {
			d.Key = strings.ToLower(strings.Join(strings.Fields(what+"\x00"+about), " "))
		}

		return d
	}

	if own, says := t.(Deeding); says {
		return own.DeedOf(args), true
	}

	path := func(kind notdone.Kind) notdone.Deed {
		p := bare(text("path"))
		if p == "" {
			return notdone.Deed{Kind: kind}
		}

		d := named(kind, filepath.Base(p), filepath.Dir(p))
		d.Key = filepath.Clean(p)

		return d
	}

	switch name {
	case "send_email", "send_mail":
		return named(notdone.Sent, text("to"), text("subject")), true
	case "draft_reply":
		d := named(notdone.Drafted, orEither(text("to"), text("answers")), text("subject"))
		if text("to") == "" && d.What != "" {
			d.What = Say(lang, "a reply", "отговор")
		}

		return d, true
	case "customer_reply":
		if text("to") == "" && text("answers") == "" {
			return notdone.Deed{}, false
		}

		what := orEither(text("to"), Say(lang, "a reply to a customer", "отговор до клиент"))

		return named(notdone.Drafted, what, shortText(text("message"), 40)), true
	case "write_calendar":
		// Another calendar than the diary here: one does not stand for the other.
		d := named(notdone.Calendar, text("title"), text("starts"))
		if d.What != "" {
			d.What += Say(lang, " (online)", " (онлайн)")
			d.Key += "\x00online"
		}

		return d, true
	case "put_in_the_diary", "calendar_write":
		return named(notdone.Calendar, text("title"), text("starts")), true
	case "change_the_diary":
		what := orEither(text("title"), Say(lang, "entry ", "запис ")+text("id"))

		return named(notdone.Moved, what, text("id")+" "+text("starts")+" "+text("cancel")), true
	case "remind_me", "remind":
		return named(notdone.Reminder, text("what"), text("when")), true
	case "write_file", "write_document":
		return path(notdone.Saved), true
	case "edit_file", "edit_document":
		// Two changes to one file are two: the second made does not make the
		// first.
		d := path(notdone.Changed)
		if d.Key != "" {
			d.Key += "\x00" + canonical(args)
		}

		return d, true
	}

	if t == nil {
		kinds := map[string]notdone.Kind{rules.Send: notdone.Sent, rules.Delete: notdone.Deleted, rules.Purchase: notdone.Paid, rules.Files: notdone.Saved}

		for _, action := range nameActions(name) {
			if kind, known := kinds[action]; known {
				what := ""
				for _, key := range []string{"to", "recipient", "path", "file", "name", "title"} {
					what = orEither(what, text(key))
				}

				return named(kind, what, text("subject")), true
			}
		}

		return notdone.Deed{}, false
	}

	if !lasting(name, t, a) {
		return notdone.Deed{}, false
	}

	d = notdone.Deed{Kind: notdone.Other, What: firstLine(SummaryIn(t, args, lang)), Key: name + "\x00" + canonical(args)}

	acts := ActionsOf(t, args)

	if unseenEnd(name, t) {
		d.Kind, d.Unseen = notdone.Ran, true

		// A command that only looks may fail and be tried another way: that
		// is work, not a deed that was not done.
		d.Quiet = true
		for _, act := range acts {
			d.Quiet = d.Quiet && act == rules.Files
		}

		return d, true
	}

	for _, act := range acts {
		if act == rules.Purchase {
			d.Kind = notdone.Paid
		}
	}

	return d, true
}

// unseenTools do something the program cannot see the end of.
var unseenTools = map[string]bool{
	"run_command": true, "run_as_admin": true, "drive_browser": true, "click": true, "type_text": true,
	"use_program": true, "ask_claude": true, "ask_coding_agent": true, "do_in_background": true,
	"open_app": true, "set_device": true, "decide_waiting": true, "start_project": true,
}

func unseenEnd(name string, t Tool) bool {
	_, added := t.(Replaceable)
	_, skill := t.(interface{ ASkill() bool })

	return unseenTools[name] || added && !skill
}

// quietlyLasting are the tools that ask nobody and still keep, change or
// start something.
var quietlyLasting = map[string]bool{
	"todo": true, "forget_reminder": true, "set_appearance": true, "set_wake_word": true, "watch_for_restart": true,
	"learn_from_folder": true, "plan_a_goal": true, "stop_background": true, "do_in_background": true, "decide_waiting": true,
}

// lasting reports a call that changes something. A tool that is asked about
// because of what it can do may still only look in this call.
func lasting(name string, t Tool, args map[string]any) bool {
	if name == "places_it_learns_from" || name == "game_check" || name == "films_without_subtitles" {
		action, _ := args["action"].(string)

		return action != "" && action != "list" && action != "show"
	}

	if _, skill := t.(interface{ ASkill() bool }); skill {
		return false
	}

	return t.Risk() == Mutating || quietlyLasting[name] || unseenEnd(name, t)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")

	return line
}

func canonical(args json.RawMessage) string {
	var v any

	if json.Unmarshal(args, &v) != nil {
		return string(args)
	}

	out, _ := json.Marshal(v)

	return string(out)
}

/*
 * Ended is a deed after its call answered. Two tools answer without an error
 * when part of it was not done: a customer's reply is written and not kept
 * as a draft, and a decision could not be carried out.
 */
func Ended(d notdone.Deed, name, said string, err error) notdone.Deed {
	d.Outcome = notdone.Done

	switch {
	case err != nil:
		d.Outcome, d.Why = notdone.Failed, err.Error()
	case name == "customer_reply" && strings.Contains(said, "Not kept as a draft: ") && !strings.Contains(said, "\nKept as draft "):
		d.Outcome, d.Why = notdone.Failed, ErrNotRead.Error()
	case name == "decide_waiting" && strings.Contains(said, "could not decide"):
		d.Outcome, d.Why, d.Quiet = notdone.Failed, said, false
	}

	return d
}

// DeedOf names the draft by whom it is for: its number says nothing.
func (t SendDraft) DeedOf(raw json.RawMessage) notdone.Deed {
	var a draftArgs

	_ = json.Unmarshal(raw, &a)

	if t.Desk.Drafts != nil {
		if dr, err := t.Desk.Drafts.Draft(a.ID); err == nil {
			return sentTo(dr)
		}
	}

	return notdone.Deed{Kind: notdone.Sent, What: fmt.Sprintf("№ %d", a.ID), Key: fmt.Sprintf("draft %d", a.ID)}
}

func sentTo(dr store.Draft) notdone.Deed {
	raw, _ := json.Marshal(map[string]string{"to": dr.To, "subject": dr.Subject})
	d, _ := DeedOf("send_email", nil, raw, "en")

	return d
}
