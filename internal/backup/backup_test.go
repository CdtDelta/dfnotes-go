package backup

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"dfnotes-go/internal/database"

	_ "modernc.org/sqlite"
)

// openLive opens a migrated database the way the app does and leaves it open,
// so everything written by the test is still in the write-ahead log.
func openLive(t *testing.T) (*database.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "live.db")
	db, err := database.Open(path)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db, path
}

func countTags(t *testing.T, path string) int {
	t.Helper()
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer conn.Close()
	var n int
	if err := conn.QueryRow("SELECT COUNT(*) FROM tags").Scan(&n); err != nil {
		t.Fatalf("count tags in %s: %v", path, err)
	}
	return n
}

// A backup must contain rows written moments before it ran, with the
// database still open. This was first written against WAL mode, where a plain
// file copy missed commits still in the -wal file; it stays as the guard that
// a backup is a complete snapshot whatever the journal mode.
func TestPerformBackupIncludesLatestWrites(t *testing.T) {
	db, _ := openLive(t)

	for _, name := range []string{"one", "two", "three"} {
		if _, err := db.Exec("INSERT INTO tags (tag_id, name, color) VALUES (?, ?, '#000000')", "tag-"+name, name); err != nil {
			t.Fatalf("insert tag: %v", err)
		}
	}
	var want int
	if err := db.QueryRow("SELECT COUNT(*) FROM tags").Scan(&want); err != nil {
		t.Fatalf("count live tags: %v", err)
	}

	destDir := t.TempDir()
	backupPath, err := PerformBackup(db.SnapshotTo, destDir)
	if err != nil {
		t.Fatalf("PerformBackup: %v", err)
	}

	if got := countTags(t, backupPath); got != want {
		t.Fatalf("backup has %d tags, live database has %d", got, want)
	}

	// The backup is one self-contained file: no temp file, no -wal or -shm.
	entries, err := os.ReadDir(destDir)
	if err != nil {
		t.Fatalf("read backup dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(backupPath) {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Fatalf("backup dir should hold only the backup, got %v", names)
	}
	if !strings.HasPrefix(entries[0].Name(), "dfnotes-go_backup_") || !strings.HasSuffix(entries[0].Name(), ".db") {
		t.Fatalf("unexpected backup name %q (PruneBackups matches on it)", entries[0].Name())
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(backupPath)
		if err != nil {
			t.Fatalf("stat backup: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("backup permissions are %o, want 600", perm)
		}
	}
}

func TestPerformBackupCleansUpWhenSnapshotFails(t *testing.T) {
	destDir := t.TempDir()
	failing := func(dest string) error {
		if err := os.WriteFile(dest, []byte("partial"), 0o600); err != nil {
			t.Fatalf("write partial file: %v", err)
		}
		return errors.New("disk full")
	}

	if _, err := PerformBackup(failing, destDir); err == nil {
		t.Fatal("expected an error when the snapshot fails")
	}
	entries, _ := os.ReadDir(destDir)
	if len(entries) != 0 {
		t.Fatalf("a failed backup must leave nothing behind, found %d file(s)", len(entries))
	}
}

func TestPerformBackupMissingDestination(t *testing.T) {
	db, _ := openLive(t)
	if _, err := PerformBackup(db.SnapshotTo, filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected an error for a missing destination directory")
	}
}

func TestPerformBackupWithoutDatabase(t *testing.T) {
	if _, err := PerformBackup(nil, t.TempDir()); err == nil {
		t.Fatal("expected an error when no database is open")
	}
}
