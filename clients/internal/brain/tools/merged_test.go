package tools

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

// said is a stand-in tool that answers with its own name and what it got.
type said struct {
	name   string
	risk   Risk
	params string
	cues   []string
}

func (s said) Name() string        { return s.name }
func (s said) Description() string { return "stand-in " + s.name }
func (s said) Risk() Risk          { return s.risk }
func (s said) Cues() []string      { return s.cues }

func (s said) Parameters() json.RawMessage {
	if s.params == "" {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}

	return json.RawMessage(s.params)
}

func (s said) Summarize(args json.RawMessage) string { return s.SummarizeIn(args, "en") }

func (s said) SummarizeIn(args json.RawMessage, lang string) string {
	return Say(lang, "card of ", "карта на ") + s.name
}

func (s said) Execute(_ context.Context, args json.RawMessage) (string, error) {
	return s.name + " got " + string(args), nil
}

func standIns() *Registry {
	r := NewRegistry(
		said{name: "look", risk: Safe, params: `{"type":"object","properties":{"days":{"type":"integer"}}}`},
		said{name: "book", risk: Mutating, params: `{"type":"object","properties":{"title":{"type":"string"},"days":{"type":"integer"}},"required":["title"]}`},
		said{name: "other", risk: Safe},
		said{name: "risky", risk: Mutating},
	)

	r.Merge(Merged{Name: "diary", Lead: "The diary.", Parts: []Part{
		{Tool: "look", Actions: []string{"read"}, Default: true, Says: "look in it"},
		{Tool: "book", Actions: []string{"add"}, With: []string{"title"}, Says: "put something in"},
		{Tool: "online", Actions: []string{"online"}, Says: "the calendar elsewhere"},
	}})

	return r
}

func namesOf(list []Tool) string {
	var out []string

	for _, t := range list {
		out = append(out, t.Name())
	}

	return strings.Join(out, ",")
}

func TestAMergedToolIsOfferedInPlaceOfItsParts(t *testing.T) {
	r := standIns()

	if got := namesOf(r.All()); got != "diary,other,risky" {
		t.Errorf("offered %s, want diary,other,risky", got)
	}

	// What can run is the parts, never the front.
	if got := namesOf(r.Callable()); got != "book,look,other,risky" {
		t.Errorf("callable %s, want book,look,other,risky", got)
	}

	front, ok := r.Get("diary")
	if !ok || !IsMerged(front) {
		t.Fatal("the merged tool is not found by its name")
	}

	if !strings.Contains(front.Description(), "read (the default): look in it") ||
		!strings.Contains(front.Description(), "add: put something in") {
		t.Errorf("the description does not say the actions: %q", front.Description())
	}

	// A part that is not registered is not promised.
	if strings.Contains(front.Description(), "online") || strings.Contains(string(front.Parameters()), "online") {
		t.Errorf("a part that is not there is offered: %q %s", front.Description(), front.Parameters())
	}

	var schema struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
		Required []string `json:"required"`
	}

	if err := json.Unmarshal(front.Parameters(), &schema); err != nil {
		t.Fatalf("the schema is not JSON: %v\n%s", err, front.Parameters())
	}

	if strings.Join(schema.Properties[ActionKey].Enum, ",") != "read,add" {
		t.Errorf("actions offered are %v", schema.Properties[ActionKey].Enum)
	}

	for _, want := range []string{"days", "title"} {
		if _, ok := schema.Properties[want]; !ok {
			t.Errorf("the merged schema lost %q", want)
		}
	}

	if len(schema.Required) != 0 {
		t.Errorf("a merged tool with a default part requires %v", schema.Required)
	}

	// The most any part can do, for anything that asks the front itself.
	if front.Risk() != Mutating {
		t.Error("a merged tool with a part that changes something says it is safe")
	}
}

