package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/rules"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * The few lines anybody who reads Settings may read count two different
 * things, each under its own name: the calls of this computer that wait
 * for somebody else in the office (waiting_for_others), and the requests
 * of others that wait for this computer's person (waiting_for_me). One
 * number called "waiting" said 0 at a seat whose own request was in the
 * folder, waiting for its approver: it counted only what had not reached
 * the folder yet.
 */

// sendsOut is a tool that sends something.
type sendsOut struct{}

func (sendsOut) Name() string                                             { return "send_out" }
func (sendsOut) Description() string                                      { return "Send something to somebody outside." }
func (sendsOut) Risk() tools.Risk                                         { return tools.Mutating }
func (sendsOut) Outward(json.RawMessage) []string                         { return []string{rules.Send} }
func (sendsOut) Parameters() json.RawMessage                              { return json.RawMessage(`{"type":"object"}`) }
func (sendsOut) Summarize(json.RawMessage) string                         { return "Send the offer to the client" }
func (sendsOut) Execute(context.Context, json.RawMessage) (string, error) { return "sent", nil }

// callsOnce is a model that asks for one tool once.
type callsOnce struct{ asked bool }

func (*callsOnce) Name() string                   { return "calls-once" }
func (*callsOnce) Available(context.Context) bool { return true }

func (c *callsOnce) Chat(context.Context, llm.Request) (llm.Response, error) {
	if c.asked {
		return llm.Response{Content: "Done."}, nil
	}

	c.asked = true

	return llm.Response{Content: "Doing it.", ToolCalls: []llm.ToolCall{{ID: "c1", Name: "send_out", Arguments: json.RawMessage(`{}`)}}}, nil
}

func TestTheFewLinesCountWhatWaitsForWhom(t *testing.T) {
	folder := t.TempDir()
	key := businessKey(t, 3)

	admin, pat := newSeatDesk(t), newSeatDesk(t)

	// few are the lines as a paired phone or the page's own poll reads them.
	few := func(d seatDesk) (others, me any) {
		t.Helper()

		code, out, raw, _ := d.call("GET", "/api/business", nil, false)
		if code != http.StatusOK {
			t.Fatalf("the few lines: %d %s", code, raw)
		}

		if _, old := out["waiting"]; old {
			t.Errorf("the few lines still carry a count named only \"waiting\": %s", raw)
		}

		// The status every page reads carries the same two numbers for the
		// count on the rail, and nothing of an office to a computer in none.
		_, status, raw, _ := d.call("GET", "/api/status", nil, false)

		counts, in := status["office"].(map[string]any)

		switch {
		case out["state"] == "none" && in:
			t.Errorf("the status of a computer in no office speaks of one: %s", raw)
		case out["state"] != "none" && (!in || len(counts) != 2 || counts["waiting_for_others"] != out["waiting_for_others"] || counts["waiting_for_me"] != out["waiting_for_me"]):
			t.Errorf("the status says %v of what waits, the few lines %v and %v", status["office"], out["waiting_for_others"], out["waiting_for_me"])
		}

		return out["waiting_for_others"], out["waiting_for_me"]
	}

	is := func(when string, d seatDesk, others, me int) {
		t.Helper()

		if o, m := few(d); o != float64(others) || m != float64(me) {
			t.Errorf("%s: waiting for others %v, for me %v (want %d and %d)", when, o, m, others, me)
		}
	}

	is("with no office", admin, 0, 0)

	if code, out := admin.post("/api/business/start", map[string]any{"folder": folder, "name": "Example Office", "key": key, "my_name": "Vera"}); code != http.StatusOK {
		t.Fatalf("starting: %d %v", code, out)
	}

	fingerprint := admin.office()["fingerprint"].(string)

	code, out := pat.post("/api/business/join", map[string]any{"folder": folder, "my_name": "Pat", "fingerprint": fingerprint})
	if code != http.StatusOK {
		t.Fatalf("joining: %d %v", code, out)
	}

	patSeat := out["office"].(map[string]any)["my_seat"].(string)

	if code, out := admin.post("/api/business/accept", map[string]any{"seat": patSeat, "key": admin.shownKey(patSeat), "role": "member", "publishes": false}); code != http.StatusOK {
		t.Fatalf("accepting: %d %v", code, out)
	}

	if code, out := admin.post("/api/business/approvals", map[string]any{"approvals": []map[string]any{{"id": "a1", "action": "send", "who": "admin", "note": ""}}}); code != http.StatusOK {
		t.Fatalf("the approval rule: %d %v", code, out)
	}

	pat.post("/api/business/refresh", map[string]any{})

	// Pat's assistant wants to send something, and Pat says yes.
	if err := pat.b.Agent.Registry.Register(sendsOut{}); err != nil {
		t.Fatal(err)
	}

	conv, err := pat.b.DB.NewConversation("an offer")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	res, err := pat.b.Agent.Run(ctx, conv, &callsOnce{}, []llm.Message{{Role: llm.RoleUser, Content: "Please send it."}})
	if err != nil || len(res.Pending) != 1 {
		t.Fatalf("the turn: %+v, %v", res, err)
	}

	is("before Pat's own yes", pat, 0, 0)

	if _, err := pat.b.Decide(ctx, res.Pending[0].ID, true); err != nil {
		t.Fatal(err)
	}

	is("after Pat's yes, before the folder has it", pat, 1, 0)

	// Written to the folder: it still waits for somebody else.
	pat.post("/api/business/refresh", map[string]any{})

	if n := pat.office()["waiting_requests"]; n != float64(0) {
		t.Fatalf("the request did not reach the folder: %v wait for it", n)
	}

	is("Pat, with the request in the folder", pat, 1, 0)

	// The administrator's computer learns of it at its next look.
	is("the administrator before looking", admin, 0, 0)

	admin.post("/api/business/refresh", map[string]any{})

	is("the administrator after looking", admin, 0, 1)

	// And the whole status says the same, under the same names.
	if o := pat.office(); o["waiting_for_others"] != float64(1) || o["waiting_for_me"] != float64(0) {
		t.Errorf("Pat's status: %v, %v", o["waiting_for_others"], o["waiting_for_me"])
	}

	if o := admin.office(); o["waiting_for_others"] != float64(0) || o["waiting_for_me"] != float64(1) {
		t.Errorf("the administrator's status: %v, %v", o["waiting_for_others"], o["waiting_for_me"])
	}

	// Decided: nothing waits for the administrator from that moment, and
	// nothing for anybody at Pat's after its next look.
	_, out = admin.get("/api/business/requests")

	forMe, _ := out["for_me"].([]any)
	if len(forMe) != 1 {
		t.Fatalf("what waits for the administrator: %v", out)
	}

	id := forMe[0].(map[string]any)["id"]

	if code, out := admin.post("/api/business/requests/decide", map[string]any{"id": id, "yes": true, "note": ""}); code != http.StatusOK {
		t.Fatalf("deciding: %d %v", code, out)
	}

	is("the administrator after deciding", admin, 0, 0)

	pat.post("/api/business/refresh", map[string]any{})

	is("Pat after the yes", pat, 0, 0)
}
