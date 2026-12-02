package mcpauth

import "strings"

// Challenge is what a server's Bearer challenge says (RFC 6750, RFC 9728).
type Challenge struct {
	ResourceMetadata string
	Scope            string
	Error            string
	Description      string
}

/*
 * ParseChallenge reads the Bearer challenge among WWW-Authenticate values.
 * Several schemes may share a value; parameters of the others are ignored.
 */
func ParseChallenge(values []string) (Challenge, bool) {
	for _, v := range values {
		var c Challenge

		found, scheme := false, ""

		for i := 0; i < len(v); {
			if v[i] == ' ' || v[i] == '\t' || v[i] == ',' {
				i++

				continue
			}

			tok, j := readToken(v, i)
			if tok == "" {
				i++

				continue
			}

			k := skipSpace(v, j)

			if k < len(v) && v[k] == '=' {
				val, n := readValue(v, skipSpace(v, k+1))

				if strings.EqualFold(scheme, "bearer") {
					switch strings.ToLower(tok) {
					case "resource_metadata":
						c.ResourceMetadata = val
					case "scope":
						c.Scope = val
					case "error":
						c.Error = val
					case "error_description":
						c.Description = val
					}
				}

				i = n

				continue
			}

			if found {
				return c, true
			}

			scheme, i = tok, j
			found = strings.EqualFold(tok, "bearer")
		}

		if found {
			return c, true
		}
	}

	return Challenge{}, false
}

func tokenChar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.IndexByte("!#$%&'*+-.^_`|~", b) >= 0
}

func readToken(v string, i int) (string, int) {
	j := i
	for j < len(v) && tokenChar(v[j]) {
		j++
	}

	return v[i:j], j
}

func skipSpace(v string, i int) int {
	for i < len(v) && (v[i] == ' ' || v[i] == '\t') {
		i++
	}

	return i
}

func readValue(v string, i int) (string, int) {
	if i >= len(v) || v[i] != '"' {
		// A token, or the padding of a token68.
		tok, j := readToken(v, i)
		for j < len(v) && v[j] == '=' {
			j++
		}

		return tok, j
	}

	var b strings.Builder

	for j := i + 1; j < len(v); j++ {
		switch v[j] {
		case '\\':
			if j+1 < len(v) {
				j++
				b.WriteByte(v[j])
			}
		case '"':
			return b.String(), j + 1
		default:
			b.WriteByte(v[j])
		}
	}

	return b.String(), len(v)
}
