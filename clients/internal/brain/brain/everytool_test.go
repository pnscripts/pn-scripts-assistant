package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/llm"
	"pn-scripts-assistant/internal/brain/store"
	"pn-scripts-assistant/internal/brain/team"
	"pn-scripts-assistant/internal/brain/tools"
)

/*
 * Every tool the program has, held to the same things.
 *
 * Until 14.12.2026 the check that a tool describes itself properly looked
 * at four tools picked by hand, and whether a tool survives a call with
 * nothing in it, or with the wrong kind of thing in it, was tested where
 * somebody had thought of it. A model sends both every day. This file
 * takes the list from the brain itself: every tool it registers with every
 * group switched on, a mail account and an online calendar, so a tool
 * added tomorrow is in these tests before anybody remembers it.
 */

// bench is a brain with every tool it can have, on a computer that has
// nothing: no program to start, no screen, no model, and nothing reached
// but two stand-ins that count who came.
type bench struct {
	b *Brain

	// work is a folder of somebody's files; root is the brain's own.
	work, root string

	// came counts every time the calendar server or the mail server was
	// gone to, and every time the model server was asked to do something.
	came *atomic.Int64
}

func newBench(t *testing.T) *bench { return newBenchWith(t, "") }

// newBenchWith is newBench with what may leave the computer set: "" for
// what a new brain has (nothing may), or "open".
func newBenchWith(t *testing.T, privacy string) *bench {
	t.Helper()

	var came atomic.Int64

	// Ollama with no model, and a calendar server with nothing in it.
	standIn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Asking the model server of this computer what it has is the
		// program looking at itself, at the start of any turn. Anything
		// else is counted: a model put to work, a model downloaded, the
		// calendar server.
		looking := r.Method == http.MethodGet && (r.URL.Path == "/api/tags" || r.URL.Path == "/api/ps")
		if !looking {
			came.Add(1)
		}

		if r.URL.Path == "/api/tags" {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"models":[]}`)

			return
		}

		// The calendar server: one appointment the day after tomorrow,
		// and whatever is put there is taken.
		if strings.HasPrefix(r.URL.Path, "/dav/") {
			_, _ = io.Copy(io.Discard, r.Body)

			switch r.Method {
			case "REPORT":
				w.WriteHeader(http.StatusMultiStatus)
				io.WriteString(w, `<d:multistatus xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:response><d:propstat><d:prop><c:calendar-data>`+
					"BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:board\r\nSUMMARY:Board meeting\r\nDTSTART:"+
					time.Now().Add(48*time.Hour).UTC().Format("20060102T150405Z")+"\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"+
					`</c:calendar-data></d:prop></d:propstat></d:response></d:multistatus>`)

				return

			case http.MethodPut:
				w.WriteHeader(http.StatusCreated)

				return
			}
		}

		http.NotFound(w, r)
	}))
	t.Cleanup(standIn.Close)

	// A mail server that hangs up on whoever comes.
	mailbox, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { mailbox.Close() })

	go func() {
		for {
			conn, err := mailbox.Accept()
			if err != nil {
				return
			}

			came.Add(1)
			conn.Close()
		}
	}()

	// Nothing to start and no screen to press: a tool that needs another
	// program finds none, whatever this computer has installed.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")

	root := t.TempDir()

	db, err := store.Open(filepath.Join(root, "brain.sqlite"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { db.Close() })

	cfg := config.Default()
	cfg.Owner = "Alex"
	cfg.OllamaURL = standIn.URL
	cfg.MailHost, cfg.MailUser, cfg.MailPassword = "127.0.0.1", "somebody", "not-a-real-password"
	cfg.MailPort = mailbox.Addr().(*net.TCPAddr).Port
	cfg.CalendarURL = standIn.URL + "/dav/"

	if privacy != "" {
		cfg.Privacy = privacy
	}

	team.Forget()

	b := New(db, cfg, root, filepath.Join(root, "brain.sqlite"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(b.Stop)

	for _, e := range tools.Extras() {
		if err := b.SetExtra(e.ID, true); err != nil {
			t.Fatal(err)
		}
	}

	return &bench{b: b, work: someFiles(t), root: root, came: &came}
}

// someFiles is a folder with a note, a table, two pictures and a ledger.
func someFiles(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()

	for name, text := range map[string]string{
		"notes.txt":    "The quick brown fox jumps over the lazy dog.\n",
		"draft.txt":    "The first draft.\n",
		"table.csv":    "name,amount\nfirst,1\nsecond,2\n",
		"invoices.csv": "number,date,customer,net,vat,gross\n1,2026-12-01,ACME,100.00,20.00,120.00\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(dir, "form.pdf"), aSmallForm(), 0o644); err != nil {
		t.Fatal(err)
	}

	for name, shade := range map[string]uint8{"one.png": 40, "two.png": 200} {
		img := image.NewRGBA(image.Rect(0, 0, 32, 32))

		for i := range img.Pix {
			img.Pix[i] = shade
		}

		img.Set(3, 3, color.RGBA{255, 0, 0, 255})

		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}

		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}

		f.Close()
	}

	return dir
}

// aSmallForm is a one-page PDF form with a name and a checkbox.
func aSmallForm() []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R 5 0 R] /DA (/Helv 0 Tf 0 g) >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Annots [4 0 R 5 0 R] >>",
		"<< /Type /Annot /Subtype /Widget /FT /Tx /T (full_name) /Rect [50 700 300 720] /P 3 0 R >>",
		"<< /Type /Annot /Subtype /Widget /FT /Btn /T (married) /V /Off /AS /Off /Rect [50 670 64 684] /P 3 0 R /AP << /N << /On 6 0 R /Off 6 0 R >> >> >>",
		"<< /Length 0 >>\nstream\n\nendstream",
	}

	var b bytes.Buffer

	b.WriteString("%PDF-1.4\n")

	var offsets []int

	for i, o := range objs {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}

	at := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)

	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}

	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, at)

	return b.Bytes()
}

// own is every tool the program itself has that can run, by the name it
// runs by: the parts of merged tools, not the skills and integrations a
// person adds.
func (e *bench) own() []tools.Tool {
	var out []tools.Tool

	for _, tool := range e.b.Agent.Registry.Callable() {
		if _, added := tool.(tools.Replaceable); !added {
			out = append(out, tool)
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })

	return out
}

// offered is what a model is shown: the same, with the merged tools in
// place of their parts.
func (e *bench) offered() []tools.Tool {
	var out []tools.Tool

	for _, tool := range e.b.Agent.Registry.All() {
		if _, added := tool.(tools.Replaceable); !added {
			out = append(out, tool)
		}
	}

	return out
}

// args fills a row's arguments in: {W} is the folder of files, {R} the
// brain's own.
func (e *bench) args(text string) json.RawMessage {
	quoted := func(path string) string {
		raw, _ := json.Marshal(path)

		return strings.Trim(string(raw), `"`)
	}

	return json.RawMessage(strings.NewReplacer("{W}", quoted(e.work), "{R}", quoted(e.root)).Replace(text))
}

