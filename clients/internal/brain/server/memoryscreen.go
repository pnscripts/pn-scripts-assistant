package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The Memory screen (interface 2.0, step 3; memory.js): what it knows with
 * the sources, correcting and forgetting, writing the memory out, and what
 * it did with Put back. Every route is the window's (readInTheWindowOnly,
 * fromTheWindowOnly) and a decision (atTheDeskOnly): a person's memory and
 * files. The facts waiting for a yes use the lessons' own routes.
 */

// mostFactsShown is how many facts one answer carries; a search narrows.
const mostFactsShown = 300

func (s *Server) handleMemoryFacts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	var ids []int64

	if raw := strings.TrimSpace(q.Get("ids")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
			if err != nil || id <= 0 || len(ids) >= 50 {
				fail(w, http.StatusBadRequest, "ids are up to fifty fact numbers, separated by commas")

				return
			}

			ids = append(ids, id)
		}
	}

	from := q.Get("from")
	if from != "" && from != "conversations" && from != "documents" {
		fail(w, http.StatusBadRequest, "from is conversations or documents")

		return
	}

	rows, err := s.brain.MemoryFacts(ids...)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	want := strings.ToLower(strings.TrimSpace(q.Get("q")))
	total := len(rows)
	shown := make([]brain.MemoryRow, 0, min(len(rows), mostFactsShown))
	matching := 0

	for _, row := range rows {
		if !factFrom(row, from) {
			continue
		}

		if want != "" && !strings.Contains(strings.ToLower(row.Content+"\n"+row.ContentBG+"\n"+row.Name), want) {
			continue
		}

		matching++

		if len(shown) < mostFactsShown {
			shown = append(shown, row)
		}
	}

	ok(w, map[string]any{"facts": shown, "total": total, "matching": matching})
}

// factFrom is the screen's filter: from conversations (said, told or
// corrected) or from documents (a file or a project).
func factFrom(row brain.MemoryRow, from string) bool {
	// A correction is filed with what it corrected: by a document's name.
	switch from {
	case "documents":
		return row.From == brain.FromDocument || row.From == brain.FromProject || (row.From == brain.FromYou && row.Where != "")
	case "conversations":
		return row.From == brain.FromConversation || (row.From == brain.FromYou && row.Where == "")
	}

	return true
}

func factID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, "That is not a fact number.")

		return 0, false
	}

	return id, true
}

func (s *Server) handleForgetFact(w http.ResponseWriter, r *http.Request) {
	id, good := factID(w, r)
	if !good {
		return
	}

	if err := s.brain.ForgetFact(id); err != nil {
		fail(w, memoryStatus(err), err.Error())

		return
	}

	ok(w, map[string]any{"forgotten": id})
}

func (s *Server) handleBringBackFact(w http.ResponseWriter, r *http.Request) {
	id, good := factID(w, r)
	if !good {
		return
	}

	if err := s.brain.BringBackFact(id); err != nil {
		fail(w, http.StatusConflict, err.Error())

		return
	}

	ok(w, map[string]any{"back": id})
}

func (s *Server) handleCorrectFact(w http.ResponseWriter, r *http.Request) {
	id, good := factID(w, r)
	if !good {
		return
	}

	var body struct {
		Text string `json:"text"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "that could not be read: "+err.Error())

		return
	}

	newID, err := s.brain.CorrectFact(r.Context(), id, body.Text)
	if err != nil {
		status := memoryStatus(err)

		if errors.Is(err, brain.ErrNoMeaningModel) {
			status = http.StatusServiceUnavailable
		}

		fail(w, status, err.Error())

		return
	}

	ok(w, map[string]any{"id": newID, "replaced": id})
}

func memoryStatus(err error) int {
	if errors.Is(err, brain.ErrNoSuchFact) {
		return http.StatusNotFound
	}

	return http.StatusBadRequest
}

func (s *Server) handleExportMemory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Lang string `json:"lang"`
	}

	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body)

	if body.Lang != "bg" {
		body.Lang = "en"
	}

	done, err := s.brain.ExportMemory(body.Lang, time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, "the memory could not be written out: "+err.Error())

		return
	}

	ok(w, done)
}

func (s *Server) handleMemoryActions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	var conversation int64

	if c := q.Get("conversation"); c != "" {
		id, err := strconv.ParseInt(c, 10, 64)
		if err != nil || id <= 0 {
			fail(w, http.StatusBadRequest, "That is not a conversation id.")

			return
		}

		conversation = id
	}

	limit := 100

	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 300 {
			limit = n
		}
	}

	kind := q.Get("kind")
	if kind == "all" {
		kind = ""
	}

	actions, err := s.brain.ActionsLog(kind, conversation, limit)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())

		return
	}

	ok(w, map[string]any{"actions": actions})
}

func deedOf(raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)

	return id, err == nil && id > 0
}

func (s *Server) handlePutBackPreview(w http.ResponseWriter, r *http.Request) {
	id, good := deedOf(r.URL.Query().Get("deed"))
	if !good {
		fail(w, http.StatusBadRequest, "That is not an action number.")

		return
	}

	plan, err := s.brain.PutBackPreview(id)
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())

		return
	}

	ok(w, plan)
}

func (s *Server) handlePutBack(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Deed int64 `json:"deed"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Deed <= 0 {
		fail(w, http.StatusBadRequest, "say which action to put back")

		return
	}

	on := ""
	if !s.whoIsAsking(r).Here {
		on = store.DecidedOnDevice
	}

	plan, err := s.brain.PutBackDeed(r.Context(), body.Deed, on)

	switch {
	case errors.Is(err, brain.ErrNothingToPutBack):
		fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, brain.ErrChangedSince):
		failWith(w, http.StatusConflict, err.Error(), "later")
	case errors.Is(err, brain.ErrPutBackProtected):
		failWith(w, http.StatusForbidden, err.Error(), "protected")
	case err != nil:
		fail(w, http.StatusConflict, err.Error())
	default:
		ok(w, plan)
	}
}

// failWith is fail with a fixed word the page says in its own language.
func failWith(w http.ResponseWriter, status int, message, why string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message, "why": why})
}
