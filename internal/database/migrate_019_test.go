package database

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// A database last opened by any older release upgrades in place: every
// missed migration runs, existing notes keep every signed byte, and each
// note gets its position in its own case.
func TestMigrate019FromOlderSchemas(t *testing.T) {
	for _, from := range []int{1, 3, 8, 12, 15, 16, 17, 18} {
		t.Run(fmt.Sprintf("from schema %d", from), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "dfnotes.db")
			db := openAtVersion(t, path, from)
			defer db.Close()

			mustExec(t, db, `INSERT INTO users (user_id, name, public_key, encrypted_private_key, salt, created_at)
				VALUES ('user-1', 'Examiner', x'00', x'00', x'00', ?)`, ts(0))
			for _, c := range []string{"case-1", "case-2"} {
				mustExec(t, db, `INSERT INTO cases (case_id, title, created_by, created_at, updated_at)
					VALUES (?, ?, 'user-1', ?, ?)`, c, c, ts(0), ts(0))
			}
			// Saved order interleaves the two cases and does not follow the
			// ids or the times.
			saved := []struct{ id, caseID string }{
				{"z", "case-1"}, {"m", "case-2"}, {"a", "case-1"}, {"k", "case-1"}, {"b", "case-2"},
			}
			for i, b := range saved {
				mustExec(t, db, `INSERT INTO note_blocks (block_id, case_id, content_hash, prev_hash, signature, encrypted_body, author_id, created_at)
					VALUES (?, ?, ?, ?, ?, ?, 'user-1', ?)`,
					b.id, b.caseID, "hash-"+b.id, "prev-"+b.id, []byte("sig-"+b.id), []byte("body-"+b.id), ts(30-i))
			}

			if err := db.migrateTo(path, 19); err != nil {
				t.Fatalf("migrate to 19: %v", err)
			}

			want := map[string]int{"z": 1, "a": 2, "k": 3, "m": 1, "b": 2}
			rows, err := db.Query(`SELECT block_id, sequence, payload_version, content_hash, prev_hash, signature, encrypted_body,
				attachments_manifest, reason_hash, amend_reason IS NULL FROM note_blocks`)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			n := 0
			for rows.Next() {
				var id, hash, prev, manifest, reasonHash string
				var seq, version int
				var sig, body []byte
				var noReason bool
				if err := rows.Scan(&id, &seq, &version, &hash, &prev, &sig, &body, &manifest, &reasonHash, &noReason); err != nil {
					t.Fatal(err)
				}
				n++
				if seq != want[id] {
					t.Errorf("note %s: sequence %d, want %d", id, seq, want[id])
				}
				if version != 1 || manifest != "" || reasonHash != "" || !noReason {
					t.Errorf("note %s: not left as a plain version 1 note", id)
				}
				if hash != "hash-"+id || prev != "prev-"+id || string(sig) != "sig-"+id || string(body) != "body-"+id {
					t.Errorf("note %s: a signed or stored field changed in migration", id)
				}
			}
			if n != len(saved) {
				t.Fatalf("found %d notes, want %d", n, len(saved))
			}
		})
	}
}

// After migration 019 a release that does not know the new columns cannot
// add a note: its insert names neither payload_version nor sequence.
func TestMigrate019RefusesOldReleaseInsert(t *testing.T) {
	db := setupTestDB(t)
	mustExec(t, db, `INSERT INTO users (user_id, name, public_key, encrypted_private_key, salt, created_at)
		VALUES ('user-1', 'Examiner', x'00', x'00', x'00', ?)`, ts(0))
	mustExec(t, db, `INSERT INTO cases (case_id, title, created_by, created_at, updated_at)
		VALUES ('case-1', 'c', 'user-1', ?, ?)`, ts(0), ts(0))

	_, err := db.Exec(`INSERT INTO note_blocks (block_id, case_id, evidence_item_id, amends_block_id, content_hash, prev_hash, signature, encrypted_body, author_id, created_at)
		VALUES ('old', 'case-1', NULL, NULL, 'h', 'genesis', x'00', x'00', 'user-1', ?)`, ts(1))
	if err == nil || !strings.Contains(err.Error(), "v0.15.0 or later") {
		t.Fatalf("an old-style insert should be refused with a plain message, got %v", err)
	}

	mustExec(t, db, `INSERT INTO note_blocks (block_id, case_id, content_hash, prev_hash, signature, encrypted_body, author_id, created_at, payload_version, sequence)
		VALUES ('new', 'case-1', 'h', 'genesis', x'00', x'00', 'user-1', ?, 2, 1)`, ts(1))
	if _, err := db.Exec(`INSERT INTO note_blocks (block_id, case_id, content_hash, prev_hash, signature, encrypted_body, author_id, created_at, payload_version, sequence)
		VALUES ('dup', 'case-1', 'h', 'genesis', x'00', x'00', 'user-1', ?, 2, 1)`, ts(2)); err == nil {
		t.Fatal("two notes of one case must not share a sequence number")
	}
}

// A database upgraded by a newer release is refused, not opened and worked
// on with rules this build does not know.
func TestOpenRefusesNewerDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dfnotes.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO schema_version (version) VALUES (999)`)
	db.Close()

	if _, err := Open(path); !errors.Is(err, ErrNewerDatabase) {
		t.Fatalf("opening a newer database: err = %v, want ErrNewerDatabase", err)
	}
}
