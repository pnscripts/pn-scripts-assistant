package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/pro"
	"pn-scripts-assistant/internal/brain/speech"
)

/*
 * The phone companion: the page of a paired phone kept as an app.
 *
 * The page a phone opens is the assistant's own page, at phone width; it
 * was already everything but an app. What is here is what an app on a
 * phone has that a page in a browser tab does not: a place on the home
 * screen (the manifest and the worker, assets/manifest.webmanifest and
 * assets/sw.js), the phone's own microphone and camera, and a notice when
 * something waits.
 *
 * A browser keeps a page as an app only when it trusts the certificate,
 * and no authority vouches for an address on a home network. The person
 * makes this computer one, for addresses and names of a home network
 * and nothing on the internet (pair.MakeAuthority), in the window; the
 * phone is handed its
 * certificate at /pair/authority.crt and told how to trust it.
 *
 * Words spoken into the phone are turned into text here, on this
 * computer, by the recogniser the computer's own microphone uses, and
 * handed back to the page: they go into the box, and the person sends
 * them. A photo is kept in the brain (brain.AddFromPhone) and attached
 * from there. Nothing goes anywhere else.
 */

func init() {
	// Go's table does not know it, and a browser reads a manifest only by
	// this name or as JSON.
	mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

// AuthorityPath is where a phone is handed the certificate of this
// computer's authority. Not under /api/: a phone that does not trust the
// certificate yet must be able to fetch it, and it is not a secret.
const AuthorityPath = "/pair/authority.crt"

// handlePairApp makes this computer the authority for itself (the
// window's own decision), so a phone told to trust it keeps the page as
// an app. Asked twice, it answers with the one it has.
//
// One whose key cannot be read is not replaced by that: the window is
// told, and starts over only on the person's word ({"again": true}),
// because every phone that trusted the old one then needs the new one.
func (s *Server) handlePairApp(w http.ResponseWriter, r *http.Request) {
	var asked struct {
		Again bool `json:"again"`
	}

	// No body is the plain asking.
	if raw, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024)); len(raw) > 0 {
		if err := json.Unmarshal(raw, &asked); err != nil {
			fail(w, http.StatusBadRequest, "that is not a request it can read")

			return
		}
	}

	ask := pair.MakeAuthority
	if asked.Again {
		ask = pair.MakeAuthorityAgain
	}

	if _, err := ask(s.brain.Root); errors.Is(err, pair.ErrAuthorityUnreadable) {
		failWith(w, http.StatusConflict, "the certificate of this computer is there and its key cannot be read", "unreadable")

		return
	} else if err != nil {
		failWith(w, http.StatusInternalServerError, "the certificate could not be made: "+err.Error(), "made")

		return
	}

	if asked.Again {
		s.log.Warn("the certificate of this computer was started over: phones that trusted the old one need the new one")
	}

	// The certificate under it is made now, so what the window shows next
	// is already the one a phone will meet.
	if _, err := pair.Certificate(s.brain.Root); err != nil {
		failWith(w, http.StatusInternalServerError, "the certificate could not be made: "+err.Error(), "made")

		return
	}

	s.log.Info("this computer vouches for itself to the phones that are told to trust it")

	ok(w, s.appView())
}

// appView is what the pages are told about keeping the page as an app.
func (s *Server) appView() map[string]any {
	return map[string]any{
		"ready":       pair.HasAuthority(s.brain.Root),
		"unreadable":  pair.AuthorityUnreadable(s.brain.Root),
		"fingerprint": pair.AuthorityFingerprint(s.brain.Root),
		"certificate": AuthorityPath,
	}
}

// handleAuthorityFile hands a phone the authority's certificate, never
// its key. The kind a phone's installer for certificates opens.
func (s *Server) handleAuthorityFile(w http.ResponseWriter, r *http.Request) {
	body, err := pair.AuthorityPEM(s.brain.Root)
	if err != nil {
		http.NotFound(w, r)

		return
	}

	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="pn-scripts-assistant.crt"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(body)
}

