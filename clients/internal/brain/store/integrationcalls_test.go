package store

import "testing"

// How often each integration was used, as the System screen says it: only
// the calls of its tools count, not its starts, sign-ins or approvals, and
// each server its own.
func TestIntegrationCallsCountOnlyCalls(t *testing.T) {
	d := open(t)

	for _, e := range []IntegrationEvent{
		{Server: "files", Event: "approved"}, {Server: "files", Event: "activated"},
		{Server: "files", Event: "call", Tool: "read"}, {Server: "files", Event: "call", Tool: "list"},
		{Server: "files", Event: "call", Tool: "read"}, {Server: "github", Event: "signed in"},
		{Server: "github", Event: "call", Tool: "issues"}, {Server: "calendar", Event: "changed in claude-code"},
	} {
		if err := d.NoteIntegration(e); err != nil {
			t.Fatal(err)
		}
	}

	got, err := d.IntegrationCalls()
	if err != nil {
		t.Fatal(err)
	}

	if got["files"] != 3 || got["github"] != 1 || got["calendar"] != 0 || len(got) != 2 {
		t.Errorf("counted %v", got)
	}
}
