package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// outsideEnv makes the test binary act as a separate program that opens the
// database at the given path, counts the tags and closes it again. Locks are
// per process, so "another program" cannot be imitated from inside the test.
const outsideEnv = "DFNOTES_TEST_OUTSIDE_OPEN"

func TestMain(m *testing.M) {
	if path := os.Getenv(outsideEnv); path != "" {
		conn, err := sql.Open("sqlite", path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		var n int
		if err := conn.QueryRow("SELECT COUNT(*) FROM tags").Scan(&n); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		conn.Close()
		fmt.Println(n)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// outsideCount opens, reads and closes the database from a separate process.
func outsideCount(t *testing.T, path string) int {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), outsideEnv+"="+path)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("outside open: %v", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("outside open printed %q", out)
	}
	return n
}

func insertTag(t *testing.T, db *DB, id string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO tags (tag_id, name, color) VALUES (?, ?, '#000000')", id, id); err != nil {
		t.Fatalf("insert tag %s: %v", id, err)
	}
}

// countTags counts through the open database. Migrations seed some tags, so
// tests compare against a starting count rather than a fixed number.
func countTags(t *testing.T, db *DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM tags").Scan(&n); err != nil {
		t.Fatalf("count tags: %v", err)
	}
	return n
}

func pragmaString(t *testing.T, db *DB, name string) string {
	t.Helper()
	var v string
	if err := db.QueryRow("PRAGMA " + name).Scan(&v); err != nil {
		t.Fatalf("PRAGMA %s: %v", name, err)
	}
	return v
}

func assertNoSideFiles(t *testing.T, path string) {
	t.Helper()
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); !os.IsNotExist(err) {
			t.Errorf("%s exists next to the database (err=%v)", suffix, err)
		}
	}
}

func TestOpenUsesRollbackJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	insertTag(t, db, "one")

	if got := pragmaString(t, db, "journal_mode"); got != "delete" {
		t.Errorf("journal_mode = %q, want delete", got)
	}
	if got := pragmaString(t, db, "synchronous"); got != "2" {
		t.Errorf("synchronous = %q, want 2 (FULL)", got)
	}
	if got := pragmaString(t, db, "foreign_keys"); got != "1" {
		t.Errorf("foreign_keys = %q, want 1", got)
	}
	assertNoSideFiles(t, path)
}

// A database last opened by v0.14.2 or earlier is in WAL mode. Opening it
// must switch it and keep every row.
func TestOpenConvertsWALDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	base := countTags(t, db)
	insertTag(t, db, "one")
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("put fixture in WAL mode: mode=%q err=%v", mode, err)
	}
	insertTag(t, db, "two")
	db.Close()

	db, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db.Close()
	if got := pragmaString(t, db, "journal_mode"); got != "delete" {
		t.Errorf("journal_mode = %q after reopen, want delete", got)
	}
	if n := countTags(t, db); n != base+2 {
		t.Errorf("tags after conversion = %d, want %d", n, base+2)
	}
	assertNoSideFiles(t, path)
}

// The failure this guards against (found by the release test kit, v0.14.1 and
// v0.14.2): something inside the process opens and closes the database files,
// which on Linux and macOS drops the process's locks on them. Another program
// then opens and closes the database. In WAL mode that deleted the live -wal
// file, and everything committed afterwards was lost unless the app exited
// cleanly. Commits made after that sequence must be on disk, visible to
// another program, while this process still has the database open.
func TestCommitsSurviveLockDropAndOutsideOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	base := countTags(t, db)
	for _, id := range []string{"before-1", "before-2", "before-3"} {
		insertTag(t, db, id)
	}

	// What a file dialog showing this folder may do.
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if f, err := os.Open(path + suffix); err == nil {
			buf := make([]byte, 16)
			f.Read(buf)
			f.Close()
		}
	}

	if got := outsideCount(t, path); got != base+3 {
		t.Fatalf("outside program saw %d tags, want %d", got, base+3)
	}

	for _, id := range []string{"after-1", "after-2", "after-3"} {
		insertTag(t, db, id)
	}

	// Not closed, not checkpointed: this is what a kill would leave on disk.
	if got := outsideCount(t, path); got != base+6 {
		t.Fatalf("outside program saw %d tags after the later commits, want %d: commits were lost", got, base+6)
	}
}

