package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/brain"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/brain/pair"
	"pn-scripts-assistant/internal/brain/pro"
	"pn-scripts-assistant/internal/brain/speech"
	"pn-scripts-assistant/internal/brain/tools"
)

// aPairedPhone pairs a phone that may talk and watch, and returns what
// sets its token on a request.
func aPairedPhone(t *testing.T, s *Server, can string) func(*http.Request) {
	t.Helper()

	code, _, err := s.paired.Offer(can)
	if err != nil {
		t.Fatal(err)
	}

	_, token, err := s.paired.Accept(code, "phone", "192.168.1.9")
	if err != nil {
		t.Fatal(err)
	}

	return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: TokenCookie, Value: token}) }
}

func saidBy(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()

	var out map[string]any

	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("status %d, not JSON: %s", w.Code, w.Body.String())
	}

	return out
}

// The window's key on a request from this computer.
func theWindow(r *http.Request) { r.Header.Set(DeskHeader, testDeskKey) }

/*
 * The certificate a phone is asked to trust exists only after the person
 * said so in the window, and what a phone is handed is the certificate,
 * never its key.
 */
func TestOnlyTheWindowMakesThisComputerAnAuthority(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Full)

	if w := tell(s, "GET", AuthorityPath, aPhone, "", nil); w.Code != http.StatusNotFound {
		t.Fatalf("before anybody asked there is a certificate to trust: %d", w.Code)
	}

	// Not a device, even one with every right.
	if w := tell(s, "POST", "/api/pair/app", aPhone, "", phone); w.Code != http.StatusForbidden {
		t.Errorf("a phone made the computer an authority: %d %s", w.Code, w.Body)
	}

	// Not a program on this computer without the window's key.
	w := tell(s, "POST", "/api/pair/app", "127.0.0.1:5555", "", nil)
	if w.Code != http.StatusForbidden || saidBy(t, w)["desk"] != "not the window" {
		t.Errorf("a program here made the computer an authority: %d %s", w.Code, w.Body)
	}

	if pair.HasAuthority(s.brain.Root) {
		t.Fatal("a refused request made the authority all the same")
	}

	w = tell(s, "POST", "/api/pair/app", "127.0.0.1:5555", "", theWindow)
	if w.Code != http.StatusOK {
		t.Fatalf("the window could not: %d %s", w.Code, w.Body)
	}

	made := saidBy(t, w)
	if made["ready"] != true || made["fingerprint"] == "" || made["certificate"] != AuthorityPath {
		t.Errorf("the window was told %v", made)
	}

	// A phone that is not paired yet fetches it too: it is how it comes
	// to trust the page it pairs on.
	w = tell(s, "GET", AuthorityPath, "192.168.1.77:4000", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("a phone is not handed the certificate: %d", w.Code)
	}

	if kind := w.Header().Get("Content-Type"); kind != "application/x-x509-ca-cert" {
		t.Errorf("handed over as %q, which a phone's installer does not open", kind)
	}

	if strings.Contains(w.Body.String(), "PRIVATE KEY") {
		t.Fatal("the authority's key was handed over")
	}

	block, _ := pem.Decode(w.Body.Bytes())
	if block == nil {
		t.Fatal("not a certificate")
	}

	authority, err := x509.ParseCertificate(block.Bytes)
	if err != nil || !authority.IsCA || len(authority.PermittedIPRanges) == 0 {
		t.Errorf("not the authority with its limits: %v", err)
	}

	// Asked again, the same one: the phone that trusts it stays trusted.
	again := saidBy(t, tell(s, "POST", "/api/pair/app", "127.0.0.1:5555", "", theWindow))
	if again["fingerprint"] != made["fingerprint"] {
		t.Error("asking twice made a second authority")
	}

	// And the page of the phone reads that it is there.
	hello := saidBy(t, tell(s, "GET", "/api/phone", aPhone, "", phone))
	if app, _ := hello["app"].(map[string]any); app["ready"] != true || app["fingerprint"] != made["fingerprint"] {
		t.Errorf("the phone's page was told %v", hello["app"])
	}
}