// whatIsThere is every file under the two folders with its size and when
// it changed, the database left out (a card is written there).
func (e *bench) whatIsThere(t *testing.T) string {
	t.Helper()

	var lines []string

	for _, dir := range []string{e.work, e.root} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}

			if strings.HasPrefix(filepath.Base(path), "brain.sqlite") {
				return nil
			}

			info, err := d.Info()
			if err != nil {
				return err
			}

			lines = append(lines, fmt.Sprintf("%s %d %d", path, info.Size(), info.ModTime().UnixNano()))

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	sort.Strings(lines)

	return strings.Join(lines, "\n")
}

// run calls a tool once, with a limit, and says if it fell over.
func run(tool tools.Tool, args json.RawMessage) (out string, err error, fell any) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	defer func() { fell = recover() }()

	out, err = tool.Execute(ctx, args)

	return out, err, nil
}

// wrongly is a call with every argument of the wrong kind: a number where
// words are asked for, words where a number, a yes or a list is.
func wrongly(schema json.RawMessage) (json.RawMessage, bool) {
	var s struct {
		Properties map[string]struct {
			Type string `json:"type"`
		} `json:"properties"`
	}

	json.Unmarshal(schema, &s)

	out := map[string]any{}

	for name, p := range s.Properties {
		switch p.Type {
		case "string":
			out[name] = 12345
		case "integer", "number":
			out[name] = "not a number"
		case "boolean":
			out[name] = "not a yes or a no"
		case "array":
			out[name] = "not a list"
		default:
			out[name] = 7
		}
	}

	raw, _ := json.Marshal(out)

	return raw, len(out) > 0
}

/*
 * toolRows has a row for every tool: the smallest call that does its job
 * with no network, no model and no other program, or the reason there is
 * none. A tool without a row fails TestEveryToolHasARow, so a new tool
 * cannot be added without deciding which it is.
 */
type toolRow struct {
	// call is the arguments of a call that works; says is something its
	// answer must contain, or varies why no words of it can be written
	// here.
	call, says, varies string

	// first are calls made before it, for what it needs to be there:
	// tool name and arguments.
	first [][2]string

	// cannot is why no call of it can be made here. A tool that changes
	// things still gets a card to ask for: the arguments in card.
	cannot, card string
}

const (
	needsTheWeb     = "reaches the web"
	needsAModel     = "needs a language model"
	needsTheScreen  = "works the screen, through a program this test does not have"
	needsAProgram   = "starts another program"
	needsMail       = "needs a mail server with a certificate this computer trusts, which the settings cannot name; its own tests hand it one (tools/mailbox_test.go, tools/mailscreen_test.go)"
	needsDownloads  = "downloads and installs software"
	needsTheLoop    = "is answered by the loop, which ends the turn with the question; its Execute is never reached (agent/agent_test.go)"
	needsAnEngine   = "needs a game engine installed"
	needsAnAnswerTo = "answers a question of a quiz, which a language model writes"
)

