// Package compressed sends a file of the interface through gzip to whoever
// says it reads that and is somewhere else, and as it is to everybody else.
//
// Its own package because two servers send such files: the program's
// (package server) and the stage both pages stand in (package stage),
// which setup serves before the brain has started.
package compressed

import (
	"bytes"
	"compress/gzip"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Bytes is raw through gzip at a level of compress/gzip.
func Bytes(raw []byte, level int) []byte {
	var buf bytes.Buffer

	zw, err := gzip.NewWriterLevel(&buf, level)
	if err != nil {
		// A level that does not exist is a mistake in the code calling.
		panic(err)
	}

	zw.Write(raw)
	zw.Close()

	return buf.Bytes()
}

/*
 * Of is raw through gzip, made the first time it is asked for and kept:
 * a file compiled into the program cannot change while it runs. Nil when
 * the file comes out no smaller (a picture, a font), and then it is sent
 * as it is.
 */
func Of(raw []byte) func() []byte {
	return sync.OnceValue(func() []byte {
		small := Bytes(raw, gzip.DefaultCompression)
		if len(small) >= len(raw) {
			return nil
		}

		return small
	})
}

/*
 * Reads reports whether whoever asks said it reads gzip.
 *
 * Asked, never assumed: the window on Linux (WebKitGTK sends "gzip,
 * deflate"), the window on Windows (WebView2, which is Chromium), a
 * browser on a phone and curl each say what they read, and one that says
 * nothing or says "gzip;q=0" is sent the file as it is.
 */
func Reads(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")

		if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			continue
		}

		if v, isQ := strings.CutPrefix(strings.TrimSpace(params), "q="); isQ {
			if weight, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && weight <= 0 {
				return false
			}
		}

		return true
	}

	return false
}

// passedOn are the headers something that carries a request here for
// somebody else adds: a tunnel, a reverse proxy.
var passedOn = []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-Ip", "Via", "Cf-Connecting-Ip", "Cdn-Loop"}

/*
 * Beside reports whether whoever asks is on this computer: the
 * assistant's own window, or a browser opened here.
 *
 * Measured on 14.12.2026: compressing every text file of the interface
 * takes 0.28 s of one processor, once after each start, and the bytes it
 * saves cross no network. The first opening of the window was 60 to 80 ms
 * slower for it. So what is beside is sent the file as it is, as before.
 *
 * This decides only how a file is packed, never what somebody may do, so
 * a header is believed here where the guard believes none: a request a
 * tunnel carried in arrives from this computer too, says so, and is
 * somebody's phone. One that hides it gets the file as it is, which is
 * what everybody got before.
 */
func Beside(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}

	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil || !ip.IsLoopback() {
		return false
	}

	for _, name := range passedOn {
		if r.Header.Get(name) != "" {
			return false
		}
	}

	return true
}

// Wanted reports whether an answer is worth compressing for whoever asks:
// they read gzip, they are somewhere else, and they asked for the whole of it.
func Wanted(r *http.Request) bool {
	return Reads(r) && !Beside(r) && r.Header.Get("Range") == ""
}

/*
 * Serve answers for one file.
 *
 * version is what the file's validator is made of (the start of its
 * hash); kind its Content-Type; small its compressed form (see Of), or
 * nil for a file that is never compressed; plain the handler that sends
 * it as it is. small is asked only when its answer will be sent.
 *
 * The same address then has two answers, so the answer says what chose
 * (Vary), and each has its own validator: a browser or a proxy that kept
 * one is never told "not modified" about the other. A part of a file
 * (Range) is a part of the file as it is.
 */
func Serve(w http.ResponseWriter, r *http.Request, version, kind string, small func() []byte, plain http.Handler) {
	var packed []byte

	if small != nil {
		w.Header().Add("Vary", "Accept-Encoding")

		if Wanted(r) {
			packed = small()
		}
	}

	if packed == nil {
		w.Header().Set("ETag", `"`+version+`"`)
		plain.ServeHTTP(w, r)

		return
	}

	w.Header().Set("ETag", `"`+version+`-gz"`)
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Encoding", "gzip")

	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(packed))
}
