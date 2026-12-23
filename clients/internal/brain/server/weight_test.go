package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/compressed"
	"regexp"
	"strings"
	"testing"
)

/*
 * What the page weighs, and how it is sent.
 *
 * The page is one document that loads every script it has before the first
 * click: 72 and the scene's modules, 1.9 MB, beside a third of a megabyte of markup and as
 * much again of styles. That is a deliberate shape (one binary, no build
 * step), and it has a cost that only ever grows unless somebody is told
 * when it does. So each part has a budget here, and the three things that
 * make the weight cheaper to carry are held: text is sent compressed to
 * whoever reads that, a script is asked for by an address that changes
 * when the script does and may then be kept without asking, and nothing
 * kept that way can be the script of another version of the program.
 */

// weightBudgets is every budget, in one table. Measured on 14.12.2026, with
// room for about three in a hundred more. On 15.12.2026 the three faces of
// the boards (package fonts: three addresses, 146 620 bytes that gzip cannot
// make smaller) joined what the first screen fetches, by the owner's choice
// („Изтегли и вгради“): the count of addresses and both first-screen sizes
// are measured again with them, with the same room of three in a hundred.
// On 19.12.2026 (1.7.0) the phone as an app joined: its script is needed
// before the first click on a phone (the microphone, the camera, the
// worker), its words are in both languages, and its icons, worker and
// out-of-reach page are compiled in. The five rows it passed are measured
// again on that day, with less room than before (about one in a hundred);
// the others keep their measure of 14.12.2026.
// On 19.12.2026 (2.0.0) the Business page joined, and is NOT among what is
// loaded before the first click: its script, its words and its styles are
// asked for when the page is first opened (askedLater, shell.js), so a
// computer in no office pays nothing for them at the start. They have a row
// of their own, and they are compiled in, so the last row is measured again
// with them. What every page needs at once did grow: the cards and the
// pages that say what an office decides ("waits for ... in your office",
// "off, by your office", private by the office) are words and a few lines
// of script on the first screen, about 13 000 bytes, and the row of every
// script loaded at the start is measured again with them. Both rows keep
// about one in a hundred of room.
// Later on 19.12.2026 the row of the Business page is measured again: the
// notice before joining and the approval rules now say that the card of an
// action that waits for an approval is written to the office folder (two
// sentences in both languages), a seat away from the window is told its
// own waiting actions and the requests that wait for it in two lines, not
// one, and the log says a tool's line in the page's language. About 4 000
// bytes, asked for only when the page is opened; one in a hundred of room.
// After the review of 2.0.0 (19.12.2026) it is measured once more: nine new
// fixed reasons in both languages (a request to join that was swapped, a
// seat under another key, a folder that is not empty, the office's file
// gone, a reserved skill name, an older copy, a clash of names, a log that
// was cut, a test key that is too long), the card of a seat whose file is
// gone with its two ways on, joining again, a request that says it was cut,
// when a seat last wrote, a file on its way and a seat's own fingerprint
// while it waits. About 13 000 bytes, asked for only when the page is
// opened; one in a hundred of room.
// After the second review (20.12.2026) the Business page is measured again:
// two new fixed reasons (a folder that became a link elsewhere, the number
// of a removed seat), the line that tells the administrator to compare a
// joiner's fingerprint, the cut mark and the program's sentence of a
// request said in the page's language, a note field that grows, the rules
// of a seat whose file is gone under their label. About 5 100 bytes, asked
// for only when the page is opened. And i18n.js carries one more heading
// ("Waits for your office"), which the conversation's cards need before
// any page is opened: 75 bytes.
// In 2.0.2 (23.12.2026) i18n.js and the whole are measured again: six
// sentences of what a capability can send were missing in Bulgarian (the
// Permissions screen showed them in English), a playbook is named in the
// page's language wherever a tool is, mail says whose server in Bulgarian,
// and the Permissions screen names a skill by its Bulgarian heading. About
// 1 500 bytes in i18n.js and 600 in permissions.js, all needed before the
// screen is opened from the menu; one in a hundred of room, as the other
// rows have (i18n.js had under a tenth of that left).
var weightBudgets = []struct {
	what     string
	measured int // on 14.12.2026, or on the later day the comment above names
	most     int
	now      func(t *testing.T) int
}{
	{"index.html, bytes", 331_677, 341_000, func(t *testing.T) int { return sizeOf(t, "index.html") }},
	{"css/console.css, bytes", 376_634, 388_000, func(t *testing.T) int { return sizeOf(t, "css/console.css") }},
	{"js/i18n.js, bytes", 658_563, 665_000, func(t *testing.T) int { return sizeOf(t, "js/i18n.js") }},
	{"every script under js/ that is loaded at the start, bytes", 1_995_243, 2_015_000, func(t *testing.T) int { return sizeOfAll(t, ".js") }},
	{"the Business page, asked for when it is first opened (script, words, styles), bytes", 165_700, 167_300, func(t *testing.T) int {
		total := 0
		for _, name := range askedLater {
			total += sizeOf(t, name)
		}

		return total
	}},
	{"scripts the page names plainly, loaded before the first click, count", 75, 76, func(t *testing.T) int { return len(upFront(t)) }},
	{"addresses fetched to show the page (the page, styles, scripts, modules and what they import), count", 96, 97, func(t *testing.T) int { return len(fetchedFirst(t)) }},
	{"the first screen as it is, bytes", 3_474_502, 3_579_000, func(t *testing.T) int { return firstScreen(t, false) }},
	{"the first screen as it is sent to a phone that reads gzip, bytes", 1_022_510, 1_053_000, func(t *testing.T) int { return firstScreen(t, true) }},
	{"every file of the interface compiled into the program, bytes", 2_949_313, 2_978_000, func(t *testing.T) int { return everythingBuiltIn(t) }},
}