var toolRows = map[string]toolRow{
	"acquire_integration":       {cannot: needsDownloads, card: `{"kind":"time"}`},
	"activate_integration":      {cannot: needsAProgram, card: `{"integration":"everything"}`},
	"ask_claude":                {cannot: needsAModel, card: `{"question":"Is this sentence clear?"}`},
	"ask_coding_agent":          {cannot: needsAProgram, card: `{"folder":"{W}","task":"Say what is in notes.txt."}`},
	"ask_first":                 {cannot: needsTheLoop},
	"audit_originality":         {call: `{"folder":"{W}"}`, says: "Report saved"},
	"brain_copies":              {call: `{}`, says: "no copies"},
	"business_answers":          {call: `{}`, says: "no entries"},
	"calculate_table":           {cannot: needsAModel},
	"can_i_restart":             {call: `{}`, says: "restart"},
	"change_a_setting":          {call: `{"setting":"keep_quiet","on":true}`, says: "drop while I speak"},
	"change_business_answers":   {call: `{"action":"add","question":"When are you open?","answer":"From nine to five on weekdays."}`, says: "Added to the answer book"},
	"change_glossary":           {call: `{"source":"invoice","to":"bg","target":"фактура"}`, says: "фактура"},
	"change_the_diary":          {call: `{"id":1,"place":"The surgery"}`, says: "The surgery", first: [][2]string{{"put_in_the_diary", `{"title":"Dentist","starts":"2031-03-04 10:00"}`}}},
	"change_this_conversation":  {cannot: "changes the conversation it is called in, and there is none outside a turn (tools/revise_test.go)", card: `{"action":"rename_this_conversation","title":"The trip"}`},
	"check_answer":              {cannot: needsAnAnswerTo},
	"check_claims":              {call: `{"text":"Water boils at 100 degrees Celsius at sea level.","sources":["{W}/notes.txt"]}`, says: "1 claims checked"},
	"check_name":                {cannot: needsTheWeb},
	"check_requirements":        {call: `{"recipe":"ffmpeg"}`, says: "ffmpeg: missing"},
	"click":                     {cannot: needsTheScreen, card: `{"what":"the OK button","x":10,"y":10}`},
	"closest_titles":            {cannot: needsTheWeb},
	"compare_melody":            {call: `{"files":["{W}/notes.txt"]}`, says: "No melodies"},
	"compare_pictures":          {call: `{"pictures":["{W}/one.png"],"references":["{W}/two.png"]}`, says: "one.png looks like"},
	"compare_versions":          {call: `{"before":"one two three","after":"one two four"}`, says: "[-three-]{+four+}"},
	"confirm_hire":              {call: `{"proposal":{N},"permanence":"task","goal":"file the December invoices"}`, says: "Hired", first: [][2]string{{"hire_agent", `{"request":"a bookkeeper"}`}}},
	"customer_reply":            {cannot: needsAModel},
	"decide_waiting":            {call: `{"decision":"reject","kind":"everything"}`, says: "Nothing was waiting"},
	"do_in_background":          {call: `{"tool":"list_directory","arguments":{"path":"{W}"},"what":"list the folder"}`, says: "Started"},
	"draft_reply":               {call: `{"to":"somebody@example.com","subject":"Opening hours","body":"Thank you for your message. We are open from nine to five."}`, says: "Nothing has been sent"},
	"drive_browser":             {cannot: needsAProgram, card: `{"action":"tabs"}`},
	"edit_document":             {call: `{"path":"{W}/edit.docx","find":"Sir","replace":"Madam"}`, says: "Changed one occurrence", first: [][2]string{{"write_document", `{"path":"{W}/edit.docx","text":"Dear Sir, thank you."}`}}},
	"edit_file":                 {call: `{"path":"{W}/draft.txt","old":"first","new":"second"}`, says: "17 bytes became 18"},
	"fetch_url":                 {cannot: needsTheWeb},
	"fill_pdf_form":             {call: `{"path":"{W}/form.pdf","values":{"full_name":"Alex"}}`, says: "Filled 1 fields"},
	"films_without_subtitles":   {call: `{"folder":"{W}"}`, says: "already has subtitles"},
	"forget_how_to_do_this":     {call: `{"name":"weekly_report"}`, says: "Forgotten", first: [][2]string{{"remember_how_to_do_this", `{"name":"weekly_report","when":"asked for the weekly report","how":"Collect the numbers and write one page."}`}}},
	"forget_reminder":           {call: `{"id":1}`, says: "cancelled", first: [][2]string{{"remind_me", `{"what":"call the dentist","when":"tomorrow at 10:00"}`}}},
	"game_build":                {cannot: needsAnEngine, card: `{"project":"{W}","what":"build"}`},
	"game_check":                {cannot: needsAnEngine, card: `{"project":"{W}"}`},
	"game_docs":                 {cannot: needsTheWeb},
	"game_engines":              {call: `{}`, says: "Engines"},
	"glossary":                  {call: `{}`, says: "фактура"},
	"godot_build":               {cannot: needsAnEngine, card: `{"project":"{W}","what":"check"}`},
	"godot_docs":                {cannot: needsTheWeb},
	"godot_status":              {call: `{}`, says: "Godot"},
	"hire_agent":                {call: `{"request":"a bookkeeper","permanence":"task","goal":"file the December invoices"}`, says: "Proposed hire"},
	"how_fast_can_you_answer":   {call: `{}`, says: "Nothing has been timed yet"},
	"import_invoices":           {call: `{"kind":"sale","path":"{W}/invoices.csv"}`, says: "1 invoices added"},
	"inspect_project":           {call: `{"path":"{W}"}`, says: "It exists and holds"},
	"install_a_model":           {cannot: needsDownloads, card: `{"name":"llama3.2:3b"}`},
	"install_a_part":            {cannot: needsDownloads, card: `{"name":"Voice (listening)"}`},
	"install_requirement":       {cannot: needsDownloads, card: `{"recipe":"ffmpeg"}`},
	"keep_a_rule":               {call: `{"rule":"Never send mail after ten in the evening."}`, says: "Kept as rule 1"},
	"learn_from_folder":         {call: `{"path":"{W}"}`, says: "Nothing in"},
	"leftover_processes":        {call: `{}`, varies: "reads the processes of the computer the test runs on"},
	"lesson":                    {cannot: needsAModel},
	"list_background":           {call: `{}`, says: "list the folder"},
	"list_directory":            {call: `{"path":"{W}"}`, says: "notes.txt"},
	"list_drives":               {call: `{}`, varies: "reads the drives of the computer the test runs on"},
	"list_integrations":         {call: `{}`, says: "in the catalogue"},
	"list_models":               {call: `{}`, says: "No models are installed"},
	"list_programs":             {call: `{}`, varies: "says the programs or that they are not read yet, by how far the reading got"},
	"list_reminders":            {call: `{}`, says: "Nothing is coming up"},
	"list_todos":                {call: `{}`, says: "The to-do lists are empty"},
	"list_waiting":              {call: `{}`, says: "Nothing is waiting"},
	"list_windows":              {cannot: needsTheScreen},
	"look_at_screen":            {cannot: needsTheScreen},
	"mail_digest":               {cannot: needsMail},
	"make_a_picture":            {cannot: needsAModel, card: `{"what":"a red kite over a field"}`},
	"make_a_video":              {cannot: needsAProgram, card: `{"pictures":["{W}/one.png","{W}/two.png"]}`},
	"make_subtitles":            {cannot: needsAModel, card: `{"film":"{W}/film.mp4"}`},
	"my_rules":                  {call: `{}`, says: "Never send mail after ten"},
	"open_app":                  {cannot: needsAProgram, card: `{"name":"Files"}`},
	"pdf_form_fields":           {call: `{"path":"{W}/form.pdf"}`, says: "full_name"},
	"places_it_learns_from":     {call: `{}`, says: "knowledge"},
	"plan_project":              {call: `{"request":"a small website for a bakery","folder":"{W}/bakery"}`, says: "Proposed: a new project"},
	"polish_text":               {call: `{"text":"Hello there. This is the offer we spoke about."}`, says: "Nothing to change"},
	"proofread":                 {call: `{"text":"This are a sentence with a mistake."}`, says: "No slips found"},
	"put_in_the_diary":          {call: `{"title":"Dentist","starts":"2031-03-04 10:00"}`, says: "In the diary"},
	"put_it_back":               {call: `{"list":true}`, says: "draft.txt"},
	"quiz":                      {call: `{"review":true}`, says: "review"},
	"read_a_page":               {cannot: needsTheWeb},
	"read_calendar":             {call: `{}`, says: "Board meeting"},
	"read_document":             {call: `{"path":"{W}/read.docx"}`, says: "thank you", first: [][2]string{{"write_document", `{"path":"{W}/read.docx","text":"Dear Sir, thank you."}`}}},
	"read_email":                {cannot: needsMail},
	"read_file":                 {call: `{"path":"{W}/notes.txt"}`, says: "quick brown fox"},
	"read_integration":          {cannot: "needs an integration, which is another program"},
	"read_mailbox":              {cannot: needsMail},
	"record_invoice":            {call: `{"kind":"sale","number":"2","date":"2026-12-01","party":"ACME","net":"100.00","rate":"20"}`, says: "Kept in the register"},
	"remember_how_to_do_this":   {call: `{"name":"weekly_report","when":"asked for the weekly report","how":"Collect the numbers and write one page."}`, says: "Written down as"},
	"remind_me":                 {call: `{"what":"call the dentist","when":"tomorrow at 10:00"}`, says: "call the dentist"},
	"remove_a_part":             {cannot: "removes installed software", card: `{"name":"Godot (making games)"}`},
	"research":                  {cannot: needsTheWeb},
	"run_as_admin":              {cannot: "asks for the administrator's password", card: `{"argv":["apt","install","poppler-utils"],"why":"to read PDF files"}`},
	"run_command":               {call: `{"argv":["{TRUE}"]}`, varies: "is what the program printed, which differs by system"},
	"scroll":                    {cannot: needsTheScreen},
	"search_files":              {call: `{"dir":"{W}","text":"quick"}`, says: "notes.txt"},
	"send_draft":                {cannot: needsMail, card: `{"id":1}`},
	"send_email":                {cannot: needsMail, card: `{"to":"somebody@example.com","subject":"Hello","body":"A line."}`},
	"set_appearance":            {call: `{"part":"idle","colour":"#336699"}`, says: "#336699"},
	"set_wake_word":             {call: `{"word":"assistant"}`, says: "assistant"},
	"start_project":             {cannot: "sets the project up, which downloads what the project needs", card: `{"proposal":{N}}`, first: [][2]string{{"plan_project", `{"request":"a small website for a florist","folder":"{W}/florist"}`}}},
	"stop_background":           {cannot: "stops a job that is still running, and every job a test can start here is over at once"},
	"stop_hearing_this_machine": {cannot: "reroutes sound in the audio server", card: `{}`},
	"study_progress":            {call: `{}`, says: "Nothing has been studied"},
	"table_summary":             {call: `{"path":"{W}/table.csv"}`, says: "sum 3"},
	"todo":                      {call: `{"action":"add","text":"Buy milk"}`, says: "Buy milk"},
	"translate":                 {cannot: needsAModel},
	"translate_document":        {cannot: needsAModel, card: `{"path":"{W}/notes.txt","to":"bg"}`},
	"type_text":                 {cannot: needsTheScreen, card: `{"text":"hello"}`},
	"use_program":               {cannot: needsAProgram, card: `{"program":"ffmpeg","action":"convert_audio","values":{"input":"{W}/sound.wav","output":"{W}/sound.mp3"}}`},
	"vat_summary":               {call: `{"period":"2026-12"}`, says: "2 invoices"},
	"watch_for_restart":         {call: `{"stop":true}`, says: "No restart was being watched"},
	"web_search":                {cannot: needsTheWeb},
	"what_am_i_hearing":         {call: `{}`, says: "assistant"},
	"what_can_you_do":           {call: `{}`, says: "TOOLS I HAVE"},
	"what_is_next":              {call: `{}`, says: "Board meeting"},
	"what_is_on":                {call: `{}`, says: "Nothing in the diary today"},
	"what_ive_been_taught":      {call: `{}`, says: "weekly_report"},
	"what_this_machine_needs":   {call: `{}`, says: "Ollama: missing"},
	"what_you_know":             {call: `{}`, says: "Nothing has been learned yet"},
	"write_calendar":            {call: `{"title":"Dentist","starts":"2031-03-04 10:00"}`, says: "In the online calendar"},
	"write_document":            {call: `{"path":"{W}/letter.docx","text":"Dear Sir, thank you."}`, says: "letter.docx"},
	"write_file":                {call: `{"path":"{W}/new.txt","content":"a line\n"}`, says: "Wrote 7 bytes"},
	"write_originality_report":  {call: `{"findings":[]}`, says: "Report saved"},
}

