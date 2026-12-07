package server

import (
	"errors"
	"net/http"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/routines"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The Automatic tasks screen (interface 2.0 step 7; brain/routines.go,
 * brain/routinescreen.go, assets/js/routines.js).
 *
 * Only the window makes, changes, switches and removes a routine: a routine
 * is work that starts with nobody asking, so a program on this computer
 * may not post here without the window's key (fromTheWindowOnly), and a
 * paired device reads the list but posts nothing (changedAtTheDeskOnly).
 * What a run waits on is a card like any other, answered through
 * /api/approvals, where a paired phone with every right may answer the
 * assistant's own cards.
 */

func (s *Server) handleRoutines(w http.ResponseWriter, r *http.Request) {
	v := s.brain.RoutinesScreen(time.Now())
	here := s.whoIsAsking(r).Here

	if !here {
		for i := range v.Runs {
			for j := range v.Runs[i].Waiting {
				v.Runs[i].Waiting[j].AtTheComputerOnly = brain.AnsweredAtTheComputerOnly(v.Runs[i].Waiting[j].Invocation)
			}
		}
	}

	ok(w, struct {
		brain.RoutinesView
		Here bool `json:"here"`
	}{v, here})
}

// routineBody is a routine as the page sends it.
type routineBody struct {
	Template    string            `json:"template"`
	Kind        string            `json:"kind"`
	Title       string            `json:"title"`
	Instruction string            `json:"instruction"`
	Schedule    routines.Schedule `json:"schedule"`
	On          *bool             `json:"on"`
	Lang        string            `json:"lang"`
}

func routineFailed(w http.ResponseWriter, err error) {
	var p routines.Problem

	switch {
	case errors.As(err, &p):
		failWith(w, http.StatusBadRequest, p.What, p.Key)
	case errors.Is(err, store.ErrTooManyRoutines):
		failWith(w, http.StatusConflict, err.Error(), "tooMany")
	case errors.Is(err, store.ErrNoRoutine):
		failWith(w, http.StatusNotFound, err.Error(), "gone")
	default:
		fail(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) handleRoutineNew(w http.ResponseWriter, r *http.Request) {
	var body routineBody

	if !decodeUpTo(w, r, &body, 16<<10) {
		return
	}

	var made routines.Routine

	if body.Template != "" {
		t, found := routines.TemplateByID(body.Template)
		if !found {
			failWith(w, http.StatusBadRequest, "there is no such template", "template")

			return
		}

		made = routines.FromTemplate(t, body.Lang)
	} else {
		// In a person's own words: work done as a task. The built-in kinds
		// come only from their templates.
		made = routines.Routine{Kind: routines.Ask, On: true}
	}

	if body.Title != "" {
		made.Title = body.Title
	}

	if made.Kind == routines.Ask && body.Instruction != "" {
		made.Instruction = body.Instruction
	}

	if body.Schedule.Repeat != "" {
		made.Schedule = body.Schedule
	}

	got, err := s.brain.AddRoutine(made)
	if err != nil {
		routineFailed(w, err)

		return
	}

	ok(w, got)
}

func (s *Server) handleRoutineChange(w http.ResponseWriter, r *http.Request) {
	id, good := idOf(w, r)
	if !good {
		return
	}

	var body routineBody

	if !decodeUpTo(w, r, &body, 16<<10) {
		return
	}

	had, err := s.brain.DB.Routine(id)
	if err != nil {
		routineFailed(w, err)

		return
	}

	had.Title, had.Instruction, had.Schedule = body.Title, body.Instruction, body.Schedule

	if body.On != nil {
		had.On = *body.On
	}

	got, err := s.brain.ChangeRoutine(had)
	if err != nil {
		routineFailed(w, err)

		return
	}

	ok(w, got)
}

func (s *Server) handleRoutineOn(w http.ResponseWriter, r *http.Request) {
	id, good := idOf(w, r)
	if !good {
		return
	}

	var body struct {
		On bool `json:"on"`
	}

	if !decodeUpTo(w, r, &body, 1<<10) {
		return
	}

	if err := s.brain.SetRoutineOn(id, body.On); err != nil {
		routineFailed(w, err)

		return
	}

	ok(w, map[string]bool{"on": body.On})
}

func (s *Server) handleRoutineDelete(w http.ResponseWriter, r *http.Request) {
	id, good := idOf(w, r)
	if !good {
		return
	}

	if err := s.brain.DeleteRoutine(id); err != nil {
		routineFailed(w, err)

		return
	}

	ok(w, map[string]bool{"removed": true})
}
