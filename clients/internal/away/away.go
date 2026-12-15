/*
 * Package away is the window shown when the brain cannot be opened by
 * itself: it is somewhere unreachable, or there is more than one brain
 * that could be the one and choosing would be a guess.
 *
 * Its own tiny server for the same reason setup has one: this appears when
 * the brain cannot be opened, so the brain cannot be the thing that
 * explains it. Small on purpose: it says where everything is, offers to
 * wait, to choose one of the brains found, or to begin again, and does
 * nothing else. In English or Bulgarian, by the language of the session.
 */
package away

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pn-scripts-assistant/internal/brain/finder"
	"pn-scripts-assistant/internal/syslang"
)

type Server struct {
	listener net.Listener
	path     string
	brains   []finder.Brain
	why      string
	bg       bool

	/*
	 * token is the window's secret place (/<token>/, the only address the
	 * window is opened at) and must come back with every post: a web page
	 * or a program that found the port sees nothing at / and cannot
	 * choose for the person (review 2.4). A program of the person's own
	 * account could still read the browser's command line; it could as
	 * well write the note itself, so the token is not meant to stop it.
	 * Where the window falls back to the system browser (Windows without
	 * a working WebView2) the address, token included, is also in the
	 * browser's history: it is good only while this window is open, and
	 * the window's server stops when it ends (Close), so an old address
	 * from the history reaches nothing.
	 */
	token string

	mu       sync.Mutex
	fresh    bool
	chosen   string
	answered bool

	// beat is when the page last said it is open (unix nanoseconds).
	beat atomic.Int64
}

// LastBeat is when the page last said it is still open; zero if never.
func (s *Server) LastBeat() time.Time {
	if n := s.beat.Load(); n != 0 {
		return time.Unix(0, n)
	}

	return time.Time{}
}

// Close stops the window's server: its address answers nothing after.
func (s *Server) Close() error { return s.listener.Close() }

/*
 * answer takes the person's answer once. The first is the answer: a second
 * post (another tab, a click before the buttons went off) is refused, so
 * what the program opens is what was chosen first, and the window is ended
 * once (ending it twice closed a closed channel).
 */
