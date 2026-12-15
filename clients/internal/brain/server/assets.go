package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"pn-scripts-assistant/internal/brain/config"
	"pn-scripts-assistant/internal/compressed"
	"pn-scripts-assistant/internal/fonts"
	"pn-scripts-assistant/internal/stage"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The interface is compiled into the binary.
//
// This is what makes the finished program one file. Serving these from disk
// would mean the download is a folder, that the folder can be half-updated, and
// that a user can break the interface by moving a file. Embedded, the interface
// and the code that serves it are always the same version.
//
//go:embed assets
var assets embed.FS

/*
 * indexTemplate is the only page. It is a template rather than a static file
 * solely so the brain's configured name reaches the title and the header
 * without a round trip.
 *
 * Its scripts and its stylesheet are asked for by an address that carries
 * what is in them (see versioned), so a browser may keep each for good and
 * an upgrade can never be answered with a script of the version before.
 */
var indexTemplate = template.Must(template.New("index.html").Parse(versioned("assets/index.html")))

// agreementTemplate is the page shown instead until the terms of use are
// accepted. See terms.go.
var agreementTemplate = template.Must(template.New("agreement.html").Parse(versioned("assets/agreement.html")))

// loadedByThePage is a script or a stylesheet a page asks for by a plain
// address of this program. Modules are left as they are: a module is one
// thing by its address, and the others import it without a version.
var loadedByThePage = regexp.MustCompile(`(<script src="|<link rel="stylesheet" href=")(/(?:js|css)/[A-Za-z0-9_./-]+)"`)

/*
 * versioned is a page with each script and stylesheet address followed by
 * "?v=" and the first bytes of the hash of that file.
 *
 * The address changes exactly when the file does. So the answer to it can
 * be kept by the browser without ever asking again (assetHandler says so
 * only for an address whose version is the file's own), and the page of a
 * new version of the program, which is never kept, names new addresses.
 */
func versioned(page string) string {
	raw, err := assets.ReadFile(page)
	if err != nil {
		// A build-time mistake, as with the embed directive.
		panic(err)
	}

	return loadedByThePage.ReplaceAllStringFunc(string(raw), func(tag string) string {
		m := loadedByThePage.FindStringSubmatch(tag)

		a := assetAt(strings.TrimPrefix(m[2], "/"))
		if a == nil {
			return tag
		}

		return m[1] + m[2] + "?v=" + a.version + `"`
	})
}

// KeptForGood is what a browser is told about a file asked for by its own
// version: keep it, and do not ask again.
const KeptForGood = "private, max-age=31536000, immutable"

// asset is one file of the interface, as it is served.
type asset struct {
	raw []byte

	// version is the first bytes of the hash of the file, in hex: what its
	// ETag and its address in the page are made of.
	version string

	// kind is its Content-Type.
	kind string

	// small is the file through gzip, made the first time it is asked for
	// that way; nil for what is not text.
	small func() []byte
}

var (
	assetsMu sync.RWMutex
	assetsBy = map[string]*asset{}
)

// squeezes are the kinds of file worth sending compressed: text. Pictures
// and fonts are compressed already.
var squeezes = map[string]bool{".js": true, ".css": true, ".html": true, ".svg": true, ".json": true, ".txt": true, ".map": true}

/*
 * assetAt is the file at a path under assets, or nil for a folder and for
 * what is not there.
 *
 * The files are compiled into the binary and cannot change while it runs,
 * so each is read and hashed once.
 */
func assetAt(name string) *asset {
	assetsMu.RLock()
	a, known := assetsBy[name]
	assetsMu.RUnlock()

	if known {
		return a
	}

	raw, err := assets.ReadFile(path.Join("assets", name))
	if err != nil {
		return nil
	}

	sum := sha256.Sum256(raw)
	ext := path.Ext(name)

	a = &asset{raw: raw, version: hex.EncodeToString(sum[:8]), kind: mime.TypeByExtension(ext)}

	if a.kind == "" {
		a.kind = http.DetectContentType(raw)
	}

	if squeezes[ext] {
		a.small = compressed.Of(raw)
	}

	assetsMu.Lock()
	defer assetsMu.Unlock()

	// Two askers at once: the first one's is everybody's, so the
	// compressed copy is made once.
	if first, raced := assetsBy[name]; raced {
		return first
	}

	assetsBy[name] = a

	return a
}

// aPage is a file that is a template of a page, served only filled in.
var aPage = map[string]bool{"index.html": true, "agreement.html": true}