func sizeOf(t *testing.T, name string) int {
	t.Helper()

	raw, err := assets.ReadFile("assets/" + name)
	if err != nil {
		t.Fatal(err)
	}

	return len(raw)
}

// askedLater are the files no page asks for until their view is opened
// (shell.js asks for them then). TestTheOfficePageIsAskedForWhenItIsOpened
// holds that index.html names none of them.
var askedLater = []string{"js/business.js", "js/business-words.js", "css/business.css"}

func isAskedLater(path string) bool {
	for _, name := range askedLater {
		if path == "assets/"+name {
			return true
		}
	}

	return false
}

func sizeOfAll(t *testing.T, ext string) int {
	t.Helper()

	total := 0

	err := fs.WalkDir(assets, "assets/js", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ext) && !isAskedLater(path) {
			info, _ := d.Info()
			total += int(info.Size())
		}

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	return total
}

// upFront is every plain script the page asks for as it is read, by its
// path under assets.
func upFront(t *testing.T) []string {
	t.Helper()

	page, err := assets.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}

	var out []string

	for _, m := range regexp.MustCompile(`<script src="/(js/[^"?]+)"`).FindAllStringSubmatch(string(page), -1) {
		out = append(out, m[1])
	}

	return out
}

var (
	pageAsksFor = regexp.MustCompile(`<(?:script|link|img|source|audio|video)\b[^>]*\s(?:src|href)="(/[^"?#]+)`)
	importsFrom = regexp.MustCompile(`(?m)^\s*(?:import|export)\b[^'"\n;]*?(?:\bfrom\s*)?['"]([^'"\n]+)['"]`)
	manyLines   = regexp.MustCompile(`(?s)\b(?:import|export)\s*\{[^}]*\}\s*from\s*['"]([^'"\n]+)['"]`)
	inStyles    = regexp.MustCompile(`url\(\s*['"]?(/[^'")]+)`)
)

/*
 * fetchedFirst is every address a browser asks for to show the page,
 * found the way the browser finds them: what the page names (every
 * script, module or not, every stylesheet and picture), what each
 * module imports and those import in turn, through the page's import
 * map, and what a stylesheet names by address. The page itself is "/".
 *
 * It used to be a list written here by hand, which missed the modules
 * the scene imports (found by review).
 */
