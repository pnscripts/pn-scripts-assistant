package pair

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pn-scripts-assistant/internal/brain/vault"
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

	// A permitted name permits everything under it, and a computer may be
	// called "dev" or "app", which are also ends of names on the internet:
	// so no name of the computer's own is among them, only these two.
	if got := strings.Join(authority.PermittedDNSDomains, ","); got != "localhost,local" {
		t.Errorf("it may vouch for the names %q, want only localhost and .local", got)
	}

	// It vouches for servers only: not for mail, not for programs.
	if len(authority.ExtKeyUsage) != 1 || authority.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Errorf("it may vouch for more than a server: %v", authority.ExtKeyUsage)
	}

	if len(authority.PermittedEmailAddresses) == 0 || len(authority.PermittedURIDomains) == 0 {
		t.Error("it is not limited for mail addresses and for addresses of pages")
	}

	// And the proof by the reader itself: a certificate for a site on the
	// internet, signed with the authority's real key, is refused.
	_, key, err := loadAuthority(root)
	if err != nil {
		t.Fatal(err)
	}

	pool := x509.NewCertPool()
	pool.AddCert(authority)

	for _, names := range [][]string{{"bank.example.com"}, {"8.8.8.8"}, {"192.168.1.4", "bank.example.com"},
		{"web.dev"}, {"dev"}, {"mypc"}, {"shop.app"}} {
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
		"mypc": false, "dev": false, "mypc.local": true, "MyPC.Local.": true, "localhost": true, "local": false,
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

/*
 * A certificate made under the authority is believed whatever the
 * computer is called, and after it is called something else: every name in
 * it is one the authority may vouch for, or a reader refuses the whole
 * certificate, for every address.
 */
func TestTheCertificateNamesOnlyWhatTheAuthorityVouchesFor(t *testing.T) {
	root := t.TempDir()

	if _, err := MakeAuthority(root); err != nil {
		t.Fatal(err)
	}

	authority := parsedAuthority(t, root)
	pool := x509.NewCertPool()
	pool.AddCert(authority)

	for _, called := range []string{"mypc", "dev", "renamed-since", "Office.Example.COM"} {
		names := atHomeOnly([]string{"127.0.0.1", "localhost", called, called + ".local", "192.168.1.4", "8.8.8.8"})

		for _, name := range names {
			if !AtHome(name) {
				t.Errorf("a computer called %q would name %q", called, name)
			}
		}

		_, key, err := loadAuthority(root)
		if err != nil {
			t.Fatal(err)
		}

		made, err := makeUnder(t.TempDir(), names, authority, key)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := made.Leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: "192.168.1.4"}); err != nil {
			t.Errorf("a computer called %q is not believed at its own address: %v", called, err)
		}

		for _, name := range made.Leaf.DNSNames {
			if name == strings.ToLower(called) {
				t.Errorf("the bare name %q is in the certificate", name)
			}
		}
	}
}

// Asked for from several sides at once (the listener, the pairing door,
// the window), the authority and the certificate are made once and fit
// each other: no key of one with the certificate of another.
func TestMadeFromSeveralSidesAtOnceItIsOneAuthorityAndOneCertificate(t *testing.T) {
	root := t.TempDir()

	var wg sync.WaitGroup

	prints := make([]string, 12)
	failed := make([]error, 24)

	for i := 0; i < 12; i++ {
		wg.Add(2)

		go func() {
			defer wg.Done()

			authority, err := MakeAuthority(root)
			failed[i] = err

			if err == nil {
				prints[i] = string(authority.Raw)
			}
		}()

		go func() {
			defer wg.Done()

			_, failed[12+i] = Certificate(root)
		}()
	}

	wg.Wait()

	for i, err := range failed {
		if err != nil {
			t.Fatalf("maker %d: %v", i, err)
		}
	}

	for i := range prints {
		if prints[i] != prints[0] {
			t.Fatal("two authorities were made")
		}
	}

	last, err := Certificate(root)
	if err != nil {
		t.Fatalf("the files left do not fit each other: %v", err)
	}

	pool := x509.NewCertPool()
	pool.AddCert(parsedAuthority(t, root))

	if _, err := last.Leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: "localhost"}); err != nil {
		t.Errorf("the certificate left is not vouched for by the authority left: %v", err)
	}
}

// A keeper that could not make a certificate (the brain is away) does not
// try again at every greeting, a stranger's included: it waits a while.
func TestAKeeperThatFailedWaitsBeforeTryingAgain(t *testing.T) {
	root := filepath.Join(t.TempDir(), "away")
	k := Keep(root)

	if _, err := k.Now(); err == nil {
		t.Fatal("a certificate was made in a folder that is not there")
	}

	// The folder is back at once; the keeper is still waiting.
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := k.Now(); err == nil {
		t.Error("it tried again at the very next greeting")
	}

	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("it wrote %d files while it was to wait", len(entries))
	}

	k.failed = time.Now().Add(-2 * triedAgainAfter)

	if _, err := k.Now(); err != nil {
		t.Errorf("after the wait: %v", err)
	}
}

