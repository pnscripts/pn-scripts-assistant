package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/placewords"
)

/*
 * The Documents screen (interface 2.0, step 2). Every route here is the
 * window's (readInTheWindowOnly, fromTheWindowOnly): the list names a
 * person's files and the text is their words.
 */

func (s *Server) handleDocuments(w http.ResponseWriter, r *http.Request) {
	view, err := s.brain.DocumentsOverview()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	ok(w, view)
}

func (s *Server) handleDocumentText(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")

	list, err := s.brain.DocumentText(path)
	if errors.Is(err, brain.ErrNotADocument) {
		fail(w, http.StatusNotFound, err.Error())

		return
	}

	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	type passage struct {
		N    int    `json:"n"`
		Page int    `json:"page"`
		Text string `json:"text"`
	}

	out := make([]passage, 0, len(list))
	pages := 0

	for _, p := range list {
		out = append(out, passage{N: p.N, Page: p.Page, Text: p.Text})

		if p.Page > pages {
			pages = p.Page
		}
	}

	ok(w, map[string]any{"path": filepath.Clean(path), "name": filepath.Base(path), "pages": pages, "passages": out})
}

func (s *Server) handleDocumentSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || len(q) > 500 {
		fail(w, http.StatusBadRequest, "say what to look for, in at most 500 characters")

		return
	}

	hits, meaning, err := s.brain.SearchDocuments(r.Context(), q)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	if hits == nil {
		hits = []brain.DocumentHit{}
	}

	ok(w, map[string]any{"hits": hits, "meaning": meaning})
}

func (s *Server) handleDocumentsPause(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paused bool `json:"paused"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "could not read that request")

		return
	}

	if err := s.brain.PauseDocuments(body.Paused); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	ok(w, map[string]any{"paused": body.Paused})
}

func (s *Server) handleDocumentsAgain(w http.ResponseWriter, r *http.Request) {
	n, err := s.brain.ReadDocumentsAgain()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	ok(w, map[string]any{"again": n})
}

// mostAddedAtOnce bounds one drop: the files, and the bytes of the whole
// request (each file is also held to brain.MostAddedBytes).
const (
	mostAddedAtOnce = 50
	mostAddedBody   = 200 << 20
)

/*
 * handleDocumentsAdd keeps the files dropped on the screen in the knowledge
 * folder and reads them in the background, one after another. Says which
 * were kept and which not, with why.
 */
func (s *Server) handleDocumentsAdd(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, mostAddedBody)

	form, err := r.MultipartReader()
	if err != nil {
		fail(w, http.StatusBadRequest, "send the files as a form")

		return
	}

	added := []string{}
	refused := []map[string]string{}

	for n := 0; ; n++ {
		part, err := form.NextPart()
		if err != nil {
			break
		}

		if part.FormName() != "file" || part.FileName() == "" {
			part.Close()

			continue
		}

		if n >= mostAddedAtOnce {
			refused = append(refused, map[string]string{"name": part.FileName(), "why": "too many at once"})
			part.Close()

			continue
		}

		path, err := s.brain.AddDocument(part.FileName(), part)
		part.Close()

		if err != nil {
			refused = append(refused, map[string]string{"name": filepath.Base(part.FileName()), "why": placewords.Say(err)})

			continue
		}

		added = append(added, path)
	}

	if len(added) > 0 {
		go func(paths []string) {
			for _, path := range paths {
				// Long enough to wait out a round holding the index (docindex.writing).
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
				if err := s.brain.ReadAdded(ctx, path); err != nil {
					s.log.Info("an added document was not read", "error", err)
				}
				cancel()
			}
		}(added)
	}

	names := make([]string, len(added))
	for i, p := range added {
		names[i] = filepath.Base(p)
	}

	ok(w, map[string]any{"added": names, "refused": refused})
}

func (s *Server) handleDocumentsRecognise(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}

	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "could not read that request")

		return
	}

	err := s.brain.StartRecognising(body.Path)

	switch {
	case errors.Is(err, brain.ErrNotADocument):
		fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, brain.ErrNotAScan):
		fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, brain.ErrRecognising):
		fail(w, http.StatusConflict, err.Error())
	case err != nil:
		fail(w, http.StatusInternalServerError, placewords.Say(err))
	default:
		ok(w, map[string]any{"recognising": filepath.Clean(body.Path)})
	}
}
