package server

import (
	"net/http"
	"net/url"
	"strings"
)

// ReportTo is where a bad answer is reported: this program's maker.
const ReportTo = "office@pnscripts.com"

// longestLink is what Windows takes as one address (2 083 characters), with
// room for what a mail program puts around it.
const longestLink = 1900

// cutHere ends an answer that is longer than the address may be.
var cutHere = escaped("... (only the beginning fits here; paste the rest if it matters)")

/*
 * handleReportAnswer opens a message to the maker in this computer's own mail
 * program, about an answer that should not have been given.
 *
 * The answers come from a language model, so one can be offensive or
 * dangerous, and there has to be a way to say so (Microsoft Store policy
 * 11.16; every copy has it). Nothing is sent from here: the person sees the
 * message with the answer in it, takes out what they do not want to send, and
 * sends it or does not. The address is fixed; the page gives only the text.
 */
func (s *Server) handleReportAnswer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}

	if !decodeUpTo(w, r, &body, 1<<20) {
		return
	}

	if err := openOutside(reportLink(body.Text)); err != nil {
		failWith(w, http.StatusInternalServerError, "the mail program could not be opened: "+err.Error(), "mail")

		return
	}

	ok(w, map[string]string{"to": ReportTo})
}

// reportLink is the message as an address, the answer cut to what fits.
func reportLink(answer string) string {
	head := "mailto:" + ReportTo + "?subject=" + url.PathEscape("PN Scripts Assistant: an answer to report") +
		"&body=" + escaped("What is wrong with this answer:\r\n\r\n\r\nThe answer:\r\n")

	whole := strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(answer), "\r\n", "\n"), "\n", "\r\n")
	if out := head + escaped(whole); len(out) <= longestLink {
		return out
	}

	var text strings.Builder

	for _, letter := range whole {
		next := escaped(string(letter))

		if len(head)+text.Len()+len(next)+len(cutHere) > longestLink {
			text.WriteString(cutHere)

			break
		}

		text.WriteString(next)
	}

	return head + text.String()
}

// escaped is s for the body of a mailto address, where & and + mean something.
func escaped(s string) string {
	return strings.NewReplacer("&", "%26", "+", "%2B", "=", "%3D").Replace(url.PathEscape(s))
}
