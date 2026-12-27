package store

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

/*
 * Files attached to a draft (interface 2.0, the Mail screen): its owner adds
 * them in the window before pressing Send. Kept in the database, name and
 * bytes sealed like the draft's words, and let go when the draft is sent or
 * discarded. Only a draft still waiting (or one that failed) takes or loses a
 * file, so what was sent is what was there when Send was pressed.
 */

// DraftFile is one file of a draft; Data only when asked for.
type DraftFile struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"`
	Size int64  `json:"size"`
	Data []byte `json:"-"`
}

// Limits on a draft's files: many mail servers refuse a message of more than
// 20 MB, and base64 adds a third on the way (mail.MostAttached).
const (
	MostDraftFiles = 10
	MostDraftBytes = 14 << 20
)

// ErrDraftTooHeavy is a file that would take a draft over its limits.
var ErrDraftTooHeavy = errors.New("a message can carry at most 10 files and 14 MB together")

// AddDraftFile attaches a file to a waiting draft.
func (d *DB) AddDraftFile(draftID int64, name, kind string, data []byte) (DraftFile, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || len(name) > 255 || strings.ContainsAny(name, "/\\\x00\r\n") {
		return DraftFile{}, fmt.Errorf("%q is not a file name", name)
	}

	if len(data) == 0 {
		return DraftFile{}, errors.New("the file is empty")
	}

	if strings.ContainsAny(kind, "\r\n") || len(kind) > 100 {
		kind = ""
	}

	tx, err := d.sql().Begin()
	if err != nil {
		return DraftFile{}, err
	}

	defer func() { _ = tx.Rollback() }()

	var status string
	if err := tx.QueryRow(`SELECT status FROM mail_drafts WHERE id = ?`, draftID).Scan(&status); err != nil ||
		(status != DraftWaiting && status != DraftFailed && status != DraftUnconfirmed) {
		return DraftFile{}, ErrNoDraft
	}

	var count, total int64
	if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(SUM(size), 0) FROM mail_draft_files WHERE draft_id = ?`, draftID).
		Scan(&count, &total); err != nil {
		return DraftFile{}, err
	}

	if count+1 > MostDraftFiles || total+int64(len(data)) > MostDraftBytes {
		return DraftFile{}, ErrDraftTooHeavy
	}

	res, err := tx.Exec(`INSERT INTO mail_draft_files (draft_id, name, kind, size, data, added_at) VALUES (?, ?, ?, ?, ?, ?)`,
		draftID, d.seal(name), kind, len(data), d.sealBlob(data), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return DraftFile{}, err
	}

	// A file changes what Send sends: the draft is changed with it.
	if _, err := tx.Exec(`UPDATE mail_drafts SET updated_at = ? WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339Nano), draftID); err != nil {
		return DraftFile{}, err
	}

	if err := tx.Commit(); err != nil {
		return DraftFile{}, err
	}

	id, _ := res.LastInsertId()

	return DraftFile{ID: id, Name: name, Kind: kind, Size: int64(len(data))}, nil
}

// DraftFiles lists a draft's files in the order they were added; withData
// also reads their bytes.
func (d *DB) DraftFiles(draftID int64, withData bool) ([]DraftFile, error) {
	columns := `id, name, kind, size`
	if withData {
		columns += `, data`
	}

	rows, err := d.sql().Query(`SELECT `+columns+` FROM mail_draft_files WHERE draft_id = ? ORDER BY id`, draftID)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	out := []DraftFile{}

	for rows.Next() {
		var f DraftFile

		dest := []any{&f.ID, &f.Name, &f.Kind, &f.Size}
		if withData {
			dest = append(dest, &f.Data)
		}

		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}

		out = append(out, f)
	}

	return out, rows.Err()
}

// RemoveDraftFile takes a file off a waiting draft.
func (d *DB) RemoveDraftFile(draftID, fileID int64) error {
	res, err := d.sql().Exec(`DELETE FROM mail_draft_files WHERE id = ? AND draft_id = ?
		AND draft_id IN (SELECT id FROM mail_drafts WHERE status IN (?, ?, ?))`, fileID, draftID, DraftWaiting, DraftFailed, DraftUnconfirmed)
	if err != nil {
		return err
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoDraft
	}

	_, _ = d.sql().Exec(`UPDATE mail_drafts SET updated_at = ? WHERE id = ?`, time.Now().UTC().Format(time.RFC3339Nano), draftID)

	return nil
}

func (d *DB) forgetDraftFiles(draftID int64) {
	_, _ = d.sql().Exec(`DELETE FROM mail_draft_files WHERE draft_id = ?`, draftID)
}
