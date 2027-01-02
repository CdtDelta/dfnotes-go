package app

import (
	"errors"
	"fmt"
	"log"
	"os"

	"dfnotes-go/internal/backup"
	"dfnotes-go/internal/config"
	"dfnotes-go/internal/database"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) startBackupScheduler() {
	if a.backupScheduler != nil {
		a.backupScheduler.Stop()
	}
	a.backupScheduler = backup.NewScheduler(a.cfg, a.snapshotDatabase, func(err error) {
		wailsruntime.EventsEmit(a.ctx, "backup:failed", err.Error())
	})
	if a.cfg.BackupEnabled {
		a.backupScheduler.Start()
	}
}

// snapshotDatabase writes a checked copy of whichever database is open at the
// time of the call, so a backup after MoveDatabase or PointDatabase follows
// the database instead of a path remembered at login.
func (a *App) snapshotDatabase(dest string) error {
	db := a.db
	if db == nil {
		return fmt.Errorf("no database is open")
	}
	return db.SnapshotTo(dest)
}

// GetDefaultDBPath returns the OS-appropriate default database path.
func (a *App) GetDefaultDBPath() string {
	return database.DefaultDBPath()
}

// ChooseDBSavePath opens a native save-file dialog filtered to .db files.
func (a *App) ChooseDBSavePath() (string, error) {
	defer a.holdDatabaseForDialog()()
	return wailsruntime.SaveFileDialog(a.ctx, wailsruntime.SaveDialogOptions{
		Title:           "Choose Database Location",
		DefaultFilename: "dfnotes.db",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "SQLite Database", Pattern: "*.db"},
		},
	})
}

// InitializeDatabase creates a new database at path, saves the path to config,
// and initializes all services. Returns a "FILE_EXISTS:..." error if a file already
// exists at path so the wizard can offer to open it instead.
//
// It is the setup wizard's call and is refused once a database with an
// identity is open: creating a new one then would point the settings at an
// empty database and make the real one look lost.
func (a *App) InitializeDatabase(path string) error {
	a.start.wait()
	if a.identityExists() {
		return errors.New("a database is already open; use Change Location in Settings to switch to another one")
	}
	if a.dbStartupError != "" {
		return errNotReady
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("FILE_EXISTS: a database file already exists at %s", path)
	}
	if a.db != nil {
		// A database the wizard created earlier and never gave an identity.
		a.db.Close()
		a.db = nil
	}
	if err := a.openDatabase(path); err != nil {
		return fmt.Errorf("initialize database: %w", err)
	}
	a.cfg.DatabasePath = path
	return config.Save(a.cfg)
}

// MoveDatabase copies the current database to newPath, verifies integrity via
// SHA-256, updates config, and removes the original. The case must be locked.
func (a *App) MoveDatabase(newPath string) error {
	a.start.wait()
	if err := a.requireLogin(); err != nil {
		return err
	}
	if a.noteService != nil && a.noteService.HasActiveCases() {
		return fmt.Errorf("lock the active case before moving the database")
	}
	if a.db == nil {
		return fmt.Errorf("no database is open")
	}
	currentPath := a.cfg.DatabasePath
	if currentPath == "" {
		currentPath = database.DefaultDBPath()
	}

	// Close before copy, so nothing is mid-write and the file is complete.
	a.db.Close()
	a.db = nil

	if err := database.CopyAndVerify(currentPath, newPath); err != nil {
		log.Printf("Recovery: re-opening original database at %s", currentPath)
		if reopenErr := a.openDatabase(currentPath); reopenErr != nil {
			log.Printf("critical: failed to reopen original database after failed move: %v", reopenErr)
		}
		return fmt.Errorf("copy database: %w", err)
	}

	if err := os.Remove(currentPath); err != nil {
		log.Printf("warning: could not remove original database at %s: %v", currentPath, err)
	}

	a.cfg.DatabasePath = newPath
	if err := config.Save(a.cfg); err != nil {
		log.Printf("critical: config save failed after move to %s: %v", newPath, err)
	}

	if err := a.openDatabase(newPath); err != nil {
		return fmt.Errorf("open database at new path: %w", err)
	}
	a.dbMissing = false
	return nil
}

// PointDatabase validates that newPath is a dfnotes-go database and updates
// config to use it. The case must be locked.
func (a *App) PointDatabase(newPath string) error {
	// Switching away from a database that has an identity needs a login.
	// With no database open, or one the setup wizard has just created and
	// not finished, there is nobody to log in as, and this is how the user
	// picks an existing database instead.
	a.start.wait()
	if a.dbStartupError != "" {
		return errNotReady
	}
	if a.identityExists() {
		if err := a.requireLogin(); err != nil {
			return err
		}
	}
	if a.noteService != nil && a.noteService.HasActiveCases() {
		return fmt.Errorf("lock the active case before changing the database")
	}
	if err := database.ValidateSchema(newPath); err != nil {
		return fmt.Errorf("invalid database: %w", err)
	}
	if a.db != nil {
		a.db.Close()
		a.db = nil
	}
	if err := a.openDatabase(newPath); err != nil {
		return fmt.Errorf("open database at new path: %w", err)
	}
	a.dbMissing = false
	a.cfg.DatabasePath = newPath
	return config.Save(a.cfg)
}

// ChooseDBOpenPath opens a native file picker filtered to .db files.
func (a *App) ChooseDBOpenPath() (string, error) {
	defer a.holdDatabaseForDialog()()
	return wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Select Database File",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "SQLite Database", Pattern: "*.db"},
		},
	})
}

// GetBackupStatus returns the current backup status, reading last-run info
// from config (persisted) so the values survive app restarts.
func (a *App) GetBackupStatus() backup.Status {
	st := backup.Status{LastBackupStatus: "never"}
	if a.cfg != nil && a.cfg.LastBackupStatus != "" {
		st.LastBackupTime = a.cfg.LastBackupAt
		st.LastBackupStatus = a.cfg.LastBackupStatus
	}
	if a.backupScheduler != nil {
		st.IsRunning = a.backupScheduler.Status().IsRunning
	}
	return st
}

// TriggerBackupNow runs a backup immediately.
func (a *App) TriggerBackupNow() error {
	log.Printf("TriggerBackupNow called")
	if a.backupScheduler == nil {
		return fmt.Errorf("backup scheduler not initialized")
	}
	return a.backupScheduler.RunNow()
}

// GetDBPath returns the path of the currently open database file.
func (a *App) GetDBPath() string {
	a.start.waitConfig()
	if a.cfg.DatabasePath != "" {
		return a.cfg.DatabasePath
	}
	return database.DefaultDBPath()
}
