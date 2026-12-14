package brain

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/environs"
	"pn-scripts-assistant/internal/brain/llm"
)

/*
 * The start of the prompt stays the same from one question to the next.
 *
 * A model server keeps what it has already read and reads again only from
 * the first character that differs (Ollama's prompt cache). On a processor
 * that reads thirty to sixty tokens a second, a prompt of six thousand
 * tokens read again is minutes of waiting before the first word. Until 1.6
 * the number of things remembered and the reading of the machine stood in
 * the middle of the persona, so learning one fact, or plugging in a drive,
 * made everything behind them be read again (docs/decisions/0012).
 *
 * So what changes between two questions comes after everything that does
 * not: the persona, the rules and the profile are sent first and do not
 * change; the machine and the counts are sent with the question.
 */

// counted is the line that says how much is remembered, in either form.
var counted = regexp.MustCompile(`You remember \d+ things|learned nothing yet`)

// commonStart is how many bytes two texts begin with alike.
func commonStart(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}

	return n
}

// aWorldOf gives the brain a machine whose reading is what the test says.
func aWorldOf(b *Brain, things *[]environs.Thing) {
	b.world.w = environs.New(environs.Sources{
		Programs: []environs.Program{},
		More: []func(context.Context) []environs.Thing{
			func(context.Context) []environs.Thing { return *things },
		},
	})

	b.world.once.Do(func() {})

	b.World().All(context.Background())
}

func TestWhatIsSentFirstDoesNotChangeWhenSomethingIsLearned(t *testing.T) {
	b := quietBrain(t)

	things := []environs.Thing{{ID: "go", Kind: environs.Runtime, Title: "Go", State: environs.Here, Version: "1.26.6"}}
	aWorldOf(b, &things)

	if _, err := b.DB.AddFact("project", "Alex has a project", nil); err != nil {
		t.Fatal(err)
	}

	before := b.personaFor(llm.Local, false)
	recordBefore := b.SystemPrompt()

	// One more thing is learned, of a kind it had none of.
	if _, err := b.DB.AddFact("document", "The rent is 640 euro", nil); err != nil {
		t.Fatal(err)
	}

	after := b.personaFor(llm.Local, false)
	recordAfter := b.SystemPrompt()

	if before != after {
		at := commonStart(before, after)
		t.Errorf("learning a fact changed what is sent first, %d characters in of %d:\n…%s",
			at, len(before), after[at:min(len(after), at+160)])
	}

	// And the machine is read again and found changed.
	things = append(things, environs.Thing{ID: "godot", Kind: environs.Engine, Title: "Godot", State: environs.Here, Version: "4.7.1"})
	b.World().Again(context.Background())

	changed := b.personaFor(llm.Local, false)
	recordChanged := b.SystemPrompt()

	if after != changed {
		at := commonStart(after, changed)
		t.Errorf("a change on the machine changed what is sent first, %d characters in of %d:\n…%s",
			at, len(after), changed[at:min(len(changed), at+160)])
	}

	/*
	 * The whole persona, as the record of a conversation keeps it, has
	 * the part that does not change first: up to the line ThingsNow every
	 * version of it is the same, and everything that moved is behind it.
	 */
	mark := strings.Index(recordBefore, ThingsNow)
	if mark < 0 {
		t.Fatalf("the persona does not say where what changes begins (%q)", ThingsNow)
	}

	for name, other := range map[string]string{"a fact was learned": recordAfter, "the machine changed": recordChanged} {
		if at := commonStart(recordBefore, other); at < mark {
			t.Errorf("after %s the persona differs %d characters in, before the line at %d", name, at, mark)
		}
	}

	stable, moving := recordChanged[:mark], recordChanged[mark:]

	for _, fixed := range []string{
		"Never state what is on this machine from memory",
		"Never call a tool with an example path",
		"You have a memory and it persists",
		"Some things are asked about before they are done",
	} {
		if !strings.Contains(strings.Join(strings.Fields(stable), " "), fixed) {
			t.Errorf("%q is not in the part that stays", fixed)
		}
	}

	for _, moves := range []string{"You remember 2 things", "Where things are on this machine, as of now:", "On this machine, now:", "Godot 4.7.1"} {
		if strings.Contains(stable, moves) {
			t.Errorf("%q changes and is in the part that stays", moves)
		}

		if !strings.Contains(moving, moves) {
			t.Errorf("%q is not said at all any more", moves)
		}
	}
}