// assetHandler serves the interface.
//
// Every response carries a validator, and the reason is a bug that wasted a
// lot of time. The index said no-cache; the stylesheet and the scripts said
// nothing at all. A browser given no instruction caches heuristically and
// indefinitely, so the window kept running a version of console.js from several
// builds earlier — the server was serving the new file and nobody was reading
// it. Interface changes appeared not to work, repeatedly, for reasons that had
// nothing to do with the changes.
//
// A file asked for by its plain address is answered no-cache. That does not
// mean "do not store". It means revalidate before use, which with an ETag
// costs one 304 and guarantees the window is never running code older than
// the binary serving it.
//
// A file asked for by the address the page names (with "?v=" and the file's
// own version) is the one case that may be kept without asking: that address
// can never mean another file. Anything else after "?v=" (a page kept from
// another version of the program) is answered as a plain address is.
//
// Text is sent through gzip to whoever says it reads it and is not on this
// computer (see package compressed): the scripts, the stylesheet and the
// page are 2.6 MB as they are and 0.7 MB compressed, which is what a phone
// on the home network or through the tunnel waits for.
func assetHandler(logger *slog.Logger) http.Handler {
	sub, err := fs.Sub(assets, "assets")
	if err != nil {
		// Impossible unless the embed directive above is wrong, which is a
		// build-time mistake rather than a runtime condition.
		panic(err)
	}

	files := http.FileServer(http.FS(sub))
	staged := stage.Handler()
	faces := fonts.Handler()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" || r.URL.Path == "/agreement.html" {
			// Handled by the server so the name can be injected; see
			// Server.renderIndex.
			http.NotFound(w, r)

			return
		}

		// The scene the panels stand in, which setup's page shares.
		if strings.HasPrefix(r.URL.Path, stage.Prefix) {
			staged.ServeHTTP(w, r)

			return
		}

		// The faces both pages are drawn in, shared the same way.
		if strings.HasPrefix(r.URL.Path, fonts.Prefix) {
			faces.ServeHTTP(w, r)

			return
		}

		w.Header().Set("Cache-Control", "no-cache")

		/*
		 * A file is its own address, as written, and no other: an
		 * address that only tidies up to a file's name ("/index.html/",
		 * "/js//pace.js") is left to the file server, which sends it on
		 * or says it is not there. And the two pages are templates,
		 * never files: as files they are the markup before the name is
		 * filled in and before the terms are asked.
		 */
		name := strings.TrimPrefix(r.URL.Path, "/")

		var a *asset
		if "/"+name == path.Clean(r.URL.Path) && !aPage[name] {
			a = assetAt(name)
		}

		if a == nil {
			// A folder, or nothing: the file server says which.
			files.ServeHTTP(w, r)

			return
		}

		if v := r.URL.Query().Get("v"); v != "" && v == a.version {
			w.Header().Set("Cache-Control", KeptForGood)
		}

		compressed.Serve(w, r, a.version, a.kind, a.small, files)
	})
}

// renderIndex writes the page with the brain's name filled in.
func (s *Server) renderIndex(w http.ResponseWriter, r *http.Request) {
	name := s.brain.Settings().Name

	// What the person called it is theirs: somebody not let in, who is
	// given this page only to type a pairing code into, is not told.
	if who := s.whoIsAsking(r); name == "" || (!who.Here && !who.Known) {
		name = config.DefaultName
	}

	var buf bytes.Buffer

	page := indexTemplate
	if !s.termsAccepted() {
		page = agreementTemplate
	}

	if err := page.Execute(&buf, map[string]any{"Name": name}); err != nil {
		s.log.Error("rendering the interface failed", "error", err)
		http.Error(w, "The interface could not be rendered.", http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	/*
	 * The agreement is never kept: revalidated against the same start time,
	 * the console asked for after accepting would come back "not modified"
	 * and the browser would show the agreement it kept.
	 */
	if page == agreementTemplate {
		w.Header().Set("Cache-Control", "no-store")
		w.Write(buf.Bytes())

		return
	}

	// The page is built into the binary and changes only when the program does,
	// but a stale cached copy after an update would look like a bug, so it is
	// revalidated rather than cached.
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Add("Vary", "Accept-Encoding")

	/*
	 * Told apart by what is in it, never by a time. It used to be the
	 * moment the program started: an upgrade started with the clock
	 * behind was answered "not modified", and the browser kept the page
	 * of the version before, which names scripts it may keep for good.
	 * With no time given, a time the browser sends is not looked at.
	 */
	sum := sha256.Sum256(buf.Bytes())
	tag := hex.EncodeToString(sum[:8])

	// The page is a third of a megabyte of markup and a fifth of that
	// compressed. Made for each asking: it carries the name, and the
	// fastest setting takes a couple of milliseconds.
	if compressed.Wanted(r) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("ETag", `"`+tag+`-gz"`)

		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(compressed.Bytes(buf.Bytes(), gzip.BestSpeed)))

		return
	}

	w.Header().Set("ETag", `"`+tag+`"`)

	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(buf.Bytes()))
}