func TestACallIsResolvedToThePartItsActionNames(t *testing.T) {
	r := standIns()

	cases := []struct {
		name, args, want string
	}{
		{"diary", `{"action":"read"}`, "look"},
		{"diary", `{"action":"add","title":"dentist"}`, "book"},
		{"diary", `{"action":" ADD "}`, "book"},
		{"diary", `{}`, "look"},                  // no action: the default
		{"diary", ``, "look"},                    // no arguments at all
		{"diary", `{"title":"dentist"}`, "book"}, // no action, a telling argument
		{"diary", `{"title":""}`, "look"},        // an empty one tells nothing
		{"diary", `{"days":3}`, "look"},
		{"look", `{"action":"add"}`, "look"}, // the old name is itself, whatever it is handed
		{"book", `{}`, "book"},
		{"other", `{}`, "other"},
	}

	for _, c := range cases {
		got, ok := r.For(c.name, json.RawMessage(c.args))
		if !ok || got.Name() != c.want {
			t.Errorf("%s %s resolved to %v (%v), want %s", c.name, c.args, got, ok, c.want)
		}
	}

	// An action nobody has is the merged tool itself, which says what the
	// actions are and runs nothing.
	for _, args := range []string{`{"action":"delete"}`, `{"action":"online"}`} {
		got, ok := r.For("diary", json.RawMessage(args))
		if !ok || !IsMerged(got) {
			t.Fatalf("%s resolved to %v", args, got)
		}

		_, err := got.Execute(context.Background(), json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), "read, add") {
			t.Errorf("%s: got %v, want the actions named", args, err)
		}
	}

	if _, ok := r.For("nothing_like_it", nil); ok {
		t.Error("a name nobody has was resolved")
	}

	// The part gets the arguments as they came, and its own card is shown.
	part, _ := r.For("diary", json.RawMessage(`{"action":"add","title":"dentist"}`))

	out, err := part.Execute(context.Background(), json.RawMessage(`{"action":"add","title":"dentist"}`))
	if err != nil || out != `book got {"action":"add","title":"dentist"}` {
		t.Errorf("the part was handed %q (%v)", out, err)
	}

	front, _ := r.Get("diary")

	if got := SummaryIn(front, json.RawMessage(`{"action":"add"}`), "bg"); got != "карта на book" {
		t.Errorf("the card is %q, want the part's own in Bulgarian", got)
	}
}

func TestAMergedToolAppearsWithItsFirstPartAndGoesWithItsLast(t *testing.T) {
	r := NewRegistry(said{name: "other"})

	r.Merge(Merged{Name: "send", Lead: "Send.", Parts: []Part{
		{Tool: "send_one", Actions: []string{"one"}, Default: true, Says: "one"},
		{Tool: "send_two", Actions: []string{"two"}, Says: "two"},
	}})

	if got := namesOf(r.All()); got != "other" {
		t.Fatalf("offered %s with no part registered", got)
	}

	if _, ok := r.Get("send"); ok {
		t.Error("a merged tool with no parts is found")
	}

	before := r.Version()

	if err := r.Register(said{name: "send_two", risk: Mutating}); err != nil {
		t.Fatal(err)
	}

	if r.Version() == before {
		t.Error("registering a part did not change the version, so the cached list is stale")
	}

	if got := namesOf(r.All()); got != "other,send" {
		t.Fatalf("offered %s, want other,send", got)
	}

	// The default part is not there, so a call with no action runs nothing.
	if got, ok := r.For("send", nil); !ok || !IsMerged(got) {
		t.Errorf("resolved to %v", got)
	}

	if got, ok := r.For("send", json.RawMessage(`{"action":"two"}`)); !ok || got.Name() != "send_two" {
		t.Errorf("resolved to %v", got)
	}

	r.Unregister("send_two")

	if got := namesOf(r.All()); got != "other" {
		t.Errorf("offered %s after its last part went", got)
	}
}

