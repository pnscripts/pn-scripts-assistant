package tools

import "sort"

/*
 * The groups of tools that are switched off until somebody asks for them.
 *
 * Until 1.5.0 everything built was offered to everybody. That served the
 * people who built it: hiring experts and building games, checking a title
 * for originality, a Bulgarian VAT month. Somebody who wants their files
 * read and their mail summed up paid for all of it on every turn, in
 * descriptions the model had to read and names it could pick by mistake.
 * And a few of these are the most dangerous things the program can do
 * (clicking, typing, a browser signed in as its owner, root), offered by
 * default to a model that had no need of them.
 *
 * Nothing is removed. A group is switched on in Settings, at the computer,
 * or by a profile that needs it (1.6.0, package profiles), and from then on
 * it is exactly what it was. Somebody who had already used a group before
 * upgrading keeps it on (see brain.keepTheGroupsAlreadyUsed).
 *
 * 1.5.0 announced that 2.0.0 would remove five of these (development,
 * originality, books, study, subtitles), each only if the count showed
 * nobody used it. Then profiles came, and the owner decided on 06.12.2026
 * that a group a profile switches on stays. Every one of the five has a
 * profile, so 2.0.0 removes none of them and the marking is gone.
 *
 * Switching is not offered to the model: a conversation that could switch
 * on "control the computer" is a conversation somebody else could have.
 */
type Extra struct {
	// ID is what is kept in the settings: lower case, one word.
	ID string

	// Tools are the names in the group.
	Tools []string
}

// Extras are the groups, in the order Settings shows them.
func Extras() []Extra {
	return []Extra{
		{ID: "development", Tools: []string{
			"hire_agent", "confirm_hire", "inspect_project", "plan_project", "start_project",
			"game_engines", "game_docs", "game_check", "game_build",
			"godot_status", "godot_docs", "godot_build",
		}},
		{ID: "originality", Tools: []string{
			"check_name", "closest_titles", "compare_pictures", "compare_melody",
			"write_originality_report", "audit_originality",
		}},
		{ID: "books", Tools: []string{"record_invoice", "import_invoices", "vat_summary"}},
		{ID: "study", Tools: []string{"lesson", "quiz", "check_answer", "study_progress"}},
		{ID: "subtitles", Tools: []string{"films_without_subtitles", "make_subtitles"}},
		{ID: "pictures", Tools: []string{"make_a_picture", "make_a_video"}},
		{ID: "computer", Tools: []string{
			"list_windows", "open_app", "click", "type_text", "scroll", "look_at_screen",
		}},
		{ID: "browser", Tools: []string{"drive_browser"}},
		{ID: "admin", Tools: []string{"run_as_admin"}},
	}
}

// ExtraOf is the group a tool belongs to, or empty.
func ExtraOf(tool string) string {
	for _, e := range Extras() {
		for _, name := range e.Tools {
			if name == tool {
				return e.ID
			}
		}
	}

	return ""
}

// ExtraIDs are the groups' names, sorted.
func ExtraIDs() []string {
	var out []string

	for _, e := range Extras() {
		out = append(out, e.ID)
	}

	sort.Strings(out)

	return out
}

// IsExtra is whether there is a group of this name.
func IsExtra(id string) bool {
	for _, e := range Extras() {
		if e.ID == id {
			return true
		}
	}

	return false
}

/*
 * ApplyExtras hides every group that is not on and shows every one that is.
 * Called at the start and whenever the setting changes, so a switch takes
 * effect on the next turn without a restart.
 */
func (r *Registry) ApplyExtras(on []string) {
	lit := map[string]bool{}

	for _, id := range on {
		lit[id] = true
	}

	for _, e := range Extras() {
		r.Hide(!lit[e.ID], e.Tools...)
	}
}

/*
 * Merges are the tools offered as one: eighteen since 1.5.0, and three more
 * since 2.0.0 (background, pdf_form, integrations), each a family with one
 * shape whose parts cost more apart than together, measured in what the
 * model is sent (brain.TestWhatTheModelIsShown).
 *
 * Written here, once, because three things must agree about them: what the
 * brain registers, what the tests hold it to, and what the pages call them.
 */