func (s *Server) answer(w http.ResponseWriter, chosen string, fresh bool, onDone func()) {
	s.mu.Lock()
	if s.answered {
		s.mu.Unlock()
		http.Error(w, "already answered", http.StatusConflict)

		return
	}

	s.answered, s.chosen, s.fresh = true, chosen, fresh
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"ok":true}`)
	onDone()
}

func newToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}

	return hex.EncodeToString(b[:])
}

// Choosable reports whether a brain listed can be opened as it is: not a
// copy, nor in a temporary folder or the trash, and its marker readable.
// The others are listed so the person knows of them, with what to do.
func Choosable(br finder.Brain) bool {
	return !br.Copy && !br.Temporary && !br.Trash && br.Trouble == ""
}

// fromThePage reports whether a post came from this window's own page.
func (s *Server) fromThePage(r *http.Request) bool {
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-PN-Away")), []byte(s.token)) != 1 {
		return false
	}

	if o := r.Header.Get("Origin"); o != "" && o != s.origin() {
		return false
	}

	return true
}

// New is the window for a brain that is away.
func New(path string) (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}

	return &Server{listener: l, path: path, bg: Bulgarian(), token: newToken()}, nil
}

/*
 * NewAsk is the window for brains to choose between: each with what a
 * person recognises it by (the assistant's name, its person, where it is,
 * how much is in it, when it last changed), and a way to begin a new one.
 */
func NewAsk(brains []finder.Brain, why string) (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}

	return &Server{listener: l, brains: brains, why: why, bg: Bulgarian(), token: newToken()}, nil
}

/*
 * Bulgarian reports whether the desktop's language is Bulgarian: the
 * locale variables on Linux, the display language on Windows, the
 * preferred languages on macOS (syslang, as setup reads it). The locale
 * variables alone left these windows in English on a Bulgarian Windows or
 * macOS (UI review N1).
 */
func Bulgarian() bool { return syslang.Language() == "bg" }

// URL is the window's address: its secret place.
func (s *Server) URL() string { return s.origin() + s.at() }

func (s *Server) origin() string { return "http://" + s.listener.Addr().String() }

// at is the window's secret place, the root of all its paths.
func (s *Server) at() string { return "/" + s.token + "/" }

// StartAgain reports whether the person chose to stop waiting for the old
// place, or to begin a new brain rather than choose one of those listed.
// False when they closed the window: the safe reading of doing nothing.
func (s *Server) StartAgain() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.fresh
}

// Chosen is the folder of the brain the person chose, or empty.
func (s *Server) Chosen() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.chosen
}

// Handler is the window's pages, for Serve and for tests.
func (s *Server) Handler(onDone func()) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc(s.at(), func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != s.at() {
			http.NotFound(w, r)

			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'")
		fmt.Fprint(w, s.page())
	})

	mux.HandleFunc(s.at()+"start-again", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "post", http.StatusMethodNotAllowed)

			return
		}

		if !s.fromThePage(r) {
			http.Error(w, "not this window", http.StatusForbidden)

			return
		}

		s.answer(w, "", true, onDone)
	})

	// The page says it is still open (a browser tab closed tells nobody).
	mux.HandleFunc(s.at()+"beat", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !s.fromThePage(r) {
			http.Error(w, "not this window", http.StatusForbidden)

			return
		}

		s.beat.Store(time.Now().UnixNano())
		w.WriteHeader(http.StatusOK)
	})

	// Only a brain from the list can be chosen, by its place in it.
	mux.HandleFunc(s.at()+"choose", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Index *int `json:"index"`
		}

		if r.Method == http.MethodPost && !s.fromThePage(r) {
			http.Error(w, "not this window", http.StatusForbidden)

			return
		}

		if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body) != nil ||
			body.Index == nil || *body.Index < 0 || *body.Index >= len(s.brains) || !Choosable(s.brains[*body.Index]) {
			http.Error(w, "not one of the brains listed", http.StatusBadRequest)

			return
		}

		s.answer(w, s.brains[*body.Index].Path, false, onDone)
	})

	return mux
}

func (s *Server) Serve(onDone func()) {
	// Closing the window is the other answer, and needs no endpoint.
	_ = http.Serve(s.listener, s.Handler(onDone))
}

// say is a line in the session's language.
func (s *Server) say(en, bg string) string {
	if s.bg {
		return bg
	}

	return en
}

func (s *Server) page() string {
	var b strings.Builder

	lang := "en"
	if s.bg {
		lang = "bg"
	}

	fmt.Fprintf(&b, "<!doctype html>\n<html lang=%q><meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n<meta name=\"pn-away\" content=\"%s\">\n<title>PN Scripts Assistant</title>\n%s", lang, s.token, style)

	if len(s.brains) == 0 {
		b.WriteString(s.awayBody())
	} else {
		b.WriteString(s.askBody())
	}

	b.WriteString(script)

	return b.String()
}

func (s *Server) awayBody() string {
	return "<h1>" + s.say("PN Scripts Assistant cannot reach what it knows", "PN Scripts Assistant не може да стигне до това, което знае") + "</h1>\n" +
		"<p>" + s.say("Everything it has learned is kept here:", "Всичко научено се пази тук:") + "</p>\n" +
		"<div class=\"where\">" + html.EscapeString(s.path) + "</div>\n" +
		"<p><strong>" + s.say("If that is a drive, plug it in and start PN Scripts Assistant again.",
		"Ако това е външен диск, включете го и стартирайте PN Scripts Assistant отново.") + "</strong> " +
		s.say("Nothing is lost. It is found by being there, not by being remembered.",
			"Нищо не е изгубено. Намира се, щом е там, а не защото е запомнено.") + "</p>\n" +
		"<p class=\"dim\">" + s.say("PN Scripts Assistant will not make a new brain on its own while it knows about that one, because a new one would be empty and would look exactly like having forgotten you.",
		"PN Scripts Assistant няма сам да направи нов мозък, докато знае за този, защото новият би бил празен и би изглеждал точно като да ви е забравил.") + "</p>\n" +
		"<div class=\"row\">\n  <button id=\"again\" data-post=\"start-again\">" +
		s.say("That place is gone, begin again", "Мястото го няма, започни отначало") + "</button>\n  <span class=\"dim\">" +
		s.say("or close this window and plug the drive in", "или затворете прозореца и включете диска") + "</span>\n</div>\n" +
		"<p class=\"said\" id=\"said\" hidden>" + s.say("PN Scripts Assistant will stop waiting for it. Start the program again to make a new, empty brain. Nothing at the old place is deleted.",
		"PN Scripts Assistant спира да го чака. Стартирайте програмата отново, за да направи нов, празен мозък. Нищо на старото място не се изтрива.") + "</p>\n"
}

func (s *Server) askBody() string {
	var b strings.Builder

	b.WriteString("<h1>" + s.say("Which brain is yours?", "Кой мозък е вашият?") + "</h1>\n")
	b.WriteString("<p>" + s.say("PN Scripts Assistant found more than one place that could hold what it knows, or one it opens only when you say so. Nothing has been opened, changed or made.",
		"PN Scripts Assistant намери повече от едно място, в което може да е това, което знае, или място, което отваря само ако кажете. Нищо не е отворено, променено или създадено.") + "</p>\n")
	// Review 19.3: never waited for in silence while the same brain is
	// elsewhere.
	driveAway := s.why == finder.WhyDriveAwayCopyElsewhere
	if driveAway {
		b.WriteString("<p><strong>" + s.say("The drive it was on is not plugged in, or another drive is in its place, and the same brain is here too. Choose one of them, or close this window, plug the drive in and start again.",
			"Дискът, на който беше, не е включен, или на негово място има друг диск, а същият мозък е и тук. Изберете един от тях или затворете прозореца, включете диска и стартирайте отново.") + "</strong></p>\n")
	}

	b.WriteString("<ul class=\"brains\">\n")

	for i, br := range s.brains {
		title := br.Name
		if title == "" {
			title = s.say("A brain", "Мозък")
		}

		if br.Owner != "" {
			title += s.say(", for ", ", на ") + br.Owner
		}

		var notes []string

		if br.Temporary {
			notes = append(notes, s.say("in a temporary folder, probably a test", "във временна папка, вероятно тест"))
		}

		if br.Trash {
			notes = append(notes, s.say("in the trash", "в кошчето"))
		}

		if br.Copy {
			notes = append(notes, s.say("a copy, not the brain itself", "копие, а не самият мозък"))
		}

		if br.Backup {
			notes = append(notes, s.say("in a folder named as a backup", "в папка с име на резервно копие"))
		}

		if br.Trouble != "" {
			notes = append(notes, s.say("could not be read fully", "не можа да бъде прочетен изцяло"))
		}

		fmt.Fprintf(&b, "<li><div class=\"name\">%s</div><div class=\"where\">%s</div><div class=\"dim\">%s</div>",
			html.EscapeString(title), html.EscapeString(br.Path), html.EscapeString(s.counts(br)))

		if len(notes) > 0 {
			fmt.Fprintf(&b, "<div class=\"note\">%s</div>", html.EscapeString(strings.Join(notes, "; ")))
		}

		if Choosable(br) {
			fmt.Fprintf(&b, "<button data-choose=\"%d\">%s</button></li>\n", i, s.say("Open this one", "Отвори този"))
		} else {
			fmt.Fprintf(&b, "<div class=\"note\">%s</div></li>\n", s.say(
				"To use it, copy its folder out of there to a place of its own, then start PN Scripts Assistant again.",
				"За да го използвате, копирайте папката му оттам на свое място и пуснете PN Scripts Assistant отново."))
		}
	}

	/*
	 * Review 20.2: with the brain's drive away, the other way out is the
	 * waiting window's: the place is gone, begin again. Only the note of
	 * the drive is let go of (cmd brainAsk); nothing is made at once, so
	 * the drive plugged in before the next start is still found, and
	 * closing the window is waiting for it.
	 */
	if driveAway {
		b.WriteString("</ul>\n<div class=\"row\">\n  <button id=\"again\" data-post=\"start-again\">" +
			s.say("That place is gone, begin again", "Мястото го няма, започни отначало") + "</button>\n  <span class=\"dim\">" +
			s.say("or close this window to wait for the drive", "или затворете прозореца, за да изчакате диска") + "</span>\n</div>\n")
		b.WriteString("<p class=\"said\" id=\"said-again\" hidden>" + s.say("PN Scripts Assistant will stop waiting for the drive. At the next start it opens the same brain if it is found elsewhere, or asks again; a new, empty brain is made only when none is found. Nothing listed here or at the old place is changed or deleted.",
			"PN Scripts Assistant спира да чака диска. При следващото стартиране отваря същия мозък, ако е намерен другаде, или пита отново; нов, празен мозък се прави само ако не е намерен никакъв. Нищо от изброеното и на старото място не се променя и не се изтрива.") + "</p>\n")
	} else {
		b.WriteString("</ul>\n<div class=\"row\">\n  <button id=\"again\" data-post=\"start-again\">" +
			s.say("None of these, begin a new brain", "Никой от тях, започни нов мозък") + "</button>\n</div>\n")
	}

	b.WriteString("<p class=\"said\" id=\"said\" hidden>" + s.say("Noted. PN Scripts Assistant opens it now. Nothing listed here is changed or deleted.",
		"Записано. PN Scripts Assistant го отваря сега. Нищо от изброеното не се променя и не се изтрива.") + "</p>\n")

	return b.String()
}

// counts says how much is in a brain and when it last changed.
func (s *Server) counts(br finder.Brain) string {
	when := s.say("never changed", "непроменян")
	if !br.LastChange.IsZero() {
		when = s.say("last changed ", "последна промяна ") + br.LastChange.Local().Format("02.01.2006 15:04")
	}

	id := ""
	if br.ID != "" {
		id = " · id " + br.ID
	}

	return fmt.Sprintf(s.say("%d memories, %d messages, %s%s", "%d спомена, %d съобщения, %s%s"),
		br.Facts, br.Messages, when, id)
}

const style = `<style>
:root{--bg:#070a0f;--raised:#0d1219;--line:#1b2634;--text:#d6dee8;--fg:#eaf1f8;
--dim:#7d8b9c;--accent:#4dd0e1;--warn:#f0b26b}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--text);padding:28px 24px;
font:15px/1.6 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
h1{font-size:19px;margin:0 0 6px;color:var(--accent);letter-spacing:.02em}
p{margin:0 0 14px;font-size:13.5px}
.where{font-family:ui-monospace,monospace;font-size:12px;color:var(--fg);
background:var(--raised);border:1px solid var(--line);border-radius:8px;
padding:9px 11px;margin:6px 0;overflow-wrap:anywhere}
.dim{color:var(--dim);font-size:12.5px}
.note{color:var(--warn);font-size:12.5px}
.name{font-weight:600;color:var(--fg)}
ul.brains{list-style:none;padding:0;margin:0 0 8px}
ul.brains li{border:1px solid var(--line);border-radius:10px;padding:12px;margin:0 0 10px}
ul.brains li button{margin-top:8px}
button{font:inherit;font-size:13px;font-weight:600;padding:9px 15px;border-radius:8px;min-height:40px;
border:1px solid var(--line);background:transparent;color:var(--dim);cursor:pointer}
button:hover,button:focus-visible{border-color:var(--accent);color:var(--accent)}
.row{display:flex;gap:10px;margin-top:18px;align-items:center;flex-wrap:wrap}
.said{color:var(--warn);font-size:12.5px;margin-top:16px}
[hidden]{display:none}
</style>
`

const script = `<script>
async function post(path, body) {
  const token = document.querySelector('meta[name="pn-away"]').content;
  const r = await fetch(path, {method: "POST", headers: {"Content-Type": "application/json", "X-PN-Away": token}, body: JSON.stringify(body || {})});
  if (!r.ok) return;
  document.querySelectorAll("button").forEach(b => b.disabled = true);
  // What happens next, for the answer given: a way out of its own says
  // its own (review 20.2), the others what choosing does.
  (path === "start-again" && document.getElementById("said-again") || document.getElementById("said")).hidden = false;
}
function beat() {
  const token = document.querySelector('meta[name="pn-away"]').content;
  fetch("beat", {method: "POST", headers: {"X-PN-Away": token}}).catch(() => {});
}
beat();
setInterval(beat, 10000);
document.querySelectorAll("[data-post]").forEach(b => b.onclick = () => post(b.dataset.post));
document.querySelectorAll("[data-choose]").forEach(b => b.onclick = () => post("choose", {index: Number(b.dataset.choose)}));
</script>
`
