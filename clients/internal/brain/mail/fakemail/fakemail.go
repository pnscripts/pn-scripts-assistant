/*
 * Package fakemail is a stand-in mail server on loopback, for tests and the
 * interface harness: IMAP over TLS and SMTP with STARTTLS, both with a
 * certificate of their own. Nothing it is given leaves the process; what was
 * "sent" is kept in Sent, what was moved is moved in its folders.
 *
 * It speaks as much of each protocol as package mail uses, no more, and it
 * is never imported by the program itself.
 */
package fakemail

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Message is one message in a folder.
type Message struct {
	UID     int
	Header  string // "From: …\r\nSubject: …\r\n", each line ending in CRLF
	Body    string
	Seen    bool
	Deleted bool
}

// Server is the stand-in.
type Server struct {
	// IMAPAddr and SMTPAddr are host:port on 127.0.0.1.
	IMAPAddr, SMTPAddr string

	// Roots trusts the certificate both serve with; PEM is it as a file.
	Roots *x509.CertPool
	PEM   []byte

	// Move and UIDPlus are what IMAP says it can do (both by default).
	Move, UIDPlus bool

	// Awkward makes FETCH replies as a server may lawfully send them: an
	// unsolicited FETCH of the first message (its flags and UID) before
	// the one asked for, and the UID after the header literal.
	Awkward bool

	// AwkwardAfter sends the unsolicited FETCH (with a UID) after the reply
	// asked for, whose UID follows its header literal.
	AwkwardAfter bool

	mu      sync.Mutex
	folders map[string][]*Message
	order   []string
	special map[string]string // folder -> "\Junk"
	nextUID int
	sent    []string
	cmds    []string

	tlsConf   *tls.Config
	listeners []net.Listener
	wg        sync.WaitGroup
}

// Start serves on two loopback ports until Close.
func Start() (*Server, error) {
	cert, pemBytes, err := selfSigned()
	if err != nil {
		return nil, err
	}

	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pemBytes)

	s := &Server{Roots: pool, PEM: pemBytes, Move: true, UIDPlus: true,
		folders: map[string][]*Message{}, special: map[string]string{}, nextUID: 100,
		tlsConf: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}

	s.AddFolder("INBOX", "")

	imapL, err := tls.Listen("tcp", "127.0.0.1:0", s.tlsConf)
	if err != nil {
		return nil, err
	}

	smtpL, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		imapL.Close()

		return nil, err
	}

	s.IMAPAddr, s.SMTPAddr = imapL.Addr().String(), smtpL.Addr().String()
	s.listeners = []net.Listener{imapL, smtpL}

	s.serve(imapL, s.imap)
	s.serve(smtpL, s.smtp)

	return s, nil
}

func (s *Server) serve(l net.Listener, handle func(net.Conn)) {
	s.wg.Add(1)

	go func() {
		defer s.wg.Done()

		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}

			s.wg.Add(1)

			go func() {
				defer s.wg.Done()
				defer conn.Close()

				_ = conn.SetDeadline(time.Now().Add(time.Minute))
				handle(conn)
			}()
		}
	}()
}

// Close stops both and waits for every connection to end.
func (s *Server) Close() {
	for _, l := range s.listeners {
		l.Close()
	}

	s.wg.Wait()
}

// Port is the port of an address.
func Port(addr string) int {
	_, p, _ := net.SplitHostPort(addr)
	n, _ := strconv.Atoi(p)

	return n
}

// AddFolder makes a folder; special is "\Junk" or "".
func (s *Server) AddFolder(name, special string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.folders[name]; !ok {
		s.folders[name] = nil
		s.order = append(s.order, name)
	}

	if special != "" {
		s.special[name] = special
	}
}

// Add puts a message at the end of a folder and gives its UID.
func (s *Server) Add(folder string, header map[string]string, body string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	var b strings.Builder

	for _, name := range []string{"From", "Reply-To", "To", "Subject", "Date", "Message-ID", "List-Unsubscribe", "Received", "Return-Path"} {
		if v, ok := header[name]; ok {
			b.WriteString(name + ": " + v + "\r\n")
		}
	}

	s.nextUID++
	s.folders[folder] = append(s.folders[folder], &Message{UID: s.nextUID, Header: b.String(), Body: body})

	return s.nextUID
}

// Folder is the subjects in a folder, in order.
func (s *Server) Folder(name string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	var out []string

	for _, m := range s.folders[name] {
		if m.Deleted {
			continue
		}

		out = append(out, headerValue(m.Header, "Subject"))
	}

	return out
}

// Sent is every message the SMTP side took, whole.
func (s *Server) Sent() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.sent...)
}

