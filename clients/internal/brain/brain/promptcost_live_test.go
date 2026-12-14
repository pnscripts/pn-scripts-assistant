package brain

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/profile"
	"pn-scripts-assistant/internal/brain/rules"
)

/*
 * What a turn costs to read, measured on a real model.
 *
 * Run by hand against an Ollama of your own, never by "make test" (how the
 * numbers in docs/decisions/0012-default-models-for-1.6.md were taken):
 *
 *	PN_PROMPT_CHECK_OLLAMA=http://127.0.0.1:11999 PN_PROMPT_CHECK_MODEL=qwen3:4b \
 *	PN_PROMPT_CHECK_EMBED=bge-m3 PN_PROMPT_CHECK_OUT=/tmp/prompt.json \
 *	go test ./internal/brain/brain/ -run TestWhatATurnCostsToRead -v -timeout 2h
 *
 * A whole brain on a folder of its own, with a profile, three rules and six
 * things remembered, asked three typed questions in one conversation with
 * its tools offered; one more thing is learned between the second and the
 * third. For every time the model is asked, Ollama's own count of the
 * prompt and of the time it took to read are written down.
 */
func TestWhatATurnCostsToRead(t *testing.T) {
	address, model := os.Getenv("PN_PROMPT_CHECK_OLLAMA"), os.Getenv("PN_PROMPT_CHECK_MODEL")
	if address == "" || model == "" {
		t.Skip("set PN_PROMPT_CHECK_OLLAMA and PN_PROMPT_CHECK_MODEL to measure what a turn costs to read")
	}

	embed := os.Getenv("PN_PROMPT_CHECK_EMBED")
	if embed == "" {
		embed = "bge-m3"
	}

	b := quietBrain(t)

	b.ollama.BaseURL, b.ollama.ChatModel, b.ollama.EmbedName = address, model, embed

	watched := &watchedModel{Ollama: b.ollama}

	b.Router = llm.NewRouter(llm.ModePrivate, "ollama", watched)
	b.Agent.Model = func(string) llm.Choice { return llm.Choice{Model: model, Why: "the one measured", Tools: true} }

	// The model measured is the one the settings name, chosen: what is
	// loaded ahead of each turn is then that one, not whichever of the
	// installed models this computer would have picked beside it.
	b.Cfg.OllamaModel, b.Cfg.ModelChosen = model, true

	if err := profile.Write(b.Root, strings.Repeat(
		"Alex runs a small accounting office in Plovdiv with eleven people. The office keeps its "+
			"contracts as PDF files and its ledgers as spreadsheets, and backs both up every Friday. "+
			"Alex prefers short answers, in Bulgarian when asked in Bulgarian. ", 4)); err != nil {
		t.Fatal(err)
	}

	for _, text := range []string{
		"From now on, never delete a file without asking me first.",
		"Always answer in the language I write in.",
		"Never send an email to a client before I have read it.",
	} {
		p, ok := rules.Notice(text)
		if !ok {
			t.Fatalf("%q is not read as a rule", text)
		}

		r, err := b.DB.AddRule(p.Rule(0, time.Now().UTC()))
		if err != nil {
			t.Fatal(err)
		}

		if _, err := b.DB.DecideRule(r.ID, true); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()

	learn := func(text string) {
		vector, err := b.ollama.Embed(ctx, text)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := b.DB.AddFact("document", text, vector); err != nil {
			t.Fatal(err)
		}
	}

	for _, text := range []string{
		"The office backs up its file server every Friday at 18:00 to an external drive.",
		"The ledger files are spreadsheets kept in the folder Accounts on the file server.",
		"A file checksum of every backup is written into a text file beside it.",
		"The contracts are PDF files named by client and year.",
		"Kamen Iliev restores a test file from the backup on the first Monday of each month.",
		"The file server's journal was repaired once, in March.",
	} {
		learn(text)
	}

	var turns []turnCost

	ask := func(name, question string, conversation int64) int64 {
		watched.reset()

		started := time.Now()

		reply, err := b.Chat(ctx, ChatRequest{ConversationID: conversation, Message: question, Provider: "ollama"})
		if err != nil {
			t.Fatal(err)
		}

		cost := turnCost{Turn: name, Whole: time.Since(started), Asked: watched.taken()}

		for _, call := range cost.Asked {
			cost.Read += call.PromptTime
		}

		turns = append(turns, cost)

		first := llm.Reading{}
		if len(cost.Asked) > 0 {
			first = cost.Asked[0]
		}

		t.Logf("%s: asked %d times, prompt %d tokens, read in %s the first time and %s in all, whole turn %s; said %q",
			name, len(cost.Asked), first.PromptTokens, first.PromptTime.Round(10*time.Millisecond),
			cost.Read.Round(10*time.Millisecond), cost.Whole.Round(100*time.Millisecond), shortly(reply.Reply))

		return reply.ConversationID
	}

	conversation := ask("turn 1", "Explain in two sentences what a file system journal is.", 0)
	ask("turn 2", "And in two sentences, what is a file checksum for?", conversation)

	learn("The office bought a second external drive for the file backups in December.")

	ask("turn 3, after a fact was learned", "In two sentences, why should a file backup be tested?", conversation)
	ask("turn 4, nothing learned", "In two sentences, what is a file extension?", conversation)

	if out := os.Getenv("PN_PROMPT_CHECK_OUT"); out != "" {
		raw, err := json.MarshalIndent(map[string]any{"model": model, "turns": turns}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(out, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

type turnCost struct {
	Turn  string        `json:"turn"`
	Whole time.Duration `json:"whole"`
	Read  time.Duration `json:"read"`
	Asked []llm.Reading `json:"asked"`
}

func shortly(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 120 {
		return string(r[:120]) + "…"
	}

	return s
}

// watchedModel is the program's own Ollama client, with what each call
// cost written down.
type watchedModel struct {
	*llm.Ollama

	mu    sync.Mutex
	calls []llm.Reading
}

func (w *watchedModel) reset() {
	w.mu.Lock()
	w.calls = nil
	w.mu.Unlock()
}

func (w *watchedModel) taken() []llm.Reading {
	w.mu.Lock()
	defer w.mu.Unlock()

	return append([]llm.Reading{}, w.calls...)
}

func (w *watchedModel) note(resp llm.Response, err error) {
	if err != nil {
		return
	}

	w.mu.Lock()
	w.calls = append(w.calls, resp.Reading)
	w.mu.Unlock()
}

func (w *watchedModel) Chat(ctx context.Context, req llm.Request) (llm.Response, error) {
	resp, err := w.Ollama.Chat(ctx, req)
	w.note(resp, err)

	return resp, err
}

func (w *watchedModel) ChatStream(ctx context.Context, req llm.Request, onText func(string)) (llm.Response, error) {
	resp, err := w.Ollama.ChatStream(ctx, req, onText)
	w.note(resp, err)

	return resp, err
}
