package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"html"
	"net/http"
	"strings"
	"sync"
)

/*
 * The assistant's own window, told apart from every other program here.
 *
 * A request on the loopback interface came from this computer, and for the
 * whole life of this program that was enough to make a decision: the page
 * posts to /api/approvals/<id>/approve and the action runs. Since other
 * programs can put their own permission questions on a card (1.2.0), it is
 * not enough any more. The program that asked can post the answer to the
 * same address itself, with no page at all, and so can anything else running
 * under the same account. The guard cannot tell them from the window: a
 * request that names no page is exactly what a program sends.
 *
 * So the window holds something a program that only posts does not. Each run
 * makes one key, which this program keeps in memory only. The program hands its own
 * window a link that works once; the page behind the link swaps the code for
 * the key, keeps it in the tab's session storage (which belongs to this
 * address and this tab, and unlike a cookie is not shared with other ports of
 * this host; where the web view keeps that storage is its own business, and
 * some keep it in their profile folder until the window closes), and sends it
 * as a header with everything it posts. The routes in
 * fromTheWindowOnly refuse a post from this computer without it.
 *
 * What this does not do, said here because the limit is real: a program
 * that reads another program's memory or its browser profile, that types
 * and clicks in the window as a person would, or that works the page
 * through UI automation, as assistive technology does (CI's own Windows
 * check ticks a switch that way with no rights of its own), is not stopped
 * by a key; nor is one that starts the window itself, or replaces or
 * reaches into its web view. It
 * stops a program answering by itself with one request, which is what the
 * review of 1.2.0 found.
 */

// DeskHeader carries the window's key on what it posts.
const DeskHeader = "X-PN-Desk"

// mostDeskLinks is how many unused links wait at once: the window's, and a
// few for a person who asks `serve` for one. An older one stops working when
// a newer one would be one too many.
const mostDeskLinks = 4

// fixedDeskKey is set by this package's tests and by nothing else: a server
// made while it is set uses it as its key, so a test can post as the window.
var fixedDeskKey string

type desk struct {
	mu    sync.Mutex
	key   string
	codes []string
}

func newDesk() *desk {
	if fixedDeskKey != "" {
		return &desk{key: fixedDeskKey}
	}

	return &desk{key: randomWord()}
}

// randomWord is 256 bits from the system, in hex. With no randomness there
// is no key worth having, and a program that cannot keep its own decisions
// to itself should not start.
func randomWord() string {
	raw := make([]byte, 32)

	if _, err := rand.Read(raw); err != nil {
		panic("no randomness for the window's key: " + err.Error())
	}

	return hex.EncodeToString(raw)
}

// link makes a code that can be swapped for the key once.
func (d *desk) link() string {
	code := randomWord()

	d.mu.Lock()
	defer d.mu.Unlock()

	d.codes = append(d.codes, code)

	if len(d.codes) > mostDeskLinks {
		d.codes = d.codes[len(d.codes)-mostDeskLinks:]
	}

	return code
}