// Commands is every IMAP command received, in order, without its tag.
func (s *Server) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.cmds...)
}

func headerValue(header, name string) string {
	for _, line := range strings.Split(header, "\r\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(k, name) {
			return strings.TrimSpace(v)
		}
	}

	return ""
}

var (
	fetchCmd = regexp.MustCompile(`(?i)^FETCH (\d+)(?::(\d+))? \((.*)\)$`)
	fieldsIn = regexp.MustCompile(`(?i)HEADER\.FIELDS \(([^)]*)\)`)
)

func (s *Server) imap(conn net.Conn) {
	r := bufio.NewReader(conn)
	w := func(format string, args ...any) { fmt.Fprintf(conn, format+"\r\n", args...) }

	w("* OK fake IMAP ready")

	selected := ""

	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}

		line = strings.TrimRight(line, "\r\n")

		tag, cmd, _ := strings.Cut(line, " ")

		s.mu.Lock()
		s.cmds = append(s.cmds, cmd)
		s.mu.Unlock()

		verb := strings.ToUpper(strings.Fields(cmd + " x")[0])

		switch {
		case verb == "LOGOUT":
			w("* BYE")
			w("%s OK", tag)

			return
		case verb == "CAPABILITY":
			caps := "IMAP4rev1"
			if s.Move {
				caps += " MOVE"
			}

			if s.UIDPlus {
				caps += " UIDPLUS"
			}

			w("* CAPABILITY %s", caps)
			w("%s OK", tag)
		case verb == "LOGIN":
			w("%s OK logged in", tag)
		case verb == "SELECT" || verb == "EXAMINE":
			name, _ := strconv.Unquote(strings.TrimSpace(cmd[len(verb):]))

			s.mu.Lock()
			list, ok := s.folders[name]
			s.mu.Unlock()

			if !ok {
				w("%s NO no such folder", tag)

				continue
			}

			selected = name
			w("* %d EXISTS", len(list))
			w("%s OK", tag)
		case verb == "LIST":
			s.mu.Lock()
			for _, name := range s.order {
				attrs := `\HasNoChildren`
				if sp := s.special[name]; sp != "" {
					attrs += " " + sp
				}

				w(`* LIST (%s) "/" %s`, attrs, strconv.Quote(name))
			}
			s.mu.Unlock()
			w("%s OK", tag)
		case verb == "FETCH":
			s.fetch(conn, tag, cmd, selected)
		case verb == "UID":
			s.uid(w, tag, strings.TrimSpace(cmd[3:]), selected)
		default:
			w("%s BAD unknown", tag)
		}
	}
}

func (s *Server) fetch(conn net.Conn, tag, cmd, folder string) {
	m := fetchCmd.FindStringSubmatch(cmd)
	if m == nil {
		fmt.Fprintf(conn, "%s BAD fetch\r\n", tag)

		return
	}

	from, _ := strconv.Atoi(m[1])
	to := from

	if m[2] != "" {
		to, _ = strconv.Atoi(m[2])
	}

	items := strings.ToUpper(m[3])

	s.mu.Lock()
	list := s.folders[folder]
	s.mu.Unlock()

	if s.Awkward && len(list) > 0 && from != 1 {
		fmt.Fprintf(conn, "* 1 FETCH (UID %d FLAGS (\\Seen))\r\n", list[0].UID)
	}

	for n := from; n <= to && n <= len(list); n++ {
		if n < 1 {
			continue
		}

		msg := list[n-1]

		var head strings.Builder
		fmt.Fprintf(&head, "* %d FETCH (", n)

		if strings.Contains(items, "UID") && !s.Awkward && !s.AwkwardAfter {
			fmt.Fprintf(&head, "UID %d ", msg.UID)
		}

		if strings.Contains(items, "FLAGS") {
			if msg.Seen {
				head.WriteString(`FLAGS (\Seen) `)
			} else {
				head.WriteString("FLAGS () ")
			}
		}

		switch {
		case strings.Contains(items, "BODY.PEEK[HEADER]"):
			block := msg.Header + "\r\n"
			fmt.Fprintf(conn, "%sBODY[HEADER] {%d}\r\n%s)\r\n", head.String(), len(block), block)
		case strings.Contains(items, "HEADER.FIELDS"):
			want := map[string]bool{}

			if f := fieldsIn.FindStringSubmatch(items); f != nil {
				for _, name := range strings.Fields(f[1]) {
					want[strings.ToUpper(name)] = true
				}
			}

			var block strings.Builder

			for _, l := range strings.Split(msg.Header, "\r\n") {
				if k, _, ok := strings.Cut(l, ":"); ok && want[strings.ToUpper(k)] {
					block.WriteString(l + "\r\n")
				}
			}

			block.WriteString("\r\n")
			fmt.Fprintf(conn, "%sBODY[HEADER.FIELDS] {%d}\r\n%s", head.String(), block.Len(), block.String())

			if strings.Contains(items, "BODY.PEEK[TEXT]") {
				fmt.Fprintf(conn, " BODY[TEXT] {%d}\r\n%s", len(msg.Body), msg.Body)
			}

			if strings.Contains(items, "UID") && (s.Awkward || s.AwkwardAfter) {
				fmt.Fprintf(conn, " UID %d", msg.UID)
			}

			fmt.Fprintf(conn, ")\r\n")
		default:
			fmt.Fprintf(conn, "%s)\r\n", strings.TrimSpace(head.String()))
		}
	}

	if s.AwkwardAfter && len(list) > 0 && from != 1 {
		fmt.Fprintf(conn, "* 1 FETCH (UID %d FLAGS (\\Seen))\r\n", list[0].UID)
	}

	fmt.Fprintf(conn, "%s OK\r\n", tag)
}

