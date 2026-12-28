package server

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"pn-scripts-assistant/internal/brain/agent"
	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/mail"
	"pn-scripts-assistant/internal/brain/maildesk"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The Mail page: new mail sorted, and replies waiting for a yes.
 *
 * Reading is from the headers only and opens nothing. A draft is changed or
 * discarded freely; sending is its owner pressing Send on that one draft,
 * at the desk only (guard.go), and is recorded in What I did like any other
 * message sent in their name. In an office that wants sending approved, the
 * press asks for that instead (brain/officemail.go).
 */

func (s *Server) handleMailDigest(w http.ResponseWriter, r *http.Request) {
	letItThink(w)

	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	if hours <= 0 || hours > 24*31 {
		hours = 24
	}

	d, source, err := s.brain.Desk.Digest(r.Context(), hours)
	if errors.Is(err, tools.ErrNoMail) {
		ok(w, map[string]any{"none": true})

		return
	}

	if err != nil {
		fail(w, http.StatusBadGateway, "The mail could not be read: "+err.Error())

		return
	}

	ok(w, map[string]any{"digest": d, "source": source, "hours": hours,
		"checked_at": time.Now().UTC().Format(time.RFC3339), "drafted": s.draftedFor()})
}

/*
 * draftedFor is, for each message a draft answers (by its key), the newest
 * such draft's number and state: what the list says beside a message
 * ("draft ready", "sent"). Discarded drafts say nothing.
 */
func (s *Server) draftedFor() map[string]map[string]any {
	out := map[string]map[string]any{}

	all, err := s.brain.DB.Drafts("", 200)
	if err != nil {
		return out
	}

	for _, d := range all { // newest first
		if d.AnswersKey == "" || d.Status == store.DraftDiscarded {
			continue
		}

		if _, seen := out[d.AnswersKey]; !seen {
			out[d.AnswersKey] = map[string]any{"id": d.ID, "status": d.Status}
		}
	}

	return out
}

func (s *Server) handleDrafts(w http.ResponseWriter, r *http.Request) {
	all, err := s.brain.DB.Drafts("", 100)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	waiting, done := []store.Draft{}, []store.Draft{}

	for _, d := range all {
		switch {
		case d.Sending():
			d.Status = "sending"
			waiting = append(waiting, d)
		case d.Status == store.DraftWaiting, d.Status == store.DraftFailed, d.Status == store.DraftUnconfirmed:
			waiting = append(waiting, d)
		default:
			done = append(done, d)
		}
	}

	canSend := s.brain.Desk.Account != nil && s.brain.Desk.Account().Configured()

	// Each waiting draft with its files and the last look before Send.
	type shown struct {
		store.Draft
		Files []store.DraftFile `json:"files"`
		Check maildesk.Check    `json:"check"`

		// Office is who its sending waits for, once Send was pressed.
		Office *store.OfficeWait `json:"office,omitempty"`
	}

	owner := ""
	if s.brain.Desk.Owner != nil {
		owner = s.brain.Desk.Owner()
	}

	list := make([]shown, 0, len(waiting))
	atOffice := s.brain.DraftsAtOffice(waiting)

	for _, d := range waiting {
		files, err := s.brain.DB.DraftFiles(d.ID, false)
		if err != nil {
			files = []store.DraftFile{}
		}

		list = append(list, shown{Draft: d, Files: files, Check: maildesk.CheckDraft(d.Body, d.Subject, owner, fileNames(files), time.Now()),
			Office: atOffice[d.ID]})
	}

	ok(w, map[string]any{"waiting": list, "done": done, "can_send": canSend, "morning": s.brain.Settings().MailMorning})
}

// handleMailMorning switches the morning mail summary on or off. A setting,
// so at the desk only (guard.go, /api/settings).
func (s *Server) handleMailMorning(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On   bool   `json:"on"`
		Lang string `json:"lang"`
	}

	if !decodeUpTo(w, r, &body, 1<<10) {
		return
	}

	/*
	 * Switching it on reads the mailbox unasked once a day, and makes or
	 * switches on an automatic task: the window's own, at this computer
	 * (as /api/routines/), even when the setting already says on and
	 * another mail routine is off. Switching it off is anybody's.
	 */
	if body.On && !s.whoIsAsking(r).Here {
		failWith(w, http.StatusForbidden, "the morning summary is switched on at the computer", "onAtTheComputer")

		return
	}

	before := s.brain.Settings()
	after := before
	after.MailMorning = body.On

	if body.On && !s.mayWiden(r) && (len(brain.Widens(before, after)) > 0 || !s.brain.MailRoutinesAllOn()) {
		s.windowWidens(w, r)

		return
	}

	// Since interface 2.0 step 7 the summary is an automatic task of its
	// own (kind mail): this switches it, and the setting follows.
	if err := s.brain.SetMailMorning(body.On, body.Lang); err != nil {
		fail(w, http.StatusInternalServerError, "That could not be saved: "+err.Error())

		return
	}

	ok(w, map[string]any{"morning": s.brain.Settings().MailMorning})
}

