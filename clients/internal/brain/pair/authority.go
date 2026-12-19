package pair

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pn-scripts-assistant/internal/account"
	"pn-scripts-assistant/internal/brain/vault"
)

/*
 * An authority of this computer's own, for a phone that keeps the page as
 * an app.
 *
 * A browser that was told to go on past a warning shows the page, and
 * will not let that page be an app: no worker behind it, so no place on
 * the home screen that opens without the address bar, and no notices.
 * What it asks for is a certificate somebody it trusts has vouched for.
 * On a home network nobody can: no authority signs for 192.168.1.4.
 *
 * So the person may make this computer the authority, for this computer
 * alone, and tell the phone to trust it. That is a real thing to ask of a
 * phone, so the authority is made unable to do harm with it: it can vouch
 * only for addresses of a home network and for names that end in .local
 * (the Name Constraints of RFC 5280, marked critical, so a browser that
 * did not understand them would refuse it rather than ignore them). Its
 * key, read by somebody else, could still not pretend to be a bank.
 *
 * Made only when asked for (MakeAuthority). A brain without one goes on
 * with the certificate it signs for itself, and nothing changes for a
 * device that was told to go on past the warning.
 */

const (
	authorityFile    = "network-authority.crt"
	authorityKeyFile = "network-authority.key"
)

// HowLongALeafLasts is short, because a certificate vouched for by the
// authority is made again without anybody noticing, and phones refuse one
// that lasts longer than 825 days.
const HowLongALeafLasts = 397 * 24 * time.Hour

// remadeBefore is how long before its end a vouched-for certificate is
// made again.
const remadeBefore = 30 * 24 * time.Hour

// homeNetworks are the addresses the authority may vouch for: this
// computer itself, the private ranges of RFC 1918 and RFC 4193, the
// link-local ones, and the shared range (RFC 6598) the private networks
// between one person's devices use. Nothing that is an address on the
// internet.
var homeNetworks = []string{
	"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
	"169.254.0.0/16", "100.64.0.0/10",
	"::1/128", "fc00::/7", "fe80::/10",
}

func homeRanges() []*net.IPNet {
	out := make([]*net.IPNet, 0, len(homeNetworks))

	for _, written := range homeNetworks {
		_, network, err := net.ParseCIDR(written)
		if err != nil {
			panic("pair: " + written + " is not a network")
		}

		out = append(out, network)
	}

	return out
}

// homeNames are the names the authority may vouch for: localhost, and
// anything ending in .local. Not the computer's own bare name: a permitted
// name permits everything under it, and a computer called "dev" or "app"
// would make an authority for every site whose name ends so (review 1.1).
var homeNames = []string{"localhost", "local"}

// making is held while the authority or a certificate is made or read
// for making: the listener, the pairing door and the window ask at once,
// and a key of one must not be left with the certificate of another.
var making sync.Mutex

// AtHome reports whether the authority may vouch for name: an address of
// a home network, or a name of this computer on one.
func AtHome(name string) bool {
	if ip := net.ParseIP(name); ip != nil {
		for _, network := range homeRanges() {
			if network.Contains(ip) {
				return true
			}
		}

		return false
	}

	name = strings.ToLower(strings.TrimSuffix(name, "."))

	if name == "" {
		return false
	}

	// A name is localhost, or one that ends in .local. A bare name is not
	// vouched for (homeNames), so it is not at home either: a certificate
	// with one name outside the authority's limits is refused whole.
	return name == "localhost" || strings.HasSuffix(name, ".local")
}

// authorityThere reports whether an authority's certificate is in the
// brain and still good, whether or not its key can be read.
func authorityThere(root string) bool {
	raw, err := os.ReadFile(filepath.Join(root, authorityFile))
	if err != nil {
		return false
	}

	block, _ := pem.Decode(raw)
	if block == nil {
		return false
	}

	parsed, err := x509.ParseCertificate(block.Bytes)

	return err == nil && parsed.IsCA && time.Now().Before(parsed.NotAfter)
}

// HasAuthority reports whether this brain has an authority of its own.
func HasAuthority(root string) bool {
	_, _, err := loadAuthority(root)

	return err == nil
}

