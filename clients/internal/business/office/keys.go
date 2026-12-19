package office

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

/*
 * Keys of an office. Each is an Ed25519 key pair made on the computer that
 * uses it: the admin key on the computer that starts the office, a seat key
 * on each computer that joins. The private half stays in that computer's
 * brain, sealed; the public half is what the manifest names.
 *
 * A public key is written as 43 characters of base64url. Everything signed
 * in an office is signed together with a line that says what it is (the
 * purposes below), so a signature made for one kind of thing can never be
 * shown as a signature on another: a seat's signature under its request to
 * join is not its signature under an audit line that happens to have the
 * same bytes.
 */

// Key is a public key as the manifest writes it.
type Key string

// The purposes a signature is made for. Part of what is signed.
const (
	PurposeManifest = "pn-scripts-assistant office manifest 1"
	PurposeJoin     = "pn-scripts-assistant office join 1"
	PurposeEntry    = "pn-scripts-assistant office library entry 1"
	PurposeAudit    = "pn-scripts-assistant office audit line 1"
	PurposeRequest  = "pn-scripts-assistant office approval request 1"
	PurposeDecision = "pn-scripts-assistant office approval decision 1"
)

// NewKey makes a key pair.
func NewKey() (Key, ed25519.PrivateKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", nil, err
	}

	return Key(base64.RawURLEncoding.EncodeToString(pub)), priv, nil
}

// KeyOf is the public half of a private key, as the manifest writes it.
func KeyOf(priv ed25519.PrivateKey) Key {
	if len(priv) != ed25519.PrivateKeySize {
		return ""
	}

	return Key(base64.RawURLEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)))
}

// Valid reports whether k is a public key.
func (k Key) Valid() bool {
	_, ok := k.public()

	return ok
}

func (k Key) public() (ed25519.PublicKey, bool) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(string(k))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, false
	}

	return ed25519.PublicKey(raw), true
}

/*
 * PrivateText and PrivateFromText are a private key as the one line the
 * local, sealed state of a seat keeps. Never written anywhere else: not in
 * the office folder, not in a log, not on a page.
 */
func PrivateText(priv ed25519.PrivateKey) string {
	if len(priv) != ed25519.PrivateKeySize {
		return ""
	}

	return base64.RawURLEncoding.EncodeToString(priv.Seed())
}

// PrivateFromText reads what PrivateText wrote.
func PrivateFromText(text string) (ed25519.PrivateKey, error) {
	seed, err := base64.RawURLEncoding.Strict().DecodeString(text)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("office: not a kept key")
	}

	return ed25519.NewKeyFromSeed(seed), nil
}

/*
 * Fingerprint is a key short enough to read aloud: the first 80 bits of
 * its SHA-256 as sixteen letters and digits in four groups, in an alphabet
 * with no 0, 1, 8 or 9 to mistake for O, I or B.
 *
 * It is how trust in an office begins. A seat that joins pins the admin
 * key it found in the folder; the admin's page and the joiner's page both
 * show this, and two people who compare them over the telephone know the
 * folder was not swapped on the way. 80 bits is far more than anybody can
 * search for a second key with the same sixteen characters.
 */
func Fingerprint(k Key) string {
	pub, ok := k.public()
	if !ok {
		return ""
	}

	sum := sha256.Sum256(pub)
	text := base32.StdEncoding.EncodeToString(sum[:10])

	return text[0:4] + "-" + text[4:8] + "-" + text[8:12] + "-" + text[12:16]
}

// Sign is the signature of priv under msg, made for purpose.
func Sign(priv ed25519.PrivateKey, purpose string, msg []byte) (string, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return "", errors.New("office: not a signing key")
	}

	return base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, signedWith(purpose, msg))), nil
}

// Fits reports whether sig is the signature of k under msg, made for purpose.
func Fits(k Key, purpose string, msg []byte, sig string) bool {
	pub, ok := k.public()
	if !ok {
		return false
	}

	raw, err := base64.RawURLEncoding.Strict().DecodeString(sig)
	if err != nil || len(raw) != ed25519.SignatureSize {
		return false
	}

	return ed25519.Verify(pub, signedWith(purpose, msg), raw)
}

func signedWith(purpose string, msg []byte) []byte {
	out := make([]byte, 0, len(purpose)+1+len(msg))
	out = append(out, purpose...)
	out = append(out, '\n')

	return append(out, msg...)
}

/*
 * Ids. A seat, an office, a library entry, a rule and an approval request
 * are each named by an id that is also a file name in the office folder,
 * so an id is only ever lower case letters, digits and hyphens, begins
 * with a letter or digit and is at most forty characters: nothing that
 * means something to a file system.
 */
var idForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// ValidID reports whether id can name something in an office.
func ValidID(id string) bool {
	return idForm.MatchString(id) && !deviceName(id)
}

// NewID is a new random id that begins with prefix (a letter or two).
func NewID(prefix string) (string, error) {
	raw := make([]byte, 10)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	id := prefix + strings.ToLower(base32.StdEncoding.EncodeToString(raw))
	if !ValidID(id) {
		return "", fmt.Errorf("office: %q cannot begin an id", prefix)
	}

	return id, nil
}

// deviceName reports whether name, before its first full stop, is one of
// the names Windows keeps for devices: a file called nul.json is not a file
// there.
func deviceName(name string) bool {
	stem, _, _ := strings.Cut(strings.ToLower(name), ".")

	switch stem {
	case "con", "prn", "aux", "nul":
		return true
	}

	if len(stem) == 4 && (strings.HasPrefix(stem, "com") || strings.HasPrefix(stem, "lpt")) && stem[3] >= '0' && stem[3] <= '9' {
		return true
	}

	return false
}
