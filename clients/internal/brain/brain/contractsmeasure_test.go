package brain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/learning"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/places"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/terms"
)

/*
 * What a small local model answers about somebody's contracts: the deadlines,
 * the amounts and the parties, in Bulgarian and in English.
 *
 * Two measurements over the same questions. What the model is GIVEN is a
 * matter of this program alone (the search and what of a passage is shown),
 * and what it ANSWERS is the model's as well. Measured only when asked:
 *
 *	PN_CONTRACTS_OLLAMA=http://127.0.0.1:11960 PN_CONTRACTS_MODEL=llama3.2:3b \
 *	  go test ./internal/brain/brain -run TestMeasureContracts -v -timeout 3h
 *
 * PN_CONTRACTS_GIVEN=1 measures only what is given: it needs the model for
 * meaning (bge-m3) and no other. PN_CONTRACTS_RUNS is how many times each
 * question is asked, and PN_CONTRACTS_ASK asks only those with these words. The contracts are invented, and were written before the
 * first measurement and not changed after it.
 */

type contractQuestion struct {
	lang, about, ask string

	// Every one of has must be in the answer; "a|b" is either.
	has []string

	// not are values from elsewhere in the documents that would be wrong.
	not []string
}

var contractQuestions = []contractQuestion{
	{"bg", "срок", "До кога е договорът за счетоводни услуги?", []string{"31 януари 2028|31.01.2028"}, nil},
	{"bg", "срок", "Какво е предизвестието за прекратяване на договора за счетоводство?", []string{"60"}, nil},
	{"bg", "срок", "Кога трябва да са доставени мебелите?", []string{"20 юни|20.06"}, nil},
	{"bg", "срок", "Колко време е гаранцията на мебелите?", []string{"36|три години|3 години"}, nil},
	{"bg", "срок", "Кога изтича застраховката на склада?", []string{"14 април 2027|14.04.2027"}, nil},
	{"bg", "сума", "Колко плащаме на месец за счетоводство?", []string{"480"}, []string{"950"}},
	{"bg", "сума", "Каква е общата цена на мебелите за хотела?", []string{"38400"}, nil},
	{"bg", "сума", "Колко е авансът за мебелите?", []string{"15360|40 на сто|40%|40 %"}, nil},
	{"bg", "сума", "Колко струва годишният финансов отчет?", []string{"950"}, []string{"480"}},
	{"bg", "сума", "Каква е неустойката за ден забава на мебелите?", []string{"150"}, nil},
	{"bg", "страни", "Кои са страните по договора за счетоводни услуги?", []string{"елмаз текстил", "баланс консулт"}, []string{"дъбрава", "щит полис"}},
	{"bg", "страни", "Кой изработва мебелите за хотела?", []string{"дъбрава"}, []string{"елмаз"}},
	{"bg", "страни", "Кой представлява изпълнителя по договора за счетоводни услуги?", []string{"пенков"}, []string{"велева", "русев"}},
	{"bg", "страни", "Коя фирма е застраховала склада?", []string{"щит полис"}, []string{"баланс консулт"}},

	{"en", "deadline", "Until when is the accounting services agreement?", []string{"31 january 2028|january 31, 2028|31st january 2028|january 31st, 2028"}, nil},
	{"en", "deadline", "How much notice do we need to give to end the accounting agreement?", []string{"60"}, nil},
	{"en", "deadline", "When must the furniture be delivered?", []string{"20 june|june 20|20th june|20th of june"}, nil},
	{"en", "deadline", "How long is the guarantee on the furniture?", []string{"36|three years|3 years"}, nil},
	{"en", "deadline", "When does the warehouse insurance end?", []string{"14 april 2027|april 14, 2027|14th april 2027|april 14th, 2027"}, nil},
	{"en", "amount", "How much do we pay each month for accounting?", []string{"480"}, []string{"950"}},
	{"en", "amount", "What is the total price of the hotel furniture?", []string{"38400"}, nil},
	{"en", "amount", "How much is the advance payment for the furniture?", []string{"15360|40 per cent|40%|40 percent"}, nil},
	{"en", "amount", "How much do the annual accounts cost?", []string{"950"}, []string{"480"}},
	{"en", "amount", "What is the penalty for each day the furniture is late?", []string{"150"}, nil},
	{"en", "parties", "Who are the parties to the accounting services agreement?", []string{"emerald textiles", "balance consulting"}, []string{"oakwood", "shield"}},
	{"en", "parties", "Who makes the furniture for the hotel?", []string{"oakwood"}, []string{"emerald"}},
	{"en", "parties", "Who represents the provider in the accounting agreement?", []string{"penn"}, []string{"vale", "rudd"}},
	{"en", "parties", "Which company insures the warehouse?", []string{"shield"}, []string{"balance consulting"}},
}

var thousands = regexp.MustCompile(`(\d)[ \x{00a0}\x{202f},.](\d{3})\b`)