func loadAuthority(root string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certificate, err := os.ReadFile(filepath.Join(root, authorityFile))
	if err != nil {
		return nil, nil, err
	}

	// The key is sealed in a sealed brain (MakeAuthority), and read only
	// with the brain's own key.
	sealed, err := vault.ReadFile(filepath.Join(root, authorityKeyFile))
	if err != nil {
		return nil, nil, err
	}

	loaded, err := tls.X509KeyPair(certificate, sealed)
	if err != nil {
		return nil, nil, err
	}

	parsed, err := x509.ParseCertificate(loaded.Certificate[0])
	if err != nil {
		return nil, nil, err
	}

	if !parsed.IsCA || time.Now().After(parsed.NotAfter) {
		return nil, nil, fmt.Errorf("the authority has ended")
	}

	key, ok := loaded.PrivateKey.(*ecdsa.PrivateKey)
	if !ok {
		return nil, nil, fmt.Errorf("the authority's key is not one this program made")
	}

	return parsed, key, nil
}

/*
 * MakeAuthority gives this brain an authority of its own, and returns the
 * one it has when there is one already: asking twice must not make the
 * phone that trusts the first one a stranger again.
 */
func MakeAuthority(root string) (*x509.Certificate, error) {
	making.Lock()
	defer making.Unlock()

	existing, _, err := loadAuthority(root)
	if err == nil {
		return existing, nil
	}

	// One that is there and cannot be read just now is not replaced: every
	// phone that trusts it would become a stranger.
	if authorityThere(root) {
		return nil, fmt.Errorf("%w: %w", ErrAuthorityUnreadable, err)
	}

	return makeAuthority(root)
}

// ErrAuthorityUnreadable is said when the authority's certificate is in
// the brain and its key cannot be read.
var ErrAuthorityUnreadable = errors.New("the authority of this computer is there and cannot be read")

// AuthorityUnreadable reports an authority whose certificate is there
// and whose key cannot be read: the drive is not whole just now, or the
// key is gone for good. Only the person can tell which.
func AuthorityUnreadable(root string) bool {
	if _, _, err := loadAuthority(root); err == nil {
		return false
	}

	return authorityThere(root)
}

/*
 * MakeAuthorityAgain starts over, when the person says so: an authority
 * that cannot be read is put aside and a new one made, with a new
 * certificate under it at the next asking. Every phone that trusted the
 * old one meets a stranger until it is handed the new one, which is why
 * nothing but the person's own word does this. One that can be read is
 * returned as it is.
 */
func MakeAuthorityAgain(root string) (*x509.Certificate, error) {
	making.Lock()
	defer making.Unlock()

	if existing, _, err := loadAuthority(root); err == nil {
		return existing, nil
	}

	// The certificate first: without it there is no authority, and a
	// stop in the middle leaves what MakeAuthority makes whole again.
	for _, old := range []string{authorityFile, authorityKeyFile} {
		if err := os.Remove(filepath.Join(root, old)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("putting the old authority aside: %w", err)
		}
	}

	return makeAuthority(root)
}

// makeAuthority makes the authority and writes it. The caller holds the lock.
func makeAuthority(root string) (*x509.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("making a key: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}

	template := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "PN Scripts Assistant on " + thisComputer(),
			Organization: []string{"PN Scripts Assistant, this computer only"},
		},
		NotBefore: time.Now().Add(-time.Hour),
		NotAfter:  time.Now().Add(HowLongACertificateLasts),

		// It signs certificates and nothing else, and none of those may
		// sign in turn.
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,

		// For servers only: a reader that follows the usage down the
		// chain believes nothing else it signs, not mail and not programs.
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},

		// One extension, critical: names, addresses, and for mail and
		// page addresses nothing outside this computer.
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         append([]string{}, homeNames...),
		PermittedIPRanges:           homeRanges(),
		PermittedEmailAddresses:     []string{"localhost"},
		PermittedURIDomains:         []string{"localhost"},
	}

	body, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("making the authority: %w", err)
	}

	encodedKey, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}

	// The key first, as for the certificate itself: a key alone is made
	// again, a certificate alone is a start that fails.
	//
	// Sealed with the brain when the brain is sealed (vault.WriteFile): a
	// phone that trusts this authority believes whoever holds this key, at
	// any address of a home network, with no warning. A brain carried on a
	// stick must not hand that to whoever picks the stick up.
	if err := vault.WriteFile(filepath.Join(root, authorityKeyFile),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: encodedKey}), 0o600); err != nil {
		return nil, fmt.Errorf("writing the authority's key: %w", err)
	}

	if err := writeOwn(filepath.Join(root, authorityFile),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: body})); err != nil {
		return nil, fmt.Errorf("writing the authority: %w", err)
	}

	made, _, err := loadAuthority(root)

	return made, err
}

