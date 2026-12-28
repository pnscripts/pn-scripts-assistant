package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	mailer "pn-scripts-assistant/internal/brain/mail"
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

	// What it is known by: to is what it was for, written one way.
	known := func(d notdone.Deed, to string) notdone.Deed {
		if d.What != "" {
			d.To = to
			d.Key = to + "\x00" + oneWay(d.About) + "\x00" + oneWay(d.Text)
		}

		return d
	}

	named := func(kind notdone.Kind, what, about string) notdone.Deed {
		return known(notdone.Deed{Kind: kind, What: what, About: about}, oneWay(what))
	}

	letter := func(kind notdone.Kind, to string) notdone.Deed {
		return known(notdone.Deed{Kind: kind, What: to, About: text("subject"), Text: orEither(text("body"), text("message"))}, addresses(to))
	}

	timed := func(kind notdone.Kind, what, when string) notdone.Deed {
		d := named(kind, what, when)
		if d.Key != "" {
			d.Key = d.To + "\x00" + hourOf(when)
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
		d.To, d.Key = filepath.Clean(p), filepath.Clean(p)

		return d
	}

	switch name {
	case "send_email", "send_mail":
		return letter(notdone.Sent, text("to")), true
	case "draft_reply":
		d := letter(notdone.Drafted, orEither(text("to"), text("answers")))
		if text("to") == "" && d.What != "" {
			d.What = Say(lang, "a reply", "отговор")
		}

		return d, true
	case "customer_reply":
		if text("to") == "" && text("answers") == "" {
			return notdone.Deed{}, false
		}

		what := orEither(text("to"), Say(lang, "a reply to a customer", "отговор до клиент"))

		d := letter(notdone.Drafted, what)
		d.To = addresses(orEither(text("to"), text("answers")))
		d.Key = d.To + "\x00" + oneWay(d.Text)

		return d, true
	case "write_calendar":
		// Another calendar than the diary here: one does not stand for the other.
		d := timed(notdone.Calendar, text("title"), text("starts"))
		if d.What != "" {
			d.What += Say(lang, " (online)", " (онлайн)")
			d.To += "\x00online"
			d.Key += "\x00online"
		}

		return d, true
	case "put_in_the_diary", "calendar_write":
		return timed(notdone.Calendar, text("title"), text("starts")), true
	case "change_the_diary":
		what := orEither(text("title"), Say(lang, "entry ", "запис ")+text("id"))

		d := named(notdone.Moved, what, text("starts"))
		d.To, d.Key = text("id"), text("id")+"\x00"+canonical(args)

		return d, true
	case "remind_me", "remind":
		return timed(notdone.Reminder, text("what"), text("when")), true
	case "write_file", "write_document":
		return path(notdone.Saved), true
	case "edit_file", "edit_document":
		// Two changes to one file are two: the second made does not make the
		// first.
		d := path(notdone.Changed)
		if d.Key != "" {
			d.Text = strings.Trim(orEither(text("old"), text("find"))+" → "+orEither(text("new"), text("replace")), " →")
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

	d = notdone.Deed{Kind: notdone.Other, What: firstLine(SummaryIn(t, args, lang)), To: name, Key: name + "\x00" + canonical(args)}

	if unseenEnd(name, t) {
		return ran(d, name, t, args), true
	}

	for _, act := range ActionsOf(t, args) {
		if act == rules.Purchase {
			d.Kind = notdone.Paid
		}
	}

	return d, true
}

// unseenTools start something else, which does the work.
var unseenTools = map[string]bool{
	"run_command": true, "run_as_admin": true, "drive_browser": true, "click": true, "type_text": true,
	"use_program": true, "ask_claude": true, "ask_coding_agent": true, "do_in_background": true,
	"open_app": true, "set_device": true, "decide_waiting": true, "start_project": true,
}

// neverTold are those of them that answer before the end, or cannot see it.
var neverTold = map[string]bool{
	"drive_browser": true, "click": true, "type_text": true, "do_in_background": true, "open_app": true, "start_project": true,
}

/*
 * ran is a call that started something else: what that may have done, by
 * what it was given. Only that much leaves an answer's words alone; "cp"
 * sends no mail, whatever is said after it.
 */
func ran(d notdone.Deed, name string, t Tool, args json.RawMessage) notdone.Deed {
	d.Kind = notdone.Ran

	switch name {
	case "run_command", "run_as_admin":
		return ranCommand(d, args)
	case "decide_waiting":
		d.Unseen = true
	case "use_program":
		d.May = []notdone.Kind{notdone.Saved}

		return d
	case "open_app", "set_device":
	case "start_project":
		d.May = []notdone.Kind{notdone.Saved}
	case "ask_claude":
		var a struct {
			SaveAs string `json:"save_as"`
		}

		if _ = json.Unmarshal(args, &a); a.SaveAs != "" {
			d.May = []notdone.Kind{notdone.Saved}

			return d
		}
	case "ask_coding_agent", "do_in_background":
		d.May, d.Opaque = append(kindsIn(string(args)), notdone.Saved, notdone.Deleted), true

		return d
	case "drive_browser", "click", "type_text":
		d.May, d.Opaque = kindsIn(string(args)), true
	default:
		// Somebody else's tool says by its name what it does, and by its
		// arguments when it is one that runs anything.
		words := theWords(name)
		d.May, d.Opaque = kindsIn(name), slices.ContainsFunc(words, func(w string) bool { return runsAnything[w] })

		if d.Opaque {
			d.May = append(d.May, kindsIn(string(args))...)
		}

		if t.Risk() == Mutating {
			return d
		}
	}

	// One that only looks may fail and be tried another way: that is work,
	// not a deed that was not done.
	d.Quiet = !slices.ContainsFunc(ActionsOf(t, args), func(act string) bool { return act != rules.Files })

	return d
}

var runsAnything = map[string]bool{
	"run": true, "execute": true, "exec": true, "eval": true, "evaluate": true, "script": true, "shell": true, "command": true,
	"click": true, "press": true, "type": true, "fill": true, "submit": true, "call": true, "workflow": true, "browser": true,
}

// lookers only look. The list is for what may be told after they ran, not
// for what their code means: see meant.
var lookers = setOf(`ls dir cat head tail less more grep egrep fgrep zgrep rg find fd locate which whereis type file stat wc sort uniq
	cut tr diff cmp comm test [ pgrep ps top df du free uptime uname date cal whoami id groups hostname printenv pwd cd echo printf
	true false sleep tree realpath readlink basename dirname md5sum sha1sum sha256sum jq awk lscpu lsusb lspci lsblk ss ping dig
	nslookup host history man whatis sensors journalctl seq column strings xxd od set export findstr where tasklist systeminfo`)

// does is what the common commands that change something do, and nothing
// else.
var does = func() map[string][]notdone.Kind {
	out := map[string][]notdone.Kind{}

	for w := range setOf(`cp mkdir touch tee ln tar zip unzip gzip gunzip xz 7z dd install convert magick ffmpeg pandoc pdftotext
		soffice libreoffice chmod chown truncate wget xcopy robocopy copy md`) {
		out[w] = []notdone.Kind{notdone.Saved}
	}

	for w := range setOf(`rm rmdir unlink shred trash trash-put gio del erase rd`) {
		out[w] = []notdone.Kind{notdone.Deleted}
	}

	for w := range setOf(`mv move ren rename sed git rsync`) {
		out[w] = []notdone.Kind{notdone.Saved, notdone.Deleted}
	}

	return out
}()

func setOf(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}

	return out
}

func ranCommand(d notdone.Deed, args json.RawMessage) notdone.Deed {
	var a commandArgs

	_ = json.Unmarshal(args, &a)

	if len(a.Argv) == 0 {
		// Its words are not known, so neither is what it does.
		d.Opaque = true

		return d
	}

	d.To, d.Line = ProgramName(a.Argv[0]), quotedArgv(a.Argv)

	left, changing, asking := budgetFor(a.Argv), 0, 0

	eachCommand(a.Argv, false, 0, left, func(argv []string) {
		program := ProgramName(argv[0])
		may, plain := does[program]

		switch {
		case meant(program, argv[1:]) || Destructive(argv) != "":
			changing++
		case !besides[program]:
			asking++
		}

		switch {
		case (lookers[program] || onlyLooks(program, argv[1:])) && Destructive(argv) == "" && !slices.ContainsFunc(argv, func(w string) bool { return strings.HasPrefix(w, "-exec") }):
		case plain:
			d.May = append(d.May, may...)
		case program == "sudo" || program == "pkexec" || program == "find" || program == "doas":
			// What stands behind it is said by itself.
			if Destructive(argv) != "" {
				d.May = append(d.May, notdone.Deleted)
			}
		default:
			d.Opaque = true
			d.May = append(d.May, kindsIn(strings.Join(argv, " "))...)
		}

		// "ls > list.txt" writes a file.
		if strings.Contains(strings.Join(argv, " "), ">") {
			d.May = append(d.May, notdone.Saved)
		}
	})

	if strings.Contains(strings.Join(a.Argv, " "), ">") {
		d.May = append(d.May, notdone.Saved)
	}

	if left.spent() {
		d.Opaque = true
	}

	// With something beside it that may be asking, whose code it was is not
	// known.
	d.Changes = changing > 0 && asking == 0 && !left.spent()
	d.Quiet = !d.Changes

	return d
}

// onlyLooks is a use of a program that changes nothing, of one that can.
func onlyLooks(program string, args []string) bool {
	switch program {
	case "sed":
		return !slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-i") || strings.HasPrefix(a, "--in-place") })
	case "git":
		for _, a := range args {
			if !strings.HasPrefix(a, "-") {
				return slices.Contains([]string{"status", "log", "diff", "show", "grep", "blame", "ls-files", "rev-parse", "describe", "shortlog"}, a)
			}
		}
	}

	return false
}

/*
 * meant reports a command that is meant to change something, by its words.
 * It is the only one whose bad end is told by itself: what is not known here
 * may be asking ("systemctl is-active"), and a code is then its answer.
 * There is no list of the programs that ask, which would never be whole.
 */
func meant(program string, args []string) bool {
	word := ""

	for i, a := range args {
		switch a {
		case "--help", "--version", "--dry-run", "--check", "--list", "/?":
			return false
		}

		// "git -C folder push"
		if word == "" && !strings.HasPrefix(a, "-") && (i == 0 || !strings.EqualFold(args[i-1], "-C") || program != "git") {
			word = strings.ToLower(a)
		}
	}

	is := func(words string) bool { return setOf(words)[word] }
	has := func(options string) bool {
		return slices.ContainsFunc(args, func(a string) bool { return setOf(options)[a] })
	}

	switch program {
	case "git":
		return is(`add commit push pull merge rebase checkout switch reset restore revert clean rm mv clone init cherry-pick`) && !has(`-n`)
	case "sed":
		return !onlyLooks(program, args)
	case "tar":
		return len(args) > 0 && !strings.Contains(strings.TrimLeft(args[0], "-"), "t") && !has(`--test-label --compare --diff`)
	case "unzip", "zip", "gzip", "gunzip", "xz":
		return !has(`-l -t -T -Z -v -lv -p -c -dc`)
	case "7z":
		return is(`a d e x u rn`)
	case "rsync", "robocopy":
		return !has(`-n -nv -avn --list-only /l /L`)
	case "wget":
		// Written to nowhere or to the answer, it only asks.
		return !has(`--spider - /dev/null`) && !slices.ContainsFunc(args, func(a string) bool {
			return strings.HasPrefix(a, "-") && (strings.HasSuffix(a, "O-") || strings.HasSuffix(a, "=-") || strings.HasSuffix(a, "/dev/null"))
		})
	case "ffmpeg", "magick", "convert":
		return writesLast(program, args)
	case "gio":
		return is(`trash remove copy move mkdir rename save set`)
	case "apt", "apt-get", "dnf", "yum", "zypper", "snap", "flatpak", "brew", "port", "winget", "choco", "scoop", "pip", "pip3", "pipx", "npm", "pnpm",
		"yarn", "gem", "composer", "cargo", "go", "apk":
		return is(`install uninstall remove purge upgrade add require refresh publish autoremove reinstall`) || word == "update" && program != "npm"
	case "pacman":
		return len(args) > 0 && (strings.HasPrefix(args[0], "-S") && !strings.HasPrefix(args[0], "-Ss") && !strings.HasPrefix(args[0], "-Si") || strings.HasPrefix(args[0], "-R") || strings.HasPrefix(args[0], "-U"))
	case "dpkg":
		return has(`-i -r -P --install --remove --purge`)
	case "systemctl", "service", "sc":
		return is(`start stop restart reload enable disable mask unmask`) || program == "service" && len(args) > 1 && setOf(`start stop restart reload`)[args[1]]
	case "kill", "pkill", "killall", "taskkill":
		return !has(`-0 -l`)
	case "gh":
		return len(args) > 1 && setOf(`create merge close delete edit comment upload`)[args[1]]
	case "docker", "podman":
		return is(`rm rmi start stop restart build pull push kill`)
	}

	return len(does[program]) > 0
}

// besides are what stands beside a command that changes something without a
// code of its own to tell.
var besides = setOf(`cd echo printf true sleep sudo pkexec doas export set env nohup`)

// writesLast reports a converter that was given something to write: its last
// word, when that is neither an option, nor what an option takes ("-i film"),
// nor nowhere; and beside it something to read.
func writesLast(program string, args []string) bool {
	if len(args) < 2 || program == "magick" && setOf(`identify compare`)[args[0]] {
		return false
	}

	last := args[len(args)-1]

	return !strings.HasPrefix(last, "-") && last != "/dev/null" && !strings.EqualFold(last, "nul") && !(program == "ffmpeg" && strings.HasPrefix(args[len(args)-2], "-"))
}

/*
 * fine is the highest code that still means a command worked: robocopy
 * counts what it copied in the codes up to 7, and unzip warns with 1. Only
 * when that one command is all there is, whatever starts it: in a chain, a
 * pipe or a loop another may have given the code.
 */
func fine(argv []string) int {
	var only []string

	commands, left := 0, budgetFor(argv)

	eachCommand(argv, false, 0, left, func(one []string) {
		if program := ProgramName(one[0]); program != "sudo" && program != "doas" && program != "pkexec" {
			only = one
			commands++
		}
	})

	if commands != 1 || left.spent() || !slices.Equal(only, argv) && moreThanOne.MatchString(psCall.ReplaceAllString(strings.Join(argv, " "), "$1")) {
		return 0
	}

	switch ProgramName(only[0]) {
	case "robocopy":
		return 7
	case "unzip":
		return 1
	}

	return 0
}

// psCall is the sign that starts a program in PowerShell: "& robocopy a b".
var psCall = regexp.MustCompile(`(?i)^((?:\S*[\\/])?(?:powershell|pwsh)(?:\.exe)? .*?-c(?:ommand)? )& ?`)

// moreThanOne is a line of a shell that is not one plain command.
var moreThanOne = regexp.MustCompile("[;|&\n`]|\\$\\(|(?:^|\\s)(?:!|if|for|foreach|while|until|do|then)\\s")

// words that tell what a page, a script or somebody else's tool is for.
var wordsOfKinds = map[notdone.Kind]map[string]bool{
	notdone.Sent: setOf(`send sends sent mail mails email emails gmail outlook thunderbird sendmail mutt smtp message messages reply forward
		compose notify sms telegram whatsapp slack viber post dispatch изпрати изпращане писмо имейл поща съобщение отговори отговор`),
	notdone.Deleted: setOf(`delete deletes remove trash erase purge unlink rm empty изтрий изтриване премахни кошче`),
	notdone.Paid:    setOf(`pay payment buy checkout purchase order subscribe invoice transfer bank плати плащане купи поръчай превод банка`),
	notdone.Saved:   setOf(`save write export download create upload запази запиши създай изтегли`),
}

func theWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
}

