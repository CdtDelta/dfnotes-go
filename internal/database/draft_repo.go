package database

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dfnotes-go/internal/models"
)

// DraftRepo stores unsaved note text. A draft is never a note: nothing here
// touches note_blocks, and nothing that reads note_blocks reads note_drafts.
type DraftRepo struct {
	db *DB
}

func NewDraftRepo(db *DB) *DraftRepo {
	return &DraftRepo{db: db}
}

// withSecureDelete runs fn on one connection with SQLite's secure_delete on,
// so the bytes of a replaced or deleted draft are overwritten with zeros in
// the database file instead of being left in free pages.
func (db *DB) withSecureDelete(ctx context.Context, fn func(conn *sql.Conn) error) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return wrapError(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA secure_delete=ON"); err != nil {
		return wrapError(err)
	}
	// The connection goes back to the pool, so the setting must not outlive
	// this call. A background context: the reset has to run even when ctx
	// was cancelled.
	defer conn.ExecContext(context.Background(), "PRAGMA secure_delete=OFF")
	return fn(conn)
}

// Save stores the encrypted draft for one editor, replacing any earlier one.
func (r *DraftRepo) Save(ctx context.Context, caseID, evidenceItemID string, encryptedBody []byte, at time.Time) error {
	return r.db.withSecureDelete(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx,
			`INSERT INTO note_drafts (case_id, evidence_item_id, encrypted_body, updated_at)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(case_id, evidence_item_id)
			 DO UPDATE SET encrypted_body = excluded.encrypted_body, updated_at = excluded.updated_at`,
			caseID, evidenceItemID, encryptedBody, FormatTime(at),
		)
		return wrapError(err)
	})
}

// Get returns the encrypted draft for one editor, or models.ErrNotFound.
func (r *DraftRepo) Get(ctx context.Context, caseID, evidenceItemID string) ([]byte, time.Time, error) {
	var body []byte
	var updatedAt string
	err := r.db.QueryRowContext(ctx,
		`SELECT encrypted_body, updated_at FROM note_drafts WHERE case_id = ? AND evidence_item_id = ?`,
		caseID, evidenceItemID,
	).Scan(&body, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, models.ErrNotFound
	}
	if err != nil {
		return nil, time.Time{}, wrapError(err)
	}
	at, err := ParseTime(updatedAt)
	if err != nil {
		return nil, time.Time{}, err
	}
	return body, at, nil
}

// ListWithPrefix returns the key and save time of every draft of a case
// whose key starts with prefix. Nothing is decrypted.
func (r *DraftRepo) ListWithPrefix(ctx context.Context, caseID, prefix string) (map[string]time.Time, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT evidence_item_id, updated_at FROM note_drafts WHERE case_id = ? AND substr(evidence_item_id, 1, ?) = ?`,
		caseID, len(prefix), prefix)
	if err != nil {
		return nil, wrapError(err)
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var key, updatedAt string
		if err := rows.Scan(&key, &updatedAt); err != nil {
			return nil, wrapError(err)
		}
		at, err := ParseTime(updatedAt)
		if err != nil {
			return nil, err
		}
		out[key] = at
	}
	return out, wrapError(rows.Err())
}

// Delete removes the draft for one editor. Deleting a draft that does not
// exist is not an error.
func (r *DraftRepo) Delete(ctx context.Context, caseID, evidenceItemID string) error {
	return r.db.withSecureDelete(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx,
			`DELETE FROM note_drafts WHERE case_id = ? AND evidence_item_id = ?`,
			caseID, evidenceItemID,
		)
		return wrapError(err)
	})
}