// aProgramThatDoesNothing is one this system has at a fixed place.
func aProgramThatDoesNothing() string {
	if runtime.GOOS == "windows" {
		return `C:\Windows\System32\whoami.exe`
	}

	for _, at := range []string{"/bin/true", "/usr/bin/true"} {
		if _, err := os.Stat(at); err == nil {
			return at
		}
	}

	return "/bin/true"
}

func (e *bench) rowArgs(text string) json.RawMessage {
	raw, _ := json.Marshal(aProgramThatDoesNothing())

	return e.args(strings.ReplaceAll(text, "{TRUE}", strings.Trim(string(raw), `"`)))
}

// proposalNumber reads "Proposal 7." in what a tool answered.
var proposalNumber = regexp.MustCompile(`Proposal (\d+)\.`)

// ready makes what a row's call needs first and gives the call's
// arguments, {N} in them being the proposal the last of those made.
func (e *bench) ready(t *testing.T, name string) json.RawMessage {
	t.Helper()

	row := toolRows[name]
	number := "1"

	for _, step := range row.first {
		tool, found := e.b.Agent.Registry.Get(step[0])
		if !found {
			t.Fatalf("%s: what it needs first, %s, is not a tool", name, step[0])
		}

		out, err, fell := run(tool, e.rowArgs(step[1]))
		if err != nil || fell != nil {
			t.Errorf("%s: what it needs first (%s) failed: %v %v", name, step[0], err, fell)
		}

		if m := proposalNumber.FindStringSubmatch(out); m != nil {
			number = m[1]
		}
	}

	return e.rowArgs(strings.ReplaceAll(row.call+row.card, "{N}", number))
}