// What the page of a phone reads first says who it is, and the window's
// own page is told it is no device.
func TestAPageIsToldWhetherItIsAPhone(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Limited)

	hello := saidBy(t, tell(s, "GET", "/api/phone", aPhone, "", phone))

	device, _ := hello["device"].(map[string]any)
	if hello["here"] != false || device["name"] != "phone" || device["can"] != pair.Limited {
		t.Errorf("a phone was told %v", hello)
	}

	if pro, _ := hello["pro"].(map[string]any); pro["phone"] != false {
		t.Errorf("without Pro the phone was told %v", hello["pro"])
	}

	here := saidBy(t, tell(s, "GET", "/api/phone", "127.0.0.1:5555", "", nil))
	if here["here"] != true || here["device"] != nil {
		t.Errorf("the window was told %v", here)
	}

	// A stranger reads nothing.
	if w := tell(s, "GET", "/api/phone", "192.168.1.77:4000", "", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("a device that is not paired was answered: %d", w.Code)
	}
}

// aRecording is a WAV file with half a second of something in it.
func aRecording() []byte {
	var b bytes.Buffer

	samples := make([]byte, 16000)
	for i := range samples {
		samples[i] = byte(i * 7)
	}

	b.WriteString("RIFF")
	b.Write([]byte{0, 0, 0, 0})
	b.WriteString("WAVEfmt ")
	b.Write([]byte{16, 0, 0, 0, 1, 0, 1, 0, 0x80, 0x3E, 0, 0, 0, 0x7D, 0, 0, 2, 0, 16, 0})
	b.WriteString("data")
	b.Write([]byte{0x80, 0x3E, 0, 0})
	b.Write(samples)

	return b.Bytes()
}

// withARecogniser stands in for the recogniser: what it would say, and
// whether there is one.
func withARecogniser(t *testing.T, there bool, says string, fails error) (asked *int, files *[]string) {
	t.Helper()

	have, turn, level := haveRecogniser, transcribe, measure
	n, seen := 0, []string{}

	haveRecogniser = func() (bool, string) { return there, "no model for speech has been fetched" }
	transcribe = func(_ context.Context, wav string) (string, error) {
		n++
		seen = append(seen, wav)

		if _, err := os.Stat(wav); err != nil {
			t.Errorf("the recording was not there to read: %v", err)
		}

		return says, fails
	}
	measure = func(string) (speech.Level, error) { return speech.Level{}, nil }

	t.Cleanup(func() { haveRecogniser, transcribe, measure = have, turn, level })

	return &n, &seen
}

func hear(s *Server, phone func(*http.Request), body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/phone/heard", bytes.NewReader(body))
	r.RemoteAddr = aPhone
	r.Host = "192.168.1.4:8897"
	r.Header.Set("Content-Type", "audio/wav")
	r.Header.Set("Origin", "https://192.168.1.4:8897")
	phone(r)

	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)

	return w
}

/*
 * What is said into a phone comes back as text and starts nothing: no
 * message is written, no turn begins. The recording is gone afterwards.
 */
func TestWhatIsSaidIntoAPhoneComesBackAsText(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Limited)
	asked, files := withARecogniser(t, true, "  What do I have today?\n", nil)

	w := hear(s, phone, aRecording())
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}

	if got := saidBy(t, w); got["text"] != "What do I have today?" || got["silent"] != false {
		t.Errorf("came back as %v", got)
	}

	if *asked != 1 {
		t.Fatalf("the recogniser was asked %d times", *asked)
	}

	if _, err := os.Stat((*files)[0]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the recording was left on the disk: %v", err)
	}

	if strings.HasPrefix((*files)[0], s.brain.Root) {
		t.Error("the recording was written into the brain")
	}

	if c, _ := s.brain.DB.LatestConversation(); c != nil {
		t.Error("speaking into the phone started a conversation by itself")
	}
}