// The limits a phone is told, and held to.
const (
	// MostSpokenSeconds is the longest dictation taken at once.
	MostSpokenSeconds = 60

	// spokenBytesASecond is the one form a recording is taken in, which is
	// the form the phone's page writes: 16 kHz, one channel, 16 bits.
	spokenBytesASecond = 16000 * 2

	// mostSpokenBytes is that long in that form, with its header and two
	// seconds for a timer on a phone that fired late.
	mostSpokenBytes = (MostSpokenSeconds+2)*spokenBytesASecond + 44
)

// handlePhone is what the page of a device reads first: who it is to the
// assistant and what the phone's own pieces may do.
func (s *Server) handlePhone(w http.ResponseWriter, r *http.Request) {
	who := s.whoIsAsking(r)

	var device any

	if who.Known && !who.Here {
		device = map[string]any{"id": who.Device.ID, "name": who.Device.Name, "can": who.Device.Can}
	}

	ready, why := haveRecogniser()

	ok(w, map[string]any{
		"here":   who.Here,
		"device": device,
		"app":    s.appView(),
		"speech": map[string]any{"ready": ready, "why": why, "seconds": MostSpokenSeconds},
		"file":   map[string]any{"most_mb": brain.MostFromPhoneBytes >> 20},

		// What Pro adds on a phone (pro.Phone), so the page offers it or
		// says what it is.
		"pro": map[string]any{"phone": s.brain.ProHas(pro.Phone)},
	})
}

// mostPhoneSilence is how long a phone that is sending a recording or a
// file may send nothing before it is given up on. A variable for the test.
var mostPhoneSilence = 30 * time.Second

// coming reads what a phone sends for as long as it keeps coming: each
// read has the silence's length to bring something, however long the
// whole takes on a slow connection.
type coming struct {
	from io.ReadCloser
	conn *http.ResponseController
}

func whileItComes(w http.ResponseWriter, body io.ReadCloser) io.ReadCloser {
	c := &coming{from: body, conn: http.NewResponseController(w)}

	// From now, not from the first read: a refusal that reads nothing is
	// answered only after the server has read what is left of the request,
	// and a phone that sends nothing must not be waited for there either.
	_ = c.conn.SetReadDeadline(time.Now().Add(mostPhoneSilence))

	return c
}

func (c *coming) Read(p []byte) (int, error) {
	// A writer that has no connection under it (a test's) has no deadline
	// to set, and reads as it always did.
	_ = c.conn.SetReadDeadline(time.Now().Add(mostPhoneSilence))

	n, err := c.from.Read(p)
	if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
		// All of it came: the limit was for the sending. Left in force it
		// would end the request while the answer is still being worked
		// out (the recogniser takes longer than the silence).
		//
		// Not when the phone went silent: the limit stays as it ran out,
		// because the server reads what is left of a request before it
		// answers, and would wait there for a phone that sends nothing.
		_ = c.conn.SetReadDeadline(time.Time{})
	}

	return n, err
}

func (c *coming) Close() error { return c.from.Close() }

// The recogniser, as variables so a test needs no model on the machine.
var (
	haveRecogniser = func() (bool, string) {
		r, why := speech.FindRecogniser()

		return r != nil, why
	}

	transcribe = speech.TranscribeFast

	measure = speech.MeasureWAV
)

// oneDictation: one recording is turned into text at a time. The
// recogniser takes every core it is given; two at once would be slower
// than one after the other, and a page that sent twenty would stop the
// computer.
var oneDictation sync.Mutex

/*
 * handlePhoneHeard turns what was said into a phone into text and hands
 * it back. It starts nothing: the words go into the box on the phone and
 * are sent by the person, as typed words are.
 */
