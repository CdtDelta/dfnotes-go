package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"dfnotes-go/internal/models"
)

// RecordKind names a kind of record that belongs to exactly one case.
type RecordKind int

const (
	RecordEvidenceItem RecordKind = iota
	RecordNoteBlock
	RecordIndicator
	RecordCaseFact
	RecordTimelineEntry
	RecordTask
)

// recordTables maps each kind to its table and primary key column. The names
// are fixed here and never come from a caller, so building the query from
// them is safe.
var recordTables = map[RecordKind]struct{ table, key string }{
	RecordEvidenceItem:  {"evidence_items", "evidence_item_id"},
	RecordNoteBlock:     {"note_blocks", "block_id"},
	RecordIndicator:     {"indicators", "indicator_id"},
	RecordCaseFact:      {"case_facts", "fact_id"},
	RecordTimelineEntry: {"timeline_entries", "entry_id"},
	RecordTask:          {"tasks", "task_id"},
}

// CaseIDOf returns the case a record belongs to, or models.ErrNotFound. It is
// what lets a caller that holds only a record's own ID check that record's
// case before reading or changing it.
func (db *DB) CaseIDOf(ctx context.Context, kind RecordKind, id string) (string, error) {
	t, ok := recordTables[kind]
	if !ok {
		return "", fmt.Errorf("unknown record kind %d", kind)
	}
	var caseID string
	err := db.QueryRowContext(ctx, "SELECT case_id FROM "+t.table+" WHERE "+t.key+" = ?", id).Scan(&caseID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", models.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return caseID, nil
}