func TestWhatIsNotARecordingIsNotGivenToTheRecogniser(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Limited)
	asked, _ := withARecogniser(t, true, "words", nil)

	for name, body := range map[string][]byte{
		"a page":     []byte("<html><body>hello</body></html>"),
		"nothing":    {},
		"a header":   aRecording()[:44],
		"other RIFF": append([]byte("RIFF\x00\x00\x00\x00AVI "), make([]byte, 100)...),
	} {
		w := hear(s, phone, body)
		if w.Code != http.StatusBadRequest || saidBy(t, w)["why"] != "recording" {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}

	// A recording in another form than the phone's page writes: eight
	// minutes fit in the bytes of one when each sample is one byte at half
	// the rate, and the recogniser would be held for all of them.
	slow := aRecording()
	slow[24], slow[25] = 0x40, 0x1F // 8000 a second
	slow[34] = 8                    // 8 bits

	two := aRecording()
	two[22] = 2 // two channels

	other := aRecording()
	other[20] = 3 // not plain samples

	for name, body := range map[string][]byte{"8 kHz, 8 bits": slow, "two channels": two, "another encoding": other} {
		w := hear(s, phone, body)
		if w.Code != http.StatusBadRequest || saidBy(t, w)["why"] != "recording" {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}

	// A minute is a minute of sound, not a number of bytes: 70 seconds in
	// the phone's own form.
	minute := append(aRecording()[:44], make([]byte, 70*32000)...)
	if w := hear(s, phone, minute); w.Code != http.StatusRequestEntityTooLarge || saidBy(t, w)["why"] != "long" {
		t.Errorf("70 seconds: %d %s", w.Code, w.Body)
	}

	// Longer than it takes at once.
	long := append(aRecording(), make([]byte, mostSpokenBytes)...)
	if w := hear(s, phone, long); w.Code != http.StatusRequestEntityTooLarge || saidBy(t, w)["why"] != "long" {
		t.Errorf("a recording over the limit: %d %s", w.Code, w.Body)
	}

	if *asked != 0 {
		t.Errorf("the recogniser was given %d of them", *asked)
	}
}

func TestSpeakingIntoAPhoneSaysWhyItCannot(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Limited)

	// No recogniser on the computer.
	asked, _ := withARecogniser(t, false, "", nil)

	w := hear(s, phone, aRecording())
	if w.Code != http.StatusServiceUnavailable || saidBy(t, w)["why"] != "recogniser" || *asked != 0 {
		t.Errorf("with no recogniser: %d %s", w.Code, w.Body)
	}

	if hello := saidBy(t, tell(s, "GET", "/api/phone", aPhone, "", phone)); hello["speech"].(map[string]any)["ready"] != false {
		t.Errorf("the page was told speech is ready: %v", hello["speech"])
	}

	// The recogniser fails: said as a failure, with none of its words.
	withARecogniser(t, true, "", errors.New("whisper: /home/alex/models/secret.bin: no such file"))

	w = hear(s, phone, aRecording())
	if w.Code != http.StatusInternalServerError || saidBy(t, w)["why"] != "failed" || strings.Contains(w.Body.String(), "alex") {
		t.Errorf("a failing recogniser: %d %s", w.Code, w.Body)
	}

	// What it says of a room with nobody speaking is nothing said.
	withARecogniser(t, true, "Thanks for watching!", nil)

	if got := saidBy(t, hear(s, phone, aRecording())); got["text"] != "" || got["silent"] != true {
		t.Errorf("the room's noise came back as words: %v", got)
	}

	// Another recording while one is being written down waits its turn.
	withARecogniser(t, true, "words", nil)
	oneDictation.Lock()

	w = hear(s, phone, aRecording())

	oneDictation.Unlock()

	if w.Code != http.StatusTooManyRequests || saidBy(t, w)["why"] != "busy" {
		t.Errorf("two at once: %d %s", w.Code, w.Body)
	}
}

func handOver(s *Server, phone func(*http.Request), name string, body []byte) *httptest.ResponseRecorder {
	var form bytes.Buffer

	writer := multipart.NewWriter(&form)
	part, _ := writer.CreateFormFile("file", name)
	part.Write(body)
	writer.Close()

	r := httptest.NewRequest("POST", "/api/phone/file", &form)
	r.RemoteAddr = aPhone
	r.Host = "192.168.1.4:8897"
	r.Header.Set("Content-Type", writer.FormDataContentType())
	r.Header.Set("Origin", "https://192.168.1.4:8897")
	phone(r)

	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)

	return w
}

var aJPEG = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{0x11}, 600)...)