func TestHoldBlocksUseAndReplacesConnection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	release, err := db.Hold(context.Background())
	if err != nil {
		t.Fatalf("Hold: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := db.Exec("INSERT INTO tags (tag_id, name, color) VALUES ('held', 'held', '#000000')")
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("a write ran while the database was held (err=%v)", err)
	case <-time.After(200 * time.Millisecond):
	}

	// A second Hold cannot get the connection either, and gives up cleanly.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	if _, err := db.Hold(ctx); err == nil {
		t.Fatal("second Hold succeeded while the first was active")
	}
	cancel()

	release()
	release() // safe to call twice

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("write after release: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("write did not run after release")
	}

	// The pool opened a new connection; the per-connection settings must be
	// on it.
	if got := db.Stats().OpenConnections; got != 1 {
		t.Errorf("open connections = %d, want 1", got)
	}
	if got := pragmaString(t, db, "foreign_keys"); got != "1" {
		t.Errorf("foreign_keys = %q on the new connection, want 1", got)
	}
	if got := pragmaString(t, db, "synchronous"); got != "2" {
		t.Errorf("synchronous = %q on the new connection, want 2", got)
	}
	if got := pragmaString(t, db, "busy_timeout"); got != "5000" {
		t.Errorf("busy_timeout = %q on the new connection, want 5000", got)
	}
	if got := pragmaString(t, db, "journal_mode"); got != "delete" {
		t.Errorf("journal_mode = %q on the new connection, want delete", got)
	}
}

// The first start of this version on a database another program still has
// open in WAL mode: the switch cannot be made, so Open must refuse with
// ErrInUse and leave the database as it was.
func TestOpenRefusesWALDatabaseInUse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	db.Close()

	// The other program: its own connection, WAL mode, a read in progress.
	other, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.SetMaxOpenConns(1)
	var mode string
	if err := other.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("put fixture in WAL mode: mode=%q err=%v", mode, err)
	}
	tx, err := other.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow("SELECT COUNT(*) FROM tags").Scan(&n); err != nil {
		t.Fatal(err)
	}

	_, err = Open(path)
	if err == nil {
		t.Fatal("Open succeeded while another connection held the WAL database")
	}
	if !errors.Is(err, ErrInUse) {
		t.Fatalf("Open error = %v, want ErrInUse", err)
	}
	if err := tx.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Errorf("database left in %q mode (err=%v), want wal untouched", mode, err)
	}
}

// With the rollback journal a write waits for readers. When it gives up, the
// error must be recognisable so the app can say something plainer than
// "database is locked".
func TestIsBusy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	// Keep the test fast: do not wait the full busy timeout.
	if _, err := db.Exec("PRAGMA busy_timeout=50"); err != nil {
		t.Fatal(err)
	}

	other, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.SetMaxOpenConns(1)
	tx, err := other.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow("SELECT COUNT(*) FROM tags").Scan(&n); err != nil {
		t.Fatal(err)
	}

	_, err = db.Exec("INSERT INTO tags (tag_id, name, color) VALUES ('busy', 'busy', '#000000')")
	if err == nil {
		t.Fatal("write succeeded while another connection held a read")
	}
	if !IsBusy(err) {
		t.Errorf("IsBusy(%v) = false, want true", err)
	}
	if !IsBusy(fmt.Errorf("commit note: %w", err)) {
		t.Error("IsBusy does not see through a wrapped error")
	}
	if IsBusy(nil) || IsBusy(errors.New("database is locked")) {
		t.Error("IsBusy must be false for nil and for errors that are not from SQLite")
	}

	tx.Rollback()
	if _, err := db.Exec("INSERT INTO tags (tag_id, name, color) VALUES ('busy', 'busy', '#000000')"); err != nil {
		t.Errorf("write after the reader finished: %v", err)
	}
}
