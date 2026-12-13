package pro

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

/*
 * The id Freemius knows this computer by: 32 characters, the same every time
 * on the same computer, so a reinstall does not spend a second place on the
 * key (Freemius's guide derives it from the machine id the same way).
 *
 * Taken from the system's own machine id, never sent as it is: it is hashed
 * with this program's name first, so the id Freemius sees says nothing about
 * the machine to anybody else and cannot be matched with another program's.
 * A system without a machine id gets a random one, kept with the licence.
 */

// uidSalt keeps this program's id apart from any other program's.
const uidSalt = "pn-scripts-assistant pro licence\x00"

// UIDFrom is the id for a machine id; empty for an empty one.
func UIDFrom(machine string) string {
	machine = strings.TrimSpace(machine)
	if machine == "" {
		return ""
	}

	sum := sha256.Sum256([]byte(uidSalt + machine))

	return hex.EncodeToString(sum[:])[:32]
}

// RandomUID is a new random id, for a system without a machine id.
func RandomUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("no randomness on this system: " + err.Error())
	}

	return hex.EncodeToString(b)
}

// ValidUID is whether s is an id of the shape Freemius asks for.
func ValidUID(s string) bool {
	if len(s) != 32 {
		return false
	}

	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}

	return true
}

// ThisMachine is this computer's id for Freemius, or empty when the system
// has no machine id to read.
func ThisMachine() string { return UIDFrom(machineID()) }