func fetchedFirst(t *testing.T) []string {
	t.Helper()

	page, err := assets.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}

	// The import map, as the page writes it.
	prefixes := map[string]string{}

	if m := regexp.MustCompile(`(?s)<script type="importmap">(.*?)</script>`).FindSubmatch(page); m != nil {
		for _, kv := range regexp.MustCompile(`"([^"]+)":\s*"(/[^"]+)"`).FindAllSubmatch(m[1], -1) {
			prefixes[string(kv[1])] = string(kv[2])
		}
	}

	if len(prefixes) != 2 {
		t.Fatalf("the page's import map has %d names", len(prefixes))
	}

	resolve := func(from, spec string) string {
		switch {
		case strings.HasPrefix(spec, "./"), strings.HasPrefix(spec, "../"):
			return path.Join(path.Dir(from), spec)
		case strings.HasPrefix(spec, "/"):
			return spec
		}

		if to, ok := prefixes[spec]; ok {
			return to
		}

		for name, to := range prefixes {
			if strings.HasSuffix(name, "/") && strings.HasPrefix(spec, name) {
				return to + strings.TrimPrefix(spec, name)
			}
		}

		t.Fatalf("%s imports %q, which the import map does not name", from, spec)

		return ""
	}

	seen := map[string]bool{"/": true}
	order := []string{"/"}

	var add func(address string)

	add = func(address string) {
		if seen[address] {
			return
		}

		seen[address] = true
		order = append(order, address)

		raw := servedAs(t, address, false)

		switch path.Ext(address) {
		case ".js":
			for _, re := range []*regexp.Regexp{importsFrom, manyLines} {
				for _, m := range re.FindAllSubmatch(raw, -1) {
					add(resolve(address, string(m[1])))
				}
			}
		case ".css":
			for _, m := range inStyles.FindAllSubmatch(raw, -1) {
				add(string(m[1]))
			}
		}
	}

	for _, m := range pageAsksFor.FindAllSubmatch(page, -1) {
		add(string(m[1]))
	}

	return order
}

// servedAs is what the program's own handlers answer for an address, to
// a phone that reads gzip or to one that does not.
func servedAs(t *testing.T, address string, throughGzip bool) []byte {
	t.Helper()

	if address == "/" {
		raw, err := assets.ReadFile("assets/index.html")
		if err != nil {
			t.Fatal(err)
		}

		// As renderIndex sends it: made for each asking, at the fastest
		// setting. The name filled in changes a few bytes.
		if throughGzip {
			return compressed.Bytes(raw, gzip.BestSpeed)
		}

		return raw
	}

	r := httptest.NewRequest(http.MethodGet, address, nil)
	r.RemoteAddr = "192.0.2.10:40000"

	if throughGzip {
		r.Header.Set("Accept-Encoding", "gzip")
	}

	w := httptest.NewRecorder()
	assetHandler(slog.New(slog.NewTextHandler(io.Discard, nil))).ServeHTTP(w, r)

	if w.Code != http.StatusOK || w.Body.Len() == 0 {
		t.Fatalf("%s: %d, %d bytes", address, w.Code, w.Body.Len())
	}

	if throughGzip != (w.Header().Get("Content-Encoding") == "gzip") && squeezes[path.Ext(address)] {
		t.Fatalf("%s for a phone that reads gzip: %v, sent %q", address, throughGzip, w.Header().Get("Content-Encoding"))
	}

	return w.Body.Bytes()
}

// firstScreen is the weight of everything fetchedFirst names: what is
// fetched before the conversation can be used.
func firstScreen(t *testing.T, throughGzip bool) int {
	t.Helper()

	total := 0

	for _, address := range fetchedFirst(t) {
		total += len(servedAs(t, address, throughGzip))
	}

	return total
}

// everythingBuiltIn is every file of the interface compiled into the
// program, whether a page names it or not.
func everythingBuiltIn(t *testing.T) int {
	t.Helper()

	total := 0

	err := fs.WalkDir(assets, "assets", func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			info, _ := d.Info()
			total += int(info.Size())
		}

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	return total
}

/*
 * The list of what is fetched first is found, not written: it has the
 * modules the scene imports and what those import, and three.js from the
 * stage, each once.
 */