// A photo from a phone is kept in the brain and answered with where: that
// is what the page attaches to a message.
func TestAPhotoFromAPhoneIsKeptAndNamed(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Limited)

	w := handOver(s, phone, "Receipt.jpg", aJPEG)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}

	got := saidBy(t, w)
	want := filepath.Join(s.brain.Root, brain.FromPhoneFolder, "Receipt.jpg")

	if got["path"] != want || got["name"] != "Receipt.jpg" {
		t.Errorf("answered %v, want %s", got, want)
	}

	if kept, err := os.ReadFile(want); err != nil || !bytes.Equal(kept, aJPEG) {
		t.Errorf("not kept as handed over: %v", err)
	}

	// A page that calls itself a photo, and a program.
	for name, body := range map[string][]byte{
		"photo.jpg":   []byte("<html><script>fetch('/api/settings')</script></html>"),
		"program.exe": []byte("MZ\x90\x00"),
		"../up.sh":    []byte("#!/bin/sh"),
	} {
		w := handOver(s, phone, name, body)
		if w.Code != http.StatusUnsupportedMediaType || saidBy(t, w)["why"] != "kind" {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}

	entries, _ := os.ReadDir(filepath.Join(s.brain.Root, brain.FromPhoneFolder))
	if len(entries) != 1 {
		t.Errorf("%d files are kept, want the one photo", len(entries))
	}

	// From a page of another site, with the phone's cookie: refused before
	// anything is read.
	r := httptest.NewRequest("POST", "/api/phone/file", strings.NewReader("x"))
	r.RemoteAddr = aPhone
	r.Host = "192.168.1.4:8897"
	r.Header.Set("Origin", "https://evil.example")
	phone(r)

	out := httptest.NewRecorder()
	s.Handler().ServeHTTP(out, r)

	if out.Code != http.StatusForbidden {
		t.Errorf("a page of another site handed a file over: %d", out.Code)
	}

	// A stranger hands nothing over.
	if w := handOver(s, func(*http.Request) {}, "Receipt.jpg", aJPEG); w.Code != http.StatusUnauthorized {
		t.Errorf("a device that is not paired handed a file over: %d", w.Code)
	}
}

// What a phone asks while nobody looks at it: what waits, and the number
// of the newest answer. Never the words of an answer.
func TestThePhoneIsToldWhatWaitsAndNotWhatWasSaid(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Limited)

	news := saidBy(t, tell(s, "GET", "/api/phone/news", aPhone, "", phone))
	if list, _ := news["waiting"].([]any); list == nil || len(list) != 0 || news["answer"] != float64(0) {
		t.Fatalf("on an empty brain: %v", news)
	}

	id, err := s.brain.DB.NewConversation("A private matter")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.brain.DB.AddMessage(id, "user", "", "", "what is my bank balance"); err != nil {
		t.Fatal(err)
	}

	answer, err := s.brain.DB.AddMessage(id, "assistant", "", "", "It is 1234.56, the secret is tulip.")
	if err != nil {
		t.Fatal(err)
	}

	w := tell(s, "GET", "/api/phone/news", aPhone, "", phone)

	if news := saidBy(t, w); news["answer"] != float64(answer) {
		t.Errorf("the newest answer is %v, want %d", news["answer"], answer)
	}

	if strings.Contains(w.Body.String(), "tulip") || strings.Contains(w.Body.String(), "bank") || strings.Contains(w.Body.String(), "private") {
		t.Errorf("the words of the conversation are in what a locked phone would show: %s", w.Body)
	}

	// Something waits for a yes: the phone is told what, in the words of
	// the question itself (the guide says so), and not what it would send.
	asked, err := s.brain.DB.RecordInvocation(id, "send_mail", `{"to":"anna@example.com","body":"the secret is tulip"}`,
		"Send the mail to Anna?", string(tools.Mutating))
	if err != nil {
		t.Fatal(err)
	}

	w = tell(s, "GET", "/api/phone/news", aPhone, "", phone)

	list, _ := saidBy(t, w)["waiting"].([]any)
	if len(list) != 1 {
		t.Fatalf("what waits: %s", w.Body)
	}

	if card := list[0].(map[string]any); card["id"] != float64(asked) || card["summary"] != "Send the mail to Anna?" {
		t.Errorf("the card: %v", card)
	}

	if strings.Contains(w.Body.String(), "tulip") || strings.Contains(w.Body.String(), "anna@example.com") {
		t.Errorf("what would be sent is in what a locked phone would show: %s", w.Body)
	}
}