func (s *Server) handlePhoneHeard(w http.ResponseWriter, r *http.Request) {
	// A phone that stops sending is not waited for. The request keeps its
	// own body: the server closes a connection with much left unread
	// instead of reading it, and knows only its own kind of body for that.
	sent := whileItComes(w, r.Body)

	if ready, why := haveRecogniser(); !ready {
		failWith(w, http.StatusServiceUnavailable, "this computer cannot turn speech into text yet: "+why, "recogniser")

		return
	}

	raw, err := io.ReadAll(http.MaxBytesReader(w, sent, mostSpokenBytes))
	if errors.Is(err, os.ErrDeadlineExceeded) {
		failWith(w, http.StatusRequestTimeout, "the recording stopped arriving", "slow")

		return
	}

	if err != nil {
		failWith(w, http.StatusRequestEntityTooLarge, "that is longer than it takes at once", "long")

		return
	}

	if !phoneRecording(raw) {
		failWith(w, http.StatusBadRequest, "that is not a recording it can read", "recording")

		return
	}

	if !oneDictation.TryLock() {
		failWith(w, http.StatusTooManyRequests, "it is still turning the last recording into text", "busy")

		return
	}

	defer oneDictation.Unlock()

	// Beside nothing personal, and gone as soon as it is read.
	f, err := os.CreateTemp("", "pn-phone-*.wav")
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	path := f.Name()

	defer os.Remove(path)

	_, err = f.Write(raw)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}

	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	// Silence is not sent to the recogniser: it invents words for it.
	if level, err := measure(path); err == nil && level.Silent {
		ok(w, map[string]any{"text": "", "silent": true})

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()

	text, err := transcribe(ctx, path)
	if err != nil {
		s.log.Info("a recording from a phone was not turned into text", "error", err)
		failWith(w, http.StatusInternalServerError, "the recording could not be turned into text", "failed")

		return
	}

	text = strings.TrimSpace(text)

	// What the recogniser says of a room with nobody speaking in it.
	if speech.Ghost(text) {
		text = ""
	}

	ok(w, map[string]any{"text": text, "silent": text == ""})
}

/*
 * phoneRecording is a recording in the one form the phone's page writes:
 * a WAVE file with the plain 44-byte header, plain samples, one channel,
 * 16 000 a second, 16 bits, and something in it. Any other form is
 * refused: the limit of a minute is a limit of bytes only while a second
 * is a known number of them, and the check for silence reads this form.
 */
func phoneRecording(raw []byte) bool {
	if len(raw) <= 44 || !bytes.Equal(raw[0:4], []byte("RIFF")) || !bytes.Equal(raw[8:16], []byte("WAVEfmt ")) ||
		!bytes.Equal(raw[36:40], []byte("data")) {
		return false
	}

	le16 := func(at int) int { return int(raw[at]) | int(raw[at+1])<<8 }
	le32 := func(at int) int { return le16(at) | le16(at+2)<<16 }

	return le32(16) == 16 && le16(20) == 1 && le16(22) == 1 && le32(24) == 16000 && le16(32) == 2 && le16(34) == 16
}

// mostPhoneFileBody is one file and the form around it.
const mostPhoneFileBody = brain.MostFromPhoneBytes + (1 << 20)

/*
 * handlePhoneFile keeps a photo or a document a phone hands over and
 * answers with where it is on this computer, which is how the page
 * attaches a file to a message. One file a request.
 */