// In a sealed brain the authority's key is sealed like everything personal
// there: whoever takes the stick the brain is on does not get a key that
// phones believe. And the program still reads it.
func TestTheAuthoritysKeyIsSealedInASealedBrain(t *testing.T) {
	k, err := vault.Generate()
	if err != nil {
		t.Fatal(err)
	}

	vault.Use(k)
	t.Cleanup(func() { vault.Use(nil) })

	root := t.TempDir()

	if _, err := MakeAuthority(root); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(root, authorityKeyFile))
	if err != nil {
		t.Fatal(err)
	}

	if !vault.IsSealed(raw) || strings.Contains(string(raw), "PRIVATE KEY") {
		t.Fatal("the authority's key lies in the clear in a sealed brain")
	}

	if !HasAuthority(root) {
		t.Fatal("the program cannot read its own sealed key")
	}

	made, err := Certificate(root)
	if err != nil {
		t.Fatal(err)
	}

	pool := x509.NewCertPool()
	pool.AddCert(parsedAuthority(t, root))

	if _, err := made.Leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: "localhost"}); err != nil {
		t.Errorf("a certificate under the sealed key is not believed: %v", err)
	}

	// The certificate's own key too: with it somebody is this computer to
	// a phone that trusts the authority, for as long as the certificate lasts.
	leaf, err := os.ReadFile(filepath.Join(root, keyFile))
	if err != nil {
		t.Fatal(err)
	}

	if !vault.IsSealed(leaf) {
		t.Error("the key of the vouched-for certificate lies in the clear in a sealed brain")
	}

	if again, err := Certificate(root); err != nil || string(again.Certificate[0]) != string(made.Certificate[0]) {
		t.Errorf("the sealed certificate is not read back as it was: %v", err)
	}

	// Without the brain's key there is no authority to sign with.
	vault.Use(nil)

	if HasAuthority(root) {
		t.Error("the sealed key was read without the brain's key")
	}
}

// An authority whose key cannot be read just now (the drive hiccupped, the
// file is damaged) is not replaced by a new one: every phone that trusts
// the old one would become a stranger. It is said, and nothing is written.
func TestAnAuthorityThatCannotBeReadIsNotReplaced(t *testing.T) {
	root := t.TempDir()

	if _, err := MakeAuthority(root); err != nil {
		t.Fatal(err)
	}

	leaf, err := Certificate(root)
	if err != nil {
		t.Fatal(err)
	}

	was, _ := os.ReadFile(filepath.Join(root, authorityFile))
	key, _ := os.ReadFile(filepath.Join(root, authorityKeyFile))

	if err := os.WriteFile(filepath.Join(root, authorityKeyFile), []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := MakeAuthority(root); err == nil {
		t.Error("a new authority was made over one that is there")
	}

	if now, _ := os.ReadFile(filepath.Join(root, authorityFile)); string(now) != string(was) {
		t.Fatal("the authority phones trust was written over")
	}

	// The certificate it vouched for is still the one handed out.
	again, err := Certificate(root)
	if err != nil || string(again.Certificate[0]) != string(leaf.Certificate[0]) {
		t.Errorf("the certificate was made again without its authority: %v", err)
	}

	// The key is back: everything is as it was.
	if err := os.WriteFile(filepath.Join(root, authorityKeyFile), key, 0o600); err != nil {
		t.Fatal(err)
	}

	if back, err := MakeAuthority(root); err != nil || string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: back.Raw})) != string(was) {
		t.Errorf("with its key back it is not the same authority: %v", err)
	}
}

// With its key gone for good, the person may start over, and only by
// saying so: a new authority, and a certificate under it.
func TestAnAuthorityWithoutItsKeyIsStartedOverOnlyWhenAsked(t *testing.T) {
	root := t.TempDir()

	first, err := MakeAuthority(root)
	if err != nil {
		t.Fatal(err)
	}

	if AuthorityUnreadable(root) {
		t.Fatal("a whole authority is said to be unreadable")
	}

	// Started over while it is whole: nothing changes.
	if same, err := MakeAuthorityAgain(root); err != nil || !same.Equal(first) {
		t.Fatalf("starting over replaced an authority that can be read: %v", err)
	}

	if err := os.Remove(filepath.Join(root, authorityKeyFile)); err != nil {
		t.Fatal(err)
	}

	if !AuthorityUnreadable(root) {
		t.Fatal("an authority without its key is not said to be unreadable")
	}

	if _, err := MakeAuthority(root); !errors.Is(err, ErrAuthorityUnreadable) {
		t.Fatalf("MakeAuthority said %v, want ErrAuthorityUnreadable", err)
	}

	second, err := MakeAuthorityAgain(root)
	if err != nil {
		t.Fatal(err)
	}

	if second.Equal(first) || AuthorityUnreadable(root) || !HasAuthority(root) {
		t.Fatal("starting over did not make a new authority that can be read")
	}

	leaf, err := Certificate(root)
	if err != nil {
		t.Fatal(err)
	}

	pool := x509.NewCertPool()
	pool.AddCert(second)

	if _, err := leaf.Leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: "localhost"}); err != nil {
		t.Errorf("the certificate is not under the new authority: %v", err)
	}
}

// The program starts even when the authority cannot be read and there is
// no certificate left to hand out: with one of its own, as before there
// was an authority. The authority's certificate is not touched.
func TestWithoutAuthorityKeyAndCertificateTheProgramStillHasOne(t *testing.T) {
	root := t.TempDir()

	if _, err := MakeAuthority(root); err != nil {
		t.Fatal(err)
	}

	if _, err := Certificate(root); err != nil {
		t.Fatal(err)
	}

	was, _ := os.ReadFile(filepath.Join(root, authorityFile))

	for _, gone := range []string{authorityKeyFile, keyFile} {
		if err := os.Remove(filepath.Join(root, gone)); err != nil {
			t.Fatal(err)
		}
	}

	made, err := Certificate(root)
	if err != nil {
		t.Fatalf("no certificate to listen with, so the program would not start: %v", err)
	}

	if made.Leaf == nil || len(made.Leaf.IPAddresses) == 0 {
		t.Error("the certificate it made names no address")
	}

	if now, _ := os.ReadFile(filepath.Join(root, authorityFile)); string(now) != string(was) {
		t.Error("the authority's certificate was touched")
	}
}
