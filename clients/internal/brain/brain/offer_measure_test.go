package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/profiles"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * What the model is shown, counted.
 *
 * Slimming is a claim about a number, and a number nobody can print again
 * is a number nobody can hold a later change to. This measures the offer
 * for the configurations people actually have: nothing chosen, each single
 * profile, every profile, and every group switched on by hand.
 *
 * Two numbers each. Tools is how many names the model chooses among,
 * without the skills and the integrations added while running. Bytes is
 * those tools as they go on the wire to a local model: the name, the
 * description and the parameter schema with its whitespace taken out,
 * wrapped the way llm/ollama.go wraps them. A turn is given part of this
 * (agent/choosing.go keeps to a budget), so this is the most a turn could
 * be shown, and what the choosing has to fit into that budget.
 *
 * Run it to see the table:
 *
 *	go test ./internal/brain/brain -run TestWhatTheModelIsShown -v
 *
 * PN_SCRIPTS_ASSISTANT_OFFER_TABLE=<file> also writes the table there.
 */
type offerRow struct {
	Label string
	Tools int
	Bytes int
}

// offerOnTheWire is one tool as llm/ollama.go sends it.
type offerOnTheWire struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

func measureOffer(b *Brain, label string) offerRow {
	n, wire := offerSent(b)

	return offerRow{Label: label, Tools: n, Bytes: len(wire)}
}

// offerSent is how many tools the model is shown now, and the bytes they
// are sent as.
func offerSent(b *Brain) (int, []byte) {
	sent := []offerOnTheWire{}

	for _, t := range b.Agent.Registry.All() {
		if _, runtime := t.(tools.Replaceable); runtime {
			continue
		}

		var compact bytes.Buffer

		if err := json.Compact(&compact, t.Parameters()); err != nil {
			compact.Reset()
			compact.Write(t.Parameters())
		}

		one := offerOnTheWire{Type: "function"}
		one.Function.Name = t.Name()
		one.Function.Description = t.Description()
		one.Function.Parameters = compact.Bytes()

		sent = append(sent, one)
	}

	wire, _ := json.Marshal(sent)

	return len(sent), wire
}

func offerTable(t *testing.T) []offerRow {
	t.Helper()

	rows := []offerRow{measureOffer(testBrain(t), "default (nothing chosen)")}

	for _, p := range profiles.Every() {
		b := testBrain(t)

		if err := b.SetProfiles([]string{p.Key}); err != nil {
			t.Fatal(err)
		}

		rows = append(rows, measureOffer(b, "profile "+p.Key))
	}

	every := testBrain(t)

	if err := every.SetProfiles([]string{profiles.All}); err != nil {
		t.Fatal(err)
	}

	rows = append(rows, measureOffer(every, "every profile"))

	byHand := testBrain(t)

	for _, e := range tools.Extras() {
		if err := byHand.SetExtra(e.ID, true); err != nil {
			t.Fatal(err)
		}
	}

	rows = append(rows, measureOffer(byHand, "everything on (every group by hand)"))

	return rows
}

