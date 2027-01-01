package database

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Migration 020 recreates indicators to allow the user_agent type. Every
// indicator, occurrence and case fact must come through byte for byte, with
// the references between them still enforced.
func TestMigrate020KeepsIndicatorData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dfnotes.db")
	db := openAtVersion(t, path, 19)
	defer db.Close()

	mustExec(t, db, `INSERT INTO users (user_id, name, public_key, encrypted_private_key, salt, created_at)
		VALUES ('user-1', 'Examiner', x'00', x'00', x'00', ?)`, ts(0))
	mustExec(t, db, `INSERT INTO cases (case_id, title, created_by, created_at, updated_at)
		VALUES ('case-1', 'case-1', 'user-1', ?, ?)`, ts(0), ts(0))
	for i, id := range []string{"b1", "b2"} {
		mustExec(t, db, `INSERT INTO note_blocks (block_id, case_id, content_hash, prev_hash, signature,
			encrypted_body, author_id, created_at, payload_version, sequence)
			VALUES (?, 'case-1', ?, ?, ?, ?, 'user-1', ?, 2, ?)`,
			id, "hash-"+id, "prev-"+id, []byte("sig-"+id), []byte("body-"+id), ts(i), i+1)
	}
	// Inserted out of id order, with a NULL and a set confirmed_at.
	mustExec(t, db, `INSERT INTO indicators (indicator_id, case_id, type, value, match_key, match_key_version,
		status, created_at, updated_at, confirmed_at, user_id) VALUES
		('i-z', 'case-1', 'domain', 'Evil.Example', 'evil.example', 1, 'confirmed', ?, ?, ?, 'user-1'),
		('i-a', 'case-1', 'file', 'NTUSER.DAT', 'NTUSER.DAT', 1, 'promoted', ?, ?, NULL, 'user-1'),
		('i-m', 'case-1', 'ipv4', '10.0.0.1', '10.0.0.1', 1, 'false_positive', ?, ?, NULL, 'user-1')`,
		ts(1), ts(2), ts(3), ts(4), ts(5), ts(6), ts(7))
	mustExec(t, db, `INSERT INTO ioc_occurrences (occurrence_id, indicator_id, block_id, raw_value,
		detection_method, created_at, user_id) VALUES
		('o3', 'i-z', 'b2', 'evil.example', 'propagated', ?, 'user-1'),
		('o1', 'i-z', 'b1', 'Evil.Example', 'auto', ?, 'user-1'),
		('o2', 'i-a', 'b1', 'NTUSER.DAT', 'manual', ?, 'user-1')`, ts(8), ts(9), ts(10))
	mustExec(t, db, `INSERT INTO case_facts (fact_id, case_id, type, label, value, source_ioc_id,
		source_block_id, notes, created_at, updated_at, user_id) VALUES
		('f1', 'case-1', 'file_path', 'hive', 'NTUSER.DAT', 'i-a', 'b1', '', ?, ?, 'user-1'),
		('f2', 'case-1', 'custom', 'other', 'x', NULL, NULL, 'n', ?, ?, 'user-1')`,
		ts(11), ts(12), ts(13), ts(14))

	notesBefore := dumpTable(t, db, "note_blocks")
	before := dumpTables(t, db)

	if err := db.migrateTo(path, 20); err != nil {
		t.Fatalf("migrate to 20: %v", err)
	}

	if after := dumpTables(t, db); !reflect.DeepEqual(before, after) {
		t.Errorf("indicator data changed:\nbefore %v\nafter  %v", before, after)
	}
	if after := dumpTable(t, db, "note_blocks"); !reflect.DeepEqual(notesBefore, after) {
		t.Errorf("note_blocks changed:\nbefore %v\nafter  %v", notesBefore, after)
	}

	var violations int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil {
		t.Fatal(err)
	}
	if violations != 0 {
		t.Errorf("%d foreign key violations after migration", violations)
	}
	var leftovers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name LIKE '%m020%'`).Scan(&leftovers); err != nil {
		t.Fatal(err)
	}
	if leftovers != 0 {
		t.Errorf("%d working tables left behind", leftovers)
	}
	for _, idx := range []string{"idx_indicators_case_id", "idx_indicators_status", "idx_ioc_occurrences_block_id"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, idx).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("index %s missing after migration", idx)
		}
	}

	// The new type is accepted, and the rules the old table had still hold.
	mustExec(t, db, `INSERT INTO indicators (indicator_id, case_id, type, value, match_key, match_key_version,
		created_at, updated_at, user_id)
		VALUES ('i-ua', 'case-1', 'user_agent', 'curl/8.4.0', 'curl/8.4.0', 1, ?, ?, 'user-1')`, ts(20), ts(20))
	for name, q := range map[string]string{
		"unknown type":      `INSERT INTO indicators (indicator_id, case_id, type, value, match_key, match_key_version, created_at, updated_at, user_id) VALUES ('x1', 'case-1', 'bogus', 'v', 'v', 1, 't', 't', 'user-1')`,
		"unknown status":    `INSERT INTO indicators (indicator_id, case_id, type, value, match_key, match_key_version, status, created_at, updated_at, user_id) VALUES ('x2', 'case-1', 'url', 'v', 'v', 1, 'bogus', 't', 't', 'user-1')`,
		"duplicate key":     `INSERT INTO indicators (indicator_id, case_id, type, value, match_key, match_key_version, created_at, updated_at, user_id) VALUES ('x3', 'case-1', 'ipv4', '10.0.0.1', '10.0.0.1', 1, 't', 't', 'user-1')`,
		"unknown case":      `INSERT INTO indicators (indicator_id, case_id, type, value, match_key, match_key_version, created_at, updated_at, user_id) VALUES ('x4', 'nope', 'ipv4', '1.1.1.1', '1.1.1.1', 1, 't', 't', 'user-1')`,
		"orphan occurrence": `INSERT INTO ioc_occurrences (occurrence_id, indicator_id, block_id, raw_value, created_at, user_id) VALUES ('x5', 'nope', 'b1', 'v', 't', 'user-1')`,
		"orphan fact":       `INSERT INTO case_facts (fact_id, case_id, type, label, value, source_ioc_id, created_at, updated_at, user_id) VALUES ('x6', 'case-1', 'custom', 'l', 'v', 'nope', 't', 't', 'user-1')`,
		"fact's indicator":  `DELETE FROM indicators WHERE indicator_id = 'i-a'`,
	} {
		if _, err := db.Exec(q); err == nil || !strings.Contains(err.Error(), "constraint") {
			t.Errorf("%s: want a constraint error, got %v", name, err)
		}
	}

	// Occurrences still go with their indicator.
	mustExec(t, db, `DELETE FROM indicators WHERE indicator_id = 'i-z'`)
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ioc_occurrences WHERE indicator_id = 'i-z'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d occurrences left after their indicator was deleted", n)
	}
}

// A database with no indicators at all, and one from before the indicators
// table existed, both reach schema 20.
func TestMigrate020FromOlderSchemas(t *testing.T) {
	for _, from := range []int{0, 3, 15, 16, 19} {
		path := filepath.Join(t.TempDir(), "dfnotes.db")
		db := openAtVersion(t, path, from)
		if err := db.migrateTo(path, 20); err != nil {
			t.Errorf("from schema %d: %v", from, err)
		}
		if v := schemaVersion(t, db.DB); v != 20 {
			t.Errorf("from schema %d: at %d, want 20", from, v)
		}
		db.Close()
	}
}

func dumpTable(t *testing.T, db *DB, table string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT * FROM ` + table + ` ORDER BY rowid`)
	if err != nil {
		t.Fatalf("dump %s: %v", table, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		line := fmt.Sprint(vals...)
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