func TestWhatIsFetchedFirstIsFoundAsABrowserFindsIt(t *testing.T) {
	got := map[string]bool{}

	for _, address := range fetchedFirst(t) {
		if got[address] {
			t.Errorf("%s is counted twice", address)
		}

		got[address] = true
	}

	for _, want := range []string{
		"/", "/css/console.css", "/js/pace.js", "/js/scenes.js",
		"/js/core3d.js", "/js/memorymap3d.js", "/js/signals.js",
		"/stage/three.module.js",
		"/js/vendor/addons/postprocessing/EffectComposer.js",
		"/js/vendor/addons/postprocessing/UnrealBloomPass.js",
		"/js/vendor/addons/postprocessing/ShaderPass.js",
		"/js/vendor/addons/shaders/CopyShader.js",
	} {
		if !got[want] {
			t.Errorf("%s is fetched to show the page and is not counted", want)
		}
	}

	if n := len(upFront(t)); len(got) < n+10 {
		t.Errorf("%d addresses are counted, and the page names %d plain scripts alone", len(got), n)
	}
}

func TestThePageStaysWithinItsWeight(t *testing.T) {
	for _, b := range weightBudgets {
		now := b.now(t)

		if now > b.most {
			t.Errorf("%s: %d now, and the budget is %d (it was %d when last measured).\n"+
				"Everything here is loaded before the first click, on the phone too. Either take out what was added, "+
				"or load it only when its view is opened instead of from index.html. If the growth is meant and "+
				"cannot be loaded later, raise the number in weightBudgets (weight_test.go) and say why in the commit.",
				b.what, now, b.most, b.measured)
		}

		// A budget nobody could reach guards nothing.
		if b.most > b.measured+b.measured/20 {
			t.Errorf("%s: the budget %d is more than a twentieth over what was measured (%d)", b.what, b.most, b.measured)
		}

		t.Logf("%s: %d (budget %d)", b.what, now, b.most)
	}
}

// plainly asks without saying it reads gzip; Go's own client says so by
// itself and unpacks without telling.
func plainly(t *testing.T, url string, header ...string) *http.Response {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}

	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { resp.Body.Close() })

	return resp
}

func bodyOf(t *testing.T, resp *http.Response) []byte {
	t.Helper()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

func unpacked(t *testing.T, raw []byte) []byte {
	t.Helper()

	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("not gzip: %v", err)
	}

	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}

	return out
}

/*
 * The page names each script and its stylesheet by an address that carries
 * the hash of the file, and only that address may be kept without asking.
 */
func TestThePageNamesItsScriptsByWhatIsInThem(t *testing.T) {
	ts, _, _ := newServer(t)

	page := string(bodyOf(t, plainly(t, ts.URL+"/")))

	named := regexp.MustCompile(`(?:<script src="|<link rel="stylesheet" href=")(/(?:js|css)/[^"?]+)(?:\?v=([0-9a-f]+))?"`).FindAllStringSubmatch(page, -1)
	if len(named) < 70 {
		t.Fatalf("the page names %d scripts and stylesheets", len(named))
	}

	for _, m := range named {
		raw, err := assets.ReadFile("assets" + m[1])
		if err != nil {
			t.Fatal(err)
		}

		sum := sha256.Sum256(raw)
		want := hex.EncodeToString(sum[:8])

		if m[2] != want {
			t.Errorf("%s is named with the version %q, and the hash of the file begins %s", m[1], m[2], want)

			continue
		}

		resp := plainly(t, ts.URL+m[1]+"?v="+m[2])

		if got := resp.Header.Get("Cache-Control"); got != KeptForGood {
			t.Errorf("%s asked for by its own version is answered %q, want %q", m[1], got, KeptForGood)
		}

		if resp.Header.Get("ETag") != `"`+want+`"` {
			t.Errorf("%s has the validator %s", m[1], resp.Header.Get("ETag"))
		}

		if !bytes.Equal(bodyOf(t, resp), raw) {
			t.Errorf("%s by its version is not the file", m[1])
		}
	}

	// pace.js stays first and desk.js second, version or none.
	first := regexp.MustCompile(`<script[^>]*\ssrc="([^"?]+)`).FindAllStringSubmatch(page, 2)
	if len(first) != 2 || first[0][1] != "/js/pace.js" || first[1][1] != "/js/desk.js" {
		t.Errorf("the first two scripts are %v", first)
	}

	// A module is one thing by its address: the others import it plainly.
	if !strings.Contains(page, `<script type="module" src="/js/scenes.js"></script>`) || !strings.Contains(page, `"three": "/stage/three.module.js"`) {
		t.Error("the module and its import map are not as they were written")
	}

	// The page itself is never kept without asking.
	if got := plainly(t, ts.URL+"/").Header.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("the page is answered %q", got)
	}
}