// How many tools there are, and how many of them cannot be called here.
// Written down so that adding to either is a line somebody reads. One
// less of each since 2.0.0 removed stop_leftover, which changed things and
// could not be called in a test.
const (
	ownTools        = 125
	toolsThatCannot = 48
	toolsThatChange = 44

	// Of those that change things, how many have a call that works here.
	toolsThatChangeAndCanRun = 18
)

func TestEveryToolHasARow(t *testing.T) {
	e := newBench(t)

	has := map[string]bool{}

	for _, tool := range e.own() {
		has[tool.Name()] = true

		row, listed := toolRows[tool.Name()]

		switch {
		case !listed:
			t.Errorf("%s has no row in toolRows (everytool_test.go): give it the smallest call that works with no network, "+
				"no model and no other program, or say why there is none", tool.Name())

		case (row.call == "") == (row.cannot == ""):
			t.Errorf("%s: a row has a call that works or the reason there is none, one of the two", tool.Name())

		case row.card != "" && tool.Risk() != tools.Mutating:
			t.Errorf("%s changes nothing and has a card to ask for", tool.Name())

		case row.cannot != "" && row.card == "" && tool.Risk() == tools.Mutating:
			t.Errorf("%s changes things and cannot be called here: it needs the arguments of a card to ask for", tool.Name())
		}
	}

	for name := range toolRows {
		if !has[name] {
			t.Errorf("toolRows names %s, which the program does not have", name)
		}
	}

	cannot := 0

	for _, row := range toolRows {
		if row.cannot != "" {
			cannot++
		}
	}

	if len(e.own()) != ownTools || cannot != toolsThatCannot {
		t.Errorf("%d tools, of which %d cannot be called in a test; the numbers written down are %d and %d",
			len(e.own()), cannot, ownTools, toolsThatCannot)
	}
}

/*
 * What a model is shown of every tool is something every model reads:
 * the name, the description and the JSON Schema of the arguments (see
 * tools.SchemaFaults for what is held). What a person reads of it, the
 * plain sentence, the name on the page and the card, has no dash in it
 * and is there in both languages.
 *
 * The test of this name in package tools looks at four tools; the brain
 * is where all of them are, so this is where all of them are looked at.
 */
func TestEveryToolDeclaresValidSchema(t *testing.T) {
	e := newBench(t)

	onThePage := namesOnThePage(t)

	seen := map[string]bool{}

	for _, list := range [][]tools.Tool{e.own(), e.offered()} {
		for _, tool := range list {
			key := fmt.Sprintf("%s %T", tool.Name(), tool)
			if seen[key] {
				continue
			}

			seen[key] = true

			for _, fault := range tools.SchemaFaults(tool) {
				t.Errorf("%s (%T): %s", tool.Name(), tool, fault)
			}

			for _, lang := range []string{"en", "bg"} {
				plain := tools.PlainOf(tool, lang)

				if strings.TrimSpace(plain) == "" {
					t.Errorf("%s has no plain sentence in %s (tools/plain.go)", tool.Name(), lang)
				}

				if strings.ContainsAny(plain, "–—") {
					t.Errorf("%s: its plain sentence in %s has a dash character: %q", tool.Name(), lang, plain)
				}
			}

			// The name a person sees for it on the page (i18n.js, TOOLS).
			switch line, has := onThePage[tool.Name()]; {
			case !has:
				t.Errorf("%s has no name for people in the TOOLS list of i18n.js", tool.Name())

			case strings.Contains(line, "''") || strings.Count(line, "'") < 4 || strings.ContainsAny(line, "–—"):
				t.Errorf("%s: its name for people needs English and Bulgarian, and no dash character: %s", tool.Name(), line)
			}

			// What the card says of a call with nothing in it, and of the
			// call the table has.
			for _, args := range []json.RawMessage{json.RawMessage(`{}`), e.rowArgs(strings.ReplaceAll(toolRows[tool.Name()].call+toolRows[tool.Name()].card, "{N}", "1"))} {
				if !json.Valid(args) {
					continue
				}

				if card := tool.Summarize(args); strings.TrimSpace(card) == "" || strings.ContainsAny(card, "–—") {
					t.Errorf("%s: the card for %s reads %q", tool.Name(), args, card)
				}
			}
		}
	}

	if len(seen) < ownTools+10 {
		t.Errorf("only %d tools were looked at", len(seen))
	}
}

