package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/store"
)

/*
 * The Day screen (interface 2.0, step 4; brain/day.go, assets/js/day.js):
 * today and the next days in time order, the to-do items, the calendars
 * and the calendar writes waiting for a yes; a new reminder, and Done and
 * Snooze on one. These routes take the window's key from a program on this
 * computer (readInTheWindowOnly, fromTheWindowOnly); a paired phone reads
 * and changes them as it does the to-do lists. The older routes the screen
 * also uses (/api/plan, /api/todos, /api/diary, /api/approvals) are guarded
 * as they were, so this is not the only way to a person's day. A calendar
 * write is never made here: it is a tool call and waits for its card under
 * /api/approvals, as everywhere.
 */

func (s *Server) handleDay(w http.ResponseWriter, r *http.Request) {
	v := s.brain.Day(r.Context(), time.Now(), r.URL.Query().Get("refresh") == "1")

	// A device elsewhere is told which cards it cannot answer, as on the
	// approvals list (handleApprovals).
	if !s.whoIsAsking(r).Here {
		for i := range v.Waiting {
			v.Waiting[i].AtTheComputerOnly = brain.AnsweredAtTheComputerOnly(v.Waiting[i].Invocation)
		}
	}

	ok(w, v)
}

// handleDayReminder sets a new reminder: what, and when ("2006-01-02T15:04",
// local time, as a page's date and time fields give it). Not in the past.
func (s *Server) handleDayReminder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		What string `json:"what"`
		At   string `json:"at"`
	}

	if !decodeUpTo(w, r, &body, 1<<14) {
		return
	}

	what := strings.TrimSpace(body.What)
	if what == "" {
		fail(w, http.StatusBadRequest, "Say what to remind you of.")

		return
	}

	if len([]rune(what)) > 300 {
		fail(w, http.StatusBadRequest, "That is longer than 300 characters.")

		return
	}

	at, err := time.ParseInLocation("2006-01-02T15:04", strings.TrimSpace(body.At), time.Local)
	if err != nil {
		fail(w, http.StatusBadRequest, "That is not a date and time.")

		return
	}

	if at.Before(time.Now().Add(-time.Minute)) {
		fail(w, http.StatusBadRequest, "That time has passed.")

		return
	}

	rem, err := s.brain.DB.AddReminder(what, at)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	ok(w, rem)
}

func (s *Server) handleDayReminderDone(w http.ResponseWriter, r *http.Request) {
	id, good := idOf(w, r)
	if !good {
		return
	}

	rem, err := s.brain.DayReminderDone(id, time.Now())
	dayReminderAnswer(w, rem, err)
}

// handleDaySnooze moves a reminder by minutes (1 to a week; 60 when not
// said).
func (s *Server) handleDaySnooze(w http.ResponseWriter, r *http.Request) {
	id, good := idOf(w, r)
	if !good {
		return
	}

	var body struct {
		Minutes int `json:"minutes"`
	}

	if !decodeUpTo(w, r, &body, 1<<10) {
		return
	}

	if body.Minutes == 0 {
		body.Minutes = 60
	}

	if body.Minutes < 1 || body.Minutes > 7*24*60 {
		fail(w, http.StatusBadRequest, "Snooze by a minute up to a week.")

		return
	}

	rem, err := s.brain.DaySnooze(id, time.Duration(body.Minutes)*time.Minute, time.Now())
	dayReminderAnswer(w, rem, err)
}

func dayReminderAnswer(w http.ResponseWriter, rem store.Reminder, err error) {
	if errors.Is(err, store.ErrNoReminder) {
		fail(w, http.StatusNotFound, "That reminder is not there any more.")

		return
	}

	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())

		return
	}

	ok(w, rem)
}