// The manifest and the worker are served as what a browser takes them
// for, and the worker keeps nothing of the brain.
func TestTheAppFilesAreServedAsABrowserReadsThem(t *testing.T) {
	s := plain(t, config.ReachNetwork)

	for path, kind := range map[string]string{
		"/manifest.webmanifest":       "application/manifest+json",
		"/sw.js":                      "javascript",
		"/offline.html":               "text/html",
		"/js/offline.js":              "javascript",
		"/js/companion-tick.js":       "javascript",
		"/icons/app-192.png":          "image/png",
		"/icons/app-512.png":          "image/png",
		"/icons/app-maskable-512.png": "image/png",
	} {
		// A phone that is not paired yet loads them too: the page that
		// takes the code is the same page.
		w := tell(s, "GET", path, "192.168.1.77:4000", "", nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), kind) {
			t.Errorf("%s: %d as %q", path, w.Code, w.Header().Get("Content-Type"))
		}
	}

	var manifest struct {
		Name    string `json:"name"`
		Start   string `json:"start_url"`
		Scope   string `json:"scope"`
		Display string `json:"display"`
		Icons   []struct{ Src, Sizes, Purpose string }
	}

	raw, _ := assets.ReadFile("assets/manifest.webmanifest")
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}

	if manifest.Name != "PN Scripts Assistant" || manifest.Start != "/" || manifest.Scope != "/" || manifest.Display != "standalone" {
		t.Errorf("the manifest says %+v", manifest)
	}

	sizes := map[string]bool{}

	for _, icon := range manifest.Icons {
		sizes[icon.Sizes+" "+icon.Purpose] = true

		if a := assetAt(strings.TrimPrefix(icon.Src, "/")); a == nil {
			t.Errorf("the manifest names %s, which is not there", icon.Src)
		}
	}

	// What a browser asks of an app it installs.
	for _, want := range []string{"192x192 any", "512x512 any", "512x512 maskable"} {
		if !sizes[want] {
			t.Errorf("no icon %s", want)
		}
	}

	worker, _ := assets.ReadFile("assets/sw.js")

	// It answers only a page being opened and the files it kept for the
	// out-of-reach page, and keeps no answer of the program: the brain is
	// sealed on the computer, a phone's cache is not.
	if !strings.Contains(string(worker), "request.mode !== 'navigate'") || !strings.Contains(string(worker), "SHELL.includes(url.pathname)") {
		t.Error("the worker answers more than a page being opened and its own kept files")
	}

	for _, kept := range []string{"/api/", "cache.put", "'/'"} {
		if strings.Contains(strings.SplitN(string(worker), "self.addEventListener('notificationclick'", 2)[0], kept) {
			t.Errorf("the worker keeps or names %q", kept)
		}
	}

	// Every file it keeps at install is there, or installing it fails.
	shell := strings.SplitN(strings.SplitN(string(worker), "const SHELL = [", 2)[1], "]", 2)[0]
	for _, name := range strings.Split(shell, ",") {
		name = strings.Trim(strings.TrimSpace(name), "'")

		if assetAt(strings.TrimPrefix(name, "/")) == nil {
			t.Errorf("the worker keeps %s, which is not there", name)
		}
	}
}

// withPro makes Pro active on a test's server, through a stand-in for Freemius.
func withPro(t *testing.T, s *Server) {
	t.Helper()

	standIn := &proStandIn{}
	api := httptest.NewServer(standIn)
	t.Cleanup(api.Close)

	k := &pro.Keeper{
		Path:    filepath.Join(t.TempDir(), pro.FileName),
		Client:  &pro.Client{Base: api.URL, HTTP: &http.Client{Timeout: 5 * time.Second}},
		Machine: "0123456789abcdef0123456789abcdef",
	}

	if st, err := k.Activate(context.Background(), proTestKey); err != nil || !st.Pro {
		t.Fatalf("Pro was not activated: %v %+v", err, st)
	}

	s.brain.Pro = k
}

/*
 * Notes written on a phone away from home (Pro) reach the list once: not
 * before Pro, not from the computer itself, not twice when the phone asks
 * again, and nothing empty or endless.
 */
