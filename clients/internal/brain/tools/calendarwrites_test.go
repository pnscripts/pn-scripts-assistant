package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"pn-scripts-assistant/internal/brain/caldav"
)

// Every tool that writes to a calendar is on the Day screen's list, and
// changes something (so it waits for a yes).
func TestEveryCalendarWriteIsListedAndAsks(t *testing.T) {
	writes := map[string]Tool{}

	for _, tool := range []Tool{PutInTheDiary{}, ChangeTheDiary{}, WriteCalendar{}, WhatIsOn{}, ReadCalendar{}} {
		if tool.Risk() == Mutating {
			writes[tool.Name()] = tool
		}
	}

	listed := map[string]bool{}
	for _, name := range CalendarWrites {
		listed[name] = true

		if _, ok := writes[name]; !ok {
			t.Errorf("%s is listed as a calendar write but is not a Mutating calendar tool", name)
		}
	}

	for name := range writes {
		if !listed[name] {
			t.Errorf("%s writes to a calendar and is not on CalendarWrites", name)
		}
	}
}

// A write that reached the online calendar is told (Planner.AfterWrite), so
// the Day screen reads it again; a write that failed is not.
func TestAWriteToTheOnlineCalendarIsTold(t *testing.T) {
	told := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusCreated)

			return
		}

		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	plan := Planner{Online: func() caldav.Calendar { return caldav.Calendar{URL: srv.URL + "/cal/"} }, AfterWrite: func() { told++ }}
	raw, _ := json.Marshal(map[string]any{"title": "Meeting", "starts": "2030-01-02 11:00"})

	if _, err := (WriteCalendar{Plan: plan}).Execute(context.Background(), raw); err != nil {
		t.Fatal(err)
	}

	if told != 1 {
		t.Errorf("told %d times after a write, want 1", told)
	}

	plan.Online = func() caldav.Calendar { return caldav.Calendar{URL: "https://127.0.0.1:1/cal/"} }
	WriteCalendar{Plan: plan}.Execute(context.Background(), raw)

	if told != 1 {
		t.Errorf("told after a write that failed")
	}
}
