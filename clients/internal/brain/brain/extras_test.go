package brain

import (
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/tools"
)

func offeredBy(b *Brain) []string {
	var out []string

	for _, t := range b.Agent.Registry.All() {
		if _, runtime := t.(tools.Replaceable); !runtime {
			out = append(out, t.Name())
		}
	}

	return out
}

/*
 * The number the pages, the README and the site say: 56 tools by default
 * (62 in 1.5.0 and 1.6.0, before background, pdf_form and integrations
 * each became one) where 1.4.1 offered 121, and every one of the 121
 * still there to switch on or to call by its old name, but for
 * stop_leftover, which 2.0.0 removed as announced.
 */
func TestANewBrainOffers56ToolsAndKeepsEveryOlderOne(t *testing.T) {
	b := testBrain(t)

	if got := len(offeredBy(b)); got != 56 {
		t.Errorf("a new brain offers %d tools, want 56: %v", got, offeredBy(b))
	}

	if len(b.Cfg.Extras) != 0 {
		t.Errorf("a new brain starts with groups on: %v", b.Cfg.Extras)
	}

	for _, e := range tools.Extras() {
		if err := b.SetExtra(e.ID, true); err != nil {
			t.Fatal(err)
		}
	}

	// 56 and the 37 in groups.
	if got := len(offeredBy(b)); got != 93 {
		t.Errorf("with every group on it offers %d tools, want 93", got)
	}

	// What can run is what 1.4.1 registered, 121 names, less the one that
	// 2.0.0 removed (tools.Removed).
	callable := map[string]bool{}

	for _, t := range b.Agent.Registry.Callable() {
		if _, runtime := t.(tools.Replaceable); !runtime {
			callable[t.Name()] = true
		}
	}

	if len(callable) != 121-len(tools.Removed()) || len(tools.Removed()) != 1 {
		t.Errorf("%d tools can run with every group on; 1.4.1 had 121 and %d were removed since", len(callable), len(tools.Removed()))
	}

	for _, gone := range tools.Removed() {
		if callable[gone] {
			t.Errorf("%s was removed and can still run", gone)
		}
	}

	// Five more appear only with a mail account or a calendar elsewhere,
	// as they always did: see the test below.
	later := map[string]bool{"read_calendar": true, "write_calendar": true, "read_email": true, "send_email": true, "send_draft": true}

	for _, old := range tools.OldNames() {
		if !callable[old] && !later[old] {
			t.Errorf("%s can no longer run", old)
		}
	}
}

/*
 * With a mail account and an online calendar 1.4.1 offered five more tools
 * (126). Since 1.5.0 it is one more name, send_mail: reading the server's
 * mail and the online calendar are actions of tools already there.
 */
func TestAMailAccountAndACalendarAddOneNameNotFive(t *testing.T) {
	root := t.TempDir()

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	cfg := config.Default()
	cfg.MailHost, cfg.MailUser, cfg.MailPassword = "mail.example.com", "somebody", "not-a-real-password"
	cfg.CalendarURL = "https" + "://calendar.example.com/dav/"

	b := New(db, cfg, root, filepath.Join(root, "brain.sqlite"), slog.New(slog.NewTextHandler(io.Discard, nil)))

	offered := offeredBy(b)
	if len(offered) != 57 || !b.Agent.Registry.IsOffered("send_mail") {
		t.Fatalf("with mail and a calendar it offers %d tools, want 57 with send_mail: %v", len(offered), offered)
	}

	for call, want := range map[string]string{
		`calendar_read {"action":"online"}`:                           "read_calendar",
		`calendar_write {"action":"online","title":"x","starts":"y"}`: "write_calendar",
		`read_mail {"action":"inbox"}`:                                "read_email",
		`send_mail {"action":"new","to":"a@example.com"}`:             "send_email",
		`send_mail {"to":"a@example.com","subject":"s","body":"b"}`:   "send_email",
		`send_mail {"id":3}`:                                          "send_draft",
		`send_mail {}`:                                                "send_draft",
		`read_calendar {}`:                                            "read_calendar",
		`send_email {}`:                                               "send_email",
	} {
		name, args, _ := strings.Cut(call, " ")

		got, ok := b.Agent.Registry.For(name, json.RawMessage(args))
		if !ok || got.Name() != want {
			t.Errorf("%s reaches %v, want %s", call, got, want)
		}
	}

	// Sending still asks, whichever way it was called.
	for _, name := range []string{"send_email", "send_draft", "write_calendar"} {
		if tool, _ := b.Agent.Registry.Get(name); tool == nil || tool.Risk() != tools.Mutating {
			t.Errorf("%s does not ask first", name)
		}
	}
}

