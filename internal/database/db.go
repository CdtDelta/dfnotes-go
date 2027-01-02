package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// goMigrations maps a migration version to Go code that runs in the same
// transaction as that version's SQL file, after the SQL and before the version
// is recorded. Used when a migration needs logic SQL cannot express, such as
// normalizing values with ioc.MatchKey.
var goMigrations = map[int]func(tx *sql.Tx) error{
	16: migrate016IOCIndicators,
	17: migrate017TimelineTimestamps,
}

type DB struct {
	*sql.DB
	// onUpgrade, when set, is called once before pending migrations run on a
	// database that already holds data, with the schema versions the upgrade
	// goes from and to. The snapshot and the migrations follow it.
	onUpgrade func(from, to int)
}

func Open(path string) (*DB, error) {
	return OpenNotify(path, nil)
}

// OpenNotify is Open with a callback that is told when the database needs an
// upgrade, before the pre-migration snapshot is written. The snapshot copies
// the whole database, so on a large one the upgrade takes long enough that
// the caller should tell the user what is going on.
func OpenNotify(path string, onUpgrade func(from, to int)) (*DB, error) {
	db, err := openConn(path)
	if err != nil {
		return nil, err
	}
	db.onUpgrade = onUpgrade
	if err := db.migrate(path); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return db, nil
}

// openConn opens the database and applies connection pragmas without running
// migrations, so tests can stop the schema at a specific version.
func openConn(path string) (*DB, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}

	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	sqlDB.SetMaxOpenConns(1)

	if err := useRollbackJournal(sqlDB); err != nil {
		sqlDB.Close()
		return nil, err
	}

	return &DB{DB: sqlDB}, nil
}

// connectionPragmas are applied to every connection the driver opens, through
// the connection hook registered in init. They are per-connection settings, so
// a one-time Exec would be lost whenever the pool replaces its connection,
// which Hold does on purpose.
var connectionPragmas = []string{
	"PRAGMA busy_timeout=5000",
	"PRAGMA foreign_keys=ON",
	"PRAGMA synchronous=FULL",
}

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, _ string) error {
		for _, p := range connectionPragmas {
			if _, err := conn.ExecContext(context.Background(), p, nil); err != nil {
				return fmt.Errorf("pragma %q: %w", p, err)
			}
		}
		return nil
	})
}

// useRollbackJournal puts the database in SQLite's rollback journal mode
// (journal_mode=DELETE) and fails if that does not take effect.
//
// The database deliberately does not use WAL mode. In WAL mode commits sit in
// a long-lived -wal file, and the lock that tells other programs the database
// is in use is held for the life of the connection. On Linux and macOS those
// locks belong to the whole process and are dropped whenever any code in the
// process closes any handle on the file, for example a native file dialog
// showing the database folder. Another program that then opens and closes the
// database deletes the -wal file, and every later commit is written to a file
// that no longer has a name and is lost unless the app exits cleanly.
//
// With the rollback journal a commit is in the main database file, synced,
// before it returns, and locks are taken per transaction rather than held, so
// there is no side file to delete and no standing lock to lose.
//
// The mode is stored in the database file. A database last opened by v0.14.2
// or earlier is in WAL mode; the switch checkpoints its -wal file and removes
// it. It cannot happen while another program has the database open, and in
// that case the open fails rather than carry on in WAL mode.
//
// SQLite reports that in one of two ways: the PRAGMA fails with SQLITE_BUSY,
// or it succeeds and returns the mode the database is still in. Both come
// back as ErrInUse.
func useRollbackJournal(sqlDB *sql.DB) error {
	var mode string
	if err := sqlDB.QueryRow("PRAGMA journal_mode=DELETE").Scan(&mode); err != nil {
		if IsBusy(err) {
			return fmt.Errorf("%w: switching to rollback journal mode: %v", ErrInUse, err)
		}
		return fmt.Errorf("set rollback journal mode: %w", err)
	}
	if !strings.EqualFold(mode, "delete") {
		return fmt.Errorf("%w: it is still in %q journal mode", ErrInUse, mode)
	}
	return nil
}

