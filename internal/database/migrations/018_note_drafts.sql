-- Unsaved note text, kept so that locking the app does not lose it.
-- A draft is not a note: it has no hash, no signature and no place in the
-- chain. The body is encrypted with the case key, like a committed note.
-- One row per editor: evidence_item_id is '' for a case's Master Notes.
CREATE TABLE IF NOT EXISTS note_drafts (
    case_id TEXT NOT NULL REFERENCES cases(case_id) ON DELETE CASCADE,
    evidence_item_id TEXT NOT NULL DEFAULT '',
    encrypted_body BLOB NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (case_id, evidence_item_id)
);

-- A draft goes with its evidence item.
CREATE TRIGGER IF NOT EXISTS note_drafts_evidence_deleted
AFTER DELETE ON evidence_items
BEGIN
    DELETE FROM note_drafts WHERE evidence_item_id = OLD.evidence_item_id;
END;