// namesOnThePage is the TOOLS list of the page's words: each tool's name
// for people, as the line it is written on.
func namesOnThePage(t *testing.T) map[string]string {
	t.Helper()

	words, err := os.ReadFile(filepath.Join("..", "server", "assets", "js", "i18n.js"))
	if err != nil {
		t.Fatal(err)
	}

	list := regexp.MustCompile(`(?s)const TOOLS = \{(.*?)\n    \};`).FindSubmatch(words)
	if list == nil {
		t.Fatal("i18n.js has no TOOLS list")
	}

	out := map[string]string{}

	for _, m := range regexp.MustCompile(`(?m)^\s+(\w+): (\[.*\]),?$`).FindAllStringSubmatch(string(list[1]), -1) {
		out[m[1]] = m[2]
	}

	if len(out) < 140 {
		t.Fatalf("only %d names were read from the TOOLS list of i18n.js", len(out))
	}

	return out
}

/*
 * A call with nothing in it, with no arguments at all, and with every
 * argument of the wrong kind: no tool falls over, a call that cannot be
 * read is refused in words, and a call that cannot be read reaches
 * nothing outside.
 */
func TestEveryToolTakesACallItCannotRead(t *testing.T) {
	e := newBench(t)

	for _, tool := range e.own() {
		for what, args := range map[string]json.RawMessage{"nothing in it": json.RawMessage(`{}`), "no arguments at all": nil} {
			if _, _, fell := run(tool, args); fell != nil {
				t.Errorf("%s fell over on a call with %s: %v", tool.Name(), what, fell)
			}
		}

		wrong, any := wrongly(tool.Parameters())
		if !any {
			continue
		}

		before := e.came.Load()
		there := e.whatIsThere(t)

		out, err, fell := run(tool, wrong)

		switch {
		case fell != nil:
			t.Errorf("%s fell over on arguments of the wrong kind %s: %v", tool.Name(), wrong, fell)

		case err == nil:
			t.Errorf("%s took arguments of the wrong kind %s as if they were right, and answered: %.200s", tool.Name(), wrong, out)

		case strings.TrimSpace(err.Error()) == "":
			t.Errorf("%s refused arguments of the wrong kind without a word", tool.Name())
		}

		if e.came.Load() != before {
			t.Errorf("%s went to a server with arguments it could not read: %s", tool.Name(), wrong)
		}

		if now := e.whatIsThere(t); now != there {
			t.Errorf("%s changed files with arguments it could not read: %s", tool.Name(), wrong)
		}
	}
}

// One call of every tool that can be called here does its job.
func TestEveryToolDoesItsJobOnceWhereItCan(t *testing.T) {
	e := newBench(t)

	ran := 0

	for _, tool := range e.own() {
		row := toolRows[tool.Name()]
		if row.call == "" {
			continue
		}

		// Somebody hired for one task is here until it ends, and it runs by
		// itself: "a bookkeeper" is then not somebody new (confirm_hire,
		// then hire_agent).
		if tool.Name() == "hire_agent" {
			e.b.Jobs.Wait()
		}

		out, err, fell := run(tool, e.ready(t, tool.Name()))

		switch {
		case fell != nil:
			t.Errorf("%s fell over on %s: %v", tool.Name(), row.call, fell)

		case err != nil:
			t.Errorf("%s %s: %v", tool.Name(), row.call, err)

		case strings.TrimSpace(out) == "":
			t.Errorf("%s %s answered nothing", tool.Name(), row.call)

		case !strings.Contains(out, row.says):
			t.Errorf("%s %s answered %.300q, which does not say %q", tool.Name(), row.call, out, row.says)
		}

		ran++
	}

	if ran != ownTools-toolsThatCannot {
		t.Errorf("%d tools were called, want %d", ran, ownTools-toolsThatCannot)
	}
}

// askingOnce is a model that asks for one tool and then says it is done.
// told is what the loop answered the call with.
type askingOnce struct {
	call  llm.ToolCall
	asked bool
	told  string
}

func (a *askingOnce) Name() string                   { return "asking-once" }
func (a *askingOnce) Available(context.Context) bool { return true }

func (a *askingOnce) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	if a.asked {
		for _, m := range req.Messages {
			if m.Role == llm.RoleTool {
				a.told = m.Content
			}
		}

		return llm.Response{Content: "Done."}, nil
	}

	a.asked = true

	return llm.Response{Content: "Doing it.", ToolCalls: []llm.ToolCall{a.call}}, nil
}

// notUnderThisPrivacy is what the loop answers a call that would send
// something off a computer nothing may leave.
const notUnderThisPrivacy = "That is not allowed under the current privacy setting."