func (s *Server) handlePhoneFile(w http.ResponseWriter, r *http.Request) {
	// Nor is a file that stops arriving waited for. A slow one that keeps
	// arriving is: the limit is on the silence, not on the whole file.
	r.Body = http.MaxBytesReader(w, whileItComes(w, r.Body), mostPhoneFileBody)

	form, err := r.MultipartReader()
	if err != nil {
		failWith(w, http.StatusBadRequest, "send the file as a form", "form")

		return
	}

	for {
		part, err := form.NextPart()
		if errors.Is(err, os.ErrDeadlineExceeded) {
			failWith(w, http.StatusRequestTimeout, "the file stopped arriving", "slow")

			return
		}

		if err != nil {
			failWith(w, http.StatusBadRequest, "no file came", "form")

			return
		}

		if part.FormName() != "file" || part.FileName() == "" {
			part.Close()

			continue
		}

		path, err := s.brain.AddFromPhone(part.FileName(), part, time.Now())
		part.Close()

		var tooLarge *http.MaxBytesError

		switch {
		case errors.Is(err, brain.ErrTooLarge) || errors.As(err, &tooLarge):
			failWith(w, http.StatusRequestEntityTooLarge, "that file is larger than it takes from a phone", "large")
		case errors.Is(err, brain.ErrFromPhoneFull):
			failWith(w, http.StatusInsufficientStorage, "the folder for what phones hand over is full", "full")
		case errors.Is(err, os.ErrDeadlineExceeded):
			failWith(w, http.StatusRequestTimeout, "the file stopped arriving", "slow")
		case errors.Is(err, brain.ErrNotTaken):
			failWith(w, http.StatusUnsupportedMediaType, "that is not a picture or a document it can read", "kind")
		case err != nil:
			s.log.Warn("a file from a phone was not kept", "error", err)
			failWith(w, http.StatusInternalServerError, "the file could not be kept", "kept")
		default:
			ok(w, map[string]any{"path": path, "name": filepath.Base(path)})
		}

		return
	}
}

/*
 * handlePhoneNews is what a phone's page asks while nobody is looking at
 * it, to know whether to show a notice: what waits for a yes, and the
 * number of the newest answer. Small on purpose: it is asked often, and
 * the words of an answer are not in it (a notice on a locked phone is
 * read by whoever holds the phone).
 */
func (s *Server) handlePhoneNews(w http.ResponseWriter, r *http.Request) {
	type waiting struct {
		ID        int64  `json:"id"`
		Summary   string `json:"summary"`
		SummaryBG string `json:"summary_bg,omitempty"`
	}

	news := struct {
		Waiting []waiting `json:"waiting"`
		Answer  int64     `json:"answer"`
	}{Waiting: []waiting{}}

	cards, err := s.brain.ApprovalCards()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	for _, card := range cards {
		news.Waiting = append(news.Waiting, waiting{ID: card.ID, Summary: card.Summary, SummaryBG: card.SummaryBG})
	}

	if c, err := s.brain.DB.LatestConversation(); err == nil && c != nil {
		if history, err := s.brain.DB.History(c.ID); err == nil {
			for i := len(history) - 1; i >= 0; i-- {
				if history[i].Role == "assistant" {
					news.Answer = history[i].ID

					break
				}
			}
		}
	}

	ok(w, news)
}

// The limits of notes written on a phone away from the computer.
const (
	mostPhoneNotes     = 50
	mostPhoneNoteRunes = 2000
)

// mostPhoneNotesAnHour bounds what one phone puts on the list in an hour:
// a phone, or a page open on it, cannot fill the list without end.
const mostPhoneNotesAnHour = 200

// phoneNotesSeen are the notes already put on the list, by the phone and
// the name it gave each, and how many each phone put there this hour. A
// phone that did not hear the answer sends its notes again, and nothing is
// put on the list twice. Of this run of the program only; a note is small
// and the list is the person's to tidy.
type phoneNotesSeen struct {
	mu    sync.Mutex
	seen  map[string]time.Time
	hours map[string]*phoneHour
}

type phoneHour struct {
	began time.Time
	notes int
}

// has reports whether a note is already on the list.
func (p *phoneNotesSeen) has(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	_, found := p.seen[name]

	return found
}

// room reports whether a phone may put n more notes on the list now.
func (p *phoneNotesSeen) room(device string, n int, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	h := p.hours[device]

	return h == nil || now.Sub(h.began) >= time.Hour || h.notes+n <= mostPhoneNotesAnHour
}

