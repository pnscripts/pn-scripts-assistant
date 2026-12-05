package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * Merged tools, switched-off groups and the count of calls, through a turn
 * (1.5.0). The registry's own rules are tested in package tools; these hold
 * the loop to the two promises the change rests on: merging changes what
 * the model reads and never what a person is asked to agree to, and what is
 * switched off is refused as well as hidden.
 */

// part is a stand-in tool that counts its runs and keeps what it was handed.
type part struct {
	name string
	risk tools.Risk
	ran  *[]string
	cues []string
}

func (p part) Name() string        { return p.name }
func (p part) Description() string { return "stand-in " + p.name }
func (p part) Risk() tools.Risk    { return p.risk }

func (p part) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)
}

func (p part) Summarize(json.RawMessage) string { return "the card of " + p.name }

func (p part) Execute(_ context.Context, args json.RawMessage) (string, error) {
	*p.ran = append(*p.ran, p.name+" "+string(args))

	return p.name + " did it", nil
}

// cued is a part that is offered only when one of its words is said.
type cued struct{ part }

func (c cued) Cues() []string { return c.cues }

func mergedLoop(t *testing.T) (*Loop, *store.DB, *[]string) {
	t.Helper()

	ran := &[]string{}

	loop, db := newLoop(t,
		part{name: "list_todos", risk: tools.Safe, ran: ran},
		part{name: "add_todo", risk: tools.Mutating, ran: ran},
		part{name: "read_file", risk: tools.Safe, ran: ran},
		part{name: "press_it", risk: tools.Mutating, ran: ran},
	)

	loop.Registry.Merge(tools.Merged{Name: "todo", Lead: "Lists.", Parts: []tools.Part{
		{Tool: "list_todos", Actions: []string{"list"}, Default: true, Says: "show"},
		{Tool: "add_todo", Actions: []string{"add"}, Says: "add"},
	}})

	return loop, db, ran
}

func calling(name, args string) *scripted {
	return &scripted{replies: []llm.Response{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Name: name, Arguments: json.RawMessage(args)}}},
		{Content: "Done."},
	}}
}

func offeredTo(model *scripted) string {
	var names []string

	for _, spec := range model.seen[0].Tools {
		names = append(names, spec.Name)
	}

	return strings.Join(names, ",")
}

func TestTheModelIsShownTheMergedToolAndNotItsParts(t *testing.T) {
	loop, db, _ := mergedLoop(t)
	conv, _ := db.NewConversation("t")
	model := &scripted{}

	if _, err := loop.Run(context.Background(), conv, model, nil); err != nil {
		t.Fatal(err)
	}

	if got := offeredTo(model); got != "press_it,read_file,todo" {
		t.Errorf("offered %s, want press_it,read_file,todo", got)
	}
}

// The part that only looks runs without asking, although another part of
// the same merged tool changes something.
func TestAMergedCallRunsThePartItNames(t *testing.T) {
	loop, db, ran := mergedLoop(t)
	conv, _ := db.NewConversation("t")
	model := calling("todo", `{"action":"list","text":"milk"}`)

	res, err := loop.Run(context.Background(), conv, model, nil)
	if err != nil {
		t.Fatal(err)
	}

	if res.WaitingForApproval() {
		t.Fatal("looking at the list asked for approval")
	}

	if len(*ran) != 1 || (*ran)[0] != `list_todos {"action":"list","text":"milk"}` {
		t.Fatalf("ran %v", *ran)
	}

	// The model is answered, by the call's own id.
	answered := false

	for _, m := range model.seen[len(model.seen)-1].Messages {
		if m.Role == llm.RoleTool && m.ToolCallID == "c1" && strings.Contains(m.Content, "list_todos did it") {
			answered = true
		}
	}

	if !answered {
		t.Error("the part's result did not go back to the model")
	}
}

