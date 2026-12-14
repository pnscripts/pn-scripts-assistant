package compressed

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOnlyThoseWhoSayTheyReadGzipAreSentIt(t *testing.T) {
	for said, want := range map[string]bool{
		"":                      false,
		"gzip":                  true,
		"gzip, deflate":         true, // WebKitGTK 2.52
		"gzip, deflate, br":     true,
		"GZIP":                  true,
		"deflate, gzip;q=0.5":   true,
		"gzip;q=0":              false,
		"gzip; q=0.0, identity": false,
		"br":                    false,
		"identity":              false,
		"x-gzip-like":           false,
	} {
		r := httptest.NewRequest(http.MethodGet, "/x", nil)

		if said != "" {
			r.Header.Set("Accept-Encoding", said)
		}

		if got := Reads(r); got != want {
			t.Errorf("Accept-Encoding %q: reads gzip %v, want %v", said, got, want)
		}
	}
}

func TestWhatGainsNothingIsNotCompressed(t *testing.T) {
	text := bytes.Repeat([]byte("the same line again and again\n"), 200)

	small := Of(text)()
	if small == nil || len(small) >= len(text) {
		t.Fatalf("text of %d bytes came out as %d", len(text), len(small))
	}

	zr, err := gzip.NewReader(bytes.NewReader(small))
	if err != nil {
		t.Fatal(err)
	}

	if back, _ := io.ReadAll(zr); !bytes.Equal(back, text) {
		t.Error("what was compressed does not read back as the file")
	}

	// Compressed once already: through gzip again it only grows.
	if again := Of(small)(); again != nil {
		t.Errorf("a file that gains nothing was compressed all the same, %d bytes to %d", len(small), len(again))
	}
}

// The two answers of one address never pass for each other.
func TestEachAnswerHasItsOwnValidator(t *testing.T) {
	text := []byte(strings.Repeat("a line of a script\n", 300))
	small := Of(text)()

	plain := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(text) })

	ask := func(headers ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/x.js", nil)

		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}

		w := httptest.NewRecorder()
		Serve(w, r, "abc", "text/javascript", func() []byte { return small }, plain)

		return w
	}

	asIs := ask()
	if asIs.Header().Get("Content-Encoding") != "" || asIs.Header().Get("ETag") != `"abc"` || !bytes.Equal(asIs.Body.Bytes(), text) {
		t.Errorf("asked plainly: encoding %q, ETag %q, %d bytes", asIs.Header().Get("Content-Encoding"), asIs.Header().Get("ETag"), asIs.Body.Len())
	}

	if asIs.Header().Get("Vary") != "Accept-Encoding" {
		t.Error("the plain answer does not say that what was asked for chose it")
	}

	gz := ask("Accept-Encoding", "gzip")
	if gz.Header().Get("Content-Encoding") != "gzip" || gz.Header().Get("ETag") != `"abc-gz"` || !bytes.Equal(gz.Body.Bytes(), small) {
		t.Errorf("asked with gzip: encoding %q, ETag %q, %d bytes", gz.Header().Get("Content-Encoding"), gz.Header().Get("ETag"), gz.Body.Len())
	}

	// Kept compressed, asked again: not modified. Kept plain and asked
	// with gzip, or the other way round: the file again.
	for _, c := range []struct {
		kept, accept string
		want         int
	}{
		{`"abc-gz"`, "gzip", http.StatusNotModified},
		{`"abc"`, "gzip", http.StatusOK},
		{`"abc-gz"`, "", http.StatusOK},
	} {
		headers := []string{"If-None-Match", c.kept}
		if c.accept != "" {
			headers = append(headers, "Accept-Encoding", c.accept)
		}

		if got := ask(headers...).Code; got != c.want {
			t.Errorf("kept %s, asked with Accept-Encoding %q: %d, want %d", c.kept, c.accept, got, c.want)
		}
	}

	// A part of the file is a part of the file as it is.
	if part := ask("Accept-Encoding", "gzip", "Range", "bytes=0-9"); part.Header().Get("Content-Encoding") != "" {
		t.Error("a part of a file was answered from its compressed form")
	}

	// A file with no compressed form says nothing about what chose.
	r := httptest.NewRequest(http.MethodGet, "/x.png", nil)
	r.Header.Set("Accept-Encoding", "gzip")

	w := httptest.NewRecorder()
	Serve(w, r, "abc", "image/png", nil, plain)

	if w.Header().Get("Vary") != "" || w.Header().Get("Content-Encoding") != "" {
		t.Errorf("a picture: Vary %q, encoding %q", w.Header().Get("Vary"), w.Header().Get("Content-Encoding"))
	}
}

/*
 * The window is beside the program: it is sent every file as it is, and
 * nothing is compressed for it. A phone the tunnel carried in arrives from
 * this computer as well, and is not beside it.
 */
func TestWhatIsOnThisComputerIsSentTheFileAsItIs(t *testing.T) {
	for _, c := range []struct {
		from    string
		headers []string
		beside  bool
	}{
		{"127.0.0.1:50000", nil, true},
		{"[::1]:50000", nil, true},
		{"127.0.0.9:50000", nil, true},
		{"192.168.1.20:50000", nil, false},
		{"[fe80::1%eth0]:50000", nil, false},
		{"not an address", nil, false},
		{"127.0.0.1:50000", []string{"X-Forwarded-For", "203.0.113.7"}, false},
		{"127.0.0.1:50000", []string{"Cf-Connecting-Ip", "203.0.113.7"}, false},
		{"127.0.0.1:50000", []string{"Forwarded", "for=203.0.113.7"}, false},
		{"127.0.0.1:50000", []string{"Via", "1.1 tunnel"}, false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/x.js", nil)
		r.RemoteAddr = c.from
		r.Header.Set("Accept-Encoding", "gzip")

		for i := 0; i+1 < len(c.headers); i += 2 {
			r.Header.Set(c.headers[i], c.headers[i+1])
		}

		if got := Beside(r); got != c.beside {
			t.Errorf("from %s with %v: beside %v, want %v", c.from, c.headers, got, c.beside)
		}

		if got := Wanted(r); got == c.beside {
			t.Errorf("from %s with %v: compressed %v", c.from, c.headers, got)
		}
	}

	text := []byte(strings.Repeat("a line of a script\n", 300))
	made := 0

	small := func() []byte {
		made++

		return Of(text)()
	}

	r := httptest.NewRequest(http.MethodGet, "/x.js", nil)
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Accept-Encoding", "gzip, deflate")

	w := httptest.NewRecorder()
	Serve(w, r, "abc", "text/javascript", small, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(text) }))

	if w.Header().Get("Content-Encoding") != "" || !bytes.Equal(w.Body.Bytes(), text) || w.Header().Get("ETag") != `"abc"` {
		t.Errorf("the window was sent: encoding %q, ETag %q, %d bytes", w.Header().Get("Content-Encoding"), w.Header().Get("ETag"), w.Body.Len())
	}

	if made != 0 {
		t.Error("the file was compressed for somebody who is not sent it compressed")
	}

	if w.Header().Get("Vary") != "Accept-Encoding" {
		t.Error("the answer to the window does not say that what was asked for chose it")
	}
}