func kindsIn(s string) []notdone.Kind {
	var out []notdone.Kind

	words := theWords(s)

	for k, list := range wordsOfKinds {
		if slices.ContainsFunc(words, func(w string) bool { return list[w] }) {
			out = append(out, k)
		}
	}

	return out
}

// oneWay is text written one way: what case and spacing cannot tell apart.
func oneWay(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// addresses is whom a message is to, whatever names stand beside them.
func addresses(s string) string {
	list, err := mail.ParseAddressList(strings.ReplaceAll(s, ";", ","))
	if err != nil || len(list) == 0 {
		return oneWay(s)
	}

	var out []string
	for _, a := range list {
		out = append(out, strings.ToLower(a.Address))
	}

	sort.Strings(out)

	return strings.Join(slices.Compact(out), ",")
}

// hourOf is a time without the signs between its numbers: 2026-12-28T14:00
// is 2026-12-28 14:00.
func hourOf(s string) string {
	return dateAndHour.ReplaceAllString(strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " "), "$1 $2")
}

var dateAndHour = regexp.MustCompile(`(\d)t(\d)`)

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
 * Ended is a deed after its call answered. A command that ended with a code
 * other than zero, and a connected service that says it failed, answer
 * without an error; so do the few tools that did only part of what was
 * asked. A code of a command that is not known to change anything is kept as
 * it is (Deed.Code): neither done nor failed. A click is made whatever comes
 * of it, so its end is not known.
 */
