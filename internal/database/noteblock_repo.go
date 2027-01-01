package database

import (
	"context"
	"database/sql"

	"dfnotes-go/internal/models"
)

type NoteBlockRepo struct {
	db *DB
}

func NewNoteBlockRepo(db *DB) *NoteBlockRepo {
	return &NoteBlockRepo{db: db}
}

// Create stores a committed block and, in the same transaction, removes the
// draft it was written from: the editor of the same case and evidence item.
// The case's chain receipt, when given, is replaced in the same transaction,
// so the stored receipt always names the note just saved.
// Either both happen or neither does, so a commit can never leave its own
// text behind as a draft, and a failed commit never loses the draft.
// clearDraft is the key of the draft this note was typed as, or nil.
func (r *NoteBlockRepo) Create(ctx context.Context, block *models.NoteBlock, receipt *models.ChainReceipt, clearDraft *string) error {
	return r.db.withSecureDelete(ctx, func(conn *sql.Conn) error {
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return wrapError(err)
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO note_blocks (block_id, case_id, evidence_item_id, amends_block_id, content_hash, prev_hash, signature, encrypted_body, author_id, created_at,
			                          payload_version, sequence, attachments_manifest, reason_hash, amend_reason)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			block.BlockID, block.CaseID, nullString(block.EvidenceItemID), nullString(block.AmendsBlockID),
			block.ContentHash, block.PrevHash, block.Signature, block.EncryptedBody,
			block.AuthorID, FormatTime(block.CreatedAt),
			block.PayloadVersion, block.Sequence, block.AttachmentsManifest, block.ReasonHash, block.EncryptedReason,
		); err != nil {
			return wrapError(err)
		}
		if receipt != nil {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO chain_receipts (case_id, note_count, head_record_hash, issued_at, signature)
				 VALUES (?, ?, ?, ?, ?)
				 ON CONFLICT(case_id) DO UPDATE SET note_count = excluded.note_count,
				   head_record_hash = excluded.head_record_hash, issued_at = excluded.issued_at,
				   signature = excluded.signature`,
				receipt.CaseID, receipt.NoteCount, receipt.HeadRecordHash, FormatTime(receipt.IssuedAt), receipt.Signature,
			); err != nil {
				return wrapError(err)
			}
		}
		if clearDraft != nil {
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM note_drafts WHERE case_id = ? AND evidence_item_id = ?`,
				block.CaseID, *clearDraft,
			); err != nil {
				return wrapError(err)
			}
		}
		return wrapError(tx.Commit())
	})
}

func (r *NoteBlockRepo) GetByID(ctx context.Context, blockID string) (*models.NoteBlock, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+blockColumns+`
		 FROM note_blocks WHERE block_id = ?`, blockID)

	block, err := r.scanBlock(row)
	if err != nil {
		return nil, err
	}

	tags, err := r.loadTags(ctx, block.BlockID)
	if err != nil {
		return nil, err
	}
	block.Tags = tags
	return block, nil
}