/*
 * And the model is still told all of it, every typed turn: the machine and
 * the counts travel with the question, after everything that stays, and
 * what stays is handed over letter for letter the same in the next turn.
 */
func TestEveryTypedTurnStillCarriesTheMachineAndTheCounts(t *testing.T) {
	b := quietBrain(t)

	things := []environs.Thing{{ID: "go", Kind: environs.Runtime, Title: "Go", State: environs.Here, Version: "1.26.6"}}
	aWorldOf(b, &things)

	model := &citing{reply: "Noted."}

	b.Router = llm.NewRouter(llm.ModeOpen, "ollama", model)
	b.Agent.Model = nil

	first, err := b.Chat(context.Background(), ChatRequest{Message: "Good morning, how are you today?", Provider: "ollama"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := b.DB.AddFact("document", "The rent is 640 euro", []float32{0, 1, 0}); err != nil {
		t.Fatal(err)
	}

	if _, err := b.Chat(context.Background(), ChatRequest{
		ConversationID: first.ConversationID, Message: "And what do you think of the weather?", Provider: "ollama",
	}); err != nil {
		t.Fatal(err)
	}

	if len(model.seen) != 2 {
		t.Fatalf("the model was asked %d times", len(model.seen))
	}

	one, two := model.seen[0].Messages, model.seen[1].Messages

	if one[0].Role != llm.RoleSystem || two[0].Role != llm.RoleSystem || one[0].Content != two[0].Content {
		t.Errorf("the first thing the model reads changed between two turns of one conversation (alike for %d of %d characters)",
			commonStart(one[0].Content, two[0].Content), len(one[0].Content))
	}

	for i, sent := range [][]llm.Message{one, two} {
		if len(sent) < 3 {
			t.Fatalf("turn %d sent %d messages", i+1, len(sent))
		}

		now, question := sent[len(sent)-2], sent[len(sent)-1]

		if now.Role != llm.RoleSystem || question.Role != llm.RoleUser {
			t.Fatalf("turn %d ends with %s then %s; want what stands now, then the question", i+1, now.Role, question.Role)
		}

		for _, want := range []string{ThingsNow, "Where things are on this machine, as of now:", "On this machine, now:", "Go 1.26.6"} {
			if !strings.Contains(now.Content, want) {
				t.Errorf("turn %d does not tell the model %q", i+1, want)
			}
		}

		// Nowhere else: said twice it would be read twice.
		for _, m := range sent[:len(sent)-2] {
			if strings.Contains(m.Content, "Where things are on this machine, as of now:") || counted.MatchString(m.Content) || strings.Contains(m.Content, ThingsNow) {
				t.Errorf("turn %d says what stands now in an earlier message as well", i+1)
			}
		}
	}

	if !strings.Contains(one[len(one)-2].Content, "learned nothing yet") {
		t.Errorf("the first turn does not say nothing is learned yet:\n%s", one[len(one)-2].Content)
	}

	for _, want := range []string{"You remember 1 things", "Never say you have no memory"} {
		if !strings.Contains(two[len(two)-2].Content, want) {
			t.Errorf("the second turn does not say %q after a fact was learned in between:\n%s", want, two[len(two)-2].Content)
		}
	}
}

// A spoken turn has the short persona and never carried the machine: it
// still does not, because every token of it is silence before the answer.
func TestASpokenTurnIsNotMadeLonger(t *testing.T) {
	b := quietBrain(t)

	if strings.Contains(b.personaFor(llm.Local, true), "Where things are on this machine, as of now:") {
		t.Error("the spoken persona carries the machine")
	}

	if strings.Contains(b.nowFor(true), ThingsNow) {
		t.Error("a spoken turn is handed what stands now")
	}
}
