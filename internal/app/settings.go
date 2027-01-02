package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"

	"dfnotes-go/internal/config"
	"dfnotes-go/internal/version"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// GetVersion returns the application version string.
func (a *App) GetVersion() string {
	return version.AppVersion
}

// GetConfig returns the current application configuration.
// It waits for the settings file to be read, not for the database: the page
// asks for the theme as soon as it loads.
func (a *App) GetConfig() config.Config {
	a.start.waitConfig()
	return *a.cfg
}

// ChooseDirectory opens a native directory picker and returns the selected path.
func (a *App) ChooseDirectory() (string, error) {
	defer a.holdDatabaseForDialog()()
	return wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Select Directory",
	})
}

// SaveConfig persists the updated configuration to disk.
func (a *App) SaveConfig(cfg config.Config) error {
	a.start.wait()
	if err := a.checkConfigChange(cfg); err != nil {
		return err
	}
	log.Printf("Config saved: backup_dest_path=%q", cfg.BackupDestPath)
	// Preserve the fields this form does not own. The frontend sends back the
	// config it loaded when Settings opened, so anything saved since through
	// another binding would otherwise be put back to its old value: the
	// scheduler's backup status, the documentation reminder settings,
	// which are saved by SaveDocReminderSettings, and the idle lock time,
	// which is saved by SaveIdleLockMinutes.
	cfg.LastBackupAt = a.cfg.LastBackupAt
	cfg.LastBackupStatus = a.cfg.LastBackupStatus
	cfg.DocReminderEnabled = a.cfg.DocReminderEnabled
	cfg.DocReminderIntervalMinutes = a.cfg.DocReminderIntervalMinutes
	cfg.IdleLockMinutes = a.cfg.IdleLockMinutes
	if err := config.Save(&cfg); err != nil {
		return err
	}
	*a.cfg = cfg
	if cfg.DatabasePath == "" {
		// The path of a missing database was cleared (checkConfigChange
		// allows nothing else to empty it). The app is back at first launch,
		// so CheckFirstLaunch must offer the setup wizard, not report the
		// file missing again.
		a.dbMissing = false
	}
	return nil
}

// checkConfigChange decides whether SaveConfig may apply cfg.
//
// The database path is not a setting to edit here: MoveDatabase and
// PointDatabase change it, with their own checks. The one exception is
// clearing it when the configured file is missing, which sends the app back
// to the setup wizard.
//
// Before login, with a database that has an identity, only the theme may
// change. Everything else waits for a login.
func (a *App) checkConfigChange(cfg config.Config) error {
	if cfg.DatabasePath != a.cfg.DatabasePath {
		if !(cfg.DatabasePath == "" && a.dbMissing) {
			return errors.New("the database location cannot be changed here; use Change Location in Settings")
		}
	}
	if !a.identityExists() || a.session.IsAuthenticated() {
		return nil
	}
	themeOnly := *a.cfg
	themeOnly.Theme = cfg.Theme
	themeOnly.DatabasePath = cfg.DatabasePath
	// These are overwritten by SaveConfig anyway.
	cfg.LastBackupAt = a.cfg.LastBackupAt
	cfg.LastBackupStatus = a.cfg.LastBackupStatus
	cfg.DocReminderEnabled = a.cfg.DocReminderEnabled
	cfg.DocReminderIntervalMinutes = a.cfg.DocReminderIntervalMinutes
	cfg.IdleLockMinutes = a.cfg.IdleLockMinutes
	// Compared as JSON, the form both travel in, so an empty list and a
	// missing one do not count as a difference.
	want, err := json.Marshal(themeOnly)
	if err != nil {
		return err
	}
	got, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if !bytes.Equal(want, got) {
		return errors.New("log in to change settings")
	}
	return nil
}
