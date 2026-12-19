package licence

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

/*
 * The table of trusted keys is exactly this. A key added to it is somebody
 * who can issue licences; a key changed in it is every licence sold so far
 * ending on the next update. Either is a decision, made here in two places
 * on purpose.
 */
var expected = map[string]string{
	"pn-2026-1": "OiXjJPEfW_wgB8Hb8Lzs3NI9DcYT1B7WdmBdzCSis0c",
}

func TestTheTrustedKeysAreTheOnesExpected(t *testing.T) {
	if len(trusted) != len(expected) {
		t.Fatalf("%d trusted keys, %d expected", len(trusted), len(expected))
	}

	for kid, want := range expected {
		if trusted[kid] != want {
			t.Errorf("%s is %q, expected %q", kid, trusted[kid], want)
		}

		if key, ok := trustedKey(kid); !ok || len(key) != ed25519.PublicKeySize {
			t.Errorf("%s is not a public key", kid)
		}
	}
}

// What could be a key written down: base64 (either alphabet) or hex, long
// enough to hold 32 bytes.
var (
	base64Run = regexp.MustCompile(`[A-Za-z0-9+/_-]{43,88}`)
	hexRun    = regexp.MustCompile(`[0-9a-fA-F]{64,128}`)
)

// privateOf reports whether raw is the private half of pub: the 32 byte
// seed, or the 64 bytes Go keeps (seed, then public key).
func privateOf(raw []byte, pub ed25519.PublicKey) bool {
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw).Public().(ed25519.PublicKey).Equal(pub)
	case ed25519.PrivateKeySize:
		return ed25519.NewKeyFromSeed(raw[:ed25519.SeedSize]).Public().(ed25519.PublicKey).Equal(pub)
	}

	return false
}

func decodings(token string) [][]byte {
	var out [][]byte

	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.RawStdEncoding} {
		if raw, err := enc.DecodeString(strings.TrimRight(token, "=")); err == nil {
			out = append(out, raw)
		}
	}

	if raw, err := hex.DecodeString(token); err == nil {
		out = append(out, raw)
	}

	return out
}

/*
 * No file of the repository holds the private half of a trusted key: not a
 * source file, not a test, not a document. The tests make their own keys
 * when they run. This reads every file, so it also covers one added
 * tomorrow.
 */
func TestNoFileOfTheRepositoryHoldsThePrivateHalfOfATrustedKey(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")

	if _, err := os.Stat(filepath.Join(root, "clients", "go.mod")); err != nil {
		t.Fatalf("the repository is not where this test looks: %v", err)
	}

	var keys []ed25519.PublicKey

	for kid := range expected {
		key, ok := trustedKey(kid)
		if !ok {
			t.Fatalf("%s is not a key", kid)
		}

		keys = append(keys, key)
	}

	// The check itself is checked: a seed made here is found by it.
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i * 7)
	}

	made := ed25519.NewKeyFromSeed(seed)
	madePub := made.Public().(ed25519.PublicKey)

	for _, written := range []string{
		base64.RawURLEncoding.EncodeToString(seed), base64.StdEncoding.EncodeToString(made), hex.EncodeToString(seed), hex.EncodeToString(made),
	} {
		if !holdsPrivate([]byte("key = \""+written+"\"\n"), []ed25519.PublicKey{madePub}) {
			t.Fatalf("the check does not find a private key written as %d characters", len(written))
		}
	}

	files := 0

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			switch d.Name() {
			case ".git", "build", "dist", "node_modules":
				return filepath.SkipDir
			}

			return nil
		}

		if !d.Type().IsRegular() {
			return nil
		}

		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		files++

		if holdsPrivate(raw, keys) {
			rel, _ := filepath.Rel(root, path)
			t.Errorf("%s holds the private half of a trusted signing key", filepath.ToSlash(rel))
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if files < 500 {
		t.Fatalf("only %d files were read: this is not the repository", files)
	}
}

func holdsPrivate(raw []byte, keys []ed25519.PublicKey) bool {
	text := string(raw)

	for _, run := range [][]string{base64Run.FindAllString(text, -1), hexRun.FindAllString(text, -1)} {
		for _, token := range run {
			for _, decoded := range decodings(token) {
				for _, key := range keys {
					if privateOf(decoded, key) {
						return true
					}
				}
			}
		}
	}

	return false
}