// ErrInUse means the database could not be opened safely because another
// program has it open.
var ErrInUse = errors.New("another program has the database open")

// SQLite primary result codes for "another connection is in the way".
const (
	sqliteBusy   = 5
	sqliteLocked = 6
)

// IsBusy reports whether err is SQLite saying the database is locked by
// another connection, in this program or another one. A write gets this after
// waiting out the busy timeout while someone else is still reading or writing.
func IsBusy(err error) bool {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return false
	}
	// The low byte is the primary code; the rest is the extended code.
	code := se.Code() & 0xff
	return code == sqliteBusy || code == sqliteLocked
}

// Hold takes the database's only connection and keeps it idle until release
// is called, so no read or write can run in between; other callers wait.
// release then discards that connection, and the next use opens a fresh one.
//
// Call it around anything that may open and close the database file from
// inside this process without SQLite knowing, which on Linux and macOS drops
// the process's locks on the file (see useRollbackJournal). Native file
// dialogs are the known case. An idle connection in rollback journal mode
// holds no locks, so there is nothing to lose while it is held.
//
// The caller must not use the database until it has called release. If the
// connection cannot be obtained before ctx ends (something else is using it),
// Hold returns an error and holds nothing.
func (db *DB) Hold(ctx context.Context) (release func(), err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("hold database connection: %w", err)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			// driver.ErrBadConn tells the pool to close this connection
			// instead of reusing it.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			_ = conn.Close()
		})
	}, nil
}

// ErrNewerDatabase is returned when the database was upgraded by a newer
// release of the app than the one opening it.
var ErrNewerDatabase = errors.New("this database was upgraded by a newer version of dfnotes-go; use that version to open it")

// migrate applies every pending migration.
func (db *DB) migrate(path string) error {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read migrations dir: %w", err)
	}
	return db.migrateTo(path, len(entries))
}

