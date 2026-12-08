package store

// OpenAsOf opens a brain with only its first n migrations: a brain made by an
// earlier version, for a test of what upgrading it does.
func OpenAsOf(path string, n int) (*DB, error) {
	whole := migrations
	migrations = whole[:n]

	defer func() { migrations = whole }()

	return Open(path)
}

// Sealed is a text as the brain stores it, for rows a test writes by hand.
func (d *DB) SealedText(text string) any { return d.seal(text) }

// SealedVector is a vector as the brain stores it.
func (d *DB) SealedVector(v []float32) any { return d.sealBlob(EncodeVector(v)) }
