package database

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dfnotes-go/internal/models"
)

func seedDraftCase(t *testing.T, db *DB, caseID string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO users (user_id, name, public_key, encrypted_private_key, salt, created_at)
		VALUES ('u1', 'Examiner', x'00', x'00', x'00', '2026-12-31T00:00:00Z')
		ON CONFLICT DO NOTHING`); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO cases (case_id, title, created_by, created_at, updated_at)
		VALUES (?, 'Fixture', 'u1', '2026-12-31T00:00:00Z', '2026-12-31T00:00:00Z')`, caseID); err != nil {
		t.Fatalf("seed case: %v", err)
	}
}

func TestDraftRepoSaveGetDelete(t *testing.T) {
	db := setupTestDB(t)
	seedDraftCase(t, db, "c1")
	repo := NewDraftRepo(db)
	ctx := context.Background()
	at := time.Date(2026, 12, 31, 19, 0, 0, 0, time.UTC)

	if _, _, err := repo.Get(ctx, "c1", ""); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("Get with no draft: err = %v, want not found", err)
	}
	if err := repo.Save(ctx, "c1", "", []byte("first"), at); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := repo.Save(ctx, "c1", "", []byte("second"), at.Add(time.Minute)); err != nil {
		t.Fatalf("save again: %v", err)
	}
	if err := repo.Save(ctx, "c1", "ev-1", []byte("evidence"), at); err != nil {
		t.Fatalf("save evidence draft: %v", err)
	}
	body, gotAt, err := repo.Get(ctx, "c1", "")
	if err != nil || string(body) != "second" || !gotAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("Get = %q at %v, err=%v; want the second save", body, gotAt, err)
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM note_drafts").Scan(&n); err != nil || n != 2 {
		t.Fatalf("draft rows = %d, err=%v; want one per editor", n, err)
	}
	if err := repo.Delete(ctx, "c1", ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := repo.Delete(ctx, "c1", ""); err != nil {
		t.Fatalf("delete of a missing draft: %v", err)
	}
	if body, _, err := repo.Get(ctx, "c1", "ev-1"); err != nil || string(body) != "evidence" {
		t.Fatalf("the other editor's draft was touched: %q, err=%v", body, err)
	}
	// The setting must not leak to later statements on the pooled connection.
	var secure int
	if err := db.QueryRow("PRAGMA secure_delete").Scan(&secure); err != nil || secure != 0 {
		t.Errorf("secure_delete after a draft call = %d, err=%v; want 0", secure, err)
	}
}

// A replaced or deleted draft must not stay readable in the database file's
// free pages. The marker is large enough to need pages of its own.
func TestDraftBytesAreWipedFromTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dfnotes.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	seedDraftCase(t, db, "c1")
	repo := NewDraftRepo(db)
	ctx := context.Background()

	first := bytes.Repeat([]byte("FIRST-DRAFT-MARKER-"), 2000)
	second := bytes.Repeat([]byte("SECOND-DRAFT-MARKER-"), 2000)
	if err := repo.Save(ctx, "c1", "", first, time.Now()); err != nil {
		t.Fatalf("save: %v", err)
	}
	if raw, _ := os.ReadFile(path); !bytes.Contains(raw, []byte("FIRST-DRAFT-MARKER-")) {
		t.Fatal("test is not measuring anything: the saved draft is not in the file")
	}
	if err := repo.Save(ctx, "c1", "", second, time.Now()); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if raw, _ := os.ReadFile(path); bytes.Contains(raw, []byte("FIRST-DRAFT-MARKER-")) {
		t.Error("the replaced draft is still in the database file")
	}
	if err := repo.Delete(ctx, "c1", ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if raw, _ := os.ReadFile(path); bytes.Contains(raw, []byte("SECOND-DRAFT-MARKER-")) {
		t.Error("the deleted draft is still in the database file")
	}
}

// Migration 018 adds a table and nothing else, and a build that knows only
// 17 migrations opens the migrated file without touching it.
func TestMigration018AddsDraftsAndOlderBuildsIgnoreIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dfnotes.db")
	db := openAtVersion(t, path, 17)
	seedDraftCase(t, db, "c1")
	if err := db.migrateTo(path, 18); err != nil {
		t.Fatalf("migrateTo(18): %v", err)
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM cases").Scan(&n); err != nil || n != 1 {
		t.Fatalf("cases after migration = %d, err=%v", n, err)
	}
	if err := NewDraftRepo(db).Save(context.Background(), "c1", "", []byte("x"), time.Now()); err != nil {
		t.Fatalf("save draft after migration: %v", err)
	}
	// What a build with 17 migrations does on open.
	if err := db.migrateTo(path, 17); err != nil {
		t.Fatalf("an older build's migrate on the newer file: %v", err)
	}
	var version int
	if err := db.QueryRow("SELECT MAX(version) FROM schema_version").Scan(&version); err != nil || version != 18 {
		t.Fatalf("schema version = %d, err=%v; want 18 left alone", version, err)
	}
	db.Close()
}