func TestWhatTheModelIsShown(t *testing.T) {
	rows := offerTable(t)

	var table strings.Builder

	fmt.Fprintf(&table, "%-38s %5s %7s\n", "configuration", "tools", "bytes")

	for _, r := range rows {
		fmt.Fprintf(&table, "%-38s %5d %7d\n", r.Label, r.Tools, r.Bytes)
	}

	t.Log("\n" + table.String())

	/*
	 * A ceiling, so that the offer does not grow back without anybody
	 * seeing it: 2.0.0 measured 58 tools in 45,170 bytes with nothing
	 * chosen (1.6.0: 62 in 45,805) and 95 in 67,921 with every group on
	 * (99 in 68,556). A new tool or a longer description that passes these
	 * is a decision, and this is where it is made: raise the number in the
	 * same change, and say what was bought with it.
	 */
	for label, most := range map[string]int{
		"default (nothing chosen)":            45500,
		"everything on (every group by hand)": 68300,
	} {
		for _, r := range rows {
			if r.Label == label && r.Bytes > most {
				t.Errorf("%s: the model is shown %d bytes of tools, more than the %d this version allows itself", label, r.Bytes, most)
			}
		}
	}

	if path := os.Getenv("PN_SCRIPTS_ASSISTANT_OFFER_TABLE"); path != "" {
		if err := os.WriteFile(path, []byte(table.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// turnRecorder is a model that keeps the tools one turn was sent.
type turnRecorder struct{ tools []llm.ToolSpec }

func (*turnRecorder) Name() string                   { return "recording" }
func (*turnRecorder) Available(context.Context) bool { return true }

func (m *turnRecorder) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	m.tools = req.Tools

	return llm.Response{Content: "Fine."}, nil
}

/*
 * What one turn is shown, counted.
 *
 * The whole offer is the most a turn could be shown; a turn is shown the
 * part that its words ask for, within a budget (agent/choosing.go). So a
 * fold can make the whole smaller and still change a turn: one tool in
 * place of three is fewer bytes in sum, and a larger share of the budget
 * of the turn that needed only the smallest of the three, which pushes
 * other tools out of it. 2.0.0 folded work in the background, saw exactly
 * that on "Stop." and unfolded it.
 *
 * Twenty plain requests, ten in each language, each a first turn in a new
 * brain. PN_SCRIPTS_ASSISTANT_TURN_TABLE=<file> writes the table there.
 */
func TestWhatATurnIsShown(t *testing.T) {
	said := []string{
		"Hello, how are you?",
		"What is on my calendar tomorrow?",
		"Remind me to call the dentist at five.",
		"Stop.",
		"Read the file notes.txt in my documents and sum it up.",
		"Do that later, in the background, while I work.",
		"What is still running?",
		"Fill in the PDF form application.pdf with my name.",
		"Is there an integration for sqlite?",
		"Translate this letter into German.",
		"Здравей, как си?",
		"Какво имам утре в календара?",
		"Напомни ми да се обадя на зъболекаря в пет.",
		"Спри.",
		"Прочети файла бележки.txt и го обобщи.",
		"Направи го на заден план, докато работя.",
		"Какво още работи?",
		"Попълни PDF формуляра заявление.pdf с името ми.",
		"Има ли интеграция за sqlite?",
		"Преведи това писмо на немски.",
	}

	var table strings.Builder

	shown := map[string]map[string]bool{}
	sum, most := 0, 0

	for _, words := range said {
		b := testBrain(t)

		conv, err := b.DB.NewConversation("t")
		if err != nil {
			t.Fatal(err)
		}

		model := &turnRecorder{}

		if _, err := b.Agent.Run(context.Background(), conv, model, []llm.Message{{Role: llm.RoleUser, Content: words}}); err != nil {
			t.Fatal(err)
		}

		sent := make([]offerOnTheWire, 0, len(model.tools))
		shown[words] = map[string]bool{}

		for _, s := range model.tools {
			var compact bytes.Buffer

			if err := json.Compact(&compact, s.Parameters); err != nil {
				t.Fatalf("%s: its parameters are not JSON: %v", s.Name, err)
			}

			one := offerOnTheWire{Type: "function"}
			one.Function.Name, one.Function.Description, one.Function.Parameters = s.Name, s.Description, compact.Bytes()
			sent = append(sent, one)
			shown[words][s.Name] = true
		}

		wire, err := json.Marshal(sent)
		if err != nil {
			t.Fatal(err)
		}

		sum += len(wire)

		if len(wire) > most {
			most = len(wire)
		}

		fmt.Fprintf(&table, "%3d tools %6d bytes  %s\n", len(sent), len(wire), words)
	}

	fmt.Fprintf(&table, "          %6d bytes  the twenty turns together\n", sum)
	t.Log("\n" + table.String())

	/*
	 * 1.6.0 showed these twenty turns 198,426 bytes, 2.0.0 shows them
	 * 197,752, and no turn more than 10,369. The ceilings leave about half
	 * a percent, as the ones on the whole offer do.
	 */
	if sum > 199000 {
		t.Errorf("the twenty turns were shown %d bytes of tools together, more than the 199000 this version allows itself", sum)
	}

	if most > 10500 {
		t.Errorf("one turn was shown %d bytes of tools, more than the 10500 this version allows itself", most)
	}

	// A turn is shown the part it asks for, not its whole family.
	for words, wants := range map[string][2]string{
		"Stop.": {"stop_background", "do_in_background"},
		"Спри.": {"stop_background", "do_in_background"},
		"Fill in the PDF form application.pdf with my name.": {"pdf_form", "fill_pdf_form"},
		"Има ли интеграция за sqlite?":                       {"integrations", "list_integrations"},
	} {
		if !shown[words][wants[0]] || shown[words][wants[1]] {
			t.Errorf("%q: shown %s: %v, shown %s: %v; want the first and not the second",
				words, wants[0], shown[words][wants[0]], wants[1], shown[words][wants[1]])
		}
	}

	if path := os.Getenv("PN_SCRIPTS_ASSISTANT_TURN_TABLE"); path != "" {
		if err := os.WriteFile(path, []byte(table.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