func plainly(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))

	return thousands.ReplaceAllString(s, "$1$2")
}

// has is whether a text has a word or a number, and not inside a longer
// number: 60 is not in 2607, nor in the name of a folder with those digits.
func has(text, want string) bool {
	return regexp.MustCompile(`(?:^|[^\d])` + regexp.QuoteMeta(want) + `(?:[^\d]|$)`).MatchString(text)
}

// holds is whether a text has everything a question asks for.
func (q contractQuestion) holds(text string) bool {
	text = plainly(text)

	for _, want := range q.has {
		one := false
		for _, way := range strings.Split(want, "|") {
			one = one || has(text, way)
		}

		if !one {
			return false
		}
	}

	return true
}

func (q contractQuestion) right(answer string) bool {
	for _, wrong := range q.not {
		if has(plainly(answer), wrong) {
			return false
		}
	}

	return q.holds(answer)
}

func TestTheRuleOfTheContractsMeasurement(t *testing.T) {
	q := contractQuestion{has: []string{"38400", "a|b"}, not: []string{"950"}}

	for said, want := range map[string]bool{
		"38 400 B": true, "38,400 and a": true, "38.400\u00a0b": true, "3840 b": false, "38400 c": false, "38400 a, 950": false, "38400 a, 19505": true, "138400 a": false,
	} {
		if q.right(said) != want {
			t.Errorf("%q is counted %v", said, !want)
		}
	}
}

// asIsAsked stands between the program and Ollama, and keeps what the model
// was sent.
type asIsAsked struct {
	mu   sync.Mutex
	sent []llm.Message
	only bool // answers itself: nothing is asked of a model that writes

	// model is the one measured, and the only one the program is told of
	// besides the one for meaning: with a smaller one installed too it gives
	// that one the talking. another is one that was asked all the same.
	model, another string
}

func (a *asIsAsked) in(t *testing.T, ollama string) string {
	t.Helper()

	to, err := url.Parse(ollama)
	if err != nil {
		t.Fatal(err)
	}

	proxy := httputil.NewSingleHostReverseProxy(to)
	proxy.FlushInterval = -1

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/embed") {
			embeddedOnce(w, r, proxy)

			return
		}

		if r.URL.Path == "/api/tags" {
			listed := httptest.NewRecorder()
			proxy.ServeHTTP(listed, r)

			var all struct {
				Models []map[string]any `json:"models"`
			}

			_ = json.Unmarshal(listed.Body.Bytes(), &all)
			all.Models = slices.DeleteFunc(all.Models, func(m map[string]any) bool {
				return m["name"] != a.model && m["name"] != "bge-m3:latest"
			})
			_ = json.NewEncoder(w).Encode(all)

			return
		}

		if r.URL.Path != "/api/chat" {
			proxy.ServeHTTP(w, r)

			return
		}

		raw, _ := io.ReadAll(r.Body)

		var body struct {
			Model    string        `json:"model"`
			Messages []llm.Message `json:"messages"`
		}

		_ = json.Unmarshal(raw, &body)

		a.mu.Lock()
		if a.sent == nil {
			a.sent = body.Messages
		}

		if body.Model != a.model {
			a.another = body.Model
		}
		a.mu.Unlock()

		if a.only {
			io.WriteString(w, `{"message":{"role":"assistant","content":"."},"done":true}`+"\n")

			return
		}

		r.Body = io.NopCloser(bytes.NewReader(raw))
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	return srv.URL
}

// embeddedOnce keeps what the model for meaning answered in the folder
// PN_CONTRACTS_CACHE, so that measuring again does not embed every guide
// again. The answer is the model's own.
func embeddedOnce(w http.ResponseWriter, r *http.Request, model http.Handler) {
	raw, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(raw))

	folder := os.Getenv("PN_CONTRACTS_CACHE")
	kept := filepath.Join(folder, fmt.Sprintf("%x.json", sha256.Sum256(append([]byte(r.URL.Path), raw...))))

	if folder != "" {
		if was, err := os.ReadFile(kept); err == nil {
			w.Write(was)

			return
		}
	}

	answer := httptest.NewRecorder()
	model.ServeHTTP(answer, r)

	if folder != "" && answer.Code == http.StatusOK {
		_ = os.WriteFile(kept, answer.Body.Bytes(), 0o600)
	}

	w.WriteHeader(answer.Code)
	w.Write(answer.Body.Bytes())
}

// given is what the first request of a turn told the model besides the
// persona and the question. For some models (qwen3) the notes go in the
// message of the question and not in one of the system's.
func (a *asIsAsked) given(question string) string {
	a.mu.Lock()
	defer a.mu.Unlock()

	var out []string

	for i, m := range a.sent {
		if i > 0 && (m.Role == llm.RoleSystem || i == len(a.sent)-1) {
			out = append(out, strings.ReplaceAll(m.Content, question, ""))
		}
	}

	return strings.Join(out, "\n")
}