func Merges() []Merged {
	return []Merged{
		{
			Name: "calendar_read",
			Lead: "Look at what is on and what is coming up.",
			Parts: []Part{
				{Tool: "what_is_next", Actions: []string{"everything"}, Default: true,
					Says: "appointments in the diary and the online calendar, reminders and to-dos that are due, in time order, for a number of days ahead (default 7)"},
				{Tool: "what_is_on", Actions: []string{"diary"}, With: []string{"from"},
					Says: "the assistant's own diary from a day (today, tomorrow, a date) for a number of days, with each entry's number"},
				{Tool: "read_calendar", Actions: []string{"online"},
					Says: "only the owner's online calendar, for a period further ahead"},
			},
		},
		{
			Name: "calendar_write",
			Lead: "Put an appointment in the diary, move it or cancel it. Not for reminders, which speak at a moment (remind).",
			Parts: []Part{
				{Tool: "put_in_the_diary", Actions: []string{"add"}, Default: true,
					Says: "a new entry in the assistant's own diary: title and starts are needed"},
				{Tool: "change_the_diary", Actions: []string{"change"}, With: []string{"id", "cancel"},
					Says: "move, rename or cancel an entry by its number from calendar_read"},
				{Tool: "write_calendar", Actions: []string{"online"},
					Says: "a new appointment in the owner's online calendar, where their phone will show it; it never changes or deletes anything there"},
			},
		},
		{
			Name: "remind",
			Lead: "Reminders the assistant says out loud when the time comes.",
			Parts: []Part{
				{Tool: "remind_me", Actions: []string{"set"}, Default: true,
					Says: "remind the owner of something (what) at a time in plain words (when)"},
				{Tool: "list_reminders", Actions: []string{"list"},
					Says: "the reminders that have not happened yet, soonest first"},
				{Tool: "forget_reminder", Actions: []string{"cancel"},
					Says: "cancel one by its number from the list"},
			},
		},
		{
			Name: "todo",
			Lead: "Keep the owner's to-do lists (shopping, home, work, or the general one). For things with an hour use calendar_write or remind.",
			Parts: []Part{
				{Tool: "todo", Actions: []string{"add", "done", "undo", "remove"},
					Says: "add an item (optionally due on a day), tick one off, undo that, or remove it; an item is named by its number or by a few of its words"},
				{Tool: "list_todos", Actions: []string{"list"}, Default: true,
					Says: "show the lists, or one list, with what is still open"},
			},
		},
		{
			Name: "read_mail",
			Lead: "Read the owner's mail.",
			Parts: []Part{
				{Tool: "mail_digest", Actions: []string{"new"}, Default: true,
					Says: "sum up new mail since a number of hours ago (default 24): what looks suspicious, what needs a reply, and the rest by sender, each with a reference to read it or to draft a reply"},
				{Tool: "read_mailbox", Actions: []string{"folders", "list", "read"},
					Says: "Thunderbird's folders on this computer, with no password and nothing sent anywhere: every folder; the messages of a folder newest first (limit, search); one message by its number"},
				{Tool: "read_email", Actions: []string{"inbox"},
					Says: "the newest messages on the mail server (count), or one of them in full by its number"},
			},
		},
		{
			Name: "send_mail",
			Lead: "Send mail from the owner's address. The owner sees the whole message and agrees each time.",
			Parts: []Part{
				{Tool: "send_draft", Actions: []string{"draft"}, With: []string{"id"}, Default: true,
					Says: "send one waiting draft by its number, exactly as it stands"},
				{Tool: "send_email", Actions: []string{"new"}, With: []string{"to"},
					Says: "send a new message: to, subject and body"},
			},
		},
		{
			Name: "translate",
			Lead: "Translate into another language (to: en, bg, de, fr…) using the owner's glossary, checking afterwards that every glossary term, number, address and link survived.",
			Parts: []Part{
				{Tool: "translate", Actions: []string{"text"}, Default: true,
					Says: "translate the text given"},
				{Tool: "translate_document", Actions: []string{"file"}, With: []string{"path"},
					Says: "translate a file (path: .txt, .md, .srt, .vtt, .docx, .odt) into a new file beside it, keeping its layout; it never replaces a file, and a long document takes minutes, so offer to run it with background"},
			},
		},
		{
			Name: "glossary",
			Lead: "The owner's glossary: how a word or phrase is always translated into a language.",
			Parts: []Part{
				{Tool: "glossary", Actions: []string{"show"}, Default: true,
					Says: "show it for one target language or all; or, given an original and its translation, check that every term, number and link was kept"},
				{Tool: "change_glossary", Actions: []string{"change"}, With: []string{"source"},
					Says: "add a term (source, target, to), or remove one with remove=true; a target equal to the source means it is never translated"},
			},
		},
		{
			Name: "proofread",
			Lead: "Look over English or Bulgarian text; it changes nothing.",
			Parts: []Part{
				{Tool: "proofread", Actions: []string{"check"}, Default: true,
					Says: "find the spelling, punctuation and grammar slips that rules can prove, each with a reason, and return the text with only the sure corrections; with a tone or max_words it also checks those; give text, or the path of a .txt, .md, .docx, .odt or .pdf file"},
				{Tool: "polish_text", Actions: []string{"polish"},
					Says: "the last look before a text goes out in the user's name (a post, a comment, a message): takes out filler and repetition and points at placeholders, wrong weekdays and a machine talking about itself"},
			},
		},
		{
			Name: "change_a_setting",
			Lead: "Change how the assistant behaves or looks, or say how the settings stand when asked without a change. Privacy is not changed from a conversation.",
			Parts: []Part{
				{Tool: "change_a_setting", Actions: []string{"behaviour"}, Default: true,
					Says: "whether it speaks its answers aloud, needs its name every time, answers only its owner's voice, turns other sound down while it talks, stops hearing what this machine plays; which voice it uses and how loud"},
				{Tool: "set_appearance", Actions: []string{"colour"}, With: []string{"colour", "part"},
					Says: "the colour of a part of the interface (thinking line, core, speaking, listening, idle), named or hex"},
			},
		},
		{
			Name: "voice_status",
			Lead: "Say what the assistant measured about hearing and answering.",
			Parts: []Part{
				{Tool: "what_am_i_hearing", Actions: []string{"hearing"}, Default: true,
					Says: "what the microphone picked up lately and why each thing was answered or ignored (whose voice, what the machine was playing, how loud the room was)"},
				{Tool: "how_fast_can_you_answer", Actions: []string{"speed"},
					Says: "how long answering takes here, in its four waits, and what would make it quicker"},
			},
		},
		{
			Name: "voice_setup",
			Lead: "Change what the assistant listens for.",
			Parts: []Part{
				{Tool: "set_wake_word", Actions: []string{"wake_word"}, With: []string{"word"},
					Says: "choose the word that must be said before it answers, or clear it (empty or off) so it answers everything"},
				{Tool: "stop_hearing_this_machine", Actions: []string{"echo"},
					Says: "route what this machine plays through the echo canceller so the microphone stops hearing it; off=true puts the sound back"},
			},
		},
		{
			Name: "teach",
			Lead: "Write down something to follow from now on.",
			Parts: []Part{
				{Tool: "remember_how_to_do_this", Actions: []string{"procedure"}, With: []string{"how"},
					Says: "how a particular job is done here (name, when, how), followed the same way next time"},
				{Tool: "keep_a_rule", Actions: []string{"rule"}, With: []string{"rule"},
					Says: "a standing rule in the user's own words: something to always do, never do, or ask about first"},
			},
		},
		{
			Name: "taught",
			Lead: "List what the assistant has been taught.",
			Parts: []Part{
				{Tool: "what_ive_been_taught", Actions: []string{"procedures"}, Default: true,
					Says: "the ways of working that were written down"},
				{Tool: "my_rules", Actions: []string{"rules"},
					Says: "the user's standing rules being followed now"},
			},
		},
		{
			Name: "ask_coding_agent",
			Lead: "Hand something to a coding agent the user is signed in to on this computer. It does not see this conversation, and the user approves every hand-off.",
			Parts: []Part{
				{Tool: "ask_coding_agent", Actions: []string{"work"}, With: []string{"task", "folder"}, Default: true,
					Says: "one task for Claude Code, Codex or Cursor's agent in a folder the user chose, bringing back its answer and every file it changed; access is read (the default), folder, or full only when the user asked for it"},
				{Tool: "ask_claude", Actions: []string{"question"}, With: []string{"question"},
					Says: "one question for the user's own Claude, given only the files the user names and no tools; save_as only when the user asked for the answer to be saved"},
			},
		},
		{
			Name: "machine_status",
			Lead: "Look at how this computer stands; it stops and restarts nothing.",
			Parts: []Part{
				{Tool: "can_i_restart", Actions: []string{"restart"}, Default: true,
					Says: "whether the computer can be restarted now (a kernel waiting, drivers built, installs running, work not saved)"},
				{Tool: "leftover_processes", Actions: []string{"leftovers"},
					Says: "processes left running whose job looks over; stopping one is done by the owner on the Upkeep page"},
				{Tool: "watch_for_restart", Actions: []string{"watch"}, With: []string{"hours", "stop"},
					Says: "watch until a restart is safe and say so (hours, default 4; stop=true ends the watch)"},
			},
		},
		{
			Name: "machine_needs",
			Lead: "Say what this assistant runs on and whether it is here.",
			Parts: []Part{
				{Tool: "what_this_machine_needs", Actions: []string{"parts"}, Default: true,
					Says: "every piece (Ollama, the models, the voice, the recogniser) with whether it is installed, what it is for and how large it is"},
				{Tool: "list_models", Actions: []string{"models"},
					Says: "the language models installed and which one is used for what"},
				{Tool: "check_requirements", Actions: []string{"requirements"}, With: []string{"package", "recipe"},
					Says: "what a capability package or one recipe (godot, node) needs and whether each is here"},
			},
		},
		{
			Name: "install",
			Lead: "Install something this assistant runs on. It downloads in the background and the owner is asked first; look with machine_needs before, to use the exact name and say the size.",
			Parts: []Part{
				{Tool: "install_a_part", Actions: []string{"part"}, Default: true,
					Says: "one of the pieces by its exact name from machine_needs"},
				{Tool: "install_a_model", Actions: []string{"model"},
					Says: "a language model by its exact Ollama name, for example llama3.2:3b"},
				{Tool: "install_requirement", Actions: []string{"requirement"}, With: []string{"recipe"},
					Says: "one thing a piece of work needs, from the recipes this program ships (node, git, pandoc…)"},
			},
		},
		{
			Name: "background",
			Lead: "Work that runs behind the conversation, for things that take minutes.",
			Parts: []Part{
				{Tool: "do_in_background", Actions: []string{"start"}, With: []string{"tool"},
					Says: "run another tool (tool, arguments, what) without making the owner wait: reading a folder, a long command, a big search; say what you are starting and carry on talking, the answer is announced when it is ready; never for a question that can be answered now"},
				{Tool: "list_background", Actions: []string{"list"}, Default: true,
					Says: "what is running and what recently finished; use when asked what you are doing, or whether something is done yet"},
				{Tool: "stop_background", Actions: []string{"stop"}, With: []string{"id"},
					Says: "stop one that is running, by its number from the list"},
			},
		},
		{
			Name: "pdf_form",
			Lead: "Read or fill a fillable PDF form (path).",
			Parts: []Part{
				{Tool: "pdf_form_fields", Actions: []string{"fields"}, Default: true,
					Says: "list each field's full name, kind (text, checkbox, radio, choice, signature), what it holds now, its choices, and whether it is read-only or required; changes nothing"},
				{Tool: "fill_pdf_form", Actions: []string{"fill"}, With: []string{"values"},
					Says: "save a filled copy as a new file (beside the form, \"(filled)\" after its name, unless out says where), with values by the field names exactly as fields gives them: text as it should read, yes/no for a checkbox, one of the choices for a radio group or a list; letters of any language are drawn with a font that has them; every value is read back from the new file before it is saved, and a value a field cannot take is said and the rest filled; the original is never changed; encrypted and signed PDFs are refused"},
			},
		},
		{
			Name: "integrations",
			Lead: "Integrations (MCP servers) that give the assistant more tools.",
			Parts: []Part{
				{Tool: "list_integrations", Actions: []string{"list"}, Default: true,
					Says: "which are approved and running, what each offers, which could be switched on from the catalogue, and the ones found in the owner's other programs (Claude Desktop, Claude Code, Cursor, VS Code)"},
				{Tool: "read_integration", Actions: []string{"read"}, With: []string{"uri"},
					Says: "one resource a running integration offers (integration, uri), by its address from the list"},
				{Tool: "activate_integration", Actions: []string{"switch_on"},
					Says: "switch on one from the catalogue by its id from the list (integration); always asks the owner first, saying what it runs and where"},
				{Tool: "acquire_integration", Actions: []string{"find"}, With: []string{"kind"},
					Says: "find and add one of a kind a step needs (kind: a short word such as sqlite, git or time, never the user's text) from the built-in catalogue or the official MCP registry: only trusted publishers, pinned versions from npm or PyPI, programs on this machine that need no account; given to the named specialist only (for), tools that say they destroy left out"},
			},
		},
	}
}

