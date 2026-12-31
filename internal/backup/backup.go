package backup

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// SnapshotFunc writes a complete, consistent copy of the open database to
// dest and checks it. dest does not exist when it is called. The app passes
// database.DB.SnapshotTo.
type SnapshotFunc func(dest string) error

// PerformBackup writes a snapshot of the open database into destDir.
// The backup file is named dfnotes-go_backup_<ISO8601UTC>.db.
//
// The database is never copied as a file here. It is open in WAL mode while
// the app runs, so the main file alone can be missing every commit since the
// last checkpoint; the snapshot goes through SQLite instead and includes them.
// The snapshot is written to a temp name and renamed once it has passed its
// integrity check, so a file with the backup name is always a complete backup.
// Returns the path of the created backup file.
func PerformBackup(snapshot SnapshotFunc, destDir string) (string, error) {
	if snapshot == nil {
		return "", fmt.Errorf("no database is open")
	}
	if _, err := os.Stat(destDir); err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("backup destination directory does not exist: %s", destDir)
		}
		return "", fmt.Errorf("stat destination directory: %w", err)
	}

	ts := time.Now().UTC().Format("20060102T150405Z")
	filename := "dfnotes-go_backup_" + ts + ".db"
	destPath := filepath.Join(destDir, filename)
	tmp := destPath + ".tmp"

	// A leftover from an interrupted run would make the snapshot fail.
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("remove stale temp file: %w", err)
	}

	if err := snapshot(tmp); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("snapshot database: %w", err)
	}

	if err := os.Rename(tmp, destPath); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("rename backup file: %w", err)
	}

	return destPath, nil
}

// PruneBackups removes the oldest dfnotes-go_backup_*.db files in destDir
// until only keepCount files remain.
func PruneBackups(destDir string, keepCount int) error {
	entries, err := os.ReadDir(destDir)
	if err != nil {
		return fmt.Errorf("read backup directory: %w", err)
	}

	var backups []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "dfnotes-go_backup_") && strings.HasSuffix(e.Name(), ".db") {
			backups = append(backups, filepath.Join(destDir, e.Name()))
		}
	}

	sort.Strings(backups) // ISO 8601 names sort lexicographically = chronologically

	if len(backups) <= keepCount {
		return nil
	}

	toDelete := backups[:len(backups)-keepCount]
	for _, path := range toDelete {
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove old backup %s: %w", path, err)
		}
	}
	return nil
}
