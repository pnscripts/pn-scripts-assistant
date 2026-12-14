package server

import (
	"errors"
	"net/http"

	"pn-scripts-assistant/internal/brain/paths"
)

/*
 * Where things are (ASSISTANT-FIND-ANY-BRAIN-1214): the lines the person is
 * told when the program changed something about where the brain, its
 * skills or the note of where the brain is are, by itself; and the undo of
 * the note.
 */

// handleFound is the lines to show, and what the journal holds.
func (s *Server) handleFound(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{
		"notices": s.brain.Notices(),
		"journal": s.brain.DB.Journaled(),
	})
}

// handleFoundSeen takes the lines away once read.
func (s *Server) handleFoundSeen(w http.ResponseWriter, r *http.Request) {
	s.brain.SeenNotices()

	ok(w, map[string]any{"seen": true})
}

/*
 * handleFoundUndo puts back the note of where the brain is as it was
 * before the program last changed it. It takes effect at the next start:
 * the brain open now stays open.
 */
func (s *Server) handleFoundUndo(w http.ResponseWriter, r *http.Request) {
	k, err := paths.Undo()
	if errors.Is(err, paths.ErrNothingToUndo) {
		fail(w, http.StatusConflict, "nothing to undo")

		return
	}

	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	s.brain.SeenNotices()

	ok(w, map[string]any{"undone": true, "path": k.Path})
}