// A merged tool resolves to a part that is really registered in a brain,
// for every action it offers: a typing slip in tools.Merges would otherwise
// offer an action that does nothing.
func TestEveryActionOfEveryMergedToolReachesARegisteredPart(t *testing.T) {
	b := testBrain(t)

	// The parts that appear only with an account or an address elsewhere.
	later := map[string]bool{"read_calendar": true, "write_calendar": true, "read_email": true, "send_email": true, "send_draft": true}

	for _, m := range tools.Merges() {
		for _, p := range m.Parts {
			if later[p.Tool] {
				continue
			}

			for _, action := range p.Actions {
				args, _ := json.Marshal(map[string]string{tools.ActionKey: action})

				got, ok := b.Agent.Registry.For(m.Name, args)
				if !ok || got.Name() != p.Tool || tools.IsMerged(got) {
					t.Errorf("%s with action %q reaches %v, want %s", m.Name, action, got, p.Tool)
				}
			}
		}
	}

	// send_mail has no part without a mail account, so it is not offered.
	if b.Agent.Registry.IsOffered("send_mail") {
		t.Error("send_mail is offered with no mail account")
	}
}

/*
 * Parts of one merged tool must agree about an argument they share: the
 * model is shown one schema, so "id" cannot be a number for one action and
 * a word for another.
 */
func TestMergedPartsAgreeOnTheirArguments(t *testing.T) {
	b := testBrain(t)

	for _, m := range tools.Merges() {
		types := map[string]string{}
		from := map[string]string{}

		for _, p := range m.Parts {
			part, ok := b.Agent.Registry.Get(p.Tool)
			if !ok || tools.IsMerged(part) {
				continue
			}

			var schema struct {
				Properties map[string]struct {
					Type string `json:"type"`
				} `json:"properties"`
			}

			if err := json.Unmarshal(part.Parameters(), &schema); err != nil {
				t.Fatalf("%s: %v", p.Tool, err)
			}

			for name, prop := range schema.Properties {
				if name == tools.ActionKey {
					continue
				}

				if seen, ok := types[name]; ok && seen != prop.Type {
					t.Errorf("%s: %q is %s for %s and %s for %s", m.Name, name, seen, from[name], prop.Type, p.Tool)
				}

				types[name], from[name] = prop.Type, p.Tool
			}

			// What tells a part by an argument must be an argument of it.
			for _, with := range p.With {
				if _, has := schema.Properties[with]; !has {
					t.Errorf("%s: %s is told by %q, which it does not take", m.Name, p.Tool, with)
				}
			}
		}

		front, ok := b.Agent.Registry.Get(m.Name)
		if !ok {
			continue
		}

		offered, ok := b.Agent.Registry.For(m.Name, json.RawMessage(`{"action":"no such action"}`))
		if !ok || !tools.IsMerged(offered) {
			t.Errorf("%s: an action nobody has reaches %v", m.Name, offered)

			continue
		}

		_ = front

		var whole map[string]any

		if err := json.Unmarshal(offered.Parameters(), &whole); err != nil {
			t.Errorf("%s: the merged schema is not JSON: %v", m.Name, err)
		}

		// Short enough to be worth the merge: one description, not the sum.
		if n := len(offered.Description()); n > 900 {
			t.Errorf("%s: the description is %d characters", m.Name, n)
		}
	}
}

/*
 * Nothing the model reads names a tool it is not shown.
 *
 * "For a whole file use translate_document instead" in a description is an
 * invitation to call a name that is no longer in the list, and "use
 * make_a_picture" one to call something that is switched off.
 */
func TestNoOfferedDescriptionNamesAToolThatIsNotOffered(t *testing.T) {
	b := testBrain(t)

	offered := map[string]bool{}

	for _, t := range b.Agent.Registry.All() {
		offered[t.Name()] = true
	}

	notOffered := map[string]bool{}

	for _, name := range tools.OldNames() {
		if !offered[name] {
			notOffered[name] = true
		}
	}

	for _, e := range tools.Extras() {
		for _, name := range e.Tools {
			notOffered[name] = true
		}
	}

	word := regexp.MustCompile(`[a-z]+(?:_[a-z]+)+`)

	for _, tool := range b.Agent.Registry.All() {
		if _, runtime := tool.(tools.Replaceable); runtime {
			continue
		}

		text := tool.Description() + " " + string(tool.Parameters())

		var named []string

		for _, w := range word.FindAllString(text, -1) {
			if notOffered[w] {
				named = append(named, w)
			}
		}

		if len(named) > 0 {
			sort.Strings(named)
			t.Errorf("%s tells the model about %s, which it is not offered", tool.Name(), strings.Join(named, ", "))
		}
	}
}