// kept notes that a note is on the list.
func (p *phoneNotesSeen) kept(device, name string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.seen == nil {
		p.seen, p.hours = map[string]time.Time{}, map[string]*phoneHour{}
	}

	// What was handed over a day ago is not asked about again; and never
	// more names than a few phones make in a day.
	if len(p.seen) >= 8192 {
		for known, at := range p.seen {
			if now.Sub(at) > 24*time.Hour {
				delete(p.seen, known)
			}
		}

		// Still full of today's: the older half goes, never all of them,
		// so a phone that asks again about its newest notes is still known.
		if len(p.seen) >= 8192 {
			times := make([]time.Time, 0, len(p.seen))
			for _, at := range p.seen {
				times = append(times, at)
			}

			sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
			middle := times[len(times)/2]

			for known, at := range p.seen {
				if at.Before(middle) {
					delete(p.seen, known)
				}
			}

			// All of one moment: nothing was older than the middle.
			if len(p.seen) >= 8192 {
				p.seen = map[string]time.Time{}
			}
		}
	}

	p.seen[name] = now

	h := p.hours[device]
	if h == nil || now.Sub(h.began) >= time.Hour {
		h = &phoneHour{began: now}
		p.hours[device] = h
	}

	h.notes++
}

/*
 * handlePhoneNotes (Pro) takes what was written on a paired phone while
 * the computer was out of reach and puts each note on the list. The phone
 * keeps a note until this says it has it.
 *
 * Whether Pro is active is decided here. Refused, the notes stay on the
 * phone, and its page hands them to the person instead of losing them.
 */
func (s *Server) handlePhoneNotes(w http.ResponseWriter, r *http.Request) {
	who := s.whoIsAsking(r)
	if !who.Known || who.Here {
		fail(w, http.StatusBadRequest, "notes come from a paired phone")

		return
	}

	var body struct {
		Notes []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"notes"`
	}

	if !decodeUpTo(w, r, &body, 1<<20) {
		return
	}

	if !s.brain.ProHas(pro.Phone) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": brain.ErrNeedsPro.Error(), "why": "pro"})

		return
	}

	if len(body.Notes) > mostPhoneNotes {
		fail(w, http.StatusRequestEntityTooLarge, "too many notes at once")

		return
	}

	type note struct{ id, name, text string }

	// A name said twice in one request is one note.
	twice := map[string]bool{}

	var (
		kept  = []string{}
		fresh []note
	)

	for _, n := range body.Notes {
		id, text := strings.TrimSpace(n.ID), strings.TrimSpace(n.Text)
		if id == "" || len(id) > 64 || text == "" {
			continue
		}

		if runes := []rune(text); len(runes) > mostPhoneNoteRunes {
			text = string(runes[:mostPhoneNoteRunes])
		}

		// Told apart by the phone as well as by the name it gave.
		name := who.Device.ID + "/" + id

		if twice[name] {
			continue
		}

		twice[name] = true

		if s.phoneNotes.has(name) {
			kept = append(kept, id)

			continue
		}

		fresh = append(fresh, note{id, name, text})
	}

	now := time.Now()

	// Notes are handed over one request at a time, and the hour is counted
	// inside that turn: many requests at once do not each see an empty count.
	s.phoneNotesTurn.Lock()
	defer s.phoneNotesTurn.Unlock()

	// What another request put on the list while this one waited.
	waiting := fresh[:0]

	for _, n := range fresh {
		if s.phoneNotes.has(n.name) {
			kept = append(kept, n.id)
		} else {
			waiting = append(waiting, n)
		}
	}

	fresh = waiting

	// More than an hour's worth: none of the new ones is taken, the phone
	// keeps them and asks later. The ones it already has are answered for.
	if len(fresh) > 0 && !s.phoneNotes.room(who.Device.ID, len(fresh), now) {
		if len(kept) == 0 {
			failWith(w, http.StatusTooManyRequests, "that is more notes than it takes from a phone in an hour", "many")

			return
		}

		fresh = nil
	}

	for _, n := range fresh {

		if _, err := s.brain.DB.AddTodo("", n.text, nil); err != nil {
			s.log.Warn("a note from a phone was not kept", "error", err)

			continue
		}

		s.phoneNotes.kept(who.Device.ID, n.name, now)
		kept = append(kept, n.id)
	}

	if len(kept) > 0 {
		s.log.Info("notes from a phone were put on the list", "device", who.Device.ID, "notes", len(kept))
	}

	ok(w, map[string]any{"kept": kept})
}