func (r *NoteBlockRepo) ListByCase(ctx context.Context, caseID string) ([]models.NoteBlock, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+blockColumns+`
		 FROM note_blocks WHERE case_id = ? ORDER BY created_at ASC`, caseID)
	if err != nil {
		return nil, wrapError(err)
	}

	var blocks []models.NoteBlock
	for rows.Next() {
		block, err := r.scanBlock(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		blocks = append(blocks, *block)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range blocks {
		tags, err := r.loadTags(ctx, blocks[i].BlockID)
		if err != nil {
			return nil, err
		}
		blocks[i].Tags = tags
	}
	return blocks, nil
}

// ListByCaseChainOrder returns all blocks for a case ordered by their stored
// sequence number, which is chain order: signed for version 2 notes, filled
// in by migration 019 from the saved order for version 1 notes. It is immune
// to same-second created_at ties. Do not use for display
// (ListByCase owns display ordering); use only for chain verification.
// Tags are not loaded because the verifier does not need them.
func (r *NoteBlockRepo) ListByCaseChainOrder(ctx context.Context, caseID string) ([]models.NoteBlock, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+blockColumns+`
		 FROM note_blocks WHERE case_id = ? ORDER BY sequence ASC`, caseID)
	if err != nil {
		return nil, wrapError(err)
	}

	var blocks []models.NoteBlock
	for rows.Next() {
		block, err := r.scanBlock(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		blocks = append(blocks, *block)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return blocks, nil
}

func (r *NoteBlockRepo) ListByEvidence(ctx context.Context, evidenceItemID string) ([]models.NoteBlock, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+blockColumns+`
		 FROM note_blocks WHERE evidence_item_id = ? ORDER BY created_at ASC`, evidenceItemID)
	if err != nil {
		return nil, wrapError(err)
	}

	var blocks []models.NoteBlock
	for rows.Next() {
		block, err := r.scanBlock(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		blocks = append(blocks, *block)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range blocks {
		tags, err := r.loadTags(ctx, blocks[i].BlockID)
		if err != nil {
			return nil, err
		}
		blocks[i].Tags = tags
	}
	return blocks, nil
}

// GetLastBlock returns the case's most recently saved block, the one a new
// block links to. It must use the same order as ListByCaseChainOrder, because
// commit times are whole seconds and follow the system clock: two blocks can
// share a second, and a corrected clock can give a later block an earlier time.
func (r *NoteBlockRepo) GetLastBlock(ctx context.Context, caseID string) (*models.NoteBlock, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+blockColumns+`
		 FROM note_blocks WHERE case_id = ? ORDER BY sequence DESC LIMIT 1`, caseID)

	block, err := r.scanBlock(row)
	if err != nil {
		return nil, err
	}

	tags, err := r.loadTags(ctx, block.BlockID)
	if err != nil {
		return nil, err
	}
	block.Tags = tags
	return block, nil
}

func (r *NoteBlockRepo) loadTags(ctx context.Context, blockID string) ([]models.Tag, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT t.tag_id, t.name, t.color FROM tags t
		 JOIN block_tags bt ON bt.tag_id = t.tag_id
		 WHERE bt.block_id = ?`, blockID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tags []models.Tag
	for rows.Next() {
		var tag models.Tag
		if err := rows.Scan(&tag.TagID, &tag.Name, &tag.Color); err != nil {
			return nil, err
		}
		tags = append(tags, tag)
	}
	return tags, rows.Err()
}

func (r *NoteBlockRepo) scanBlock(s scanner) (*models.NoteBlock, error) {
	var block models.NoteBlock
	var evidenceItemID, amendsBlockID sql.NullString
	var createdAt string
	var sequence sql.NullInt64

	err := s.Scan(&block.BlockID, &block.CaseID, &evidenceItemID, &amendsBlockID,
		&block.ContentHash, &block.PrevHash, &block.Signature, &block.EncryptedBody,
		&block.AuthorID, &createdAt,
		&block.PayloadVersion, &sequence, &block.AttachmentsManifest, &block.ReasonHash, &block.EncryptedReason)
	block.Sequence = int(sequence.Int64)
	if err != nil {
		return nil, wrapError(err)
	}

	if evidenceItemID.Valid {
		block.EvidenceItemID = &evidenceItemID.String
	}
	if amendsBlockID.Valid {
		block.AmendsBlockID = &amendsBlockID.String
	}
	block.CreatedAt, _ = ParseTime(createdAt)
	return &block, nil
}

func nullString(s *string) interface{} {
	if s == nil {
		return nil
	}
	return *s
}

// blockColumns is the column list every note query reads, in scanBlock order.
const blockColumns = `block_id, case_id, evidence_item_id, amends_block_id, content_hash, prev_hash, signature, encrypted_body, author_id, created_at,
		payload_version, sequence, attachments_manifest, reason_hash, amend_reason`

// GetReceipt returns the case's stored chain receipt, or models.ErrNotFound
// when the case has none yet (no note committed since v0.15.0).
func (r *NoteBlockRepo) GetReceipt(ctx context.Context, caseID string) (*models.ChainReceipt, error) {
	var rc models.ChainReceipt
	var issuedAt string
	err := r.db.QueryRowContext(ctx,
		`SELECT case_id, note_count, head_record_hash, issued_at, signature FROM chain_receipts WHERE case_id = ?`, caseID).
		Scan(&rc.CaseID, &rc.NoteCount, &rc.HeadRecordHash, &issuedAt, &rc.Signature)
	if err != nil {
		return nil, wrapError(err)
	}
	rc.IssuedAt, _ = ParseTime(issuedAt)
	return &rc, nil
}