/*
 * After an upgrade a browser may still hold the page of the version before
 * (a phone that kept it open). What it asks for by an old version is
 * answered with the file of this program and is not to be kept: nothing
 * stale is ever served, and nothing is kept under a name that is not its
 * own.
 */
func TestAnAddressOfAnotherVersionIsNeverKept(t *testing.T) {
	ts, _, _ := newServer(t)

	raw, _ := assets.ReadFile("assets/js/console.js")
	other := assetAt("js/pro.js").version

	for _, v := range []string{"0123456789abcdef", other, "", "1"} {
		resp := plainly(t, ts.URL+"/js/console.js?v="+v)

		if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
			t.Errorf("console.js?v=%s is answered %q, want no-cache", v, got)
		}

		if !bytes.Equal(bodyOf(t, resp), raw) {
			t.Errorf("console.js?v=%s is not this program's console.js", v)
		}
	}

	// And the version is the file's and nothing else's: change one byte and
	// the address is another.
	sum := sha256.Sum256(append(append([]byte{}, raw...), ' '))
	if hex.EncodeToString(sum[:8]) == assetAt("js/console.js").version {
		t.Error("a changed file has the same version")
	}

	seen := map[string]string{}

	for _, name := range append([]string{"css/console.css"}, upFront(t)...) {
		v := assetAt(name).version

		if was, clash := seen[v]; clash {
			t.Errorf("%s and %s share the version %s", name, was, v)
		}

		seen[v] = name
	}
}

/*
 * Text is sent through gzip to whoever says it reads it and is somewhere
 * else, and as it is to whoever does not and to the window. The two
 * answers are told apart by the browser's cache and by anything between
 * (Vary) and never validate as each other.
 */