// writeOwn writes a file only its owner reads, whole or not at all.
func writeOwn(path string, body []byte) error {
	account.Guard(path)

	temporary := path + ".new"

	if err := os.WriteFile(temporary, body, 0o600); err != nil {
		return err
	}

	if err := os.Rename(temporary, path); err != nil {
		os.Remove(temporary)

		return err
	}

	return nil
}

// thisComputer is the computer's name for the authority's own name, so a
// phone that trusts two computers shows which is which. Its network name,
// which is not its owner's.
func thisComputer() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return "this computer"
	}

	return host
}

// AuthorityPEM is the authority's certificate as a phone installs it;
// never its key.
func AuthorityPEM(root string) ([]byte, error) {
	authority, _, err := loadAuthority(root)
	if err != nil {
		return nil, err
	}

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: authority.Raw}), nil
}

// AuthorityFingerprint is what somebody compares on the phone before
// trusting the authority; empty when there is none.
func AuthorityFingerprint(root string) string {
	authority, _, err := loadAuthority(root)
	if err != nil {
		return ""
	}

	return pairs(sha256.Sum256(authority.Raw))
}

func pairs(sum [32]byte) string {
	raw := strings.ToUpper(hex.EncodeToString(sum[:]))

	var out strings.Builder

	for i := 0; i < len(raw); i += 2 {
		if i > 0 {
			out.WriteString(":")
		}

		out.WriteString(raw[i : i+2])
	}

	return out.String()
}

// vouchedFor reports whether a certificate was signed by the authority
// and has long enough left.
func vouchedFor(certificate *tls.Certificate, authority *x509.Certificate) bool {
	if certificate == nil || certificate.Leaf == nil {
		return false
	}

	if certificate.Leaf.CheckSignatureFrom(authority) != nil {
		return false
	}

	return time.Until(certificate.Leaf.NotAfter) > remadeBefore
}

// atHomeOnly keeps the names the authority may vouch for. One name
// outside them would make a browser refuse the whole certificate.
func atHomeOnly(names []string) []string {
	out := make([]string, 0, len(names))

	for _, name := range names {
		if !AtHome(name) {
			continue
		}

		// Names in small letters, as the authority's own limits are
		// written; an address as it is.
		if net.ParseIP(name) == nil {
			name = strings.ToLower(name)
		}

		out = append(out, name)
	}

	return out
}

// makeUnder makes this machine's certificate, vouched for by its authority.
func makeUnder(root string, names []string, authority *x509.Certificate, authorityKey *ecdsa.PrivateKey) (*tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("making a key: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}

	template := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "PN Scripts Assistant"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(HowLongALeafLasts),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}

	for _, name := range names {
		if ip := net.ParseIP(name); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)

			continue
		}

		template.DNSNames = append(template.DNSNames, name)
	}

	body, err := x509.CreateCertificate(rand.Reader, &template, authority, &key.PublicKey, authorityKey)
	if err != nil {
		return nil, fmt.Errorf("making a certificate: %w", err)
	}

	encodedKey, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}

	// Sealed with the brain, as the authority's own key is.
	if err := vault.WriteFile(filepath.Join(root, keyFile),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: encodedKey}), 0o600); err != nil {
		return nil, fmt.Errorf("writing the key: %w", err)
	}

	if err := writeOwn(filepath.Join(root, certificateFile),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: body})); err != nil {
		return nil, fmt.Errorf("writing the certificate: %w", err)
	}

	return load(root)
}
