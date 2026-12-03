package mcpauth

import (
	_ "embed"
	"net"
	"strconv"
)

/*
 * This program's client ID metadata document (the MCP authorization
 * specification's first way to name a client, draft-ietf-oauth-client-id-
 * metadata-document): an address of its own that a sign-in service reads to
 * learn the program's name and where its answers may go. A sign-in service
 * that says it reads such documents (client_id_metadata_document_supported)
 * is given that address as the client id, and nothing is registered with it.
 *
 * The document is published from client.json by the Apt repository workflow
 * on GitHub Pages, byte for byte this file; the workflow reads it back from
 * its address after publishing it.
 *
 * Its answers come back to this computer on DocumentPort, the port the
 * document names, so a service that compares the address exactly takes
 * them. When another program holds that port, a service that also lets
 * programs register is used that way, on a free port; one that does not is
 * given the document anyway, with a free port, which the document's line
 * without a port allows a service that follows RFC 9700 (it must let a
 * program on this computer choose its port).
 */

// ClientDocument is this program's client id at services that read documents.
const ClientDocument = "https://pnscripts.github.io/pn-scripts-assistant/oauth/client.json"

// DocumentPort is the port of this computer the document names for answers.
const DocumentPort = 47380

//go:embed client.json
var clientDocument []byte

// Document is the published document, as written.
func Document() []byte { return append([]byte(nil), clientDocument...) }

// documentRedirect is the answer address the document names first.
func documentRedirect(port int) string {
	return "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + "/callback"
}