func TestAGroupSwitchedOnIsOfferedAtOnceAndAfterARestart(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "brain.sqlite")
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))

	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	b := New(db, config.Default(), root, path, quiet)

	if b.Agent.Registry.IsOffered("make_a_picture") || !b.Agent.OffLimits("make_a_picture") {
		t.Fatal("pictures are offered, or may run, before anybody switched them on")
	}

	if err := b.SetExtra("no-such-group", true); err == nil {
		t.Error("a group nobody has was switched on")
	}

	if err := b.SetExtra(" Pictures ", true); err != nil {
		t.Fatal(err)
	}

	if !b.Agent.Registry.IsOffered("make_a_picture") || b.Agent.OffLimits("make_a_picture") {
		t.Error("pictures are not offered after being switched on")
	}

	// Only that group.
	if b.Agent.Registry.IsOffered("click") {
		t.Error("switching pictures on switched the computer on")
	}

	// Saved where the settings are, so the next start has it.
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Join(cfg.Extras, ",") != "pictures" {
		t.Fatalf("the settings file holds %v", cfg.Extras)
	}

	again := New(db, cfg, root, path, quiet)

	if !again.Agent.Registry.IsOffered("make_a_picture") || again.Agent.Registry.IsOffered("click") {
		t.Error("after a restart pictures are off, or something else is on")
	}

	if err := again.SetExtra("pictures", false); err != nil {
		t.Fatal(err)
	}

	if again.Agent.Registry.IsOffered("make_a_picture") || !again.Agent.OffLimits("make_a_picture") {
		t.Error("pictures are still offered after being switched off")
	}

	if cfg, _ := config.Load(root); len(cfg.Extras) != 0 {
		t.Errorf("the settings file still holds %v", cfg.Extras)
	}
}

/*
 * An upgrade takes nothing away from somebody who used it.
 *
 * A brain that 1.4.1 ran, in which the assistant was once asked to click
 * and once made a VAT summary, starts 1.5.0 with those two groups on and
 * the others off. And once only: switched off afterwards, a group stays off.
 */
func TestGroupsUsedBeforeTheUpgradeStaySwitchedOn(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "brain.sqlite")
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))

	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	conv, _ := db.NewConversation("before the upgrade")

	if _, err := db.RecordInvocation(conv, "click", `{"x":1,"y":2,"what":"Save"}`, "Click Save", "mutating"); err != nil {
		t.Fatal(err)
	}

	if _, err := db.AddDeed(store.Deed{Tool: "vat_summary", Summary: "A month of VAT", Outcome: "done"}); err != nil {
		t.Fatal(err)
	}

	// And something that is in no group, which must switch nothing on.
	if _, err := db.AddDeed(store.Deed{Tool: "read_file", Summary: "Read notes.md", Outcome: "done"}); err != nil {
		t.Fatal(err)
	}

	b := New(db, config.Default(), root, path, quiet)

	if got := strings.Join(b.Cfg.Extras, ","); got != "books,computer" {
		t.Fatalf("groups on after the upgrade: %q, want books,computer", got)
	}

	for name, want := range map[string]bool{"click": true, "type_text": true, "vat_summary": true, "make_a_picture": false, "run_as_admin": false, "hire_agent": false} {
		if got := b.Agent.Registry.IsOffered(name); got != want {
			t.Errorf("%s offered = %v, want %v", name, got, want)
		}
	}

	cfg, _ := config.Load(root)
	if strings.Join(cfg.Extras, ",") != "books,computer" {
		t.Errorf("the settings file holds %v", cfg.Extras)
	}

	// Its owner switches one off; the next start leaves it off.
	if err := b.SetExtra("computer", false); err != nil {
		t.Fatal(err)
	}

	cfg, _ = config.Load(root)

	again := New(db, cfg, root, path, quiet)

	if got := strings.Join(again.Cfg.Extras, ","); got != "books" {
		t.Errorf("after switching the computer off and restarting: %q, want books", got)
	}

	if again.Agent.Registry.IsOffered("click") {
		t.Error("the computer came back on by itself")
	}
}

// A new brain has no record, so nothing is switched on, and the question is
// not asked of it again when it has one.
func TestANewBrainIsNotAskedAgainOnceItHasARecord(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "brain.sqlite")
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))

	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	first := New(db, config.Default(), root, path, quiet)
	if len(first.Cfg.Extras) != 0 {
		t.Fatalf("a new brain starts with %v on", first.Cfg.Extras)
	}

	// Switched on, used, switched off again by its owner.
	_ = first.SetExtra("admin", true)

	if _, err := db.AddDeed(store.Deed{Tool: "run_as_admin", Summary: "apt update", Outcome: "done"}); err != nil {
		t.Fatal(err)
	}

	_ = first.SetExtra("admin", false)

	cfg, _ := config.Load(root)

	if again := New(db, cfg, root, path, quiet); len(again.Cfg.Extras) != 0 {
		t.Errorf("root came back on by itself: %v", again.Cfg.Extras)
	}
}