func Ended(d notdone.Deed, name, said string, evidence []store.Evidence, err error) notdone.Deed {
	d.Outcome = notdone.Done

	switch {
	case errors.Is(err, mailer.ErrUnconfirmed):
		d.Outcome, d.Why = notdone.Unknown, err.Error()
	case err != nil:
		d.Outcome, d.Why = notdone.Failed, err.Error()
	case name == "customer_reply" && strings.Contains(said, "Not kept as a draft: ") && !strings.Contains(said, "\nKept as draft "):
		d.Outcome, d.Why = notdone.Failed, ErrNotRead.Error()
	case name == "decide_waiting" && strings.Contains(said, "could not decide"):
		d.Outcome, d.Why, d.Quiet = notdone.Failed, said, false
	case name == "ask_claude" && len(d.May) > 0 && !strings.Contains(lastLine(said), "Saved Claude's answer as a new file: "):
		d.Outcome, d.Why = notdone.Failed, lastLine(said)
	case BadEnd(d, name, evidence):
		d.Outcome, d.Why = notdone.Failed, said

		if code := exitedWith.FindStringSubmatch(said); code != nil && d.Kind == notdone.Ran && !d.Changes {
			d.Outcome, d.Code = notdone.Unknown, code[1]
		}
	case neverTold[name]:
		d.Outcome = notdone.Unknown
	}

	return d
}

