-- Migration 020: add 'user_agent' to the indicator types (v0.15.2).
-- SQLite cannot alter a CHECK constraint, so indicators is recreated with the
-- longer list and every row is copied back unchanged. Notes, signatures and
-- chain receipts are not touched.
--
-- ioc_occurrences and case_facts.source_ioc_id reference indicators. Foreign
-- keys stay on; they are checked at commit instead of per statement, so the
-- migration fails and rolls back if any reference is left without its row.
-- Occurrences are set aside first because dropping indicators would remove
-- them through ON DELETE CASCADE.
PRAGMA defer_foreign_keys = ON;

CREATE TABLE indicators_m020 AS SELECT * FROM indicators;
CREATE TABLE ioc_occurrences_m020 AS SELECT * FROM ioc_occurrences;

DELETE FROM ioc_occurrences;
DROP TABLE indicators;

CREATE TABLE indicators (
    indicator_id      TEXT PRIMARY KEY,
    case_id           TEXT NOT NULL REFERENCES cases(case_id),
    type              TEXT NOT NULL CHECK(type IN (
                          'ipv4', 'ipv6', 'domain', 'url', 'email',
                          'md5', 'sha1', 'sha256',
                          'file_path', 'file', 'registry_key', 'cve',
                          'user_agent'
                      )),
    value             TEXT NOT NULL,
    match_key         TEXT NOT NULL,
    match_key_version INTEGER NOT NULL,
    status            TEXT NOT NULL DEFAULT 'detected' CHECK(status IN (
                          'detected', 'confirmed', 'false_positive', 'promoted'
                      )),
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL,
    confirmed_at      TEXT,
    user_id           TEXT NOT NULL REFERENCES users(user_id),
    UNIQUE(case_id, type, match_key)
);
CREATE INDEX idx_indicators_case_id ON indicators(case_id);
CREATE INDEX idx_indicators_status  ON indicators(status);

INSERT INTO indicators (indicator_id, case_id, type, value, match_key, match_key_version,
                        status, created_at, updated_at, confirmed_at, user_id)
SELECT indicator_id, case_id, type, value, match_key, match_key_version,
       status, created_at, updated_at, confirmed_at, user_id
FROM indicators_m020 ORDER BY rowid;

INSERT INTO ioc_occurrences (occurrence_id, indicator_id, block_id, raw_value,
                             detection_method, created_at, user_id)
SELECT occurrence_id, indicator_id, block_id, raw_value,
       detection_method, created_at, user_id
FROM ioc_occurrences_m020 ORDER BY rowid;

DROP TABLE indicators_m020;
DROP TABLE ioc_occurrences_m020;
