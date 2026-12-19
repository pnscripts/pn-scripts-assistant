package pair

import (
	"crypto/tls"
	"os"
	"path/filepath"
	"sync"
	"time"
)

/*
 * Keeper hands a listener this machine's certificate as it is now.
 *
 * A listener given one certificate when it opened would go on showing it
 * after the person made this computer an authority for their phone
 * (authority.go), until the program was started again. So a listener asks
 * the keeper at every greeting, and the keeper looks at the files: when
 * the certificate on disk is another one, or an authority has appeared,
 * it reads again. Looking is two calls to the system; making happens only
 * when something changed.
 */
type Keeper struct {
	root string

	mu     sync.Mutex
	held   *tls.Certificate
	seen   time.Time // when the certificate file was written, as last read
	vouch  bool      // whether an authority was there, as last read
	looked time.Time
	failed time.Time // when making one last failed
	why    error     // and why
}

// triedAgainAfter is how long a keeper that could not make a certificate
// waits before it tries again.
const triedAgainAfter = 10 * time.Second

// Keep is the keeper of a brain's certificate.
func Keep(root string) *Keeper { return &Keeper{root: root} }

// lookedAgainAfter bounds how often the addresses of this machine are
// asked for: a certificate is made again when they change.
const lookedAgainAfter = time.Minute

// Now is the certificate to greet with, made when there is none.
func (k *Keeper) Now() (*tls.Certificate, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	written := time.Time{}
	if info, err := os.Stat(filepath.Join(k.root, certificateFile)); err == nil {
		written = info.ModTime()
	}

	_, err := os.Stat(filepath.Join(k.root, authorityFile))
	vouch := err == nil

	if k.held != nil && written.Equal(k.seen) && vouch == k.vouch && time.Since(k.looked) < lookedAgainAfter {
		return k.held, nil
	}

	// It could not be made a moment ago (the brain is away): not tried
	// again at every greeting, which anybody on the network can cause.
	if !k.failed.IsZero() && time.Since(k.failed) < triedAgainAfter {
		if k.held != nil {
			return k.held, nil
		}

		return nil, k.why
	}

	certificate, err := Certificate(k.root)
	if err != nil {
		k.failed, k.why = time.Now(), err

		// What it had is still better than no answer at all.
		if k.held != nil {
			return k.held, nil
		}

		return nil, err
	}

	k.failed, k.why = time.Time{}, nil

	k.held, k.vouch, k.looked = certificate, vouch, time.Now()
	k.seen = time.Time{}

	if info, err := os.Stat(filepath.Join(k.root, certificateFile)); err == nil {
		k.seen = info.ModTime()
	}

	return certificate, nil
}