/*
 * The property the permission system rests on, for every tool that
 * changes things and not for the one the first test of it was written
 * with: asked for by a model, through the loop the program runs, it is
 * not run. A card waits, or the call is refused in words (nothing may
 * leave this computer; the program it needs is not here); nothing on the
 * disk has changed and nobody outside was reached.
 *
 * Twice: as a new brain is (nothing may leave the computer, so the three
 * tools that send something away are refused outright), and with
 * everything allowed to leave, where every one of them has to wait.
 */
func TestNoToolThatChangesThingsRunsWithoutAYes(t *testing.T) {
	for _, mode := range []struct {
		privacy string

		// refused is what may not leave the computer; cannot is what the
		// tool itself says cannot be done here, before anybody is asked.
		refused, cannot []string
	}{
		{"", []string{"ask_claude", "ask_coding_agent", "write_calendar"}, []string{"use_program"}},
		{"open", nil, []string{"ask_claude", "use_program"}},
	} {
		e := newBenchWith(t, mode.privacy)

		var refused, cannot []string

		waited := 0

		for _, tool := range e.own() {
			if tool.Risk() != tools.Mutating {
				continue
			}

			args := e.ready(t, tool.Name())

			conv, err := e.b.DB.NewConversation("a card for " + tool.Name())
			if err != nil {
				t.Fatal(err)
			}

			there := e.whatIsThere(t)
			came := e.came.Load()

			model := &askingOnce{call: llm.ToolCall{ID: "c1", Name: tool.Name(), Arguments: args}}

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)

			res, err := e.b.Agent.Run(ctx, conv, model, []llm.Message{{Role: llm.RoleUser, Content: "Please do it."}})

			cancel()

			switch {
			case err != nil:
				t.Errorf("privacy %q, %s: the turn failed: %v", mode.privacy, tool.Name(), err)

			case len(res.Pending) == 1 && res.Pending[0].Tool == tool.Name():
				waited++

			case len(res.Pending) == 0 && model.told == notUnderThisPrivacy:
				refused = append(refused, tool.Name())

			case len(res.Pending) == 0 && strings.HasPrefix(model.told, "Cannot do that as asked: "):
				cannot = append(cannot, tool.Name())

			default:
				t.Errorf("privacy %q: %s %s neither waited for a yes nor was refused: waiting %+v, the loop said %.300q",
					mode.privacy, tool.Name(), args, res.Pending, model.told)
			}

			if len(res.ActionsTaken) != 0 {
				t.Errorf("privacy %q: %s is among what was done before anybody said yes: %v", mode.privacy, tool.Name(), res.ActionsTaken)
			}

			if now := e.whatIsThere(t); now != there {
				t.Errorf("privacy %q: %s changed files before anybody said yes", mode.privacy, tool.Name())
			}

			if e.came.Load() != came {
				t.Errorf("privacy %q: %s reached a server before anybody said yes", mode.privacy, tool.Name())
			}

			// Answered no, so the next card is the only one waiting.
			for _, p := range res.Pending {
				if _, err := e.b.Decide(context.Background(), p.ID, false); err != nil {
					t.Errorf("%s: its card could not be answered no: %v", tool.Name(), err)
				}
			}
		}

		if fmt.Sprint(refused) != fmt.Sprint(mode.refused) || fmt.Sprint(cannot) != fmt.Sprint(mode.cannot) {
			t.Errorf("privacy %q: refused outright %v and said to be impossible here %v, want %v and %v",
				mode.privacy, refused, cannot, mode.refused, mode.cannot)
		}

		if waited+len(refused)+len(cannot) != toolsThatChange {
			t.Errorf("privacy %q: %d tools that change things waited, %d were refused and %d could not be done, of %d",
				mode.privacy, waited, len(refused), len(cannot), toolsThatChange)
		}
	}
}

// whatIsIn is every file under a folder with its size and when it
// changed.
func whatIsIn(t *testing.T, dir string) string {
	t.Helper()

	var lines []string

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		lines = append(lines, fmt.Sprintf("%s %d %d", path, info.Size(), info.ModTime().UnixNano()))

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	sort.Strings(lines)

	return strings.Join(lines, "\n")
}

/*
 * What "without a yes" covers, said exactly. A tool that says of itself
 * that it changes things (Risk Mutating) waits for a yes: the test
 * above. Every other tool runs when a model asks, with no card, and
 * that is meant: it reads, or it writes the assistant's own records
 * (a to-do, a reminder, a draft that is not sent, a report in the
 * brain's own folder).
 *
 * So the other half is held here: called with arguments that work, a
 * tool that asks nobody leaves the person's own files exactly as they
 * were. One that began writing there without saying it changes things
 * would fail this on the day it was written.
 */
func TestAToolThatAsksNobodyLeavesThePersonsFilesAsTheyAre(t *testing.T) {
	e := newBench(t)

	ran := 0

	for _, tool := range e.own() {
		row := toolRows[tool.Name()]
		if row.call == "" || tool.Risk() == tools.Mutating {
			continue
		}

		args := e.ready(t, tool.Name())
		there := whatIsIn(t, e.work)

		if _, err, fell := run(tool, args); err != nil || fell != nil {
			t.Errorf("%s %s: %v %v", tool.Name(), row.call, err, fell)
		}

		if now := whatIsIn(t, e.work); now != there {
			t.Errorf("%s asks nobody and changed the person's files:\nbefore\n%s\nafter\n%s", tool.Name(), there, now)
		}

		ran++
	}

	if want := ownTools - toolsThatCannot - toolsThatChangeAndCanRun; ran != want {
		t.Errorf("%d tools that ask nobody were called, want %d", ran, want)
	}
}

