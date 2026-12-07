package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/codeagent"
)

/*
 * The Code screen (interface 2.0 step 6; brain/codescreen.go): the
 * assistant's own coding agent given a task in a folder, what it did shown
 * as steps and a difference, and the changes accepted, sent back for a fix,
 * or turned down; accepted changes taken back. Every route is the window's
 * own (desk.go) and at the desk only (guard.go): what a project holds is
 * read here, and accepting writes into the person's folder.
 */

func (s *Server) handleCode(w http.ResponseWriter, r *http.Request) {
	ok(w, s.brain.CodeScreenNow(r.Context()))
}

// codeFailed says a refusal with a key the page says in its language.
func codeFailed(w http.ResponseWriter, err error) {
	var moved *codeagent.MovedError

	key, status := "", http.StatusBadRequest

	switch {
	case errors.As(err, &moved):
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "key": "moved", "files": moved.Paths})

		return
	case errors.Is(err, brain.ErrCodeBusy):
		key, status = "busy", http.StatusConflict
	case errors.Is(err, brain.ErrCodeWaiting):
		key, status = "waiting", http.StatusConflict
	case errors.Is(err, brain.ErrCodeUntried):
		key, status = "untried", http.StatusConflict
	case errors.Is(err, brain.ErrCodeShown):
		key, status = "shown", http.StatusConflict
	case errors.Is(err, brain.ErrCodePrivacy):
		key, status = "privacy", http.StatusForbidden
	case errors.Is(err, brain.ErrCodeModel), errors.Is(err, brain.ErrNoModel):
		key = "model"
	case errors.Is(err, brain.ErrCodeNoRun):
		key, status = "norun", http.StatusNotFound
	case errors.Is(err, codeagent.ErrTooBig):
		key = "toobig"
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error(), "key": key})
}

func (s *Server) handleCodeStart(w http.ResponseWriter, r *http.Request) {
	var t brain.CodeTask

	if !decodeUpTo(w, r, &t, 64<<10) {
		return
	}

	if err := s.brain.StartCode(r.Context(), t); err != nil {
		codeFailed(w, err)

		return
	}

	ok(w, map[string]bool{"starting": true})
}

func (s *Server) handleCodeAnswer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID  int  `json:"id"`
		Yes bool `json:"yes"`
	}

	if !decodeUpTo(w, r, &body, 4<<10) {
		return
	}

	if err := s.brain.AnswerCode(body.ID, body.Yes); err != nil {
		codeFailed(w, err)

		return
	}

	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleCodeFix(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Words string `json:"words"`
	}

	if !decodeUpTo(w, r, &body, 32<<10) {
		return
	}

	v, err := s.brain.FixCode(body.Words)
	if err != nil {
		codeFailed(w, err)

		return
	}

	ok(w, v)
}

func (s *Server) handleCodeCancel(w http.ResponseWriter, r *http.Request) {
	if err := s.brain.CancelCode(); err != nil {
		codeFailed(w, err)

		return
	}

	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleCodeAccept(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Seen   string `json:"seen"`
		Anyway bool   `json:"anyway"`
	}

	if !decodeUpTo(w, r, &body, 4<<10) {
		return
	}

	a, err := s.brain.AcceptCode(body.Seen, body.Anyway)
	if err != nil {
		codeFailed(w, err)

		return
	}

	ok(w, a)
}

func (s *Server) handleCodeUndo(w http.ResponseWriter, r *http.Request) {
	a, err := s.brain.UndoCode(r.PathValue("id"))
	if err != nil {
		codeFailed(w, err)

		return
	}

	ok(w, a)
}