func (s *Server) uid(w func(string, ...any), tag, cmd, folder string) {
	fields := strings.Fields(cmd)
	if len(fields) < 2 {
		w("%s BAD uid", tag)

		return
	}

	verb := strings.ToUpper(fields[0])
	uid, _ := strconv.Atoi(fields[1])
	target := ""

	if len(fields) >= 3 {
		target, _ = strconv.Unquote(strings.Join(fields[2:], " "))
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1

	for i, m := range s.folders[folder] {
		if m.UID == uid {
			idx = i
		}
	}

	if idx < 0 {
		w("%s NO no such message", tag)

		return
	}

	msg := s.folders[folder][idx]

	switch verb {
	case "MOVE", "COPY":
		if (verb == "MOVE" && !s.Move) || (verb == "COPY" && target == "") {
			w("%s BAD", tag)

			return
		}

		if _, ok := s.folders[target]; !ok {
			w("%s NO [TRYCREATE] no such folder", tag)

			return
		}

		cp := *msg
		cp.Deleted = false
		s.nextUID++
		cp.UID = s.nextUID
		s.folders[target] = append(s.folders[target], &cp)

		if verb == "MOVE" {
			s.folders[folder] = append(s.folders[folder][:idx], s.folders[folder][idx+1:]...)
			w("* %d EXPUNGE", idx+1)
		}

		w("%s OK", tag)
	case "STORE":
		msg.Deleted = true
		w("%s OK", tag)
	case "EXPUNGE":
		if !s.UIDPlus || !msg.Deleted {
			w("%s BAD", tag)

			return
		}

		s.folders[folder] = append(s.folders[folder][:idx], s.folders[folder][idx+1:]...)
		w("* %d EXPUNGE", idx+1)
		w("%s OK", tag)
	default:
		w("%s BAD", tag)
	}
}

func (s *Server) smtp(conn net.Conn) {
	r := bufio.NewReader(conn)
	w := func(line string) { fmt.Fprintf(conn, "%s\r\n", line) }
	secure := false

	w("220 fake SMTP ready")

	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}

		line = strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(strings.Fields(line + " x")[0])

		switch verb {
		case "EHLO", "HELO":
			if secure {
				w("250-fake")
				w("250 AUTH PLAIN")
			} else {
				w("250-fake")
				w("250 STARTTLS")
			}
		case "STARTTLS":
			w("220 go ahead")

			tconn := tls.Server(conn, s.tlsConf)
			if err := tconn.Handshake(); err != nil {
				return
			}

			conn, r, secure = tconn, bufio.NewReader(tconn), true
			w = func(line string) { fmt.Fprintf(conn, "%s\r\n", line) }
		case "AUTH":
			if _, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(line[4:], " PLAIN"))); err != nil {
				w("535 bad")

				continue
			}

			w("235 ok")
		case "MAIL", "RCPT", "RSET", "NOOP":
			w("250 ok")
		case "DATA":
			w("354 go on")

			var b strings.Builder

			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}

				if l == ".\r\n" {
					break
				}

				b.WriteString(strings.TrimPrefix(l, "."))
			}

			s.mu.Lock()
			s.sent = append(s.sent, b.String())
			s.mu.Unlock()
			w("250 queued")
		case "QUIT":
			w("221 bye")

			return
		default:
			w("502 no")
		}
	}
}

func selfSigned() (tls.Certificate, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "fake mail"},
		NotBefore:    time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA:        true, BasicConstraintsValid: true,
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:    []string{"localhost"},
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	cert, err := tls.X509KeyPair(certPEM, keyPEM)

	return cert, certPEM, err
}