// enter swaps a waiting code for the key. Once: the code is gone afterwards,
// whoever used it.
func (d *desk) enter(code string) (string, bool) {
	if code == "" {
		return "", false
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	for i, waiting := range d.codes {
		if subtle.ConstantTimeCompare([]byte(waiting), []byte(code)) == 1 {
			d.codes = append(d.codes[:i:i], d.codes[i+1:]...)

			return d.key, true
		}
	}

	return "", false
}

// holds is whether a request carried this run's key.
func (d *desk) holds(key string) bool {
	return key != "" && subtle.ConstantTimeCompare([]byte(d.key), []byte(key)) == 1
}

/*
 * fromTheWindowOnly are the posts that need the window's key when they come
 * from this computer.
 *
 * Short on purpose, and exactly what another program gains by answering for
 * the person: the answer on a card (its own permission question among them),
 * and the switches for what other programs may ask. A device that was paired
 * with every right is not asked for the key: it proved who it is with its
 * token, it cannot reach the switches at all (onThisComputerOnly), and it
 * answers only the assistant's own cards (handleDecision).
 */
var fromTheWindowOnly = []string{
	// Putting back where the brain is, and the lines about it (found.go).
	"/api/found/",

	"/api/approvals/",
	"/api/outside/allow",

	// The Documents screen: pausing the reading, adding files, and the
	// processor-heavy recognising of a scan (documents.go).
	"/api/documents/",

	// The Memory screen: forgetting and correcting what it knows, writing
	// it out to a file, and putting a file back (memoryscreen.go).
	"/api/memory/",

	// The button that downloads what this computer lacks, and any other
	// model: gigabytes nobody pressed for, if a program here could post it.
	"/api/models/local",
	"/api/models/pull",

	// And the parts of this computer, Ollama and those models among them.
	"/api/parts/",

	// The same parts as recipes, and a project's start, whose proposal may
	// name a model.
	"/api/provision/",
	"/api/projects/",

	// The Day screen: a reminder set, done or snoozed (day.go).
	"/api/day/",

	// The Automatic tasks screen: a routine made, changed, switched or
	// removed (routines.go). A routine is work that starts with nobody
	// asking, so a program here may not set one up.
	"/api/routines/",

	/*
	 * The Code screen: a task given to the coding agent, a command it
	 * asked for allowed, its changes accepted into a folder or taken back
	 * (codescreen.go). Accepting writes into the person's folder, and
	 * allowing a command runs it: a program here may do neither.
	 */
	"/api/code/",

	/*
	 * The Mail screen: a draft changed, discarded or SENT, a file attached
	 * to it, a message moved to spam (maildesk.go, mailscreen.go). Pressing
	 * Send is the yes for that message (ADR 0009: sending always asks), so
	 * a program here may not press it: before this, one could post
	 * /api/mail/send/{id} and send a waiting draft. Saving the mailbox's own
	 * settings (/api/mail, no slash) stays as ADR 0009 left it.
	 */
	"/api/mail/",

	/*
	 * What other programs may run, and what is written into another
	 * program's settings: an action is a command its person wrote, and a
	 * program that could post one here would run whatever it liked through
	 * the switch for actions. (A thing a program told the assistant to
	 * remember takes the key too, where its yes is given: handleLessonDecision.)
	 */
	"/api/outside/actions",
	"/api/outside/connect",

	/*
	 * And the ways to become "a device elsewhere", which is not asked for
	 * the key: a pairing code, and opening the assistant to the network or
	 * the internet. Without these a program here could pair itself with
	 * every right and come back by this computer's own network address
	 * (found by the review of this change). Taking a device away stays as
	 * it was.
	 *
	 * Withdrawing the code is the window's too: without the key any
	 * program here could take the code off the screen while the person
	 * pairs a phone, as often as it liked (a note of the review of 1.2.0).
	 * Claiming a code is not in this list, because a device elsewhere has
	 * no key to send; a wrong guess from this computer spends nothing
	 * instead (handleClaim).
	 */
	"/api/pair/offer",
	"/api/pair/stop",

	// Making this computer an authority for a phone that keeps the page
	// as an app (companion.go): what a phone is then asked to trust is
	// decided by the person, in the window.
	"/api/pair/app",

	/*
	 * Signing in to an integration elsewhere: starting one opens nothing
	 * but leaves a sign-in waiting, opening one puts a page on the person's
	 * screen, and signing out ends what they signed in to. A program here
	 * does none of these by itself.
	 */
	"/api/signin/",
	"/api/reach",
	"/api/tunnel",

	/*
	 * Which groups of tools are switched on (1.5.0): whether the assistant
	 * may click and type on the screen, drive a browser signed in as its
	 * person, or ask for root. A program here that could post this would
	 * switch them on for itself and then ask through the door.
	 */
	"/api/extras",

	// And which profiles are chosen (1.6.0): each switches groups on.
	"/api/profiles",

	// And the first-run guide finished after setup (73CM, FirstRun).
	"/api/profiles/guide",

	/*
	 * And the connections with other programs (integrations; interface
	 * 2.0, step 8): approving one, starting or stopping it, bringing one
	 * in from another program's settings, giving it a secret, writing one
	 * by hand. Each lets a server run commands or reach a service in the
	 * person's name; before this a program here could read a card's
	 * fingerprint from GET /api/integrations, approve it and start it.
	 */
	"/api/integrations/",

	/*
	 * And how much it asks, a standing yes or never, and the notice of
	 * the upgrade that made it ask (1.6.0, ADR 0009). A program here that
	 * could post these would set the assistant to act freely, or allow
	 * itself a tool for good, and then ask through the door.
	 */
	"/api/permissions/",

	/*
	 * And which files are protected (review of ADR 0009): a protected file
	 * is asked about whatever else is set, so switching a rule off widens
	 * what runs with nobody asked. The fields of /api/settings that widen
	 * it the same way (goal mode, privacy, the quiet hours, the morning
	 * mail) are refused in its handler instead, field by field, because
	 * the rest of that route stays open to programs here (mayWiden).
	 */
	"/api/protection",

	// And how work is done: what may be installed without asking, and
	// what may be spent (the resources policy).
	"/api/resources/policy",

	// And emptying the count of calls, which is what slimming is decided by:
	// its owner's to empty, not a program's.
	"/api/upkeep/use/forget",

	/*
	 * And what another program may be made to do (ADR 0009; the owner's
	 * rule of 07.12.2026: what widens the assistant's freedom needs the
	 * window's key). Before this a program here could post
	 * /api/programs/permit with "allow" and hand the assistant a standing
	 * yes to start, type into or change any program on this computer,
	 * itself among them, and post /api/programs/resume straight after its
	 * person pressed "Stop using other programs".
	 *
	 * The whole prefix, so a post added under it later is the window's
	 * until somebody decides otherwise. Route by route today:
	 *
	 *   permit  the window's, whatever the answer. "allow" widens; "ask"
	 *           lifts a "never", which widens too; "never" narrows, but it
	 *           overwrites a yes the person gave on the card, and a
	 *           program that wants less done has Stop for that. One route,
	 *           one rule: a standing answer about a person's programs is
	 *           theirs, given on the card.
	 *   resume  the window's: it undoes the person's own Stop.
	 *   stop    open, without the key (takesAwayOnly, below): it only
	 *           takes something away, and it is the one thing a program
	 *           here, or a phone, should always be able to press.
	 *
	 * Reading the list (GET /api/programs) stays open: the door tells
	 * other programs what is installed through it (mcpserve), and it
	 * carries no secret, only names, versions and the standing answers.
	 * The other way to a standing yes, "Always for this program" on a
	 * waiting card, is under /api/approvals/ above, and is refused to a
	 * device elsewhere in handleDecision.
	 */
	"/api/programs/",

	// PN Scripts Assistant Pro: a licence key activated, checked or removed,
	// and the checkout opened in this computer's browser (pro.go).
	"/api/pro/",

	// A message to the maker about an answer, opened in this computer's mail
	// program (reportanswer.go).
	"/api/answers/report",

	// PN Scripts Assistant Business (2.0.0, business.go): starting,
	// joining and leaving an office, who is in it, its rules and approval
	// rules, its licence, its shared library, and a seat's yes or no to
	// somebody's request. All of it decided by a person in the window.
	"/api/business/",
}

/*
 * readInTheWindowOnly are the few things that are only read with the
 * window's key as well: the actions other programs may run, with the
 * command each stands for (the door tells a program their names and never
 * the commands, and the table is sealed on disk, so reading them here was
 * the one way to them; found by the review of handing over), and the plans
 * for connecting a program, which name files and show an entry that stands
 * in one.
 */
var readInTheWindowOnly = []string{
	"/api/outside/actions",
	"/api/outside/connect",

	// The Documents screen: the names of a person's files and their words.
	"/api/documents",
	"/api/documents/text",
	"/api/documents/search",

	// The Memory screen: what it knows about its person, and what it did
	// to their files.
	"/api/memory/facts",
	"/api/memory/actions",
	"/api/memory/putback",

	// The Day screen: a person's day, their calendars and reminders.
	"/api/day",

	// The Automatic tasks screen: what a person has the assistant do by
	// itself, in their words, and what each run found.
	"/api/routines",

	// The Code screen: a project's files and what the agent changed in them.
	"/api/code",

	// The Mail screen: who wrote to its person, about what, the replies
	// waiting in their name, and a message's headers.
	"/api/mail/digest",
	"/api/mail/drafts",
	"/api/mail/headers",

	// The office (2.0.0, business.go): who is in it and where its folder
	// is, who asked to join, what it shares, what people's assistants
	// asked approval for, and the log of what they did. GET /api/business
	// itself, a few lines, is not here.
	"/api/business/office",
	"/api/business/joiners",
	"/api/business/library",
	"/api/business/requests",
	"/api/business/audit",
	"/api/business/audit/export",
}

func windowOnly(r *http.Request) bool {
	if !changesSomething(r) {
		for _, path := range readInTheWindowOnly {
			if r.URL.Path == path {
				return true
			}
		}

		return false
	}

	if takesAwayOnly(r.URL.Path) {
		return false
	}

	for _, prefix := range fromTheWindowOnly {
		if strings.HasPrefix(r.URL.Path, prefix) {
			return true
		}
	}

	return false
}

/*
 * takesAwayOnly is whether a post needs no key although it sits under one
 * of the window's prefixes: the routes in awayMayDo (guard.go), by their
 * exact path. Each only takes something away, which is why a device with
 * fewer rights may post it too, and the same reason holds for a program
 * on this computer. A route goes in that list only when nothing it does
 * can widen what the assistant may do.
 */
func takesAwayOnly(path string) bool {
	for _, p := range awayMayDo {
		if path == p {
			return true
		}
	}

	return false
}

/*
 * mayWiden is whether a request may change a setting that lets the
 * assistant do more without asking (brain.Widens): the window, by its key,
 * and nobody else. A program on this computer without the key may not, and
 * since the owner's decision of 07.12.2026 („Само от прозореца“; ADR 0009,
 * decision 10) neither may a device elsewhere, whatever its rights: it
 * narrows only.
 */
func (s *Server) mayWiden(r *http.Request) bool {
	return s.whoIsAsking(r).Here && s.desk.holds(r.Header.Get(DeskHeader))
}

// notTheWindow is the refusal, with a word the page can say in its own
// language beside the English.
func notTheWindow(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	json.NewEncoder(w).Encode(map[string]string{
		"error": "That is decided in the assistant's own window. This request did not come from it: " +
			"open PN Scripts Assistant and answer there.",
		"desk": "not the window",
	})
}

/*
 * windowWidens is the refusal for a change that lets the assistant do more
 * (or puts back on what a person switched off), made by anybody but its
 * window. A program on this computer gets the window's refusal as it is.
 * A device elsewhere gets the same word, so every page that knows it says
 * something true, and "from": "elsewhere" beside it, so a page can say the
 * device's own sentence: not from here, and what is still its to do
 * (desk.js, pnDesk.refusedSaying).
 */
func (s *Server) windowWidens(w http.ResponseWriter, r *http.Request) {
	if s.whoIsAsking(r).Here {
		notTheWindow(w)

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	json.NewEncoder(w).Encode(map[string]string{
		"error": "That lets the assistant do more, so it is given in its own window, at the computer. " +
			"From this device you can stop it, take a yes back, and make it ask more.",
		"desk": "not the window",
		"from": "elsewhere",
	})
}

// atTheComputer is the refusal a device elsewhere gets for a card another
// program asked for, with a word the page says in its own language beside
// the English (desk.js pnDesk.atTheComputer).
func atTheComputer(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	json.NewEncoder(w).Encode(map[string]string{
		"error": "What another program asked for is answered at the computer it runs on, in the assistant's own window.",
		"desk":  "at the computer",
	})
}

// alwaysAtTheComputer is the refusal a device elsewhere gets for "Always
// for <program>" on a card: a standing yes for a program is given in the
// window. The page says it in its own language (console.js, desk.alwaysHere).
func alwaysAtTheComputer(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	json.NewEncoder(w).Encode(map[string]string{
		"error": "A standing yes for a program is given at the computer it is on, in the assistant's own window. " +
			"From here it can be approved this once.",
		"desk": "always at the computer",
	})
}

/*
 * DeskLink is the address the program's own window opens first.
 *
 * It works once. Whoever owns the window calls this and gives the result
 * straight to the window, inside the program; nothing serves it. Printed or
 * passed to a browser on a command line it can be seen by other programs for
 * as long as it is unused, which is why the native window is the strong case
 * and a browser the weaker one (docs/guide/known-limits.md).
 */
func (s *Server) DeskLink(base string) string {
	return strings.TrimRight(base, "/") + "/desk/" + s.desk.link()
}

// handleDeskPage is the page behind the link. It changes nothing and knows
// nothing: its script posts the code, and only that answer carries the key.
func (s *Server) handleDeskPage(w http.ResponseWriter, r *http.Request) {
	words := deskWords["en"]
	language := "en"

	if uiLanguage(s.brain.Cfg.Language) == "bg" {
		words = deskWords["bg"]
		language = "bg"
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	page := strings.NewReplacer(
		"{language}", language,
		"{opening}", html.EscapeString(words.Opening),
		"{failed}", html.EscapeString(words.Failed),
		"{what}", html.EscapeString(words.What),
		"{go}", html.EscapeString(words.Go),
	).Replace(deskPage)

	w.Write([]byte(page))
}

// handleDeskEnter swaps the link's code for the key.
func (s *Server) handleDeskEnter(w http.ResponseWriter, r *http.Request) {
	// The guard already keeps devices elsewhere away from this route; said
	// again here because this is the one answer that carries the key.
	if !s.whoIsAsking(r).Here {
		fail(w, http.StatusForbidden, "only the assistant's own window asks here")

		return
	}

	var body struct {
		Code string `json:"code"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "That is not a link's code.")

		return
	}

	key, known := s.desk.enter(body.Code)
	if !known {
		// Worth a line in the log: a link used twice means either a page
		// loaded again, or somebody else got there first.
		s.log.Warn("a link for the window was used a second time, or was never given")

		fail(w, http.StatusForbidden, "This link was used already, or is from an earlier start.")

		return
	}

	ok(w, map[string]string{"key": key})
}

type deskSaid struct {
	Opening, Failed, What, Go string
}

// deskWords is what the page behind the link says, for the moment it is
// seen at all and for when the link no longer works.
var deskWords = map[string]deskSaid{
	"en": {
		Opening: "Opening PN Scripts Assistant.",
		Failed:  "This link no longer works.",
		What: "It works once, and only until PN Scripts Assistant is closed. Everything else is here as usual. " +
			"Answers on the cards under “Waiting for you” and the switches for what other programs may ask " +
			"are given in the assistant’s own window. If this is that window, close PN Scripts Assistant and open it again.",
		Go: "Continue",
	},
	"bg": {
		Opening: "PN Scripts Assistant се отваря.",
		Failed:  "Тази връзка вече не работи.",
		What: "Тя работи еднократно и само докато PN Scripts Assistant е отворен. Всичко останало е тук както обикновено. " +
			"Отговорите по картите в „Чака вашето решение“ и превключвателите за това какво могат да питат другите програми " +
			"се дават в собствения прозорец на асистента. Ако това е този прозорец, затворете PN Scripts Assistant и го отворете отново.",
		Go: "Продължи",
	},
}

const deskPage = `<!doctype html>
<html lang="{language}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
<title>PN Scripts Assistant</title>
<style>
html { color-scheme: light dark; }
body { margin: 0; min-height: 100vh; display: grid; place-items: center; background: #0e1116; color: #e8eaee;
       font: 16px/1.5 system-ui, sans-serif; }
main { max-width: 34rem; padding: 1.5rem; }
h1 { font-size: 1.25rem; margin: 0 0 .75rem; }
p { margin: 0 0 1rem; }
a { display: inline-block; padding: .6rem 1.1rem; border-radius: .5rem; background: #2f6fed; color: #fff;
    text-decoration: none; }
[hidden] { display: none; }
</style>
</head>
<body>
<main>
<p id="desk-opening">{opening}</p>
<div id="desk-failed" hidden>
<h1>{failed}</h1>
<p>{what}</p>
<a href="/">{go}</a>
</div>
</main>
<script src="/js/desk-enter.js"></script>
</body>
</html>
`
