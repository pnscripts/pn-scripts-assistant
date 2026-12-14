package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"pn-scripts-assistant/internal/compressed"
	"pn-scripts-assistant/internal/stage"
	"regexp"
	"strings"
	"testing"
)

/*
 * What the page weighs, and how it is sent.
 *
 * The page is one document that loads every script it has before the first
 * click: 73 of them, 1.9 MB, beside a third of a megabyte of markup and as
 * much again of styles. That is a deliberate shape (one binary, no build
 * step), and it has a cost that only ever grows unless somebody is told
 * when it does. So each part has a budget here, and the three things that
 * make the weight cheaper to carry are held: text is sent compressed to
 * whoever reads that, a script is asked for by an address that changes
 * when the script does and may then be kept without asking, and nothing
 * kept that way can be the script of another version of the program.
 */

// weightBudgets is every budget, in one table. Measured on 14.12.2026, with
// room for about three in a hundred more.
var weightBudgets = []struct {
	what     string
	measured int // on 14.12.2026
	most     int
	now      func(t *testing.T) int
}{
	{"index.html, bytes", 331_677, 341_000, func(t *testing.T) int { return sizeOf(t, "index.html") }},
	{"css/console.css, bytes", 376_634, 388_000, func(t *testing.T) int { return sizeOf(t, "css/console.css") }},
	{"js/i18n.js, bytes", 626_972, 646_000, func(t *testing.T) int { return sizeOf(t, "js/i18n.js") }},
	{"every script under js/, bytes", 1_905_301, 1_962_000, func(t *testing.T) int { return sizeOfAll(t, ".js") }},
	{"scripts the page loads before the first click, count", 73, 75, func(t *testing.T) int { return len(upFront(t)) }},
	{"the first screen as it is (page, styles, scripts loaded up front, the stage), bytes", 3_247_336, 3_345_000, func(t *testing.T) int { return firstScreen(t, false) }},
	{"the first screen as it is sent to a browser that reads gzip, bytes", 833_861, 859_000, func(t *testing.T) int { return firstScreen(t, true) }},
}

func sizeOf(t *testing.T, name string) int {
	t.Helper()

	raw, err := assets.ReadFile("assets/" + name)
	if err != nil {
		t.Fatal(err)
	}

	return len(raw)
}

func sizeOfAll(t *testing.T, ext string) int {
	t.Helper()

	total := 0

	err := fs.WalkDir(assets, "assets/js", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ext) {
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

// upFront is every script and stylesheet the page asks for as it is read,
// by its path under assets.
func upFront(t *testing.T) []string {
	t.Helper()

	page, err := assets.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}

	var out []string

	for _, m := range regexp.MustCompile(`<script[^>]*\ssrc="/((?:js)/[^"?]+)"`).FindAllStringSubmatch(string(page), -1) {
		out = append(out, m[1])
	}

	return out
}

// firstScreen is the page, its stylesheet, every script it loads up front
// and the stage it stands in (three.js and the scene): what is fetched
// before the conversation can be used.
func firstScreen(t *testing.T, throughGzip bool) int {
	t.Helper()

	total := 0

	for _, name := range append([]string{"index.html", "css/console.css"}, upFront(t)...) {
		raw, err := assets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}

		if throughGzip {
			raw = compressed.Bytes(raw, gzip.DefaultCompression)
		}

		total += len(raw)
	}

	// The stage is another package's, so it is asked for as a browser does.
	for _, name := range []string{"three.module.js", "stage.js"} {
		r := httptest.NewRequest(http.MethodGet, stage.Prefix+name, nil)

		if throughGzip {
			r.Header.Set("Accept-Encoding", "gzip")
		}

		w := httptest.NewRecorder()
		stage.Handler().ServeHTTP(w, r)

		if w.Code != http.StatusOK || w.Body.Len() == 0 {
			t.Fatalf("the stage's %s: %d, %d bytes", name, w.Code, w.Body.Len())
		}

		total += w.Body.Len()
	}

	return total
}

func TestThePageStaysWithinItsWeight(t *testing.T) {
	for _, b := range weightBudgets {
		now := b.now(t)

		if now > b.most {
			t.Errorf("%s: %d now, and the budget is %d (it was %d on 14.12.2026).\n"+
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