func TestAMergedToolMayCarryTheNameOfOneOfItsParts(t *testing.T) {
	r := NewRegistry(
		said{name: "todo", params: `{"type":"object","properties":{"action":{"type":"string","enum":["add","done"]},"text":{"type":"string"}}}`},
		said{name: "list_todos"},
	)

	r.Merge(Merged{Name: "todo", Lead: "Lists.", Parts: []Part{
		{Tool: "todo", Actions: []string{"add", "done"}, Says: "change"},
		{Tool: "list_todos", Actions: []string{"list"}, Default: true, Says: "show"},
	}})

	if got := namesOf(r.All()); got != "todo" {
		t.Fatalf("offered %s, want todo once", got)
	}

	offered := r.All()[0]
	if !IsMerged(offered) {
		t.Fatal("the part is offered, not the merged tool")
	}

	if got, _ := r.For("todo", json.RawMessage(`{"action":"add","text":"milk"}`)); got == nil || got.Name() != "todo" || IsMerged(got) {
		t.Errorf("add resolved to %v", got)
	}

	if got, _ := r.For("todo", json.RawMessage(`{"action":"list"}`)); got == nil || got.Name() != "list_todos" {
		t.Errorf("list resolved to %v", got)
	}

	if got, _ := r.For("todo", nil); got == nil || got.Name() != "list_todos" {
		t.Errorf("no action resolved to %v", got)
	}

	// Looked up by name it is the part that runs: the loop asks that one
	// for its risk and its card after resolving.
	if got, _ := r.Get("todo"); got == nil || IsMerged(got) {
		t.Error("the name gives the front where the part runs")
	}

	// The part's own action values are offered, once.
	if got := string(offered.Parameters()); strings.Count(got, `"action"`) != 1 || !strings.Contains(got, `"enum":["add","done","list"]`) {
		t.Errorf("the schema is %s", got)
	}
}

func TestWhatIsSwitchedOffIsNeitherOfferedNorResolved(t *testing.T) {
	r := standIns()

	r.Hide(true, "risky", "book")

	if got := namesOf(r.All()); got != "diary,other" {
		t.Errorf("offered %s, want diary,other", got)
	}

	if got := namesOf(r.Callable()); got != "look,other" {
		t.Errorf("callable %s, want look,other", got)
	}

	if !r.Hidden("risky") || r.Hidden("other") || r.Hidden("diary") {
		t.Error("hidden is wrong")
	}

	if _, ok := r.For("risky", nil); ok {
		t.Error("a tool that is switched off was resolved")
	}

	// The part that is off is gone from the merged tool, in words and in
	// the schema, and its action runs nothing.
	front, _ := r.Get("diary")

	if strings.Contains(front.Description(), "put something in") || strings.Contains(string(front.Parameters()), "title") {
		t.Errorf("the part that is off is still offered: %q", front.Description())
	}

	if got, _ := r.For("diary", json.RawMessage(`{"action":"add"}`)); got == nil || !IsMerged(got) {
		t.Errorf("the action of a part that is off resolved to %v", got)
	}

	if front.Risk() != Safe {
		t.Error("the merged tool still says it changes something")
	}

	// Still registered: switching on needs no restart.
	if _, ok := r.Get("risky"); !ok {
		t.Error("a tool that is switched off is no longer registered")
	}

	r.Hide(true, "look")

	if !r.Hidden("diary") {
		t.Error("a merged tool with every part off is not off")
	}

	if got := namesOf(r.All()); got != "other" {
		t.Errorf("offered %s", got)
	}

	before := r.Version()

	r.Hide(false, "risky", "book", "look")

	if r.Version() == before {
		t.Error("switching on did not change the version")
	}

	if got := namesOf(r.All()); got != "diary,other,risky" {
		t.Errorf("offered %s after switching back on", got)
	}
}

func TestAMergedToolIsCuedByItsPartsTogether(t *testing.T) {
	r := NewRegistry(
		said{name: "a", cues: []string{"mail", "inbox"}},
		said{name: "b", cues: []string{"mail", "letter"}},
		said{name: "c"},
	)

	r.Merge(Merged{Name: "ab", Parts: []Part{{Tool: "a", Actions: []string{"a"}}, {Tool: "b", Actions: []string{"b"}}}})
	r.Merge(Merged{Name: "ac", Parts: []Part{{Tool: "a", Actions: []string{"a"}}, {Tool: "c", Actions: []string{"c"}}}})

	ab, _ := r.Get("ab")
	if got := strings.Join(ab.(Cued).Cues(), ","); got != "mail,inbox,letter" {
		t.Errorf("cues are %s", got)
	}

	// One part that is always offered makes the whole always offered.
	ac, _ := r.Get("ac")
	if got := ac.(Cued).Cues(); got != nil {
		t.Errorf("cues are %v, want none", got)
	}

	if got := strings.Join(ab.(Named).OwnNames(), ","); got != "a,b" {
		t.Errorf("own names are %s", got)
	}
}

