package modelcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * Candidate default models, measured on the machine this is run on.
 *
 * Run by hand against an Ollama of your own, never by "make test" (how the
 * numbers in docs/decisions/0012-default-models-for-1.6.md were taken):
 *
 *	PN_MODEL_CHECK_OLLAMA=http://127.0.0.1:11999 \
 *	PN_MODEL_CHECK_MODELS=qwen3:8b,llama3.2:3b \
 *	PN_MODEL_CHECK_OUT=/tmp/models.json \
 *	PN_MODEL_CHECK_SERVER_PID=<pid of that ollama serve> \
 *	go test ./internal/brain/modelcheck/ -run TestMeasureCandidates -v -timeout 4h
 *
 * Through the program's own client (llm.Ollama, the same requests a turn
 * makes) and six of its real tools as the model is shown them. Three runs
 * of everything, the middle one reported.
 */
func TestMeasureCandidates(t *testing.T) {
	address := os.Getenv("PN_MODEL_CHECK_OLLAMA")
	names := os.Getenv("PN_MODEL_CHECK_MODELS")

	if address == "" || names == "" {
		t.Skip("set PN_MODEL_CHECK_OLLAMA and PN_MODEL_CHECK_MODELS to measure candidate models")
	}

	runs := 3
	if n, err := strconv.Atoi(os.Getenv("PN_MODEL_CHECK_RUNS")); err == nil && n > 0 {
		runs = n
	}

	serverPID, _ := strconv.Atoi(os.Getenv("PN_MODEL_CHECK_SERVER_PID"))

	var all []Measured

	for _, model := range strings.Split(names, ",") {
		model = strings.TrimSpace(model)
		if model == "" {
			continue
		}

		m := measure(t, address, model, runs, serverPID)
		all = append(all, m)

		t.Logf("%s: load %s, first word %s (bg) %s (en), %.1f tokens a second, memory %d MB (ollama) %d MB (process), tools %d/%d, Bulgarian %d/%d",
			m.Model, m.Load, m.FirstWordBG, m.FirstWordEN, m.TokensASecond, m.MemoryMB, m.ProcessMB,
			m.ToolsRight, m.ToolsAsked, m.PassagesRight, m.PassagesAsked)

		if out := os.Getenv("PN_MODEL_CHECK_OUT"); out != "" {
			raw, err := json.MarshalIndent(all, "", "  ")
			if err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(out, raw, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Measured is one model's numbers.
type Measured struct {
	Model string `json:"model"`

	// Load is how long the model took to come into memory, from nothing.
	Load time.Duration `json:"load"`

	// FirstWord is from asking to the first word, the model already in
	// memory, a question it has not seen.
	FirstWordBG time.Duration `json:"first_word_bg"`
	FirstWordEN time.Duration `json:"first_word_en"`

	// TokensASecond is how fast an answer is written; PromptASecond how
	// fast a prompt is read.
	TokensASecond float64 `json:"tokens_a_second"`
	PromptASecond float64 `json:"prompt_a_second"`

	// MemoryMB is what Ollama says the loaded model takes; ProcessMB the
	// most its process ever held (VmHWM), where the process could be found.
	MemoryMB  int `json:"memory_mb"`
	ProcessMB int `json:"process_mb"`

	// ToolTurn is how long a turn with the tools took.
	ToolTurn   time.Duration `json:"tool_turn"`
	ToolsRight int           `json:"tools_right"`
	ToolsAsked int           `json:"tools_asked"`

	PassagesRight int `json:"passages_right"`
	PassagesAsked int `json:"passages_asked"`

	// AllThreeRight is how many of the ten passages were answered right in
	// every run, and of the tool turns likewise.
	PassagesEveryRun int `json:"passages_every_run"`
	ToolsEveryRun    int `json:"tools_every_run"`

	Faults []string `json:"faults"`
	Load1  float64  `json:"machine_load_at_start"`
}

const persona = "You are a personal assistant on somebody's own computer. Be brief. " +
	"Answer in the language you are spoken to in. Use a tool when the answer is on the " +
	"computer; answer a greeting or thanks in words, with no tool."

var plainBG = []string{
	"Обясни с две изречения защо небето е синьо.",
	"Обясни с две изречения защо листата пожълтяват през есента.",
	"Обясни с две изречения защо морската вода е солена.",
}

var plainEN = []string{
	"Explain in two sentences why bread rises.",
	"Explain in two sentences why the moon has phases.",
	"Explain in two sentences why ice floats on water.",
}

func measure(t *testing.T, address, model string, runs, serverPID int) Measured {
	t.Helper()

	client := &http.Client{Timeout: 30 * time.Minute}
	ollama := &llm.Ollama{BaseURL: address, ChatModel: model, KeepAlive: "30m", HTTPClient: client}
	ctx := context.Background()

	m := Measured{Model: model, Load1: loadNow()}

	var (
		loads, firstBG, firstEN, toolTurns []time.Duration
		rates, promptRates                 []float64
	)

	ask := func(question string) (time.Duration, llm.Response) {
		started := time.Now()

		var first time.Duration

		resp, err := ollama.ChatStream(ctx, llm.Request{
			Model: model, MaxTokens: 160,
			Messages: []llm.Message{{Role: llm.RoleSystem, Content: persona}, {Role: llm.RoleUser, Content: question}},
		}, func(string) {
			if first == 0 {
				first = time.Since(started)
			}
		})
		if err != nil {
			t.Fatalf("%s: %v", model, err)
		}

		return first, resp
	}

	// PN_MODEL_CHECK_ONLY=passages asks only the ten passages (to compare
	// two ways of handing a passage over without measuring the rest again).
	only := os.Getenv("PN_MODEL_CHECK_ONLY")

	for run := 0; run < runs && only == ""; run++ {
		unload(t, client, address, model)

		// From nothing: the load is Ollama's own count of it.
		_, cold := ask("Кажи „добър ден“.")
		loads = append(loads, cold.Reading.LoadTime)

		first, resp := ask(plainBG[run%len(plainBG)])
		firstBG = append(firstBG, first)
		rates = append(rates, rate(resp.Reading.AnswerTokens, resp.Reading.AnswerTime))

		first, resp = ask(plainEN[run%len(plainEN)])
		firstEN = append(firstEN, first)
		rates = append(rates, rate(resp.Reading.AnswerTokens, resp.Reading.AnswerTime))

		if resp.Reading.PromptTokens > 0 {
			promptRates = append(promptRates, rate(resp.Reading.PromptTokens, resp.Reading.PromptTime))
		}

		if mb := loadedMB(client, address, model); mb > m.MemoryMB {
			m.MemoryMB = mb
		}
	}

	// The tools, as the model is shown them by the program.
	real := []tools.Tool{tools.ReadFile{}, tools.ListDirectory{}, tools.WriteFile{}, tools.Remind{}, tools.ListReminders{}, tools.WebSearch{}}

	var (
		specs []llm.ToolSpec
		shown []Schema
	)

	for _, tool := range real {
		specs = append(specs, llm.ToolSpec{Name: tool.Name(), Description: tool.Description(), Parameters: tool.Parameters()})
		shown = append(shown, Schema{Name: tool.Name(), Parameters: tool.Parameters()})
	}

	for i, turn := range ToolTurns() {
		if only != "" {
			break
		}

		every := true

		for run := 0; run < runs; run++ {
			started := time.Now()

			resp, err := ollama.Chat(ctx, llm.Request{
				Model: model, MaxTokens: 200, Tools: specs,
				Messages: []llm.Message{{Role: llm.RoleSystem, Content: persona}, {Role: llm.RoleUser, Content: turn.Says}},
			})
			if err != nil {
				t.Fatalf("%s: %v", model, err)
			}

			toolTurns = append(toolTurns, time.Since(started))

			var calls []Call
			for _, c := range resp.ToolCalls {
				calls = append(calls, Call{Name: c.Name, Arguments: c.Arguments})
			}

			m.ToolsAsked++

			if faults := JudgeTool(turn, calls, shown); len(faults) == 0 {
				m.ToolsRight++
			} else {
				every = false

				m.Faults = append(m.Faults, fmt.Sprintf("tool turn %d run %d: %s | said %q", i+1, run+1, strings.Join(faults, "; "), short(resp.Content)))
			}
		}

		if every {
			m.ToolsEveryRun++
		}
	}

	for i, p := range Passages() {
		every := true

		for run := 0; run < runs; run++ {
			resp, err := ollama.Chat(ctx, llm.Request{
				Model: model, MaxTokens: 200,
				Messages: []llm.Message{
					{Role: llm.RoleSystem, Content: Instruction},
					{Role: llm.RoleSystem, Content: Handed(p)},
					{Role: llm.RoleUser, Content: p.Question},
				},
			})
			if err != nil {
				t.Fatalf("%s: %v", model, err)
			}

			m.PassagesAsked++

			if faults := JudgePassage(p, resp.Content); len(faults) == 0 {
				m.PassagesRight++
			} else {
				every = false

				m.Faults = append(m.Faults, fmt.Sprintf("passage %d run %d: %s | said %q", i+1, run+1, strings.Join(faults, "; "), short(resp.Content)))
			}
		}

		if every {
			m.PassagesEveryRun++
		}
	}

	if mb := loadedMB(client, address, model); mb > m.MemoryMB {
		m.MemoryMB = mb
	}

	m.ProcessMB = mostHeldMB(serverPID)

	m.Load, m.FirstWordBG, m.FirstWordEN = Median(loads), Median(firstBG), Median(firstEN)
	m.TokensASecond, m.PromptASecond = MedianOf(rates), MedianOf(promptRates)
	m.ToolTurn = Median(toolTurns)

	unload(t, client, address, model)

	return m
}

func rate(tokens int, took time.Duration) float64 {
	if took <= 0 {
		return 0
	}

	return float64(tokens) / took.Seconds()
}

func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}

	return s
}

// unload asks Ollama to let the model go and waits until it has.
func unload(t *testing.T, client *http.Client, address, model string) {
	t.Helper()

	body, _ := json.Marshal(map[string]any{"model": model, "keep_alive": 0})

	res, err := client.Post(address+"/api/generate", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("%s: %v", model, err)
	}

	res.Body.Close()

	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		if loadedMB(client, address, model) == 0 {
			return
		}
	}

	t.Fatalf("%s was still in memory a minute after it was let go", model)
}

// loadedMB is what Ollama says the model takes while loaded; zero when it
// is not.
func loadedMB(client *http.Client, address, model string) int {
	res, err := client.Get(address + "/api/ps")
	if err != nil {
		return 0
	}

	defer res.Body.Close()

	var out struct {
		Models []struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
		} `json:"models"`
	}

	if json.NewDecoder(res.Body).Decode(&out) != nil {
		return 0
	}

	for _, m := range out.Models {
		if m.Name == model || strings.TrimSuffix(m.Name, ":latest") == model {
			return int(m.Size >> 20)
		}
	}

	return 0
}

// mostHeldMB is the most memory any process started by the server holds or
// ever held (VmHWM in /proc), in megabytes; zero where that cannot be read.
func mostHeldMB(server int) int {
	if server <= 0 {
		return 0
	}

	most := 0

	stats, _ := filepath.Glob("/proc/[0-9]*/status")
	for _, path := range stats {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}

		parent, peak := 0, 0

		for _, line := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}

			switch fields[0] {
			case "PPid:":
				parent, _ = strconv.Atoi(fields[1])
			case "VmHWM:":
				kb, _ := strconv.Atoi(fields[1])
				peak = kb >> 10
			}
		}

		if parent == server && peak > most {
			most = peak
		}
	}

	return most
}

func loadNow() float64 {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}

	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0
	}

	load, _ := strconv.ParseFloat(fields[0], 64)

	return load
}
