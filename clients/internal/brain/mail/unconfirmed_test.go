package mail

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A server that has the whole message and goes away without a word may have
// taken it; one that refuses it has not, and one that took it and hangs up
// before the goodbye has.
func TestAMessageNobodyConfirmedMayHaveGone(t *testing.T) {
	web := httptest.NewTLSServer(http.NotFoundHandler())
	defer web.Close()

	roots := x509.NewCertPool()
	roots.AddCert(web.Certificate())

	for answer, want := range map[string]string{"": "unconfirmed", "554 5.7.1 not taken": "refused", "250 2.0.0 taken": ""} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}

		go serveOneMail(listener, web.TLS.Certificates, answer)

		err = deliver("127.0.0.1", listener.Addr().(*net.TCPAddr).Port, "alex@juniperprints.example", "made-up",
			"alex@juniperprints.example", []string{"mira@oakandquill.example"}, []byte("Subject: Hi\r\n\r\nHello\r\n"), roots)

		listener.Close()

		got := ""
		if errors.Is(err, ErrUnconfirmed) {
			got = "unconfirmed"
		} else if err != nil {
			got = "refused"
		}

		if got != want {
			t.Errorf("answer %q: %q (%v), want %q", answer, got, err, want)
		}
	}
}

// serveOneMail takes one message, answers it with answer (nothing: not at
// all) and hangs up.
func serveOneMail(listener net.Listener, certificates []tls.Certificate, answer string) {
	conn, err := listener.Accept()
	if err != nil {
		return
	}

	defer func() { conn.Close() }()

	in := bufio.NewReader(conn)
	say := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }

	say("220 ready")

	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}

		switch verb, _, _ := strings.Cut(strings.ToUpper(strings.TrimSpace(line)), " "); verb {
		case "EHLO":
			say("250-here\r\n250-STARTTLS\r\n250 AUTH PLAIN")
		case "STARTTLS":
			say("220 go on")

			conn = tls.Server(conn, &tls.Config{Certificates: certificates})
			in = bufio.NewReader(conn)
		case "AUTH":
			say("235 welcome")
		case "DATA":
			say("354 go on")

			for line != ".\r\n" {
				if line, err = in.ReadString('\n'); err != nil {
					return
				}
			}

			if answer != "" {
				say(answer)
			}

			return
		default:
			say("250 fine")
		}
	}
}