func TestMeasureContracts(t *testing.T) {
	ollama := os.Getenv("PN_CONTRACTS_OLLAMA")
	if ollama == "" {
		t.Skip("measured when asked: PN_CONTRACTS_OLLAMA")
	}

	model := os.Getenv("PN_CONTRACTS_MODEL")
	between := &asIsAsked{model: model, only: os.Getenv("PN_CONTRACTS_GIVEN") != ""}
	at := between.in(t, ollama)

	runs := 1
	fmt.Sscan(os.Getenv("PN_CONTRACTS_RUNS"), &runs)

	score := map[string][3]int{}

	for _, lang := range []string{"bg", "en"} {
		b := contractsBrain(t, at, model, lang)

		for _, q := range contractQuestions {
			if q.lang != lang || !strings.Contains(q.ask, os.Getenv("PN_CONTRACTS_ASK")) {
				continue
			}

			for range runs {
				between.mu.Lock()
				between.sent = nil
				between.mu.Unlock()

				began := time.Now()

				// Nobody waits longer: no answer by then is a wrong one.
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
				reply, err := b.Chat(ctx, ChatRequest{Message: q.ask})

				cancel()

				if err != nil {
					t.Logf("NO ANSWER to %s: %v", q.ask, err)

					reply = ChatReply{}
				}

				s := score[lang+" "+q.about]
				s[2]++

				given, right := q.holds(between.given(q.ask)), q.right(reply.Reply)
				if given {
					s[0]++
				}

				if right {
					s[1]++
				}

				score[lang+" "+q.about] = s

				called := make([]string, 0, len(reply.Steps))
				for _, step := range reply.Steps {
					called = append(called, step.Tool)
				}

				t.Logf("given=%v right=%v %3.0fs tools=%v %s\n    %s", given, right, time.Since(began).Seconds(), called, q.ask,
					strings.ReplaceAll(strings.TrimSpace(reply.Reply), "\n", "\n    "))

				if !given && os.Getenv("PN_CONTRACTS_SHOW") != "" {
					t.Logf("GIVEN:\n%s", between.given(q.ask))
				}
			}
		}
	}

	if between.another != "" {
		t.Errorf("%s was asked, and not only %s", between.another, model)
	}

	var all [3]int

	for _, about := range []string{"bg срок", "bg сума", "bg страни", "en deadline", "en amount", "en parties"} {
		s := score[about]
		t.Logf("%-12s given %d, right %d, of %d", about, s[0], s[1], s[2])

		for i := range all {
			all[i] += s[i]
		}
	}

	t.Logf("%-12s given %d, right %d, of %d  (%s)", "ALL", all[0], all[1], all[2], model)
}

// contractsBrain is a brain that has read the contracts of one language the
// way the program reads a folder: the lines of each remembered, and every
// passage in the index with its vector.
func contractsBrain(t *testing.T, ollama, model, lang string) *Brain {
	t.Helper()

	ctx := context.Background()
	root := t.TempDir()

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	cfg := config.Default()
	cfg.Owner = "Alex"
	cfg.OllamaURL, cfg.OllamaModel, cfg.EmbedModel = ollama, model, "bge-m3"

	b := New(db, cfg, root, filepath.Join(root, "brain.sqlite"), slog.New(slog.NewTextHandler(io.Discard, nil)))

	t.Cleanup(b.Stop)
	endsWithItsWork(t, b)

	if _, err := terms.Accept(b.Root, terms.Version, lang, time.Now()); err != nil {
		t.Fatal(err)
	}

	folder := places.Knowledge(b.Root)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}

	found, _ := filepath.Glob(filepath.Join("testdata", "contracts", lang, "*.txt"))
	for _, path := range found {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(folder, filepath.Base(path)), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	roots, err := b.documentRoots()
	if err != nil || len(roots) != 1 {
		t.Fatalf("%d places (%v)", len(roots), err)
	}

	// Remembered: the lines of the contracts, as when their person says yes
	// to them. In the index: every document there, the program's own guides
	// in the same folder included, as on every computer.
	var docs []learning.Document

	for _, d := range roots[0].Documents {
		if d.Kind == "text" {
			docs = append(docs, d)
		}
	}

	if len(docs) != 3 {
		t.Fatalf("%d contracts", len(docs))
	}

	var seen learning.Observations
	for _, d := range docs {
		seen = append(seen, learning.Observation{Content: d.Sentence("Alex"), Source: d.Source()})
	}

	seen = append(seen, learning.ReadContents(ctx, learning.ContentsWanted(docs), "Alex")...)

	for _, o := range seen {
		vec, err := b.ollama.Embed(ctx, o.Content)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := b.DB.AddFactFrom("document", o.Content, o.Source, vec); err != nil {
			t.Fatal(err)
		}
	}

	for b.indexPassages(ctx) {
	}

	if left := b.passageIdx.left; left != 0 {
		t.Fatalf("%d documents not read into the index", left)
	}

	return b
}