func TestNotesFromAPhoneReachTheListOnceAndOnlyWithPro(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Limited)

	notes := `{"notes":[{"id":"a1","text":"  Call the plumber  "},{"id":"a2","text":"Buy milk"},{"id":"a3","text":"   "},{"id":"","text":"no name"},{"id":"a2","text":"Buy milk"}]}`

	open := func() []string {
		list, err := s.brain.DB.Todos("", false)
		if err != nil {
			t.Fatal(err)
		}

		var texts []string
		for _, item := range list {
			texts = append(texts, item.Text)
		}

		sort.Strings(texts)

		return texts
	}

	// Before Pro: refused in a word the page knows, and nothing on the list.
	w := tell(s, "POST", "/api/phone/notes", aPhone, notes, phone)
	if out := saidBy(t, w); w.Code != http.StatusBadRequest || out["why"] != "pro" {
		t.Fatalf("notes without Pro: %d %v", w.Code, out)
	}

	if got := open(); len(got) != 0 {
		t.Fatalf("refused notes are on the list: %v", got)
	}

	if out := saidBy(t, tell(s, "GET", "/api/phone", aPhone, "", phone)); out["pro"].(map[string]any)["phone"] != false {
		t.Errorf("the phone is told Pro is on before it is: %v", out)
	}

	withPro(t, s)

	if out := saidBy(t, tell(s, "GET", "/api/phone", aPhone, "", phone)); out["pro"].(map[string]any)["phone"] != true {
		t.Errorf("the phone is not told Pro is on: %v", out)
	}

	// The computer's own window has no notes to hand over.
	if w := tell(s, "POST", "/api/phone/notes", "127.0.0.1:5000", notes, theWindow); w.Code != http.StatusBadRequest {
		t.Errorf("notes from the computer itself: %d", w.Code)
	}

	w = tell(s, "POST", "/api/phone/notes", aPhone, notes, phone)
	out := saidBy(t, w)

	kept, _ := out["kept"].([]any)
	if w.Code != http.StatusOK || len(kept) != 2 || kept[0] != "a1" || kept[1] != "a2" {
		t.Fatalf("notes with Pro: %d %v", w.Code, out)
	}

	if got := open(); len(got) != 2 || got[0] != "Buy milk" || got[1] != "Call the plumber" {
		t.Fatalf("on the list: %v", got)
	}

	// The phone did not hear the answer and sends them again, with a new one.
	again := `{"notes":[{"id":"a1","text":"Call the plumber"},{"id":"a2","text":"Buy milk"},{"id":"b1","text":"` + strings.Repeat("я", 2500) + `"}]}`

	w = tell(s, "POST", "/api/phone/notes", aPhone, again, phone)
	if kept, _ := saidBy(t, w)["kept"].([]any); w.Code != http.StatusOK || len(kept) != 3 {
		t.Fatalf("sent again: %d %s", w.Code, w.Body.String())
	}

	got := open()
	if len(got) != 3 {
		t.Fatalf("a note sent twice is on the list twice: %d items", len(got))
	}

	if long := []rune(got[2]); len(long) != 2000 {
		t.Errorf("an endless note was kept at %d letters", len(long))
	}

	// More at once than a phone keeps.
	var many strings.Builder

	many.WriteString(`{"notes":[`)

	for i := 0; i < 51; i++ {
		if i > 0 {
			many.WriteString(",")
		}

		fmt.Fprintf(&many, `{"id":"m%d","text":"note"}`, i)
	}

	many.WriteString(`]}`)

	if w := tell(s, "POST", "/api/phone/notes", aPhone, many.String(), phone); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("51 notes at once: %d", w.Code)
	}

	if got := open(); len(got) != 3 {
		t.Errorf("after the refused batch: %d items", len(got))
	}

	// A phone, or a page open on it, cannot fill the list without end:
	// so many an hour, and then it is told to wait and keeps its notes.
	batch := func(of string) string {
		var b strings.Builder

		b.WriteString(`{"notes":[`)

		for i := 0; i < 50; i++ {
			if i > 0 {
				b.WriteString(",")
			}

			fmt.Fprintf(&b, `{"id":"%s%d","text":"note"}`, of, i)
		}

		b.WriteString(`]}`)

		return b.String()
	}

	for _, of := range []string{"p", "q", "r"} {
		if w := tell(s, "POST", "/api/phone/notes", aPhone, batch(of), phone); w.Code != http.StatusOK {
			t.Fatalf("batch %s: %d %s", of, w.Code, w.Body)
		}
	}

	w = tell(s, "POST", "/api/phone/notes", aPhone, batch("s"), phone)
	if w.Code != http.StatusTooManyRequests || saidBy(t, w)["why"] != "many" {
		t.Errorf("more than an hour's notes: %d %s", w.Code, w.Body)
	}

	if got := open(); len(got) != 153 {
		t.Errorf("on the list after the flood: %d items, want 153", len(got))
	}

	// Notes it already has are still answered for: the phone lets go of them.
	if w := tell(s, "POST", "/api/phone/notes", aPhone, batch("p"), phone); w.Code != http.StatusOK {
		t.Errorf("notes it already has, asked again: %d %s", w.Code, w.Body)
	}
}

/*
 * A phone that installed the app takes new out-of-reach files only when
 * the worker's own file changes. So the name the worker keeps them under
 * carries their hash: change one of them and this says what to write.
 */