func TestTextIsSentCompressedOnlyToThoseWhoReadIt(t *testing.T) {
	ts, _, _ := newServer(t)

	// A phone: carried here by a tunnel, which says so. Without that a
	// request from this computer is the window's (see below).
	elsewhere := func(url string, headers ...string) *http.Response {
		return plainly(t, url, append([]string{"X-Forwarded-For", "203.0.113.7"}, headers...)...)
	}

	for _, name := range []string{"js/i18n.js", "css/console.css", "js/pace.js"} {
		raw, _ := assets.ReadFile("assets/" + name)
		url := ts.URL + "/" + name

		small := elsewhere(url, "Accept-Encoding", "gzip, deflate, br")
		sent := bodyOf(t, small)

		if small.Header.Get("Content-Encoding") != "gzip" || !bytes.Equal(unpacked(t, sent), raw) {
			t.Fatalf("%s for a browser that reads gzip: encoding %q, %d bytes", name, small.Header.Get("Content-Encoding"), len(sent))
		}

		if len(sent) >= len(raw) {
			t.Errorf("%s compressed is %d bytes of %d", name, len(sent), len(raw))
		}

		if !strings.Contains(small.Header.Get("Vary"), "Accept-Encoding") || small.Header.Get("Cache-Control") != "no-cache" {
			t.Errorf("%s compressed: Vary %q, Cache-Control %q", name, small.Header.Get("Vary"), small.Header.Get("Cache-Control"))
		}

		if got, want := small.Header.Get("Content-Type"), elsewhere(url).Header.Get("Content-Type"); got != want || got == "" {
			t.Errorf("%s compressed is called %q, and %q as it is", name, got, want)
		}

		for _, says := range []string{"", "identity", "gzip;q=0", "br"} {
			plain := elsewhere(url, "Accept-Encoding", says)

			if plain.Header.Get("Content-Encoding") != "" || !bytes.Equal(bodyOf(t, plain), raw) {
				t.Errorf("%s for a browser that says %q was not sent as it is", name, says)
			}

			if !strings.Contains(plain.Header.Get("Vary"), "Accept-Encoding") {
				t.Errorf("%s as it is does not say the answer depends on what the browser reads", name)
			}

			if plain.Header.Get("ETag") == small.Header.Get("ETag") {
				t.Errorf("%s has one validator for both answers: %s", name, plain.Header.Get("ETag"))
			}
		}

		// Each revalidates as itself, and not as the other.
		again := elsewhere(url, "Accept-Encoding", "gzip", "If-None-Match", small.Header.Get("ETag"))
		if again.StatusCode != http.StatusNotModified {
			t.Errorf("%s compressed revalidates with %d", name, again.StatusCode)
		}

		crossed := elsewhere(url, "If-None-Match", small.Header.Get("ETag"))
		if crossed.StatusCode != http.StatusOK || !bytes.Equal(bodyOf(t, crossed), raw) {
			t.Errorf("%s as it is validated by the compressed answer's tag: %d", name, crossed.StatusCode)
		}

		// A part of the file is a part of the file as it is.
		part := elsewhere(url, "Accept-Encoding", "gzip", "Range", "bytes=0-9")
		if part.StatusCode != http.StatusPartialContent || part.Header.Get("Content-Encoding") != "" || !bytes.Equal(bodyOf(t, part), raw[:10]) {
			t.Errorf("%s: a part was answered %d, encoding %q", name, part.StatusCode, part.Header.Get("Content-Encoding"))
		}

		// By its version it is kept for good, compressed or not.
		kept := elsewhere(url+"?v="+assetAt(name).version, "Accept-Encoding", "gzip")
		if kept.Header.Get("Cache-Control") != KeptForGood || kept.Header.Get("Content-Encoding") != "gzip" {
			t.Errorf("%s by its version, compressed: %q %q", name, kept.Header.Get("Cache-Control"), kept.Header.Get("Content-Encoding"))
		}
	}

	// The page too, and it unpacks to the page.
	page := bodyOf(t, elsewhere(ts.URL+"/"))
	small := elsewhere(ts.URL+"/", "Accept-Encoding", "gzip")
	sent := bodyOf(t, small)

	if small.Header.Get("Content-Encoding") != "gzip" || !bytes.Equal(unpacked(t, sent), page) || len(sent)*3 > len(page) {
		t.Errorf("the page compressed: encoding %q, %d bytes of %d", small.Header.Get("Content-Encoding"), len(sent), len(page))
	}

	if small.Header.Get("Cache-Control") != "no-cache" || !strings.Contains(small.Header.Get("Vary"), "Accept-Encoding") {
		t.Errorf("the page compressed: Cache-Control %q, Vary %q", small.Header.Get("Cache-Control"), small.Header.Get("Vary"))
	}

	// The window is on this computer: the bytes cross no network, so
	// nothing is compressed for it, though it says it reads gzip.
	for _, address := range []string{"/", "/js/i18n.js", "/js/i18n.js?v=" + assetAt("js/i18n.js").version, "/stage/three.module.js"} {
		here := plainly(t, ts.URL+address, "Accept-Encoding", "gzip, deflate")

		if here.StatusCode != http.StatusOK || here.Header.Get("Content-Encoding") != "" {
			t.Errorf("%s for the window: %d, encoding %q", address, here.StatusCode, here.Header.Get("Content-Encoding"))
		}

		if !strings.Contains(here.Header.Get("Vary"), "Accept-Encoding") {
			t.Errorf("%s for the window does not say the answer depends on who asks", address)
		}

		away := elsewhere(ts.URL+address, "Accept-Encoding", "gzip, deflate")
		if away.Header.Get("Content-Encoding") != "gzip" {
			t.Errorf("%s for a phone was not compressed", address)
		}
	}

	// What is not there is not there, whatever is asked.
	if resp := elsewhere(ts.URL+"/js/no-such-script.js?v=1", "Accept-Encoding", "gzip"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("a script that is not there: %d", resp.StatusCode)
	}
}

// asIs asks without following where it is sent on.
func asIs(t *testing.T, url string, header ...string) *http.Response {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}

	client := &http.Client{
		Transport:     &http.Transport{DisableCompression: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { resp.Body.Close() })

	return resp
}