// What a person is asked to agree to is the part, by its own name and with
// its own card: a standing permission for add_todo still means add_todo.
func TestAMergedCallThatChangesSomethingAsksAsItsPart(t *testing.T) {
	loop, db, ran := mergedLoop(t)
	conv, _ := db.NewConversation("t")

	res, err := loop.Run(context.Background(), conv, calling("todo", `{"action":"add","text":"milk"}`), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(*ran) != 0 {
		t.Fatalf("it ran without asking: %v", *ran)
	}

	if len(res.Pending) != 1 || res.Pending[0].Tool != "add_todo" {
		t.Fatalf("pending is %+v, want one card for add_todo", res.Pending)
	}

	waiting, err := db.PendingInvocations()
	if err != nil || len(waiting) != 1 {
		t.Fatalf("%d invocations recorded (%v), want 1", len(waiting), err)
	}

	if waiting[0].Tool != "add_todo" || waiting[0].Summary != "the card of add_todo" {
		t.Errorf("recorded as %s with the card %q", waiting[0].Tool, waiting[0].Summary)
	}
}

// The old names are aliases for one version: a skill somebody taught it
// that says "use list_todos" must not break on the upgrade.
func TestAnOldNameStillRuns(t *testing.T) {
	loop, db, ran := mergedLoop(t)
	conv, _ := db.NewConversation("t")

	if _, err := loop.Run(context.Background(), conv, calling("list_todos", `{}`), nil); err != nil {
		t.Fatal(err)
	}

	if len(*ran) != 1 || (*ran)[0] != "list_todos {}" {
		t.Fatalf("ran %v", *ran)
	}

	conv2, _ := db.NewConversation("t2")

	res, err := loop.Run(context.Background(), conv2, calling("add_todo", `{"text":"milk"}`), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(res.Pending) != 1 || res.Pending[0].Tool != "add_todo" {
		t.Errorf("the old name that changes something did not ask: %+v", res.Pending)
	}
}

// An action nobody has runs nothing and asks nothing: the model is told
// what the actions are.
func TestAMergedCallWithNoSuchActionIsAnsweredAndNotAskedAbout(t *testing.T) {
	loop, db, ran := mergedLoop(t)
	conv, _ := db.NewConversation("t")
	model := calling("todo", `{"action":"burn"}`)

	res, err := loop.Run(context.Background(), conv, model, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(*ran) != 0 || res.WaitingForApproval() {
		t.Fatalf("ran %v, pending %+v", *ran, res.Pending)
	}

	told := false

	for _, m := range model.seen[len(model.seen)-1].Messages {
		if m.Role == llm.RoleTool && strings.Contains(m.Content, "list, add") {
			told = true
		}
	}

	if !told {
		t.Error("the model was not told what the actions are")
	}
}

/*
 * Switched off is hidden and refused, both.
 *
 * Hidden is what stops the model reaching for it. Refused is what stops it
 * anyway: a model that saw a tool earlier in a conversation, or was told its
 * name by a page it read, will name it again.
 */
func TestWhatIsSwitchedOffIsHiddenAndRefused(t *testing.T) {
	loop, db, ran := mergedLoop(t)

	loop.Registry.Hide(true, "press_it")

	conv, _ := db.NewConversation("t")
	model := calling("press_it", `{"text":"the Delete button"}`)

	res, err := loop.Run(context.Background(), conv, model, nil)
	if err != nil {
		t.Fatal(err)
	}

	if got := offeredTo(model); got != "read_file,todo" {
		t.Errorf("offered %s, want read_file,todo", got)
	}

	if len(*ran) != 0 {
		t.Fatalf("a tool that is switched off ran: %v", *ran)
	}

	if res.WaitingForApproval() {
		t.Fatalf("a tool that is switched off put a card in front of its owner: %+v", res.Pending)
	}

	if waiting, _ := db.PendingInvocations(); len(waiting) != 0 {
		t.Errorf("%d invocations were recorded for it", len(waiting))
	}

	told := false

	for _, m := range model.seen[len(model.seen)-1].Messages {
		if m.Role == llm.RoleTool && strings.Contains(m.Content, "switched off") && strings.Contains(m.Content, "System page, under More tools") {
			told = true
		}
	}

	if !told {
		t.Error("the model was not told that it is switched off and where it is switched on")
	}

	// Switched on, it is what it always was: offered, and asked about.
	loop.Registry.Hide(false, "press_it")

	conv2, _ := db.NewConversation("t2")
	again := calling("press_it", `{"text":"Save"}`)

	res, err = loop.Run(context.Background(), conv2, again, nil)
	if err != nil {
		t.Fatal(err)
	}

	if got := offeredTo(again); got != "press_it,read_file,todo" {
		t.Errorf("offered %s after switching on", got)
	}

	if len(res.Pending) != 1 || res.Pending[0].Tool != "press_it" || len(*ran) != 0 {
		t.Errorf("after switching on: pending %+v, ran %v", res.Pending, *ran)
	}
}

// A part switched off under a merged tool is refused by its old name too,
// and its action runs nothing.
func TestAPartThatIsSwitchedOffIsNotReachedThroughTheMergedTool(t *testing.T) {
	loop, db, ran := mergedLoop(t)

	loop.Registry.Hide(true, "add_todo")

	for _, call := range [][2]string{{"todo", `{"action":"add","text":"x"}`}, {"add_todo", `{"text":"x"}`}} {
		conv, _ := db.NewConversation("t")

		res, err := loop.Run(context.Background(), conv, calling(call[0], call[1]), nil)
		if err != nil {
			t.Fatal(err)
		}

		if len(*ran) != 0 || res.WaitingForApproval() {
			t.Errorf("%s %s: ran %v, pending %+v", call[0], call[1], *ran, res.Pending)
		}
	}
}

/*
 * Lists written against the names tools run by still decide what is offered.
 */
func TestAnExpertsOwnListOffersTheMergedToolForItsPart(t *testing.T) {
	loop, db, ran := mergedLoop(t)

	cases := []struct {
		brief Brief
		want  string
	}{
		{Brief{WithTools: true, Only: []string{"list_todos"}}, "todo"},
		{Brief{WithTools: true, Only: []string{"read_file"}}, "read_file"},
		{Brief{WithTools: true, Only: []string{"todo", "press_it"}}, "press_it,todo"},
		{Brief{WithTools: true, Never: []string{"list_todos"}}, "press_it,read_file,todo"},
		{Brief{WithTools: true, Never: []string{"list_todos", "add_todo"}}, "press_it,read_file"},
	}

	for _, c := range cases {
		conv, _ := db.NewConversation("t")
		model := &scripted{}

		if _, err := loop.RunBrief(context.Background(), conv, model, nil, c.brief); err != nil {
			t.Fatal(err)
		}

		if got := offeredTo(model); got != c.want {
			t.Errorf("only %v never %v: offered %s, want %s", c.brief.Only, c.brief.Never, got, c.want)
		}
	}

	// And a part that is not the expert's is refused when called through
	// the merged tool, by the part's own name.
	conv, _ := db.NewConversation("t")

	res, err := loop.RunBrief(context.Background(), conv, calling("todo", `{"action":"add","text":"x"}`), nil,
		Brief{WithTools: true, Only: []string{"list_todos"}})
	if err != nil {
		t.Fatal(err)
	}

	if len(*ran) != 0 || res.WaitingForApproval() {
		t.Errorf("a part that is not this expert's ran or asked: %v %+v", *ran, res.Pending)
	}
}

// A list may name the merged tool itself: that is every part of it, for an
// expert's own list and for a never-list alike.
func TestAListThatNamesTheMergedToolMeansItsParts(t *testing.T) {
	loop, db, ran := mergedLoop(t)

	conv, _ := db.NewConversation("t")

	if _, err := loop.RunBrief(context.Background(), conv, calling("todo", `{"action":"list"}`), nil,
		Brief{WithTools: true, Only: []string{"todo"}}); err != nil {
		t.Fatal(err)
	}

	if len(*ran) != 1 || !strings.HasPrefix((*ran)[0], "list_todos ") {
		t.Fatalf("an expert given the merged tool could not use its part: %v", *ran)
	}

	*ran = nil

	conv2, _ := db.NewConversation("t2")
	model := calling("todo", `{"action":"list"}`)

	res, err := loop.RunBrief(context.Background(), conv2, model, nil, Brief{WithTools: true, Never: []string{"todo"}})
	if err != nil {
		t.Fatal(err)
	}

	if got := offeredTo(model); got != "press_it,read_file" {
		t.Errorf("never todo: offered %s", got)
	}

	if len(*ran) != 0 || res.WaitingForApproval() {
		t.Errorf("a part of a merged tool this job may never use ran or asked: %v %+v", *ran, res.Pending)
	}
}

func TestPrivacyHidesAMergedToolOnlyWhenEveryPartIsOffLimits(t *testing.T) {
	loop, db, _ := mergedLoop(t)

	forbidden := map[string]bool{"add_todo": true}
	loop.OffLimits = func(name string) bool { return forbidden[name] }

	conv, _ := db.NewConversation("t")
	model := &scripted{}

	if _, err := loop.Run(context.Background(), conv, model, nil); err != nil {
		t.Fatal(err)
	}

	if got := offeredTo(model); got != "press_it,read_file,todo" {
		t.Errorf("one part off limits: offered %s", got)
	}

	forbidden["list_todos"] = true

	conv2, _ := db.NewConversation("t2")
	model = &scripted{}

	if _, err := loop.Run(context.Background(), conv2, model, nil); err != nil {
		t.Fatal(err)
	}

	if got := offeredTo(model); got != "press_it,read_file" {
		t.Errorf("every part off limits: offered %s", got)
	}
}

func TestAMergedToolIsCuedByItsPartsWordsAndTheHousekeepingOnes(t *testing.T) {
	ran := &[]string{}

	loop, _ := newLoop(t,
		cued{part{name: "mail_a", ran: ran, cues: []string{"inbox"}}},
		cued{part{name: "mail_b", ran: ran, cues: []string{"letter"}}},
		part{name: "list_models", ran: ran},
		cued{part{name: "models_more", ran: ran, cues: []string{"weights"}}},
		part{name: "plain", ran: ran},
	)

	loop.Registry.Merge(tools.Merged{Name: "mail", Parts: []tools.Part{
		{Tool: "mail_a", Actions: []string{"a"}}, {Tool: "mail_b", Actions: []string{"b"}},
	}})

	// list_models has no cues of its own and is a housekeeping tool: asked
	// for by the words in relevance.go.
	loop.Registry.Merge(tools.Merged{Name: "models", Parts: []tools.Part{
		{Tool: "list_models", Actions: []string{"list"}}, {Tool: "models_more", Actions: []string{"more"}},
	}})

	loop.Registry.Merge(tools.Merged{Name: "mixed", Parts: []tools.Part{
		{Tool: "mail_a", Actions: []string{"a"}}, {Tool: "plain", Actions: []string{"p"}},
	}})

	if got := strings.Join(loop.cuesFor("mail"), ","); got != "inbox,letter" {
		t.Errorf("mail is cued by %q", got)
	}

	got := strings.Join(loop.cuesFor("models"), ",")
	if !strings.Contains(got, "weights") || !strings.Contains(got, "ollama") {
		t.Errorf("models is cued by %q, want the part's word and the housekeeping ones", got)
	}

	// One part that is always offered makes the merged tool always offered.
	if got := loop.cuesFor("mixed"); got != nil {
		t.Errorf("mixed is cued by %v, want nothing", got)
	}

	if got := strings.Join(loop.cuesFor("mail_a"), ","); got != "inbox" {
		t.Errorf("an ordinary tool's cues changed: %q", got)
	}
}

/*
 * The count: a name and a number.
 */

// skillLike is counted under one fixed word: its name is its owner's.
type skillLike struct{ part }

func (skillLike) IsSkill() bool   { return true }
func (skillLike) ASkill() bool    { return true }
func (skillLike) AddedAtRunTime() {}

// taughtLike is a skill its owner taught it: a skill, and not one of the
// many (skills.asTool.IsSkill is false for it).
type taughtLike struct{ part }

func (taughtLike) IsSkill() bool   { return false }
func (taughtLike) ASkill() bool    { return true }
func (taughtLike) AddedAtRunTime() {}

// integrationLike is a tool added at run time that is not a skill.
type integrationLike struct{ part }

func (integrationLike) AddedAtRunTime() {}

func TestCallsAreCountedByNameAndNothingElse(t *testing.T) {
	loop, db, ran := mergedLoop(t)

	if err := loop.Registry.Register(skillLike{part{name: "my_divorce_checklist", risk: tools.Safe, ran: ran}}); err != nil {
		t.Fatal(err)
	}

	if err := loop.Registry.Register(integrationLike{part{name: "mcp_clinic_book_appointment", risk: tools.Safe, ran: ran}}); err != nil {
		t.Fatal(err)
	}

	// A skill its owner taught it is a skill too, under the same word.
	if err := loop.Registry.Register(taughtLike{part{name: "how_i_pay_my_therapist", risk: tools.Safe, ran: ran}}); err != nil {
		t.Fatal(err)
	}

	const secret = "the-password-is-hunter2"

	for _, call := range [][2]string{
		{"todo", `{"action":"list","text":"` + secret + `"}`},
		{"todo", `{"action":"list"}`},
		{"todo", `{"action":"add","text":"` + secret + `"}`}, // asked about, not run: still called
		{"list_todos", `{}`},                                 // the old name, called directly
		{"read_file", `{"text":"` + secret + `"}`},
		{"my_divorce_checklist", `{}`},
		{"how_i_pay_my_therapist", `{}`},
		{"mcp_clinic_book_appointment", `{}`},
		{"no_such_tool", `{"text":"` + secret + `"}`},
		{"todo", `{"action":"burn"}`},
	} {
		conv, _ := db.NewConversation(secret)

		if _, err := loop.Run(context.Background(), conv, calling(call[0], call[1]), nil); err != nil {
			t.Fatal(err)
		}
	}

	used, err := db.ToolUse()
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]int{}

	for _, u := range used {
		got[u.Name+"<"+u.Through] = u.Times

		for _, word := range []string{secret, "divorce", "clinic", "therapist", "no_such_tool"} {
			if strings.Contains(u.Name+u.Through+u.First+u.Last, word) {
				t.Errorf("the count holds %q: %+v", word, u)
			}
		}

		if len(u.First) != len("2026-12-05") || u.First != u.Last {
			t.Errorf("a line holds more than a day: %+v", u)
		}
	}

	want := map[string]int{
		"list_todos<todo":              2,
		"add_todo<todo":                1,
		"list_todos<":                  1,
		"read_file<":                   1,
		store.CountedSkill + "<":       2,
		store.CountedIntegration + "<": 1,
		"todo<":                        1, // the call with no such action, under the merged name
	}

	if len(got) != len(want) {
		t.Errorf("counted %v, want %v", got, want)
	}

	for key, n := range want {
		if got[key] != n {
			t.Errorf("%s counted %d times, want %d (all: %v)", key, got[key], n, got)
		}
	}
}

/*
 * Where a merged tool shares the name of one of its parts, a list that
 * names it means that part, as it did before the merge.
 *
 * The mail expert was given "translate" in 1.4.1: the tool that reads a
 * text and answers. translate_document, which writes a file, was not its
 * tool. Sharing a name must not hand it over.
 */
func TestASharedNameInAListMeansThePartItAlwaysMeant(t *testing.T) {
	ran := &[]string{}

	loop, db := newLoop(t,
		part{name: "translate", risk: tools.Safe, ran: ran},
		// Safe here, so that the list is the only thing in its way: with a
		// tool that asks, "it did not run" would be true for another reason.
		part{name: "translate_document", risk: tools.Safe, ran: ran},
		part{name: "read_file", risk: tools.Safe, ran: ran},
	)

	loop.Registry.Merge(tools.Merged{Name: "translate", Lead: "Translate.", Parts: []tools.Part{
		{Tool: "translate", Actions: []string{"text"}, Default: true, Says: "a text"},
		{Tool: "translate_document", Actions: []string{"file"}, Says: "a file"},
	}})

	only := Brief{WithTools: true, Only: []string{"translate", "read_file"}}

	conv, _ := db.NewConversation("t")
	model := calling("translate", `{"action":"file","text":"report.docx"}`)

	if _, err := loop.RunBrief(context.Background(), conv, model, nil, only); err != nil {
		t.Fatal(err)
	}

	if got := offeredTo(model); got != "read_file,translate" {
		t.Errorf("offered %s", got)
	}

	if len(*ran) != 0 {
		t.Fatalf("an expert given translate wrote a file through the shared name: %v", *ran)
	}

	// Its own part still runs.
	conv2, _ := db.NewConversation("t2")

	if _, err := loop.RunBrief(context.Background(), conv2, calling("translate", `{"action":"text","text":"hello"}`), nil, only); err != nil {
		t.Fatal(err)
	}

	if len(*ran) != 1 || !strings.HasPrefix((*ran)[0], "translate ") {
		t.Fatalf("the expert's own part did not run: %v", *ran)
	}

	// A never-list that names the shared name forbids that part and no
	// more: the other part is still offered and still runs.
	*ran = nil

	conv3, _ := db.NewConversation("t3")
	never := Brief{WithTools: true, Never: []string{"translate"}}
	model = calling("translate", `{"action":"file","text":"report.docx"}`)

	if _, err := loop.RunBrief(context.Background(), conv3, model, nil, never); err != nil {
		t.Fatal(err)
	}

	if got := offeredTo(model); got != "read_file,translate" {
		t.Errorf("never translate: offered %s, and the file part is not forbidden", got)
	}

	if len(*ran) != 1 || !strings.HasPrefix((*ran)[0], "translate_document ") {
		t.Errorf("the part that is not on the never-list did not run: %v", *ran)
	}
}