/*
 * OldNames is every name that still runs and is no longer offered, sorted:
 * the parts of the merged tools under the names they always had.
 *
 * 1.5.0 said these would go in 2.0.0. They stay. Measured for 2.0.0, they
 * cost the model nothing (a name that is not offered is not sent: see
 * TestTheOlderNamesCostTheModelNothing in the brain package), and a skill
 * somebody taught it, a rule or an automatic task that says "use
 * list_todos" would stop working the day they went. The one name that did
 * go is stop_leftover, which had nothing in its place.
 */
func OldNames() []string {
	seen := map[string]bool{}

	for _, m := range Merges() {
		for _, p := range m.Parts {
			if p.Tool != m.Name {
				seen[p.Tool] = true
			}
		}
	}

	out := make([]string, 0, len(seen))

	for name := range seen {
		out = append(out, name)
	}

	sort.Strings(out)

	return out
}

/*
 * Removed are the names the program no longer has at all, sorted. A brain
 * written by an earlier version can still name one: in its count of calls,
 * in what it did, in a standing permission, in a question left waiting.
 * None of those breaks (a name that is not registered is refused where every
 * unknown name is), and the pages say "removed" rather than pretend the
 * name is still offered.
 */
func Removed() []string { return []string{"stop_leftover"} }

// IsRemoved is whether a name is one the program no longer has.
func IsRemoved(name string) bool {
	for _, gone := range Removed() {
		if gone == name {
			return true
		}
	}

	return false
}

// Arrange applies the merges to a registry.
func (r *Registry) Arrange() {
	for _, m := range Merges() {
		r.Merge(m)
	}
}