func TestTheWorkerKeepsItsFilesUnderTheirOwnHash(t *testing.T) {
	worker, err := assets.ReadFile("assets/sw.js")
	if err != nil {
		t.Fatal(err)
	}

	list := regexp.MustCompile(`const SHELL = \[([^\]]+)\];`).FindSubmatch(worker)
	name := regexp.MustCompile(`const KEPT = '([^']+)';`).FindSubmatch(worker)

	if list == nil || name == nil {
		t.Fatal("the worker no longer says what it keeps, or under which name")
	}

	sum := sha256.New()
	kept := 0

	for _, quoted := range strings.Split(string(list[1]), ",") {
		path := strings.Trim(strings.TrimSpace(quoted), "'")

		raw, err := assets.ReadFile("assets" + path)
		if err != nil {
			t.Fatalf("the worker keeps %s, which is not a file of the interface: %v", path, err)
		}

		fmt.Fprintf(sum, "%s %d\n", path, len(raw))
		sum.Write(raw)

		kept++
	}

	if kept < 2 {
		t.Fatalf("the worker keeps %d files", kept)
	}

	if want := "pn-assistant-shell-" + hex.EncodeToString(sum.Sum(nil))[:8]; string(name[1]) != want {
		t.Errorf("a kept file changed: write const KEPT = '%s'; in sw.js (it says '%s'), or phones keep the old files", want, name[1])
	}

	if !bytes.Contains(worker, []byte("cache: 'reload'")) {
		t.Error("the worker may fill its cache from what the browser kept of an older version")
	}
}

// The hour's notes are counted as they are put on the list, so many
// requests at once do not each see an empty count.
func TestAPhonesNotesAtOnceStayWithinTheHour(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Limited)

	withPro(t, s)

	// The program builds its handler once, at its start, before anybody
	// asks: so does the test, before many ask at once.
	s.Handler()

	var wg sync.WaitGroup

	for r := 0; r < 12; r++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			var b strings.Builder

			b.WriteString(`{"notes":[`)

			for i := 0; i < 50; i++ {
				if i > 0 {
					b.WriteString(",")
				}

				fmt.Fprintf(&b, `{"id":"r%d-%d","text":"note"}`, r, i)
			}

			b.WriteString(`]}`)

			tell(s, "POST", "/api/phone/notes", aPhone, b.String(), phone)
		}()
	}

	wg.Wait()

	list, err := s.brain.DB.Todos("", false)
	if err != nil {
		t.Fatal(err)
	}

	if len(list) != mostPhoneNotesAnHour {
		t.Errorf("%d notes on the list from one phone in one hour, want %d", len(list), mostPhoneNotesAnHour)
	}
}

// An authority whose key cannot be read is said so to the window, is not
// replaced by a press of Set up, and is started over only when the
// person says so.
func TestAnUnreadableAuthorityIsStartedOverOnlyWhenTheWindowSaysSo(t *testing.T) {
	s := plain(t, config.ReachNetwork)

	made := saidBy(t, tell(s, "POST", "/api/pair/app", "127.0.0.1:5555", "", theWindow))
	if made["ready"] != true || made["unreadable"] != false {
		t.Fatalf("the window was told %v", made)
	}

	if err := os.Remove(filepath.Join(s.brain.Root, "network-authority.key")); err != nil {
		t.Fatal(err)
	}

	view := saidBy(t, tell(s, "GET", "/api/phone", "127.0.0.1:5555", "", nil))["app"].(map[string]any)
	if view["ready"] != false || view["unreadable"] != true {
		t.Errorf("the page is told %v, want not ready and unreadable", view)
	}

	w := tell(s, "POST", "/api/pair/app", "127.0.0.1:5555", "", theWindow)
	if w.Code != http.StatusConflict || saidBy(t, w)["why"] != "unreadable" {
		t.Fatalf("a press of Set up over an unreadable authority: %d %s", w.Code, w.Body)
	}

	w = tell(s, "POST", "/api/pair/app", "127.0.0.1:5555", `{"again":true}`, theWindow)
	if w.Code != http.StatusOK {
		t.Fatalf("starting over: %d %s", w.Code, w.Body)
	}

	again := saidBy(t, w)
	if again["ready"] != true || again["unreadable"] != false || again["fingerprint"] == made["fingerprint"] {
		t.Errorf("after starting over the window was told %v (before: %v)", again, made["fingerprint"])
	}
}

