package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

/*
 * A brain's own numbers.
 *
 * Copy is this copy's number: random, made the first time it is asked
 * for, and made again (NewCopy) when a person keeps a copy as a brain of
 * its own. A byte-for-byte clone carries it too, which is why the computer
 * also notes which storage each copy was on (paths, deviceid).
 *
 * Generation is how far the brain has been written: raised by Settle each
 * time something new it was given is seen flushed onto its drive. A copy
 * made earlier is behind the generation this computer last confirmed, and
 * is never written without asking.
 */
type Identity struct {
	Copy       string
	Generation int64
}

// Identity is the brain's numbers, making the copy's number if it has none.
func (d *DB) Identity() (Identity, error) {
	res, err := d.sql().Exec(`INSERT OR IGNORE INTO brain_identity (name, value) VALUES ('copy', ?)`, newCopyNumber())
	if err != nil {
		return Identity{}, err
	}

	if n, _ := res.RowsAffected(); n > 0 {
		d.foldIn()
	}

	return readIdentity(d.sql())
}

/*
 * foldIn puts what was just written into the brain's file itself (a
 * checkpoint): a copy number read in place before the next start, or
 * after a kill, must be the one the brain carries (review 6.3).
 */
func (d *DB) foldIn() {
	// Tried again while a reader holds it back, a short while at most
	// (review 7.3): a number left only in the write-ahead file is not
	// read in place after a kill, and the person would be asked again.
	for try := 0; try < 20; try++ {
		var busy, logged, folded int
		if err := d.sql().QueryRow(`PRAGMA wal_checkpoint(FULL)`).Scan(&busy, &logged, &folded); err != nil || busy == 0 {
			return
		}

		time.Sleep(50 * time.Millisecond)
	}
}

// NewCopy gives this brain a copy number of its own (a copy kept as a
// brain by the person's choice); its generation is kept.
func (d *DB) NewCopy() error {
	if _, err := d.sql().Exec(`INSERT INTO brain_identity (name, value) VALUES ('copy', ?)
		ON CONFLICT(name) DO UPDATE SET value = excluded.value`, newCopyNumber()); err != nil {
		return err
	}

	d.foldIn()

	return nil
}

// Confirmed is the newest generation seen flushed onto the drive in this
// run; 0 when none was.
func (d *DB) Confirmed() int64 { return d.confirmed.Load() }

// IdentityRead is the brain's numbers as they are, read only: nothing is
// written to give a brain a copy number it lacks (Identity does that).
func (d *DB) IdentityRead() (Identity, error) { return readIdentity(d.sql()) }

// raiseGeneration adds one to the generation and returns it.
func (d *DB) raiseGeneration() (int64, error) {
	if _, err := d.sql().Exec(`INSERT INTO brain_identity (name, value) VALUES ('generation', '1')
		ON CONFLICT(name) DO UPDATE SET value = CAST(value AS INTEGER) + 1`); err != nil {
		return 0, err
	}

	id, err := readIdentity(d.sql())

	return id.Generation, err
}

// IdentityOf reads a brain's numbers in place, without opening it for
// writing and without changing a byte of it. A brain from before the
// numbers has none (no error, empty).
func IdentityOf(path string) (Identity, error) {
	if _, err := os.Stat(path); err != nil {
		return Identity{}, err
	}

	look, err := sql.Open("sqlite", lookDSN(path, false))
	if err != nil {
		return Identity{}, err
	}
	defer look.Close()

	id, err := readIdentity(look)
	if err != nil && isNoSuchTable(err) {
		return Identity{}, nil
	}

	return id, err
}

func readIdentity(q interface {
	Query(string, ...any) (*sql.Rows, error)
}) (Identity, error) {
	rows, err := q.Query(`SELECT name, value FROM brain_identity`)
	if err != nil {
		return Identity{}, err
	}
	defer rows.Close()

	var id Identity

	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return Identity{}, err
		}

		switch name {
		case "copy":
			id.Copy = value
		case "generation":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return Identity{}, fmt.Errorf("the brain's generation %q: %w", value, err)
			}

			id.Generation = n
		}
	}

	return id, rows.Err()
}

func newCopyNumber() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}

	return hex.EncodeToString(b[:])
}

// isNoSuchTable: a brain from before migration 49.
func isNoSuchTable(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no such table")
}