/*
 * The real list: what 1.5.0 merges, held to what makes a merge safe.
 */
func TestTheMergesAreWellFormed(t *testing.T) {
	seenPart := map[string]string{}
	names := map[string]bool{}

	for _, m := range Merges() {
		if names[m.Name] {
			t.Errorf("%s is merged twice", m.Name)
		}

		names[m.Name] = true

		if m.Lead == "" || strings.ContainsAny(m.Lead, "—–") {
			t.Errorf("%s: the lead is empty or has a dash in it", m.Name)
		}

		defaults := 0
		actions := map[string]string{}

		for _, p := range m.Parts {
			if other, taken := seenPart[p.Tool]; taken {
				t.Errorf("%s is a part of %s and of %s", p.Tool, other, m.Name)
			}

			seenPart[p.Tool] = m.Name

			if p.Default {
				defaults++
			}

			if len(p.Actions) == 0 || p.Says == "" || strings.ContainsAny(p.Says, "—–") {
				t.Errorf("%s/%s: no action, nothing said, or a dash", m.Name, p.Tool)
			}

			for _, a := range p.Actions {
				if a != strings.ToLower(strings.TrimSpace(a)) || a == "" {
					t.Errorf("%s: action %q is not plain lower case", m.Name, a)
				}

				if other, taken := actions[a]; taken {
					t.Errorf("%s: action %q means %s and %s", m.Name, a, other, p.Tool)
				}

				actions[a] = p.Tool
			}

			// A group that is off and a merged tool do not overlap: a
			// part switched off by a group would vanish from under a name
			// its owner never switched.
			if ExtraOf(p.Tool) != "" {
				t.Errorf("%s is merged into %s and is in the group %s", p.Tool, m.Name, ExtraOf(p.Tool))
			}
		}

		if defaults > 1 {
			t.Errorf("%s has %d default parts", m.Name, defaults)
		}

		if ExtraOf(m.Name) != "" {
			t.Errorf("%s is a merged name and in a group", m.Name)
		}
	}

	// A merged name is a new name or the name of one of its own parts,
	// never the name of something else that runs.
	for _, m := range Merges() {
		if owner, isPart := seenPart[m.Name]; isPart && owner != m.Name {
			t.Errorf("%s is a merged tool and a part of %s", m.Name, owner)
		}
	}

	old := OldNames()
	if !sort.StringsAreSorted(old) {
		t.Error("the old names are not sorted")
	}

	// 1.5.0: 43 names became 18. 2.0.0: nine more became three
	// (background, pdf_form, integrations), so 52 are 21. Every part whose
	// name is not its merged tool's stays callable as an old name: 46.
	// stop_leftover, which had nothing in its place, went in 2.0.0.
	if len(seenPart) != 52 || len(Merges()) != 21 || len(old) != 46 {
		t.Errorf("%d parts in %d merged tools, %d old names kept as aliases; want 52, 21, 46",
			len(seenPart), len(Merges()), len(old))
	}
}

func TestEveryGroupIsWellFormed(t *testing.T) {
	seen := map[string]string{}
	total := 0

	for _, e := range Extras() {
		if e.ID != strings.ToLower(e.ID) || strings.ContainsAny(e.ID, " ,") || e.ID == "" {
			t.Errorf("group id %q", e.ID)
		}

		if !IsExtra(e.ID) {
			t.Errorf("%s is not found by its id", e.ID)
		}

		for _, name := range e.Tools {
			if other, taken := seen[name]; taken {
				t.Errorf("%s is in %s and %s", name, other, e.ID)
			}

			seen[name] = e.ID
			total++

			if ExtraOf(name) != e.ID {
				t.Errorf("%s is not found in %s", name, e.ID)
			}
		}
	}

	if total != 37 {
		t.Errorf("%d tools are in groups, want 37", total)
	}

	if IsExtra("") || IsExtra("everything") || ExtraOf("read_file") != "" {
		t.Error("something that is not a group is one")
	}

	// The most dangerous ones are each in a group, whatever else changes.
	for name, group := range map[string]string{
		"click": "computer", "type_text": "computer", "open_app": "computer",
		"drive_browser": "browser", "run_as_admin": "admin",
	} {
		if ExtraOf(name) != group {
			t.Errorf("%s is in %q, want %s", name, ExtraOf(name), group)
		}
	}
}

