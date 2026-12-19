package pair

import (
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A brain nobody asked an authority of keeps signing for itself, so a
// device that went on past the warning is not asked again by an upgrade.
func TestWithoutAnAuthorityTheCertificateStaysItsOwn(t *testing.T) {
	root := t.TempDir()

	first, err := Certificate(root)
	if err != nil {
		t.Fatal(err)
	}

	if HasAuthority(root) {
		t.Fatal("an authority was made that nobody asked for")
	}

	if first.Leaf.CheckSignature(first.Leaf.SignatureAlgorithm, first.Leaf.RawTBSCertificate, first.Leaf.Signature) != nil {
		t.Error("the certificate is not signed by itself")
	}

	again, err := Certificate(root)
	if err != nil {
		t.Fatal(err)
	}

	if Fingerprint(first) != Fingerprint(again) {
		t.Error("the certificate changed between two looks: every device would warn again")
	}

	if AuthorityFingerprint(root) != "" {
		t.Error("a fingerprint of an authority that is not there")
	}
}

func parsedAuthority(t *testing.T, root string) *x509.Certificate {
	t.Helper()

	body, err := AuthorityPEM(root)
	if err != nil {
		t.Fatal(err)
	}

	block, rest := pem.Decode(body)
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
		t.Fatalf("what a phone is handed is not one certificate: %q", body)
	}

	authority, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}

	return authority
}

// What the phone trusts is trusted for this computer at home, and for
// nothing else: it could not vouch for a site on the internet.
func TestTheAuthorityVouchesOnlyForAHomeNetwork(t *testing.T) {
	root := t.TempDir()

	if _, err := MakeAuthority(root); err != nil {
		t.Fatal(err)
	}

	authority := parsedAuthority(t, root)

	if !authority.IsCA || !authority.MaxPathLenZero {
		t.Error("it is not an authority that signs certificates and nothing below them")
	}

	if authority.KeyUsage != x509.KeyUsageCertSign {
		t.Errorf("its key is for more than signing certificates: %v", authority.KeyUsage)
	}

	if !authority.PermittedDNSDomainsCritical {
		t.Error("its limits are not marked critical: a reader that does not know them would ignore them")
	}

	if len(authority.PermittedIPRanges) == 0 || len(authority.PermittedDNSDomains) == 0 {
		t.Fatal("it has no limits at all")
	}

	for _, network := range authority.PermittedIPRanges {
		for _, outside := range []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "2606:4700:4700::1111"} {
			if network.Contains(net.ParseIP(outside)) {
				t.Errorf("it may vouch for %s, an address on the internet (%s)", outside, network)
			}
		}
	}

	for _, name := range authority.PermittedDNSDomains {
		if name != "localhost" && name != "local" && containsDot(name) {
			t.Errorf("it may vouch for the name %q", name)
		}
	}

	// And the proof by the reader itself: a certificate for a site on the
	// internet, signed with the authority's real key, is refused.
	_, key, err := loadAuthority(root)
	if err != nil {
		t.Fatal(err)
	}

	pool := x509.NewCertPool()
	pool.AddCert(authority)

	for _, names := range [][]string{{"bank.example.com"}, {"8.8.8.8"}, {"192.168.1.4", "bank.example.com"}} {
		scratch := t.TempDir()

		forged, err := makeUnder(scratch, names, authority, key)
		if err != nil {
			t.Fatal(err)
		}

		for _, asked := range names {
			_, err = forged.Leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: asked})
			if err == nil {
				t.Errorf("a certificate naming %v was believed for %s", names, asked)
			}
		}
	}

	if info, err := os.Stat(filepath.Join(root, authorityKeyFile)); err != nil || info.Mode().Perm() != 0o600 {
		if !onWindows {
			t.Errorf("the authority's key is readable by others: %v %v", info, err)
		}
	}
}

func containsDot(s string) bool {
	for _, c := range s {
		if c == '.' {
			return true
		}
	}

	return false
}