// BadEnd reports a call that ran and says itself that it did not work: an
// exit code, or the error flag of a connected service.
func BadEnd(d notdone.Deed, name string, evidence []store.Evidence) bool {
	if d.Kind != notdone.Ran && name != "game_build" && name != "godot_build" {
		return false
	}

	return slices.ContainsFunc(evidence, func(e store.Evidence) bool { return e.Kind == store.EvidenceCommand && !e.OK })
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)

	return s[strings.LastIndexByte(s, '\n')+1:]
}

// DeedOf names the draft by whom it is for: its number says nothing. It is
// part of the deed all the same: two drafts with the same words are two mails.
func (t SendDraft) DeedOf(raw json.RawMessage) notdone.Deed {
	var a draftArgs

	_ = json.Unmarshal(raw, &a)

	d := notdone.Deed{Kind: notdone.Sent, What: fmt.Sprintf("№ %d", a.ID), Key: fmt.Sprintf("draft %d", a.ID)}

	if t.Desk.Drafts != nil {
		if dr, err := t.Desk.Drafts.Draft(a.ID); err == nil {
			d = sentTo(dr)
		}
	}

	d.ID = fmt.Sprint(a.ID)

	return d
}

func sentTo(dr store.Draft) notdone.Deed {
	raw, _ := json.Marshal(map[string]string{"to": dr.To, "subject": dr.Subject, "body": dr.Body})
	d, _ := DeedOf("send_email", nil, raw, "en")

	return d
}