func TestApplyingTheGroupsShowsOnlyWhatIsOn(t *testing.T) {
	var all []Tool

	for _, e := range Extras() {
		for _, name := range e.Tools {
			all = append(all, said{name: name})
		}
	}

	all = append(all, said{name: "read_file"})

	r := NewRegistry(all...)

	// A registry nobody applied anything to offers everything: only a
	// brain decides what is off.
	if len(r.All()) != len(all) {
		t.Fatalf("%d offered before anything was applied, want %d", len(r.All()), len(all))
	}

	r.ApplyExtras(nil)

	if got := namesOf(r.All()); got != "read_file" {
		t.Errorf("with nothing on, offered %s", got)
	}

	r.ApplyExtras([]string{"pictures", "no-such-group"})

	if got := namesOf(r.All()); got != "make_a_picture,make_a_video,read_file" {
		t.Errorf("with pictures on, offered %s", got)
	}

	r.ApplyExtras([]string{"admin"})

	if got := namesOf(r.All()); got != "read_file,run_as_admin" {
		t.Errorf("with admin on and pictures off again, offered %s", got)
	}
}

// A merged tool is for what its parts are for (so "what can you do" files
// it where they were), and an expert hired for a capability is still given
// the parts by the names they run by: every list in the program is written
// in those names. The turn is then offered the merged tool for them.
func TestAMergedToolServesWhatItsPartsServe(t *testing.T) {
	r := NewRegistry(said{name: "what_is_on"}, said{name: "what_is_next"}, said{name: "read_file"}, said{name: "todo"}, said{name: "list_todos"})

	r.Arrange()

	for _, part := range []string{"what_is_on", "what_is_next"} {
		if len(ServedBy(part)) == 0 {
			t.Skipf("%s serves nothing in the table, so there is nothing to carry over", part)
		}
	}

	want := map[string]bool{}

	for _, part := range []string{"what_is_on", "what_is_next"} {
		for _, c := range ServedBy(part) {
			want[c] = true
		}
	}

	got := r.Serving("calendar_read")
	if len(got) != len(want) {
		t.Errorf("calendar_read serves %v, want the parts' %v", got, want)
	}

	for c := range want {
		found := r.ForCapabilities([]string{c})

		if !Listed(found, "what_is_on") && !Listed(found, "what_is_next") {
			t.Errorf("an expert for %s is given %v, without the part that serves it", c, found)
		}

		if Listed(found, "calendar_read") {
			t.Errorf("an expert for %s is given a merged name, which no other list would match: %v", c, found)
		}
	}

	// Where the merged tool shares a part's name, it serves both parts.
	both := map[string]bool{}

	for _, part := range []string{"todo", "list_todos"} {
		for _, c := range ServedBy(part) {
			both[c] = true
		}
	}

	if got := r.Serving("todo"); len(got) != len(both) {
		t.Errorf("todo serves %v, want %v", got, both)
	}

	if shown, ok := r.Shown("todo"); !ok || !IsMerged(shown) {
		t.Error("Shown gives the part where the model is shown the merged tool")
	}

	if shown, ok := r.Shown("read_file"); !ok || IsMerged(shown) || shown.Name() != "read_file" {
		t.Error("Shown changes an ordinary tool")
	}
}

/*
 * The merged tool itself never carries anything out.
 *
 * A call is resolved once, with For, and what For gave is what is judged
 * and run. If the merged tool picked again when executed, a part registered
 * between the two looks (an online calendar set up while a turn waited)
 * would run without the question its own name asks.
 */