// With an authority, the certificate is vouched for by it and a reader
// that trusts the authority believes it for this computer's addresses.
func TestAPhoneThatTruststheAuthorityBelievesTheCertificate(t *testing.T) {
	root := t.TempDir()

	before, err := Certificate(root)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := MakeAuthority(root); err != nil {
		t.Fatal(err)
	}

	after, err := Certificate(root)
	if err != nil {
		t.Fatal(err)
	}

	if Fingerprint(before) == Fingerprint(after) {
		t.Fatal("the certificate is still the one that signs for itself")
	}

	if after.Leaf.IsCA {
		t.Error("the certificate could sign others")
	}

	if left := time.Until(after.Leaf.NotAfter); left > 825*24*time.Hour {
		t.Errorf("it lasts %s: phones refuse more than 825 days", left)
	}

	pool := x509.NewCertPool()
	pool.AddCert(parsedAuthority(t, root))

	for _, asked := range []string{"127.0.0.1", "localhost"} {
		if _, err := after.Leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: asked}); err != nil {
			t.Errorf("not believed for %s: %v", asked, err)
		}
	}

	for _, name := range after.Leaf.DNSNames {
		if !AtHome(name) {
			t.Errorf("it names %q, which the authority may not vouch for: the whole certificate would be refused", name)
		}
	}

	for _, ip := range after.Leaf.IPAddresses {
		if !AtHome(ip.String()) {
			t.Errorf("it names %s, which the authority may not vouch for", ip)
		}
	}

	// It stays the same between two looks, and asking for the authority
	// again keeps the one the phone already trusts.
	again, err := Certificate(root)
	if err != nil {
		t.Fatal(err)
	}

	if Fingerprint(after) != Fingerprint(again) {
		t.Error("the certificate was made again for no reason")
	}

	print := AuthorityFingerprint(root)

	if _, err := MakeAuthority(root); err != nil {
		t.Fatal(err)
	}

	if AuthorityFingerprint(root) != print || print == "" {
		t.Error("asking twice made a second authority: the phone would be a stranger again")
	}
}

func TestWhatIsAtHome(t *testing.T) {
	for name, want := range map[string]bool{
		"192.168.1.4": true, "10.0.2.2": true, "172.16.9.1": true, "172.32.0.1": false,
		"100.101.102.103": true, "169.254.3.3": true, "127.0.0.1": true, "::1": true,
		"fe80::1": true, "fd12:3456::1": true, "2a01:5a8::1": false, "8.8.8.8": false,
		"mypc": true, "mypc.local": true, "MyPC.Local.": true, "localhost": true,
		"example.com": false, "local.example.com": false, "": false,
	} {
		if got := AtHome(name); got != want {
			t.Errorf("AtHome(%q) = %v, want %v", name, got, want)
		}
	}
}

// A listener that is already answering shows the vouched-for certificate
// from the next greeting on, with no restart.
func TestAKeeperHandsOutTheCertificateAsItIsNow(t *testing.T) {
	root := t.TempDir()
	keeper := Keep(root)

	first, err := keeper.Now()
	if err != nil {
		t.Fatal(err)
	}

	same, _ := keeper.Now()
	if Fingerprint(first) != Fingerprint(same) {
		t.Fatal("two greetings, two certificates")
	}

	if _, err := MakeAuthority(root); err != nil {
		t.Fatal(err)
	}

	after, err := keeper.Now()
	if err != nil {
		t.Fatal(err)
	}

	if Fingerprint(after) == Fingerprint(first) {
		t.Fatal("the listener still greets with the certificate from before the authority")
	}

	pool := x509.NewCertPool()
	pool.AddCert(parsedAuthority(t, root))

	if _, err := after.Leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: "127.0.0.1"}); err != nil {
		t.Errorf("what it greets with is not vouched for: %v", err)
	}
}
