-- Migration 019: signing payload version 2, amendments, chain receipts.
-- One way. Existing notes are not re-signed or rewritten: they stay payload
-- version 1. Only new columns are added and filled with defaults.

ALTER TABLE note_blocks ADD COLUMN payload_version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE note_blocks ADD COLUMN sequence INTEGER;
ALTER TABLE note_blocks ADD COLUMN attachments_manifest TEXT NOT NULL DEFAULT '';
ALTER TABLE note_blocks ADD COLUMN reason_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE note_blocks ADD COLUMN amend_reason BLOB;

-- Give every existing note its position in its case, from the order the
-- notes were saved in (the order the chain has always been read in). For
-- these version 1 notes the number is stored, not signed.
UPDATE note_blocks SET sequence = (
    SELECT COUNT(*) FROM note_blocks b
    WHERE b.case_id = note_blocks.case_id AND b.rowid <= note_blocks.rowid
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_note_blocks_case_sequence ON note_blocks(case_id, sequence);

-- A release older than v0.15.0 does not know these columns and would add a
-- version 1 note with no sequence after version 2 notes, which breaks the
-- chain. Refuse that at the database, with a message the old release shows.
CREATE TRIGGER IF NOT EXISTS note_blocks_refuse_old_release
BEFORE INSERT ON note_blocks
WHEN NEW.payload_version < 2 OR NEW.sequence IS NULL
BEGIN
    SELECT RAISE(ABORT, 'this database was upgraded by dfnotes-go v0.15.0 or later; use that version to add notes');
END;

-- The signed statement of how many notes a case has and which is last.
-- Replaced in the same transaction as every note commit.
CREATE TABLE IF NOT EXISTS chain_receipts (
    case_id TEXT PRIMARY KEY REFERENCES cases(case_id) ON DELETE CASCADE,
    note_count INTEGER NOT NULL,
    head_record_hash TEXT NOT NULL,
    issued_at TEXT NOT NULL,
    signature BLOB NOT NULL
);