/*
 * The page is a template: as a file it is the markup before the name is
 * filled in, and before the terms are asked. No address gives the file.
 * Found by review: "/index.html/" was tidied to the file's name and sent
 * as it lies in the program, compressed, to anybody.
 */
func TestThePageIsNeverSentAsTheFileItIsMadeFrom(t *testing.T) {
	ts, _, _ := newServer(t)

	for _, address := range []string{
		"/index.html/", "/agreement.html/", "/index.html//", "/js/../index.html", "//index.html", "/./index.html",
		"/index.html/?v=" + assetAt("index.html").version, "/css/../agreement.html/",
	} {
		for _, reads := range []string{"", "gzip"} {
			resp := asIs(t, ts.URL+address, "X-Forwarded-For", "203.0.113.7", "Accept-Encoding", reads)
			body := bodyOf(t, resp)

			if resp.Header.Get("Content-Encoding") == "gzip" {
				body = unpacked(t, body)
			}

			if bytes.Contains(body, []byte("{{ .Name }}")) {
				t.Errorf("%s (reads %q) was answered %d with the page before its name is filled in", address, reads, resp.StatusCode)
			}

			if resp.Header.Get("Cache-Control") == KeptForGood {
				t.Errorf("%s may be kept for good", address)
			}
		}
	}

	// A script is its own address and no other.
	for _, address := range []string{"/js/pace.js/", "/js//pace.js"} {
		if resp := asIs(t, ts.URL+address); resp.StatusCode == http.StatusOK {
			t.Errorf("%s was answered with a file", address)
		}
	}
}

/*
 * The page is told apart by what is in it, never by a time. It used to be
 * validated by the moment the program started: after an upgrade started
 * with the clock behind (a clock set back, a start within the same
 * second), a browser was told "not modified" and kept the page of the
 * version before, which names scripts it may keep for good.
 */
func TestThePageIsValidatedByWhatIsInIt(t *testing.T) {
	ts, _, b := newServer(t)

	elsewhere := func(header ...string) *http.Response {
		return plainly(t, ts.URL+"/", append([]string{"X-Forwarded-For", "203.0.113.7"}, header...)...)
	}

	for _, reads := range []string{"", "gzip"} {
		first := elsewhere("Accept-Encoding", reads)
		tag := first.Header.Get("ETag")

		if first.StatusCode != http.StatusOK || tag == "" {
			t.Fatalf("the page (reads %q): %d, validator %q", reads, first.StatusCode, tag)
		}

		if first.Header.Get("Last-Modified") != "" {
			t.Errorf("the page (reads %q) says when it was last changed: %s", reads, first.Header.Get("Last-Modified"))
		}

		// A time, however late, proves nothing.
		if later := elsewhere("Accept-Encoding", reads, "If-Modified-Since", "Fri, 01 Jan 2100 00:00:00 GMT"); later.StatusCode != http.StatusOK {
			t.Errorf("the page (reads %q) asked for with a time in the future: %d", reads, later.StatusCode)
		}

		if same := elsewhere("Accept-Encoding", reads, "If-None-Match", tag); same.StatusCode != http.StatusNotModified {
			t.Errorf("the page (reads %q) asked for with its own validator: %d", reads, same.StatusCode)
		}

		if other := elsewhere("Accept-Encoding", reads, "If-None-Match", `"0123456789abcdef"`); other.StatusCode != http.StatusOK {
			t.Errorf("the page (reads %q) asked for with another validator: %d", reads, other.StatusCode)
		}
	}

	plain, small := elsewhere().Header.Get("ETag"), elsewhere("Accept-Encoding", "gzip").Header.Get("ETag")
	if plain == small {
		t.Errorf("the page has one validator for both answers: %s", plain)
	}

	// Another page is another validator: here, the name in it.
	here := plainly(t, ts.URL+"/").Header.Get("ETag")

	if _, err := b.ChangeConfig(func(cfg *config.Config) { cfg.Name = "Another name" }); err != nil {
		t.Fatal(err)
	}

	if now := plainly(t, ts.URL+"/").Header.Get("ETag"); now == here || now == "" {
		t.Errorf("the page with another name in it has the validator %q, as before", now)
	}
}