// migrateTo applies pending migrations up to and including target. path is
// the database file, used to place the pre-migration snapshot.
func (db *DB) migrateTo(path string, target int) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_version (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
	)`)
	if err != nil {
		return fmt.Errorf("create schema_version: %w", err)
	}

	var current int
	row := db.QueryRow("SELECT COALESCE(MAX(version), 0) FROM schema_version")
	if err := row.Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read migrations dir: %w", err)
	}
	if target > len(entries) {
		return fmt.Errorf("migration target %d exceeds latest version %d", target, len(entries))
	}
	// A database upgraded by a newer release has tables and rules this build
	// does not know. Working on it anyway is how a chain gets damaged, so
	// refuse it outright.
	if current > len(entries) {
		return fmt.Errorf("%w (database is at schema %d, this version knows up to %d)", ErrNewerDatabase, current, len(entries))
	}

	// A brand-new database (version 0) has nothing worth preserving, and
	// skipping the snapshot when nothing is pending keeps normal opens free.
	if current > 0 && target > current {
		if db.onUpgrade != nil {
			db.onUpgrade(current, target)
		}
		snapshot, err := db.snapshot(path, current, target)
		if err != nil {
			return fmt.Errorf("pre-migration snapshot: %w", err)
		}
		log.Printf("Pre-migration snapshot written to %s", snapshot)
	}

	for i, entry := range entries {
		version := i + 1
		if version <= current {
			continue
		}
		if version > target {
			break
		}

		data, err := migrations.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return fmt.Errorf("read migration %s: %w", entry.Name(), err)
		}

		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin tx for migration %d: %w", version, err)
		}

		if _, err := tx.Exec(string(data)); err != nil {
			tx.Rollback()
			return fmt.Errorf("apply migration %d: %w", version, err)
		}

		if hook, ok := goMigrations[version]; ok {
			if err := hook(tx); err != nil {
				tx.Rollback()
				return fmt.Errorf("apply go migration %d: %w", version, err)
			}
		}

		if _, err := tx.Exec("INSERT INTO schema_version (version) VALUES (?)", version); err != nil {
			tx.Rollback()
			return fmt.Errorf("record migration %d: %w", version, err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", version, err)
		}
	}

	return nil
}

// snapshot copies the database with VACUUM INTO before migrations run, so a
// one-way schema change can be undone by hand from a consistent copy. Returns
// the snapshot path.
//
// The copy is written under a .tmp name and renamed once it has passed its
// integrity check, so a file with the snapshot name is always a complete
// snapshot. If the app is closed while the copy is being written, the
// unfinished file keeps the .tmp name and the next upgrade removes it.
func (db *DB) snapshot(path string, from, to int) (string, error) {
	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	dir := filepath.Dir(path)
	removeUnfinishedSnapshots(dir, stem)

	name := fmt.Sprintf("%s.pre-migration-v%d-to-v%d-%s.db",
		stem, from, to, time.Now().UTC().Format("20060102T150405Z"))
	dest := filepath.Join(dir, name)
	tmp := dest + snapshotTempSuffix

	if err := db.SnapshotTo(tmp); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return "", fmt.Errorf("rename snapshot: %w", err)
	}
	return dest, nil
}

// snapshotTempSuffix marks a pre-migration snapshot that is still being
// written.
const snapshotTempSuffix = ".tmp"

// removeUnfinishedSnapshots deletes pre-migration snapshots of the database
// named stem that an interrupted upgrade left half written in dir, with the
// rollback journals SQLite kept beside them. Only files this package names
// that way are matched. Failures are logged, not returned: a leftover file
// must not stop the upgrade.
//
// The folder is listed and the names compared as plain text. A pattern match
// on the full path (filepath.Glob) reads characters such as square brackets
// in a folder name as part of the pattern and then finds nothing.
func removeUnfinishedSnapshots(dir, stem string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := stem + ".pre-migration-v"
	unfinished := ".db" + snapshotTempSuffix
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, prefix) {
			continue
		}
		if !strings.HasSuffix(name, unfinished) && !strings.HasSuffix(name, unfinished+"-journal") {
			continue
		}
		full := filepath.Join(dir, name)
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			log.Printf("could not remove unfinished snapshot %s: %v", full, err)
		} else {
			log.Printf("Removed unfinished pre-migration snapshot %s", full)
		}
	}
}

// SnapshotTo writes a complete, consistent copy of the open database to dest
// with VACUUM INTO, then checks the copy. This is the only safe way to copy
// the database while it is open: a plain file copy can catch a write half
// done, and for a database still in WAL mode (see useRollbackJournal) it
// silently misses commits that are in the -wal file. dest must not exist yet. The copy is left in place if the check fails
// so the caller decides what to do with it.
func (db *DB) SnapshotTo(dest string) error {
	// Bound as a parameter so spaces or quotes in the path need no escaping.
	if _, err := db.Exec("VACUUM INTO ?", dest); err != nil {
		return fmt.Errorf("vacuum into %s: %w", dest, err)
	}
	if err := os.Chmod(dest, 0o600); err != nil {
		return fmt.Errorf("set permissions on %s: %w", dest, err)
	}
	if err := CheckIntegrity(dest); err != nil {
		return fmt.Errorf("check %s: %w", dest, err)
	}
	return nil
}

// CheckIntegrity opens the database file at path on its own connection and
// runs SQLite's integrity check.
func CheckIntegrity(path string) error {
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer conn.Close()

	var result string
	if err := conn.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("integrity check: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("integrity check failed: %s", result)
	}
	return nil
}

func DefaultDBPath() string {
	dataDir := os.Getenv("XDG_DATA_HOME")
	if dataDir == "" {
		home, _ := os.UserHomeDir()
		dataDir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dataDir, "dfnotes-go", "dfnotes.db")
}

func FormatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func ParseTime(s string) (time.Time, error) {
	return time.Parse(time.RFC3339, s)
}