func TestTheMergedToolItselfRunsNothing(t *testing.T) {
	ran := 0

	r := NewRegistry(said{name: "look", risk: Safe})

	r.Merge(Merged{Name: "diary", Lead: "The diary.", Parts: []Part{
		{Tool: "look", Actions: []string{"read"}, Says: "look"},
		{Tool: "write_online", Actions: []string{"online"}, Says: "write elsewhere"},
	}})

	// The part is not there when the call is resolved: it is the merged
	// tool that comes back, and it says it is safe (only "look" is here).
	resolved, ok := r.For("diary", json.RawMessage(`{"action":"online"}`))
	if !ok || !IsMerged(resolved) || resolved.Risk() != Safe {
		t.Fatalf("resolved to %v", resolved)
	}

	// The part appears afterwards, and it changes something.
	if err := r.Register(counting{said{name: "write_online", risk: Mutating}, &ran}); err != nil {
		t.Fatal(err)
	}

	out, err := resolved.Execute(context.Background(), json.RawMessage(`{"action":"online"}`))
	if ran != 0 {
		t.Fatalf("the merged tool ran a part that was never asked about (%q, %v)", out, err)
	}

	if err == nil || !strings.Contains(err.Error(), "needs an action") {
		t.Errorf("got %q, %v", out, err)
	}

	// And a merged tool looked up fresh runs nothing either, whatever the
	// action: only what For resolves to runs.
	fresh, _ := r.Get("diary")

	for _, args := range []string{`{"action":"online"}`, `{"action":"read"}`, `{}`} {
		if _, err := fresh.Execute(context.Background(), json.RawMessage(args)); err == nil {
			t.Errorf("%s: the merged tool carried something out", args)
		}
	}

	if ran != 0 {
		t.Errorf("a part ran %d times through the merged tool", ran)
	}
}

type counting struct {
	said
	ran *int
}

func (c counting) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	*c.ran++

	return c.said.Execute(ctx, args)
}

// addedLater is a stand-in for a skill or an integration's tool.
type addedLater struct{ said }

func (addedLater) AddedAtRunTime() {}

// A skill its owner taught it under a name that is now a merged tool's is
// refused, as it is for any built-in name: registered, it would never be
// offered and never be reached.
func TestSomethingAddedAtRunTimeCannotTakeAMergedName(t *testing.T) {
	r := NewRegistry(said{name: "remind_me"}, said{name: "todo"}, said{name: "list_todos"})

	r.Arrange()

	for _, name := range []string{"remind", "install", "calendar_read", "teach", "todo"} {
		if err := r.Register(addedLater{said{name: name}}); err == nil {
			t.Errorf("a skill called %s was registered over the merged tool", name)
		}
	}

	// Its own names stay its own, and are replaced as before.
	if err := r.Register(addedLater{said{name: "invoicing"}}); err != nil {
		t.Fatal(err)
	}

	if err := r.Register(addedLater{said{name: "invoicing"}}); err != nil {
		t.Errorf("a skill could not be taught again: %v", err)
	}

	if !r.RunsByItself("todo") || r.RunsByItself("remind") || !r.RunsByItself("remind_me") {
		t.Error("RunsByItself is wrong about a name")
	}
}

// A removed name is nowhere a tool is listed: not a part, not an old name
// that still runs, not in a group, and not the name of a merged tool. The
// pages say "removed" of exactly these, so the list must stay true.
func TestARemovedNameIsNowhereAToolIsListed(t *testing.T) {
	for _, gone := range Removed() {
		if !IsRemoved(gone) {
			t.Errorf("%s is listed as removed and not found as one", gone)
		}

		if ExtraOf(gone) != "" {
			t.Errorf("%s is removed and in the group %s", gone, ExtraOf(gone))
		}

		for _, old := range OldNames() {
			if old == gone {
				t.Errorf("%s is removed and an old name that still runs", gone)
			}
		}

		for _, m := range Merges() {
			if m.Name == gone {
				t.Errorf("%s is removed and a merged tool", gone)
			}

			for _, p := range m.Parts {
				if p.Tool == gone {
					t.Errorf("%s is removed and a part of %s", gone, m.Name)
				}
			}
		}

		if _, has := plainWords[gone]; has {
			t.Errorf("%s is removed and still has a sentence in plain.go", gone)
		}
	}

	if IsRemoved("read_file") || IsRemoved("") {
		t.Error("something that was not removed is said to be")
	}
}
