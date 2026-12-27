package server

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/maildesk"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The Mail screen (interface 2.0 step 5), beyond the list and the drafts:
 * the last look at a draft as it is being changed, the files that go with
 * it, a message's headers, and moving a message to the spam folder.
 *
 * Each is pressed by its person in the window: posts are the window's only
 * and reads of a message are too (desk.go), a paired device reads but does
 * not change (guard.go, /api/mail). Moving to spam is written in What I did.
 *
 * What the page shows (assets/js/maildesk.js):
 *
 * New mail sorted by the program from its headers, under four filters with
 * their counts: waiting for a reply, from people, newsletters, suspicious.
 * Beside each message whether a reply is drafted. A suspicious message is a
 * card with Move to spam (mail read from the server only: Thunderbird's own
 * folders are only read here) and Show the headers. Nothing is opened to
 * sort it; "Draft a reply" hands the request to the conversation.
 *
 * The draft waits in the side column with the last look before Send (the
 * server's check, again as the words change): when the text speaks of an
 * attachment and none is there, "Attach a file" is the main button and
 * "Send without a file" the second. Send is the yes for that one message
 * (ADR 0009) and asks a second press; nothing is sent without it. Drawn
 * with textContent only. Nothing polls: it reads when shown, on Refresh and
 * after each press.
 * Where the office wants sending approved by somebody else, the press asks
 * for that and the message waits (brain/officemail.go).
 */

func fileNames(files []store.DraftFile) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Name
	}

	return out
}

// handleMailCheck is the last look at the words as they stand in the box,
// before they are saved: nothing is kept, nothing read.
func (s *Server) handleMailCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Body    string   `json:"body"`
		Subject string   `json:"subject"`
		Files   []string `json:"files"`
	}

	if !decodeUpTo(w, r, &body, 1<<20) {
		return
	}

	owner := ""
	if s.brain.Desk.Owner != nil {
		owner = s.brain.Desk.Owner()
	}

	ok(w, maildesk.CheckDraft(body.Body, body.Subject, owner, body.Files, time.Now()))
}

// handleDraftFileAdd attaches the bytes of the request to a waiting draft;
// the name is in ?name=, the kind in Content-Type.
func (s *Server) handleDraftFileAdd(w http.ResponseWriter, r *http.Request) {
	id, good := idOf(w, r)
	if !good {
		return
	}

	name := strings.TrimSpace(r.URL.Query().Get("name"))

	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, store.MostDraftBytes+1))

	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		fail(w, http.StatusRequestEntityTooLarge, store.ErrDraftTooHeavy.Error())

		return
	}

	if err != nil {
		fail(w, http.StatusBadRequest, "The file could not be read: "+err.Error())

		return
	}

	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind == "application/json" {
		kind = ""
	}

	f, err := s.brain.DB.AddDraftFile(id, name, kind, data)

	switch {
	case errors.Is(err, store.ErrNoDraft):
		fail(w, http.StatusNotFound, "That draft is no longer waiting.")
	case errors.Is(err, store.ErrDraftTooHeavy):
		fail(w, http.StatusRequestEntityTooLarge, err.Error())
	case err != nil:
		fail(w, http.StatusBadRequest, err.Error())
	default:
		ok(w, f)
	}
}

func (s *Server) handleDraftFileRemove(w http.ResponseWriter, r *http.Request) {
	id, good := idOf(w, r)
	if !good {
		return
	}

	fileID, err := strconv.ParseInt(r.PathValue("file"), 10, 64)
	if err != nil || fileID < 1 {
		fail(w, http.StatusBadRequest, "That is not a file of this draft.")

		return
	}

	if err := s.brain.DB.RemoveDraftFile(id, fileID); err != nil {
		fail(w, http.StatusNotFound, "That file is no longer on a waiting draft.")

		return
	}

	ok(w, map[string]any{"removed": fileID})
}

// handleMailHeaders shows every header of one message as it came: what the
// sender's address, the servers it passed and the reply address really say.
func (s *Server) handleMailHeaders(w http.ResponseWriter, r *http.Request) {
	letItThink(w)

	raw, err := s.brain.Desk.Headers(r.Context(), r.URL.Query().Get("ref"), r.URL.Query().Get("key"))

	switch {
	case errors.Is(err, tools.ErrNotARef):
		fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, tools.ErrMailMoved):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, tools.ErrNoMail):
		fail(w, http.StatusNotFound, err.Error())
	case err != nil:
		fail(w, http.StatusBadGateway, "The headers could not be read: "+err.Error())
	default:
		ok(w, map[string]any{"headers": raw})
	}
}

// handleMailJunk moves one message to the spam folder: its person pressing
// Move to spam on that message, written in What I did.
func (s *Server) handleMailJunk(w http.ResponseWriter, r *http.Request) {
	letItThink(w)

	var body struct {
		Ref     string `json:"ref"`
		Key     string `json:"key"`
		From    string `json:"from"`
		Subject string `json:"subject"`
	}

	if !decodeUpTo(w, r, &body, 1<<14) {
		return
	}

	moved, err := s.brain.Desk.MoveToJunk(r.Context(), body.Ref, body.Key)

	switch {
	case errors.Is(err, tools.ErrNotARef):
		fail(w, http.StatusBadRequest, err.Error())

		return
	case errors.Is(err, tools.ErrMailMoved), errors.Is(err, tools.ErrLocalReadOnly), errors.Is(err, tools.ErrNoMail):
		fail(w, http.StatusConflict, err.Error())

		return
	}

	// A move done is written as the message the server had at that place,
	// never the words the page sent along; a failed one (nothing found to
	// say) with the page's words, clipped.
	who, subject := maildesk.Name(moved.From), moved.Subject
	if err != nil {
		who, subject = clip(maildesk.Name(body.From)), clip(body.Subject)
	}

	deed := store.Deed{
		Tool: "move_to_spam", Summary: "Move to spam: " + who + ", " + subject,
		SummaryBG: "Преместване в спам: " + who + ", " + subject,
		Asked:     "ref: " + body.Ref, Changes: true,
		Specialist: "you, from the Mail page", Outcome: "done", Result: "Moved to " + moved.Folder,
	}

	if err != nil {
		deed.Outcome, deed.Result = "failed", err.Error()
	}

	_, _ = s.brain.DB.AddDeed(deed)

	if err != nil {
		fail(w, http.StatusBadGateway, "The message was not moved: "+err.Error())

		return
	}

	ok(w, map[string]any{"folder": moved.Folder})
}

// clip keeps a line the page sent to a length a record line can carry.
func clip(s string) string {
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}

	return s
}