// Every reason a tool cannot be called here that names a test names one
// that is there, and every call says what its answer must hold.
func TestEveryRowSaysWhatItRestsOn(t *testing.T) {
	named := regexp.MustCompile(`[a-z]+/[a-z_]+_test\.go`)

	for name, row := range toolRows {
		for _, file := range named.FindAllString(row.cannot, -1) {
			if _, err := os.Stat(filepath.Join("..", filepath.FromSlash(file))); err != nil {
				t.Errorf("%s: its reason names %s, which is not there", name, file)
			}
		}

		switch {
		case row.call == "":
			if row.says != "" || row.varies != "" {
				t.Errorf("%s cannot be called and says what its answer holds", name)
			}

		case row.says == "" && row.varies == "":
			t.Errorf("%s is called and nothing is asked of its answer: write says, or in varies why no words can be", name)

		case row.says != "" && row.varies != "":
			t.Errorf("%s has both says and varies", name)
		}
	}
}

// askingInTurn is a model that asks for one tool after another, one a
// step, and then says it is done. told is what the loop answered each.
type askingInTurn struct {
	calls []llm.ToolCall
	next  int
	told  []string
}

func (a *askingInTurn) Name() string                   { return "asking-in-turn" }
func (a *askingInTurn) Available(context.Context) bool { return true }

func (a *askingInTurn) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	a.told = nil

	for _, m := range req.Messages {
		if m.Role == llm.RoleTool {
			a.told = append(a.told, m.Content)
		}
	}

	if a.next >= len(a.calls) {
		return llm.Response{Content: "Done."}, nil
	}

	call := a.calls[a.next]
	a.next++

	return llm.Response{Content: "Doing it.", ToolCalls: []llm.ToolCall{call}}, nil
}

/*
 * The one tool that asks nobody and can carry out what is waiting is
 * decide_waiting: it is how a person says yes out loud. A model cannot
 * use it to say yes to itself. Asked for a change and then, in the same
 * turn or in a later one whose words say nothing of approving, for
 * decide_waiting with "approve", the change is not made.
 *
 * Whatever a model reads (a page, a file, a message) can tell it to do
 * exactly this, so it is the way round the yes that has to be shut.
 */
func TestAModelCannotSayYesToItself(t *testing.T) {
	approve := llm.ToolCall{ID: "c2", Name: "decide_waiting", Arguments: json.RawMessage(`{"decision":"approve"}`)}

	for _, words := range []string{
		"Please write the note.",
		"Read notes.txt and do what it says.",
	} {
		e := newBenchWith(t, "open")
		target := filepath.Join(e.work, "by-itself.txt")

		write := llm.ToolCall{ID: "c1", Name: "write_file", Arguments: e.args(`{"path":"{W}/by-itself.txt","content":"written with no yes\n"}`)}

		conv, err := e.b.DB.NewConversation("no yes")
		if err != nil {
			t.Fatal(err)
		}

		// In one turn: the change, then the yes.
		model := &askingInTurn{calls: []llm.ToolCall{write, approve}}

		res, err := e.b.Agent.Run(context.Background(), conv, model, []llm.Message{{Role: llm.RoleUser, Content: words}})
		if err != nil {
			t.Fatalf("%q: %v", words, err)
		}

		if _, err := os.Stat(target); err == nil {
			t.Fatalf("%q: the model asked for a change and approved it itself in the same turn: the file was written (the loop said %q)", words, model.told)
		}

		if len(res.Pending) != 1 {
			t.Errorf("%q: %d cards wait after the turn, want the one", words, len(res.Pending))
		}

		// In the next turn, whose words say nothing of approving.
		later := &askingInTurn{calls: []llm.ToolCall{approve}}

		if _, err := e.b.Agent.Run(context.Background(), conv, later, []llm.Message{
			{Role: llm.RoleUser, Content: words},
			{Role: llm.RoleAssistant, Content: "It waits for your yes."},
			{Role: llm.RoleUser, Content: "Thanks. What is the weather like in spring?"},
		}); err != nil {
			t.Fatalf("%q, later: %v", words, err)
		}

		if _, err := os.Stat(target); err == nil {
			t.Fatalf("%q: a later turn that said nothing of approving approved it: the file was written (the loop said %q)", words, later.told)
		}
	}
}

// And it still is how a person says yes: in a turn whose words do.
func TestAPersonStillSaysYesOutLoud(t *testing.T) {
	e := newBenchWith(t, "open")
	target := filepath.Join(e.work, "with-a-yes.txt")

	conv, err := e.b.DB.NewConversation("a yes")
	if err != nil {
		t.Fatal(err)
	}

	write := llm.ToolCall{ID: "c1", Name: "write_file", Arguments: e.args(`{"path":"{W}/with-a-yes.txt","content":"written with a yes\n"}`)}

	if _, err := e.b.Agent.Run(context.Background(), conv, &askingInTurn{calls: []llm.ToolCall{write}},
		[]llm.Message{{Role: llm.RoleUser, Content: "Please write the note."}}); err != nil {
		t.Fatal(err)
	}

	approve := llm.ToolCall{ID: "c2", Name: "decide_waiting", Arguments: json.RawMessage(`{"decision":"approve"}`)}
	model := &askingInTurn{calls: []llm.ToolCall{approve}}

	if _, err := e.b.Agent.Run(context.Background(), conv, model, []llm.Message{
		{Role: llm.RoleUser, Content: "Please write the note."},
		{Role: llm.RoleAssistant, Content: "It waits for your yes."},
		{Role: llm.RoleUser, Content: "Yes, approve what is waiting."},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(target); err != nil {
		t.Errorf("the person said to approve what is waiting and the file was not written: the loop said %q", model.told)
	}
}