func (s *Server) handleDraftChange(w http.ResponseWriter, r *http.Request) {
	id, good := idOf(w, r)
	if !good {
		return
	}

	var body struct {
		To      string `json:"to"`
		Subject string `json:"subject"`
		Body    string `json:"body"`
	}

	if !decodeUpTo(w, r, &body, 1<<20) {
		return
	}

	dr, err := s.brain.DB.ChangeDraft(id, body.To, body.Subject, body.Body)
	if errors.Is(err, store.ErrNoDraft) {
		fail(w, http.StatusNotFound, "That draft is no longer waiting.")

		return
	}

	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	ok(w, dr)
}

func (s *Server) handleDraftDiscard(w http.ResponseWriter, r *http.Request) {
	id, good := idOf(w, r)
	if !good {
		return
	}

	if err := s.brain.DB.SetDraftStatus(id, store.DraftDiscarded, ""); err != nil {
		fail(w, http.StatusNotFound, "That draft is no longer waiting.")

		return
	}

	// Nor does anybody in the office have to read it any more.
	s.brain.WithdrawDraftRequests(r.Context(), id)

	ok(w, map[string]any{"discarded": id})
}

// handleDraftNotArrived is its owner saying that a message nobody confirmed
// did not go: Send then asks no more than for any other.
func (s *Server) handleDraftNotArrived(w http.ResponseWriter, r *http.Request) {
	id, good := idOf(w, r)
	if !good {
		return
	}

	if err := s.brain.DB.NotArrived(id); err != nil {
		fail(w, http.StatusNotFound, "That draft is no longer waiting.")

		return
	}

	ok(w, map[string]any{"waiting": id})
}

// askAgain is said to a press on a message that may have gone already.
const askAgain = "The mail server did not confirm this message. Look in your Sent folder before you send it again."

// handleDraftSend is its owner pressing Send on one draft: that press is the
// yes, for that message only. Where the office wants somebody else's too, the
// answer says the message waits for it ("waits", with the call), and nothing
// is sent here.
func (s *Server) handleDraftSend(w http.ResponseWriter, r *http.Request) {
	letItThink(w)

	id, good := idOf(w, r)
	if !good {
		return
	}

	dr, _ := s.brain.DB.Draft(id)

	// It may have gone already: a second sending is asked about by itself.
	again := r.URL.Query().Get("again") == "yes"
	if dr.Status == store.DraftUnconfirmed && !again {
		fail(w, http.StatusConflict, askAgain)

		return
	}

	press, err := s.brain.SendDraftThroughOffice(r.Context(), id)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	switch {
	case press.Asked && press.Call.Status == store.InvocationPending:
		ok(w, map[string]any{"waits": s.brain.RequestReached(r.Context(), press.Call, 2*time.Second)})

		return
	case press.Asked:
		// The rule went as it was pressed: sent by that yes, once.
		ok(w, map[string]any{"sent": id, "said": press.Call.Result})

		return
	}

	send := tools.SendDraftOnce
	if again {
		send = tools.SendWaitingDraft
	}

	said, err := send(s.brain.Desk, id)
	if errors.Is(err, store.ErrMayHaveGone) {
		// Another yes was sending it since it was looked at.
		fail(w, http.StatusConflict, askAgain)

		return
	}

	deed := store.Deed{
		Tool: "send_draft", Summary: "Send draft to " + dr.To + ": " + dr.Subject,
		SummaryBG: "Изпращане на чернова до " + dr.To + ": " + dr.Subject,
		Asked:     "id: " + strconv.FormatInt(id, 10), Changes: true, Leaves: "mail",
		Specialist: "you, from the Mail page", Outcome: "done", Result: said,
	}

	if err != nil {
		deed.Outcome, deed.Result = agent.DeedFailed, err.Error()
	}

	if errors.Is(err, mail.ErrUnconfirmed) {
		deed.Outcome = agent.DeedUnknown
	}

	_, _ = s.brain.DB.AddDeed(deed)

	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	ok(w, map[string]any{"sent": id, "said": said})
}
