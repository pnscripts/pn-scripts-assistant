package tools

import "testing"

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