// sendingSlowly posts one photo to the server over a real connection, as
// a paired phone, in pieces with a wait between them; with stall, it
// stops after the first piece and sends nothing more.
func sendingSlowly(t *testing.T, s *Server, phone func(*http.Request), pieces int, wait time.Duration, stall bool) (*http.Response, map[string]any) {
	t.Helper()

	program := s.Handler()

	asPhone := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "192.168.1.9:4000"
		r.Host = "192.168.1.4:8897"
		program.ServeHTTP(w, r)
	})

	served := httptest.NewServer(asPhone)
	t.Cleanup(served.Close)

	var form bytes.Buffer

	parts := multipart.NewWriter(&form)

	file, err := parts.CreateFormFile("file", "slow.jpg")
	if err != nil {
		t.Fatal(err)
	}

	file.Write(append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{0x11}, 6000)...))
	parts.Close()

	whole := form.Bytes()
	out, in := io.Pipe()
	let := make(chan struct{})

	go func() {
		defer in.Close()

		size := len(whole) / pieces

		for i := 0; i < pieces; i++ {
			end := (i + 1) * size
			if i == pieces-1 {
				end = len(whole)
			}

			if _, err := in.Write(whole[i*size : end]); err != nil {
				return
			}

			if stall {
				<-let

				return
			}

			time.Sleep(wait)
		}
	}()

	r, err := http.NewRequest("POST", served.URL+"/api/phone/file", out)
	if err != nil {
		t.Fatal(err)
	}

	r.Header.Set("Content-Type", parts.FormDataContentType())
	r.ContentLength = int64(len(whole))
	phone(r)

	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(r)
	close(let)

	if err != nil {
		t.Fatalf("no answer: %v", err)
	}

	defer res.Body.Close()

	var said map[string]any

	json.NewDecoder(res.Body).Decode(&said)

	return res, said
}

// The limit is on a phone's silence, not on how long the whole file
// takes: a slow connection that keeps sending is waited for, and a phone
// that stopped in the middle is given up on and told.
func TestAFileIsWaitedForWhileItKeepsComing(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Limited)

	was := mostPhoneSilence
	mostPhoneSilence = 1500 * time.Millisecond

	t.Cleanup(func() { mostPhoneSilence = was })

	// Longer than the silence in all, and never silent for a tenth of it
	// (the margin is for a crowded machine under the race detector).
	res, said := sendingSlowly(t, s, phone, 12, 150*time.Millisecond, false)
	if res.StatusCode != http.StatusOK || said["name"] != "slow.jpg" {
		t.Errorf("a slow file that kept coming: %d %v", res.StatusCode, said)
	}

	began := time.Now()

	res, said = sendingSlowly(t, s, phone, 4, 0, true)
	if res.StatusCode != http.StatusRequestTimeout || said["why"] != "slow" {
		t.Errorf("a file that stopped arriving: %d %v", res.StatusCode, said)
	}

	if took := time.Since(began); took > 6*time.Second {
		t.Errorf("it waited %s for a phone that sends nothing", took)
	}

	left, _ := os.ReadDir(filepath.Join(s.brain.Root, brain.FromPhoneFolder))
	if len(left) != 1 {
		t.Errorf("%d entries in the folder, want only the file that arrived", len(left))
	}
}

// A refusal that needs nothing of what the phone sends is not held back
// by a phone that sends nothing: the server reads what is left of a
// request before it answers, and that wait has the same limit.
func TestARefusalDoesNotWaitForASilentPhone(t *testing.T) {
	s := plain(t, config.ReachNetwork)
	phone := aPairedPhone(t, s, pair.Limited)

	was, had := mostPhoneSilence, haveRecogniser
	mostPhoneSilence = 300 * time.Millisecond
	haveRecogniser = func() (bool, string) { return false, "no model in this test" }

	t.Cleanup(func() { mostPhoneSilence, haveRecogniser = was, had })

	program := s.Handler()

	served := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "192.168.1.9:4000"
		r.Host = "192.168.1.4:8897"
		program.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		// A connection the server still waits on would hold Close for ever.
		served.CloseClientConnections()
		served.Close()
	})

	for _, c := range []struct {
		path, kind string
		want       int
	}{
		{"/api/phone/heard", "audio/wav", http.StatusServiceUnavailable},
		{"/api/phone/file", "text/plain", http.StatusBadRequest},
	} {
		// It says a thousand bytes are coming and sends none.
		out, in := io.Pipe()

		r, err := http.NewRequest("POST", served.URL+c.path, out)
		if err != nil {
			t.Fatal(err)
		}

		r.Header.Set("Content-Type", c.kind)
		r.ContentLength = 1000
		phone(r)

		began := time.Now()
		res, err := (&http.Client{Timeout: 4 * time.Second}).Do(r)
		in.Close()

		if err != nil {
			t.Errorf("%s: no answer while the phone was silent: %v", c.path, err)

			continue
		}

		res.Body.Close()

		if res.StatusCode != c.want || time.Since(began) > 3*time.Second {
			t.Errorf("%s: %d after %s, want %d soon", c.path, res.StatusCode, time.Since(began), c.want)
		}
	}
}
